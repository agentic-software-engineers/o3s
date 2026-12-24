package proxy_test

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// bound starts a proxy whose listed host binds the secrets, with a host behind it that answers with its status alone.
func bound(t *testing.T, secrets ...proxy.Secret) intercept {
	t.Helper()
	s, got := recording(t, silent)
	return interceptingAll(t, s, got, secrets...)
}

// aBinding is the token in a header of every request whose method and path its rules allow.
func aBinding(methods, paths []string) proxy.Secret {
	return proxy.Secret{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}, Methods: methods, Paths: paths}
}

// bearer is a header that carries the marker as a bearer token.
func bearer() http.Header {
	return http.Header{"Authorization": {"Bearer " + fixture.Marker}}
}

// The marker on a method and a path the binding allows reaches the host as its secret.
func TestProxySwapsTheMarkerOnAMethodAndPathTheBindingAllows(t *testing.T) {
	in := bound(t, aBinding([]string{fixture.Method}, []string{fixture.PathGlob}))

	status, _, _ := send(t, in.client, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	// Require the host to read its secret where the marker was
	if got, want := first(t, in.got).Header.Get("Authorization"), "Bearer "+fixture.TokenValue; status != http.StatusOK || got != want {
		t.Errorf("%s %s = %d, host read %q, want %d and %q", fixture.Method, fixture.InsidePath, status, got, http.StatusOK, want)
	}
}

// The marker on a method the binding leaves out gets 403 Forbidden naming the rule, and the host reads nothing.
func TestProxyTurnsAwayAMethodTheBindingLeavesOut(t *testing.T) {
	in := bound(t, aBinding([]string{fixture.Method}, nil))

	status, _, body := send(t, in.client, fixture.OtherMethod, hostURL(fixture.InsidePath), bearer(), "")

	rule := "secrets." + fixture.Secret + ".methods"
	// Require 403 Forbidden naming the rule
	if status != http.StatusForbidden || !strings.Contains(body, rule) {
		t.Errorf("%s %s = %d %q, want %d naming %s", fixture.OtherMethod, fixture.InsidePath, status, body, http.StatusForbidden, rule)
	}
	// Require the host to read nothing
	if len(in.got) != 0 {
		t.Errorf("host read %d requests, want none", len(in.got))
	}
}

// The marker on a path outside the binding's globs gets 403 Forbidden naming the rule.
func TestProxyTurnsAwayAPathOutsideTheBinding(t *testing.T) {
	in := bound(t, aBinding(nil, []string{fixture.PathGlob}))

	status, _, body := send(t, in.client, fixture.Method, hostURL(fixture.OutsidePath), bearer(), "")

	rule := "secrets." + fixture.Secret + ".paths"
	// Require 403 Forbidden naming the rule, and nothing at the host
	if status != http.StatusForbidden || !strings.Contains(body, rule) || len(in.got) != 0 {
		t.Errorf("%s %s = %d %q with %d at the host, want %d naming %s and none", fixture.Method, fixture.OutsidePath, status, body, len(in.got), http.StatusForbidden, rule)
	}
}

// A path glob reads the path without its query, with * inside one segment.
func TestProxyMatchesAPathWithoutItsQuery(t *testing.T) {
	in := bound(t, aBinding(nil, []string{fixture.SegmentGlob}))

	status, _, _ := send(t, in.client, fixture.Method, hostURL(fixture.InsidePath+"?next="+fixture.OutsidePath), bearer(), "")

	// Require the request to reach the host
	if status != http.StatusOK {
		t.Errorf("%s %s = %d, want %d", fixture.Method, fixture.InsidePath, status, http.StatusOK)
	}
}

// A path that climbs out of a glob's folder with a dot segment matches no glob.
func TestProxyTurnsAwayAPathWithADotSegment(t *testing.T) {
	in := bound(t, aBinding(nil, []string{fixture.PathGlob}))

	status, _, _ := send(t, in.client, fixture.Method, hostURL("/v4/.."+fixture.OutsidePath), bearer(), "")

	// Require 403 Forbidden
	if status != http.StatusForbidden {
		t.Errorf("%s /v4/..%s = %d, want %d", fixture.Method, fixture.OutsidePath, status, http.StatusForbidden)
	}
}

// A request without the marker goes through whatever its method and path, since the binding's rules hold the secret
// alone.
func TestProxyPassesARequestWithoutTheMarker(t *testing.T) {
	in := bound(t, aBinding([]string{fixture.Method}, []string{fixture.PathGlob}))

	status, _, _ := send(t, in.client, fixture.OtherMethod, hostURL(fixture.OutsidePath), nil, "")

	// Require the request to reach the host
	if status != http.StatusOK || len(in.got) != 1 {
		t.Errorf("%s %s = %d with %d at the host, want %d and one", fixture.OtherMethod, fixture.OutsidePath, status, len(in.got), http.StatusOK)
	}
}

// A binding whose end has come turns its marker away, naming its end.
func TestProxyTurnsAwayTheMarkerOfAnEndedBinding(t *testing.T) {
	ended := aBinding(nil, nil)
	ended.Until = time.Now().Add(-time.Minute)
	in := bound(t, ended)

	status, _, body := send(t, in.client, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	rule := "secrets." + fixture.Secret + ".expires"
	// Require 403 Forbidden naming the end
	if status != http.StatusForbidden || !strings.Contains(body, rule) {
		t.Errorf("%s %s = %d %q, want %d naming %s", fixture.Method, fixture.InsidePath, status, body, http.StatusForbidden, rule)
	}
}

// A turned away request writes one deny event that names the rule and the secret.
func TestProxyRecordsTheRuleThatTurnsTheMarkerAway(t *testing.T) {
	in := bound(t, aBinding([]string{fixture.Method}, nil))

	_, _, _ = send(t, in.client, fixture.OtherMethod, hostURL(fixture.InsidePath), bearer(), "")

	want := []string{
		"NET:OPEN ALLOWED " + fixture.Host + ":443 [rule:" + fixture.Host + " phase:run]",
		"HTTP:POST DENIED POST https://" + fixture.Host + fixture.InsidePath + " [rule:secrets." + fixture.Secret + ".methods phase:run secret:" + fixture.Secret + "]",
	}
	// Require the tunnel and the one refusal
	if diff := cmp.Diff(want, messages(t, in.log)); diff != "" {
		t.Errorf("log (-want +got):\n%s", diff)
	}
	// Require one deny event in the audit file
	if n := strings.Count(in.file.String(), `"name":"secrets.`+fixture.Secret+`.methods"`); n != 1 {
		t.Errorf("audit file names the rule %d times, want once:\n%s", n, in.file.String())
	}
}

// A site that names one header swaps the marker in that header alone, by its name in any case.
func TestProxySwapsTheMarkerInTheNamedHeaderAlone(t *testing.T) {
	in := bound(t, proxy.Secret{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{"header:" + strings.ToLower(fixture.HeaderName)}})

	_, _, _ = send(t, in.client, fixture.Method, hostURL("/"), http.Header{fixture.HeaderName: {"Bearer " + fixture.Marker}, fixture.OtherHeaderName: {fixture.Marker}}, "")

	got := first(t, in.got).Header
	// Require the secret in the named header and the marker in the other
	if got.Get(fixture.HeaderName) != "Bearer "+fixture.TokenValue || got.Get(fixture.OtherHeaderName) != fixture.Marker {
		t.Errorf("host read %s %q and %s %q, want the secret in %s alone", fixture.HeaderName, got.Get(fixture.HeaderName), fixture.OtherHeaderName, got.Get(fixture.OtherHeaderName), fixture.HeaderName)
	}
}

// A site that names one header swaps the marker inside a Basic credential there, as git sends its password.
func TestProxySwapsTheMarkerInsideABasicCredentialOfTheNamedHeader(t *testing.T) {
	in := bound(t, proxy.Secret{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{fixture.HeaderSite}})
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(fixture.Repo+":"+fixture.Marker))

	_, _, _ = send(t, in.client, fixture.Method, hostURL("/"), http.Header{fixture.HeaderName: {basic}}, "")

	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(fixture.Repo+":"+fixture.TokenValue))
	// Require the host to decode its secret where the marker was
	if got := first(t, in.got).Header.Get(fixture.HeaderName); got != want {
		t.Errorf("host read %s %q, want %q", fixture.HeaderName, got, want)
	}
}

// Two secrets bound to one host each go with the requests their own rules allow.
func TestProxySwapsInTheSecretWhoseRulesAllowTheRequest(t *testing.T) {
	reader := aBinding([]string{fixture.Method}, nil)
	writer := proxy.Secret{Name: fixture.OtherSecret, Value: fixture.SecretValue, Sites: []string{proxy.Header}, Methods: []string{fixture.OtherMethod}}
	in := bound(t, reader, writer)

	_, _, _ = send(t, in.client, fixture.Method, hostURL("/"), bearer(), "")
	_, _, _ = send(t, in.client, fixture.OtherMethod, hostURL("/"), bearer(), "")

	got := []string{first(t, in.got).Header.Get("Authorization"), first(t, in.got).Header.Get("Authorization")}
	// Require each request to carry its own secret
	if diff := cmp.Diff([]string{"Bearer " + fixture.TokenValue, "Bearer " + fixture.SecretValue}, got); diff != "" {
		t.Errorf("host read (-want +got):\n%s", diff)
	}
}

// One binding that names several headers and a path glob swaps the marker in whichever of its headers carries it on
// a path inside the glob, and turns the marker away on a path outside it.
func TestProxySwapsTheMarkerInEachHeaderOneBindingNames(t *testing.T) {
	in := bound(t, proxy.Secret{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{fixture.HeaderSite, "header:" + fixture.OtherHeaderName, "header:X-Goog-Api-Key"}, Paths: []string{"/inference/**"}})

	_, _, _ = send(t, in.client, fixture.OtherMethod, hostURL("/inference/anthropic/v1/messages"), http.Header{fixture.OtherHeaderName: {fixture.Marker}}, "")
	outside, _, _ := send(t, in.client, fixture.OtherMethod, hostURL(fixture.OutsidePath), http.Header{"X-Goog-Api-Key": {fixture.Marker}}, "")

	// Require the secret in the header that carried the marker inside the glob
	if got := first(t, in.got).Header.Get(fixture.OtherHeaderName); got != fixture.TokenValue {
		t.Errorf("host read %s %q, want %q", fixture.OtherHeaderName, got, fixture.TokenValue)
	}
	// Require the marker outside the glob turned away
	if outside != http.StatusForbidden || len(in.got) != 0 {
		t.Errorf("%s %s = %d with %d at the host, want %d and none", fixture.OtherMethod, fixture.OutsidePath, outside, len(in.got), http.StatusForbidden)
	}
}

// The marker on a port the binding names reaches the host as its secret.
func TestProxySwapsTheMarkerOnAPortTheBindingNames(t *testing.T) {
	sec := aBinding(nil, nil)
	sec.Ports = []int{fixture.Port}
	in := bound(t, sec)

	status, _, _ := send(t, in.client, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	// Require the host to read its secret where the marker was
	if got, want := first(t, in.got).Header.Get("Authorization"), "Bearer "+fixture.TokenValue; status != http.StatusOK || got != want {
		t.Errorf("%s on port %d = %d, host read %q, want %d and %q", fixture.Method, fixture.Port, status, got, http.StatusOK, want)
	}
}

// The marker on a port outside the binding gets 403 Forbidden naming the rule, and the host reads nothing.
func TestProxyTurnsAwayAPortOutsideTheBinding(t *testing.T) {
	sec := aBinding(nil, nil)
	sec.Ports = []int{fixture.OtherPort}
	in := bound(t, sec)

	status, _, body := send(t, in.client, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	rule := "secrets." + fixture.Secret + ".ports"
	// Require 403 Forbidden naming the rule, and nothing at the host
	if status != http.StatusForbidden || !strings.Contains(body, rule) || len(in.got) != 0 {
		t.Errorf("%s on port %d = %d %q with %d requests at the host, want %d naming %s and none", fixture.Method, fixture.Port, status, body, len(in.got), http.StatusForbidden, rule)
	}
}
