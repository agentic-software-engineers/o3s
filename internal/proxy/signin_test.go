package proxy_test

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// revokePath is the path of the fixture's revocation endpoint.
const revokePath = "/oauth/revoke"

// apiPath is where the host serves its API, which takes the access token.
const apiPath = "/v1/messages"

// inference is the API's answer: model output whose key, token and secret fields at every depth belong to the model and
// its tools.
const inference = `{"api_key":"` + fixture.TokenValue + `","content":[{"type":"tool_use","input":{"api_key":"` + fixture.TokenValue +
	`","access_token":"` + fixture.TokenValue + `","client_secret":"` + fixture.TokenValue + `"}}],"next_page_token":"` + fixture.TokenValue + `"}`

// minted is the answer of the endpoint that mints a key, the key in the declared field beside fields of its own.
const minted = `{"` + fixture.KeyField + `":"` + fixture.TokenValue + `","name":"` + fixture.Feature + `","data":{"` + fixture.KeyField + `":"` + fixture.ExchangedToken + `"}}`

// exchangePath is a path on the token endpoint's host other than the endpoint itself.
const exchangePath = "/oauth/session"

// tokenExchange is the grant type of a request that trades a token for another, as RFC 8693 section 2.1 names it.
const tokenExchange = "urn:ietf:params:oauth:grant-type:token-exchange"

// canned is an answer a test sets for a path: its media type, none where it is empty, and its body.
type canned struct {
	media string
	body  string
}

// authorizer is a token endpoint that hands out the fixture's tokens for a code, and new ones for its refresh token,
// counting the refreshes it answers. A path the test sets an answer for gets that answer.
type authorizer struct {
	life      int
	answers   map[string]canned
	refreshes atomic.Int32
	reject    atomic.Bool
	down      atomic.Bool
}

// serve answers the token endpoint, and every other path with its status alone.
func (a *authorizer) serve(w http.ResponseWriter, r *http.Request) {
	at := strings.TrimSuffix(strings.ToLower(path.Clean(r.URL.Path)), "/")
	// Answer a path the test sets an answer for with that answer
	if c, ok := a.answers[at]; ok {
		w.Header()["Content-Type"] = nil
		// Name the media type the test sets
		if c.media != "" {
			w.Header().Set("Content-Type", c.media)
		}
		_, _ = io.WriteString(w, c.body)
		return
	}
	// Answer the API and the key endpoint with their own answers, and every other path but the token endpoint with its
	// status alone
	switch at {
	case apiPath:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, inference)
		return
	case fixture.KeyPath:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, minted)
		return
	case fixture.EndpointPath:
	default:
		return
	}
	_ = r.ParseForm()
	w.Header().Set("Content-Type", "application/json")
	// Answer a refresh with new tokens, or turn its refresh token away
	if r.PostForm.Get("grant_type") == "refresh_token" {
		a.refreshes.Add(1)
		// Fail the refresh for now where the test asks for it
		if a.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		// Turn the refresh token away where the test asks for it
		if a.reject.Load() || r.PostForm.Get("refresh_token") != fixture.PrefixedToken {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": fixture.ExchangedToken, "refresh_token": fixture.PrefixedToken, "expires_in": 3600})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"access_token": fixture.SignedToken, "refresh_token": fixture.PrefixedToken, "id_token": fixture.SignedToken, "expires_in": a.life, "token_type": "Bearer"})
}

// signedIn is a proxy whose listed host is a sign-in's token endpoint and binds the sign-in in its Authorization
// header, with its keep of grants.
type signedIn struct {
	intercept
	auth  *authorizer
	keep  *grants.Keep
	grant string
}

// signInSetup is what a test's sign-in runs under, with the answers it sets for paths of the host.
type signInSetup struct {
	life        int
	passthrough bool
	unbound     bool
	methods     []string
	answers     map[string]canned
}

// signingIn starts a proxy for the setup with a token endpoint behind it.
func signingIn(t *testing.T, setup signInSetup) signedIn {
	t.Helper()
	a := &authorizer{life: setup.life, answers: setup.answers}
	s, got := recording(t, a.serve)
	ca, roots := certtest.CA(t)
	upstreamRoots := x509.NewCertPool()
	upstreamRoots.AddCert(s.Certificate())
	u := newUpstreams()
	u.route(fixture.Port, s)
	var log, file bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&syncWriter{w: &log}, nil))
	rec := audit.New(audit.Options{Log: logger, File: &syncWriter{w: &file}, OCSF: func() bool { return true }})
	path := filepath.Join(t.TempDir(), grants.File)
	keep, err := grants.Open(path, time.Now)
	// Stop when the keep fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	binding := proxy.Secret{Name: fixture.SignIn, SignIn: true, Passthrough: setup.passthrough, Sites: []string{proxy.Header + ":Authorization"}, Methods: setup.methods}
	p := proxy.New(proxy.Options{
		Policy:    (&config.Config{Hosts: []config.Host{listed(fixture.Port)}}).In(config.Run),
		Dial:      u.dial,
		Resolver:  u,
		Log:       logger,
		Audit:     rec.In(config.Run),
		CA:        &ca,
		Roots:     upstreamRoots,
		MarkerKey: fixture.MarkerKey,
		Secrets: func(string) []proxy.Secret {
			// Leave the sign-in unbound where the test asks
			if setup.unbound {
				return nil
			}
			return []proxy.Secret{binding}
		},
		SignIns: func() []proxy.SignIn {
			return []proxy.SignIn{{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Revoke: fixture.RevokeEndpoint, Keys: []config.KeyEndpoint{{URL: fixture.KeyEndpoint, Field: fixture.KeyField}}, Passthrough: setup.passthrough}}
		},
		Grants: keep,
	})
	t.Cleanup(func() { _ = p.Close() })
	c := client(t, p)
	c.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	return signedIn{proxy: p, up: u, roots: roots, hostRoots: upstreamRoots, ca: ca.Leaf, client: c, got: got, log: &log, file: &file, auth: a, keep: keep, grant: path}
}

// signIn sends the code exchange the cage's tool sends and hands back the answer the cage read.
func (s signedIn) signIn(t *testing.T) map[string]any {
	t.Helper()
	form := url.Values{"grant_type": {"authorization_code"}, "code": {"code"}, "client_id": {fixture.Feature}}
	status, _, body := send(t, s.client, http.MethodPost, hostURL(fixture.EndpointPath), formHeader(), form.Encode())
	first(t, s.got)
	var answer map[string]any
	// Stop when the answer fails to read as JSON
	if err := json.Unmarshal([]byte(body), &answer); status != http.StatusOK || err != nil {
		t.Fatalf("Setup: sign-in = %d %q, %v", status, body, err)
	}
	return answer
}

// formHeader is the header of a form-encoded request.
func formHeader() http.Header {
	return http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
}

// bearerOf is a header that carries the token as a bearer token.
func bearerOf(token string) http.Header {
	return http.Header{"Authorization": {"Bearer " + token}}
}

// The code exchange's answer reaches the cage with a stand-in shaped like each token, and the real tokens stay on the
// host.
func TestProxyHandsTheCageStandInsForASignIn(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})

	answer := s.signIn(t)

	raw, _ := json.Marshal(answer)
	// Require stand-ins alone, the access token's claims kept
	if strings.Contains(string(raw), fixture.SignedToken) || strings.Contains(string(raw), fixture.PrefixedToken) ||
		!standin.Is(answer["access_token"].(string)) || !strings.HasPrefix(answer["access_token"].(string), strings.Split(fixture.SignedToken, ".")[0]+".") {
		t.Errorf("cage read %s, want stand-ins shaped like the tokens", raw)
	}
}

// The access token's stand-in reaches a host that binds the sign-in as the real token.
func TestProxySwapsASignInsStandInIntoItsHeader(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	access := s.signIn(t)["access_token"].(string)

	status, _, _ := send(t, s.client, http.MethodGet, hostURL(apiPath), bearerOf(access), "")

	// Require the host to read the real token
	if got := first(t, s.got).Header.Get("Authorization"); status != http.StatusOK || got != "Bearer "+fixture.SignedToken {
		t.Errorf("GET = %d, host read %q, want the real token", status, got)
	}
}

// The cage's own refresh is answered on the host with fresh stand-ins, and the token endpoint never hears of it.
func TestProxyAnswersTheCagesRefreshItself(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	answer := s.signIn(t)
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {answer["refresh_token"].(string)}, "client_id": {fixture.Feature}}

	status, _, body := send(t, s.client, http.MethodPost, hostURL(fixture.EndpointPath), formHeader(), form.Encode())

	var got map[string]any
	_ = json.Unmarshal([]byte(body), &got)
	access, _ := got["access_token"].(string)
	// Require fresh stand-ins and no refresh upstream
	if status != http.StatusOK || !standin.Is(access) || access == answer["access_token"] || got["refresh_token"] == answer["refresh_token"] || s.auth.refreshes.Load() != 0 {
		t.Errorf("refresh = %d %s with %d refreshes upstream, want fresh stand-ins", status, body, s.auth.refreshes.Load())
	}
}

// A request that finds the real token due refreshes it upstream with the real refresh token, and carries the new one.
func TestProxyRefreshesADueTokenOnUse(t *testing.T) {
	s := signingIn(t, signInSetup{life: 60})
	access := s.signIn(t)["access_token"].(string)

	status, _, _ := send(t, s.client, http.MethodGet, hostURL(apiPath), bearerOf(access), "")

	refresh := first(t, s.got)
	api := first(t, s.got)
	// Require one refresh with the real refresh token, then the new access token
	if status != http.StatusOK || !strings.Contains(refresh.Body, url.QueryEscape(fixture.PrefixedToken)) || api.Header.Get("Authorization") != "Bearer "+fixture.ExchangedToken {
		t.Errorf("GET = %d, refresh %q, host read %q", status, refresh.Body, api.Header.Get("Authorization"))
	}
}

// A stand-in in a body reaches the host as the cage sent it, so the cage can never have the real token stored upstream.
func TestProxyLeavesASignInsStandInInABodyAsItIs(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	access := s.signIn(t)["access_token"].(string)
	body := `{"note":"` + access + `"}`

	status, _, _ := send(t, s.client, http.MethodPost, hostURL(apiPath), bearerOf(access), body)

	// Require the body as sent
	if got := first(t, s.got).Body; status != http.StatusOK || got != body {
		t.Errorf("POST = %d, host read body %q, want %q", status, got, body)
	}
}

// The upgrade request of a WebSocket carries the real token where the stand-in stood.
func TestProxySwapsASignInsStandInOnAWebSocketUpgrade(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	access := s.signIn(t)["access_token"].(string)
	header := bearerOf(access)
	header.Set("Connection", "Upgrade")
	header.Set("Upgrade", "websocket")

	_, _, _ = send(t, s.client, http.MethodGet, hostURL(apiPath), header, "")

	// Require the host to read the real token on the upgrade request
	if got := first(t, s.got).Header.Get("Authorization"); got != "Bearer "+fixture.SignedToken {
		t.Errorf("host read %q on the upgrade, want the real token", got)
	}
}

// A revoke from the cage is answered on the host, never reaches the endpoint, and ends the grant at once.
func TestProxyAnswersARevokeItself(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	answer := s.signIn(t)

	status, _, _ := send(t, s.client, http.MethodPost, "https://"+fixture.Host+revokePath, formHeader(), "token="+answer["refresh_token"].(string))

	after, _, _ := send(t, s.client, http.MethodGet, hostURL(apiPath), bearerOf(answer["access_token"].(string)), "")
	// Require the revoke answered, nothing upstream, and the stand-in turned away after it
	if status != http.StatusOK || after != http.StatusForbidden || len(s.got) != 0 {
		t.Errorf("revoke = %d, then GET = %d with %d requests upstream", status, after, len(s.got))
	}
}

// A stand-in in an auth header that the home cannot vouch for is turned away with a 403 that names the host, and
// never leaves the proxy.
func TestProxyTurnsAwayAStandInItCannotVouchFor(t *testing.T) {
	tests := map[string]struct {
		setup   signInSetup
		standIn func(s signedIn) string
		names   string
	}{
		"unknown":                 {signInSetup{life: 3600}, func(signedIn) string { return fixture.StandIn }, fixture.Host},
		"another secret's marker": {signInSetup{life: 3600}, func(signedIn) string { return fixture.SecretMarker }, fixture.Host},
		"from another home":       {signInSetup{life: 3600}, func(signedIn) string { other, _ := standin.Shaped(fixture.SignedToken); return other }, fixture.Host},
		"ended": {signInSetup{life: 60}, func(s signedIn) string {
			s.auth.reject.Store(true)
			return s.signIn(t)["access_token"].(string)
		}, fixture.SignIn},
		"unbound": {signInSetup{life: 3600, unbound: true}, func(s signedIn) string { return s.signIn(t)["access_token"].(string) }, fixture.SignIn},
	}
	// Send every stand-in in its own proxy
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := signingIn(t, tt.setup)
			sent := tt.standIn(s)

			status, _, body := send(t, s.client, http.MethodGet, hostURL(apiPath), bearerOf(sent), "")

			// Require a 403 that names what it is about, and no request to the API
			if status != http.StatusForbidden || !strings.Contains(body, tt.names) || strings.Contains(body, sent) {
				t.Errorf("GET = %d %q, want %d naming %s", status, body, http.StatusForbidden, tt.names)
			}
		})
	}
}

// Every sign-in refusal names its verdict: a stand-in in an auth header, a stand-in in a body and a refresh stand-in
// the home never issued.
func TestProxyNamesTheVerdictOfASignInRefusal(t *testing.T) {
	tests := map[string]struct {
		method, path string
		header       http.Header
		body         func(access string) string
		want         string
	}{
		"in an auth header": {http.MethodGet, apiPath, bearerOf(fixture.StandIn), func(string) string { return "" }, audit.UnknownStandIn},
		"in a body": {http.MethodPost, fixture.EndpointPath, formHeader(), func(access string) string {
			return url.Values{"grant_type": {"authorization_code"}, "code": {access}}.Encode()
		}, audit.UnboundStandIn},
		"as a refresh": {http.MethodPost, fixture.EndpointPath, formHeader(), func(string) string {
			return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {fixture.StandIn}}.Encode()
		}, audit.UnknownStandIn},
	}
	// Send every refusal in a proxy of its own
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := signingIn(t, signInSetup{life: 3600})
			access := s.signIn(t)["access_token"].(string)

			_, header, _ := send(t, s.client, tt.method, hostURL(tt.path), tt.header, tt.body(access))

			// Require the verdict the audit records
			if got := header.Get(refusal.Header); got != tt.want {
				t.Errorf("refusal names %q, want %q", got, tt.want)
			}
		})
	}
}

// Under passthrough the cage reads the real tokens, and the binding's rules still hold a request that carries one.
func TestProxyHoldsATokenPassingThroughToItsRules(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600, passthrough: true, methods: []string{http.MethodGet}})
	answer := s.signIn(t)

	status, _, _ := send(t, s.client, http.MethodPost, hostURL(apiPath), bearerOf(fixture.SignedToken), "")

	// Require the real token in the cage and the request turned away by the methods rule
	if answer["access_token"] != fixture.SignedToken || status != http.StatusForbidden {
		t.Errorf("cage read %v, POST = %d, want the real token and %d", answer["access_token"], status, http.StatusForbidden)
	}
}

// Neither the log nor the audit file ever holds a stand-in or a token, while every swap names the sign-in.
func TestProxyRecordsASignInsSwapsWithoutTheirValues(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	access := s.signIn(t)["access_token"].(string)

	_, _, _ = send(t, s.client, http.MethodGet, hostURL(apiPath), bearerOf(access), "")

	first(t, s.got)
	records := s.log.String() + s.file.String()
	// Require the sign-in named and no value anywhere
	if !strings.Contains(s.file.String(), `"secret":"`+fixture.SignIn+`"`) || strings.Contains(records, standin.Core(access)) ||
		strings.Contains(records, fixture.SignedToken) || strings.Contains(records, fixture.PrefixedToken) {
		t.Errorf("records:\n%s", records)
	}
}

// Every answer but those of the sign-in's declared endpoints reaches the cage byte for byte, so model output and tool
// inputs that name keys, tokens or secrets stay as the host wrote them.
func TestProxyPassesAnInferenceAnswerAsItCame(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	access := s.signIn(t)["access_token"].(string)

	status, _, body := send(t, s.client, http.MethodPost, hostURL(apiPath), bearerOf(access), `{"model":"example"}`)

	// Require the answer byte for byte
	if status != http.StatusOK || body != inference {
		t.Errorf("POST = %d %s, want %s", status, body, inference)
	}
}

// The endpoint a sign-in declares for minting a key hands the cage a stand-in in the declared field alone, and the
// stand-in goes back to the host as the key in the sign-in's header.
func TestProxyStandsInForTheKeyADeclaredEndpointMints(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	access := s.signIn(t)["access_token"].(string)
	status, _, body := send(t, s.client, http.MethodPost, hostURL(fixture.KeyPath), bearerOf(access), "")
	first(t, s.got)
	var m map[string]any
	_ = json.Unmarshal([]byte(body), &m)
	key, _ := m[fixture.KeyField].(string)

	_, _, _ = send(t, s.client, http.MethodGet, hostURL(apiPath), bearerOf(key), "")

	// Require the declared field standing in, every other field as it came, and the key back at the host
	if got := first(t, s.got).Header.Get("Authorization"); status != http.StatusOK || !standin.Is(key) || m["name"] != fixture.Feature ||
		m["data"].(map[string]any)[fixture.KeyField] != fixture.ExchangedToken || got != "Bearer "+fixture.TokenValue {
		t.Errorf("mint = %d %s, then host read %q", status, body, got)
	}
}

// A success of a sign-in's endpoint that the grants cannot take reaches the cage as a 502, never as the host sent it.
func TestProxyTurnsAwayASignInsAnswerItCannotTake(t *testing.T) {
	tokens := `{"access_token":"` + fixture.SignedToken + `","refresh_token":"` + fixture.PrefixedToken + `"}`
	tests := map[string]struct {
		path   string
		answer canned
	}{
		"in plain text":           {fixture.EndpointPath, canned{"text/plain", tokens}},
		"without a media type":    {fixture.EndpointPath, canned{"", tokens}},
		"as text/json":            {fixture.EndpointPath, canned{"text/json", tokens}},
		"without an access token": {fixture.EndpointPath, canned{"application/json", `{"refresh_token":"` + fixture.PrefixedToken + `"}`}},
		"a key without its field": {fixture.KeyPath, canned{"application/json", `{"name":"` + fixture.Feature + `","key":"` + fixture.TokenValue + `"}`}},
	}
	// Answer every way in a proxy of its own
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := signingIn(t, signInSetup{life: 3600, answers: map[string]canned{tt.path: tt.answer}})
			header, sent := formHeader(), url.Values{"grant_type": {"authorization_code"}, "code": {"code"}}.Encode()
			// Mint the key for the grant's own stand-in
			if tt.path == fixture.KeyPath {
				header, sent = bearerOf(s.signIn(t)["access_token"].(string)), ""
			}

			status, _, body := send(t, s.client, http.MethodPost, hostURL(tt.path), header, sent)

			// Require a 502 that holds no token of the host's answer
			if status != http.StatusBadGateway || strings.Contains(body, fixture.SignedToken) || strings.Contains(body, fixture.PrefixedToken) || strings.Contains(body, fixture.TokenValue) {
				t.Errorf("POST %s = %d %q, want %d", tt.path, status, body, http.StatusBadGateway)
			}
		})
	}
}

// The token endpoint takes its code exchange in every spelling of its path, so its answer still reaches the cage
// with stand-ins.
func TestProxyKnowsTheTokenEndpointInEverySpelling(t *testing.T) {
	// Exchange the code at each spelling in a proxy of its own
	for _, spelled := range []string{fixture.EndpointPath + "/", strings.ToUpper(fixture.EndpointPath), "/oauth/TOKEN", "/oauth//token", "/oauth/x/../token"} {
		t.Run(spelled, func(t *testing.T) {
			s := signingIn(t, signInSetup{life: 3600})
			form := url.Values{"grant_type": {"authorization_code"}, "code": {"code"}, "client_id": {fixture.Feature}}

			status, _, body := send(t, s.client, http.MethodPost, hostURL(spelled), formHeader(), form.Encode())

			// Require stand-ins alone
			if status != http.StatusOK || strings.Contains(body, fixture.SignedToken) || strings.Contains(body, fixture.PrefixedToken) {
				t.Errorf("POST %s = %d %s, want stand-ins", spelled, status, body)
			}
		})
	}
}

// Any other success of the token endpoint's host that carries a grant's tokens at its top reaches the cage as a 502.
func TestProxyTurnsAwayAGrantOffTheTokenEndpoint(t *testing.T) {
	tests := map[string]canned{
		"as JSON":       {"application/json", `{"access_token":"` + fixture.SignedToken + `"}`},
		"as a form":     {"application/x-www-form-urlencoded", "refresh_token=" + fixture.PrefixedToken},
		"in plain text": {"text/plain", `{"id_token":"` + fixture.SignedToken + `"}`},
	}
	// Answer every way in a proxy of its own
	for name, answer := range tests {
		t.Run(name, func(t *testing.T) {
			s := signingIn(t, signInSetup{life: 3600, answers: map[string]canned{exchangePath: answer}})

			status, _, body := send(t, s.client, http.MethodPost, hostURL(exchangePath), formHeader(), "")

			// Require a 502 that holds no token
			if status != http.StatusBadGateway || strings.Contains(body, fixture.SignedToken) || strings.Contains(body, fixture.PrefixedToken) {
				t.Errorf("POST %s = %d %q, want %d", exchangePath, status, body, http.StatusBadGateway)
			}
		})
	}
}

// A token exchange hands the endpoint the real token in the field that trades it, as RFC 8693 names it.
func TestProxyTradesAStandInInATokenExchange(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600})
	access := s.signIn(t)["access_token"].(string)
	form := url.Values{"grant_type": {tokenExchange}, "subject_token": {access}, "client_id": {fixture.Feature}}

	status, _, _ := send(t, s.client, http.MethodPost, hostURL(fixture.EndpointPath), formHeader(), form.Encode())

	// Require the real token in the field that trades it
	if got, _ := url.ParseQuery(first(t, s.got).Body); status != http.StatusOK || got.Get("subject_token") != fixture.SignedToken {
		t.Errorf("POST = %d, endpoint read %v", status, got)
	}
}

// A token exchange whose token fails to come for now is answered 502, names the host out of reach as its verdict, and
// lands in the audit file under the sign-in.
func TestProxyRecordsATokenExchangeWhoseTokenFailsToCome(t *testing.T) {
	s := signingIn(t, signInSetup{life: 60})
	access := s.signIn(t)["access_token"].(string)
	s.auth.down.Store(true)
	before := strings.Count(s.file.String(), "\n")
	form := url.Values{"grant_type": {tokenExchange}, "subject_token": {access}, "client_id": {fixture.Feature}}

	status, header, _ := send(t, s.client, http.MethodPost, hostURL(fixture.EndpointPath), formHeader(), form.Encode())

	events := strings.Split(strings.TrimSpace(s.file.String()), "\n")
	// Require the 502, the verdict and one event that names the sign-in
	if status != http.StatusBadGateway || header.Get(refusal.Header) != audit.Unreachable || len(events) != before+1 ||
		!strings.Contains(events[len(events)-1], `"secret":"`+fixture.SignIn+`"`) {
		t.Errorf("POST = %d %q, audit file %q", status, header.Get(refusal.Header), s.file.String())
	}
}

// A token exchange whose grant the endpoint ends on refresh is turned away with a 403 that names the ended stand-in, as
// a request that carries it in a header is.
func TestProxyTurnsAwayATokenExchangeWhoseGrantEnded(t *testing.T) {
	s := signingIn(t, signInSetup{life: 60})
	access := s.signIn(t)["access_token"].(string)
	s.auth.reject.Store(true)
	form := url.Values{"grant_type": {tokenExchange}, "subject_token": {access}, "client_id": {fixture.Feature}}

	status, header, _ := send(t, s.client, http.MethodPost, hostURL(fixture.EndpointPath), formHeader(), form.Encode())

	// Require the 403 and the verdict of an ended stand-in
	if status != http.StatusForbidden || header.Get(refusal.Header) != audit.EndedStandIn {
		t.Errorf("POST = %d %q, want %d %q", status, header.Get(refusal.Header), http.StatusForbidden, audit.EndedStandIn)
	}
}

// A stand-in in any other field of a request to the token endpoint is turned away with a 403, and the endpoint never
// hears of it, so no answer can echo the real token back.
func TestProxyTurnsAwayAStandInOutsideATokenExchange(t *testing.T) {
	tests := map[string]func(access string) url.Values{
		"as the code": func(access string) url.Values {
			return url.Values{"grant_type": {"authorization_code"}, "code": {access}}
		},
		"beside the subject token": func(access string) url.Values {
			return url.Values{"grant_type": {tokenExchange}, "subject_token": {access}, "scope": {access}}
		},
	}
	// Send every request in a proxy of its own
	for name, form := range tests {
		t.Run(name, func(t *testing.T) {
			s := signingIn(t, signInSetup{life: 3600})
			access := s.signIn(t)["access_token"].(string)

			status, _, body := send(t, s.client, http.MethodPost, hostURL(fixture.EndpointPath), formHeader(), form(access).Encode())

			// Require a 403 that names the sign-in and nothing upstream
			if status != http.StatusForbidden || !strings.Contains(body, fixture.SignIn) || len(s.got) != 0 {
				t.Errorf("POST = %d %q with %d requests upstream, want %d", status, body, len(s.got), http.StatusForbidden)
			}
		})
	}
}

// The host that serves a sign-in's token endpoint never hands the cage the sign-in's real tokens, even where it binds
// no sign-in.
func TestProxyMasksASignInsTokensOnItsEndpointsHost(t *testing.T) {
	s := signingIn(t, signInSetup{life: 3600, unbound: true, answers: map[string]canned{exchangePath: {"text/plain", "signed in as " + fixture.SignedToken}}})
	_ = s.signIn(t)

	status, _, body := send(t, s.client, http.MethodGet, hostURL(exchangePath), nil, "")

	// Require the answer without the real token
	if status != http.StatusOK || strings.Contains(body, fixture.SignedToken) {
		t.Errorf("GET = %d %q, want the token masked", status, body)
	}
}

// A GET to the token endpoint's host reaches the cage whole however large its answer, as a token endpoint takes a
// POST alone.
func TestProxyPassesALargeAnswerOfTheTokenEndpointsHost(t *testing.T) {
	large := `{"data":"` + strings.Repeat("a", 9<<20) + `"}`
	s := signingIn(t, signInSetup{life: 3600, answers: map[string]canned{exchangePath: {"application/json", large}}})

	status, _, body := send(t, s.client, http.MethodGet, hostURL(exchangePath), nil, "")

	// Require the answer whole
	if status != http.StatusOK || len(body) != len(large) {
		t.Errorf("GET = %d with %d bytes, want %d", status, len(body), len(large))
	}
}

// A token endpoint's request in any case of its method still buys a grant the cage holds stand-ins of, or is turned
// away, and its answer never reaches the cage with the real tokens.
func TestProxyHoldsATokenRequestInAnyCaseOfItsMethod(t *testing.T) {
	// Send the code exchange with each spelling of its method in a proxy of its own
	for _, method := range []string{"post", "Post"} {
		t.Run(method, func(t *testing.T) {
			s := signingIn(t, signInSetup{life: 3600})
			form := url.Values{"grant_type": {"authorization_code"}, "code": {"code"}, "client_id": {fixture.Feature}}

			status, _, body := send(t, s.client, method, hostURL(fixture.EndpointPath), formHeader(), form.Encode())

			// Require stand-ins or a refusal, and no real token
			if status != http.StatusOK && status != http.StatusBadGateway || strings.Contains(body, fixture.SignedToken) || strings.Contains(body, fixture.PrefixedToken) {
				t.Errorf("%s = %d %s, want stand-ins or a refusal", method, status, body)
			}
		})
	}
}
