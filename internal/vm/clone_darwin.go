package vm

import "golang.org/x/sys/unix"

// cloneFile makes a new file that shares every block of the source, as APFS clones a file, and leaves none behind
// where the filesystem keeps each file's blocks apart.
func cloneFile(src, dst string) error {
	return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW)
}
