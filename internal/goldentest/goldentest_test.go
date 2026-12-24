package goldentest

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A key's file name keeps letters, digits, dots and dashes, and stands every other sign for one a file name holds on
// every system.
func TestAFileNameHoldsOnEverySystem(t *testing.T) {
	got := File(fixture.Feature + "/Installed/<feature>/" + fixture.OtherWildcard + " now")

	// Require the path's steps apart and every other sign replaced
	if want := fixture.Feature + "~Installed~_feature_~_.example.org_now"; got != want {
		t.Errorf("File() = %q, want %q", got, want)
	}
}

// Every output stands in a golden file of its own, named by its key under the test's folder.
func TestEachOutputStandsInAFileOfItsOwn(t *testing.T) {
	t.Chdir(t.TempDir())
	update(t)

	RequireEach(t, map[string]string{fixture.Feature: fixture.Message, fixture.OtherFeature: fixture.Reply})

	got, err := os.ReadFile(filepath.Join("testdata", t.Name(), File(fixture.OtherFeature)+".golden"))
	// Require the output of the key in its own file
	if err != nil || string(got) != fixture.Reply {
		t.Errorf("golden of %s = %q, %v, want %q", fixture.OtherFeature, got, err, fixture.Reply)
	}
}

// Writing the goldens afresh removes the file of a key whose output is gone, so no stale file stays behind.
func TestUpdatingRemovesTheGoldensOfKeysThatAreGone(t *testing.T) {
	t.Chdir(t.TempDir())
	update(t)
	stale := filepath.Join("testdata", t.Name(), File(fixture.OtherFeature)+".golden")
	_ = os.MkdirAll(filepath.Dir(stale), 0o750)
	_ = os.WriteFile(stale, []byte(fixture.Reply), 0o600)

	RequireEach(t, map[string]string{fixture.Feature: fixture.Message})

	_, err := os.Stat(stale)
	// Require the file of the key that is gone removed
	if !os.IsNotExist(err) {
		t.Errorf("golden of %s stays: %v", fixture.OtherFeature, err)
	}
}

// Two keys whose files would share a name, on a system that ignores case too, fail the test, so no output takes the
// place of another.
func TestKeysThatShareAFileNameFail(t *testing.T) {
	keys := map[string]string{fixture.Feature + "<x": "", fixture.Feature + ">X": ""}

	got := clashes(keys)

	// Require the shared name reported
	if len(got) != 1 {
		t.Errorf("clashes() = %v, want one", got)
	}
}

// update writes the goldens afresh for the rest of the test.
func update(t *testing.T) {
	t.Helper()
	before := flag.Lookup("update").Value.String()
	_ = flag.Set("update", "true")
	t.Cleanup(func() { _ = flag.Set("update", before) })
}

// JSON sets every entry at the depth given on a line of its own, the keys in order, so changes to different entries
// touch different lines.
func TestJSONSetsEveryEntryOnALineOfItsOwn(t *testing.T) {
	v := map[string]map[string][]string{fixture.OtherFeature: {fixture.Host: {fixture.Message}}, fixture.Feature: {}}

	got := JSON(v, 2)

	// Require the outer keys in order, and each inner entry on one line
	if want := "{\n  \"" + fixture.OtherFeature + "\": {\n    \"" + fixture.Host + "\": [\"" + fixture.Message + "\"]\n  },\n  \"" + fixture.Feature + "\": {}\n}\n"; got != want {
		t.Errorf("JSON() =\n%s\nwant\n%s", got, want)
	}
}

// Writing a file afresh leaves it holding the content given, so the run that follows passes on it.
func TestUpdatingWritesTheFileAfresh(t *testing.T) {
	file := filepath.Join(t.TempDir(), File(fixture.Feature)+".json")
	update(t)

	RequireFile(t, file, fixture.Message)

	got, err := os.ReadFile(file)
	// Require the file to hold the content
	if err != nil || string(got) != fixture.Message {
		t.Errorf("%s = %q, %v, want %q", file, got, err, fixture.Message)
	}
}

// A file that differs names the command that writes it afresh, its package named from the module's root.
func TestTheRerunNamesThePackageAndTheTest(t *testing.T) {
	want := "go test ./internal/goldentest -run '^" + t.Name() + "$' -update"

	got := rerun(t)

	// Require the whole command line
	if got != want {
		t.Errorf("rerun() = %q, want %q", got, want)
	}
}
