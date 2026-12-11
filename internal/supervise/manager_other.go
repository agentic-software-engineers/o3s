//go:build !darwin && !linux

package supervise

// New reports a system whose host process arrives with its VM driver.
func New(Service) (Manager, error) {
	return nil, ErrUnsupported
}
