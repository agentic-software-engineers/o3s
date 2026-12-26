package proxy

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// rewriter hands on an answer step by step, each step rewriting the next part of it.
type rewriter struct {
	src  io.ReadCloser
	out  bytes.Buffer
	step func() error
	done bool
	err  error
}

// prime rewrites the answer until the size is ready or the answer ends, and hands back where it breaks.
func (rw *rewriter) prime(size int) error {
	// Rewrite until the size is ready, the answer ends or it breaks
	for rw.out.Len() < size && !rw.done && rw.err == nil {
		rw.advance()
	}
	return rw.err
}

// advance rewrites the next part, noting the end of the answer or where it breaks.
func (rw *rewriter) advance() {
	err := rw.step()
	// Note the end of the answer apart from where it breaks
	if errors.Is(err, io.EOF) {
		rw.done = true
		return
	}
	rw.err = err
}

// Read hands on rewritten bytes, rewriting more as needed.
func (rw *rewriter) Read(p []byte) (int, error) {
	// Rewrite until there is something to hand on, the answer ends or it breaks
	for rw.out.Len() == 0 && !rw.done && rw.err == nil {
		rw.advance()
	}
	// Hand on what is ready first
	if rw.out.Len() > 0 {
		return rw.out.Read(p)
	}
	// Hand back where the answer broke
	if rw.err != nil {
		return 0, rw.err
	}
	return 0, io.EOF
}

// Close closes the answer beneath.
func (rw *rewriter) Close() error {
	return rw.src.Close()
}

// frame is an object or an array the JSON rewriter stands in: how many members it holds so far, whether a name comes
// next, the name of the member whose value comes next, and the token's name it stands under, which makes every text
// inside it a token.
type frame struct {
	object  bool
	n       int
	name    bool
	key     string
	tokenOf string
}

// jsonRewriter rewrites a JSON answer token by token, with a stand-in for every text a token's name holds, and keeps
// each number in the text it came in.
type jsonRewriter struct {
	*rewriter
	dec    *json.Decoder
	a      *answer
	frames []frame
	values int
}

// newJSONRewriter starts rewriting a JSON answer.
func newJSONRewriter(src io.ReadCloser, a *answer) *rewriter {
	dec := json.NewDecoder(src)
	dec.UseNumber()
	j := &jsonRewriter{rewriter: &rewriter{src: src}, dec: dec, a: a}
	j.step = j.next
	return j.rewriter
}

// next rewrites the answer's next token.
func (j *jsonRewriter) next() error {
	tok, err := j.dec.Token()
	// Hand back the end or where the answer breaks
	if err != nil {
		return err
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
	// Hold each top-level value of a declared endpoint's answer to its spec
	if d, delim := tok.(json.Delim); j.atTop() && (!delim || d == '{' || d == '[') {
		_, text := tok.(string)
		// Turn away a member the spec forbids
		if err := j.a.checkField(j.inner().key, text); err != nil {
			return err
		}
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
		j.frames = append(j.frames, frame{object: t == '{', name: t == '{', tokenOf: j.tokenName()})
	case string:
		j.starts()
		f := j.inner()
		// Put a stand-in in place of a token, which a member's name or a token's name above it names
		if name := j.tokenName(); name != "" && (t != "" || j.a.spec != nil) {
			m, err := j.a.standIn(name, t)
			// Hand back a stand-in that fails to draw
			if err != nil {
				return err
			}
			t = m
		}
		// Read when the answer's access tokens end from a member at its top
		if j.atTop() {
			j.a.top(f.key, t)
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

// tokenName is the token's name the next value stands under: the one above its object or array, or its member's own,
// and empty for a value that holds no token.
func (j *jsonRewriter) tokenName() string {
	f := j.inner()
	// Name no token at the top
	if f == nil {
		return ""
	}
	// Take a top-level field of a declared endpoint's spec alone
	if j.a.spec != nil {
		// Name the field where the value stands at the top under it
		if j.atTop() && j.a.specField(f.key) {
			return f.key
		}
		return ""
	}
	// Take the token's name above, which covers every value inside
	if f.tokenOf != "" {
		return f.tokenOf
	}
	// Take the member's own name where it names a token
	if f.object && tokenName(f.key) {
		return f.key
	}
	return ""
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

// starts writes what goes before a value: a comma between an array's values, and a line between values at the top.
func (j *jsonRewriter) starts() {
	f := j.inner()
	// Set a value at the top apart from the one before
	if f == nil {
		// Start a line after the first value
		if j.values > 0 {
			j.out.WriteByte('\n')
		}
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

// formRewriter rewrites a form-encoded answer pair by pair, with a stand-in for every value a token's name holds.
type formRewriter struct {
	*rewriter
	r *bufio.Reader
	a *answer
}

// newFormRewriter starts rewriting a form-encoded answer.
func newFormRewriter(src io.ReadCloser, a *answer) *rewriter {
	f := &formRewriter{rewriter: &rewriter{src: src}, r: bufio.NewReader(src), a: a}
	f.step = f.next
	return f.rewriter
}

// next rewrites the answer's next pair.
func (f *formRewriter) next() error {
	pair, err := f.r.ReadString('&')
	// Hand back where the answer breaks, short of its end
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	// Hand back the end once the last pair is written
	if pair == "" {
		return io.EOF
	}
	body, sep := pair, ""
	// Keep the separator apart from the pair
	if body[len(body)-1] == '&' {
		body, sep = body[:len(body)-1], "&"
	}
	rawName, rawValue, hasValue := strings.Cut(body, "=")
	name, nameErr := url.QueryUnescape(rawName)
	value, valueErr := url.QueryUnescape(rawValue)
	// Hold a pair of a declared endpoint's answer to its spec, turning away one that fails to read
	if f.a.spec != nil {
		// Turn away a pair whose name or value fails to read, as it may hide a token
		if err := cmp.Or(nameErr, valueErr); err != nil {
			return err
		}
		// Turn away a pair the spec forbids
		if err := f.a.checkField(name, true); err != nil {
			return err
		}
	}
	// Put a stand-in in place of a token a pair's name names
	if hasValue && nameErr == nil && valueErr == nil && f.tokenPair(name, value) {
		m, err := f.a.standIn(name, value)
		// Hand back a stand-in that fails to draw
		if err != nil {
			return err
		}
		body = rawName + "=" + url.QueryEscape(m)
	}
	// Read when the answer's access tokens end from a pair that names it
	if hasValue && nameErr == nil && valueErr == nil {
		f.a.top(name, value)
	}
	f.out.WriteString(body + sep)
	return nil
}

// tokenPair reports whether a pair holds a token: a field of a declared endpoint's spec, or a token's name in any
// other answer, whose empty value holds none.
func (f *formRewriter) tokenPair(name, value string) bool {
	// Take the spec's fields alone in a declared endpoint's answer
	if f.a.spec != nil {
		return f.a.specField(name)
	}
	return value != "" && tokenName(name)
}
