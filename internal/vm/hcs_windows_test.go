package vm

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

// A machine whose Hyper-V platform is off learns which Windows editions carry the platform and that Windows Home lacks
// it.
func TestNoHyperVNamesTheEditionsThatCarryIt(t *testing.T) {
	msg := ErrNoHyperV.Error()

	// Require every edition that carries the platform and the one that lacks it
	for _, edition := range []string{"Education", "Enterprise", "Pro", "Server", "Windows Home lacking it"} {
		// Report an edition the message leaves out
		if !strings.Contains(msg, edition) {
			t.Errorf("ErrNoHyperV = %q, want it to name %q", msg, edition)
		}
	}
}

// A call's HRESULT reads the same whatever the upper half of its register holds, a missing compute system as missing.
func TestHresultReadsTheRegistersLowerHalf(t *testing.T) {
	upper := ^uintptr(0) &^ 0xffffffff

	missing, ok, denied := hresult(upper|0xc037010e), hresult(upper), hresult(upper|0x80070005)

	// Require the missing system, success and the Win32 code each read as themselves
	if !isNotFound(missing) || ok != nil || !errors.Is(denied, syscall.Errno(5)) {
		t.Errorf("hresult() = %v, %v, %v, want a missing system, nil and access denied", missing, ok, denied)
	}
}

// A failed call names its HRESULT beside the system's words, so two codes of the same words tell apart.
func TestHresultNamesItsCode(t *testing.T) {
	err := hresult(0xc037010e)

	// Require the code in the error's words
	if err == nil || !strings.Contains(err.Error(), "0xc037010e") {
		t.Errorf("hresult() = %v, want its code 0xc037010e named", err)
	}
}
