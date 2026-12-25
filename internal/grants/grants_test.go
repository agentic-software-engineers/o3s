package grants_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// clock is a test's time, which a test moves on.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

// now tells the clock's time.
func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// move sets the clock forward.
func (c *clock) move(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// aKeep opens a keep in a fresh folder under a clock at the fixture's moment, and hands back its file too.
func aKeep(t *testing.T) (*grants.Keep, *clock, string) {
	t.Helper()
	c := &clock{t: fixture.Now}
	path := filepath.Join(t.TempDir(), "state", grants.File)
	k, err := grants.Open(path, c.now)
	// Stop when the keep fails to open
	if err != nil {
		t.Fatalf("Setup: Open() = %v", err)
	}
	return k, c, path
}

// anAnswer is a token endpoint's JSON answer with an access token and a refresh token, which last an hour.
func anAnswer(access, refresh string) grants.Answer {
	body, _ := json.Marshal(map[string]any{"access_token": access, "refresh_token": refresh, "expires_in": 3600, "token_type": "Bearer"})
	return grants.Answer{Media: "application/json", Body: body}
}

// fields reads a JSON answer's fields.
func fields(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	// Stop when the answer reads as no JSON
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("answer %s: %v", body, err)
	}
	return m
}

// aGrant signs in once, for an hour, and hands back the access and refresh stand-ins the cage holds.
func aGrant(t *testing.T, k *grants.Keep) (string, string) {
	t.Helper()
	out, err := k.Grant(fixture.SignIn, grants.Exchange{ClientID: fixture.Feature}, anAnswer(fixture.SignedToken, fixture.PrefixedToken))
	// Stop when the grant fails
	if err != nil {
		t.Fatalf("Setup: Grant() = %v", err)
	}
	m := fields(t, out)
	return m["access_token"].(string), m["refresh_token"].(string)
}

// A new grant hands the cage a stand-in for each token, shaped like it, with the stand-ins' long life.
func TestGrantHandsBackStandInsShapedLikeTheTokens(t *testing.T) {
	k, _, _ := aKeep(t)

	out, err := k.Grant(fixture.SignIn, grants.Exchange{}, anAnswer(fixture.SignedToken, fixture.PrefixedToken))

	// Stop when the grant fails
	if err != nil {
		t.Fatalf("Grant() = %v", err)
	}
	m := fields(t, out)
	access, refresh := m["access_token"].(string), m["refresh_token"].(string)
	// Require stand-ins in the tokens' shapes, the long life, and the type as it came
	if !standin.Is(access) || !strings.HasPrefix(access, fixture.SignedTokenParts[:20]) || !standin.Is(refresh) || !strings.HasPrefix(refresh, fixture.TokenPrefix) ||
		m["expires_in"] != grants.FarLife.Seconds() || m["token_type"] != "Bearer" {
		t.Errorf("Grant() = %s", out)
	}
}

// A grant's file stays open to its owner alone and holds the grant for the next process.
func TestGrantWritesAFileTheNextProcessReads(t *testing.T) {
	k, c, path := aKeep(t)
	access, _ := aGrant(t, k)

	again, err := grants.Open(path, c.now)

	// Stop when the file fails to read
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	info, _ := os.Stat(path)
	got, err := again.Resolve(fixture.SignIn, access, nil)
	// Require the owner alone to read the file, and the token back from it
	if info.Mode().Perm() != 0o600 || err != nil || got != fixture.SignedToken {
		t.Errorf("file mode %v, Resolve() = %q, %v", info.Mode().Perm(), got, err)
	}
}

// Requests that find a token due at once share one refresh, and every one of them takes the new token.
func TestResolveRefreshesADueTokenOnceForEveryRequest(t *testing.T) {
	k, c, _ := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(time.Hour)
	var calls atomic.Int32
	upstream := func(grants.Exchange, string) (grants.Answer, error) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
	}

	var wg sync.WaitGroup
	got := make([]string, 8)
	// Ask for the token from many requests at once
	for i := range got {
		wg.Go(func() { got[i], _ = k.Resolve(fixture.SignIn, access, upstream) })
	}
	wg.Wait()

	// Require one refresh and the new token for every request
	if calls.Load() != 1 || strings.Count(strings.Join(got, " "), fixture.ExchangedToken) != len(got) {
		t.Errorf("%d refreshes, tokens %q", calls.Load(), got)
	}
}

// A refresh hands the endpoint the grant's real refresh token and what the sign-in bought it with.
func TestResolveRefreshesWithTheRealRefreshToken(t *testing.T) {
	k, c, _ := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(time.Hour)
	var asked grants.Exchange
	var sent string

	_, err := k.Resolve(fixture.SignIn, access, func(ex grants.Exchange, refresh string) (grants.Answer, error) {
		asked, sent = ex, refresh
		return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
	})

	// Require the real refresh token and the client's id
	if err != nil || sent != fixture.PrefixedToken || asked.ClientID != fixture.Feature {
		t.Errorf("Resolve() = %v, refreshed with %q and %+v", err, sent, asked)
	}
}

// A rotated refresh token is in the file by the time the new access token goes out.
func TestResolveWritesTheRotationBeforeTheTokenGoesOut(t *testing.T) {
	k, c, path := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(time.Hour)

	_, err := k.Resolve(fixture.SignIn, access, func(grants.Exchange, string) (grants.Answer, error) {
		return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
	})

	data, _ := os.ReadFile(path)
	// Require the rotated refresh token in the file
	if err != nil || !strings.Contains(string(data), fixture.RefreshToken) || strings.Contains(string(data), fixture.PrefixedToken) {
		t.Errorf("Resolve() = %v, file holds %s", err, data)
	}
}

// A token found long past its end, as after a suspend, is refreshed rather than turned away.
func TestResolveRefreshesATokenPastItsEnd(t *testing.T) {
	k, c, _ := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(30 * 24 * time.Hour)

	got, err := k.Resolve(fixture.SignIn, access, func(grants.Exchange, string) (grants.Answer, error) {
		return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
	})

	// Require the new token
	if err != nil || got != fixture.ExchangedToken {
		t.Errorf("Resolve() = %q, %v", got, err)
	}
}

// A refresh the endpoint turns away for good ends the grant, so the cage signs in again.
func TestResolveEndsAGrantWhoseRefreshIsTurnedAway(t *testing.T) {
	k, c, path := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(time.Hour)
	_, _ = k.Resolve(fixture.SignIn, access, func(grants.Exchange, string) (grants.Answer, error) {
		return grants.Answer{}, grants.ErrRejected
	})

	_, err := k.Resolve(fixture.SignIn, access, nil)

	// Require the grant ended and the sign-in out
	if !errors.Is(err, grants.ErrEnded) || grants.SignedIn(path, fixture.SignIn, c.now()) {
		t.Errorf("Resolve() = %v, want ErrEnded", err)
	}
}

// A stand-in the home never issued, or one of another sign-in, resolves to nothing.
func TestResolveTurnsAwayAStandInItCannotVouchFor(t *testing.T) {
	k, _, _ := aKeep(t)
	access, _ := aGrant(t, k)
	tests := map[string]struct {
		name, standIn string
		want          error
	}{
		"unknown":         {fixture.SignIn, fixture.StandIn, grants.ErrUnknown},
		"another sign-in": {fixture.VerifiedSignIn, access, grants.ErrForeign},
	}
	// Resolve every stand-in
	for label, tt := range tests {
		t.Run(label, func(t *testing.T) {
			_, err := k.Resolve(tt.name, tt.standIn, nil)

			// Require the stand-in turned away for its reason
			if !errors.Is(err, tt.want) {
				t.Errorf("Resolve() = %v, want %v", err, tt.want)
			}
		})
	}
}

// The cage's own refresh gets the grant's latest answer back with the stand-ins it holds and their long life.
func TestReplayHandsBackTheCurrentStandIns(t *testing.T) {
	k, _, _ := aKeep(t)
	access, refresh := aGrant(t, k)

	out, ok, err := k.Replay(fixture.SignIn, refresh)

	m := fields(t, out.Body)
	// Require the stand-ins the cage holds and the long life
	if !ok || err != nil || m["access_token"] != access || m["refresh_token"] != refresh || m["expires_in"] != grants.FarLife.Seconds() {
		t.Errorf("Replay() = %s, %v, %v", out, ok, err)
	}
}

// A revoke from the cage drops the grant at once.
func TestRevokeDropsTheGrant(t *testing.T) {
	k, _, _ := aKeep(t)
	access, refresh := aGrant(t, k)

	dropped, err := k.Revoke("token=" + refresh)

	_, resolveErr := k.Resolve(fixture.SignIn, access, nil)
	// Require the grant gone
	if !dropped || err != nil || !errors.Is(resolveErr, grants.ErrUnknown) {
		t.Errorf("Revoke() = %v, %v, then Resolve() = %v", dropped, err, resolveErr)
	}
}

// The answer of an endpoint that mints a key hands the declared field back as a stand-in, and leaves every other
// field as it came, a nested one of the same name and every other key-like field included.
func TestKeysStandInForTheDeclaredFieldAlone(t *testing.T) {
	k, _, _ := aKeep(t)
	access, _ := aGrant(t, k)
	body := `{"` + fixture.KeyField + `": "` + fixture.TokenValue + `", "api_key": "` + fixture.TokenValue + `", "data": {"` + fixture.KeyField + `": "` + fixture.TokenValue + `"}, "key_count": 1}`

	out, err := k.Keys(access, fixture.KeyField, grants.Answer{Media: "application/json", Body: []byte(body)})

	m := fields(t, out)
	// Require a stand-in for the declared field alone
	if err != nil || !standin.Is(m[fixture.KeyField].(string)) || m["api_key"] != fixture.TokenValue ||
		m["data"].(map[string]any)[fixture.KeyField] != fixture.TokenValue || m["key_count"] != float64(1) {
		t.Errorf("Keys() = %s, %v", out, err)
	}
}

// A token endpoint's answer hands back stand-ins for the grant fields the standards define at its top alone, and
// leaves a nested grant field and every other key-like field as it came.
func TestGrantStandsInForTheGrantFieldsAlone(t *testing.T) {
	k, _, _ := aKeep(t)
	body := `{"access_token": "` + fixture.ExchangedToken + `", "session_key": "` + fixture.TokenValue + `", "client_secret": "` + fixture.TokenValue + `", "user": {"access_token": "` + fixture.TokenValue + `"}}`

	out, err := k.Grant(fixture.SignIn, grants.Exchange{}, grants.Answer{Media: "application/json", Body: []byte(body)})

	m := fields(t, out)
	// Require the top-level access token standing in and every other field as it came
	if err != nil || !standin.Is(m["access_token"].(string)) || m["session_key"] != fixture.TokenValue || m["client_secret"] != fixture.TokenValue ||
		m["user"].(map[string]any)["access_token"] != fixture.TokenValue {
		t.Errorf("Grant() = %s, %v", out, err)
	}
}

// A form-encoded answer keeps its pairs in their order, each token standing in.
func TestGrantStandsInForTheTokensOfAForm(t *testing.T) {
	k, _, _ := aKeep(t)
	body := "access_token=" + fixture.ExchangedToken + "&scope=repo&expires_in=3600"

	out, err := k.Grant(fixture.SignIn, grants.Exchange{}, grants.Answer{Media: "application/x-www-form-urlencoded", Body: []byte(body)})

	pairs := strings.Split(string(out), "&")
	// Require the pairs in order, the token standing in and the long life
	if err != nil || len(pairs) != 3 || !standin.Is(strings.TrimPrefix(pairs[0], "access_token=")) || pairs[1] != "scope=repo" || pairs[2] != "expires_in=31536000" {
		t.Errorf("Grant(form) = %s, %v", out, err)
	}
}

// Under passthrough the keep holds a hash of each token, never the token, until the answer's life ends.
func TestNoteKeepsTheHashesOfTheTokensAlone(t *testing.T) {
	k, c, path := aKeep(t)

	err := k.Note(fixture.VerifiedSignIn, anAnswer(fixture.SignedToken, fixture.PrefixedToken))

	data, _ := os.ReadFile(path)
	held := k.Holds(fixture.VerifiedSignIn, fixture.SignedToken)
	c.move(time.Hour)
	ended := k.Holds(fixture.VerifiedSignIn, fixture.SignedToken)
	// Require no token in the file, the hash held, and gone at the answer's end
	if err != nil || strings.Contains(string(data), fixture.SignedToken) || !held || ended {
		t.Errorf("Note() = %v, held %v, after the end %v, file %s", err, held, ended, data)
	}
}

// Pruning keeps grants for a sign-in with stand-ins and hashes for one under passthrough, and drops the rest.
func TestPruneKeepsWhatEachModeAllows(t *testing.T) {
	k, c, path := aKeep(t)
	_, _ = aGrant(t, k)
	_ = k.Note(fixture.VerifiedSignIn, anAnswer(fixture.SignedToken, fixture.PrefixedToken))

	err := k.Prune(map[string]grants.Mode{fixture.SignIn: grants.Passthrough, fixture.VerifiedSignIn: grants.Passthrough})

	// Require the grant gone and the hashes kept
	if err != nil || grants.SignedIn(path, fixture.SignIn, c.now()) || !grants.SignedIn(path, fixture.VerifiedSignIn, c.now()) {
		t.Errorf("Prune() = %v", err)
	}
}

// Find names every stand-in a text holds with the sign-in that issued it, and an unknown one by its core alone.
func TestFindNamesTheSignInOfEveryStandIn(t *testing.T) {
	k, _, _ := aKeep(t)
	access, _ := aGrant(t, k)

	got := k.Find("Bearer " + access + " " + fixture.StandIn)

	// Require the grant's stand-in named and the unknown one without a sign-in
	if len(got) != 2 || got[0].Text != access || got[0].Name != fixture.SignIn || got[1].Text != fixture.StandIn || got[1].Name != "" {
		t.Errorf("Find() = %+v", got)
	}
}
