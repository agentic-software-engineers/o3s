package job

// tailSize is how many bytes a tail keeps of what a command prints.
const tailSize = 4 << 10

// tail keeps the last bytes written to it, up to tailSize, so output from the Docker or the VM a job runs on holds the
// host's memory to that size however much arrives.
type tail struct {
	buf []byte
}

// Write keeps the end of what it takes, dropping the oldest bytes beyond the tail's size, and takes every byte.
func (t *tail) Write(p []byte) (int, error) {
	n := len(p)
	// Keep only the write's own end where it alone fills the tail
	if n >= tailSize {
		t.buf = append(t.buf[:0], p[n-tailSize:]...)
		return n, nil
	}
	// Make room for the write by dropping the oldest bytes
	if over := len(t.buf) + n - tailSize; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	t.buf = append(t.buf, p...)
	return n, nil
}

// Bytes is what the tail holds.
func (t *tail) Bytes() []byte {
	return t.buf
}

// String is what the tail holds, as text.
func (t *tail) String() string {
	return string(t.buf)
}
