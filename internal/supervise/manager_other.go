//go:build !darwin && !linux && !windows

package supervise

// New reports a system outside the ones o3s supervises the host process on.
func New(Service) (Manager, error) {
	return nil, ErrUnsupported
}

// NewLinger reports a system whose service manager starts the host process at the user's login alone.
func NewLinger() (Linger, error) {
	return Linger{}, ErrLoginOnly
}
