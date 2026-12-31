package broker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// home builds the allowlist of a home whose cage reaches the hosts given.
func home(hosts ...config.Host) config.Config {
	return config.Config{Hosts: hosts}
}

// markers are the markers of the secrets the cage's list names, each by its secret.
var markers = map[string]string{fixture.Secret: fixture.SecretMarker, fixture.OtherSecret: fixture.OtherSecretMarker}

// bound builds a host the cage reaches on its usual port, which binds the secret for the helpers given.
func bound(name string, helpers ...string) config.Host {
	return config.Host{Name: name, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Helper: helpers}}, NeededBy: config.NeededBy{Run: []string{"user"}}}
}

// git runs the git helper's action on a request, and hands back what it answers.
func git(t *testing.T, b broker.Broker, action, request string) string {
	t.Helper()
	var out bytes.Buffer
	// Stop when the helper fails, which git reads as a broken helper
	if err := b.Git(action, strings.NewReader(request), &out); err != nil {
		t.Fatalf("Git(%s) = %v, want no failure", action, err)
	}
	return out.String()
}

// A bound host's binding that names the helper hands out the marker, and every other host none.
func TestHandsTheMarkerForABindingThatNamesTheHelper(t *testing.T) {
	tests := map[string]struct {
		host config.Host
		want bool
	}{
		"a binding that names the helper":     {bound(fixture.Host, fixture.Helper), true},
		"a binding that names another helper": {bound(fixture.Host, fixture.OtherHelper), false},
		"a binding that names no helper":      {bound(fixture.Host), false},
		"a host without a secret":             {config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}, false},
	}
	// Ask about each host on its own
	for label, tt := range tests {
		t.Run(label, func(t *testing.T) {
			b := broker.New(home(tt.host), markers, fixture.Now)

			got := b.Hands(fixture.Helper, fixture.Host, fixture.Port)

			// Require the marker for the helper the binding names alone
			if got != tt.want {
				t.Errorf("Hands(%s, %s) = %t, want %t", fixture.Helper, fixture.Host, got, tt.want)
			}
		})
	}
}

// A host the cage leaves out hands out nothing: one the builds alone need, one past its end, one whose binding has
// ended, one on another port, and one on a port its binding leaves out.
func TestHandsNothingForAHostTheCageLeavesOut(t *testing.T) {
	builds := bound(fixture.Host, fixture.Helper)
	builds.NeededBy = config.NeededBy{Build: []string{"user"}}
	closed := bound(fixture.Host, fixture.Helper)
	closed.Expires = fixture.NowText
	ended := bound(fixture.Host, fixture.Helper)
	ended.Secrets[0].Expires = fixture.NowText
	held := bound(fixture.Host, fixture.Helper)
	held.Ports = []int{fixture.Port, fixture.OtherPort}
	held.Secrets[0].Ports = []int{fixture.Port}
	tests := map[string]struct {
		host config.Host
		port int
	}{
		"a host the builds alone need":  {builds, fixture.Port},
		"a host past its end":           {closed, fixture.Port},
		"a binding past its end":        {ended, fixture.Port},
		"a port the host keeps shut":    {bound(fixture.Host, fixture.Helper), fixture.OtherPort},
		"a port the binding leaves out": {held, fixture.OtherPort},
	}
	// Ask about each host on its own
	for label, tt := range tests {
		t.Run(label, func(t *testing.T) {
			b := broker.New(home(tt.host), markers, fixture.Now)

			got := b.Hands(fixture.Helper, fixture.Host, tt.port)

			// Require no marker
			if got {
				t.Errorf("Hands(%s, %s:%d) = true, want false", fixture.Helper, fixture.Host, tt.port)
			}
		})
	}
}

// A name below a wildcard takes the wildcard's binding, as the proxy reads it.
func TestHandsTheMarkerForANameBelowABoundWildcard(t *testing.T) {
	b := broker.New(home(bound(fixture.OtherWildcard, fixture.Helper)), markers, fixture.Now)

	got := b.Hands(fixture.Helper, "api."+fixture.OtherHost, fixture.Port)

	// Require the wildcard's marker
	if !got {
		t.Errorf("Hands below %s = false, want true", fixture.OtherWildcard)
	}
}

// A cage without markers hands out nothing, as it then lacks one to send.
func TestHandsNothingWithoutAMarker(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, fixture.Helper)), nil, fixture.Now)

	got := b.Hands(fixture.Helper, fixture.Host, fixture.Port)

	// Require no marker
	if got {
		t.Error("Hands without a marker = true, want false")
	}
}

// git's helper answers a bound host with a username and the marker, by the git credential protocol.
func TestGitAnswersABoundHostWithTheMarker(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Git)), markers, fixture.Now)

	got := git(t, b, "get", "protocol=https\nhost="+fixture.Host+"\npath="+fixture.Repo+".git\n\n")

	// Require the username and the marker as the password
	if want := "username=" + config.DefaultUsername + "\npassword=" + fixture.SecretMarker + "\n"; got != want {
		t.Errorf("git get = %q, want %q", got, want)
	}
}

// A home's allowlist without a list of filled secrets loads as a broker that hands out no marker, as the cage holds
// none yet, and an allowlist that fails to read names the failure.
func TestLoadReadsAMissingFilledListAsEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, config.File)
	data, _ := json.Marshal(home(bound(fixture.Host, broker.Git)))
	// Stop on an allowlist that fails to write
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	b, err := broker.Load(path, filepath.Join(dir, fixture.AbsentName), fixture.Now)
	_, missing := broker.Load(filepath.Join(dir, fixture.AbsentName), filepath.Join(dir, fixture.AbsentName), fixture.Now)

	// Require a broker that hands out nothing, and the missing allowlist named
	if err != nil || b.Hands(broker.Git, fixture.Host, fixture.Port) || !errors.Is(missing, os.ErrNotExist) {
		t.Errorf("Load = %v, hands %t, missing allowlist %v, want a broker without markers and %v", err, b.Hands(broker.Git, fixture.Host, fixture.Port), missing, os.ErrNotExist)
	}
}

// The host reads the credential git's helper answers for a host over HTTPS, and nothing for a host the helper serves
// none of.
func TestGitCredentialNamesWhatTheHelperAnswers(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Git)), markers, fixture.Now)

	user, marker, ok := b.GitCredential(fixture.Host)
	_, _, other := b.GitCredential(fixture.OtherHost)

	// Require the username and marker for the bound host alone
	if user != config.DefaultUsername || marker != fixture.SecretMarker || !ok || other {
		t.Errorf("GitCredential = %q, %q, %t and %t elsewhere, want %q, %q", user, marker, ok, other, config.DefaultUsername, fixture.SecretMarker)
	}
}

// git's helper keeps the username the request already names, and answers the marker alone.
func TestGitKeepsTheUsernameTheRequestNames(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Git)), markers, fixture.Now)

	got := git(t, b, "get", "protocol=https\nhost="+fixture.Host+"\nusername="+fixture.GuestUser+"\n")

	// Require the marker alone
	if want := "password=" + fixture.SecretMarker + "\n"; got != want {
		t.Errorf("git get = %q, want %q", got, want)
	}
}

// git's helper reads the port the host names, and the port the protocol implies where it names none.
func TestGitReadsThePortOfTheHost(t *testing.T) {
	h := bound(fixture.Host, broker.Git)
	h.Ports = []int{fixture.OtherPort}
	b := broker.New(home(h), markers, fixture.Now)

	named := git(t, b, "get", "protocol=https\nhost="+fixture.Host+":"+strconv.Itoa(fixture.OtherPort)+"\n")
	implied := git(t, b, "get", "protocol=https\nhost="+fixture.Host+"\n")

	// Require the marker on the port the host names alone
	if !strings.Contains(named, fixture.SecretMarker) || implied != "" {
		t.Errorf("git get on port %d = %q, on the implied port = %q, want the marker on the named port alone", fixture.OtherPort, named, implied)
	}
}

// git's helper answers no values for an unbound host, a host whose binding names another helper, or a protocol the
// proxy reads no header of.
func TestGitAnswersNoValuesElsewhere(t *testing.T) {
	tests := map[string]struct {
		host    config.Host
		request string
	}{
		"an unbound host":                  {bound(fixture.OtherHost, broker.Git), "protocol=https\nhost=" + fixture.Host + "\n"},
		"a binding naming another helper":  {bound(fixture.Host, broker.Docker), "protocol=https\nhost=" + fixture.Host + "\n"},
		"a protocol without HTTP headers":  {bound(fixture.Host, broker.Git), "protocol=ssh\nhost=" + fixture.Host + "\n"},
		"a request that names no host":     {bound(fixture.Host, broker.Git), "protocol=https\n"},
		"a request in a broken line shape": {bound(fixture.Host, broker.Git), "protocol\n"},
	}
	// Ask about each request on its own
	for label, tt := range tests {
		t.Run(label, func(t *testing.T) {
			b := broker.New(home(tt.host), markers, fixture.Now)

			got := git(t, b, "get", tt.request)

			// Require no values
			if got != "" {
				t.Errorf("git get = %q, want no values", got)
			}
		})
	}
}

// git's helper keeps nothing a store or an erase hands it, and ignores an action it lacks.
func TestGitIgnoresEveryOtherAction(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Git)), markers, fixture.Now)
	// Try each action on its own
	for _, action := range []string{"store", "erase", "capability", "unknown"} {
		got := git(t, b, action, "protocol=https\nhost="+fixture.Host+"\nusername="+config.DefaultUsername+"\npassword="+fixture.SecretValue+"\n")

		// Require no answer
		if got != "" {
			t.Errorf("git %s = %q, want no answer", action, got)
		}
	}
}

// docker's helper answers a bound registry with the username and the marker, by the docker credential helper protocol.
func TestDockerAnswersABoundRegistryWithTheMarker(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Docker)), markers, fixture.Now)
	// Ask with each form a server address takes
	for _, server := range []string{fixture.Host, "https://" + fixture.Host + "/v1/"} {
		var out bytes.Buffer

		err := b.Docker("get", strings.NewReader(server+"\n"), &out)

		var got struct{ ServerURL, Username, Secret string }
		// Require the server, the username and the marker as the secret
		if jsonErr := json.Unmarshal(out.Bytes(), &got); err != nil || jsonErr != nil || got.ServerURL != server || got.Username != config.DefaultUsername || got.Secret != fixture.SecretMarker {
			t.Errorf("docker get %s = %v, %q, want the marker for %s", server, err, out.String(), server)
		}
	}
}

// docker's helper answers an unbound registry, or one whose binding names another helper, with its fixed not-found
// error.
func TestDockerAnswersNotFoundElsewhere(t *testing.T) {
	tests := map[string]config.Host{
		"an unbound registry":             bound(fixture.OtherHost, broker.Docker),
		"a binding naming another helper": bound(fixture.Host, broker.Git),
	}
	// Ask about each registry on its own
	for label, h := range tests {
		t.Run(label, func(t *testing.T) {
			b := broker.New(home(h), markers, fixture.Now)
			var out bytes.Buffer

			err := b.Docker("get", strings.NewReader(fixture.Host), &out)

			// Require the fixed not-found error and no credential
			if !errors.Is(err, broker.ErrNotFound) || err.Error() != "credentials not found in native keychain" || out.Len() != 0 {
				t.Errorf("docker get = %v, %q, want the not-found error alone", err, out.String())
			}
		})
	}
}

// storeRequest is the docker credential helper protocol's store request for a server and a secret.
func storeRequest(server, secret string) string {
	return `{"ServerURL":"` + server + `","Username":"` + config.DefaultUsername + `","Secret":"` + secret + `"}`
}

// docker's helper turns away a store of a real credential, naming how o3s keeps one on the host, so a login never
// reports a credential the cage dropped.
func TestDockerTurnsAwayAStoreOfARealCredential(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Docker)), markers, fixture.Now)
	tests := map[string]string{
		"a real secret for a bound registry": storeRequest(fixture.Host, fixture.SecretValue),
		"the marker for an unbound registry": storeRequest(fixture.OtherHost, fixture.SecretMarker),
		"a stand-in for an unbound registry": storeRequest(fixture.OtherHost, fixture.StandIn),
	}
	// Try each store on its own
	for label, request := range tests {
		t.Run(label, func(t *testing.T) {
			var out bytes.Buffer

			err := b.Docker("store", strings.NewReader(request), &out)

			// Require the failure that names the way to keep the credential on the host
			if err == nil || !strings.Contains(err.Error(), "o3s secret add") || !strings.Contains(err.Error(), "--helper docker") || out.Len() != 0 {
				t.Errorf("docker store = %v, %q, want a failure naming o3s secret add and --helper docker", err, out.String())
			}
		})
	}
}

// docker's helper takes back the marker it handed out for a bound registry, as a login with stored credentials stores
// them again, lets an erase through, and lists the registries it answers.
func TestDockerTakesBackItsOwnMarkerAndListsItsRegistries(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Docker), bound(fixture.OtherHost, broker.Git)), markers, fixture.Now)
	var stored, erased, listed bytes.Buffer

	storeErr := b.Docker("store", strings.NewReader(storeRequest(fixture.Host, fixture.SecretMarker)), &stored)
	eraseErr := b.Docker("erase", strings.NewReader(fixture.Host), &erased)
	listErr := b.Docker("list", strings.NewReader(""), &listed)

	var list map[string]string
	// Require a store of the marker and an erase that succeed without a word
	if storeErr != nil || eraseErr != nil || stored.Len()+erased.Len() != 0 {
		t.Errorf("docker store = %v, erase = %v, output %q, want both silent", storeErr, eraseErr, stored.String()+erased.String())
	}
	// Require the bound registry alone in the list
	if err := json.Unmarshal(listed.Bytes(), &list); listErr != nil || err != nil || len(list) != 1 || list[fixture.Host] != config.DefaultUsername {
		t.Errorf("docker list = %v, %q, want %s alone", listErr, listed.String(), fixture.Host)
	}
}

// docker's helper takes back a stand-in for a bound registry, as a login stores the token the registry handed back in
// place of the password, which the proxy keeps on the host and hands the cage as a stand-in.
func TestDockerTakesBackAStandInForABoundRegistry(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Docker)), markers, fixture.Now)
	var out bytes.Buffer

	err := b.Docker("store", strings.NewReader(storeRequest(fixture.Host, fixture.StandIn)), &out)

	// Require a store that succeeds without a word
	if err != nil || out.Len() != 0 {
		t.Errorf("docker store of a stand-in = %v, %q, want silence", err, out.String())
	}
}

// docker's helper turns away a get without a server and an action it lacks, as its protocol names them.
func TestDockerTurnsAwayABrokenRequest(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Docker)), markers, fixture.Now)

	missing := b.Docker("get", strings.NewReader("\n"), &bytes.Buffer{})
	unknown := b.Docker("open", strings.NewReader(""), &bytes.Buffer{})

	// Require the protocol's own messages
	if missing == nil || missing.Error() != "no credentials server URL" || unknown == nil || !strings.Contains(unknown.Error(), "unknown action: open") {
		t.Errorf("docker get without a server = %v, docker open = %v, want the protocol's errors", missing, unknown)
	}
}

// npm's config carries the marker as the token of each registry whose binding names npm, on its own port.
func TestNpmrcCarriesTheMarkerForEachBoundRegistry(t *testing.T) {
	other := bound(fixture.ThirdHost, broker.Npm)
	other.Ports = []int{fixture.Port, fixture.OtherPort}
	b := broker.New(home(bound(fixture.Host, broker.Npm), bound(fixture.OtherHost, broker.Pip), other, bound(fixture.OtherWildcard, broker.Npm)), markers, fixture.Now)

	got := string(b.Npmrc())

	want := "//" + fixture.Host + "/:_authToken=" + fixture.SecretMarker + "\n" +
		"//" + fixture.ThirdHost + "/:_authToken=" + fixture.SecretMarker + "\n" +
		"//" + fixture.ThirdHost + ":" + strconv.Itoa(fixture.OtherPort) + "/:_authToken=" + fixture.SecretMarker + "\n"
	// Require one line per bound registry and port
	if got != want {
		t.Errorf("npmrc = %q, want %q", got, want)
	}
}

// npm's config carries the marker for a registry on the ports its binding takes alone.
func TestNpmrcKeepsToThePortsTheBindingTakes(t *testing.T) {
	h := bound(fixture.Host, broker.Npm)
	h.Ports = []int{fixture.Port, fixture.OtherPort}
	h.Secrets[0].Ports = []int{fixture.OtherPort}
	b := broker.New(home(h), markers, fixture.Now)

	got := string(b.Npmrc())

	// Require the line for the binding's port alone
	if want := "//" + fixture.Host + ":" + strconv.Itoa(fixture.OtherPort) + "/:_authToken=" + fixture.SecretMarker + "\n"; got != want {
		t.Errorf("npmrc = %q, want %q", got, want)
	}
}

// pip's netrc carries the username and the marker for each index host whose binding names pip.
func TestNetrcCarriesTheMarkerForEachBoundIndex(t *testing.T) {
	b := broker.New(home(bound(fixture.Host, broker.Pip), bound(fixture.OtherHost, broker.Npm), bound(fixture.OtherWildcard, broker.Pip)), markers, fixture.Now)

	got := string(b.Netrc())

	// Require the bound index host alone
	if want := "machine " + fixture.Host + " login " + config.DefaultUsername + " password " + fixture.SecretMarker + "\n"; got != want {
		t.Errorf("netrc = %q, want %q", got, want)
	}
}

// The helpers' names are the ones the allowlist lets a binding name.
func TestTheHelpersAreTheOnesABindingNames(t *testing.T) {
	got := []string{broker.Docker, broker.Git, broker.Npm, broker.Pip}

	// Require the allowlist's own list
	if strings.Join(got, ",") != strings.Join(config.Helpers, ",") {
		t.Errorf("helpers = %v, want %v", got, config.Helpers)
	}
}

// The credentials folder follows the allowlist: npm's and pip's files are written at once and again once a binding
// changes, so no binding waits for the cage's restart. Keep ticks on the bubble's clock, so the test reads the files
// once Keep has written them and waits for its next tick.
func TestKeepRewritesTheFilesOnceABindingChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		var mu sync.Mutex
		c := home(bound(fixture.Host, broker.Npm))
		load := func() (broker.Broker, error) {
			mu.Lock()
			defer mu.Unlock()
			return broker.New(c, markers, fixture.Now), nil
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { broker.Keep(ctx, dir, time.Millisecond, load, func(error) {}); close(done) }()
		synctest.Wait()
		first, _ := os.ReadFile(filepath.Join(dir, broker.NpmrcFile))
		mu.Lock()
		c = home(bound(fixture.Host, broker.Pip))
		mu.Unlock()

		time.Sleep(time.Millisecond)
		synctest.Wait()
		npmrc, _ := os.ReadFile(filepath.Join(dir, broker.NpmrcFile))
		netrc, _ := os.ReadFile(filepath.Join(dir, broker.NetrcFile))
		cancel()
		<-done

		wantFirst := "//" + fixture.Host + "/:_authToken=" + fixture.SecretMarker + "\n"
		wantNetrc := "machine " + fixture.Host + " login " + config.DefaultUsername + " password " + fixture.SecretMarker + "\n"
		// Require the first binding's file, then the changed binding's files
		if string(first) != wantFirst || len(npmrc) != 0 || string(netrc) != wantNetrc {
			t.Errorf("npmrc first %q, then %q, netrc %q, want the files to follow the binding", first, npmrc, netrc)
		}
	})
}

// The credentials folder keeps the files it last wrote while the allowlist fails to read, and reports why.
func TestKeepHoldsTheFilesWhileTheAllowlistFailsToRead(t *testing.T) {
	dir := t.TempDir()
	reported := make(chan error, 1)
	calls := 0
	load := func() (broker.Broker, error) {
		calls++
		// Read the allowlist once, then fail
		if calls == 1 {
			return broker.New(home(bound(fixture.Host, broker.Npm)), markers, fixture.Now), nil
		}
		return broker.Broker{}, errors.New(fixture.Message)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		broker.Keep(ctx, dir, time.Millisecond, load, func(err error) {
			// Pass the first report on
			select {
			case reported <- err:
			default:
			}
		})
		close(done)
	}()

	err := <-reported
	cancel()
	<-done

	got, _ := os.ReadFile(filepath.Join(dir, broker.NpmrcFile))
	// Require the report and the file the allowlist last held
	if err == nil || !strings.Contains(string(got), fixture.Host) {
		t.Errorf("report = %v, npmrc = %q, want the failure reported and the file kept", err, got)
	}
}

// named builds a host the cage reaches whose binding names the helpers and the username they answer with.
func named(name, username string, helpers ...string) config.Host {
	h := bound(name, helpers...)
	h.Secrets[0].Username = username
	return h
}

// Each helper answers with the username the binding names in place of o3s's own.
func TestHelpersAnswerWithTheBindingsUsername(t *testing.T) {
	b := broker.New(home(named(fixture.Host, fixture.HelperUser, broker.Git, broker.Docker, broker.Pip)), markers, fixture.Now)
	var docker bytes.Buffer

	gitAnswer := git(t, b, "get", "protocol=https\nhost="+fixture.Host+"\n")
	dockerErr := b.Docker("get", strings.NewReader(fixture.Host), &docker)
	netrc := string(b.Netrc())

	var got struct{ Username string }
	_ = json.Unmarshal(docker.Bytes(), &got)
	// Require the binding's username from every helper
	if !strings.HasPrefix(gitAnswer, "username="+fixture.HelperUser+"\n") || dockerErr != nil || got.Username != fixture.HelperUser || !strings.Contains(netrc, " login "+fixture.HelperUser+" ") {
		t.Errorf("git %q, docker %v %q, netrc %q, want %s from each", gitAnswer, dockerErr, docker.String(), netrc, fixture.HelperUser)
	}
}

// boundTo builds a host the cage reaches on its usual port, which binds a secret for the helpers given.
func boundTo(name, secret string, helpers ...string) config.Host {
	h := bound(name, helpers...)
	h.Secrets[0].Name = secret
	return h
}

// Each helper answers with the marker of the secret the host's binding names, so a tool holds that secret's marker
// alone.
func TestHelpersAnswerWithTheMarkerOfTheBoundSecret(t *testing.T) {
	b := broker.New(home(boundTo(fixture.Host, fixture.OtherSecret, broker.Git, broker.Docker, broker.Npm, broker.Pip)), markers, fixture.Now)
	var docker bytes.Buffer

	gitAnswer := git(t, b, "get", "protocol=https\nhost="+fixture.Host+"\n")
	dockerErr := b.Docker("get", strings.NewReader(fixture.Host), &docker)
	npmrc, netrc := string(b.Npmrc()), string(b.Netrc())

	answers := map[string]string{"git": gitAnswer, "docker": docker.String(), "npm": npmrc, "pip": netrc}
	// Require the bound secret's marker in every answer, and no other secret's
	for helper, got := range answers {
		// Report an answer without the bound secret's marker or with another one
		if dockerErr != nil || !strings.Contains(got, fixture.OtherSecretMarker) || strings.Contains(got, fixture.SecretMarker) {
			t.Errorf("%s answered %q, %v, want the marker of %s alone", helper, got, dockerErr, fixture.OtherSecret)
		}
	}
}

// A binding whose secret the cage's list leaves out hands out nothing, as the secret holds no value to swap in.
func TestHandsNothingForASecretTheListLeavesOut(t *testing.T) {
	b := broker.New(home(boundTo(fixture.Host, fixture.NewSecret, fixture.Helper)), markers, fixture.Now)

	got := b.Hands(fixture.Helper, fixture.Host, fixture.Port)

	// Require no marker for the unlisted secret
	if got {
		t.Errorf("Hands() = true, want false for %s", fixture.NewSecret)
	}
}

// Each helper passes over a binding whose secret the cage's list leaves out, and answers with the next one that names
// it.
func TestHelpersAnswerWithTheFirstBindingWhoseMarkerTheCageHolds(t *testing.T) {
	helpers := []string{broker.Git, broker.Docker, broker.Npm, broker.Pip}
	h := bound(fixture.Host)
	h.Secrets = []config.Binding{{Name: fixture.NewSecret, Helper: helpers}, {Name: fixture.OtherSecret, Helper: helpers}, {Name: fixture.Secret, Helper: helpers}}
	b := broker.New(home(h), markers, fixture.Now)
	var docker, list bytes.Buffer

	gitAnswer := git(t, b, "get", "protocol=https\nhost="+fixture.Host+"\n")
	dockerErr := errors.Join(b.Docker("get", strings.NewReader(fixture.Host), &docker), b.Docker("list", strings.NewReader(""), &list))
	npmrc, netrc := string(b.Npmrc()), string(b.Netrc())

	// Stop when docker's helper fails
	if dockerErr != nil {
		t.Fatalf("docker = %v, want an answer and a list", dockerErr)
	}
	answers := map[string]string{"git": gitAnswer, "docker": docker.String(), "npm": npmrc, "pip": netrc}
	// Require the marker of the first secret the cage holds in every answer, and no other secret's
	for helper, got := range answers {
		// Report an answer without that marker or with a later one
		if !strings.Contains(got, fixture.OtherSecretMarker) || strings.Contains(got, fixture.SecretMarker) {
			t.Errorf("%s answered %q, want the marker of %s alone", helper, got, fixture.OtherSecret)
		}
	}
	// Require docker's list to name the registry
	if !strings.Contains(list.String(), fixture.Host) {
		t.Errorf("docker listed %q, want %s", list.String(), fixture.Host)
	}
}
