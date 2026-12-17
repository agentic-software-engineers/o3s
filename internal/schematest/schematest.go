// Package schematest checks the examples a JSON schema shows beside its patterns, which the docs print as they stand,
// and keeps its descriptions abstract, the concrete values living in the examples alone.
package schematest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// Examples names every way the schema's examples fall short: a pattern without an example, an example that misses
// its pattern or meets the pattern it stays apart from, and an example the fixture set holds nowhere. A pattern a
// value stays apart from holds examples of the values it refuses, each meeting it and taken by the value's own
// pattern. A description that names a concrete value, an address, a range, a size or a path, falls short as well.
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
		faults = append(faults, refusals(path, node)...)
		faults = append(faults, prose(path, node)...)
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
	var faults []string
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
		if !known[s] {
			faults = append(faults, fmt.Sprintf("%s: example %q is a value the fixture set holds nowhere", path, s))
		}
	}
	return faults
}

// refusals names the faults of an object's pattern to stay apart from: a refused example the value's own patterns
// refuse already, and an example of the value's own that the refusal meets.
func refusals(path string, node map[string]any) []string {
	not, ok := node["not"].(map[string]any)
	p, hasPattern := not["pattern"].(string)
	// Look only at objects that stay apart from a pattern
	if !ok || !hasPattern {
		return nil
	}
	avoid, err := regexp.Compile(p)
	// Leave a pattern Go reads apart from the schema to the check of the refusal itself
	if err != nil {
		return nil
	}
	own := []map[string]any{node}
	// Read the value's patterns from its branches where it names some
	if branches, ok := node["anyOf"].([]any); ok {
		own = nil
		for _, b := range branches {
			if m, ok := b.(map[string]any); ok {
				own = append(own, m)
			}
		}
	}
	var takes []*regexp.Regexp
	var faults []string
	// Gather the value's own patterns and hold their examples apart from the refusal
	for _, o := range own {
		pattern, ok := o["pattern"].(string)
		re, err := regexp.Compile(pattern)
		// Pass over a branch without a pattern Go reads
		if !ok || err != nil {
			continue
		}
		takes = append(takes, re)
		examples, _ := o["examples"].([]any)
		for _, e := range examples {
			if s, ok := e.(string); ok && avoid.MatchString(s) {
				faults = append(faults, fmt.Sprintf("%s: example %q meets pattern %s it stays apart from", path, s, avoid))
			}
		}
	}
	refused, _ := not["examples"].([]any)
	// Ask of every refused example that the value's own patterns take it, so it shows what the refusal adds
	for _, e := range refused {
		s, ok := e.(string)
		if ok && len(takes) > 0 && !slices.ContainsFunc(takes, func(re *regexp.Regexp) bool { return re.MatchString(s) }) {
			faults = append(faults, fmt.Sprintf("%s: refused example %q is one the pattern refuses already", path, s))
		}
	}
	return faults
}

// concrete matches a concrete value in prose: an IPv4 address or range, an IPv6 address, a size with its unit, or a
// path of at least two segments.
var concrete = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}(/\d{1,2})?\b|[0-9a-f]*::[0-9a-f]|\b\d+ ?[KMGT]i?B\b|(^|[\s(])~?/[\w.$-]+|\b[\w.$-]+/[\w.$-]+/`)

// prose names a description that holds a concrete value, which belongs in the examples beside a pattern.
func prose(path string, node map[string]any) []string {
	d, _ := node["description"].(string)
	// Name the first concrete value a description holds
	if v := concrete.FindString(d); v != "" {
		return []string{fmt.Sprintf("%s: description names a concrete value, %q, which belongs in an example", path, strings.TrimSpace(v))}
	}
	return nil
}
