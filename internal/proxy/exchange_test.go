package proxy_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// tokenPath is where the host hands out tokens in exchange for its secret.
const tokenPath = fixture.TokenPath

// exchanging answers a request for a token with the exchanged token under both names a token answer carries, and
// every other request with its status alone.
var exchanging = answering(`{"token":"` + fixture.ExchangedToken + `","access_token":"` + fixture.ExchangedToken + `","expires_in":300}`)

// answering answers a request for a token with the JSON body, and every other request with its status alone.
func answering(body string) http.HandlerFunc {
	return answeringAs("application/json", body)
}

// answeringAs answers a request for a token with the body of the type, and every other request with its status alone.
func answeringAs(contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Answer a request for a token with the body
		if r.URL.Path == tokenPath {
			w.Header().Set("Content-Type", contentType)
			_, _ = io.WriteString(w, body)
		}
	}
}

// answeringEverywhere answers every request with the JSON body.
func answeringEverywhere(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

// exchangeAt is the registry token endpoint a binding declares at tokenPath.
func exchangeAt() config.Exchange {
	return config.Exchange{Path: tokenPath, Spec: config.RegistrySpec}
}

// atTokenEndpoint starts a proxy whose listed host binds the token in the sites and declares its registry token
// endpoint at tokenPath, with the handler as the host.
func atTokenEndpoint(t *testing.T, value string, sites []string, answer http.HandlerFunc) intercept {
	t.Helper()
	s, got := recording(t, answer)
	return interceptingAll(t, s, got, proxy.Secret{Name: fixture.Secret, Value: value, Sites: sites, Exchange: exchangeAt()})
}

// atRegistry starts a proxy whose listed host binds the token in the header and declares its registry token endpoint
// at tokenPath, with the handler as the host.
func atRegistry(t *testing.T, answer http.HandlerFunc) intercept {
	t.Helper()
	return atTokenEndpoint(t, fixture.TokenValue, []string{proxy.Header}, answer)
}

// basicMarker is a Basic credential that holds the marker as its password.
func basicMarker() http.Header {
	return http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(fixture.Repo+":"+fixture.SecretMarker))}}
}

// tokenAnswer is the part of a token answer that names the token.
type tokenAnswer struct {
	Token       string `json:"token"`
	AccessToken string `json:"access_token"`
}

// A token a host hands back in exchange for its secret reaches the cage as a stand-in, under both names it carries.
func TestProxyKeepsAnExchangedTokenOnTheHost(t *testing.T) {
	in := atRegistry(t, exchanging)

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	var got tokenAnswer
	// Require an answer that still reads as a token answer
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("cage read %q = %v, want a token answer", body, err)
	}
	// Require the token nowhere in the answer
	if strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %q, want the exchanged token kept on the host", body)
	}
	// Require a stand-in under both names
	if got.Token == "" || got.AccessToken == "" {
		t.Errorf("cage read token %q and access_token %q, want a stand-in under both", got.Token, got.AccessToken)
	}
}

// The stand-in the cage read for an exchanged token reaches the host as that token on a later request.
func TestProxySwapsTheExchangedTokenIntoALaterRequest(t *testing.T) {
	in := atRegistry(t, exchanging)
	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")
	first(t, in.got)
	var answer tokenAnswer
	// Stop when the answer fails to read as a token answer
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		t.Fatalf("Setup: cage read %q = %v, want a token answer", body, err)
	}

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/v2/"), http.Header{"Authorization": {"Bearer " + answer.Token}}, "")

	// Require the host to read its own token where the stand-in was
	if got, want := first(t, in.got).Header.Get("Authorization"), "Bearer "+fixture.ExchangedToken; got != want {
		t.Errorf("host read Authorization %q, want %q", got, want)
	}
}

// exchanged sends the marker for a token and hands back the answer the cage read, once the host read the request.
func exchanged(t *testing.T, in intercept, header http.Header) map[string]any {
	t.Helper()
	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), header, "")
	first(t, in.got)
	var answer map[string]any
	// Stop when the answer fails to read as JSON
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		t.Fatalf("Setup: cage read %q = %v, want a token answer", body, err)
	}
	return answer
}

// A token a host hands out without the secret reaches the cage as sent, since it holds nothing the secret buys.
func TestProxyPassesATokenHandedOutWithoutTheSecret(t *testing.T) {
	in := atRegistry(t, exchanging)

	answer := exchanged(t, in, nil)

	// Require the token as the host sent it
	if got := answer["token"]; got != fixture.ExchangedToken {
		t.Errorf("cage read token %q, want %q", got, fixture.ExchangedToken)
	}
}

// A token answer the proxy fails to read reaches the cage as the proxy's failure, so no token slips through.
func TestProxyRefusesATokenAnswerItCannotRead(t *testing.T) {
	in := atRegistry(t, answering(`{"token":"`+fixture.ExchangedToken))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the proxy's failure in place of the answer
	if status != http.StatusBadGateway || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d %q, want %d without the token", status, body, http.StatusBadGateway)
	}
}

// The stand-in of an access token whose lifetime ran out is turned away with a 403 and never reaches the host.
func TestProxyTurnsAwayTheStandInOfAnEndedToken(t *testing.T) {
	in := atRegistry(t, answering(`{"token":"`+fixture.ExchangedToken+`","expires_in":300,"issued_at":"`+fixture.LongAgoText+`"}`))
	answer := exchanged(t, in, basicMarker())

	status, _, _ := send(t, in.client, http.MethodGet, hostURL("/v2/"), http.Header{"Authorization": {"Bearer " + answer["token"].(string)}}, "")

	// Require the request turned away before it reaches the host
	if status != http.StatusForbidden || len(in.got) != 0 {
		t.Errorf("GET = %d with %d requests at the host, want %d and none", status, len(in.got), http.StatusForbidden)
	}
}

// The stand-in of a refresh token outlives the access token handed out beside it, as a refresh token has no end of
// its own.
func TestProxyKeepsTheStandInOfARefreshToken(t *testing.T) {
	in := atTokenEndpoint(t, fixture.TokenValue, []string{proxy.Header, proxy.Body}, answering(`{"access_token":"`+fixture.ExchangedToken+`","refresh_token":"`+fixture.RefreshToken+`","issued_at":"`+fixture.LongAgoText+`"}`))
	answer := exchanged(t, in, basicMarker())

	_, _, _ = send(t, in.client, http.MethodPost, hostURL(tokenPath), nil, "grant_type=refresh_token&refresh_token="+answer["refresh_token"].(string))

	// Require the host to read its refresh token where the stand-in was
	if got, want := first(t, in.got).Body, "grant_type=refresh_token&refresh_token="+fixture.RefreshToken; got != want {
		t.Errorf("host read body %q, want %q", got, want)
	}
}

// The stand-in of a token reaches the host as sent in the query, which a token stays out of even where the secret
// goes there.
func TestProxyKeepsTheStandInOutOfTheQuery(t *testing.T) {
	in := atTokenEndpoint(t, fixture.TokenValue, []string{proxy.Header, proxy.Query}, exchanging)
	answer := exchanged(t, in, basicMarker())

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/v2/?token="+answer["token"].(string)), nil, "")

	// Require the host to read the stand-in as sent
	if got, want := first(t, in.got).Query, "token="+answer["token"].(string); got != want {
		t.Errorf("host read query %q, want %q", got, want)
	}
}

// echoPath is where the host echoes a token back.
const echoPath = "/echo"

// A token the host bought for the secret reaches the cage masked wherever a later answer echoes it.
func TestProxyMasksALiveTokenTheHostEchoes(t *testing.T) {
	in := atRegistry(t, func(w http.ResponseWriter, r *http.Request) {
		// Echo the token everywhere an answer carries text
		if r.URL.Path == echoPath {
			w.Header().Set("Location", hostURL("/?t="+fixture.ExchangedToken))
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", token="`+fixture.ExchangedToken+`"`)
			_, _ = io.WriteString(w, fixture.ExchangedToken)
			return
		}
		exchanging(w, r)
	})
	exchanged(t, in, basicMarker())

	_, header, body := send(t, in.client, http.MethodGet, hostURL(echoPath), nil, "")

	got := []string{header.Get("Location"), header.Get("WWW-Authenticate"), body}
	// Require the token nowhere in the answer
	if strings.Contains(strings.Join(got, " "), fixture.ExchangedToken) {
		t.Errorf("cage read %q, want the token masked", got)
	}
}

// A token a host hands back in a form-encoded answer reaches the cage as a stand-in.
func TestProxyKeepsAFormEncodedTokenOnTheHost(t *testing.T) {
	in := atRegistry(t, answeringAs("application/x-www-form-urlencoded", "access_token="+fixture.ExchangedToken+"&expires_in=300"))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	values, err := url.ParseQuery(body)
	// Require a form that holds a stand-in in place of the token
	if err != nil || values.Get("access_token") == "" || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %q = %v, want a stand-in in place of the token", body, err)
	}
}

// A token field at any depth in the answer of another API on the host reaches the cage as the host sent it, as only
// the declared token endpoint hands out tokens.
func TestProxyLeavesATokenFieldOfAnotherAPIAsSent(t *testing.T) {
	sent := `{"data":{"access_token":"` + fixture.ExchangedToken + `"},"token":"` + fixture.ExchangedToken + `"}`
	in := atRegistry(t, answeringEverywhere(sent))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(fixture.InsidePath), basicMarker(), "")

	// Require the answer as the host sent it
	if body != sent {
		t.Errorf("cage read %q, want %q", body, sent)
	}
}

// The token endpoint's answer reaches the cage with a stand-in in the top-level fields its spec defines alone, and every
// other field as the host sent it.
func TestProxyRewritesOnlyTheFieldsTheSpecDefines(t *testing.T) {
	in := atRegistry(t, answering(`{"token":"`+fixture.ExchangedToken+`","data":{"token":"`+fixture.RefreshToken+`"},"id_token":"`+fixture.RefreshToken+`"}`))

	answer := exchanged(t, in, basicMarker())

	data, _ := answer["data"].(map[string]any)
	// Require a stand-in for the top-level token and every other field as sent
	if answer["token"] == fixture.ExchangedToken || data["token"] != fixture.RefreshToken || answer["id_token"] != fixture.RefreshToken {
		t.Errorf("cage read %v, want a stand-in for token alone", answer)
	}
}

// A refresh token a registry's token endpoint hands back for an offline token reaches the cage as a stand-in, as the
// registry token spec defines it beside the token.
func TestProxyKeepsARegistrysRefreshTokenOnTheHost(t *testing.T) {
	in := atRegistry(t, answering(`{"token":"`+fixture.ExchangedToken+`","refresh_token":"`+fixture.RefreshToken+`"}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require neither token in the answer
	if strings.Contains(body, fixture.ExchangedToken) || strings.Contains(body, fixture.RefreshToken) || !json.Valid([]byte(body)) {
		t.Errorf("cage read %q, want valid JSON without either token", body)
	}
}

// A token endpoint's answer whose token field holds a value too short to keep reaches the cage as the proxy's failure,
// whether the spec requires the field or not.
func TestProxyRefusesATokenTooShortToKeep(t *testing.T) {
	tests := map[string]string{
		"required": `{"token":"` + fixture.SecretValue + `"}`,
		"optional": `{"token":"` + fixture.ExchangedToken + `","refresh_token":"` + fixture.SecretValue + `"}`,
	}
	// Answer each short field at the token endpoint
	for name, sent := range tests {
		t.Run(name, func(t *testing.T) {
			in := atRegistry(t, answering(sent))

			status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

			// Require the proxy's failure in place of the answer
			if status != http.StatusBadGateway || strings.Contains(body, fixture.SecretValue) {
				t.Errorf("cage read %d %q, want %d without the token", status, body, http.StatusBadGateway)
			}
		})
	}
}

// A request to the token endpoint at a path that reads alike once cleaned gets its answer rewritten as well.
func TestProxyReadsTheTokenEndpointAtAPathVariant(t *testing.T) {
	in := atRegistry(t, answeringEverywhere(`{"token":"`+fixture.ExchangedToken+`"}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath+"/"), basicMarker(), "")

	// Require the token kept on the host
	if strings.Contains(body, fixture.ExchangedToken) || !json.Valid([]byte(body)) {
		t.Errorf("cage read %q, want valid JSON without the token", body)
	}
}

// A token endpoint's answer that reads as neither JSON nor a form reaches the cage as the proxy's failure.
func TestProxyRefusesATokenAnswerOfAnotherType(t *testing.T) {
	in := atRegistry(t, answeringAs("text/plain", fixture.ExchangedToken))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the proxy's failure in place of the answer
	if status != http.StatusBadGateway || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d %q, want %d without the token", status, body, http.StatusBadGateway)
	}
}

// A token endpoint's answer that lacks the field its spec requires reaches the cage as the proxy's failure, so a token
// it holds elsewhere stays on the host.
func TestProxyRefusesATokenAnswerWithoutItsField(t *testing.T) {
	in := atRegistry(t, answering(`{"data":{"token":"`+fixture.ExchangedToken+`"},"expires_in":300}`))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the proxy's failure in place of the answer
	if status != http.StatusBadGateway || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d %q, want %d without the token", status, body, http.StatusBadGateway)
	}
}

// A token endpoint's answer that spells a token field in another case at its top reaches the cage as the proxy's
// failure, as a tool may read it as the token.
func TestProxyRefusesATokenFieldInAnotherCase(t *testing.T) {
	tests := map[string]string{
		"access token": `{"Access_Token":"` + fixture.ExchangedToken + `"}`,
		"token":        `{"token":"` + fixture.ExchangedToken + `","TOKEN":"` + fixture.RefreshToken + `"}`,
	}
	// Answer each spelling at the token endpoint
	for name, sent := range tests {
		t.Run(name, func(t *testing.T) {
			in := atRegistry(t, answering(sent))

			status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

			// Require the proxy's failure in place of the answer
			if status != http.StatusBadGateway || strings.Contains(body, fixture.ExchangedToken) {
				t.Errorf("cage read %d %q, want %d without the token", status, body, http.StatusBadGateway)
			}
		})
	}
}

// A refused token answer lands in the audit file as a denied request that names the rule and the secret.
func TestProxyRecordsTheRefusalOfATokenAnswer(t *testing.T) {
	in := atRegistry(t, answeringAs("text/plain", fixture.ExchangedToken))

	_, _, _ = send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the refusal in the audit file
	if got := in.file.String(); !strings.Contains(got, audit.UnreadableExchange) || !strings.Contains(got, fixture.Secret) {
		t.Errorf("audit file %q, want a refusal under %s naming %s", got, audit.UnreadableExchange, fixture.Secret)
	}
}

// An answer elsewhere on a host whose binding declares a token endpoint, to a request that carried the secret in a
// method other than an exact GET or HEAD, reaches the cage as the proxy's failure where it holds a token field at its
// top, and lands in the audit file.
func TestProxyRefusesATokenOffTheEndpoint(t *testing.T) {
	tests := map[string]struct{ method, path string }{
		"path parameter": {http.MethodPost, tokenPath + ";jsessionid=1"},
		"extension":      {http.MethodPost, tokenPath + ".json"},
		"deeper path":    {http.MethodPost, tokenPath + "/extra"},
		"lowercase head": {"head", tokenPath + ".json"},
	}
	// Send for a token at each spelling
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			in := atRegistry(t, answeringEverywhere(`{"token":"`+fixture.ExchangedToken+`"}`))

			status, _, body := send(t, in.client, tt.method, hostURL(tt.path), basicMarker(), "")

			// Require the proxy's failure in place of the answer
			if status != http.StatusBadGateway || strings.Contains(body, fixture.ExchangedToken) {
				t.Errorf("%s %s = %d %q, want %d without the token", tt.method, tt.path, status, body, http.StatusBadGateway)
			}
			// Require the refusal in the audit file
			if got := in.file.String(); !strings.Contains(got, audit.TokenOffEndpoint) {
				t.Errorf("audit file %q, want a refusal under %s", got, audit.TokenOffEndpoint)
			}
		})
	}
}

// An answer elsewhere on a host whose binding declares a token endpoint reaches the cage as sent where it holds no
// token field, whatever the method.
func TestProxyPassesAnAnswerWithoutATokenOffTheEndpoint(t *testing.T) {
	sent := `{"data":{"token":"` + fixture.ExchangedToken + `"},"id":"one"}`
	in := atRegistry(t, answeringEverywhere(sent))

	status, _, body := send(t, in.client, http.MethodPost, hostURL(fixture.InsidePath), basicMarker(), "")

	// Require the answer as the host sent it
	if status != http.StatusOK || body != sent {
		t.Errorf("POST %s = %d %q, want %d and %q", fixture.InsidePath, status, body, http.StatusOK, sent)
	}
}

// A binding that injects the secret on a registry's token host without declaring a token endpoint, as the schema's
// helper example binds one, keeps the tokens of every answer its secret buys on the host.
func TestProxyKeepsTheTokensOfABindingWithoutAnEndpoint(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, exchanging)

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath+"?scope=repository:"+fixture.Repo+":pull"), basicMarker(), "")

	var got tokenAnswer
	// Require a token answer with a stand-in under both names and the token nowhere
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.Token == "" || got.AccessToken == "" || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %q = %v, want a stand-in under both names", body, err)
	}
}

// A token a host hands back at any depth, under any spelling of a token's name, reaches the cage as a stand-in where
// the binding declares no token endpoint.
func TestProxyKeepsANestedTokenOnTheHost(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"data":{"accessToken":"`+fixture.ExchangedToken+`"},"list":[{"ID_TOKEN":"`+fixture.ExchangedToken+`"}]}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the token nowhere in the answer
	if strings.Contains(body, fixture.ExchangedToken) || !json.Valid([]byte(body)) {
		t.Errorf("cage read %q, want valid JSON without the token", body)
	}
}

// A token a host hands back inside an array under a token's name, at any depth, reaches the cage as a stand-in where
// the binding declares no token endpoint.
func TestProxyKeepsATokenInsideAnArrayOnTheHost(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"token":["`+fixture.ExchangedToken+`"],"data":{"id_token":[["`+fixture.ExchangedToken+`"]]}}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the token nowhere in the answer
	if strings.Contains(body, fixture.ExchangedToken) || !json.Valid([]byte(body)) {
		t.Errorf("cage read %q, want valid JSON without the token", body)
	}
}

// A token answer past the limit of a body read whole streams to the cage with a stand-in in place of its token where
// the binding declares no token endpoint.
func TestProxyStreamsALargeTokenAnswer(t *testing.T) {
	pad := strings.Repeat("a", hugeAnswer)
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"token":"`+fixture.ExchangedToken+`","pad":"`+pad+`"}`))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the whole answer without the token
	if status != http.StatusOK || !strings.Contains(body, pad) || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d and %d bytes, want %d, the padding whole and no token", status, len(body), http.StatusOK)
	}
}

// hugeAnswer is longer than the limit on a declared endpoint's answer, which the proxy reads whole.
const hugeAnswer = 9 << 20

// A streamed token answer that breaks after the cage read part of it ends the connection, so the cage reads no clean
// end.
func TestProxyEndsAStreamedTokenAnswerThatBreaksLate(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"pad":"`+strings.Repeat("a", largeAnswer)+`","token":}`))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, hostURL(tokenPath), nil)
	// Stop when the request fails to build
	if err != nil {
		t.Fatalf("Setup: NewRequest = %v", err)
	}
	req.Header = basicMarker()

	resp, err := in.client.Do(req)

	// Require the answer to start
	if err != nil {
		t.Fatalf("GET %s = %v, want an answer", tokenPath, err)
	}
	defer resp.Body.Close()
	_, err = io.ReadAll(resp.Body)
	// Require the answer to start well and end broken
	if resp.StatusCode != http.StatusOK || err == nil {
		t.Errorf("cage read %d with read error %v, want %d and a broken end", resp.StatusCode, err, http.StatusOK)
	}
}

// A token a long answer hands back reaches the cage masked wherever the answer repeats it, while the secret still
// waits for its value.
func TestProxyMasksATokenALongAnswerRepeats(t *testing.T) {
	pad := strings.Repeat("a", largeAnswer)
	in := atTokenEndpoint(t, "", []string{proxy.Header}, answering(`{"pad":"`+pad+`","token":"`+fixture.ExchangedToken+`","echo":"`+fixture.ExchangedToken+`"}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the token nowhere in the answer
	if strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d bytes with the token in them, want it masked", len(body))
	}
}

// The stand-in of an access token whose answer names no lifetime and no registry token lasts, where the binding declares
// no token endpoint, as only the registry token spec sets a default lifetime.
func TestProxyKeepsTheStandInOfATokenWithoutALifetime(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"access_token":"`+fixture.ExchangedToken+`","issued_at":"`+fixture.LongAgoText+`"}`))
	answer := exchanged(t, in, basicMarker())

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/v2/"), http.Header{"Authorization": {"Bearer " + answer["access_token"].(string)}}, "")

	// Require the host to read its token where the stand-in was
	if got, want := first(t, in.got).Header.Get("Authorization"), "Bearer "+fixture.ExchangedToken; got != want {
		t.Errorf("host read Authorization %q, want %q", got, want)
	}
}

// The stand-in of a registry token whose answer names no lifetime ends after the registry token spec's default, and
// is turned away with a 403 from then on.
func TestProxyEndsARegistryTokenAfterTheDefaultLifetime(t *testing.T) {
	in := atRegistry(t, answering(`{"access_token":"`+fixture.ExchangedToken+`","token":"`+fixture.ExchangedToken+`","issued_at":"`+fixture.LongAgoText+`"}`))
	answer := exchanged(t, in, basicMarker())

	status, _, _ := send(t, in.client, http.MethodGet, hostURL("/v2/"), http.Header{"Authorization": {"Bearer " + answer["access_token"].(string)}}, "")

	// Require the request turned away before it reaches the host
	if status != http.StatusForbidden || len(in.got) != 0 {
		t.Errorf("GET = %d with %d requests at the host, want %d and none", status, len(in.got), http.StatusForbidden)
	}
}

// Every number in a token answer reaches the cage in the text the host wrote it in.
func TestProxyKeepsTheTextOfEveryNumber(t *testing.T) {
	in := atRegistry(t, answering(`{"token":"`+fixture.ExchangedToken+`","expires_in":300,"ratio":1.50,"big":12345678901234567890}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require each number as written
	if !strings.Contains(body, `"ratio":1.50`) || !strings.Contains(body, `"big":12345678901234567890`) {
		t.Errorf("cage read %q, want every number as written", body)
	}
}

// largeAnswer is longer than any limit on a body read whole.
const largeAnswer = 4 << 20

// A large token answer reaches the cage whole, with a stand-in in place of its token.
func TestProxyRewritesALargeTokenAnswerWhole(t *testing.T) {
	pad := strings.Repeat("a", largeAnswer)
	in := atRegistry(t, answering(`{"token":"`+fixture.ExchangedToken+`","pad":"`+pad+`"}`))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the whole answer without the token
	if status != http.StatusOK || !strings.Contains(body, pad) || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d and %d bytes, want %d, the padding whole and no token", status, len(body), http.StatusOK)
	}
}

// A long token answer that breaks after its start reaches the cage as the proxy's failure, so the cage reads none of
// it.
func TestProxyRefusesATokenAnswerThatBreaksLate(t *testing.T) {
	in := atRegistry(t, answering(`{"pad":"`+strings.Repeat("a", largeAnswer)+`","token":}`))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the proxy's failure in place of the answer
	if status != http.StatusBadGateway || strings.Contains(body, "aaaa") {
		t.Errorf("cage read %d and %d bytes, want %d and none of the answer", status, len(body), http.StatusBadGateway)
	}
}
