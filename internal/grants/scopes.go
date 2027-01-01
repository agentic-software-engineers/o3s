package grants

import (
	"encoding/json"
	"net/url"
	"strings"
)

// scopeField is the field an answer names its access token's scope in, as RFC 6749 section 5.1 names it.
const scopeField = "scope"

// Held is what a sign-in's newest grant holds: the scopes its token endpoint's latest answer named, where it named them.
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
			scopes, named := g.Answer.scopes()
			out[g.Name] = Held{Scopes: scopes, Named: named}
		}
	}
	return out, nil
}

// scopes reads the scopes an answer names, read as JSON and as a form whatever media type it names, each split at
// spaces as RFC 6749 section 3.3 lists them and at commas as GitHub's answers do, and reports whether it names any.
func (a Answer) scopes() ([]string, bool) {
	var m map[string]any
	text, ok := "", false
	form, err := url.ParseQuery(string(a.Body))
	// Take the scope of a JSON object, or of a form otherwise
	switch {
	case json.Unmarshal(a.Body, &m) == nil:
		text, ok = m[scopeField].(string)
	case err == nil && form.Has(scopeField):
		text, ok = form.Get(scopeField), true
	}
	// Hand back no scopes where the answer names none
	if !ok {
		return nil, false
	}
	return strings.FieldsFunc(text, func(r rune) bool { return r == ' ' || r == ',' }), true
}
