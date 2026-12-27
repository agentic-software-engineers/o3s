package grants_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	got, err := again.Resolve(t.Context(), fixture.SignIn, access, nil)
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
	upstream := func(context.Context, grants.Exchange, string) (grants.Answer, error) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
	}

	var wg sync.WaitGroup
	got := make([]string, 8)
	// Ask for the token from many requests at once
	for i := range got {
		wg.Go(func() { got[i], _ = k.Resolve(t.Context(), fixture.SignIn, access, upstream) })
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

	_, err := k.Resolve(t.Context(), fixture.SignIn, access, func(_ context.Context, ex grants.Exchange, refresh string) (grants.Answer, error) {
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

	_, err := k.Resolve(t.Context(), fixture.SignIn, access, func(context.Context, grants.Exchange, string) (grants.Answer, error) {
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

	got, err := k.Resolve(t.Context(), fixture.SignIn, access, func(context.Context, grants.Exchange, string) (grants.Answer, error) {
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
	_, _ = k.Resolve(t.Context(), fixture.SignIn, access, func(context.Context, grants.Exchange, string) (grants.Answer, error) {
		return grants.Answer{}, grants.ErrRejected
	})

	_, err := k.Resolve(t.Context(), fixture.SignIn, access, nil)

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
			_, err := k.Resolve(t.Context(), tt.name, tt.standIn, nil)

			// Require the stand-in turned away for its reason
			if !errors.Is(err, tt.want) {
				t.Errorf("Resolve() = %v, want %v", err, tt.want)
			}
		})
	}
}

// The cage's own refresh gets the grant's latest answer back with fresh stand-ins and their long life, and the
// stand-ins it held before still resolve for the requests under way.
func TestReplayHandsTheCageFreshStandIns(t *testing.T) {
	k, _, _ := aKeep(t)
	access, refresh := aGrant(t, k)

	out, ok, err := k.Replay(fixture.SignIn, refresh)

	m := fields(t, out.Body)
	earlier, resolveErr := k.Resolve(t.Context(), fixture.SignIn, access, nil)
	// Require fresh stand-ins, the long life, and the earlier access stand-in still good
	if !ok || err != nil || !standin.Is(m["access_token"].(string)) || m["access_token"] == access || m["refresh_token"] == refresh ||
		m["expires_in"] != grants.FarLife.Seconds() || resolveErr != nil || earlier != fixture.SignedToken {
		t.Errorf("Replay() = %s, %v, %v, then Resolve() = %q, %v", out.Body, ok, err, earlier, resolveErr)
	}
}

// Every refresh from the cage keeps the stand-ins of the one before alone, so the stand-ins a grant holds stay few.
func TestReplayLetsGoOfStandInsTwoRefreshesOld(t *testing.T) {
	k, _, path := aKeep(t)
	access, refresh := aGrant(t, k)
	out, _, _ := k.Replay(fixture.SignIn, refresh)

	_, _, err := k.Replay(fixture.SignIn, fields(t, out.Body)["refresh_token"].(string))

	_, resolveErr := k.Resolve(t.Context(), fixture.SignIn, access, nil)
	// Require the first stand-ins gone and two refreshes' worth held
	if err != nil || !errors.Is(resolveErr, grants.ErrUnknown) || held(t, path) != 4 {
		t.Errorf("Replay() = %v, then Resolve(first) = %v with %d stand-ins held", err, resolveErr, held(t, path))
	}
}

// held counts the stand-ins the grants in the file issued.
func held(t *testing.T, path string) int {
	t.Helper()
	data, _ := os.ReadFile(path)
	var s struct {
		Grants []struct {
			StandIns map[string]string `json:"standIns"`
		} `json:"grants"`
	}
	// Stop when the file reads as no grants
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("grants file %s: %v", data, err)
	}
	n := 0
	// Count the stand-ins of every grant
	for _, g := range s.Grants {
		n += len(g.StandIns)
	}
	return n
}

// A refresh the host makes itself keeps the stand-ins the cage holds, which now stand in for the new tokens.
func TestResolveKeepsTheStandInsThroughARefresh(t *testing.T) {
	k, c, path := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(time.Hour)

	got, err := k.Resolve(t.Context(), fixture.SignIn, access, func(context.Context, grants.Exchange, string) (grants.Answer, error) {
		return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
	})

	// Require the new token behind the same stand-in, and no stand-in added
	if err != nil || got != fixture.ExchangedToken || held(t, path) != 2 {
		t.Errorf("Resolve() = %q, %v with %d stand-ins held", got, err, held(t, path))
	}
}

// A refresh whose answer lacks an access token fails, and the grant keeps the token it held.
func TestResolveTurnsAwayARefreshWithoutAnAccessToken(t *testing.T) {
	k, c, _ := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(time.Hour)

	_, err := k.Resolve(t.Context(), fixture.SignIn, access, func(context.Context, grants.Exchange, string) (grants.Answer, error) {
		return anAnswer("", fixture.RefreshToken), nil
	})

	// Require the answer turned away and the real refresh token kept
	if !errors.Is(err, grants.ErrMissing) || !slices.Contains(k.Tokens(fixture.SignIn), fixture.PrefixedToken) {
		t.Errorf("Resolve() = %v, tokens %v", err, k.Tokens(fixture.SignIn))
	}
}

// A request that waits for another request's refresh stops once its own context ends.
func TestResolveWaitsForARefreshNoLongerThanItsRequest(t *testing.T) {
	k, c, _ := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(time.Hour)
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_, _ = k.Resolve(context.Background(), fixture.SignIn, access, func(context.Context, grants.Exchange, string) (grants.Answer, error) {
			close(started)
			<-release
			return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
		})
	}()
	<-started
	defer func() {
		close(release)
		<-done
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	_, err := k.Resolve(ctx, fixture.SignIn, access, nil)

	// Require the waiting request to end with its context
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Resolve() = %v, want %v", err, context.DeadlineExceeded)
	}
}

// A refresh hands the endpoint the request's context, so the request's end bounds the refresh too.
func TestResolveRefreshesWithinTheRequestsContext(t *testing.T) {
	k, c, _ := aKeep(t)
	access, _ := aGrant(t, k)
	c.move(time.Hour)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var bounded bool

	_, err := k.Resolve(ctx, fixture.SignIn, access, func(ctx context.Context, _ grants.Exchange, _ string) (grants.Answer, error) {
		_, bounded = ctx.Deadline()
		return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
	})

	// Require the refresh bounded by the request's end
	if err != nil || !bounded {
		t.Errorf("Resolve() = %v, refresh bounded %v", err, bounded)
	}
}

// A change whose file fails to write leaves the grants as they were, so no token goes out that the file lacks.
func TestAFailedWriteLeavesTheGrantsAsTheyWere(t *testing.T) {
	tests := map[string]func(k *grants.Keep, c *clock, access string) error{
		"a key": func(k *grants.Keep, _ *clock, access string) error {
			_, err := k.Keys(access, fixture.KeyField, grants.Answer{Media: "application/json", Body: []byte(`{"` + fixture.KeyField + `":"` + fixture.ExchangedToken + `"}`)})
			return err
		},
		"a refresh": func(k *grants.Keep, c *clock, access string) error {
			c.move(time.Hour)
			_, err := k.Resolve(context.Background(), fixture.SignIn, access, func(context.Context, grants.Exchange, string) (grants.Answer, error) {
				return anAnswer(fixture.ExchangedToken, fixture.RefreshToken), nil
			})
			return err
		},
	}
	// Fail each change on a file that cannot be written
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			k, c, path := aKeep(t)
			access, _ := aGrant(t, k)
			_ = os.Remove(path)
			_ = os.Mkdir(path, 0o700)

			err := change(k, c, access)

			// Require the change failed and its token nowhere in the grants
			if err == nil || slices.Contains(k.Tokens(fixture.SignIn), fixture.ExchangedToken) {
				t.Errorf("change = %v, tokens %v", err, k.Tokens(fixture.SignIn))
			}
		})
	}
}

// A revoke from the cage drops the grant at once.
func TestRevokeDropsTheGrant(t *testing.T) {
	k, _, _ := aKeep(t)
	access, refresh := aGrant(t, k)

	dropped, err := k.Revoke(fixture.SignIn, "token="+refresh)

	_, resolveErr := k.Resolve(t.Context(), fixture.SignIn, access, nil)
	// Require the grant gone
	if !dropped || err != nil || !errors.Is(resolveErr, grants.ErrUnknown) {
		t.Errorf("Revoke() = %v, %v, then Resolve() = %v", dropped, err, resolveErr)
	}
}

// A revoke for one sign-in leaves the grants of every other sign-in alone, whichever stand-ins its text holds.
func TestRevokeLeavesTheGrantsOfOtherSignIns(t *testing.T) {
	k, _, _ := aKeep(t)
	access, refresh := aGrant(t, k)

	dropped, err := k.Revoke(fixture.VerifiedSignIn, "token="+refresh)

	got, resolveErr := k.Resolve(t.Context(), fixture.SignIn, access, nil)
	// Require nothing dropped and the grant still good
	if dropped || err != nil || resolveErr != nil || got != fixture.SignedToken {
		t.Errorf("Revoke() = %v, %v, then Resolve() = %q, %v", dropped, err, got, resolveErr)
	}
}

// An answer whose access token never came buys no grant, as the cage would hold nothing to stand in for it.
func TestGrantTurnsAwayAnAnswerWithoutAnAccessToken(t *testing.T) {
	k, c, path := aKeep(t)

	_, err := k.Grant(fixture.SignIn, grants.Exchange{}, anAnswer("", fixture.PrefixedToken))

	// Require the answer turned away and no grant kept
	if !errors.Is(err, grants.ErrMissing) || grants.SignedIn(path, fixture.SignIn, c.now()) {
		t.Errorf("Grant() = %v, want ErrMissing and no grant", err)
	}
}

// Every key a grant mints keeps the stand-ins of the key before alone, so the stand-ins a grant holds stay few however
// often the cage mints a key.
func TestKeysLetsGoOfKeyStandInsTwoMintsOld(t *testing.T) {
	k, _, path := aKeep(t)
	access, _ := aGrant(t, k)
	keyed := grants.Answer{Media: "application/json", Body: []byte(`{"` + fixture.KeyField + `":"` + fixture.TokenValue + `"}`)}
	out, _ := k.Keys(access, fixture.KeyField, keyed)
	_, _ = k.Keys(access, fixture.KeyField, keyed)

	_, err := k.Keys(access, fixture.KeyField, keyed)

	_, resolveErr := k.Resolve(t.Context(), fixture.SignIn, fields(t, out)[fixture.KeyField].(string), nil)
	// Require the first key's stand-in gone and two keys' worth held beside the grant's own
	if err != nil || !errors.Is(resolveErr, grants.ErrUnknown) || held(t, path) != 4 {
		t.Errorf("Keys() = %v, then Resolve(first key) = %v with %d stand-ins held", err, resolveErr, held(t, path))
	}
}

// A key endpoint's answer goes to the cage only with a stand-in in its declared field, and only for a stand-in the
// home issued.
func TestKeysTurnsAwayWhatItCannotStandInFor(t *testing.T) {
	k, _, _ := aKeep(t)
	access, _ := aGrant(t, k)
	keyed := grants.Answer{Media: "application/json", Body: []byte(`{"` + fixture.KeyField + `":"` + fixture.TokenValue + `"}`)}
	tests := map[string]struct {
		standIn string
		answer  grants.Answer
		want    error
	}{
		"without the declared field": {access, grants.Answer{Media: "application/json", Body: []byte(`{"name":"` + fixture.Feature + `"}`)}, grants.ErrMissing},
		"with the field empty":       {access, grants.Answer{Media: "application/json", Body: []byte(`{"` + fixture.KeyField + `":""}`)}, grants.ErrMissing},
		"for an unknown stand-in":    {fixture.StandIn, keyed, grants.ErrUnknown},
	}
	// Take every answer
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			out, err := k.Keys(tt.standIn, fixture.KeyField, tt.answer)

			// Require the answer turned away for its reason
			if !errors.Is(err, tt.want) || out != nil {
				t.Errorf("Keys() = %s, %v, want %v", out, err, tt.want)
			}
		})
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
