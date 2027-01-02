//go:build e2e

// Package update_test covers a home's step from one release to the next, made and filled by the published binary of the
// first, which brings itself and its home to the second, the way a user updates.
package update_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// The settings that name the installed o3s of the release a home starts from, in the channel a user installs, and the
// version of the release it updates to.
const (
	fromSetting = "O3S_UPDATE_FROM"
	toSetting   = "O3S_UPDATE_TO"
	// imageSetting names a packed VM image for the update to stage in place of the next release's current one: a later
	// revision of it, which a run for that revision names.
	imageSetting = "O3S_UPDATE_IMAGE"
	// baseSetting names the packed VM image a home of the next release starts from: the revision its homes boot now.
	baseSetting = "O3S_UPDATE_BASE"
)

// feature is the feature the home installs, which keeps its data in a folder of its own on the features volume.
const feature = "ghcr.io/agentic-software-engineers/devcontainer-features/gh"

// fill writes a project with a commit and a change yet to be committed, and a file of the feature's data, into the cage.
const fill = `set -e
cd "$HOME/projects/github.com/` + fixture.Repo + `"
echo committed > committed
git add committed
git -c user.name=` + fixture.CommitName + ` -c user.email=` + fixture.CommitEmail + ` commit -q -m committed
echo changed > changed
mkdir -p "$HOME/features/` + feature + `"
echo kept > "$HOME/features/` + feature + `/kept"
`

// holds prints what the cage holds: the project's commit, its changes and its files, the feature's data, the feature's
// tool, and the marker the secret's variable carries in every shell.
const holds = `set -e
cd "$HOME/projects/github.com/` + fixture.Repo + `"
echo "commit $(git rev-parse HEAD)"
echo "changes $(git status --porcelain)"
echo "files $(cat committed changed | tr '\n' ' ')"
echo "feature $(cat "$HOME/features/` + feature + `/kept")"
echo "tool $(command -v gh)"
echo "marker $(bash -lc 'echo "$` + fixture.Secret + `"')"
`

// wanted is the form of what a filled cage prints, every part of it present.
var wanted = regexp.MustCompile(`^commit [0-9a-f]{40}\nchanges \?\? changed\nfiles committed changed \nfeature kept\ntool /\S+/gh\nmarker o3s-[0-9a-f]{64}\n$`)

// The home in a VM, the default, keeps its projects, its feature's data, its settings and its secrets through an update
// to the next release, which swaps the VM's system image for the next release's at its next start.
func TestAnUpdateKeepsAVMHome(t *testing.T) {
	anUpdateKeeps(t, true, "init", "--yes")
}

// The home on this machine's own kernel keeps its projects, its feature's data, its settings and its secrets through an
// update to the next release.
func TestAnUpdateKeepsAProcessHome(t *testing.T) {
	anUpdateKeeps(t, false, "init", "--yes", "--dangerously-skip-vm")
}

// The home in a VM of a release keeps its projects, its feature's data, its settings and its secrets through a swap
// from the revision of the release's image its homes boot now to a later one, the step every home of the release takes,
// once the VM boots it and again after a rebuild of its cage. The run names both images, and o3s at the release.
func TestANewImageKeepsAVMHome(t *testing.T) {
	o3s, base, image := aBinary(t, fromSetting), os.Getenv(baseSetting), os.Getenv(imageSetting)
	// Stop a run that names no release, or no image to start from or to swap in, so a run that proves nothing never passes
	if o3s.version != os.Getenv(toSetting) || base == "" || image == "" {
		t.Fatalf("Setup: o3s %s, %s = %q, %s = %q, want o3s at %s = %q and both images named", o3s.version, baseSetting, base, imageSetting, image, toSetting, os.Getenv(toSetting))
	}
	before := aFilledHome(t, o3s.with("O3S_VM_IMAGE="+base), "init", "--yes")
	// Stop at a home whose VM boots another image than the one it starts from
	if booted := machine(t).Image; booted.Sum != sum(t, base) {
		t.Fatalf("Setup: the home's VM boots %+v, want the image %s names", booted, baseSetting)
	}

	updated := o3s.with("O3S_VM_IMAGE="+image).must(t, "", "update", "image", "--yes")
	staged := machine(t).Staged
	// Stop at an update that staged another image than the one the run names
	if staged.Sum != sum(t, image) {
		t.Fatalf("o3s update image printed\n%s\nand staged %+v, want the image %s names", updated, staged, imageSetting)
	}
	o3s.must(t, "", "cage", "stop")
	o3s.must(t, "", "cage", "start")
	requireBooted(t, staged)
	requireKept(t, before, read(t, o3s, holds), "the swap of the VM's image")
	o3s.must(t, "", "cage", "rebuild")
	requireKept(t, before, read(t, o3s, holds), "the cage's rebuild on the new image")
	// Say what the run compared, for a reader of its log
	if !t.Failed() {
		t.Logf("kept through a swap of %s's image: the project's commit, changes and files, the feature and its data, the user's settings, the hosts the feature needs, the workspace, and the secret with its marker", o3s.version)
	}
}

// anUpdateKeeps makes a home with the release it starts from, fills it, runs o3s update as that release's user does and
// then the steps the release notes name, and requires o3s to be the next release and the home to hold what it held. A
// home in a VM also has to stage the next release's image, boot it at the VM's next start and hold what it held on it.
func anUpdateKeeps(t *testing.T, inVM bool, initArgs ...string) {
	t.Helper()
	from, next := aBinary(t, fromSetting), os.Getenv(toSetting)
	// Stop a run that names no release to update to, or the one the home starts from
	if !release.Newer(next, from.version) {
		t.Fatalf("Setup: %s = %q, want a release after %s", toSetting, next, from.version)
	}
	before := aFilledHome(t, from, initArgs...)

	update := from.offered(t, next)
	image := os.Getenv(imageSetting)
	// Stage the image the run names for a home in its VM
	if inVM && image != "" {
		update = update.with("O3S_VM_IMAGE=" + image)
	}
	updated := update.must(t, "", "update", "--yes")
	to := aBinary(t, fromSetting)
	// Stop where o3s stayed at its release or moved to another one
	if to.version != next {
		t.Fatalf("o3s update left o3s at %s, want %s\n%s", to.version, next, updated)
	}
	var staged vm.Base
	// Stop the VM of a home that staged the next release's image, so the cage's start boots it
	if inVM {
		staged = machine(t).Staged
		// Stop at an update that staged no image of the next release, whose tag the release's publish sets in the
		// registry before its smoke test runs this, or other than the image the run names
		if !strings.Contains(updated, "new image, at the VM's next start") || staged.Sum == "" || (image == "" && staged.Version != next) || (image != "" && staged.Sum != sum(t, image)) {
			t.Fatalf("o3s update printed\n%s\nand staged %+v, want the VM's new image of %s staged for its next start", updated, staged, next)
		}
		to.must(t, "", "cage", "stop")
	}
	to.must(t, "", "cage", "start")
	// Require a home in its VM to boot the staged image and hold what it held on it
	if inVM {
		requireBooted(t, staged)
		requireKept(t, before, read(t, to, holds), "the swap of the VM's image")
	}
	to.must(t, "", "cage", "rebuild")

	after := read(t, to, holds)
	// Require the update to have moved the home's stack, and its cage to come from that stack
	if !strings.Contains(updated, "\nUpdated\n") || after.container == before.container || after.stack == before.stack {
		t.Errorf("o3s update printed\n%s\nand left cage %s of stack %s, want a new cage of a new stack", updated, after.container, after.stack)
	}
	// Require the host process to run at the release the home updated to
	if running := to.must(t, "", "host", "status"); !strings.HasSuffix(strings.TrimSpace(running), "version "+to.version) {
		t.Errorf("o3s host status = %q, want version %s", running, to.version)
	}
	requireKept(t, before, after, "the update")
	// Say what the run compared, for a reader of its log
	if !t.Failed() {
		t.Logf("kept from %s to %s: the project's commit, changes and files, the feature and its data, the user's settings, the hosts the feature needs, the workspace, and the secret with its marker", from.version, to.version)
	}
}

// aFilledHome makes a home with the binary given, fills it with a project, a feature with its data, a setting and a
// secret, requires each part in place, and hands back what the home holds. The home goes at the test's end.
func aFilledHome(t *testing.T, o3s binary, initArgs ...string) state {
	t.Helper()
	// Stop on a machine that keeps a home already, which the test leaves to its user
	if kept := homes.List(); len(kept) > 0 {
		t.Fatalf("Setup: this machine keeps the home %s, run the test on one that keeps none", kept[0].Name)
	}
	removeAtEnd(t, o3s)
	o3s.must(t, "", initArgs...)
	o3s.must(t, "", "feature", "add", feature)
	o3s.must(t, fixture.TokenValue+"\n", "secret", "add", fixture.Secret)
	o3s.must(t, "", "firewall", "add", fixture.Host, "--port", "443", "--secret", fixture.Secret)
	build(t, o3s)
	o3s.must(t, "", "project", "create", fixture.Repo)
	before := read(t, o3s, fill+holds)
	_, allowed := before.settings.Find(fixture.Host)
	// Stop at a home that lacks a part a step has to keep
	if !allowed || len(before.needed) == 0 || !wanted.MatchString(before.cage) || before.secret != fixture.TokenValue || !slices.ContainsFunc(before.features, isFeature) {
		t.Fatalf("Setup: the filled home holds %+v, want each part in place", before)
	}
	return before
}

// sum is the SHA-256 checksum of a file, the checksum a VM records for the image it boots.
func sum(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	// Stop when the image stays unread
	if err != nil {
		t.Fatalf("read %s = %v", path, err)
	}
	defer f.Close()
	h := sha256.New()
	// Stop when the image fails to read through
	if _, err := io.Copy(h, f); err != nil {
		t.Fatalf("read %s = %v", path, err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// requireBooted requires a home's VM to boot the image the update staged, with nothing left beside it. Only then it
// logs the image's checksum, so a run's log names the image it booted.
func requireBooted(t *testing.T, staged vm.Base) {
	t.Helper()
	m := machine(t)
	// Report an image other than the one staged, or a disk left beside it: the record names the new image from the swap
	// on, and only an empty fallback says its guest came up
	if m.Image != staged || m.Staged != (vm.Base{}) || m.Fallback != (vm.Base{}) {
		t.Errorf("the VM boots %+v, staged %+v, fallback %+v, want %+v booted and nothing left beside it", m.Image, m.Staged, m.Fallback, staged)
		return
	}
	t.Logf("booted image %s", m.Image.Sum)
}

// requireKept requires a home to hold what it held before a step: the projects, the feature with its data and the
// secret's marker in the cage, the workspace, the user's settings, the hosts the feature needs, the features and the
// secret on the host.
func requireKept(t *testing.T, before, after state, step string) {
	t.Helper()
	// Require the projects, the feature with its data and the secret's marker in the cage as they were
	if after.cage != before.cage {
		t.Errorf("after %s the cage holds\n%s\nwant what it held before\n%s", step, after.cage, before.cage)
	}
	// Require the workspace to list the project still
	if after.workspace != before.workspace {
		t.Errorf("after %s the workspace = %s\nwant it as it was\n%s", step, after.workspace, before.workspace)
	}
	// Require what the user set as it was
	if diff := cmp.Diff(before.settings, after.settings); diff != "" {
		t.Errorf("after %s the settings changed (-before +after):\n%s", step, diff)
	}
	// Require each host the feature needs as open as it was
	for _, host := range before.needed {
		// Report a host the step dropped, narrowed or took the feature off
		if !slices.Contains(after.needed, host) {
			t.Errorf("after %s the feature needs %q, want %q among them", step, after.needed, host)
		}
	}
	// Require the same features
	if !slices.Equal(after.features, before.features) {
		t.Errorf("after %s the features = %v, want %v", step, after.features, before.features)
	}
	// Require the secret's value on the host
	if after.secret != before.secret {
		t.Errorf("after %s the secret's value differs from the one stored before", step)
	}
}

// binary is an installed o3s of one release, with what its environment holds beside the test's own.
type binary struct {
	path, version string
	env           []string
}

// with is the binary set to run with the settings given beside the test's own.
func (b binary) with(env ...string) binary {
	b.env = append(slices.Clone(b.env), env...)
	return b
}

// offered is the binary on a machine whose releases page names the version as the latest release, as GitHub's does once
// the release is promoted, which it is only after this test passes. Every file still comes from the release itself.
func (b binary) offered(t *testing.T, version string) binary {
	t.Helper()
	page := http.NewServeMux()
	page.Handle("GET /latest", http.RedirectHandler("/tag/v"+version, http.StatusFound))
	page.HandleFunc("GET /download/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://github.com/"+release.Repo+"/releases"+r.URL.Path, http.StatusFound) //nolint:gosec // the test serves the o3s it runs, whose downloads stay on the project's releases
	})
	s := httptest.NewServer(page)
	t.Cleanup(s.Close)
	b.env = append(slices.Clone(b.env), "O3S_RELEASES_URL="+s.URL)
	return b
}

// aBinary finds the installed binary a setting names and reads the release it comes from.
func aBinary(t *testing.T, setting string) binary {
	t.Helper()
	b := binary{path: os.Getenv(setting)}
	// Stop a run that names no binary, so a run that proves nothing never passes
	if b.path == "" {
		t.Fatalf("Setup: set %s to an installed o3s", setting)
	}
	version, ok := strings.CutPrefix(strings.TrimSpace(b.must(t, "", "--version")), "o3s version ")
	// Stop at a binary that names no release
	if !ok {
		t.Fatalf("Setup: %s --version names no release", b.path)
	}
	b.version = version
	return b
}

// run runs o3s with the input on its stdin and hands back what it printed on stdout and on stderr, both in its failure.
func (b binary) run(ctx context.Context, in string, args ...string) (printed, warned string, err error) {
	cmd := exec.CommandContext(ctx, b.path, args...) //nolint:gosec // the run names the installed o3s the test drives
	cmd.Env = append(os.Environ(), b.env...)
	cmd.Stdin = strings.NewReader(in)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Hand back the failure with everything o3s printed
	if err := cmd.Run(); err != nil {
		return stdout.String(), stderr.String(), fmt.Errorf("%s %s: %w\n%s%s", filepath.Base(b.path), strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String(), nil
}

// must runs o3s as run does, logs the step with what o3s warned of, and stops the test when it fails.
func (b binary) must(t *testing.T, in string, args ...string) string {
	t.Helper()
	t.Logf("%s %s", filepath.Base(b.path), strings.Join(args, " "))
	out, warned, err := b.run(t.Context(), in, args...)
	// Stop when the step fails
	if err != nil {
		t.Fatal(err)
	}
	// Log what o3s warned of, which names why a step left something as it was
	if warned != "" {
		t.Logf("warned\n%s", warned)
	}
	return out
}

// state is what a home holds: what its cage prints, the cage's container and the stack it comes from, what the user
// set, the hosts the feature needs, the features, the workspace and the secret on the host.
type state struct {
	cage, container, stack string
	settings               config.Config
	needed                 []string
	features               []string
	workspace, secret      string
}

// read reads what the home holds, its cage with the script.
func read(t *testing.T, o3s binary, script string) state {
	t.Helper()
	r := record(t)
	var s state
	s.container = strings.TrimSpace(onEngine(t, o3s, r, cages...))
	// Stop when other than one cage runs
	if len(strings.Fields(s.container)) != 1 {
		t.Fatalf("the running cages = %q, want one", s.container)
	}
	s.stack = strings.TrimSpace(onEngine(t, o3s, r, "docker", "inspect", "--format", `{{index .Config.Labels "`+home.StackLabel+`"}}`, s.container))
	s.cage = onEngine(t, o3s, r, "docker", "exec", "-u", fixture.CageUser, s.container, "sh", "-c",
		"echo "+base64.StdEncoding.EncodeToString([]byte(script))+" | base64 -d | sh")
	settings, err := config.Load(r.Path)
	// Stop when the settings stay unread
	if err != nil {
		t.Fatalf("read the settings = %v", err)
	}
	s.needed = needs(settings)
	// Leave what the user set in the settings, apart from what the feature brought
	settings.Release(feature)
	s.settings = settings
	dc, err := devcontainer.Load(r.Path)
	// Stop when the features stay unread
	if err != nil {
		t.Fatalf("read the features = %v", err)
	}
	s.features = dc.Features()
	workspace, err := os.ReadFile(home.Workspace(r.Path))
	// Stop when the workspace stays unread
	if err != nil {
		t.Fatalf("read the workspace = %v", err)
	}
	s.workspace = string(workspace)
	path, err := secrets.Path()
	// Stop when the place of the secrets stays unknown
	if err != nil {
		t.Fatalf("find the secrets = %v", err)
	}
	store, err := secrets.Load(path)
	// Stop when the secrets stay unread
	if err != nil {
		t.Fatalf("read the secrets = %v", err)
	}
	s.secret, _ = store.Value(fixture.Secret)
	return s
}

// machine reads what the home's VM records, its images among them.
func machine(t *testing.T) vm.Machine {
	t.Helper()
	var m vm.Machine
	spec, err := os.ReadFile(filepath.Join(paths.VMs(), record(t).VM(), "machine.json"))
	// Stop when the machine stays unread
	if err := errors.Join(err, json.Unmarshal(spec, &m)); err != nil {
		t.Fatalf("read the VM's machine = %v", err)
	}
	return m
}

// cages is the command that names the cage's running container.
var cages = []string{"docker", "ps", "-q", "--filter", "label=com.docker.compose.service=cage"}

// build makes the home's cage from its settings as they stand: it takes down the cage init starts and starts one anew,
// the steps every release knows.
func build(t *testing.T, o3s binary) {
	t.Helper()
	r := record(t)
	// Take down each cage that runs
	for id := range strings.FieldsSeq(onEngine(t, o3s, r, cages...)) {
		onEngine(t, o3s, r, "docker", "rm", "--force", id)
	}
	o3s.must(t, "", "cage", "start")
}

// record reads what the machine keeps of the home.
func record(t *testing.T) homes.Record {
	t.Helper()
	r, err := homes.Load(homes.Default)
	// Stop when the machine keeps no record of the home
	if err != nil {
		t.Fatalf("read the home's record = %v", err)
	}
	return r
}

// needs names each host the feature needs in each phase, with the ports and the secrets open to it there.
func needs(c config.Config) []string {
	var out []string
	// Look at every host
	for _, h := range c.Hosts {
		var bound []string
		// Name every secret the host carries
		for _, b := range h.Secrets {
			bound = append(bound, b.Name)
		}
		// Name the host in the build where the feature needs it there
		if slices.Contains(h.NeededBy.Build, feature) {
			out = append(out, fmt.Sprint("build ", h.Name, h.Ports, bound))
		}
		// Name the host in the run where the feature needs it there
		if slices.Contains(h.NeededBy.Run, feature) {
			out = append(out, fmt.Sprint("run ", h.Name, h.Ports, bound))
		}
	}
	return out
}

// onEngine runs a command where the home's container engine runs, in the home's VM or on this machine.
func onEngine(t *testing.T, o3s binary, r homes.Record, args ...string) string {
	t.Helper()
	// Reach the engine of a home in its VM through the VM's shell
	if r.Driven() {
		return o3s.must(t, "", append([]string{"cage", "shell", "--vm", "--"}, args...)...)
	}
	out, err := exec.CommandContext(t.Context(), args[0], args[1:]...).Output() //nolint:gosec // the test runs the engine commands it names itself
	// Stop when the command fails
	if err != nil {
		t.Fatalf("%s = %v", strings.Join(args, " "), err)
	}
	return string(out)
}

// isFeature reports whether a config's key names the feature, whatever its version.
func isFeature(key string) bool {
	return strings.HasPrefix(key, feature+":")
}

// removeAtEnd keeps the home's logs where the test failed, and then removes the home the test made, its host process
// and its VM or its containers.
func removeAtEnd(t *testing.T, o3s binary) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		// Keep the logs of a failed test where the run names a folder for them
		if logs := os.Getenv(stacktest.FailureLogsSetting); t.Failed() && logs != "" {
			// Note logs the command fails to collect
			if _, _, err := o3s.run(ctx, "", "cage", "logs", logs); err != nil {
				t.Logf("keep the logs = %v", err)
			}
		}
		// Take every step, whichever of them the home still needs
		for _, args := range [][]string{{"cage", "rm", "--yes"}, {"host", "stop"}, {"host", "uninstall"}} {
			_, _, _ = o3s.run(ctx, "", args...)
		}
	})
}
