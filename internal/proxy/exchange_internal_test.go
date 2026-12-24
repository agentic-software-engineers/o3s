package proxy

import (
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A stand-in counts under the entry that bought its token alone, and for the secret that bought it.
func TestExchangesKeepAStandInWithItsEntryAndSecret(t *testing.T) {
	e := newExchanges(time.Now)
	marker, err := e.add(fixture.Host, fixture.TokenValue, fixture.ExchangedToken, time.Time{})
	// Stop when the stand-in fails to draw
	if err != nil {
		t.Fatalf("Setup: add = %v", err)
	}

	own, other, changed := e.live(fixture.Host, fixture.TokenValue), e.live(fixture.OtherHost, fixture.TokenValue), e.live(fixture.Host, fixture.SecretValue)

	// Require the pair under its own entry and secret, and nothing elsewhere
	if len(own) != 2 || own[0] != marker || own[1] != fixture.ExchangedToken || len(other) != 0 || len(changed) != 0 {
		t.Errorf("live = own %q, other entry %q, changed secret %q, want the pair under its own entry alone", own, other, changed)
	}
}

// A stand-in bought with a secret the entry no longer binds stays gone once the secret comes back.
func TestExchangesDropTheStandInsOfAChangedSecret(t *testing.T) {
	e := newExchanges(time.Now)
	_, _ = e.add(fixture.Host, fixture.TokenValue, fixture.ExchangedToken, time.Time{})
	e.keep(fixture.Host, []string{fixture.SecretValue})

	got := e.live(fixture.Host, fixture.TokenValue)

	// Require no stand-in left
	if len(got) != 0 {
		t.Errorf("live = %q, want none", got)
	}
}

// An entry keeps its newest stand-ins up to the limit.
func TestExchangesKeepTheNewestStandIns(t *testing.T) {
	e := newExchanges(time.Now)
	first, _ := e.add(fixture.Host, fixture.TokenValue, fixture.ExchangedToken, time.Time{})
	// Add one more stand-in than the entry keeps
	for range maxStandIns {
		_, _ = e.add(fixture.Host, fixture.TokenValue, fixture.RefreshToken, time.Time{})
	}

	got := e.live(fixture.Host, fixture.TokenValue)

	// Require the limit, without the oldest
	if len(got) != 2*maxStandIns || got[len(got)-2] == first {
		t.Errorf("live holds %d stand-ins, the oldest %q, want %d without %q", len(got)/2, got[len(got)-2], maxStandIns, first)
	}
}

// The stand-in of an access token ends with its lifetime.
func TestExchangesEndAStandInWithItsToken(t *testing.T) {
	clock := fixture.Now
	e := newExchanges(func() time.Time { return clock })
	_, _ = e.add(fixture.Host, fixture.TokenValue, fixture.ExchangedToken, clock.Add(defaultTokenLife))
	clock = clock.Add(defaultTokenLife)

	got := e.live(fixture.Host, fixture.TokenValue)

	// Require no stand-in left
	if len(got) != 0 {
		t.Errorf("live = %q, want none", got)
	}
}

// The stand-ins of every secret an entry still binds stay, whichever secret a request reads them for.
func TestExchangesKeepTheStandInsOfEverySecretTheEntryBinds(t *testing.T) {
	e := newExchanges(time.Now)
	_, _ = e.add(fixture.Host, fixture.TokenValue, fixture.ExchangedToken, time.Time{})
	_, _ = e.add(fixture.Host, fixture.SecretValue, fixture.RefreshToken, time.Time{})
	e.keep(fixture.Host, []string{fixture.TokenValue, fixture.SecretValue})
	e.live(fixture.Host, fixture.SecretValue)

	got := e.live(fixture.Host, fixture.TokenValue)

	// Require the first secret's stand-in still in place
	if len(got) != 2 || got[1] != fixture.ExchangedToken {
		t.Errorf("live = %q, want the stand-in of %s", got, fixture.ExchangedToken)
	}
}
