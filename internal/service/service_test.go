package service_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/rights"
	"github.com/agentic-software-engineers/o3s/internal/service"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// syncWriter lets the service's goroutines write the log one at a time.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

// Write writes the bytes while every other write waits.
func (s *syncWriter) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(b)
}

// aHome is a home's files in a folder of their own, with the hosts the changes allow and the secrets given.
type aHome struct {
	files service.Files
	log   *bytes.Buffer
	audit *syncWriter
}

// homeWith writes a home whose allowlist takes the changes and whose secrets file holds the lines.
func homeWith(t *testing.T, changes []config.Change, secretLines ...string) aHome {
	t.Helper()
	dir := t.TempDir()
	h := aHome{files: service.Files{Config: filepath.Join(dir, config.File), Secrets: filepath.Join(dir, "secrets.env"), Grants: filepath.Join(dir, "state", grants.File), Scopes: filepath.Join(dir, tokenscopes.File), Rights: filepath.Join(dir, rights.File)}, log: &bytes.Buffer{}, audit: &syncWriter{w: &bytes.Buffer{}}}
	h.allow(t, changes...)
	h.secrets(t, secretLines...)
	return h
}

// allow rewrites the allowlist to hold the hosts the changes name.
func (h aHome) allow(t *testing.T, changes ...config.Change) {
	t.Helper()
	c := config.New()
	// Add each host the test names
	for _, ch := range changes {
		// Stop when a change breaks the allowlist's rules
		if _, err := c.Allow(ch); err != nil {
			t.Fatalf("Setup: Allow(%s) = %v", ch.Name, err)
		}
	}
	// Stop when the allowlist stays unwritten
	if err := c.Save(filepath.Dir(h.files.Config)); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}
}

// needs declares the rights a feature needs of a token in the allowlist.
func (h aHome) needs(t *testing.T, spec config.RightsSpec) {
	t.Helper()
	dir := filepath.Dir(h.files.Config)
	c, err := config.Load(dir)
	// Stop when the allowlist fails to read
	if err != nil {
		t.Fatalf("Setup: Load = %v", err)
	}
	// Stop when the declaration breaks the allowlist's rules
	if err := c.NeedRights(fixture.Feature, spec); err != nil {
		t.Fatalf("Setup: NeedRights(%s) = %v", spec.Name, err)
	}
	// Stop when the allowlist stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}
}

// ends names when a secret ends in the home's settings.
func (h aHome) ends(t *testing.T, name, end string) {
	t.Helper()
	dir := filepath.Dir(h.files.Config)
	c, err := config.Load(dir)
	// Stop when the allowlist fails to read
	if err != nil {
		t.Fatalf("Setup: Load = %v", err)
	}
	c.SetSecretEnd(name, end)
	// Stop when the allowlist stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}
}

// secrets rewrites the secrets file to hold the lines.
func (h aHome) secrets(t *testing.T, lines ...string) {
	t.Helper()
	// Stop when the secrets file stays unwritten
	if err := os.WriteFile(h.files.Secrets, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: WriteFile = %v", err)
	}
}

// logger writes the service's log lines to the home's buffer.
func (h aHome) logger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(&syncWriter{w: h.log}, nil))
}

// allows reports whether the snapshot lets the host through on the HTTPS port in the phase.
func allows(s *service.Snapshot, p config.Phase, host string) bool {
	_, ok := s.Rule(p, "tcp", host, fixture.Port)
	return ok
}

// lists reports whether the snapshot holds the name in the phase.
func lists(s *service.Snapshot, p config.Phase, name string) bool {
	_, ok := s.NameRule(p, name)
	return ok
}

// phaseAllows reports whether the live view of a phase lets the host through on the HTTPS port.
func phaseAllows(v service.Phase, host string) bool {
	_, ok := v.Rule("tcp", host, fixture.Port)
	return ok
}

// open is a host the allowlist holds on the HTTPS port.
func open(name string) config.Change {
	return config.Change{Name: name, Ports: []int{fixture.Port}}
}

// carrying is a host the allowlist holds on the HTTPS port with a secret in the sites.
func carrying(name, secret string, sites ...string) config.Change {
	return config.Change{Name: name, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: secret, Inject: sites}}}
}

// A host whose end time has passed is refused by name and by port, while an open one stays allowed.
func TestSnapshotRefusesAnExpiredHost(t *testing.T) {
	expired := open(fixture.OtherHost)
	expired.Expires = fixture.LongAgoText
	timed := open(fixture.ThirdHost)
	timed.Expires = fixture.FarAheadText
	h := homeWith(t, []config.Change{open(fixture.Host), expired, timed})

	s := service.Load(h.files, h.logger())

	got := map[string][]bool{}
	// Ask about each host by port and by name
	for _, n := range []string{fixture.Host, fixture.OtherHost, fixture.ThirdHost} {
		got[n] = []bool{allows(s, config.Run, n), lists(s, config.Run, n)}
	}
	want := map[string][]bool{fixture.Host: {true, true}, fixture.OtherHost: {false, false}, fixture.ThirdHost: {true, true}}
	// Require the expired host refused both ways
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("allowed and listed (-want +got):\n%s", diff)
	}
}

// A config that fails to parse refuses every host and says why in the log.
func TestSnapshotRefusesEverythingOnABrokenConfig(t *testing.T) {
	h := homeWith(t, []config.Change{open(fixture.Host)})
	_ = os.WriteFile(h.files.Config, []byte("{"), 0o600)

	s := service.Load(h.files, h.logger())

	// Require every host refused and an error in the log
	if allows(s, config.Run, fixture.Host) || lists(s, config.Run, fixture.Host) || !strings.Contains(h.log.String(), `"level":"ERROR"`) {
		t.Errorf("broken config allows %s, or the log lacks an error:\n%s", fixture.Host, h.log.String())
	}
}

// A config that holds an entry no rule opens refuses every host, and the log names the command that removes it.
func TestSnapshotRefusesEverythingOnAClosedEntry(t *testing.T) {
	h := homeWith(t, []config.Change{open(fixture.Host)})
	closed := fmt.Sprintf(`{"stores": [], "hosts": [{"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}, {"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.LoopbackAddress, fixture.Port)
	_ = os.WriteFile(h.files.Config, []byte(closed), 0o600)

	s := service.Load(h.files, h.logger())

	// Require every host refused and the command in the log
	if want := "remove it with o3s firewall rm " + fixture.LoopbackAddress; allows(s, config.Run, fixture.Host) || lists(s, config.Run, fixture.Host) || !strings.Contains(h.log.String(), want) {
		t.Errorf("a config with %s allows %s, or the log lacks %q:\n%s", fixture.LoopbackAddress, fixture.Host, want, h.log.String())
	}
}

// A home whose config is missing refuses every host.
func TestSnapshotRefusesEverythingWithoutAConfig(t *testing.T) {
	h := homeWith(t, []config.Change{open(fixture.Host)})
	_ = os.Remove(h.files.Config)

	s := service.Load(h.files, h.logger())

	// Require every host refused
	if allows(s, config.Run, fixture.Host) || lists(s, config.Run, fixture.Host) {
		t.Errorf("a home without config allows %s", fixture.Host)
	}
}

// A host's secret comes from the entry that lets it through, a name's own entry first, then the nearest wildcard above
// it, and an address's narrowest range, into the sites the entry names or the header while it leaves them empty.
func TestSnapshotFindsEachHostsSecret(t *testing.T) {
	deep := "*.api." + fixture.OtherHost
	expired := carrying(fixture.NewHost, fixture.Secret)
	expired.Expires = fixture.LongAgoText
	h := homeWith(t, []config.Change{
		carrying(fixture.Host, fixture.Secret, proxy.Query),
		carrying(fixture.OtherWildcard, fixture.OtherSecret),
		carrying(deep, fixture.NewSecret),
		carrying(fixture.Range, fixture.OtherSecret),
		open(fixture.InnerRange),
		open(fixture.ThirdHost),
		expired,
	}, fixture.Secret+"="+fixture.TokenValue, fixture.OtherSecret+"="+fixture.SecretValue)
	s := service.Load(h.files, h.logger())
	got := map[string][]proxy.Secret{}
	// Look up each host's secret through the entry that lets it through
	for _, n := range []string{fixture.Host, "www." + fixture.OtherHost, "eu.api." + fixture.OtherHost, "cdn.eu.api." + fixture.OtherHost, fixture.RangeAddress, fixture.Address, fixture.ThirdHost, fixture.NewHost} {
		rule, _ := s.Rule(config.Run, "tcp", n, fixture.Port)
		got[n] = s.Secrets(config.Run, rule)
	}

	want := map[string][]proxy.Secret{
		fixture.Address:                   nil,
		fixture.Host:                      {{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Query}}},
		fixture.NewHost:                   nil,
		fixture.RangeAddress:              nil,
		fixture.ThirdHost:                 nil,
		"cdn.eu.api." + fixture.OtherHost: {{Name: fixture.NewSecret, Sites: []string{proxy.Header}}},
		"eu.api." + fixture.OtherHost:     {{Name: fixture.NewSecret, Sites: []string{proxy.Header}}},
		"www." + fixture.OtherHost:        {{Name: fixture.OtherSecret, Value: fixture.SecretValue, Sites: []string{proxy.Header}}},
	}
	// Require each host the secret of its own entry, the nearest wildcard or the narrowest range, an empty value for one
	// still waiting, and a sealed answer for hosts whose entry carries none or that no entry lets through
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("secrets by host (-want +got):\n%s", diff)
	}
}

// An address inside a range that carries a secret takes the range's secret, as the range is the entry that lets it
// through.
func TestSnapshotHandsARangesSecretToAnAddressInIt(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Range, fixture.Secret)}, fixture.Secret+"="+fixture.TokenValue)
	s := service.Load(h.files, h.logger())

	rule, _ := s.Rule(config.Run, "tcp", fixture.RangeAddress, fixture.Port)
	got := s.Secrets(config.Run, rule)

	// Require the range's secret in the header
	if diff := cmp.Diff([]proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}}}, got); diff != "" {
		t.Errorf("Secrets(%s) (-want +got):\n%s", rule, diff)
	}
}

// A binding's token endpoint reaches the proxy with its secret, so the proxy rewrites the answers of that endpoint alone.
func TestSnapshotHandsOverTheTokenEndpointABindingDeclares(t *testing.T) {
	exchange := config.Exchange{Path: fixture.TokenPath, Spec: config.RegistrySpec}
	ch := carrying(fixture.Host, fixture.Secret)
	ch.Secrets[0].Exchange = exchange
	h := homeWith(t, []config.Change{ch}, fixture.Secret+"="+fixture.TokenValue)
	s := service.Load(h.files, h.logger())

	rule, _ := s.Rule(config.Run, "tcp", fixture.Host, fixture.Port)
	got := s.Secrets(config.Run, rule)

	// Require the endpoint beside the secret
	if diff := cmp.Diff([]proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}, Exchange: exchange}}, got); diff != "" {
		t.Errorf("Secrets(%s) (-want +got):\n%s", rule, diff)
	}
}

// A binding's protocol reaches the proxy with its secret, so the proxy hands the host's tunnels to that protocol.
func TestSnapshotHandsOverTheProtocolABindingNames(t *testing.T) {
	ch := carrying(fixture.Host, fixture.Secret)
	ch.Secrets[0].Protocol = config.HTTPS
	h := homeWith(t, []config.Change{ch}, fixture.Secret+"="+fixture.TokenValue)

	got := service.Load(h.files, h.logger()).Secrets(config.Run, fixture.Host)

	// Require the protocol beside the secret
	if diff := cmp.Diff([]proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}, Protocol: config.HTTPS}}, got); diff != "" {
		t.Errorf("Secrets(%s) (-want +got):\n%s", fixture.Host, diff)
	}
}

// The pins of the entry that lets a host through reach the proxy as the hashes they name.
func TestSnapshotHandsOverTheEntrysPins(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret)}, fixture.Secret+"="+fixture.TokenValue)
	c, err := config.Load(filepath.Dir(h.files.Config))
	// Stop when the allowlist stays unread
	if err != nil {
		t.Fatalf("Setup: Load = %v", err)
	}
	// Pin the key of the listed host
	for i := range c.Hosts {
		// Pin the listed host alone
		if c.Hosts[i].Name == fixture.Host {
			c.Hosts[i].Pins = []string{fixture.Pin}
		}
	}
	// Stop when the allowlist stays unwritten
	if err := c.Save(filepath.Dir(h.files.Config)); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}

	got := service.Load(h.files, h.logger()).Pins(config.Run, fixture.Host)

	// Require the hash the pin names
	if want := [][sha256.Size]byte{sha256.Sum256(nil)}; !slices.Equal(got, want) {
		t.Errorf("Pins(%s) = %x, want %x", fixture.Host, got, want)
	}
}

// A secret shown as the client certificate reaches its host whole, its lines read back from the one quoted line that
// holds them.
func TestSnapshotHandsACertSecretOverWhole(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, proxy.Cert)}, fixture.Secret+`="`+fixture.SecretValue+`\n`+fixture.TokenValue+`"`)

	got := service.Load(h.files, h.logger()).Secrets(config.Run, fixture.Host)

	// Require every line of the secret and the client certificate as its site
	if diff := cmp.Diff([]proxy.Secret{{Name: fixture.Secret, Value: fixture.SecretValue + "\n" + fixture.TokenValue, Sites: []string{proxy.Cert}}}, got); diff != "" {
		t.Errorf("Secrets(%s) (-want +got):\n%s", fixture.Host, diff)
	}
}

// A host added to the allowlist on disk is allowed by the next lookup.
func TestLiveAllowsAHostRightAfterItsWrite(t *testing.T) {
	h := homeWith(t, nil)
	l := service.NewLive(h.files, h.logger())

	h.allow(t, open(fixture.Host))

	// Require the new host allowed
	if !phaseAllows(l.In(config.Run), fixture.Host) {
		t.Errorf("Allows(%s) right after its write = false, want true", fixture.Host)
	}
}

// A secret set on disk reaches the host it belongs to with the next lookup.
func TestLiveHandsOverASecretRightAfterItsWrite(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret)})
	l := service.NewLive(h.files, h.logger())

	h.secrets(t, fixture.Secret+"="+fixture.TokenValue)

	got := l.In(config.Run).Secrets(fixture.Host)
	// Require the new value
	if len(got) != 1 || got[0].Value != fixture.TokenValue {
		t.Errorf("Secrets(%s) right after its write = %+v, want the value %q", fixture.Host, got, fixture.TokenValue)
	}
}

// A config that breaks after start refuses every host from the next lookup on.
func TestLiveRefusesEverythingRightAfterTheConfigBreaks(t *testing.T) {
	h := homeWith(t, []config.Change{open(fixture.Host)})
	l := service.NewLive(h.files, h.logger())

	_ = os.WriteFile(h.files.Config, []byte("{"), 0o600)

	// Require the host refused
	if phaseAllows(l.In(config.Run), fixture.Host) {
		t.Errorf("Allows(%s) right after the config broke = true, want false", fixture.Host)
	}
}

// A secret written into the allowlist by hand with its sites left out goes into the header.
func TestSnapshotSendsAHandWrittenSecretInTheHeader(t *testing.T) {
	h := homeWith(t, nil, fixture.Secret+"="+fixture.TokenValue)
	c := config.New()
	c.Hosts = append(c.Hosts, config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret}}, NeededBy: config.NeededBy{Run: []string{"user"}}})
	// Stop when the allowlist stays unwritten
	if err := c.Save(filepath.Dir(h.files.Config)); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}

	got := service.Load(h.files, h.logger()).Secrets(config.Run, fixture.Host)

	// Require the secret in the header
	if diff := cmp.Diff([]proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}}}, got); diff != "" {
		t.Errorf("Secrets(%s) (-want +got):\n%s", fixture.Host, diff)
	}
}

// Each phase admits and carries secrets for the hosts that phase needs, and the other phase's hosts stay closed to it.
func TestSnapshotKeepsEachPhaseToItsOwnHosts(t *testing.T) {
	build := carrying(fixture.OtherHost, fixture.Secret)
	build.Phase = config.Build
	h := homeWith(t, []config.Change{open(fixture.Host), build}, fixture.Secret+"="+fixture.TokenValue)
	s := service.Load(h.files, h.logger())

	got := map[config.Phase][]bool{}
	// Ask each phase about each host
	for _, p := range config.Phases {
		secret := len(s.Secrets(p, fixture.OtherHost)) > 0
		got[p] = []bool{allows(s, p, fixture.Host), lists(s, p, fixture.OtherHost), secret}
	}

	want := map[config.Phase][]bool{config.Build: {false, true, true}, config.Run: {true, false, false}}
	// Require each host and its secret in its own phase alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("run host allowed, build host listed, build secret found (-want +got):\n%s", diff)
	}
}

// A host hands over every secret it binds with the rules and the end of each, a binding whose end has come included,
// so the proxy turns its marker away.
func TestSnapshotHandsOverEveryBindingWithItsRules(t *testing.T) {
	host := config.Change{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{
		{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Methods: []string{fixture.Method}, Paths: []string{fixture.PathGlob}, Ports: []int{fixture.Port}, Expires: fixture.FarAheadText},
		{Name: fixture.OtherSecret, Expires: fixture.LongAgoText},
		{Name: fixture.NewSecret, Inject: []string{proxy.Query}},
	}}
	h := homeWith(t, []config.Change{host}, fixture.Secret+"="+fixture.TokenValue)

	got := service.Load(h.files, h.logger()).Secrets(config.Run, fixture.Host)

	want := []proxy.Secret{
		{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{fixture.HeaderSite}, Methods: []string{fixture.Method}, Paths: []string{fixture.PathGlob}, Ports: []int{fixture.Port}, Until: fixture.FarAhead},
		{Name: fixture.OtherSecret, Sites: []string{proxy.Header}, Until: fixture.LongAgo},
		{Name: fixture.NewSecret, Sites: []string{proxy.Query}},
	}
	// Require every binding in its order, each with its rules and its end
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Secrets(%s) (-want +got):\n%s", fixture.Host, diff)
	}
}

// signIn is a sign-in the user needs, whose token endpoint is on the host and whose revocation endpoint is on the
// other, with stand-ins where standins is true.
func signIn(name string, standins, passthrough bool) config.OAuth {
	o := config.OAuth{Name: name, Token: "https://" + fixture.OtherHost + fixture.EndpointPath, Revoke: "https://" + fixture.ThirdHost + "/oauth/revoke", Passthrough: passthrough, NeededBy: []string{"user"}}
	// Mark a sign-in whose tool checks its tokens
	if !standins {
		o.Standins = new(false)
	}
	return o
}

// signIns rewrites the allowlist's sign-ins to the ones given.
func (h aHome) signIns(t *testing.T, oauth ...config.OAuth) {
	t.Helper()
	c, err := config.Load(filepath.Dir(h.files.Config))
	// Stop when the allowlist fails to read
	if err != nil {
		t.Fatalf("Setup: Load = %v", err)
	}
	c.OAuth = oauth
	// Stop when the allowlist stays unwritten
	if err := c.Save(filepath.Dir(h.files.Config)); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}
}

// A sign-in that runs lets the cage reach its token and revocation endpoints on the HTTPS port while the cage runs,
// and one that is off lets it reach neither.
func TestSnapshotAdmitsTheEndpointsOfASignInThatRuns(t *testing.T) {
	tests := map[string]struct {
		oauth config.OAuth
		want  bool
	}{
		"with stand-ins":        {signIn(fixture.SignIn, true, false), true},
		"passing through":       {signIn(fixture.VerifiedSignIn, false, true), true},
		"off":                   {signIn(fixture.VerifiedSignIn, false, false), false},
		"protected and allowed": {signIn(fixture.SignIn, true, true), true},
	}
	// Load each sign-in in a home of its own
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h := homeWith(t, nil)
			h.signIns(t, tt.oauth)

			s := service.Load(h.files, h.logger())

			got := []bool{allows(s, config.Run, fixture.OtherHost), allows(s, config.Run, fixture.ThirdHost), allows(s, config.Build, fixture.OtherHost)}
			// Require both endpoints while the cage runs alone
			if diff := cmp.Diff([]bool{tt.want, tt.want, false}, got); diff != "" {
				t.Errorf("token, revoke, build allowed (-want +got):\n%s", diff)
			}
		})
	}
}

// A host's binding of a sign-in reaches the proxy as a sign-in without a value, in its mode.
func TestSnapshotHandsOverABoundSignIn(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.SignIn, fixture.HeaderSite), carrying(fixture.NewHost, fixture.VerifiedSignIn, fixture.HeaderSite)})
	h.signIns(t, signIn(fixture.SignIn, true, false), signIn(fixture.VerifiedSignIn, false, true))
	s := service.Load(h.files, h.logger())

	got := append(s.Secrets(config.Run, fixture.Host), s.Secrets(config.Run, fixture.NewHost)...)

	want := []proxy.Secret{
		{Name: fixture.SignIn, Sites: []string{fixture.HeaderSite}, SignIn: true},
		{Name: fixture.VerifiedSignIn, Sites: []string{fixture.HeaderSite}, SignIn: true, Passthrough: true},
	}
	// Require both sign-ins, the one passing through marked
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Secrets (-want +got):\n%s", diff)
	}
}

// A sign-in that is off leaves the host's other secrets to go as before, so an API key still reaches its host while
// the sign-in beside it waits for passthrough.
func TestSnapshotLeavesOutTheBindingOfASignInThatIsOff(t *testing.T) {
	host := config.Change{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{
		{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}},
		{Name: fixture.VerifiedSignIn, Inject: []string{fixture.HeaderSite}},
	}}
	h := homeWith(t, []config.Change{host}, fixture.Secret+"="+fixture.TokenValue)
	h.signIns(t, signIn(fixture.VerifiedSignIn, false, false))

	got := service.Load(h.files, h.logger()).Secrets(config.Run, fixture.Host)

	want := []proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{fixture.HeaderSite}}}
	// Require the secret alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Secrets(%s) (-want +got):\n%s", fixture.Host, diff)
	}
}

// The proxy hears of every sign-in that runs while the cage runs, with its endpoints and its mode, and of none while
// the cage's image builds.
func TestSnapshotListsTheSignInsThatRun(t *testing.T) {
	h := homeWith(t, nil)
	h.signIns(t, signIn(fixture.SignIn, true, false), signIn(fixture.VerifiedSignIn, false, false), signIn(fixture.Secret, false, true))
	s := service.Load(h.files, h.logger())

	got := map[config.Phase][]proxy.SignIn{config.Run: s.SignIns(config.Run), config.Build: s.SignIns(config.Build)}

	token, revoke := "https://"+fixture.OtherHost+fixture.EndpointPath, "https://"+fixture.ThirdHost+"/oauth/revoke"
	want := map[config.Phase][]proxy.SignIn{config.Build: nil, config.Run: {
		{Name: fixture.SignIn, Token: token, Revoke: revoke},
		{Name: fixture.Secret, Token: token, Revoke: revoke, Passthrough: true},
	}}
	// Require the sign-ins that run, in the cage alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("SignIns (-want +got):\n%s", diff)
	}
}

// A host the build needs without a secret and the cage needs with one hands the secret to the run alone.
func TestSnapshotKeepsARunSecretOutOfTheBuild(t *testing.T) {
	build := open(fixture.Host)
	build.Phase = config.Build
	h := homeWith(t, []config.Change{build, carrying(fixture.Host, fixture.Secret)}, fixture.Secret+"="+fixture.TokenValue)
	s := service.Load(h.files, h.logger())

	got := [2]int{len(s.Secrets(config.Build, fixture.Host)), len(s.Secrets(config.Run, fixture.Host))}

	// Require the secret in the run alone
	if got != [2]int{0, 1} {
		t.Errorf("secrets in the build, the run = %v, want 0, 1", got)
	}
}
