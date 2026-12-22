//go:build unix

package paths

import (
	"os"
	"syscall"
)

// ownedByUser reports whether a file belongs to the user o3s runs as.
func ownedByUser(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
