package proxy_test

import (
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// answeringScopes is a host that names the scopes in the header the forge names them in, where it names any.
func answeringScopes(scopes string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		// Name the scopes where the host names any
		if scopes != "" {
			w.Header().Set(tokenscopes.Header, scopes)
		}
	}
}

// The proxy notes the scopes the host names in its answer to a request that carried one secret, by the secret's name
// and the host, and notes nothing for a request that carried none or an answer that names none.
func TestProxyNotesTheScopesTheHostNamesForTheSecret(t *testing.T) {
	carried := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answeringScopes("repo, user"))
	bare := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answeringScopes("repo, user"))
	unnamed := intercepting(t, fixture.TokenValue, []string{proxy.Header}, answeringScopes(""))
	marked := http.Header{"Authorization": {"Bearer " + fixture.SecretMarker}}

	_, _, _ = send(t, carried.client, http.MethodGet, hostURL("/user"), marked, "")
	_, _, _ = send(t, bare.client, http.MethodGet, hostURL("/user"), nil, "")
	_, _, _ = send(t, unnamed.client, http.MethodGet, hostURL("/user"), marked, "")

	got := [][][3]string{carried.scopes.taken(), bare.scopes.taken(), unnamed.scopes.taken()}
	want := [][][3]string{{{fixture.Secret, fixture.Host, "repo, user"}}, nil, nil}
	// Require the scopes of the answer to the secret's request alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("notes of the carried, the bare and the unnamed (-want +got):\n%s", diff)
	}
}

// The scopes of an answer to a request that carried two secrets belong to neither alone, so the proxy notes none.
func TestProxyNotesNoScopesForARequestWithTwoSecrets(t *testing.T) {
	s, got := recording(t, answeringScopes("repo"))
	in := interceptingAll(t, s, got,
		proxy.Secret{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}},
		proxy.Secret{Name: fixture.OtherSecret, Value: fixture.ExchangedToken, Sites: []string{proxy.Header}})

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/user"), http.Header{"Authorization": {"Bearer " + fixture.SecretMarker + " " + fixture.OtherSecretMarker}}, "")

	carried := first(t, in.got).Header.Get("Authorization")
	// Require both secrets carried and no note
	if notes := in.scopes.taken(); len(notes) > 0 || carried != "Bearer "+fixture.TokenValue+" "+fixture.ExchangedToken {
		t.Errorf("host read %q, notes = %v, want both secrets and no note", carried, notes)
	}
}
