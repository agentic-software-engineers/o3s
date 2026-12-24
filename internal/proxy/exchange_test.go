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
func exchanging(w http.ResponseWriter, r *http.Request) {
	// Answer a request for a token with the token
	if r.URL.Path == tokenPath {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"token":"`+fixture.ExchangedToken+`","access_token":"`+fixture.ExchangedToken+`","expires_in":300}`)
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
