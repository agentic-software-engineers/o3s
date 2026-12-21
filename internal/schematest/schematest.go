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
// value stays apart from, in a not that keeps to validation alone, comes with x-refused-examples beside it, each
// meeting it and taken by the value's own pattern. A description that names a concrete value, an address, a range, a size or a path, falls short as well.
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
		faults = append(faults, refusals(path, node, known)...)
		faults = append(faults, prose(path, node)...)
	})
	return faults, nil
}

// walk visits every object in the document, each under its JSON pointer, in a steady order.
func walk(doc any, path string, visit func(string, map[string]any)) {
	// Visit an object and its children, or every item of a list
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
	// Look only at objects that hold a pattern, a pattern to stay apart from keeping to validation alone
	if !ok {
		return nil
	}
	examples, _ := node["examples"].([]any)
	// Turn away examples inside a not, whose annotations JSON Schema drops, and leave its refused examples to the object
	// around it
	if strings.HasSuffix(path, "/not") {
		// Name examples placed inside the not
		if len(examples) > 0 {
			return []string{fmt.Sprintf("%s: examples inside a not, whose annotations JSON Schema drops, belong in %s beside it", path, refusedKey)}
		}
		return nil
	}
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
		// Name an example that misses its pattern
		if !match.MatchString(s) {
			faults = append(faults, fmt.Sprintf("%s: example %q misses pattern %s", path, s, pattern))
		}
		// Name an example the fixture set holds nowhere
		if !known[s] {
			faults = append(faults, fmt.Sprintf("%s: example %q is a value the fixture set holds nowhere", path, s))
		}
	}
	return faults
}

// refusedKey names the values a pattern to stay apart from refuses, beside the not, which keeps to validation alone.
const refusedKey = "x-refused-examples"

// refusals names the faults of an object's pattern to stay apart from: a pattern without refused examples, a refused
// example the pattern misses, one the value's own patterns refuse already or the fixture set holds nowhere, and an
// example of the value's own that the pattern meets.
func refusals(path string, node map[string]any, known map[string]bool) []string {
	not, _ := node["not"].(map[string]any)
	p, ok := not["pattern"].(string)
	// Look only at objects that stay apart from a pattern
	if !ok {
		return nil
	}
	avoid, err := regexp.Compile(p)
	// Name a pattern Go reads apart from the schema
	if err != nil {
		return []string{fmt.Sprintf("%s/not: pattern %s: %v", path, p, err)}
	}
	refused, _ := node[refusedKey].([]any)
	// Ask for at least one refused example beside every pattern to stay apart from
	if len(refused) == 0 {
		return []string{fmt.Sprintf("%s: pattern %s it stays apart from has no refused example", path, p)}
	}
	own := []map[string]any{node}
	// Read the value's patterns from its branches where it names some
	if branches, ok := node["anyOf"].([]any); ok {
		own = nil
		// Take every branch
		for _, b := range branches {
			// Keep a branch that is an object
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
		// Hold every example of the branch apart from the refusal
		for _, e := range examples {
			// Name a string example the refusal meets
			if s, ok := e.(string); ok && avoid.MatchString(s) {
				faults = append(faults, fmt.Sprintf("%s: example %q meets pattern %s it stays apart from", path, s, avoid))
			}
		}
	}
	// Hold every refused example to the refusal, to the value's own patterns and to the fixture set
	for _, e := range refused {
		s, ok := e.(string)
		// Name a refused example of another type, which the docs print as text alone
		if !ok {
			faults = append(faults, fmt.Sprintf("%s: refused example %v names a value other than a string", path, e))
			continue
		}
		// Name a refused example the refusal misses
		if !avoid.MatchString(s) {
			faults = append(faults, fmt.Sprintf("%s: refused example %q misses pattern %s it stays apart from", path, s, avoid))
		}
		// Name a refused example the value's own patterns refuse already
		if len(takes) > 0 && !slices.ContainsFunc(takes, func(re *regexp.Regexp) bool { return re.MatchString(s) }) {
			faults = append(faults, fmt.Sprintf("%s: refused example %q is one the pattern refuses already", path, s))
		}
		// Name a refused example the fixture set holds nowhere
		if !known[s] {
			faults = append(faults, fmt.Sprintf("%s: refused example %q is a value the fixture set holds nowhere", path, s))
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
