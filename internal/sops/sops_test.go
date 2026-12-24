package sops_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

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

// release serves a release's binary and its checksums, the binary's checksum given, for as long as the test runs, and
// points Ensure at it with an empty data folder.
func release(t *testing.T, sum string) {
	t.Helper()
	version := sops.Version()
	asset := sops.Asset(version, runtime.GOOS, runtime.GOARCH)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answer the checksums and the binary by their names
		switch r.URL.Path {
		case "/v" + version + "/" + sops.Checksums(version):
			_, _ = w.Write([]byte(sum + "  " + asset + "\n"))
		case "/v" + version + "/" + asset:
			_, _ = w.Write([]byte(fixture.Message))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("O3S_SOPS_RELEASES_URL", srv.URL)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
}

// checksum is the SHA-256 checksum of a text, as a release publishes it.
func checksum(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// The binary lands in the data folder once its checksum matches the release's.
func TestEnsureDownloadsTheBinaryThatMatches(t *testing.T) {
	release(t, checksum(fixture.Message))

	b, err := sops.Ensure(t.Context())

	got, _ := os.ReadFile(b.Path)
	// Require the binary in place
	if err != nil || string(got) != fixture.Message {
		t.Errorf("Ensure() = %+v, %v, holding %q, want %q", b, err, got, fixture.Message)
	}
}

// A binary that differs from the release's checksum is turned away and leaves no binary behind.
func TestEnsureTurnsAwayABinaryThatDiffers(t *testing.T) {
	release(t, checksum(fixture.Reply))

	_, err := sops.Ensure(t.Context())

	left, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_DATA_HOME"), "o3s", "sops", "*", "*"))
	// Require the checksum's failure and no binary
	if !errors.Is(err, fetch.ErrChecksum) || len(left) != 0 {
		t.Errorf("Ensure() = %v, left %v, want ErrChecksum and nothing", err, left)
	}
}

// fake writes a SOPS stand-in that records its arguments and every SOPS setting it sees, and echoes stdin.
func fake(t *testing.T) (sops.Binary, string) {
	t.Helper()
	// Skip a system without a shell for the stand-in
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "sops.log")
	script := "#!/bin/sh\n{ echo \"$*\"; env | grep '^SOPS_' | sort; } > " + log + "\ncat\n"
	path := filepath.Join(dir, "sops")
	// Stop when the stand-in stays unwritten
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { //nolint:gosec // the stand-in runs for its owner
		t.Fatalf("Setup: %v", err)
	}
	return sops.Binary{Path: path}, log
}

// Encrypting passes the recipient and the file's name, the plain document on stdin, and no SOPS setting of the caller.
func TestBinaryEncryptReadsTheDocumentOnStdin(t *testing.T) {
	b, log := fake(t)
	t.Setenv("SOPS_AGE_KEY", fixture.TokenValue)

	got, err := b.Encrypt(t.Context(), fixture.SecretsFile, []byte(fixture.SecretValue), fixture.AgeKey)

	recorded, _ := os.ReadFile(log)
	want := "encrypt --age " + fixture.AgeKey + " --filename-override example.yaml\n"
	// Require the arguments without any SOPS setting, and the document passed through
	if err != nil || string(recorded) != want || string(got) != fixture.SecretValue {
		t.Errorf("Encrypt() = %q, %v, recorded %q, want %q", got, err, recorded, want)
	}
}

// Setting a key passes the value on stdin as JSON and the key file as the sole SOPS setting.
func TestBinarySetReadsTheValueOnStdin(t *testing.T) {
	b, log := fake(t)
	keyFile := filepath.Join(t.TempDir(), fixture.AgeKey)

	_, err := b.Set(t.Context(), fixture.SecretsFile, []byte(fixture.Message), keyFile, fixture.Secret, fixture.SecretValue)

	recorded, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(recorded)), "\n")
	// Require the arguments with the key's path and the key file alone
	if err != nil || len(lines) != 2 || !strings.HasSuffix(lines[0], `example.yaml ["`+fixture.Secret+`"]`) || lines[1] != "SOPS_AGE_KEY_FILE="+keyFile {
		t.Errorf("Set() = %v, recorded %q", err, recorded)
	}
}

// With the pinned SOPS on the machine, a value encrypted into a new file and a second one set beside it decrypt with
// the post-quantum age key.
func TestBinaryRoundTripsWithThePinnedTool(t *testing.T) {
	path, err := exec.LookPath("sops")
	// Skip a machine without SOPS, where the stand-in covers the calls
	if err != nil {
		t.Skip("sops is missing on this machine")
	}
	out, _ := exec.CommandContext(t.Context(), path, "--version", "--disable-version-check").Output()
	// Skip a SOPS other than the pinned release
	if f := strings.Fields(string(out)); len(f) < 2 || f[1] != sops.Version() {
		t.Skipf("sops on this machine says %q, want %s", strings.TrimSpace(string(out)), sops.Version())
	}
	b := sops.Binary{Path: path}
	dir := t.TempDir()
	k, _ := agekey.Create(dir, fixture.AgeKey)
	keyFile := agekey.Path(dir, fixture.AgeKey)
	doc, err := sops.Put(t.Context(), b, fixture.SecretsFile, nil, keyFile, k.Recipient, fixture.Secret, fixture.SecretValue)
	// Stop when the first value stays unencrypted
	if err != nil {
		t.Fatalf("Put() new = %v", err)
	}
	doc, err = sops.Put(t.Context(), b, fixture.SecretsFile, doc, keyFile, k.Recipient, fixture.OtherSecret, fixture.TokenValue)
	// Stop when the second value stays unset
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
