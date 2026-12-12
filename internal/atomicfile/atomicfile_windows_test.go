package atomicfile_test

import (
	"path/filepath"
	"slices"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A file open to its owner alone keeps a protected access list of its owner, the system and the administrators, apart
// from whatever its folder hands down, as Windows' OpenSSH asks of a private key.
func TestWriteKeepsAPrivateFileToItsOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), fixture.Feature)

	err := atomicfile.Write(path, []byte(fixture.Message), 0o600)

	sd, sdErr := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	// Stop when the file's access list stays out of reach
	if err != nil || sdErr != nil {
		t.Fatalf("Write() = %v, access list %v", err, sdErr)
	}
	control, _, _ := sd.Control()
	got, want := trustees(t, sd), owners(t)
	// Require a protected list of the owner, the system and the administrators alone
	if control&windows.SE_DACL_PROTECTED == 0 || !slices.Equal(got, want) {
		t.Errorf("access list protected %t, trustees %v, want protected and %v", control&windows.SE_DACL_PROTECTED != 0, got, want)
	}
}

// trustees lists the SIDs a file's access list grants, sorted.
func trustees(t *testing.T, sd *windows.SECURITY_DESCRIPTOR) []string {
	t.Helper()
	dacl, _, err := sd.DACL()
	// Stop when the access list fails to read
	if err != nil {
		t.Fatalf("DACL() = %v", err)
	}
	var sids []string
	// Name the trustee of every entry
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		// Stop when an entry fails to read
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			t.Fatalf("GetAce(%d) = %v", i, err)
		}
		sids = append(sids, (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String())
	}
	slices.Sort(sids)
	return sids
}

// owners lists the SIDs a private file grants, sorted: this user, the system and the administrators.
func owners(t *testing.T) []string {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	// Stop when the user stays unnamed
	if err != nil {
		t.Fatalf("GetTokenUser() = %v", err)
	}
	sids := []string{u.User.Sid.String(), "S-1-5-18", "S-1-5-32-544"}
	slices.Sort(sids)
	return sids
}
