//go:build !darwin && !linux && !windows

package supervise

// New reports a system outside the ones o3s supervises the host process on.
func New(Service) (Manager, error) {
	return nil, ErrUnsupported
}
