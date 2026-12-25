package proxy

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// errTokenAnswerShape reports a JSON token answer that holds anything other than one value.
var errTokenAnswerShape = errors.New("token answer holds other than one JSON value")

// frame is an object or an array the JSON rewriter stands in: how many members it holds so far, whether a name comes
// next, and the name of the member whose value comes next.
type frame struct {
	object bool
	n      int
	name   bool
	key    string
}

// jsonRewriter rewrites a JSON answer token by token, with a stand-in for every text a top-level field of its spec
// holds, and keeps each number in the text it came in.
type jsonRewriter struct {
	out    bytes.Buffer
	dec    *json.Decoder
	a      *answer
	frames []frame
	values int
}

// rewriteJSON rewrites a JSON token answer whole and hands it back, turning away one that breaks or holds other than
// one value.
func rewriteJSON(body []byte, a *answer) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	j := &jsonRewriter{dec: dec, a: a}
	// Rewrite token by token until the answer ends
	for {
		err := j.next()
		// Hand back the answer once it ends after its one value
		if errors.Is(err, io.EOF) && len(j.frames) == 0 && j.values == 1 {
			return j.out.Bytes(), nil
		}
		// Turn away an answer that ends before its one value does
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		// Turn away an answer that breaks
		if err != nil {
			return nil, err
		}
	}
}

// next rewrites the answer's next token.
func (j *jsonRewriter) next() error {
	tok, err := j.dec.Token()
	// Hand back the end or where the answer breaks
	if err != nil {
		return err
	}
	// Turn away a second value after the answer's one
	if j.inner() == nil && j.values > 0 {
		return errTokenAnswerShape
	}
	// Write a member's name where one comes next, a text in place of the object's close
	if name, ok := tok.(string); ok && j.inner() != nil && j.inner().name {
		f := j.inner()
		// Put a comma between members
		if f.n > 0 {
			j.out.WriteByte(',')
		}
		writeText(&j.out, name)
		j.out.WriteByte(':')
		f.key, f.name = name, false
		return nil
	}
	// Write the token in its own way
	switch t := tok.(type) {
	case json.Delim:
		// Close an object or an array, which ends a value of the one around it
		if t == '}' || t == ']' {
			j.out.WriteRune(rune(t))
			j.frames = j.frames[:len(j.frames)-1]
			j.ended()
			return nil
		}
		j.starts()
		j.out.WriteRune(rune(t))
		j.frames = append(j.frames, frame{object: t == '{', name: t == '{'})
	case string:
		j.starts()
		top := j.atTop()
		// Put a stand-in in place of a token a top-level field of the spec holds
		if top && j.a.holdsToken(j.inner().key) && t != "" {
			m, err := j.a.standIn(j.inner().key, t)
			// Hand back a stand-in that fails to draw
			if err != nil {
				return err
			}
			t = m
		}
		// Read when the answer's access tokens end from a member at its top
		if top {
			j.a.top(j.inner().key, t)
		}
		writeText(&j.out, t)
		j.ended()
	case json.Number:
		j.starts()
		// Read when the answer's access tokens end from a member at its top
		if j.atTop() {
			j.a.top(j.inner().key, t.String())
		}
		j.out.WriteString(t.String())
		j.ended()
	case bool:
		j.starts()
		j.out.WriteString(strconv.FormatBool(t))
		j.ended()
	default:
		j.starts()
		j.out.WriteString("null")
		j.ended()
	}
	return nil
}

// atTop reports whether the next value is a member of the answer's top-level object.
func (j *jsonRewriter) atTop() bool {
	return len(j.frames) == 1 && j.frames[0].object
}

// inner is the object or array the rewriter stands in, and nil at the top.
func (j *jsonRewriter) inner() *frame {
	// Name no frame at the top
	if len(j.frames) == 0 {
		return nil
	}
	return &j.frames[len(j.frames)-1]
}

// starts writes what goes before a value: a comma between an array's values, and a count of the value at the top.
func (j *jsonRewriter) starts() {
	f := j.inner()
	// Count a value at the top
	if f == nil {
		j.values++
		return
	}
	// Put a comma between an array's values
	if !f.object && f.n > 0 {
		j.out.WriteByte(',')
	}
}

// ended counts a finished value in the object or array around it, after which an object's next name comes.
func (j *jsonRewriter) ended() {
	f := j.inner()
	// Count nothing at the top
	if f == nil {
		return
	}
	f.n++
	f.name = f.object
}

// writeText writes a text as JSON, leaving HTML's characters as they stand.
func writeText(b *bytes.Buffer, s string) {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b.Truncate(b.Len() - 1)
}

// rewriteForm rewrites a form-encoded token answer pair by pair and hands it back, with a stand-in for every value a
// field of its spec holds.
func rewriteForm(body []byte, a *answer) ([]byte, error) {
	pairs := strings.Split(string(body), "&")
	// Rewrite each pair in place
	for i, pair := range pairs {
		rawName, rawValue, hasValue := strings.Cut(pair, "=")
		name, nameErr := url.QueryUnescape(rawName)
		value, valueErr := url.QueryUnescape(rawValue)
		// Turn away a pair whose name or value fails to read, as it may hide a token
		if err := cmp.Or(nameErr, valueErr); err != nil {
			return nil, err
		}
		// Pass over a pair that holds no value
		if !hasValue {
			continue
		}
		// Put a stand-in in place of a token a field of the spec holds
		if value != "" && a.holdsToken(name) {
			m, err := a.standIn(name, value)
			// Hand back a stand-in that fails to draw
			if err != nil {
				return nil, err
			}
			pairs[i] = rawName + "=" + url.QueryEscape(m)
		}
		a.top(name, value)
	}
	return []byte(strings.Join(pairs, "&")), nil
}
