package grants

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// minToken is the shortest value an answer's token field holds a token in, below which it holds none worth keeping.
const minToken = 12

// tokenEnds are the ends of the field names, in lower case without underscores, an answer hands a token back under.
var tokenEnds = []string{"token", "key", "secret"}

// lifeField is the field an answer names its access token's life in, as RFC 6749 section 5.1 names it.
const lifeField = "expires_in"

// Answer is a token endpoint's answer as it came: its media type and its body.
type Answer struct {
	Media string `json:"media"`
	Body  []byte `json:"body"`
}

// form reports whether the answer is form-encoded, every other answer reading as JSON.
func (a Answer) form() bool {
	media, _, _ := mime.ParseMediaType(a.Media)
	return media == "application/x-www-form-urlencoded"
}

// render hands back the answer with every token in a field whose name ends in token, key or secret replaced by what
// token makes of it, and its access token's life by what life makes of it where life is given.
func (a Answer) render(token func(field, value string) (string, error), life func(seconds float64) float64) ([]byte, error) {
	// Read a form pair by pair and every other answer as JSON
	if a.form() {
		return a.renderForm(token, life)
	}
	dec := json.NewDecoder(bytes.NewReader(a.Body))
	dec.UseNumber()
	var v any
	// Hand back an answer that fails to read as JSON
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("token answer that reads as no JSON: %w", err)
	}
	v, err := walk(v, "", token)
	// Hand back a token that fails to stand in
	if err != nil {
		return nil, err
	}
	// Set the life at the answer's top where it names one
	if m, ok := v.(map[string]any); ok && life != nil {
		// Read the life the answer names as a number or as text
		if seconds, ok := seconds(m[lifeField]); ok {
			m[lifeField] = json.Number(strconv.FormatFloat(life(seconds), 'f', -1, 64))
		}
	}
	return json.Marshal(v)
}

// walk hands back a JSON value with every token under a token field's name replaced, at any depth.
func walk(v any, field string, token func(field, value string) (string, error)) (any, error) {
	// Rewrite the value in its own way
	switch t := v.(type) {
	case map[string]any:
		// Rewrite every member under its own name
		for k, inner := range t {
			out, err := walk(inner, k, token)
			// Hand back a token that fails to stand in
			if err != nil {
				return nil, err
			}
			t[k] = out
		}
	case []any:
		// Rewrite every item under the name of its array
		for i, inner := range t {
			out, err := walk(inner, field, token)
			// Hand back a token that fails to stand in
			if err != nil {
				return nil, err
			}
			t[i] = out
		}
	case string:
		// Hand a token under a token field's name to the rewrite
		if tokenField(field) && len(t) >= minToken {
			return token(field, t)
		}
	}
	return v, nil
}

// renderForm hands back a form-encoded answer with every token and the life rewritten, its pairs in their order.
func (a Answer) renderForm(token func(field, value string) (string, error), life func(seconds float64) float64) ([]byte, error) {
	var out []string
	// Rewrite every pair in its place
	for pair := range strings.SplitSeq(string(a.Body), "&") {
		k, v, _ := strings.Cut(pair, "=")
		name, err := url.QueryUnescape(k)
		// Hand back a pair that fails to read
		if err != nil {
			return nil, err
		}
		value, err := url.QueryUnescape(v)
		// Hand back a pair that fails to read
		if err != nil {
			return nil, err
		}
		// Rewrite a token, and the life where it is given
		switch s, ok := seconds(value); {
		case tokenField(name) && len(value) >= minToken:
			value, err = token(name, value)
			// Hand back a token that fails to stand in
			if err != nil {
				return nil, err
			}
		case name == lifeField && ok && life != nil:
			value = strconv.FormatFloat(life(s), 'f', -1, 64)
		}
		out = append(out, url.QueryEscape(name)+"="+url.QueryEscape(value))
	}
	return []byte(strings.Join(out, "&")), nil
}

// seconds reads a life given as a JSON number or as text, and reports whether it reads as a positive number.
func seconds(v any) (float64, bool) {
	text := fmt.Sprint(v)
	// Read a JSON number by its text
	if n, ok := v.(json.Number); ok {
		text = n.String()
	}
	s, err := strconv.ParseFloat(text, 64)
	return s, err == nil && s > 0
}

// tokenField reports whether a field's name, in any case and with or without underscores, ends in token, key or
// secret.
func tokenField(name string) bool {
	n := normal(name)
	return slices.ContainsFunc(tokenEnds, func(end string) bool { return strings.HasSuffix(n, end) })
}

// normal is a field's name in lower case without underscores.
func normal(name string) string {
	return strings.ReplaceAll(strings.ToLower(name), "_", "")
}

// kindOf names the kind of token a field holds: the access, refresh or ID token, or a key under the field's name.
func kindOf(field string) string {
	// Name the kind by the field
	switch normal(field) {
	case "accesstoken":
		return Access
	case "refreshtoken":
		return Refresh
	case "idtoken":
		return ID
	}
	return keyKind + field
}
