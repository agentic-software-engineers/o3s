package menu

import (
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// JobHeader labels a job's row, piped and in the job view.
var JobHeader = []string{"NAME", "FROM", "FEATURES", "HOSTS", "RETURNS"}

// JobRow is how a job shows in a row, piped or in the job view: the ref it runs from, its features, the hosts it
// reaches and what it hands back.
func JobRow(j config.Job) []Cell {
	return []Cell{
		{Value: j.From},
		{Value: words.Or(strings.Join(j.Features, ", "), none)},
		{Value: words.Or(strings.Join(jobHostNames(j), ", "), none)},
		{Value: words.Or(strings.Join(j.Returns, ", "), none)},
	}
}

// jobHostNames lists the names of the hosts a job reaches, in the order its policy names them.
func jobHostNames(j config.Job) []string {
	names := make([]string, len(j.Hosts))
	// Take every host's name
	for i, h := range j.Hosts {
		names[i] = h.Name
	}
	return names
}
