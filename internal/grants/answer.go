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

// grantFields are the top-level fields a token endpoint's answer hands its tokens back in, as RFC 6749 section 5.1 and
// OpenID Connect Core section 3.1.3.3 define them.
var grantFields = []string{"access_token", "refresh_token", "id_token"}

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

// render hands back the answer with the text of each named top-level field replaced by what token makes of it, and
// its access token's life by what life makes of it where life is given. Every other field keeps its value.
func (a Answer) render(names []string, token func(field, value string) (string, error), life func(seconds float64) float64) ([]byte, error) {
	// Read a form pair by pair and every other answer as JSON
	if a.form() {
		return a.renderForm(names, token, life)
	}
	dec := json.NewDecoder(bytes.NewReader(a.Body))
	dec.UseNumber()
	var m map[string]any
	// Hand back an answer that fails to read as a JSON object
	if err := dec.Decode(&m); err != nil || m == nil {
		return nil, fmt.Errorf("answer that reads as no JSON object: %w", err)
	}
	// Rewrite the text of each named field the answer holds
	for _, name := range names {
		value, ok := m[name].(string)
		// Pass over a field the answer leaves out or holds no text in
		if !ok || value == "" {
			continue
		}
		out, err := token(name, value)
		// Hand back a token that fails to stand in
		if err != nil {
			return nil, err
		}
		m[name] = out
	}
	// Read the life the answer names as a number or as text, where life is given
	if seconds, ok := seconds(m[lifeField]); ok && life != nil {
		m[lifeField] = json.Number(strconv.FormatFloat(life(seconds), 'f', -1, 64))
	}
	return json.Marshal(m)
}

// renderForm hands back a form-encoded answer with each named field and the life rewritten, its pairs in their order.
func (a Answer) renderForm(names []string, token func(field, value string) (string, error), life func(seconds float64) float64) ([]byte, error) {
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
		// Rewrite a named field's text, and the life where it is given
		switch s, ok := seconds(value); {
		case slices.Contains(names, name) && value != "":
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

// Carries reports whether the answer holds a token at its top under one of the fields a token endpoint hands its tokens
// back in, read as JSON and as a form whatever media type it names.
func (a Answer) Carries() bool {
	var m map[string]any
	// Report a JSON object that holds a grant's field
	if json.Unmarshal(a.Body, &m) == nil && slices.ContainsFunc(grantFields, func(f string) bool { return m[f] != nil && m[f] != "" }) {
		return true
	}
	form, _ := url.ParseQuery(string(a.Body))
	return slices.ContainsFunc(grantFields, func(f string) bool { return form.Get(f) != "" })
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

// kindOf names the kind of token a field holds: the access, refresh or ID token, or a key under the field's name.
func kindOf(field string) string {
	// Name the kind by the field
	switch field {
	case "access_token":
		return Access
	case "refresh_token":
		return Refresh
	case "id_token":
		return ID
	}
	return keyKind + field
}
