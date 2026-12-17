// Package capsule frames HTTP datagrams on a byte stream as RFC 9297 capsules, the way CONNECT-UDP over HTTP/1.1
// carries UDP payloads (RFC 9298).
package capsule

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Datagram is the type of the capsule that carries one HTTP datagram (RFC 9297, section 3.5).
const Datagram uint64 = 0x00

// MaxDatagram is the largest UDP payload an IPv4 datagram holds.
const MaxDatagram = 65535 - 20 - 8

// maxValue is the longest capsule value a reader takes: the largest UDP payload with the varint of its context.
const maxValue = MaxDatagram + 8

// maxVarint is the largest number a varint spells (RFC 9000, section 16).
const maxVarint = 1<<62 - 1

// ErrTooLong reports a capsule whose length names more than a datagram holds.
var ErrTooLong = errors.New("capsule longer than a datagram")

// Reader is a stream a capsule reads from, byte by byte for its varints and whole for its value.
type Reader interface {
	io.Reader
	io.ByteReader
}

// ReadVarint reads one variable-length integer, its length named by the two high bits of its first byte.
func ReadVarint(r io.ByteReader) (uint64, error) {
	first, err := r.ReadByte()
	// Hand back the end of the stream as it stands before a varint begins
	if err != nil {
		return 0, err
	}
	v := uint64(first & 0x3f)
	// Add the bytes the first one says follow
	for range 1<<(first>>6) - 1 {
		b, err := r.ReadByte()
		// Name a varint the stream cuts short
		if err != nil {
			return 0, unexpected(err)
		}
		v = v<<8 | uint64(b)
	}
	return v, nil
}

// WriteVarint writes a number as the shortest varint that holds it.
func WriteVarint(w io.Writer, v uint64) error {
	b, err := appendVarint(nil, v)
	// Turn away a number past what a varint spells
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// appendVarint adds the shortest varint that holds a number to the bytes.
func appendVarint(b []byte, v uint64) ([]byte, error) {
	// Spell the number in the fewest bytes that hold it, its length in the top two bits
	switch {
	case v < 1<<6:
		return append(b, byte(v)), nil
	case v < 1<<14:
		return binary.BigEndian.AppendUint16(b, uint16(v&0x3fff)|0x4000), nil
	case v < 1<<30:
		return binary.BigEndian.AppendUint32(b, uint32(v&0x3fffffff)|0x80000000), nil
	case v <= maxVarint:
		return binary.BigEndian.AppendUint64(b, v|0xc000000000000000), nil
	}
	return nil, fmt.Errorf("varint: %d is past %d", v, uint64(maxVarint))
}

// Read reads one capsule, its type and its value.
func Read(r Reader) (uint64, []byte, error) {
	typ, err := ReadVarint(r)
	// Hand back the end of the stream between capsules as it stands
	if err != nil {
		return 0, nil, err
	}
	n, err := ReadVarint(r)
	// Name a capsule the stream cuts short
	if err != nil {
		return 0, nil, unexpected(err)
	}
	// Turn away a length past any datagram, ahead of reading it
	if n > maxValue {
		return 0, nil, ErrTooLong
	}
	value := make([]byte, n)
	// Name a value the stream cuts short
	if _, err := io.ReadFull(r, value); err != nil {
		return 0, nil, unexpected(err)
	}
	return typ, value, nil
}

// Write writes one capsule of the type with the value, in one write.
func Write(w io.Writer, typ uint64, value []byte) error {
	b, err := appendVarint(make([]byte, 0, len(value)+16), typ)
	// Turn away a type past what a varint spells
	if err != nil {
		return err
	}
	b, _ = appendVarint(b, uint64(len(value)))
	_, err = w.Write(append(b, value...))
	return err
}

// ReadDatagram reads the next UDP payload, passing over capsules of other types and datagrams of contexts other than
// the default one, as RFC 9297 and RFC 9298 ask of a receiver.
func ReadDatagram(r Reader) ([]byte, error) {
	// Read capsules until one carries a payload of the default context
	for {
		typ, value, err := Read(r)
		// Hand back the end of the stream or a capsule that breaks
		if err != nil {
			return nil, err
		}
		// Pass over a capsule of another type
		if typ != Datagram {
			continue
		}
		payload := bytes.NewReader(value)
		// Hand back the payload of the default context, its context ID a varint in any spelling
		if id, err := ReadVarint(payload); err == nil && id == 0 {
			return value[len(value)-payload.Len():], nil
		}
	}
}

// WriteDatagram writes one UDP payload as a datagram capsule of the default context.
func WriteDatagram(w io.Writer, payload []byte) error {
	// Turn away a payload past what UDP carries
	if len(payload) > MaxDatagram {
		return ErrTooLong
	}
	return Write(w, Datagram, append([]byte{0}, payload...))
}

// unexpected names the end of a stream inside a capsule as a stream cut short.
func unexpected(err error) error {
	// Name the plain end as a cut
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}
