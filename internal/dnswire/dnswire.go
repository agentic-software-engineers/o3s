// Package dnswire carries DNS messages as o3s passes them between its parts: one message behind its two-byte length
// on a stream, and an answer cut to the size a client takes over UDP.
package dnswire

import (
	"encoding/binary"
	"errors"
	"io"
	"math"

	"golang.org/x/net/dns/dnsmessage"
)

// Sizes a UDP answer keeps to.
const (
	// ClassicUDP is the largest UDP answer a client takes while it leaves its size unnamed.
	ClassicUDP = 512
	// EDNSSize is the size an EDNS record of o3s's own names.
	EDNSSize = 1232
)

// ErrTooLong reports a message longer than a stream's two-byte length can carry.
var ErrTooLong = errors.New("DNS message longer than 65535 bytes")

// ReadFrame reads one DNS message behind its two-byte length.
func ReadFrame(r io.Reader) ([]byte, error) {
	var size [2]byte
	// Hand back a stream that ends before the length
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, err := io.ReadFull(r, msg)
	return msg, err
}

// WriteFrame sends one DNS message with its two-byte length in a single write.
func WriteFrame(w io.Writer, msg []byte) error {
	size := len(msg)
	// Turn away a message longer than its two-byte length can carry
	if size > math.MaxUint16 {
		return ErrTooLong
	}
	_, err := w.Write(append(binary.BigEndian.AppendUint16(nil, uint16(size)), msg...))
	return err
}

// Exchange sends one query on the stream and reads its answer.
func Exchange(rw io.ReadWriter, q []byte) ([]byte, error) {
	// Hand back a query that fails to go out
	if err := WriteFrame(rw, q); err != nil {
		return nil, err
	}
	return ReadFrame(rw)
}

// Fit hands back the answer as it is where it fits the size the client takes over UDP, and otherwise an answer cut
// short to its header and question with truncation set, so the client asks again over TCP.
func Fit(q, a []byte) []byte {
	limit, edns := udpLimit(q)
	// Send an answer that fits as it is
	if len(a) <= limit {
		return a
	}
	var p dnsmessage.Parser
	h, err := p.Start(a)
	// Send an answer whose header fails to parse as it is, for the client to judge
	if err != nil {
		return a
	}
	questions, _ := p.AllQuestions()
	h.Truncated = true
	b := dnsmessage.NewBuilder(nil, h)
	_ = b.StartQuestions()
	// Echo each question the answer is for
	for _, question := range questions {
		_ = b.Question(question)
	}
	// Answer an EDNS query with an EDNS record of o3s's own
	if edns {
		_ = b.StartAdditionals()
		var rh dnsmessage.ResourceHeader
		_ = rh.SetEDNS0(EDNSSize, dnsmessage.RCodeSuccess, false)
		_ = b.OPTResource(rh, dnsmessage.OPTResource{})
	}
	cut, err := b.Finish()
	// Send the answer as it is where the short form fails to build
	if err != nil {
		return a
	}
	return cut
}

// udpLimit reads the largest UDP answer the client takes, and whether it asked with EDNS.
func udpLimit(q []byte) (int, bool) {
	var p dnsmessage.Parser
	// Take the classic size for a query whose header fails to parse
	if _, err := p.Start(q); err != nil {
		return ClassicUDP, false
	}
	_ = p.SkipAllQuestions()
	_ = p.SkipAllAnswers()
	_ = p.SkipAllAuthorities()
	// Look for the EDNS record among the additionals
	for {
		h, err := p.AdditionalHeader()
		// Take the classic size once the section ends ahead of an EDNS record
		if err != nil {
			return ClassicUDP, false
		}
		// Take the size the EDNS record names, at the classic size or above
		if h.Type == dnsmessage.TypeOPT {
			return max(int(h.Class), ClassicUDP), true
		}
		_ = p.SkipAdditional()
	}
}
