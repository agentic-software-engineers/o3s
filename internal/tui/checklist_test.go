package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/need"
)

// errMissing stands for what a step that needs a missing need hands back.
var errMissing = errors.New("missing")

// places is a home choice where the VM misses one need and the process meets all of its own.
var places = menu.Question{Key: "where", Kind: menu.Checklist, Title: "Which isolation does the home run in?", Default: []string{"vm"}, Options: []menu.Option{
	{Value: "vm", Label: "VM", Badge: "recommended", Detail: "Runs on a kernel of its own.", Needs: []need.Need{
		{Name: "/dev/kvm", Says: "fix: join the kvm group", Err: errMissing},
	}},
	{Value: "process", Label: "Process", Detail: "Runs on this machine's kernel.", Needs: []need.Need{
		{Name: "Docker Engine", Software: true, Met: true, Says: "29.9.3"},
		{Name: "Compose", Software: true, Met: true, Says: "5.8.1"},
	}},
}}

// A checklist shows every option's needs below it, each on a row of its own with its name, what the machine has and
// its state, installed for a program and ready otherwise, or its state and what to do, and the line directly under the
// option under the cursor says what it is.
func TestChecklistShowsEveryOptionsNeeds(t *testing.T) {
	tests := []struct {
		name  string
		downs int
		want  string
	}{
		{"on the recommended option", 0, "" +
			"❯ VM   recommended \n" +
			"    Runs on a kernel of its own.\n" +
			"    /dev/kvm        ✗ missing · fix: join the kvm group\n" +
			"  Process\n" +
			"    Docker Engine   29.9.3   ✓ installed\n" +
			"    Compose         5.8.1    ✓ installed"},
		{"on the next option", 1, "" +
			"  VM   recommended \n" +
			"    /dev/kvm        ✗ missing · fix: join the kvm group\n" +
			"❯ Process\n" +
			"    Runs on this machine's kernel.\n" +
			"    Docker Engine   29.9.3   ✓ installed\n" +
			"    Compose         5.8.1    ✓ installed"},
		{"past the last option", 9, "" +
			"  VM   recommended \n" +
			"    /dev/kvm        ✗ missing · fix: join the kvm group\n" +
			"❯ Process\n" +
			"    Runs on this machine's kernel.\n" +
			"    Docker Engine   29.9.3   ✓ installed\n" +
			"    Compose         5.8.1    ✓ installed"},
	}
	// Move the cursor down as far as each case asks
	for _, tt := range tests {
		f := field(newChecklist(places))
		// Press down as often as the case asks
		for range tt.downs {
			f, _ = press(f, down)
		}

		got := stripped(f.View(usualWidth, paneLines))

		// Require the rows with the line under the option the cursor rests on
		if diff := cmp.Diff(tt.want, got); diff != "" {
			t.Errorf("%s: view differs (-want +got):\n%s", tt.name, diff)
		}
	}
}

// A need's words too long for the row go on under the words, so its fix stays whole.
func TestChecklistBreaksANeedsWordsUnderThem(t *testing.T) {
	f := newChecklist(places)

	got := stripped(f.View(50, paneLines))

	// Require the fix broken under its own column
	if want := "    /dev/kvm        ✗ missing · fix: join the kvm\n" + strings.Repeat(" ", 32) + "group\n"; !strings.Contains(got, want) {
		t.Errorf("view at 50 columns lacks %q:\n%s", want, got)
	}
}

// A checklist taller than its room keeps the option under the cursor in view with all of its needs, and leaves out the
// line that says what it is where the option and its needs fill the room.
func TestChecklistKeepsTheFocusedNeedsInView(t *testing.T) {
	f, _ := press(newChecklist(places), down)

	got := stripped(f.View(usualWidth, 3))

	// Require the process with its needs alone
	if want := "❯ Process\n    Docker Engine   29.9.3   ✓ installed\n    Compose         5.8.1    ✓ installed"; got != want {
		t.Errorf("view in 3 lines = %q, want %q", got, want)
	}
}

// Enter takes an option whose needs the machine meets, and leaves an option that misses a need untaken.
func TestChecklistTakesAnOptionWhoseNeedsAreMet(t *testing.T) {
	_, missed := press(newChecklist(places), enter)
	// Require the VM left untaken
	if missed.outcome == answered {
		t.Errorf("enter on the VM = %v %v, want it untaken", missed.outcome, missed.values)
	}

	_, taken := press(newChecklist(places), down, enter)
	// Require the process taken
	if taken.outcome != answered || !cmp.Equal(taken.values, []string{"process"}) {
		t.Errorf("enter on the process = %v %v, want answered process", taken.outcome, taken.values)
	}

	_, stepped := press(newChecklist(places), esc)
	// Require Esc to step back
	if stepped.outcome != back {
		t.Errorf("esc = %v, want back", stepped.outcome)
	}
}
