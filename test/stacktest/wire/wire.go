// Package wire speaks the framing the suite's test servers and their probe exchange: gRPC's length-prefixed message
// and the WebSocket frame kubectl exec sends, a binary message that opens with the number of its channel.
package wire

import (
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // the WebSocket handshake names SHA-1 for its accept key
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Protocol is the WebSocket subprotocol kubectl exec asks a cluster's API for.
const Protocol = "v5.channel.k8s.io"

// The channels of kubectl exec's subprotocol the suite speaks on.
const (
	// Stdin carries what the client sends to the command.
	Stdin byte = 0
	// Stdout carries what the command answers.
	Stdout byte = 1
)

// handshakeGUID is the value the WebSocket handshake joins to the client's key.
const handshakeGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// binaryFrame opens a final binary frame, the one kind kubectl exec's subprotocol sends.
const binaryFrame = 0x82

var (
	// errTooLong reports a frame longer than one small message.
	errTooLong = errors.New("frame longer than the suite's messages")
	// ErrNotChannel reports a frame other than a binary message on a channel.
	ErrNotChannel = errors.New("frame other than a binary message on a channel")
)

// GRPCMessage frames a message the way gRPC sends it: uncompressed, its length ahead of it.
func GRPCMessage(msg []byte) []byte {
	return append(binary.BigEndian.AppendUint32([]byte{0}, uint32(len(msg))), msg...) //nolint:gosec // the suite's messages stay small
}

// ReadGRPCMessage reads one gRPC message.
func ReadGRPCMessage(r io.Reader) ([]byte, error) {
	var head [5]byte
	// Hand back a message whose header fails to arrive
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.BigEndian.Uint32(head[1:]))
	_, err := io.ReadFull(r, msg)
	return msg, err
}

// Accept is the value a server answers a WebSocket key with.
func Accept(key string) string {
	sum := sha1.Sum([]byte(key + handshakeGUID)) //nolint:gosec // the WebSocket handshake names SHA-1 for its accept key
	return base64.StdEncoding.EncodeToString(sum[:])
}

// Key draws the key a client opens a WebSocket handshake with.
func Key() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

// WriteFrame writes one final binary frame on the channel, masked as a client sends it or plain as a server does.
func WriteFrame(w io.Writer, channel byte, payload []byte, masked bool) error {
	data := append([]byte{channel}, payload...)
	// Turn away a message past the short lengths the suite uses
	if len(data) > 125 {
		return errTooLong
	}
	head := []byte{binaryFrame, byte(len(data))} //nolint:gosec // the length stays at 125 or below, checked above
	body := data
	// Mask the payload of a client's frame
	if masked {
		mask := make([]byte, 4)
		_, _ = rand.Read(mask)
		head[1] |= 0x80
		head = append(head, mask...)
		body = make([]byte, len(data))
		// Mask every byte with the key
		for i, c := range data {
			body[i] = c ^ mask[i%4]
		}
	}
	_, err := w.Write(append(head, body...))
	return err
}

// ReadFrame reads one short binary frame and hands back its channel and its payload, unmasked.
func ReadFrame(r io.Reader) (byte, []byte, error) {
	var head [2]byte
	// Hand back a frame whose header fails to arrive
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	size := int(head[1] & 0x7f)
	// Turn away a frame past the short lengths the suite uses
	if size > 125 {
		return 0, nil, fmt.Errorf("%w: length code %d", errTooLong, size)
	}
	var mask [4]byte
	masked := head[1]&0x80 != 0
	// Read the key of a masked frame
	if masked {
		// Hand back a key that fails to arrive
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	data := make([]byte, size)
	// Hand back a payload that fails to arrive
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, nil, err
	}
	// Unmask the payload of a client's frame
	if masked {
		// Unmask every byte with its key byte
		for i := range data {
			data[i] ^= mask[i%4]
		}
	}
	// Turn away a frame of another kind or one without its channel
	if head[0] != binaryFrame || size == 0 {
		return 0, nil, fmt.Errorf("%w: opening byte %#x, %d bytes", ErrNotChannel, head[0], size)
	}
	return data[0], data[1:], nil
}
