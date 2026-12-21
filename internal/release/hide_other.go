//go:build !windows

package release

// hide leaves a file as it is on a system whose updates keep no old binary.
func hide(string) error {
	return nil
}
