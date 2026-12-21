package release

import "golang.org/x/sys/windows"

// hide marks a file hidden, so an old binary a running process keeps stays out of the folder's listing.
func hide(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	// Hand back a name the system fails to read
	if err != nil {
		return err
	}
	return windows.SetFileAttributes(p, windows.FILE_ATTRIBUTE_HIDDEN)
}
