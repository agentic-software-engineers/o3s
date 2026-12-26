package proxy_test

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// helperBasic is the Basic credential a tool sends with what o3s's credential helper hands it, its username and the
// marker.
func helperBasic(secret string) http.Header {
	return http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(config.DefaultUsername+":"+secret))}}
}

// The marker inside the Basic credential a helper hands out reaches the host as its secret on a method and path the
// binding allows.
func TestProxySwapsTheHelpersBasicCredentialUnderTheBindingsRules(t *testing.T) {
	in := bound(t, aBinding([]string{fixture.Method}, []string{fixture.PathGlob}))

	status, _, _ := send(t, in.client, fixture.Method, hostURL(fixture.InsidePath), helperBasic(fixture.SecretMarker), "")

	// Require the host to read its secret inside the credential
	if got, want := first(t, in.got).Header.Get("Authorization"), helperBasic(fixture.TokenValue).Get("Authorization"); status != http.StatusOK || got != want {
		t.Errorf("%s %s = %d, host read %q, want %d and %q", fixture.Method, fixture.InsidePath, status, got, http.StatusOK, want)
	}
}

// The marker inside the Basic credential a helper hands out gets 403 Forbidden on a method the binding leaves out,
// and the host reads nothing.
func TestProxyTurnsAwayTheHelpersBasicCredentialOutsideTheBindingsRules(t *testing.T) {
	in := bound(t, aBinding([]string{fixture.Method}, []string{fixture.PathGlob}))

	status, _, body := send(t, in.client, fixture.OtherMethod, hostURL(fixture.InsidePath), helperBasic(fixture.SecretMarker), "")

	rule := "secrets." + fixture.Secret + ".methods"
	// Require 403 Forbidden naming the rule, and nothing at the host
	if status != http.StatusForbidden || !strings.Contains(body, rule) || len(in.got) != 0 {
		t.Errorf("%s %s = %d %q with %d at the host, want %d naming %s and none", fixture.OtherMethod, fixture.InsidePath, status, body, len(in.got), http.StatusForbidden, rule)
	}
}
