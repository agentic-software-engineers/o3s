package proxy_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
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
	return func(w http.ResponseWriter, r *http.Request) {
		// Answer a request for a token with the body
		if r.URL.Path == tokenPath {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, body)
		}
	}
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

// The stand-in of an access token whose lifetime ran out reaches the host as the cage sent it.
func TestProxyDropsTheStandInOfAnEndedToken(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answering(`{"token":"`+fixture.ExchangedToken+`","expires_in":300,"issued_at":"`+fixture.LongAgoText+`"}`))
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
