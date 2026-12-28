package home_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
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
var cageEnv = "O3S_STACK=" + fixture.HomeName + "\nO3S_RUNTIME=runc\nO3S_CPUS=" + strconv.Itoa(fixture.CageCPUs) + "\n"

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
	c, err := devcontainer.Load(dir)
	// Stop when the config fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ref := fixture.Store + "/" + fixture.Feature
	c.SetFeature(ref, ref+":"+fixture.Major, map[string]any{})
	c.SetEnv("EXAMPLE_MODE", "strict")
	c.SetInstallOrder([]string{ref})
	// Stop when the config stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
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
	if !regexp.MustCompile(`^([0-9a-f]{64}  [a-z0-9/.-]+\n)+$`).Match(data) {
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
		{"the values in another order", string(sums), "O3S_CPUS=" + strconv.Itoa(fixture.CageCPUs) + "\nO3S_RUNTIME=runc\nO3S_STACK=" + fixture.HomeName + "\n", false},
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

// The proxy's CA the trust feature installs moves the sums, so a cage made under another CA reads as made from another
// stack.
func TestStampMovesWithTheProxyCA(t *testing.T) {
	dir := anInitializedHome(t)
	before := sumsOf(t, dir)
	cert := filepath.Join(t.TempDir(), "ca.crt")
	// Stop when the certificate stays unwritten
	if err := os.WriteFile(cert, []byte(fixture.Message), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the certificate fails to reach the trust feature
	if err := home.TrustCA(dir, cert); err != nil {
		t.Fatalf("Setup: TrustCA() = %v", err)
	}

	after := sumsOf(t, dir)

	// Require the sums to move with the certificate
	if after == before || !strings.Contains(after, home.TrustCert) {
		t.Errorf("Stamp() = %q after the CA arrived, want the sums of %s beside %q", after, home.TrustCert, before)
	}
}
