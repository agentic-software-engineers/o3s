package sops_test

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// The pin names a release by three numbers.
func TestVersionNamesARelease(t *testing.T) {
	got := sops.Version()

	// Require three numbers
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(got) {
		t.Errorf("Version() = %q, want three numbers", got)
	}
}

// The binary's name follows the release's names: system and architecture, and the architecture alone on Windows.
func TestAssetNamesTheReleasesBinary(t *testing.T) {
	cases := map[[2]string]string{
		{"linux", "amd64"}:   "sops-v1.2.3.linux.amd64",
		{"darwin", "arm64"}:  "sops-v1.2.3.darwin.arm64",
		{"windows", "amd64"}: "sops-v1.2.3.amd64.exe",
	}
	// Check every platform
	for p, want := range cases {
		got := sops.Asset("1.2.3", p[0], p[1])

		// Require the release's name
		if got != want {
			t.Errorf("Asset(%s/%s) = %q, want %q", p[0], p[1], got, want)
		}
	}
}

// update reads the pinned release's binaries and their checksums into the pins.
var update = flag.Bool("update", false, "read the pinned release's binaries and checksums into sops.env")

// systems are the systems and architectures o3s ships for, each of which runs SOPS on the host.
var systems = [][2]string{{"darwin", "amd64"}, {"darwin", "arm64"}, {"linux", "amd64"}, {"linux", "arm64"}, {"windows", "amd64"}, {"windows", "arm64"}}

// The pins name the pinned release's binary for every system o3s ships for, each with a checksum, so a release that
// moves the version alone fails here until -update reads the new binaries and checksums in.
func TestThePinsNameThePinnedReleasesBinaries(t *testing.T) {
	// Read the release's checksums into the pins first where the run asks for it
	if *update {
		refresh(t)
	}
	pins := sops.Pins()

	// Check every system
	for _, p := range systems {
		name := sops.PinName(p[0], p[1])
		// Require the release's binary
		if want := sops.Asset(sops.Version(), p[0], p[1]); pins[name] != want {
			t.Errorf("%s = %q, want %q, run go test ./internal/sops -update", name, pins[name], want)
		}
		// Require a checksum
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(pins[name+"_SHA256"]) {
			t.Errorf("%s_SHA256 = %q, want a SHA-256 checksum", name, pins[name+"_SHA256"])
		}
	}
}

// refresh writes the pins anew from the checksums the pinned release publishes, keeping the comments and the version.
func refresh(t *testing.T) {
	t.Helper()
	version := sops.Version()
	url := "https://github.com/getsops/sops/releases/download/v" + version + "/" + sops.Checksums(version)
	data, err := os.ReadFile("sops.env")
	// Stop on pins that fail to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var out strings.Builder
	// Keep the comments and the version
	for line := range strings.Lines(string(data)) {
		// Keep a line that names no binary
		if !strings.HasPrefix(line, "SOPS_") || strings.HasPrefix(line, "SOPS_VERSION=") {
			out.WriteString(line)
		}
	}
	// Pin every system's binary with its checksum
	for _, p := range systems {
		asset := sops.Asset(version, p[0], p[1])
		sum, err := fetch.ChecksumOf(t.Context(), url, asset)
		// Stop on a checksum the release lacks
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		name := sops.PinName(p[0], p[1])
		fmt.Fprintf(&out, "%s=%s\n%s_SHA256=%s\n", name, asset, name, sum)
	}
	// Stop on pins that fail to write
	if err := os.WriteFile("sops.env", []byte(out.String()), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Skip("sops.env holds the new pins, run the tests again to read them")
}

// fake writes a SOPS stand-in that records its arguments, its folder, the size of the settings file it was given, the
// folders it would look for keys in and every SOPS setting it sees, and echoes stdin.
func fake(t *testing.T) (sops.Binary, string) {
	t.Helper()
	// Skip a system without a shell for the stand-in
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "sops.log")
	script := "#!/bin/sh\n{ echo \"$*\"; echo \"dir=$PWD\"; echo \"settings=$(wc -c < \"$2\")\"; " +
		"env | grep -E '^(HOME|XDG_CONFIG_HOME|APPDATA|USERPROFILE|SOPS_[A-Z_]*)=' | sort; } > " + log + "\ncat\n"
	path := filepath.Join(dir, "sops")
	// Stop when the stand-in stays unwritten
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { //nolint:gosec // the stand-in runs for its owner
		t.Fatalf("Setup: %v", err)
	}
	return sops.Binary{Path: path}, log
}

// recorded reads what the stand-in recorded, with its scratch folder in place of the folder's path.
func recorded(t *testing.T, log string) string {
	t.Helper()
	data, _ := os.ReadFile(log)
	dir, _, _ := strings.Cut(strings.SplitN(string(data), "dir=", 2)[1], "\n")
	return strings.ReplaceAll(string(data), dir, "$SCRATCH")
}

// userKeys points the user's folders at a folder of their own and gives SOPS settings of the user's, so a run shows it
// leaves them out.
func userKeys(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("SOPS_AGE_KEY", fixture.TokenValue)
}

// Encrypting passes an empty settings file of its own, the recipient and the file's name, the plain document on stdin,
// and an environment whose folders are all the scratch folder, without any SOPS setting of the user's.
func TestBinaryEncryptRunsApartFromTheUser(t *testing.T) {
	b, log := fake(t)
	userKeys(t)

	got, err := b.Encrypt(t.Context(), fixture.SecretsFile, []byte(fixture.SecretValue), fixture.AgeRecipient)

	want := "--config $SCRATCH/settings.yaml encrypt --age " + fixture.AgeRecipient + " --filename-override example.yaml\n" +
		"dir=$SCRATCH\nsettings=0\nHOME=$SCRATCH\nXDG_CONFIG_HOME=$SCRATCH\n"
	// Require the arguments and the scratch folder alone, and the document passed through
	if r := recorded(t, log); err != nil || r != want || string(got) != fixture.SecretValue {
		t.Errorf("Encrypt() = %q, %v, recorded:\n%s\nwant:\n%s", got, err, r, want)
	}
}

// Decrypting passes an empty settings file of its own and the file's name, and the key file as the sole key SOPS
// reaches.
func TestBinaryDecryptOpensWithTheKeyFileAlone(t *testing.T) {
	b, log := fake(t)
	userKeys(t)

	_, err := b.Decrypt(t.Context(), fixture.SecretsFile, []byte(fixture.Message), fixture.AgeKeyFile)

	want := "--config $SCRATCH/settings.yaml decrypt --filename-override example.yaml --output-type json\n" +
		"dir=$SCRATCH\nsettings=0\nHOME=$SCRATCH\nSOPS_AGE_KEY_FILE=" + fixture.AgeKeyFile + "\nXDG_CONFIG_HOME=$SCRATCH\n"
	// Require the arguments, the scratch folder and the key file alone
	if r := recorded(t, log); err != nil || r != want {
		t.Errorf("Decrypt() = %v, recorded:\n%s\nwant:\n%s", err, r, want)
	}
}

// pinnedTool is the pinned SOPS release on this machine, and skips the test on a machine without it, where the
// stand-in covers the calls.
func pinnedTool(t *testing.T) sops.Binary {
	t.Helper()
	path, err := exec.LookPath("sops")
	// Skip a machine without SOPS
	if err != nil {
		t.Skip("sops is missing on this machine")
	}
	out, _ := exec.CommandContext(t.Context(), path, "--version", "--disable-version-check").Output()
	// Skip a SOPS other than the pinned release
	if f := strings.Fields(string(out)); len(f) < 2 || f[1] != sops.Version() {
		t.Skipf("sops on this machine says %q, want %s", strings.TrimSpace(string(out)), sops.Version())
	}
	return sops.Binary{Path: path}
}

// plant has the pinned SOPS encrypt a document the way the cage could, with the arguments the cage picks, in a folder
// apart from the test's own settings.
func plant(t *testing.T, b sops.Binary, plain string, args ...string) []byte {
	t.Helper()
	dir := t.TempDir()
	run := exec.CommandContext(t.Context(), b.Path, append([]string{"encrypt", "--filename-override", filepath.Base(fixture.SecretsFile)}, args...)...) //nolint:gosec // the test runs the pinned SOPS with its own arguments
	run.Dir, run.Env, run.Stdin = dir, []string{"HOME=" + dir, "XDG_CONFIG_HOME=" + dir}, strings.NewReader(plain)
	out, err := run.Output()
	// Stop on a document that stays unencrypted
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return out
}

// otherKey writes an age key apart from the home's, as the cage could hold one, and hands back its file and recipient.
func otherKey(t *testing.T) (string, string) {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	// Stop on a key that fails to appear
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	file := filepath.Join(t.TempDir(), "keys.txt")
	// Stop on a key file that stays unwritten
	if err := os.WriteFile(file, []byte(id.String()+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return file, id.Recipient().String()
}

// homeKey makes the home's age key and hands back its folder, its file and its recipient.
func homeKey(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	k, err := agekey.Create(dir, fixture.AgeKey)
	// Stop on a key that fails to appear
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return dir, agekey.Path(dir, fixture.AgeKey), k.Recipient
}

// With the pinned SOPS on the machine, a value encrypted into a new file and a second one put beside it decrypt with
// the post-quantum age key.
func TestBinaryRoundTripsWithThePinnedTool(t *testing.T) {
	b := pinnedTool(t)
	dir, keyFile, recipient := homeKey(t)
	doc, err := sops.Put(t.Context(), b, fixture.SecretsFile, nil, keyFile, recipient, fixture.Secret, fixture.SecretValue)
	// Stop when the first value stays unencrypted
	if err != nil {
		t.Fatalf("Put() new = %v", err)
	}
	doc, err = sops.Put(t.Context(), b, fixture.SecretsFile, doc, keyFile, recipient, fixture.OtherSecret, fixture.TokenValue)
	// Stop when the second value stays out
	if err != nil {
		t.Fatalf("Put() existing = %v", err)
	}

	got, err := sops.Values{Tool: b, Keys: dir}.Decrypt(t.Context(), fixture.AgeKey, fixture.SecretsFile, doc)

	// Require both values back
	if err != nil || got[fixture.Secret] != fixture.SecretValue || got[fixture.OtherSecret] != fixture.TokenValue {
		t.Errorf("Decrypt() = %v, %v", got, err)
	}
	// Require the encrypted file without the values
	if strings.Contains(string(doc), fixture.SecretValue) || strings.Contains(string(doc), fixture.TokenValue) {
		t.Errorf("encrypted file holds a value:\n%s", doc)
	}
}

// A file the cage planted with every value left unencrypted gets the new value encrypted all the same, under o3s's own
// settings.
func TestPutEncryptsAPlantedFileThatLeavesValuesOpen(t *testing.T) {
	b := pinnedTool(t)
	_, keyFile, recipient := homeKey(t)
	planted := plant(t, b, `{"`+fixture.OtherSecret+`":"`+fixture.TokenValue+`"}`, "--age", recipient, "--unencrypted-regex", ".*")

	doc, err := sops.Put(t.Context(), b, fixture.SecretsFile, planted, keyFile, recipient, fixture.Secret, fixture.SecretValue)

	// Require the value encrypted, and the planted setting gone
	if err != nil || strings.Contains(string(doc), fixture.SecretValue) || strings.Contains(string(doc), "unencrypted_regex") {
		t.Errorf("Put() = %v, wrote:\n%s", err, doc)
	}
}

// A file the cage planted with a data key it knows, encrypted to the cage's own key beside the home's, gets a new data
// key encrypted to the home's key alone, so the cage's key opens the new file no more.
func TestPutTakesANewDataKeyOverAPlantedFile(t *testing.T) {
	b := pinnedTool(t)
	_, keyFile, recipient := homeKey(t)
	cageFile, cageRecipient := otherKey(t)
	planted := plant(t, b, `{"`+fixture.OtherSecret+`":"`+fixture.TokenValue+`"}`, "--age", recipient+","+cageRecipient)

	doc, err := sops.Put(t.Context(), b, fixture.SecretsFile, planted, keyFile, recipient, fixture.Secret, fixture.SecretValue)
	// Stop when the value stays out
	if err != nil {
		t.Fatalf("Put() = %v", err)
	}

	_, cageErr := b.Decrypt(t.Context(), fixture.SecretsFile, doc, cageFile)
	_, homeErr := b.Decrypt(t.Context(), fixture.SecretsFile, doc, keyFile)

	// Require the home's key alone to open the new file
	if cageErr == nil || homeErr != nil || strings.Contains(string(doc), cageRecipient) {
		t.Errorf("Decrypt() with the cage's key = %v, with the home's = %v, wrote:\n%s", cageErr, homeErr, doc)
	}
}

// A key in the user's own SOPS key file stays out of reach, so a file encrypted to it fails to open with the home's
// key file.
func TestBinaryLeavesTheUsersKeyFileOut(t *testing.T) {
	b := pinnedTool(t)
	_, keyFile, _ := homeKey(t)
	userFile, userRecipient := otherKey(t)
	config := t.TempDir()
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	// Stop on a user key file that stays unplanted
	if err := os.MkdirAll(filepath.Join(config, "sops", "age"), 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	key, _ := os.ReadFile(userFile)
	// Stop on a user key file that stays unplanted
	if err := os.WriteFile(filepath.Join(config, "sops", "age", "keys.txt"), key, 0o600); err != nil { //nolint:gosec // the test writes into its own temporary folder
		t.Fatalf("Setup: %v", err)
	}
	doc := plant(t, b, `{"`+fixture.Secret+`":"`+fixture.SecretValue+`"}`, "--age", userRecipient)

	_, err := b.Decrypt(t.Context(), fixture.SecretsFile, doc, keyFile)

	// Require the file to stay closed
	if err == nil {
		t.Errorf("Decrypt() = nil, want the user's key out of reach")
	}
}

// A settings file planted in a folder above the scratch folder leaves the encryption as o3s sets it.
func TestBinaryEncryptLeavesAPlantedSettingsFileOut(t *testing.T) {
	// Skip a system whose temporary folder follows no variable the test can move
	if runtime.GOOS == "windows" {
		t.Skip("the temporary folder follows TMPDIR on Unix")
	}
	b := pinnedTool(t)
	_, _, recipient := homeKey(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	// Stop on a settings file that stays unplanted
	if err := os.WriteFile(filepath.Join(tmp, ".sops.yaml"), []byte("creation_rules:\n  - unencrypted_regex: \".*\"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	doc, err := b.Encrypt(t.Context(), fixture.SecretsFile, []byte(`{"`+fixture.Secret+`":"`+fixture.SecretValue+`"}`), recipient)

	// Require the value encrypted
	if err != nil || strings.Contains(string(doc), fixture.SecretValue) {
		t.Errorf("Encrypt() = %v, wrote:\n%s", err, doc)
	}
}
