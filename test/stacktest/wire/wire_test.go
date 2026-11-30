package wire_test

import (
	"bytes"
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

// A frame reads back whole, masked as a client sends it and plain as a server does.
func TestFrameReadsBack(t *testing.T) {
	// Try both directions
	for _, masked := range []bool{true, false} {
		var buf bytes.Buffer
		// Stop when the frame fails to write
		if err := wire.WriteFrame(&buf, []byte(fixture.Message), masked); err != nil {
			t.Fatalf("WriteFrame = %v", err)
		}

		got, err := wire.ReadFrame(&buf)

		// Require the payload as sent
		if err != nil || string(got) != fixture.Message {
			t.Errorf("masked %v: ReadFrame = %q, %v, want %q", masked, got, err, fixture.Message)
		}
	}
}

// The accept key matches the handshake's own example.
func TestAcceptMatchesTheHandshakesExample(t *testing.T) {
	// Require the accept key the handshake's example gives for its sample key
	if got := wire.Accept("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Errorf("Accept = %q, want the example's s3pPLMBiTxaQ9kYGzzhZRbK+xOo=", got)
	}
}
