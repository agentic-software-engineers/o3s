package job

import (
	"bytes"
	"cmp"
	"io"
	"slices"
)

// masked is a value the log keeps out, by the name that stands in its place.
type masked struct {
	value []byte
	name  string
}

// masker writes a job's log with every value it masks replaced by its name. It holds back the end of a write that
// starts a value, so a value split across writes is masked all the same.
type masker struct {
	w      io.Writer
	values []masked
	held   []byte
}

// newMasker makes a masker that writes to the writer, masking each value by its name, the longest first.
func newMasker(w io.Writer, values map[string]string) *masker {
	m := &masker{w: w}
	// Take every value that holds anything
	for name, value := range values {
		// Pass over an empty value, which masks nothing
		if value == "" {
			continue
		}
		m.values = append(m.values, masked{value: []byte(value), name: name})
	}
	slices.SortFunc(m.values, func(a, b masked) int { return cmp.Compare(len(b.value), len(a.value)) })
	return m
}

// Write masks what it can of the held bytes and the new ones, and holds back an end that starts a value.
func (m *masker) Write(p []byte) (int, error) {
	buf := slices.Concat(m.held, p)
	var out bytes.Buffer
	i := 0
	// Walk the bytes, masking each value where it starts
	for i < len(buf) {
		v, whole := m.at(buf[i:])
		// Mask a whole value
		if whole {
			out.WriteString("[" + v.name + "]")
			i += len(v.value)
			continue
		}
		// Hold back an end that starts a value, for the next write to finish
		if v.value != nil {
			break
		}
		out.WriteByte(buf[i])
		i++
	}
	m.held = slices.Clone(buf[i:])
	_, err := m.w.Write(out.Bytes())
	return len(p), err
}

// at hands back the value that starts the bytes, reporting whether it stands whole, or the first value the bytes start
// with nothing whole, or none.
func (m *masker) at(b []byte) (masked, bool) {
	var partial masked
	// Try each value, the longest first
	for _, v := range m.values {
		// Take a value that stands whole
		if bytes.HasPrefix(b, v.value) {
			return v, true
		}
		// Note a value the bytes may go on to finish
		if partial.value == nil && len(b) < len(v.value) && bytes.HasPrefix(v.value, b) {
			partial = v
		}
	}
	return partial, false
}

// Flush writes the bytes held back, once no write is left to finish a value.
func (m *masker) Flush() error {
	_, err := m.w.Write(m.held)
	m.held = nil
	return err
}
