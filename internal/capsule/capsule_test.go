package capsule_test

import (
	"bufio"
	"bytes"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/capsule"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// Varints read as RFC 9000's own examples in its appendix A.1 spell them, at every length.
func TestVarintsReadAsTheRFCSpellsThem(t *testing.T) {
	tests := map[string]uint64{
		"\x25":                             37,
		"\x7b\xbd":                         15293,
		"\x9d\x7f\x3e\x7d":                 494878333,
		"\xc2\x19\x7c\x5e\xff\x14\xe8\x8c": 151288809941952652,
	}
	// Read every spelling and write its number back
	for spelled, want := range tests {
		got, err := capsule.ReadVarint(bufio.NewReader(bytes.NewReader([]byte(spelled))))
		var b bytes.Buffer
		_ = capsule.WriteVarint(&b, want)

		// Require the number read and the shortest spelling written
		if err != nil || got != want || b.String() != spelled {
			t.Errorf("ReadVarint(% x) = %d, %v, WriteVarint(%d) = % x, want %d and % x", spelled, got, err, want, b.Bytes(), want, spelled)
		}
	}
}

// Datagrams of every size up to a UDP payload's largest pass through capsules unchanged and in order.
func TestDatagramsPassThroughCapsules(t *testing.T) {
	sizes := []int{0, 1, 63, 64, 16383, 16384, capsule.MaxDatagram}
	var want [][]byte
	var b bytes.Buffer
	// Write a datagram of every size
	for _, n := range sizes {
		d := bytes.Repeat([]byte(fixture.Message[:1]), n)
		want = append(want, d)
		// Stop when a datagram fails to write
		if err := capsule.WriteDatagram(&b, d); err != nil {
			t.Fatalf("WriteDatagram(%d bytes) = %v", n, err)
		}
	}

	r := bufio.NewReader(&b)
	var got [][]byte
	// Read the datagrams back
	for range sizes {
		d, err := capsule.ReadDatagram(r)
		// Stop at a datagram that fails to read
		if err != nil {
			t.Fatalf("ReadDatagram() = %v", err)
		}
		got = append(got, d)
	}

	// Require every datagram back as it went in
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("datagrams (-want +got):\n%s", diff)
	}
}

// A reader passes over capsules of other types and datagrams of other contexts, as RFC 9297 and RFC 9298 ask, and
// reads the default context in any varint spelling.
func TestReadDatagramPassesOverWhatItLeavesAside(t *testing.T) {
	var b bytes.Buffer
	_ = capsule.Write(&b, 0x2a, []byte(fixture.Host))
	_ = capsule.Write(&b, capsule.Datagram, append([]byte{0x02}, fixture.Host...))
	_ = capsule.Write(&b, capsule.Datagram, append([]byte{0x40, 0x00}, fixture.Message...))

	got, err := capsule.ReadDatagram(bufio.NewReader(&b))

	// Require the datagram of the default context alone, its context spelled in two bytes
	if err != nil || string(got) != fixture.Message {
		t.Errorf("ReadDatagram() = %q, %v, want %q", got, err, fixture.Message)
	}
}

// A capsule longer than any datagram ends the stream, since its length names more than a UDP payload holds.
func TestReadRefusesACapsuleLongerThanADatagram(t *testing.T) {
	var b bytes.Buffer
	_ = capsule.WriteVarint(&b, capsule.Datagram)
	_ = capsule.WriteVarint(&b, capsule.MaxDatagram+16)

	_, _, err := capsule.Read(bufio.NewReader(&b))

	// Require the length named as too long
	if !errors.Is(err, capsule.ErrTooLong) {
		t.Errorf("Read() = %v, want %v", err, capsule.ErrTooLong)
	}
}
