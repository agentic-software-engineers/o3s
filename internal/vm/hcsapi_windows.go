//go:build windows

package vm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio/pkg/guid"
	"golang.org/x/sys/windows"
)

// The calls of the Host Compute Service that run a VM, in computecore.dll.
var (
	computecore                   = windows.NewLazySystemDLL("computecore.dll")
	procHcsCloseComputeSystem     = computecore.NewProc("HcsCloseComputeSystem")
	procHcsCloseOperation         = computecore.NewProc("HcsCloseOperation")
	procHcsCreateComputeSystem    = computecore.NewProc("HcsCreateComputeSystem")
	procHcsCreateOperation        = computecore.NewProc("HcsCreateOperation")
	procHcsGetComputeSystemProps  = computecore.NewProc("HcsGetComputeSystemProperties")
	procHcsGrantVMAccess          = computecore.NewProc("HcsGrantVmAccess")
	procHcsOpenComputeSystem      = computecore.NewProc("HcsOpenComputeSystem")
	procHcsShutDownComputeSystem  = computecore.NewProc("HcsShutDownComputeSystem")
	procHcsStartComputeSystem     = computecore.NewProc("HcsStartComputeSystem")
	procHcsTerminateComputeSystem = computecore.NewProc("HcsTerminateComputeSystem")
	procHcsWaitForOperationResult = computecore.NewProc("HcsWaitForOperationResult")
)

// The Host Compute Service's words for the states a call finds a compute system in, the HRESULTs its computecore API
// hands back, as Microsoft's HCS reference lists them.
var (
	// errSystemNotFound is HCS_E_SYSTEM_NOT_FOUND, a compute system the service lacks.
	errSystemNotFound = syscall.Errno(0x8037010e)
	// errSystemAlreadyStopped is HCS_E_SYSTEM_ALREADY_STOPPED, a compute system whose VM stopped already.
	errSystemAlreadyStopped = syscall.Errno(0x80370110)
	// errOperationPending is HCS_E_OPERATION_PENDING, a request the service carries out on its own time.
	errOperationPending = syscall.Errno(0x80370117)
)

// callLimit is the longest one call of the service waits for its operation, long enough for a VM to start on a busy host.
const callLimit = 240 * time.Second

// shutdownOptions asks the guest to power off through its shutdown service.
const shutdownOptions = `{"Mechanism":"IntegrationService","Type":"Shutdown"}`

// hcsSystem is an open handle to a compute system, which the caller closes.
type hcsSystem uintptr

// hresult reads an HRESULT as an error, a Win32 error code as its own errno, and names the code. The call hands the
// HRESULT back in the lower half of its register, whose upper half the calling convention leaves undefined.
func hresult(r uintptr) error {
	code := lowerHalf(r)
	// Read success, whose severity bit is clear, as no error
	if code&0x80000000 == 0 {
		return nil
	}
	errno := syscall.Errno(code)
	// Unwrap a Win32 error code
	if code&0x1fff0000 == 0x00070000 {
		errno = syscall.Errno(code & 0xffff)
	}
	return codeError{errno: errno, code: code}
}

// codeError is a failed call's errno beside the HRESULT it came as.
type codeError struct {
	errno syscall.Errno
	code  uint32
}

// Error gives the system's words for the code, followed by the code.
func (e codeError) Error() string {
	return fmt.Sprintf("%s (0x%08x)", e.errno.Error(), e.code)
}

// Unwrap hands back the errno, by which a caller tells the codes apart.
func (e codeError) Unwrap() error {
	return e.errno
}

// lowerHalf reads the 32-bit value a call hands back in the lower half of its register.
func lowerHalf(r uintptr) uint32 {
	return uint32(r & 0xffffffff)
}

// wide writes a text as the wide string the service reads.
func wide(s string) (*uint16, error) {
	return windows.UTF16PtrFromString(s)
}

// operate runs one call of the service through an operation of its own, waits for its end up to the caller's deadline
// and the call limit, and hands back its result document, the service's own words where the call fails.
func operate(ctx context.Context, what string, call func(op uintptr) uintptr) (string, error) {
	// Hand back a call the caller called off
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	// Hand back a service out of reach, as on a machine whose Hyper-V platform is off
	if err := procHcsCreateOperation.Find(); err != nil {
		return "", err
	}
	op, _, err := procHcsCreateOperation.Call(0, 0)
	// Hand back an operation that fails to appear
	if op == 0 {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	defer procHcsCloseOperation.Call(op) //nolint:errcheck // closing an operation reports nothing
	// Hand back a call the service refuses at once
	if err := hresult(call(op)); err != nil {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	limit := callLimit
	// Keep to the caller's own deadline where it comes first
	if deadline, ok := ctx.Deadline(); ok {
		limit = max(min(limit, time.Until(deadline)), 0)
	}
	var result *uint16
	r, _, _ := procHcsWaitForOperationResult.Call(op, uintptr(limit.Milliseconds()), uintptr(unsafe.Pointer(&result))) //nolint:gosec // the limit lies between zero and the call limit
	doc := ""
	// Take the result document the service wrote
	if result != nil {
		doc = windows.UTF16PtrToString(result)
		windows.CoTaskMemFree(unsafe.Pointer(result))
	}
	// Hand back an operation that fails or outlasts its time, in the service's words
	if err := hresult(r); err != nil {
		return doc, fmt.Errorf("%s within %s: %w: %s", what, limit, err, doc)
	}
	return doc, nil
}

// createSystem makes a compute system from its document, ready to start.
func createSystem(ctx context.Context, id, doc string) (hcsSystem, error) {
	idp, err := wide(id)
	// Hand back an ID the service fails to read
	if err != nil {
		return 0, err
	}
	docp, err := wide(doc)
	// Hand back a document the service fails to read
	if err != nil {
		return 0, err
	}
	var system hcsSystem
	_, err = operate(ctx, "create the VM", func(op uintptr) uintptr {
		r, _, _ := procHcsCreateComputeSystem.Call(uintptr(unsafe.Pointer(idp)), uintptr(unsafe.Pointer(docp)), op, 0, uintptr(unsafe.Pointer(&system)))
		return r
	})
	return system, err
}

// openSystem opens the compute system of an ID, errSystemNotFound where the service lacks it.
func openSystem(id string) (hcsSystem, error) {
	// Hand back a service out of reach, as on a machine whose Hyper-V platform is off
	if err := procHcsOpenComputeSystem.Find(); err != nil {
		return 0, err
	}
	idp, err := wide(id)
	// Hand back an ID the service fails to read
	if err != nil {
		return 0, err
	}
	var system hcsSystem
	r, _, _ := procHcsOpenComputeSystem.Call(uintptr(unsafe.Pointer(idp)), syscall.GENERIC_ALL, uintptr(unsafe.Pointer(&system)))
	// Name the compute system the service fails to open
	if err := hresult(r); err != nil {
		return 0, fmt.Errorf("open the VM's compute system %s: %w", id, err)
	}
	return system, nil
}

// close lets go of the handle.
func (s hcsSystem) close() {
	_, _, _ = procHcsCloseComputeSystem.Call(uintptr(s))
}

// start boots the compute system's VM.
func (s hcsSystem) start(ctx context.Context) error {
	_, err := operate(ctx, "start the VM", func(op uintptr) uintptr {
		r, _, _ := procHcsStartComputeSystem.Call(uintptr(s), op, 0)
		return r
	})
	return err
}

// shutDown asks the guest to power off through its shutdown service, a VM that stopped already counting as asked.
func (s hcsSystem) shutDown(ctx context.Context) error {
	options, err := wide(shutdownOptions)
	// Hand back options the service fails to read
	if err != nil {
		return err
	}
	_, err = operate(ctx, "shut the VM down", func(op uintptr) uintptr {
		r, _, _ := procHcsShutDownComputeSystem.Call(uintptr(s), op, uintptr(unsafe.Pointer(options)))
		return r
	})
	return settled(err)
}

// terminate ends the compute system's VM at once, a VM that stopped already counting as ended.
func (s hcsSystem) terminate(ctx context.Context) error {
	_, err := operate(ctx, "end the VM", func(op uintptr) uintptr {
		r, _, _ := procHcsTerminateComputeSystem.Call(uintptr(s), op, 0)
		return r
	})
	return settled(err)
}

// settled reads a request the service found done already, or carries out on its own time, as granted.
func settled(err error) error {
	// Grant a request whose VM stopped already, is gone, or stops in the service's own time
	if errors.Is(err, errSystemAlreadyStopped) || isNotFound(err) || errors.Is(err, errOperationPending) {
		return nil
	}
	return err
}

// systemProperties are the properties of a compute system a VM's driver reads.
type systemProperties struct {
	// RuntimeID is the GUID by which Hyper-V sockets address the VM.
	RuntimeID guid.GUID `json:"RuntimeId"`
	// State is where the VM stands, such as Running or Stopped.
	State string `json:"State"`
}

// properties reads the compute system's properties.
func (s hcsSystem) properties(ctx context.Context) (systemProperties, error) {
	query, err := wide("{}")
	// Hand back a query the service fails to read
	if err != nil {
		return systemProperties{}, err
	}
	doc, err := operate(ctx, "read the VM's properties", func(op uintptr) uintptr {
		r, _, _ := procHcsGetComputeSystemProps.Call(uintptr(s), op, uintptr(unsafe.Pointer(query)))
		return r
	})
	// Hand back properties the service keeps to itself
	if err != nil {
		return systemProperties{}, err
	}
	var props systemProperties
	// Hand back properties that fail to parse
	if err := json.Unmarshal([]byte(doc), &props); err != nil {
		return systemProperties{}, fmt.Errorf("the VM's properties: %w", err)
	}
	return props, nil
}

// running reports whether the compute system's VM runs, a system the service lets go of counting as stopped.
func (s hcsSystem) running(ctx context.Context) (bool, error) {
	props, err := s.properties(ctx)
	// Read a system the service lets go of as stopped
	if isNotFound(err) {
		return false, nil
	}
	return props.State == "Running", err
}

// awaitStop waits until the compute system's VM stops or the caller's time runs out, and reports whether it stopped.
func (s hcsSystem) awaitStop(ctx context.Context) (bool, error) {
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	// Look again until the VM stops, a look fails, or the time runs out
	for {
		running, err := s.running(context.WithoutCancel(ctx))
		// Hand back a look that fails
		if err != nil {
			return false, err
		}
		// Finish once the VM stops
		if !running {
			return true, nil
		}
		// Wait for the next look, and report a VM that outlasts the time
		select {
		case <-ctx.Done():
			return false, nil
		case <-tick.C:
		}
	}
}

// grantVMAccess lets the VM of a compute system open a file or folder of its user's.
func grantVMAccess(id, path string) error {
	// Hand back a service out of reach, as on a machine whose Hyper-V platform is off
	if err := procHcsGrantVMAccess.Find(); err != nil {
		return err
	}
	idp, err := wide(id)
	// Hand back an ID the service fails to read
	if err != nil {
		return err
	}
	pathp, err := wide(path)
	// Hand back a path the service fails to read
	if err != nil {
		return err
	}
	r, _, _ := procHcsGrantVMAccess.Call(uintptr(unsafe.Pointer(idp)), uintptr(unsafe.Pointer(pathp)))
	// Name the file the VM stays kept from
	if err := hresult(r); err != nil {
		return fmt.Errorf("let the VM open %s: %w", path, err)
	}
	return nil
}

// isNotFound reports whether an error names a compute system the service lacks.
func isNotFound(err error) bool {
	return errors.Is(err, errSystemNotFound)
}
