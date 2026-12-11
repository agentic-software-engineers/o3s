package atomicfile

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// tries is how many random names a new file takes before it gives up, as os.CreateTemp tries.
const tries = 10000

// createTemp makes a new file in a folder, named by the prefix and a random suffix. A file the mode keeps to its owner
// comes into being with a protected access list of its owner, the system and the administrators, as Windows' OpenSSH
// asks of a private key, apart from whatever the folder hands down.
func createTemp(dir, prefix string, perm os.FileMode) (*os.File, error) {
	// Let a file open to others take what its folder hands down
	if perm&0o077 != 0 {
		return os.CreateTemp(dir, prefix+"*")
	}
	sa, err := ownerOnly()
	// Hand back an access list that fails to form
	if err != nil {
		return nil, err
	}
	// Try random names until one is free
	for range tries {
		name := filepath.Join(dir, prefix+rand.Text())
		path, err := windows.UTF16PtrFromString(name)
		// Hand back a name the system fails to read
		if err != nil {
			return nil, err
		}
		h, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE, 0, sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
		// Take the next name where this one is taken
		if errors.Is(err, windows.ERROR_FILE_EXISTS) {
			continue
		}
		// Hand back a folder that refuses a new file
		if err != nil {
			return nil, &os.PathError{Op: "createtemp", Path: name, Err: err}
		}
		return os.NewFile(uintptr(h), name), nil
	}
	return nil, &os.PathError{Op: "createtemp", Path: filepath.Join(dir, prefix+"*"), Err: os.ErrExist}
}

// ownerOnly is the security of a file kept to this user, the system and the administrators, with a protected access
// list that takes nothing its folder hands down.
func ownerOnly() (*windows.SecurityAttributes, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	// Hand back a user the token keeps to itself
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + u.User.Sid.String() + ")(A;;FA;;;SY)(A;;FA;;;BA)")
	// Hand back a security descriptor that fails to form
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return sa, nil
}
