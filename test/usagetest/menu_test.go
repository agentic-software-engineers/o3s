package usagetest

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// A row whose label stands alone in its list is found by the label, its live columns reading on as the home moves.
func TestARowWithItsOwnLabelIsFoundAsItsColumnsMove(t *testing.T) {
	options := []menu.Option{
		{Value: "refused.example", Columns: []menu.Cell{{Value: "3"}, {Value: "2h ago"}}},
		{Value: "other.example", Columns: []menu.Cell{{Value: "1"}, {Value: "1d ago"}}},
	}
	screen := "      NAME              ATTEMPTS   LAST SEEN\n❯ [ ] refused.example   14         just now\n  [ ] other.example     1          1d ago"

	// Require the row under its live columns
	if !row(options, options[0]).MatchString(screen) {
		t.Errorf("row(%q) matches not on:\n%s", options[0].Value, screen)
	}
}

// A row whose label repeats in its list is told apart from the others by its columns.
func TestARowWithARepeatedLabelIsToldApartByItsColumns(t *testing.T) {
	options := []menu.Option{
		{Value: "a", Label: "TOKEN", Columns: []menu.Cell{{Value: "one.example"}}},
		{Value: "b", Label: "TOKEN", Columns: []menu.Cell{{Value: "two.example"}}},
	}
	screen := "  TOKEN   one.example\n❯ TOKEN   two.example"

	// Leave the row the pointer stays off unmatched
	if row(options, options[0]).MatchString(screen) {
		t.Errorf("row(%q) matches the other row on:\n%s", options[0].Value, screen)
	}
	// Require the row under the pointer
	if !row(options, options[1]).MatchString(screen) {
		t.Errorf("row(%q) matches not on:\n%s", options[1].Value, screen)
	}
}

// A label that begins another label is told apart by its columns, so the longer row never stands in for it.
func TestARowWhoseLabelBeginsAnotherIsToldApartByItsColumns(t *testing.T) {
	options := []menu.Option{
		{Value: "a", Label: "my key", Columns: []menu.Cell{{Value: "1d"}}},
		{Value: "b", Label: "my key two", Columns: []menu.Cell{{Value: "2d"}}},
	}
	screen := "❯ my key two   2d\n  my key       1d"

	// Leave the row the pointer stays off unmatched
	if row(options, options[0]).MatchString(screen) {
		t.Errorf("row(%q) matches the other row on:\n%s", options[0].Label, screen)
	}
}
