//go:build !windows

package supervise

// BindChildren leaves the process as it is, on a system whose service manager ends a service's whole tree itself.
func BindChildren() error {
	return nil
}
