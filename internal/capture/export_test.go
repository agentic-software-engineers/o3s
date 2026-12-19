package capture

import "time"

// SetFlowIdle sets how long a UDP flow may stay quiet for one test, and hands back what restores it.
func SetFlowIdle(d time.Duration) func() {
	was := flowIdle
	flowIdle = d
	return func() { flowIdle = was }
}
