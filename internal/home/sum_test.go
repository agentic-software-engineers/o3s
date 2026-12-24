package home_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// sumsOf stamps a home's stack and hands back its sums, and stops the test where they stay unwritten.
func sumsOf(t *testing.T, dir string) string {
	t.Helper()
	sums, err := home.Stamp(dir)
	// Stop when the sums stay unwritten
	if err != nil {
		t.Fatalf("Stamp(%q) = %v", dir, err)
	}
	return string(sums)
}

// cageEnv are the values a start writes for compose, the ones a cage takes at create time.
var cageEnv = "O3S_STACK=" + fixture.HomeName + "\nO3S_RUNTIME=runc\nO3S_CPUS=" + strconv.Itoa(fixture.CageCPUs) + "\nO3S_MARKER=" + fixture.Marker + "\n"

// edited adds a line to a file of a home's stack, by its path inside the stack folder.
func edited(t *testing.T, dir, path string) {
	t.Helper()
	file := filepath.Join(dir, ".devcontainer", filepath.FromSlash(path))
	data, _ := os.ReadFile(file)
	// Stop when the file stays unedited
	if err := os.WriteFile(file, append(data, '\n'), 0o600); err != nil { //nolint:gosec // the tests edit the stack of a home they made
		t.Fatalf("Setup: %v", err)
	}
}

// Two homes that hold the same stack carry the same sums, stamped as often as asked.
func TestStampStaysForTheSameStack(t *testing.T) {
	one, other := anInitializedHome(t), anInitializedHome(t)

	first, again, second := sumsOf(t, one), sumsOf(t, one), sumsOf(t, other)

	// Require the same sums for the same stack
	if first != again || first != second {
		t.Errorf("Stamp() = %q, %q and %q, want the same sums for the same stack", first, again, second)
	}
}

// Every file of the stack that shapes the cage moves the sums, and the settings schema, which serves the editor alone,
// leaves them.
func TestStampMovesWithEveryFileThatShapesTheCage(t *testing.T) {
	tests := []struct {
		path  string
		moves bool
	}{
		{"apparmor.conf", true},
		{"cage/check-egress.sh", true},
		{"cage/check-stack.sh", true},
		{"cage/helpers.sh", true},
		{"cage/markers.sh", true},
		{"cage/redirect.sh", true},
		{"cage/start.sh", true},
		{"compose.yaml", true},
		{"devcontainer.json", true},
		{"helpers.env", true},
		{"o3s.schema.json", false},
		{"proxy.env", true},
		{"seccomp.json", true},
		{"trust.env", true},
	}
	// Check every file of the stack
	for _, tt := range tests {
		dir := anInitializedHome(t)
		before := sumsOf(t, dir)
		edited(t, dir, tt.path)

		after := sumsOf(t, dir)

		// Report a file whose edit moves the sums other than it should
		if moved := after != before; moved != tt.moves {
			t.Errorf("an edit of %s moves the sums: %t, want %t", tt.path, moved, tt.moves)
		}
	}
}

// withTheHomesOwnKeys gives a home's config features, env and an install order of its own, the keys the home owns.
func withTheHomesOwnKeys(t *testing.T, dir string) {
	t.Helper()
	config := filepath.Join(dir, ".devcontainer", "devcontainer.json")
	data, err := os.ReadFile(config)
	// Stop when the config fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ref := fixture.Store + "/" + fixture.Feature
	edited := strings.Replace(string(data), `"features": {}`, fmt.Sprintf(`"features": {%q: {}}`, ref+":"+fixture.Major), 1)
	edited = strings.Replace(edited, "\n}", fmt.Sprintf(",\n    \"containerEnv\": {\"EXAMPLE_MODE\": \"strict\"},\n    \"overrideFeatureInstallOrder\": [%q]\n}", ref), 1)
	// Stop when the config stays unedited
	if edited == string(data) || os.WriteFile(config, []byte(edited), 0o600) != nil { //nolint:gosec // the tests edit the stack of a home they made
		t.Fatalf("Setup: the config of %s stays unedited", dir)
	}
}

// The features, env and install order a home gives its config leave the sums, since a rebuild the user asks for applies
// them, while the rest of the config moves them.
func TestStampLeavesTheKeysTheHomeOwns(t *testing.T) {
	dir := anInitializedHome(t)
	before := sumsOf(t, dir)
	withTheHomesOwnKeys(t, dir)

	after := sumsOf(t, dir)

	// Require the same sums for the home's own keys
	if after != before {
		t.Errorf("Stamp() after the home's own keys = %q, want %q", after, before)
	}
}

// A stack that pins its tools at another image carries other sums.
func TestStampMovesWithAPinnedImage(t *testing.T) {
	aRelease(t, fixture.Version, map[string]string{release.BridgeImage: fixture.CageDigest})
	one := anInitializedHome(t)
	aRelease(t, fixture.Version, map[string]string{release.BridgeImage: fixture.NewerCageDigest})
	other := anInitializedHome(t)

	first, second := sumsOf(t, one), sumsOf(t, other)

	// Require sums of their own for each pin
	if first == second {
		t.Errorf("Stamp() = %q for both pins, want sums of their own for each", first)
	}
}

// A stamp writes the stack's sums as sha256sum reads them, the ones it hands back.
func TestStampWritesTheSumsItHandsBack(t *testing.T) {
	dir := anInitializedHome(t)

	got, err := home.Stamp(dir)

	data, _ := os.ReadFile(filepath.Join(dir, ".devcontainer", home.SumFile))
	// Require the sums written as handed back
	if err != nil || string(got) != string(data) {
		t.Errorf("Stamp() = %q, %v, want the sums the home holds %q", got, err, data)
	}
	// Require every line in sha256sum's form
	if !regexp.MustCompile(`^([0-9a-f]{64}  [a-z/.-]+\n)+$`).Match(data) {
		t.Errorf("%s =\n%s\nwant sha256sum's lines", home.SumFile, data)
	}
}

// The digest is the sha256 of the sums and the values a cage takes at create time, its own line left out.
func TestDigestCoversTheSumsAndTheValues(t *testing.T) {
	sums := []byte(strings.Repeat("0", 64) + "  compose.yaml\n")

	got := home.Digest(sums, []byte(cageEnv))

	sorted := strings.Split(strings.TrimSuffix(cageEnv, "\n"), "\n")
	slices.Sort(sorted)
	sum := sha256.Sum256([]byte(string(sums) + strings.Join(sorted, "\n") + "\n"))
	// Require the sha256 of the sums and the values in byte order
	if want := hex.EncodeToString(sum[:]); got != want {
		t.Errorf("Digest() = %q, want %q", got, want)
	}
}

// The digest stays with the values in another order or with its own line among them, and moves with any value or sum.
func TestDigestMovesWithTheValuesAlone(t *testing.T) {
	sums := []byte(strings.Repeat("0", 64) + "  compose.yaml\n")
	base := home.Digest(sums, []byte(cageEnv))
	tests := []struct {
		name      string
		sums, env string
		moves     bool
	}{
		{"the same values", string(sums), cageEnv, false},
		{"the values in another order", string(sums), "O3S_MARKER=" + fixture.Marker + "\nO3S_CPUS=" + strconv.Itoa(fixture.CageCPUs) + "\nO3S_RUNTIME=runc\nO3S_STACK=" + fixture.HomeName + "\n", false},
		{"the digest's own line", string(sums), "O3S_STACK_DIGEST=" + fixture.StackDigest + "\n" + cageEnv, false},
		{"another runtime", string(sums), strings.Replace(cageEnv, "O3S_RUNTIME=runc", "O3S_RUNTIME=sysbox-runc", 1), true},
		{"another limit", string(sums), strings.Replace(cageEnv, "O3S_CPUS="+strconv.Itoa(fixture.CageCPUs), "O3S_CPUS=0", 1), true},
		{"other sums", strings.Repeat("1", 64) + "  compose.yaml\n", cageEnv, true},
	}
	// Check every change to the values and the sums
	for _, tt := range tests {
		got := home.Digest([]byte(tt.sums), []byte(tt.env))

		// Report a change that moves the digest other than it should
		if moved := got != base; moved != tt.moves {
			t.Errorf("%s moves the digest: %t, want %t", tt.name, moved, tt.moves)
		}
	}
}

// The cage carries the digest of the stack it is made from as a label, which a start compares with the home's stack.
func TestComposeLabelsTheCageWithItsStack(t *testing.T) {
	dir := anInitializedHome(t)

	data, err := os.ReadFile(filepath.Join(dir, ".devcontainer", "compose.yaml"))

	// Require the label filled from the value a start writes
	if want := "      " + home.StackLabel + ": ${O3S_STACK_DIGEST}\n"; err != nil || !strings.Contains(string(data), want) {
		t.Errorf("compose.yaml = %v, lacks %q", err, want)
	}
}

// checkStack runs the cage's stack check on a home with the digest the cage was made with, and hands back what it said.
func checkStack(t *testing.T, dir, digest string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(dir, ".devcontainer", "cage", "check-stack.sh")) //nolint:gosec // the tests run the script of a home they made
	cmd.Env = append(os.Environ(), "O3S_STACK_DIGEST="+digest)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// aStampedHome hands a test a home whose stack carries its sums and its values for compose, and the digest a cage
// made from them carries.
func aStampedHome(t *testing.T) (string, string) {
	t.Helper()
	// Skip where the tools the cage checks its stack with are out of reach
	for _, tool := range []string{"bash", "sha256sum", "sort"} {
		// Skip on the first tool that is missing
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is out of reach", tool)
		}
	}
	dir := anInitializedHome(t)
	digest := home.Digest([]byte(sumsOf(t, dir)), []byte(cageEnv))
	valuesFor(t, dir, cageEnv+"O3S_STACK_DIGEST="+digest+"\n")
	return dir, digest
}

// valuesFor writes the values for compose a home holds.
func valuesFor(t *testing.T, dir, env string) {
	t.Helper()
	// Stop when the values stay unwritten
	if err := os.WriteFile(filepath.Join(dir, ".devcontainer", ".env"), []byte(env), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// A cage starts on the stack it was made from.
func TestCheckStackPassesTheStackTheCageWasMadeFrom(t *testing.T) {
	dir, digest := aStampedHome(t)

	out, err := checkStack(t, dir, digest)

	// Require a quiet pass
	if err != nil || out != "" {
		t.Errorf("check-stack.sh = %v\n%s\nwant a quiet pass", err, out)
	}
}

// A cage starts on the values it was made from in another order.
func TestCheckStackPassesTheValuesInAnotherOrder(t *testing.T) {
	dir, digest := aStampedHome(t)
	valuesFor(t, dir, "O3S_STACK_DIGEST="+digest+"\nO3S_MARKER="+fixture.Marker+"\nO3S_CPUS="+strconv.Itoa(fixture.CageCPUs)+"\nO3S_RUNTIME=runc\nO3S_STACK="+fixture.HomeName+"\n")

	out, err := checkStack(t, dir, digest)

	// Require a quiet pass
	if err != nil || out != "" {
		t.Errorf("check-stack.sh = %v\n%s\nwant a quiet pass", err, out)
	}
}

// A cage starts on the stack it was made from after the home gives its config features, env and an install order.
func TestCheckStackPassesTheKeysTheHomeOwns(t *testing.T) {
	dir, digest := aStampedHome(t)
	withTheHomesOwnKeys(t, dir)

	out, err := checkStack(t, dir, digest)

	// Require a quiet pass
	if err != nil || out != "" {
		t.Errorf("check-stack.sh = %v\n%s\nwant a quiet pass", err, out)
	}
}

// A cage stops before it starts on a stack other than the one it was made from, however the stack moved.
func TestCheckStackStopsACageOnAnotherStack(t *testing.T) {
	tests := []struct {
		name       string
		edit       string
		remove     string
		restamp    bool
		values     string
		digestless bool
	}{
		{name: "a file edited since the last stamp", edit: "proxy.env"},
		{name: "a stamp of another stack", edit: "trust.env", restamp: true},
		{name: "a file of the stack gone", remove: "proxy.env"},
		{name: "another runtime", values: strings.Replace(cageEnv, "O3S_RUNTIME=runc", "O3S_RUNTIME=sysbox-runc", 1)},
		{name: "a cage made before stacks carried a digest", digestless: true},
	}
	// Check every way a stack moves
	for _, tt := range tests {
		dir, digest := aStampedHome(t)
		// Move the stack by an edit
		if tt.edit != "" {
			edited(t, dir, tt.edit)
		}
		// Move the stack by a removal
		if tt.remove != "" {
			_ = os.Remove(filepath.Join(dir, ".devcontainer", tt.remove))
		}
		// Stamp the moved stack, as a later start does
		if tt.restamp {
			_, _ = home.Stamp(dir)
		}
		// Move the values a cage takes at create time
		if tt.values != "" {
			valuesFor(t, dir, tt.values+"O3S_STACK_DIGEST="+home.Digest([]byte(sumsOf(t, dir)), []byte(tt.values))+"\n")
		}
		// Make the cage without a digest
		if tt.digestless {
			digest = ""
		}

		out, err := checkStack(t, dir, digest)

		// Require a failure that names the rebuild alone
		if want := "[o3s] ERROR: the stack changed since this cage was made, rebuild the cage\n"; err == nil || out != want {
			t.Errorf("%s: check-stack.sh = %v\n%s\nwant a failure that prints %q alone", tt.name, err, out, want)
		}
	}
}
