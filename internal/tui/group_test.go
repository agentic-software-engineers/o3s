package tui

import (
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// jobsGroup names the group the grouped lists hold below their own rows.
const jobsGroup = "Jobs"

// grouped is a list of two features of its own and the jobs given as a group below them, each group with the labels
// of its own columns.
func grouped(jobs ...string) list {
	l := list{header: []string{"FEATURE", "TAG"}, groups: []menu.Group{{Name: jobsGroup, Header: []string{"JOB", "REF"}}}, options: []menu.Option{
		{Value: fixture.Feature, Columns: []menu.Cell{{Value: fixture.Major}}},
		{Value: fixture.OtherFeature, Columns: []menu.Cell{{Value: fixture.Major}}},
	}}
	// Take every job into the group
	for _, j := range jobs {
		l.options = append(l.options, menu.Option{Value: jobsGroup + "/" + j, Label: j, Group: jobsGroup, Columns: []menu.Cell{{Value: "main"}}})
	}
	return l
}

// A grouped list draws its own rows under the labels of their columns, then each group under its label and the
// labels of its own columns.
func TestAGroupedListLabelsEachGroupAboveItsRows(t *testing.T) {
	l := grouped(fixture.Job)

	lines := strings.Split(stripped(strings.Join(l.view(usualWidth, usualHeight), "\n")), "\n")

	// Require the own rows' labels, the rows, the group's label, its columns' labels and its row, in order
	if len(lines) != 6 || !strings.HasPrefix(lines[0], "  FEATURE") || !strings.Contains(lines[2], fixture.OtherFeature) || lines[3] != inAccent(strings.ToUpper(jobsGroup)) || !strings.HasPrefix(lines[4], "  JOB") || !strings.Contains(lines[5], fixture.Job) {
		t.Errorf("view:\n%s", strings.Join(lines, "\n"))
	}
}

// The cursor steps over a group's label and the labels of its columns straight onto the group's first row.
func TestTheCursorStepsOverAGroupsLabel(t *testing.T) {
	l := grouped(fixture.Job)
	l.cursor = 1

	l.move("down", "", false)

	// Require the group's row under the cursor
	if o, _ := l.highlighted(); o.Label != fixture.Job {
		t.Errorf("highlighted = %q, want %q", o.Shown(), fixture.Job)
	}
}

// A click on a group's label or the labels of its columns takes no row, and a click on its row takes that row.
func TestAClickOnAGroupsLabelTakesNoRow(t *testing.T) {
	l := grouped(fixture.Job)

	_, onLabel := l.rowAt(3, usualHeight)
	_, onColumns := l.rowAt(4, usualHeight)
	row, onRow := l.rowAt(5, usualHeight)

	// Require the labels to take nothing and the row to take the group's row
	if onLabel || onColumns || !onRow || row != 2 {
		t.Errorf("rowAt() = %v, %v and %d, %v, want the labels apart from the row", onLabel, onColumns, row, onRow)
	}
}

// A window that starts within a group names the group and the labels of its columns on top.
func TestAWindowWithinAGroupLabelsItOnTop(t *testing.T) {
	l := grouped(jobs("abcdefghij")...)
	l.cursor = len(l.options) - 1

	lines := strings.Split(stripped(strings.Join(l.view(usualWidth, 6), "\n")), "\n")

	// Require the group's label and its columns' labels above its last row, within the height
	if len(lines) > 6 || lines[0] != inAccent(strings.ToUpper(jobsGroup)) || !strings.HasPrefix(lines[1], "  JOB") || !strings.Contains(strings.Join(lines, "\n"), fixture.Job+"-j") {
		t.Errorf("view:\n%s", strings.Join(lines, "\n"))
	}
}

// A row the user holds moves among the tab's own rows alone, and stays above the groups.
func TestAHeldRowStaysAmongTheTabsOwnRows(t *testing.T) {
	l := grouped(fixture.Job)
	l.cursor = 1
	l.pick()

	l.shift(1)

	// Require the row where it was
	if l.cursor != 1 || l.options[1].Value != fixture.OtherFeature {
		t.Errorf("shift() moved the row to %d: %v", l.cursor, l.options)
	}
}

// jobs names as many jobs as the letters given, each after the fixture's job.
func jobs(letters string) []string {
	var out []string
	// Name a job for every letter
	for _, r := range letters {
		out = append(out, fixture.Job+"-"+string(r))
	}
	return out
}

// A list whose groups fill it past the rows that need search offers none while its own rows stay few, search finding
// the rows of its own tab.
func TestAGroupedListSearchesItsOwnRowsAlone(t *testing.T) {
	l := grouped(jobs("abcdefghij")...)

	// Require no search for two rows of its own
	if l.searchable() {
		t.Errorf("searchable() = true for %d rows of its own", len(l.own()))
	}
}

// A pick of a row that opens a place moves the view to the tab it names, the cursor on the row it names, and answers
// nothing.
func TestARowThatOpensAPlaceMovesTheViewThere(t *testing.T) {
	q := menu.Question{Key: "view", Kind: menu.View, Title: "Home", Tabs: []menu.Tab{
		{Name: "Home", Options: []menu.Option{{Value: fixture.Feature, Opens: menu.Place{Tab: jobsGroup, Row: jobsGroup + "/" + fixture.Job + "-b"}}}},
		grouped(jobs("abc")...).tab(jobsGroup),
	}}

	f, r := press(newView(q), enter)

	v, _ := f.(view)
	o, _ := v.lists[v.tab].highlighted()
	// Require the named tab and row, and no answer
	if r.outcome != 0 || r.values != nil || v.tab != 1 || o.Value != jobsGroup+"/"+fixture.Job+"-b" {
		t.Errorf("view at tab %d on %q, result %+v, want tab 1 on the named row", v.tab, o.Value, r)
	}
}

// tab is the list as a tab of the name given.
func (l list) tab(name string) menu.Tab {
	return menu.Tab{Name: name, Header: l.header, Groups: l.groups, Options: l.options}
}
