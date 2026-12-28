package usagetest

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
)

// table is the setups PICT generated from testdata/setups.pict.
//
//go:embed testdata/setups.golden
var table string

// pullRequestTable is the few rows of the table a pull request runs, which together hold every value of the model.
//
//go:embed testdata/setups-pr.tsv
var pullRequestTable string

// Setup is one setup the usage suite runs o3s on.
type Setup struct {
	// Session is where the user's terminal is: "local" on the machine, or "ssh" on it over SSH.
	Session string
	// Agent is the SSH agent the session holds: "none", or "host" for one with a key of its own.
	Agent string
	// Cols and Rows are the size of the user's terminal.
	Cols, Rows int
	// Fault is what breaks halfway through, "none" for a clean run.
	Fault string
}

// Name names a setup the way a test's name and a failure name it.
func (s Setup) Name() string {
	return fmt.Sprintf("%s-%s-%dx%d-%s", s.Session, s.Agent, s.Cols, s.Rows, s.Fault)
}

// Setups are the setups of the table, in its order.
func Setups() ([]Setup, error) {
	return parse("setups.golden", table)
}

// PullRequestSetups are the setups a pull request runs, in their file's order.
func PullRequestSetups() ([]Setup, error) {
	return parse("setups-pr.tsv", pullRequestTable)
}

// parse reads the setups of a table in the columns of the model, named by its file.
func parse(file, rows string) ([]Setup, error) {
	lines := strings.Split(strings.TrimSpace(rows), "\n")
	// Turn away a table whose columns are other than the model's
	if lines[0] != "Session\tAgent\tSize\tFault" {
		return nil, fmt.Errorf("%s columns %q, want Session, Agent, Size and Fault", file, lines[0])
	}
	out := make([]Setup, 0, len(lines)-1)
	// Read every row below the columns
	for _, line := range lines[1:] {
		f := strings.Split(strings.TrimSpace(line), "\t")
		// Turn away a row of another width
		if len(f) != 4 {
			return nil, fmt.Errorf("%s row %q, want 4 columns", file, line)
		}
		c, r, ok := strings.Cut(f[2], "x")
		cols, cerr := strconv.Atoi(c)
		rows, rerr := strconv.Atoi(r)
		// Turn away a size that fails to read as columns and rows
		if !ok || cerr != nil || rerr != nil {
			return nil, fmt.Errorf("%s size %q, want COLSxROWS", file, f[2])
		}
		out = append(out, Setup{Session: f[0], Agent: f[1], Cols: cols, Rows: rows, Fault: strings.TrimPrefix(f[3], "~")})
	}
	return out, nil
}
