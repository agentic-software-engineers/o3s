// Package schematest checks the examples a JSON schema shows beside its patterns, which the docs print as they stand.
package schematest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// Examples names every way the schema's examples fall short: a pattern without an example, an example that misses
// its pattern or meets the pattern it stays apart from, and an example the fixture set holds nowhere. A pattern a
// value stays apart from holds examples of the values it refuses, each meeting it.
func Examples(schema []byte) ([]string, error) {
	var doc any
	// Stop at a schema that holds invalid JSON
	if err := json.Unmarshal(schema, &doc); err != nil {
		return nil, err
	}
	known := map[string]bool{}
	// Collect every value the fixture set holds
	for _, v := range fixture.Env() {
		known[v] = true
	}
	var faults []string
	walk(doc, "", func(path string, node map[string]any) {
		faults = append(faults, check(path, node, known)...)
	})
	return faults, nil
}

// walk visits every object in the document, each under its JSON pointer, in a steady order.
func walk(doc any, path string, visit func(string, map[string]any)) {
	switch v := doc.(type) {
	case map[string]any:
		visit(path, v)
		keys := make([]string, 0, len(v))
		// Gather the keys to visit them sorted
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		// Descend into every value
		for _, k := range keys {
			walk(v[k], path+"/"+k, visit)
		}
	case []any:
		// Descend into every item
		for i, item := range v {
			walk(item, fmt.Sprintf("%s/%d", path, i), visit)
		}
	}
}

// check names the faults of one object's examples, for an object that holds a pattern.
func check(path string, node map[string]any, known map[string]bool) []string {
	pattern, ok := node["pattern"].(string)
	// Look only at objects that hold a pattern
	if !ok {
		return nil
	}
	examples, _ := node["examples"].([]any)
	// Ask for at least one example beside every pattern
	if len(examples) == 0 {
		return []string{fmt.Sprintf("%s: pattern %s has no example", path, pattern)}
	}
	match, err := regexp.Compile(pattern)
	// Name a pattern Go reads apart from the schema
	if err != nil {
		return []string{fmt.Sprintf("%s: pattern %s: %v", path, pattern, err)}
	}
	var avoid *regexp.Regexp
	var faults []string
	// Read the pattern the value stays apart from, where the object names one
	if not, ok := node["not"].(map[string]any); ok {
		if p, ok := not["pattern"].(string); ok {
			avoid, err = regexp.Compile(p)
			// Name a pattern Go reads apart from the schema
			if err != nil {
				return []string{fmt.Sprintf("%s/not: pattern %s: %v", path, p, err)}
			}
		}
		refused, _ := not["examples"].([]any)
		// Ask of every refused example that the value's own pattern takes it, so it shows what the refusal adds
		for _, e := range refused {
			if s, ok := e.(string); ok && !match.MatchString(s) {
				faults = append(faults, fmt.Sprintf("%s: refused example %q is one the pattern refuses already", path, s))
			}
		}
	}
	// Hold every example to its patterns and to the fixture set
	for _, e := range examples {
		s, ok := e.(string)
		// Name an example of another type, which the docs print as text alone
		if !ok {
			faults = append(faults, fmt.Sprintf("%s: example %v names a value other than a string", path, e))
			continue
		}
		if !match.MatchString(s) {
			faults = append(faults, fmt.Sprintf("%s: example %q misses pattern %s", path, s, pattern))
		}
		if avoid != nil && avoid.MatchString(s) {
			faults = append(faults, fmt.Sprintf("%s: example %q meets pattern %s it stays apart from", path, s, avoid))
		}
		if !known[s] {
			faults = append(faults, fmt.Sprintf("%s: example %q is a value the fixture set holds nowhere", path, s))
		}
	}
	return faults
}
