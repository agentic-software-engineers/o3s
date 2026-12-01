package proxy

import (
	"crypto/x509"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A host's certificate starts backdated and lasts its full life inside a CA that spans it, and keeps within a CA that is
// younger or ends sooner.
func TestValidityKeepsWithinTheCA(t *testing.T) {
	now := fixture.Now
	tests := map[string]struct {
		ca         x509.Certificate
		start, end time.Time
	}{
		"a CA that spans it":  {x509.Certificate{NotBefore: now.AddDate(-1, 0, 0), NotAfter: now.AddDate(1, 0, 0)}, now.Add(-certBackdate), now.Add(-certBackdate + certLife)},
		"a CA made just now":  {x509.Certificate{NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0)}, now.Add(-time.Hour), now.Add(-time.Hour + certLife)},
		"a CA that ends soon": {x509.Certificate{NotBefore: now.AddDate(-1, 0, 0), NotAfter: now.Add(time.Hour)}, now.Add(-certBackdate), now.Add(time.Hour)},
	}
	// Check each CA on its own
	for name, tt := range tests {
		start, end := validity(now, &tt.ca)
		// Report a time that differs
		if !start.Equal(tt.start) || !end.Equal(tt.end) {
			t.Errorf("%s: validity = %v to %v, want %v to %v", name, start, end, tt.start, tt.end)
		}
	}
}
