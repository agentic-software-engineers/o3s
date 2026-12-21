package screentest

import "testing"

// A card holds the screen with its styles, each line without its padding and the empty lines below left out.
func TestACardHoldsTheScreenAsShown(t *testing.T) {
	got := Card(20, 4, Frame("\x1b[1mo3s\x1b[m\nab"))

	// Require the styled lines alone
	if want := "\x1b[1mo3s\x1b[m\nab"; got != want {
		t.Errorf("Card() = %q, want %q", got, want)
	}
}
