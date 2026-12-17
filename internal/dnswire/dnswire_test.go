package dnswire_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/dnswire"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// message builds a query for the name, with an EDNS record naming the size where one is given, and as many answers as
// the count names.
func message(t *testing.T, size uint16, answers int) []byte {
	t.Helper()
	name := dnsmessage.MustNewName(fixture.Host + ".")
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 7, Response: answers > 0})
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: name, Type: dnsmessage.TypeTXT, Class: dnsmessage.ClassINET})
	_ = b.StartAnswers()
	// Add each answer, each long enough to fill a classic answer quickly
	for range answers {
		_ = b.TXTResource(dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET}, dnsmessage.TXTResource{TXT: []string{strings.Repeat("a", 200)}})
	}
	// Name the size the client takes, where the query gives one
	if size > 0 {
		_ = b.StartAdditionals()
		var rh dnsmessage.ResourceHeader
		_ = rh.SetEDNS0(int(size), dnsmessage.RCodeSuccess, false)
		_ = b.OPTResource(rh, dnsmessage.OPTResource{})
	}
	m, err := b.Finish()
	// Stop when the message fails to build
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return m
}

// A message goes out behind its length and comes back whole.
func TestAFrameCarriesOneMessage(t *testing.T) {
	var b bytes.Buffer
	q := message(t, 0, 0)

	// Stop when the frame fails to go out
	if err := dnswire.WriteFrame(&b, q); err != nil {
		t.Fatalf("WriteFrame = %v", err)
	}
	got, err := dnswire.ReadFrame(&b)

	// Require the same message back
	if err != nil || !bytes.Equal(got, q) {
		t.Errorf("ReadFrame = %x, %v, want %x", got, err, q)
	}
}

// A message longer than its two-byte length carries is turned away.
func TestAFrameRefusesAnOverlongMessage(t *testing.T) {
	var b bytes.Buffer

	err := dnswire.WriteFrame(&b, make([]byte, 1<<16))

	// Require the length named as the reason
	if !errors.Is(err, dnswire.ErrTooLong) {
		t.Errorf("WriteFrame = %v, want ErrTooLong", err)
	}
}

// An answer past the classic size comes back cut to its question with truncation set, for a client that names no
// size.
func TestFitCutsAnAnswerPastTheClassicSize(t *testing.T) {
	q, a := message(t, 0, 0), message(t, 0, 4)

	cut := dnswire.Fit(q, a)

	var p dnsmessage.Parser
	h, err := p.Start(cut)
	// Require a short answer with truncation set
	if err != nil || !h.Truncated || len(cut) > dnswire.ClassicUDP {
		t.Errorf("Fit = %d bytes, truncated %v, %v, want a cut answer", len(cut), h.Truncated, err)
	}
}

// An answer within the EDNS size the client names comes back whole.
func TestFitKeepsAnAnswerWithinTheEDNSSize(t *testing.T) {
	q, a := message(t, 4096, 0), message(t, 0, 4)

	got := dnswire.Fit(q, a)

	// Require the whole answer
	if !bytes.Equal(got, a) {
		t.Errorf("Fit = %d bytes, want the whole %d", len(got), len(a))
	}
}
