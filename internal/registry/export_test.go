package registry

import "time"

// SetReadWait sets how long one read of a store takes at most for one test, and hands back what restores it.
func SetReadWait(d time.Duration) func() {
	was := readWait
	readWait = d
	return func() { readWait = was }
}
