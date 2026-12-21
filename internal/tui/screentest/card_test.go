package screentest

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// A card holds the screen with its styles, each line without its padding and the empty lines below left out.
func TestACardHoldsTheScreenAsShown(t *testing.T) {
	got := Card(20, 4, Frame("\x1b[1mo3s\x1b[m\nab"))

	// Require the styled lines alone
	if want := "\x1b[1mo3s\x1b[m\nab"; got != want {
		t.Errorf("Card() = %q, want %q", got, want)
	}
}

// A machine home's screen belongs to the native build, which alone shows it.
func TestTheNativeBuildOwnsAMachineScreen(t *testing.T) {
	// Require the native build for a machine screen and Main for any other
	if Owner(menu.Machine) != Native || Owner("") != Main {
		t.Errorf("Owner(machine) = %s, Owner() = %s, want %s and %s", Owner(menu.Machine), Owner(""), Native, Main)
	}
}

// A runner's cards replace the ones it owns and keep every other runner's.
func TestARunnerKeepsTheOtherRunnersCards(t *testing.T) {
	file := []byte(`{"mine": "old", "theirs": "kept", "gone": "old"}`)

	got, err := Merge(file, map[string]string{"mine": "new"}, func(id string) bool { return id != "theirs" })

	// Require the runner's cards new and the other runner's kept
	if want := "{\n  \"mine\": \"new\",\n  \"theirs\": \"kept\"\n}\n"; err != nil || string(got) != want {
		t.Errorf("Merge() = %q, %v, want %q", got, err, want)
	}
}
