package wire_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/test/stacktest/wire"
)

// A gRPC message reads back whole.
func TestGRPCMessageReadsBack(t *testing.T) {
	got, err := wire.ReadGRPCMessage(bytes.NewReader(wire.GRPCMessage([]byte(fixture.Message))))

	// Require the message as sent
	if err != nil || string(got) != fixture.Message {
		t.Errorf("ReadGRPCMessage = %q, %v, want %q", got, err, fixture.Message)
	}
}

// A frame reads back whole on its channel, masked as a client sends it and plain as a server does.
func TestFrameReadsBackOnItsChannel(t *testing.T) {
	// Try both directions
	for _, masked := range []bool{true, false} {
		var buf bytes.Buffer
		// Stop when the frame fails to write
		if err := wire.WriteFrame(&buf, wire.Stdout, []byte(fixture.Message), masked); err != nil {
			t.Fatalf("WriteFrame = %v", err)
		}

		channel, got, err := wire.ReadFrame(&buf)

		// Require the channel and the payload as sent
		if err != nil || channel != wire.Stdout || string(got) != fixture.Message {
			t.Errorf("masked %v: ReadFrame = %d, %q, %v, want %d, %q", masked, channel, got, err, wire.Stdout, fixture.Message)
		}
	}
}

// A text frame is turned away, as kubectl exec turns away every message other than a binary one.
func TestReadFrameTurnsAwayATextFrame(t *testing.T) {
	text := append([]byte{0x81, byte(len(fixture.Message))}, fixture.Message...)

	_, _, err := wire.ReadFrame(bytes.NewReader(text))

	// Require the error that names a frame off its channel
	if !errors.Is(err, wire.ErrNotChannel) {
		t.Errorf("ReadFrame = %v, want ErrNotChannel", err)
	}
}

// The accept key matches the handshake's own example.
func TestAcceptMatchesTheHandshakesExample(t *testing.T) {
	// Require the accept key the handshake's example gives for its sample key
	if got := wire.Accept("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Errorf("Accept = %q, want the example's s3pPLMBiTxaQ9kYGzzhZRbK+xOo=", got)
	}
}
