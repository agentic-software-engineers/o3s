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

// places is a home choice where the VM home misses one need and the process home meets all of its own.
var places = menu.Question{Key: "where", Kind: menu.Checklist, Title: "Where does the home run?", Default: []string{"vm"}, Options: []menu.Option{
	{Value: "vm", Label: "VM home", Badge: "recommended", Detail: "Runs on a kernel of its own.", Needs: []need.Need{
		{Name: "/dev/kvm", Says: "fix: join the kvm group", Err: errMissing},
	}},
	{Value: "process", Label: "Process home", Detail: "Runs on this machine's kernel.", Needs: []need.Need{
		{Name: "Docker Engine", Met: true, Says: "Docker Engine 29.9.3"},
		{Name: "Compose", Met: true, Says: "Compose 5.8.1"},
	}},
}}

// A checklist unfolds the needs of the option the cursor rests on, and of the option whose need it rests on, and the
// line below the list follows the cursor.
func TestChecklistUnfoldsTheFocusedOptionsNeeds(t *testing.T) {
	tests := []struct {
		name  string
		downs int
		want  string
	}{
		{"on the recommended option", 0, "" +
			"Where does the home run?\n" +
			"❯ VM home   recommended \n" +
			"    ● /dev/kvm\n" +
			"  Process home\n" +
			"\n" +
			"  Runs on a kernel of its own."},
		{"on a missing need", 1, "" +
			"Where does the home run?\n" +
			"  VM home   recommended \n" +
			"❯   ● /dev/kvm\n" +
			"  Process home\n" +
			"\n" +
			"  fix: join the kvm group"},
		{"on the next option", 2, "" +
			"Where does the home run?\n" +
			"  VM home   recommended \n" +
			"❯ Process home\n" +
			"    ● Docker Engine\n" +
			"    ● Compose\n" +
			"\n" +
			"  Runs on this machine's kernel."},
		{"on a met need", 3, "" +
			"Where does the home run?\n" +
			"  VM home   recommended \n" +
			"  Process home\n" +
			"❯   ● Docker Engine\n" +
			"    ● Compose\n" +
			"\n" +
			"  Docker Engine 29.9.3"},
		{"past the last row", 9, "" +
			"Where does the home run?\n" +
			"  VM home   recommended \n" +
			"  Process home\n" +
			"    ● Docker Engine\n" +
			"❯   ● Compose\n" +
			"\n" +
			"  Compose 5.8.1"},
	}
	// Move the cursor down as far as each case asks
	for _, tt := range tests {
		f := field(newChecklist(places))
		// Press down as often as the case asks
		for range tt.downs {
			f, _ = press(f, down)
		}

		got := stripped(f.View(usualWidth, paneLines))

		// Require the rows and the line below them
		if diff := cmp.Diff(tt.want, got); diff != "" {
			t.Errorf("%s: view differs (-want +got):\n%s", tt.name, diff)
		}
	}
}

// Enter takes an option whose needs the machine meets, and leads from one that misses a need to that need.
func TestChecklistTakesAnOptionWhoseNeedsAreMet(t *testing.T) {
	f, missed := press(newChecklist(places), enter)
	// Require the cursor on the missing need, the option left untaken
	if missed.outcome == answered || !strings.Contains(stripped(f.View(usualWidth, paneLines)), "❯   ● /dev/kvm") {
		t.Errorf("enter on the VM home = %v, view:\n%s", missed.outcome, stripped(f.View(usualWidth, paneLines)))
	}

	_, taken := press(newChecklist(places), down, down, enter)
	// Require the process home taken
	if taken.outcome != answered || !cmp.Equal(taken.values, []string{"process"}) {
		t.Errorf("enter on the process home = %v %v, want answered process", taken.outcome, taken.values)
	}

	_, fromNeed := press(newChecklist(places), down, down, down, enter)
	// Require a met need to take its option
	if fromNeed.outcome != answered || !cmp.Equal(fromNeed.values, []string{"process"}) {
		t.Errorf("enter on a process need = %v %v, want answered process", fromNeed.outcome, fromNeed.values)
	}

	_, stepped := press(newChecklist(places), esc)
	// Require Esc to step back
	if stepped.outcome != back {
		t.Errorf("esc = %v, want back", stepped.outcome)
	}
}
