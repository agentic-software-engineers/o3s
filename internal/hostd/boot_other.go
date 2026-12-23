//go:build !linux

package hostd

// BootID names no boot on a system whose homes start at the user's login alone.
func BootID() string {
	return ""
}
