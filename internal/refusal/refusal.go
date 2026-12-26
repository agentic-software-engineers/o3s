// Package refusal answers a flow the proxy turned away in the protocol the flow speaks, so its client names the
// reason: a TLS client reads an alert, an HTTP client the proxy's own answer, and any other client a reset.
package refusal

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Header names, on the proxy's answer to a tunnel or request it turns away, the verdict as the audit names it: the rule
// that turned it away, or Unreached for a listed host the proxy failed to reach.
const Header = "O3s-Refusal"

// Unreached is the verdict on a listed host the proxy failed to reach.
const Unreached = "unreached"

// ErrRefused reports a tunnel the proxy turns away.
var ErrRefused = errors.New("the proxy refused the tunnel")

// maxReason bounds how much of the proxy's answer a refusal keeps as its reason.
const maxReason = 4 << 10

// lingerFor bounds how long an answered flow stays open for its client to read the answer and hang up.
const lingerFor = time.Second

// The TLS record type and alerts a refusal sends.
const (
	recordHandshake = 0x16
	recordAlert     = 0x15
	alertFatal      = 2
	// alertAccessDenied tells a client that access control turned the connection away.
	alertAccessDenied = 49
	// alertInternalError tells a client that the far side failed on its own account.
	alertInternalError = 80
)

// Kind is the protocol a flow opens with.
type Kind int

// The protocols a flow's first byte names.
const (
	// Other is a protocol the first byte leaves unnamed.
	Other Kind = iota
	// TLS opens with a handshake record.
	TLS
	// HTTP opens with a request line, whose method is an upper-case token.
	HTTP
)

// String names the protocol.
func (k Kind) String() string {
	return [...]string{"other", "TLS", "HTTP"}[k]
}

// Classify names the protocol a flow opens with by its first byte.
func Classify(first byte) Kind {
	// Name the protocol by the shape of its first byte
	switch {
	// Read a handshake record as TLS
	case first == recordHandshake:
		return TLS
	// Read an upper-case letter as the method of an HTTP request
	case first >= 'A' && first <= 'Z':
		return HTTP
	}
	return Other
}

// Error is a tunnel or request the proxy turned away, with its answer.
type Error struct {
	// Addr is the host and port the flow asked for.
	Addr string
	// Status is the status of the proxy's answer.
	Status int
	// Verdict is the verdict the answer names in its Header.
	Verdict string
	// Reason is the text of the answer.
	Reason string
}

// Read takes the proxy's answer to a tunnel to the address as a refusal, and closes its body.
func Read(resp *http.Response, addr string) *Error {
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxReason))
	return &Error{Addr: addr, Status: resp.StatusCode, Verdict: resp.Header.Get(Header), Reason: strings.TrimSpace(string(body))}
}

// Error gives the proxy's reason where the answer holds one, and its status otherwise.
func (e *Error) Error() string {
	// Give the proxy's own words where it sent any
	if e.Reason != "" {
		return e.Reason
	}
	return fmt.Sprintf("%v to %s: %d %s", ErrRefused, e.Addr, e.Status, http.StatusText(e.Status))
}

// Is reports the refusal as ErrRefused.
func (e *Error) Is(target error) bool {
	return target == ErrRefused
}

// alert is the alert that tells a TLS client the refusal's kind: access denied where the policy turned the flow
// away, and an internal error where the host stayed out of reach.
func (e *Error) alert() byte {
	// Deny access where the policy turned the flow away
	if e.Status == http.StatusForbidden {
		return alertAccessDenied
	}
	return alertInternalError
}

// Answer tells the client of a flow the proxy turned away why, in the protocol the flow opened with, and leaves the
// connection for the caller to close: a TLS client reads the fatal alert for the refusal before any handshake
// message, an HTTP client the proxy's answer, and any other client meets a reset once the connection closes.
func Answer(c net.Conn, kind Kind, e *Error) {
	// Answer in the protocol the flow opened with
	switch kind {
	case TLS:
		_, _ = c.Write([]byte{recordAlert, 0x03, 0x03, 0x00, 0x02, alertFatal, e.alert()})
	case HTTP:
		resp := response(e)
		defer resp.Body.Close()
		_ = resp.Write(c)
	case Other:
		reset(c)
		return
	}
	linger(c)
}

// response is the proxy's answer as the HTTP client reads it, ending the connection.
func response(e *Error) *http.Response {
	body := e.Reason + "\n"
	h := http.Header{}
	h.Set("Content-Type", "text/plain; charset=utf-8")
	// Name the verdict where the proxy gave one
	if e.Verdict != "" {
		h.Set(Header, e.Verdict)
	}
	return &http.Response{
		Status:        strconv.Itoa(e.Status) + " " + http.StatusText(e.Status),
		StatusCode:    e.Status,
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        h,
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
		Close:         true,
	}
}

// linger ends the writing side and reads what the client still sends until it hangs up, for a moment at most, so
// the client reads the whole answer before the connection closes.
func linger(c net.Conn) {
	// End the writing side alone where the connection allows it
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	_ = c.SetReadDeadline(time.Now().Add(lingerFor))
	_, _ = io.Copy(io.Discard, c)
}

// reset makes the close that follows send a reset where the connection allows it.
func reset(c net.Conn) {
	// Drop the unsent bytes on close where the connection allows it
	if l, ok := c.(interface{ SetLinger(int) error }); ok {
		_ = l.SetLinger(0)
	}
}
