// Package clocktest measures a clock against the host's over the round trip of the read that takes it, as a reading
// taken somewhere between a read's start and its end stands on the host's clock anywhere within that span.
package clocktest

import "time"

// Off hands back how far a reading taken between before and after stands outside that span: zero within it, and the
// distance to the nearer end outside it, negative behind the start and positive ahead of the end.
func Off(before, after, read time.Time) time.Duration {
	// Measure a reading outside the round trip from its nearer end
	switch {
	case read.Before(before):
		return read.Sub(before)
	case read.After(after):
		return read.Sub(after)
	}
	return 0
}
