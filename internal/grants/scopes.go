package grants

import "github.com/agentic-software-engineers/o3s/internal/rights"

// Held is what a sign-in's newest grant holds: the scopes its token endpoint named, where it named them.
type Held struct {
	Scopes []string
	// Named marks scopes the answer named, the scopes of an answer that names none staying unknown.
	Named bool
}

// Newest reads the grants file and hands back what each signed-in sign-in's newest grant holds, by sign-in. A sign-in
// whose newest grant ended is left out, as it signs in again.
func Newest(path string) (map[string]Held, error) {
	s, err := read(path)
	// Hand back a file that fails to read
	if err != nil {
		return nil, err
	}
	out := map[string]Held{}
	seen := map[string]bool{}
	// Read each sign-in's newest grant, which comes first
	for _, g := range s.Grants {
		// Pass over every older grant of a sign-in
		if seen[g.Name] {
			continue
		}
		seen[g.Name] = true
		// Name what a grant that holds holds
		if !g.Ended {
			out[g.Name] = Held{Scopes: g.Scopes, Named: g.ScopesNamed}
		}
	}
	return out, nil
}

// scopes reads the rights an answer names, as the host reads every token endpoint's answer, and reports whether it
// names any.
func (a Answer) scopes() ([]string, bool) {
	r, named := rights.FromAnswer(a.Body)
	return r.Rights, named
}
