package proxy_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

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

// exchangeAt is the token endpoint a binding declares at tokenPath, whose answer follows the spec.
func exchangeAt(spec string) config.Exchange {
	return config.Exchange{Path: tokenPath, Spec: spec}
}

// atTokenEndpoint starts a proxy whose listed host binds the token in the sites and declares its token endpoint at
// tokenPath under the spec, with the handler as the host.
func atTokenEndpoint(t *testing.T, value, spec string, sites []string, answer http.HandlerFunc) intercept {
	t.Helper()
	s, got := recording(t, answer)
	return interceptingAll(t, s, got, proxy.Secret{Name: fixture.Secret, Value: value, Sites: sites, Exchange: exchangeAt(spec)})
}

// atRegistry starts a proxy whose listed host binds the token in the header and declares its registry token endpoint
// at tokenPath, with the handler as the host.
func atRegistry(t *testing.T, answer http.HandlerFunc) intercept {
	t.Helper()
	return atTokenEndpoint(t, fixture.TokenValue, config.RegistrySpec, []string{proxy.Header}, answer)
}

// basicMarker is a Basic credential that holds the marker as its password.
func basicMarker() http.Header {
	return http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(fixture.Repo+":"+fixture.Marker))}}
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

// The stand-in of an access token whose lifetime ran out reaches the host as the cage sent it.
func TestProxyDropsTheStandInOfAnEndedToken(t *testing.T) {
	in := atRegistry(t, answering(`{"token":"`+fixture.ExchangedToken+`","expires_in":300,"issued_at":"`+fixture.LongAgoText+`"}`))
	answer := exchanged(t, in, basicMarker())

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/v2/"), http.Header{"Authorization": {"Bearer " + answer["token"].(string)}}, "")

	// Require the host to read the stand-in as sent
	if got, want := first(t, in.got).Header.Get("Authorization"), "Bearer "+answer["token"].(string); got != want {
		t.Errorf("host read Authorization %q, want %q", got, want)
	}
}

// The stand-in of a refresh token outlives the access token handed out beside it, as a refresh token has no end of
// its own.
func TestProxyKeepsTheStandInOfARefreshToken(t *testing.T) {
	in := atTokenEndpoint(t, fixture.TokenValue, config.OAuthSpec, []string{proxy.Header, proxy.Body}, answering(`{"access_token":"`+fixture.ExchangedToken+`","refresh_token":"`+fixture.RefreshToken+`","issued_at":"`+fixture.LongAgoText+`"}`))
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
	in := atTokenEndpoint(t, fixture.TokenValue, config.RegistrySpec, []string{proxy.Header, proxy.Query}, exchanging)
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
	in := atTokenEndpoint(t, fixture.TokenValue, config.OAuthSpec, []string{proxy.Header}, answeringAs("application/x-www-form-urlencoded", "access_token="+fixture.ExchangedToken+"&expires_in=300"))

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

// A token endpoint's answer whose required token is too short to keep reaches the cage as the proxy's failure.
func TestProxyRefusesATokenTooShortToKeep(t *testing.T) {
	in := atRegistry(t, answering(`{"token":"`+fixture.SecretValue+`"}`))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the proxy's failure in place of the answer
	if status != http.StatusBadGateway || strings.Contains(body, fixture.SecretValue) {
		t.Errorf("cage read %d %q, want %d without the token", status, body, http.StatusBadGateway)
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
	tests := map[string]struct {
		spec, body string
	}{
		"registry": {spec: config.RegistrySpec, body: `{"data":{"token":"` + fixture.ExchangedToken + `"},"expires_in":300}`},
		"oauth":    {spec: config.OAuthSpec, body: `{"token":"` + fixture.ExchangedToken + `","expires_in":300}`},
	}
	// Send for a token at each spec's endpoint
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			in := atTokenEndpoint(t, fixture.TokenValue, tt.spec, []string{proxy.Header}, answering(tt.body))

			status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

			// Require the proxy's failure in place of the answer
			if status != http.StatusBadGateway || strings.Contains(body, fixture.ExchangedToken) {
				t.Errorf("cage read %d %q, want %d without the token", status, body, http.StatusBadGateway)
			}
		})
	}
}

// A token a long answer hands back reaches the cage masked wherever the answer repeats it, while the secret still
// waits for its value.
func TestProxyMasksATokenALongAnswerRepeats(t *testing.T) {
	pad := strings.Repeat("a", largeAnswer)
	in := atTokenEndpoint(t, "", config.RegistrySpec, []string{proxy.Header}, answering(`{"pad":"`+pad+`","token":"`+fixture.ExchangedToken+`","echo":"`+fixture.ExchangedToken+`"}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the token nowhere in the answer
	if strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d bytes with the token in them, want it masked", len(body))
	}
}

// The stand-in of an access token whose answer names no lifetime and no registry token lasts, as only the registry
// token spec sets a default lifetime.
func TestProxyKeepsTheStandInOfATokenWithoutALifetime(t *testing.T) {
	in := atTokenEndpoint(t, fixture.TokenValue, config.OAuthSpec, []string{proxy.Header}, answering(`{"access_token":"`+fixture.ExchangedToken+`","issued_at":"`+fixture.LongAgoText+`"}`))
	answer := exchanged(t, in, basicMarker())

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/v2/"), http.Header{"Authorization": {"Bearer " + answer["access_token"].(string)}}, "")

	// Require the host to read its token where the stand-in was
	if got, want := first(t, in.got).Header.Get("Authorization"), "Bearer "+fixture.ExchangedToken; got != want {
		t.Errorf("host read Authorization %q, want %q", got, want)
	}
}

// The stand-in of a registry token whose answer names no lifetime ends after the registry token spec's default.
func TestProxyEndsARegistryTokenAfterTheDefaultLifetime(t *testing.T) {
	in := atRegistry(t, answering(`{"access_token":"`+fixture.ExchangedToken+`","token":"`+fixture.ExchangedToken+`","issued_at":"`+fixture.LongAgoText+`"}`))
	answer := exchanged(t, in, basicMarker())

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/v2/"), http.Header{"Authorization": {"Bearer " + answer["access_token"].(string)}}, "")

	// Require the host to read the stand-in as sent
	if got, want := first(t, in.got).Header.Get("Authorization"), "Bearer "+answer["access_token"].(string); got != want {
		t.Errorf("host read Authorization %q, want %q", got, want)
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
