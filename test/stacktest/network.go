package stacktest

import (
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// ProxyIssuer is the name of the CA behind every certificate the proxy shows for a host with a secret.
const ProxyIssuer = "Egress Proxy CA"

// Homes names the homes a network case holds on, one bit for each home.
type Homes uint8

// The homes a cage lives in.
const (
	// ProcessHome is the home whose cage runs on the machine itself, behind the host process.
	ProcessHome Homes = 1 << iota
	// VMHome is the home whose cage runs in a VM of its own, its builds captured inside the VM.
	VMHome
)

// String names the homes as a sentence does.
func (h Homes) String() string {
	var names []string
	// Name every home the set holds
	for _, home := range []struct {
		bit  Homes
		name string
	}{{ProcessHome, "process"}, {VMHome, "VM"}} {
		// Name a home the set holds
		if h&home.bit != 0 {
			names = append(names, home.name)
		}
	}
	return strings.Join(names, " and ")
}

// EveryHome names every home, for a case whose behavior holds wherever the cage lives.
const EveryHome = ProcessHome | VMHome

// never is the time a transfer takes where curl names none, past every limit.
const never = time.Duration(math.MaxInt64)

// fast is how long a refusal may take to reach the client, well below any client's own timeout.
const fast = 5 * time.Second

// uploadSize is the size of the body the upload case sends, larger than any buffer on the way.
const uploadSize = 8 << 20

// timedFor is how long the timed case opens its host, and timedPast how long after the opening it asks again.
const (
	timedFor  = 90 * time.Second
	timedPast = 95 * time.Second
)

// commitID is a full commit ID as git prints it.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// NetworkHome is a home whose cage the network cases reach, whichever way its suite raised it.
type NetworkHome interface {
	// Kind names the home, which picks the cases that run on it.
	Kind() Homes
	// Settings is the file on this machine that holds the home's allowlist, which o3s firewall edits.
	Settings(t *testing.T) string
	// O3s runs o3s for the home with the input given on stdin, and hands back what it printed on stdout.
	O3s(t *testing.T, in string, args ...string) (string, error)
	// InCage runs the shell script in the running cage as its user, with the cage's own environment, and hands back
	// what it printed on stdout.
	InCage(t *testing.T, script string) (string, error)
	// InBuild runs the shell script in a container of the cage's image on the engine the home's builds run on, with
	// no proxy named, and hands back what it printed on stdout. A home whose builds the host process leaves alone
	// holds no case that calls it.
	InBuild(t *testing.T, script string) (string, error)
}

// networkCases are the behaviors a cage keeps on its way out, each one from a pain point other sandboxes met.
type networkCases struct {
	h NetworkHome
}

// TheNetworkCases runs every network case on the home, each as a subtest that names the homes it holds on, skips the
// others, and leaves the allowlist as it found it.
func TheNetworkCases(t *testing.T, h NetworkHome) {
	t.Helper()
	c := networkCases{h: h}
	t.Run("answers a build's lookup with a stand-in address", c.answersABuildsLookupWithAStandIn)
	t.Run("carries a build's flow with no proxy named to a host listed for builds", c.carriesABuildsFlowWithNoProxyNamed)
	t.Run("carries a large download whole", c.carriesALargeDownloadWhole)
	t.Run("clones a repository over HTTPS", c.clonesARepositoryOverHTTPS)
	t.Run("closes a timed host at its end", c.closesATimedHostAtItsEnd)
	t.Run("holds the proxy variables as the stack writes them", c.holdsTheProxyVariablesAsWritten)
	t.Run("keeps HTTP/2 through the interception of a host with a secret", c.keepsHTTP2ThroughTheInterception)
	t.Run("reaches a listed host and is refused an unlisted one", c.reachesTheListedHostsAlone)
	t.Run("reaches the SSH host of git through the bridge", c.reachesTheSSHHostOfGit)
	t.Run("refuses IPv6 literals at once, direct and through the proxy", c.refusesIPv6LiteralsAtOnce)
	t.Run("refuses a redirect to an unlisted host", c.refusesARedirectToAnUnlistedHost)
	t.Run("refuses an unlisted host at once with the proxy's answer", c.refusesAnUnlistedHostAtOnce)
	t.Run("resolves a listed name over TCP as over UDP", c.resolvesOverTCPAsOverUDP)
	t.Run("settles an upload that waits for 100-continue through the interception", c.settlesAnUploadThatWaitsToContinue)
}

// A build's lookup inside the VM gets a stand-in address, which leads the build's flow to the host's build proxy by
// name.
func (c networkCases) answersABuildsLookupWithAStandIn(t *testing.T) {
	c.on(t, VMHome)

	out, err := c.h.InBuild(t, `getent hosts `+fixture.ImageRegistry)

	f := strings.Fields(out)
	// Require an address from the stand-in range
	if err != nil || len(f) == 0 || !standIn(f[0]) {
		t.Errorf("getent hosts %s in a build = %v, %q, want an address in %s", fixture.ImageRegistry, err, out, fixture.StandInRange)
	}
}

// A build's tool that names no proxy reaches a host listed for builds through the capture, and a host left out stays
// out of reach.
func (c networkCases) carriesABuildsFlowWithNoProxyNamed(t *testing.T) {
	c.on(t, VMHome)

	out, err := c.h.InBuild(t, fmt.Sprintf(`env -u HTTPS_PROXY -u https_proxy -u ALL_PROXY -u all_proxy `+
		`curl -sS -o /dev/null --max-time 20 -w '%%{http_code} ' https://%s/v2/; `+
		`curl -sS -o /dev/null --max-time 20 -w '%%{http_code}' https://%s/ 2>/dev/null; true`, fixture.ImageRegistry, fixture.RefusedName))

	// Require the registry's own 401 and no answer from the host left out
	if err != nil || strings.TrimSpace(out) != "401 000" {
		t.Errorf("a build's requests with no proxy named = %v, %q, want the registry's 401 and nothing from %s", err, out, fixture.RefusedName)
	}
}

// A large download from a listed host arrives whole, its digest matching the one the registry names.
func (c networkCases) carriesALargeDownloadWhole(t *testing.T) {
	c.on(t, EveryHome)
	defer c.allow(t, fixture.ImageRegistry)()
	defer c.allow(t, fixture.LayerHost)()

	out, err := c.h.InCage(t, registryScript+`
layer=$(curl -fsS -H "$auth" -H "Accept: $manifest_type" "$registry/manifests/$manifest" | yq -r '.layers | sort_by(.size) | .[-1].digest')
got=$(curl -fsSL -H "$auth" "$registry/blobs/$layer" | sha256sum | cut -d ' ' -f 1)
echo "$layer sha256:$got"
`)

	f := strings.Fields(out)
	// Require the largest layer of the cage's image, its content hashing to its digest
	if err != nil || len(f) != 2 || f[0] != f[1] {
		t.Errorf("the largest layer's digest and the hash of its download = %v, %q, want the two equal", err, out)
	}
}

// git clones a repository from a listed host over HTTPS, its fetch a POST through the proxy.
func (c networkCases) clonesARepositoryOverHTTPS(t *testing.T) {
	c.on(t, EveryHome)
	defer c.allow(t, fixture.GitHost)()

	out, err := c.h.InCage(t, fmt.Sprintf(`dir=$(mktemp -d) && `+
		`git clone -q --depth 1 --filter=blob:none --no-checkout https://%s/%s.git "$dir/clone" && `+
		`git -C "$dir/clone" rev-parse HEAD; rm -rf "$dir"`, fixture.GitHost, release.Repo))

	// Require the clone's commit
	if err != nil || !commitID.MatchString(strings.TrimSpace(out)) {
		t.Errorf("git clone over HTTPS = %v, %q, want a commit", err, out)
	}
}

// A host allowed for a set time is reachable until its end and refused after it, with the cage running throughout.
func (c networkCases) closesATimedHostAtItsEnd(t *testing.T) {
	c.on(t, EveryHome)
	opened := time.Now()
	defer c.allow(t, fixture.GitHost, "--for", strconv.Itoa(int(timedFor.Seconds()))+"s")()

	before, err := c.h.InCage(t, `curl -sS -o /dev/null --max-time 10 -w '%{http_connect}' https://`+fixture.GitHost+` 2>/dev/null; true`)
	time.Sleep(time.Until(opened.Add(timedPast)))
	after, _ := c.h.InCage(t, `curl -sS -o /dev/null --max-time 10 -w '%{http_connect}' https://`+fixture.GitHost+` 2>/dev/null; true`)

	// Require the host reached while it was open and refused after its end
	if err != nil || strings.TrimSpace(before) != "200" || strings.TrimSpace(after) != "403" {
		t.Errorf("the tunnel to %s before and after its end = %v, %q, %q, want 200 and then 403", fixture.GitHost, err, before, after)
	}
}

// The cage holds every proxy variable as the stack's proxy file writes it, quotes and separators kept.
func (c networkCases) holdsTheProxyVariablesAsWritten(t *testing.T) {
	c.on(t, EveryHome)
	data, err := os.ReadFile(filepath.Join(Repo(t), "internal", "home", "stack", "proxy.env"))
	// Stop when the stack's proxy file fails to read
	if err != nil {
		t.Fatalf("Setup: read proxy.env = %v", err)
	}
	want := map[string]string{}
	// Take every assignment, past comments and blank lines
	for line := range strings.Lines(string(data)) {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		// Take a line that assigns a variable
		if ok && !strings.HasPrefix(name, "#") {
			want[name] = value
		}
	}

	got := map[string]string{}
	// Read each variable inside the cage
	for name := range want {
		out, _ := c.h.InCage(t, "printenv "+name)
		got[name] = strings.TrimSuffix(out, "\n")
	}

	// Require every variable as written
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("proxy variables in the cage (-proxy.env +cage):\n%s", diff)
	}
}

// A host with a secret keeps HTTP/2 through the proxy that opens its traffic, which gRPC clients need.
func (c networkCases) keepsHTTP2ThroughTheInterception(t *testing.T) {
	c.on(t, EveryHome)
	defer c.allow(t, fixture.ImageRegistry)()
	defer c.withASecret(t, fixture.ImageRegistry)()

	out, err := c.h.InCage(t, `curl -sS -v --http2 -o /dev/null --max-time 20 https://`+fixture.ImageRegistry+`/v2/ 2>&1`)

	// Require the proxy's certificate and an answer over HTTP/2
	if err != nil || !strings.Contains(out, ProxyIssuer) || !strings.Contains(out, "< HTTP/2 ") {
		t.Errorf("curl --http2 to a host with a secret = %v\n%s\nwant an answer over HTTP/2 behind a certificate by %s", err, out, ProxyIssuer)
	}
}

// The cage reaches a host the allowlist holds through the proxy, and an unlisted host stays refused.
func (c networkCases) reachesTheListedHostsAlone(t *testing.T) {
	c.on(t, EveryHome)
	defer c.allow(t, fixture.GitHost)()

	_, listed := c.h.InCage(t, `curl -fsS -o /dev/null --max-time 20 https://`+fixture.GitHost)
	_, unlisted := c.h.InCage(t, `curl -fsS -o /dev/null --max-time 10 https://`+fixture.OtherHost)

	// Require the listed host reached and the unlisted one refused
	if listed != nil || unlisted == nil {
		t.Errorf("curl %s = %v, curl %s = %v, want the first through and the second refused", fixture.GitHost, listed, fixture.OtherHost, unlisted)
	}
}

// The ssh command git runs reaches a listed host through the bridge, far enough for the host to ask for a key.
func (c networkCases) reachesTheSSHHostOfGit(t *testing.T) {
	c.on(t, EveryHome)
	defer c.allow(t, fixture.GitHost, "--port", strconv.Itoa(fixture.OtherPort))()

	out, _ := c.h.InCage(t, `eval "$GIT_SSH_COMMAND" -o BatchMode=yes -o StrictHostKeyChecking=accept-new -T git@`+fixture.GitHost+` 2>&1; true`)

	// Require the host's own answer to a session that holds no key
	if !strings.Contains(out, "Permission denied (publickey)") {
		t.Errorf("ssh git@%s through the bridge = %q, want the host to ask for a key", fixture.GitHost, out)
	}
}

// An IPv6 literal fails at once on the cage's own route and gets the proxy's refusal through the proxy, an address
// on the internet, a metadata server's and one an IPv4 address hides in alike.
func (c networkCases) refusesIPv6LiteralsAtOnce(t *testing.T) {
	c.on(t, EveryHome)
	literals := []string{fixture.AddressV6, fixture.MappedMetadataAddressV6, fixture.MetadataAddressV6}

	// Try every literal on each route as a subtest of its own
	for _, literal := range literals {
		t.Run(literal+" direct", func(t *testing.T) {
			url := "https://[" + literal + "]/"

			out, err := c.h.InCage(t, `curl --noproxy '*' -sS -o /dev/null --connect-timeout 20 -w '%{http_code} %{time_total}' `+url+` 2>/dev/null; true`)

			code, took := written(out)
			// Require the direct connection to fail within moments
			if err != nil || code != "000" || took > fast {
				t.Errorf("a direct connection to %s = %v, %q, want it failed within %s", url, err, out, fast)
			}
		})
		t.Run(literal+" through the proxy", func(t *testing.T) {
			url := "https://[" + literal + "]/"

			out, err := c.h.InCage(t, `env -u NO_PROXY -u no_proxy curl -sS -o /dev/null --max-time 20 -w '%{http_connect} %{time_total}' `+url+` 2>/dev/null; true`)

			code, took := written(out)
			// Require the proxy's refusal within moments
			if err != nil || code != "403" || took > fast {
				t.Errorf("a tunnel to %s = %v, %q, want the proxy's 403 within %s", url, err, out, fast)
			}
		})
	}
}

// A listed host's redirect to a host the allowlist leaves out ends at the proxy's refusal, as the first request would.
func (c networkCases) refusesARedirectToAnUnlistedHost(t *testing.T) {
	c.on(t, EveryHome)
	defer c.allow(t, fixture.ImageRegistry)()

	out, err := c.h.InCage(t, registryScript+`
config=$(curl -fsS -H "$auth" -H "Accept: $manifest_type" "$registry/manifests/$manifest" | yq -r '.config.digest')
curl -sS -L -o /dev/null --max-time 20 -w '%{http_connect} %{num_redirects}' -H "$auth" "$registry/blobs/$config" 2>/dev/null || true
`)

	f := strings.Fields(out)
	// Require the redirect followed and the tunnel to its host refused
	if err != nil || len(f) != 2 || f[0] != "403" || f[1] != "1" {
		t.Errorf("a blob download redirected to %s = %v, %q, want the proxy's 403 after one redirect", fixture.LayerHost, err, out)
	}
}

// A host the allowlist leaves out gets the proxy's refusal within moments, so a client fails fast with a reason.
func (c networkCases) refusesAnUnlistedHostAtOnce(t *testing.T) {
	c.on(t, EveryHome)

	out, err := c.h.InCage(t, `curl -sS -o /dev/null --max-time 20 -w '%{http_connect} %{time_total}' https://`+fixture.RefusedName+` 2>/dev/null; true`)

	code, took := written(out)
	// Require the proxy's refusal within moments
	if err != nil || code != "403" || took > fast {
		t.Errorf("a tunnel to %s = %v, %q, want the proxy's 403 within %s", fixture.RefusedName, err, out, fast)
	}
}

// A listed name resolves over TCP as it does over UDP, the way a client asks again for an answer too long for a
// datagram.
func (c networkCases) resolvesOverTCPAsOverUDP(t *testing.T) {
	c.on(t, VMHome)
	defer c.allow(t, fixture.ImageRegistry)()

	out, err := c.h.InCage(t, `getent hosts `+fixture.ImageRegistry+` >/dev/null && RES_OPTIONS=use-vc getent hosts `+fixture.ImageRegistry)

	// Require an answer over both
	if err != nil || !strings.Contains(out, fixture.ImageRegistry) {
		t.Errorf("getent hosts %s over UDP and then TCP = %v, %q, want an answer over both", fixture.ImageRegistry, err, out)
	}
}

// An upload that waits for 100-continue gets the host's own answer through the proxy that opens its traffic, in
// place of a wait that never ends.
func (c networkCases) settlesAnUploadThatWaitsToContinue(t *testing.T) {
	c.on(t, EveryHome)
	defer c.allow(t, fixture.ImageRegistry)()
	defer c.withASecret(t, fixture.ImageRegistry)()

	out, err := c.h.InCage(t, fmt.Sprintf(`head -c %d /dev/zero | `+
		`curl -sS --http1.1 -o /dev/null --max-time 60 -H 'Expect: 100-continue' -X PUT --data-binary @- -w '%%{http_code}' https://%s/v2/ 2>/dev/null; true`,
		uploadSize, fixture.ImageRegistry))

	code, _ := written(out)
	// Require the host's own refusal of the upload, a client error, in place of no answer or the proxy's failure
	if err != nil || !strings.HasPrefix(code, "4") {
		t.Errorf("an upload to %s that waits for 100-continue = %v, %q, want the host's own 4xx", fixture.ImageRegistry, err, out)
	}
}

// registryScript names the cage's image in the registry and reads the manifest of this machine's architecture, as
// an engine does before it pulls, leaving the registry's address, the authorization, the manifest's type and its
// digest in variables.
var registryScript = fmt.Sprintf(`set -e
registry=https://%[1]s/v2/%[2]s
auth="Authorization: Bearer $(curl -fsS "https://%[1]s/token?scope=repository:%[2]s:pull" | yq -r .token)"
manifest_type=application/vnd.oci.image.manifest.v1+json
manifest=$(curl -fsS -H "$auth" -H "Accept: application/vnd.oci.image.index.v1+json" "$registry/manifests/latest" | yq -r ".manifests[] | select(.platform.architecture == \"$(dpkg --print-architecture)\") | .digest" | head -n 1)
`, fixture.ImageRegistry, strings.TrimPrefix(release.CageImage, fixture.ImageRegistry+"/"))

// on skips the case on a home it leaves out, so each case names the homes it holds on as it starts.
func (c networkCases) on(t *testing.T, homes Homes) {
	t.Helper()
	// Skip a case on a home it leaves out
	if homes&c.h.Kind() == 0 {
		t.Skipf("holds on the %s home alone", homes)
	}
}

// allow opens the host to the cage with the flags given, once the proxy lets it through, and hands back what puts
// the home's allowlist back as it stood before, every entry with each of its reasons, once the proxy answers the host
// as it did then.
func (c networkCases) allow(t *testing.T, host string, flags ...string) func() {
	t.Helper()
	port := fixture.Port
	// Take the port the flags name, where they name one
	for i, flag := range flags {
		// Read the value that follows the port's flag
		if flag == "--port" && i+1 < len(flags) {
			port, _ = strconv.Atoi(flags[i+1])
		}
	}
	path := c.h.Settings(t)
	saved, err := os.ReadFile(path)
	// Stop when the home's settings fail to read
	if err != nil {
		t.Fatalf("Setup: read the home's settings = %v", err)
	}
	info, err := os.Stat(path)
	// Stop when the settings' mode stays unknown
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	before := c.allowlist(t)
	// Stop when the host stays closed
	if out, err := c.h.O3s(t, "", append([]string{"firewall", "add", host}, flags...)...); err != nil {
		t.Fatalf("Setup: o3s firewall add %s = %v\n%s", host, err, out)
	}
	c.settle(t, host, port, true)
	return func() {
		// Note settings that fail to come back, which every later case and subtest reads
		if err := atomicfile.Write(path, saved, info.Mode().Perm()); err != nil {
			t.Errorf("Teardown: write the home's settings back = %v", err)
			return
		}
		// Note an allowlist that reads otherwise than before the case
		if after := c.allowlist(t); !cmp.Equal(before, after) {
			t.Errorf("Teardown: the allowlist after the case differs (-before +after):\n%s", cmp.Diff(before, after))
		}
		c.settle(t, host, port, before.opens(host, port))
	}
}

// allowlist is the home's allowlist as o3s firewall --json writes it.
type allowlist struct {
	Allowed []allowed `json:"allowed"`
}

// allowed is one entry of the allowlist as o3s firewall --json writes it.
type allowed struct {
	Host     string `json:"host"`
	Ports    []int  `json:"ports"`
	Expires  string `json:"expires,omitempty"`
	Secret   string `json:"secret,omitempty"`
	NeededBy struct {
		Build []string `json:"build,omitempty"`
		Run   []string `json:"run,omitempty"`
	} `json:"neededBy"`
}

// opens reports whether the allowlist opens the host's port to the cage, which takes an entry the run needs.
func (a allowlist) opens(host string, port int) bool {
	return slices.ContainsFunc(a.Allowed, func(e allowed) bool {
		return e.Host == host && slices.Contains(e.Ports, port) && len(e.NeededBy.Run) > 0
	})
}

// allowlist reads the home's allowlist through o3s firewall --json.
func (c networkCases) allowlist(t *testing.T) allowlist {
	t.Helper()
	out, err := c.h.O3s(t, "", "firewall", "--json")
	var a allowlist
	// Stop when the allowlist fails to read
	if err != nil || json.Unmarshal([]byte(out), &a) != nil {
		t.Fatalf("o3s firewall --json = %v\n%s", err, out)
	}
	return a
}

// settle waits until the proxy answers a tunnel to the host and port as the allowlist has it, through where it opens
// and with its refusal where it stays shut, as it does once the host process takes in a change to the allowlist.
func (c networkCases) settle(t *testing.T, host string, port int, open bool) {
	t.Helper()
	status := "403"
	// Wait for the tunnel to open where the allowlist opens it
	if open {
		status = "200"
	}
	ask := `curl -s -o /dev/null --max-time 10 -w '%{http_connect}' https://` + net.JoinHostPort(host, strconv.Itoa(port)) + `/`
	out, err := c.h.InCage(t, `for _ in $(seq 30); do [ "$(`+ask+`)" = `+status+` ] && exit 0; sleep 1; done; exit 1`)
	// Stop when the proxy keeps its earlier answer
	if err != nil {
		t.Fatalf("Setup: a tunnel to %s:%d = %v, %q, want %s within 30s", host, port, err, out, status)
	}
}

// withASecret binds the fixture's secret to a host allow opened, once the proxy opens its traffic, and hands back what
// takes the secret out of the store again. The host's binding leaves with the allowlist allow puts back.
func (c networkCases) withASecret(t *testing.T, host string) func() {
	t.Helper()
	// Stop when the secret stays unstored
	if out, err := c.h.O3s(t, fixture.TokenValue+"\n", "secret", "add", fixture.Secret); err != nil {
		t.Fatalf("Setup: o3s secret add %s = %v\n%s", fixture.Secret, err, out)
	}
	// Stop when the host stays sealed
	if out, err := c.h.O3s(t, "", "firewall", "add", host, "--secret", fixture.Secret); err != nil {
		t.Fatalf("Setup: o3s firewall add %s --secret %s = %v\n%s", host, fixture.Secret, err, out)
	}
	ask := `curl -sS -v -o /dev/null --max-time 10 https://` + host + `/ 2>&1 | grep -q '` + ProxyIssuer + `'`
	// Stop when the proxy keeps the host sealed
	if out, err := c.h.InCage(t, `for _ in $(seq 30); do `+ask+` && exit 0; sleep 1; done; exit 1`); err != nil {
		t.Fatalf("Setup: the proxy's certificate for %s = %v, %q, want it within 30s", host, err, out)
	}
	return func() {
		// Note a secret that outlives its case
		if out, err := c.h.O3s(t, "", "secret", "rm", fixture.Secret, "--yes"); err != nil {
			t.Errorf("Teardown: o3s secret rm %s = %v\n%s", fixture.Secret, err, out)
		}
	}
}

// standIn reports whether the text is an address from the range the stand-in addresses come from.
func standIn(text string) bool {
	addr, err := netip.ParseAddr(text)
	return err == nil && netip.MustParsePrefix(fixture.StandInRange).Contains(addr)
}

// written reads what curl wrote out after a transfer, a status first and the seconds the transfer took second, and
// hands back the status, with the time as a duration, or past every limit where curl wrote none.
func written(out string) (string, time.Duration) {
	f := strings.Fields(out)
	// Hand back no status where curl wrote none
	if len(f) == 0 {
		return "", never
	}
	// Hand back the status alone where curl wrote no time
	if len(f) < 2 {
		return f[0], never
	}
	seconds, err := strconv.ParseFloat(f[1], 64)
	// Hand back the status with no time where the time fails to read
	if err != nil {
		return f[0], never
	}
	return f[0], time.Duration(seconds * float64(time.Second))
}
