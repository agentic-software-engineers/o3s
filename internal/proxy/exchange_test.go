package proxy_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// tokenPath is where the host hands out tokens in exchange for its secret.
const tokenPath = "/token"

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
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, exchanging)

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
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, exchanging)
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
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, exchanging)

	answer := exchanged(t, in, nil)

	// Require the token as the host sent it
	if got := answer["token"]; got != fixture.ExchangedToken {
		t.Errorf("cage read token %q, want %q", got, fixture.ExchangedToken)
	}
}

// A token answer the proxy fails to read reaches the cage as the proxy's failure, so no token slips through.
func TestProxyRefusesATokenAnswerItCannotRead(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"token":"`+fixture.ExchangedToken))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the proxy's failure in place of the answer
	if status != http.StatusBadGateway || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d %q, want %d without the token", status, body, http.StatusBadGateway)
	}
}

// The stand-in of an access token whose lifetime ran out is turned away with a 403 and never reaches the host.
func TestProxyTurnsAwayTheStandInOfAnEndedToken(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"token":"`+fixture.ExchangedToken+`","expires_in":300,"issued_at":"`+fixture.LongAgoText+`"}`))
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
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header, proxy.Body}, answering(`{"access_token":"`+fixture.ExchangedToken+`","refresh_token":"`+fixture.RefreshToken+`","issued_at":"`+fixture.LongAgoText+`"}`))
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
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header, proxy.Query}, exchanging)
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
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, func(w http.ResponseWriter, r *http.Request) {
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
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answeringAs("application/x-www-form-urlencoded", "access_token="+fixture.ExchangedToken+"&expires_in=300"))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	values, err := url.ParseQuery(body)
	// Require a form that holds a stand-in in place of the token
	if err != nil || values.Get("access_token") == "" || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %q = %v, want a stand-in in place of the token", body, err)
	}
}

// A token a host hands back at any depth, under any spelling of a token's name, reaches the cage as a stand-in.
func TestProxyKeepsANestedTokenOnTheHost(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"data":{"accessToken":"`+fixture.ExchangedToken+`"},"list":[{"ID_TOKEN":"`+fixture.ExchangedToken+`"}]}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the token nowhere in the answer
	if strings.Contains(body, fixture.ExchangedToken) || !json.Valid([]byte(body)) {
		t.Errorf("cage read %q, want valid JSON without the token", body)
	}
}

// A token a host hands back inside an array under a token's name, at any depth, reaches the cage as a stand-in.
func TestProxyKeepsATokenInsideAnArrayOnTheHost(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"token":["`+fixture.ExchangedToken+`"],"data":{"id_token":[["`+fixture.ExchangedToken+`"]]}}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the token nowhere in the answer
	if strings.Contains(body, fixture.ExchangedToken) || !json.Valid([]byte(body)) {
		t.Errorf("cage read %q, want valid JSON without the token", body)
	}
}

// A token a long answer hands back reaches the cage masked wherever the answer repeats it, while the secret still
// waits for its value.
func TestProxyMasksATokenALongAnswerRepeats(t *testing.T) {
	pad := strings.Repeat("a", largeAnswer)
	in := intercepting(t, "", []string{proxy.Header}, answering(`{"pad":"`+pad+`","token":"`+fixture.ExchangedToken+`","echo":"`+fixture.ExchangedToken+`"}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the token nowhere in the answer
	if strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d bytes with the token in them, want it masked", len(body))
	}
}

// The stand-in of an access token whose answer names no lifetime and no registry token lasts, as only the registry
// token spec sets a default lifetime.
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
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"access_token":"`+fixture.ExchangedToken+`","token":"`+fixture.ExchangedToken+`","issued_at":"`+fixture.LongAgoText+`"}`))
	answer := exchanged(t, in, basicMarker())

	status, _, _ := send(t, in.client, http.MethodGet, hostURL("/v2/"), http.Header{"Authorization": {"Bearer " + answer["access_token"].(string)}}, "")

	// Require the request turned away before it reaches the host
	if status != http.StatusForbidden || len(in.got) != 0 {
		t.Errorf("GET = %d with %d requests at the host, want %d and none", status, len(in.got), http.StatusForbidden)
	}
}

// Every number in a token answer reaches the cage in the text the host wrote it in.
func TestProxyKeepsTheTextOfEveryNumber(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"token":"`+fixture.ExchangedToken+`","expires_in":300,"ratio":1.50,"big":12345678901234567890}`))

	_, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require each number as written
	if !strings.Contains(body, `"ratio":1.50`) || !strings.Contains(body, `"big":12345678901234567890`) {
		t.Errorf("cage read %q, want every number as written", body)
	}
}

// largeAnswer is longer than any limit on a body read whole.
const largeAnswer = 4 << 20

// A token answer of any size reaches the cage whole, with a stand-in in place of its token.
func TestProxyStreamsALargeTokenAnswer(t *testing.T) {
	pad := strings.Repeat("a", largeAnswer)
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"token":"`+fixture.ExchangedToken+`","pad":"`+pad+`"}`))

	status, _, body := send(t, in.client, http.MethodGet, hostURL(tokenPath), basicMarker(), "")

	// Require the whole answer without the token
	if status != http.StatusOK || !strings.Contains(body, pad) || strings.Contains(body, fixture.ExchangedToken) {
		t.Errorf("cage read %d and %d bytes, want %d, the padding whole and no token", status, len(body), http.StatusOK)
	}
}

// A token answer that breaks after the cage read part of it ends the connection, so the cage reads no clean end.
func TestProxyEndsATokenAnswerThatBreaksLate(t *testing.T) {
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
