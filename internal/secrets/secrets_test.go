package secrets_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// header is the comment block a secrets file opens with.
const header = "# NAME\n#        secrets.env — real API tokens for the egress proxy\n"

// aSecretsFile hands a test a secrets file holding the given content, and its path.
func aSecretsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "o3s", secrets.File)
	// Stop when the file stays unwritten
	if err := secrets.WriteFile(path, []byte(content)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return path
}

// load reads a secrets file, stopping the test when it fails.
func load(t *testing.T, path string) secrets.Store {
	t.Helper()
	s, err := secrets.Load(path)
	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("Load(%q) = %v", path, err)
	}
	return s
}

// Reading follows the proxy, the last set value winning. A value with a line break counts as missing.
func TestValueReadsLikeTheProxy(t *testing.T) {
	path := aSecretsFile(t, header+fmt.Sprintf("\n%[1]s = \"first\"\n%[1]s='second'\n%[1]s=\nBROKEN=a\rb\n", fixture.Secret))
	s := load(t, path)

	got, ok := s.Value(fixture.Secret)
	broken, brokenOK := s.Value("BROKEN")

	// Require the last value that holds anything
	if !ok || got != "second" {
		t.Errorf("Value(%s) = %q, %v, want %q, true", fixture.Secret, got, ok, "second")
	}
	// Require a value with a line break to count as empty
	if brokenOK || broken != "" {
		t.Errorf("Value(BROKEN) = %q, %v, want none", broken, brokenOK)
	}
}

// Setting a name fills a line that holds it with an empty value, and keeps every other line as it was.
func TestSetFillsALineWithoutAValue(t *testing.T) {
	path := aSecretsFile(t, header+fixture.Secret+"=\n")
	s := load(t, path)

	replaced, err := s.Set(fixture.Secret, fixture.SecretValue)

	// Stop when the value is turned away
	if err != nil {
		t.Fatalf("Set(%s) = %v", fixture.Secret, err)
	}
	// Require a valueless line to count as a fresh entry
	if replaced {
		t.Errorf("Set(%s) replaced = true, want false for a line without a value", fixture.Secret)
	}
	// Require the line filled and the header kept
	if diff := cmp.Diff(header+fixture.Secret+"="+fixture.SecretValue+"\n", s.String()); diff != "" {
		t.Errorf("Set(%s) file (-want +got):\n%s", fixture.Secret, diff)
	}
}

// Setting a name that holds a value replaces it, drops later lines that could shadow it, and says so.
func TestSetReplacesAValueAndItsShadows(t *testing.T) {
	path := aSecretsFile(t, header+fmt.Sprintf("%[1]s=old\n%[1]s=older\n", fixture.Secret))
	s := load(t, path)

	replaced, err := s.Set(fixture.Secret, "new")

	// Stop when the value is turned away
	if err != nil {
		t.Fatalf("Set(%s) = %v", fixture.Secret, err)
	}
	// Require the rotation reported
	if !replaced {
		t.Errorf("Set(%s) replaced = false, want true", fixture.Secret)
	}
	// Require one line holding the new value
	if diff := cmp.Diff(header+fixture.Secret+"=new\n", s.String()); diff != "" {
		t.Errorf("Set(%s) file (-want +got):\n%s", fixture.Secret, diff)
	}
}

// Setting a name the file lacks appends it.
func TestSetAppendsANewName(t *testing.T) {
	path := aSecretsFile(t, header)
	s := load(t, path)

	_, err := s.Set(fixture.Secret, fixture.SecretValue)

	// Stop when the value is turned away
	if err != nil {
		t.Fatalf("Set(%s) = %v", fixture.Secret, err)
	}
	// Require the name after the header
	if diff := cmp.Diff(header+fixture.Secret+"="+fixture.SecretValue+"\n", s.String()); diff != "" {
		t.Errorf("Set(%s) file (-want +got):\n%s", fixture.Secret, diff)
	}
}

// Setting a value that spans lines, such as a certificate with its key, writes it on one double-quoted line with its
// breaks, backslashes and quotes escaped, and reads it back whole with Windows line ends made plain.
func TestSetKeepsAValueThatSpansLinesOnOneLine(t *testing.T) {
	path := aSecretsFile(t, header)
	s := load(t, path)

	_, err := s.Set(fixture.Secret, "a\r\nb\\c\"d\n")

	// Stop when the value is turned away
	if err != nil {
		t.Fatalf("Set(%s) = %v", fixture.Secret, err)
	}
	// Require one escaped line
	if diff := cmp.Diff(header+fixture.Secret+`="a\nb\\c\"d"`+"\n", s.String()); diff != "" {
		t.Errorf("Set(%s) file (-want +got):\n%s", fixture.Secret, diff)
	}
	// Stop when the file stays unwritten
	if err := s.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, ok := load(t, path).Value(fixture.Secret)
	// Require the value back as it was given, trimmed and with plain line ends
	if !ok || got != "a\nb\\c\"d" {
		t.Errorf("Value(%s) = %q, %v, want %q, true", fixture.Secret, got, ok, "a\nb\\c\"d")
	}
}

// A double-quoted value reads its escapes, an unknown escape stays as written, and a single-quoted value stays as written.
func TestValueReadsQuotesLikeADotenvFile(t *testing.T) {
	path := aSecretsFile(t, header+fmt.Sprintf("%s=\"a\\nb\\qc\"\n%s='a\\nb'\n", fixture.Secret, fixture.OtherSecret))
	s := load(t, path)

	double, _ := s.Value(fixture.Secret)
	single, _ := s.Value(fixture.OtherSecret)

	// Require the line break read and the unknown escape kept
	if double != "a\nb\\qc" {
		t.Errorf("Value(%s) = %q, want %q", fixture.Secret, double, "a\nb\\qc")
	}
	// Require the single-quoted value as written
	if single != `a\nb` {
		t.Errorf("Value(%s) = %q, want %q", fixture.OtherSecret, single, `a\nb`)
	}
}

// Setting a value that reads as quoted keeps its quotes, so it reads back as it was given.
func TestSetKeepsTheQuotesOfAValue(t *testing.T) {
	// Check every value that starts and ends with a quote
	for _, value := range []string{`"a"`, `'a'`} {
		t.Run(value, func(t *testing.T) {
			path := aSecretsFile(t, header)
			s := load(t, path)

			_, err := s.Set(fixture.Secret, value)

			// Stop when the value is turned away
			if err != nil {
				t.Fatalf("Set(%s) = %v", fixture.Secret, err)
			}
			// Stop when the file stays unwritten
			if err := s.Save(path); err != nil {
				t.Fatalf("Save: %v", err)
			}
			// Require the value back with its quotes
			if got, _ := load(t, path).Value(fixture.Secret); got != value {
				t.Errorf("Value(%s) = %q, want %q", fixture.Secret, got, value)
			}
		})
	}
}

// Setting a value the proxy would refuse, or a name outside the rules, is turned away.
func TestSetTurnsAwayWhatTheProxyRefuses(t *testing.T) {
	tests := []struct {
		name, secret, value string
	}{
		{name: "empty value", secret: fixture.Secret, value: "  "},
		{name: "carriage return", secret: fixture.Secret, value: "a\rb"},
		{name: "lowercase name", secret: strings.ToLower(fixture.Secret), value: fixture.SecretValue},
	}
	// Check every case against its own empty file
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := load(t, aSecretsFile(t, header))

			_, err := s.Set(tt.secret, tt.value)

			// Require the rule named
			if !errors.Is(err, secrets.ErrInvalid) {
				t.Errorf("Set(%q, %q) = %v, want ErrInvalid", tt.secret, tt.value, err)
			}
		})
	}
}

// Removing a name drops every line of it and keeps the rest.
func TestRemoveDropsEveryLineOfAName(t *testing.T) {
	path := aSecretsFile(t, header+fmt.Sprintf("%[1]s=a\n%[2]s=b\n%[1]s=\n", fixture.Secret, fixture.OtherSecret))
	s := load(t, path)

	ok := s.Remove(fixture.Secret)

	// Require the name gone and the rest kept
	if diff := cmp.Diff(header+fixture.OtherSecret+"=b\n", s.String()); !ok || diff != "" {
		t.Errorf("Remove(%s) = %v, file (-want +got):\n%s", fixture.Secret, ok, diff)
	}
}

// Names lists every name the file holds, valued or empty, in order.
func TestNamesListsEveryName(t *testing.T) {
	s := load(t, aSecretsFile(t, header+fmt.Sprintf("%s=b\n%s=\n", fixture.OtherSecret, fixture.Secret)))

	got := s.Names()

	// Require both names, sorted
	if diff := cmp.Diff([]string{fixture.Secret, fixture.OtherSecret}, got); diff != "" {
		t.Errorf("Names() (-want +got):\n%s", diff)
	}
}

// Filled lists the names that hold a value, sorted, and leaves out the names whose value is empty.
func TestFilledListsTheNamesThatHoldAValue(t *testing.T) {
	s := load(t, aSecretsFile(t, header+fmt.Sprintf("%s=b\n%s=\n%s=a\n", fixture.OtherSecret, fixture.NewSecret, fixture.Secret)))

	got := s.Filled()

	// Require the names that hold a value, sorted
	if diff := cmp.Diff([]string{fixture.Secret, fixture.OtherSecret}, got); diff != "" {
		t.Errorf("Filled() (-want +got):\n%s", diff)
	}
}

// The list beside a home's allowlist pairs every bound secret that holds a value with its own marker, one per line,
// and holds none of the values.
func TestWriteFilledPairsEachSecretWithItsOwnMarker(t *testing.T) {
	s := load(t, aSecretsFile(t, header+fmt.Sprintf("%s=%s\n%s=%s\n%s=\n", fixture.Secret, fixture.SecretValue, fixture.OtherSecret, fixture.SecretValue, fixture.NewSecret)))
	home := t.TempDir()

	err := secrets.WriteFilled(home, s, []string{fixture.Secret, fixture.OtherSecret, fixture.NewSecret}, fixture.MarkerKey)

	data, _ := os.ReadFile(filepath.Join(home, secrets.FilledFile))
	want := fixture.Secret + "=" + fixture.SecretMarker + "\n" + fixture.OtherSecret + "=" + fixture.OtherSecretMarker + "\n"
	// Require each name that holds a value beside its own marker, without its value
	if err != nil || string(data) != want {
		t.Errorf("WriteFilled = %v, file %q, want %q", err, data, want)
	}
}

// A secret that holds a value stays off the list where the home binds it nowhere, so the cage learns nothing of the
// secrets other homes use.
func TestWriteFilledLeavesOutTheSecretsTheHomeLeavesUnbound(t *testing.T) {
	s := load(t, aSecretsFile(t, header+fmt.Sprintf("%s=%s\n%s=%s\n", fixture.Secret, fixture.SecretValue, fixture.OtherSecret, fixture.SecretValue)))
	home := t.TempDir()

	err := secrets.WriteFilled(home, s, []string{fixture.Secret}, fixture.MarkerKey)

	data, _ := os.ReadFile(filepath.Join(home, secrets.FilledFile))
	// Require the bound name alone
	if want := fixture.Secret + "=" + fixture.SecretMarker + "\n"; err != nil || string(data) != want {
		t.Errorf("WriteFilled = %v, file %q, want %q", err, data, want)
	}
}

// The list reads back as each secret's marker by its name, a line outside the list's form left out.
func TestReadFilledHandsBackEachSecretsMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), secrets.FilledFile)
	// Stop when the list stays unwritten
	if err := os.WriteFile(path, []byte(fixture.Secret+"="+fixture.SecretMarker+"\n"+fixture.NewSecret+"\n"+fixture.OtherSecret+"="+fixture.OtherSecretMarker+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	got, err := secrets.ReadFilled(path)

	// Require each marker by its secret's name
	if diff := cmp.Diff(map[string]string{fixture.Secret: fixture.SecretMarker, fixture.OtherSecret: fixture.OtherSecretMarker}, got); err != nil || diff != "" {
		t.Errorf("ReadFilled = %v (-want +got):\n%s", err, diff)
	}
}

// A store without a value leaves the list empty, so the cage exposes no marker.
func TestWriteFilledEmptiesTheListOnceNoSecretHoldsAValue(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, secrets.FilledFile)
	// Stop when the earlier list stays unwritten
	if err := os.WriteFile(path, []byte(fixture.Secret+"="+fixture.SecretMarker+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := secrets.WriteFilled(home, secrets.Store{}, []string{fixture.Secret}, fixture.MarkerKey)

	data, readErr := os.ReadFile(path)
	// Require an empty list in place
	if err != nil || readErr != nil || len(data) != 0 {
		t.Errorf("WriteFilled = %v, file %q, %v, want an empty file", err, data, readErr)
	}
}

// Seeding starts a missing secrets file from the data given, and keeps a file the user holds as it is.
func TestSeedStartsAMissingFileAndKeepsAHeldOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "o3s", secrets.File)
	held := aSecretsFile(t, fixture.Secret+"="+fixture.SecretValue+"\n")

	seeded, err := secrets.Seed(path, []byte(header))
	kept, keptErr := secrets.Seed(held, []byte(header))

	// Require the missing file seeded and the held one kept
	if !seeded || err != nil || kept || keptErr != nil {
		t.Errorf("Seed() = %v, %v and on a held file %v, %v, want true then false", seeded, err, kept, keptErr)
	}
	// Require the seeded file to hold the data given
	if got := load(t, path).String(); got != header {
		t.Errorf("seeded file = %q, want %q", got, header)
	}
	got, _ := load(t, held).Value(fixture.Secret)
	// Require the held file to keep its value
	if got != fixture.SecretValue {
		t.Errorf("Value(%s) after Seed = %q, want %q", fixture.Secret, got, fixture.SecretValue)
	}
}
