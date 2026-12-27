package proxy

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// The sites of a request a host may carry its secret in.
const (
	// Header carries the secret in a header, in the clear or inside a Basic credential.
	Header = "header"
	// Query carries the secret in the address's query.
	Query = "query"
	// Body carries the secret in the request's body.
	Body = "body"
	// Cert shows the secret, a client certificate with its key in PEM form, to the host in the proxy's handshake.
	Cert = "cert"
)

// Secret is a value a host binds, its name, the sites it carries it in and the rules a request that carries it keeps to.
type Secret struct {
	// Name names the secret, which a record of its use carries in place of the value.
	Name string
	// Value is the real secret, empty while it waits to be filled in.
	Value string
	// Sites are where in a request the host takes the secret, a header by its name as header:<name>.
	Sites []string
	// Methods are the methods a request that carries the secret may use, every method where empty.
	Methods []string
	// Paths are the path globs a request that carries the secret may reach, every path where empty.
	Paths []string
	// Ports are the ports of its host a request that carries the secret may reach, every port where empty.
	Ports []int
	// Protocol is the protocol whose login carries the secret, HTTPS where it is empty.
	Protocol string
	// Exchange is the endpoint of the host whose answers hand back tokens the secret buys, none where empty.
	Exchange config.Exchange
	// Until is when the binding ends, zero for one that ends with its host.
	Until time.Time
	// SignIn marks a sign-in, whose stand-ins the proxy swaps for the real tokens its grants hold, in its headers alone.
	SignIn bool
	// Passthrough marks a sign-in whose real tokens the cage holds, which the binding's rules hold by their hashes.
	Passthrough bool
}

// maxSwapBody is the largest body the proxy reads whole to swap a secret into.
const maxSwapBody = 8 << 20

// minCore is the shortest base64 form worth masking, below which a match is likely chance.
const minCore = 12

var (
	// errBodyTooLarge reports a body too large to read whole for a secret.
	errBodyTooLarge = errors.New("body too large to carry a secret")
	// errUnreadableEncoding reports an answer whose encoding hides its content from the masking.
	errUnreadableEncoding = errors.New("answer in an encoding the proxy cannot read")
)

// swap puts each value where its marker stands, in each of the sites, and hands back the sites it put a value in, a
// header by its name in lower case. The pairs run marker, value, marker, value.
func swap(r *http.Request, sites, pairs []string) ([]string, error) {
	// Leave the request as sent while no marker is given
	if len(pairs) == 0 || slices.Contains(markersOf(pairs), "") {
		return nil, nil
	}
	rep := strings.NewReplacer(pairs...)
	markers := markersOf(pairs)
	var swapped []string
	// Look in every site given
	for _, site := range sites {
		// Swap the markers in the site's own way
		switch named, one := strings.CutPrefix(site, Header+":"); {
		case one:
			swapped = append(swapped, swapHeaders(r.Header, named, markers, rep)...)
		case site == Header:
			swapped = append(swapped, swapHeaders(r.Header, "", markers, rep)...)
		case site == Query:
			// Note the query where it holds a marker
			if containsAny(r.URL.RawQuery, markers) {
				r.URL.RawQuery = strings.NewReplacer(escaped(pairs)...).Replace(r.URL.RawQuery)
				swapped = append(swapped, Query)
			}
		case site == Body:
			found, err := swapBody(r, markers, rep)
			// Hand back a body too large to swap in
			if err != nil {
				return nil, err
			}
			// Note the body where it held a marker
			if found {
				swapped = append(swapped, Body)
			}
		}
	}
	return swapped, nil
}

// markersOf hands back the markers of the pairs.
func markersOf(pairs []string) []string {
	markers := make([]string, 0, len(pairs)/2)
	// Take every other entry, starting at the first
	for i := 0; i < len(pairs); i += 2 {
		markers = append(markers, pairs[i])
	}
	return markers
}

// escaped hands back the pairs with each value escaped for a query.
func escaped(pairs []string) []string {
	out := slices.Clone(pairs)
	// Escape every value, which follows its marker
	for i := 1; i < len(out); i += 2 {
		out[i] = url.QueryEscape(out[i])
	}
	return out
}

// containsAny reports whether the text holds one of the markers.
func containsAny(s string, markers []string) bool {
	return slices.ContainsFunc(markers, func(m string) bool { return strings.Contains(s, m) })
}

// swapHeaders swaps the markers in every value of the header the name gives, in any case, or of every header where the
// name is empty, in the clear or inside a Basic credential, and hands back the names of the headers it swapped one in,
// in lower case and in order.
func swapHeaders(h http.Header, only string, markers []string, rep *strings.Replacer) []string {
	var names []string
	// Look at every value of every header
	for name, vs := range h {
		// Pass over a header other than the one named
		if only != "" && !strings.EqualFold(name, only) {
			continue
		}
		// Swap each value on its own
		for i, v := range vs {
			vs[i] = swapHeader(v, markers, rep)
			// Note the header once where one of its values changed
			if vs[i] != v && !slices.Contains(names, Header+":"+strings.ToLower(name)) {
				names = append(names, Header+":"+strings.ToLower(name))
			}
		}
	}
	slices.Sort(names)
	return names
}

// swapHeader swaps the markers in one header value, in the clear or inside a Basic credential.
func swapHeader(v string, markers []string, rep *strings.Replacer) string {
	// Swap a marker in the clear
	if containsAny(v, markers) {
		return rep.Replace(v)
	}
	scheme, raw, ok := basicCredential(v)
	// Leave a value as sent when it holds no Basic credential with a marker
	if !ok || !containsAny(raw, markers) {
		return v
	}
	return scheme + " " + base64.StdEncoding.EncodeToString([]byte(rep.Replace(raw)))
}

// basicCredential reads a header value as a Basic credential, handing back its scheme as written and its decoded form,
// and reports whether it is one.
func basicCredential(v string) (string, string, bool) {
	scheme, blob, ok := strings.Cut(strings.TrimSpace(v), " ")
	// Pass over every other scheme
	if !ok || !strings.EqualFold(scheme, "basic") {
		return "", "", false
	}
	blob = strings.TrimSpace(blob)
	raw, err := base64.StdEncoding.DecodeString(blob + strings.Repeat("=", (4-len(blob)%4)%4))
	return scheme, string(raw), err == nil
}

// holds reports whether one of the sites of a request holds one of the markers, a header in the clear or inside a
// Basic credential, reading the body whole where a site names it.
func holds(r *http.Request, sites, markers []string) (bool, error) {
	// Look in every site given
	for _, site := range sites {
		var found bool
		var err error
		// Look for the markers in the site's own way
		switch named, one := strings.CutPrefix(site, Header+":"); {
		case one:
			found = headersHold(r.Header, named, markers)
		case site == Header:
			found = headersHold(r.Header, "", markers)
		case site == Query:
			found = containsAny(r.URL.RawQuery, markers)
		case site == Body:
			found, err = swapBody(r, markers, strings.NewReplacer())
		}
		// Report the first site that holds a marker, or a body too large to read
		if found || err != nil {
			return found, err
		}
	}
	return false, nil
}

// headersHold reports whether a value of the header the name gives, in any case, or of any header where the name is
// empty, holds one of the markers in the clear or inside a Basic credential.
func headersHold(h http.Header, only string, markers []string) bool {
	// Look at every value of every header
	for name, vs := range h {
		// Pass over a header other than the one named
		if only != "" && !strings.EqualFold(name, only) {
			continue
		}
		// Report a value that holds a marker
		if slices.ContainsFunc(vs, func(v string) bool { return headerHolds(v, markers) }) {
			return true
		}
	}
	return false
}

// headerHolds reports whether one header value holds one of the markers, in the clear or inside a Basic credential.
func headerHolds(v string, markers []string) bool {
	_, raw, basic := basicCredential(v)
	return containsAny(v, markers) || basic && containsAny(raw, markers)
}

// swapBody reads the body whole and swaps the markers in it, and reports whether the body held one.
func swapBody(r *http.Request, markers []string, rep *strings.Replacer) (bool, error) {
	// Leave an empty or encoded body as sent
	if r.Body == nil || r.Body == http.NoBody || r.Header.Get("Content-Encoding") != "" {
		return false, nil
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxSwapBody+1))
	_ = r.Body.Close()
	// Turn away a body that fails or outgrows the limit
	if err != nil || len(b) > maxSwapBody {
		return false, fmt.Errorf("%w: over %d bytes", errBodyTooLarge, maxSwapBody)
	}
	found := containsAny(string(b), markers)
	// Swap the markers where the body holds one
	if found {
		b = []byte(rep.Replace(string(b)))
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	r.ContentLength = int64(len(b))
	return found, nil
}

// secretForms lists the secret as an answer can carry it: itself, and inside any base64 that holds it. Base64 packs
// three bytes into four characters, so the secret lands on one of three alignments, and the middle of each encoding
// is fixed by the secret alone.
func secretForms(secret string) [][]byte {
	// Hand back an empty list while the secret waits for its value
	if secret == "" {
		return nil
	}
	forms := [][]byte{[]byte(secret)}
	// Encode the secret on each alignment
	for pad := range 3 {
		enc := base64.StdEncoding.EncodeToString(append(make([]byte, pad), secret...))
		start := 0
		// Drop the group the bytes before share
		if pad > 0 {
			start = 4
		}
		// Keep a core long enough to match by more than chance
		if core := enc[start : len(enc)-4]; len(core) >= minCore {
			forms = append(forms, []byte(core))
		}
	}
	return forms
}

// mask hides the secret and every token it bought in every header and the body of an answer from the host, reading the
// forms to hide afresh as the body streams, so a token bought while the answer streams stays hidden too.
func (p *Proxy) mask(resp *http.Response, host string, forms func() [][]byte) error {
	now := forms()
	// Leave the answer as sent while there is nothing to hide
	if len(now) == 0 {
		return nil
	}
	// Mask each header value
	for _, vs := range resp.Header {
		// Mask each value on its own
		for i, v := range vs {
			vs[i] = string(maskAll([]byte(v), now))
		}
	}
	// Leave a bodiless answer as sent
	if resp.Body == nil || resp.Body == http.NoBody {
		return nil
	}
	// Turn away a body in an encoding beyond the one the transport unpacks itself
	if enc := strings.ToLower(resp.Header.Get("Content-Encoding")); enc != "" && enc != "identity" {
		p.log.Warn("unmasked", "host", host, "encoding", enc)
		return fmt.Errorf("%w: %s", errUnreadableEncoding, enc)
	}
	// Mask the stream a switch of protocols opens, which stays writable for the cage
	if rwc, ok := resp.Body.(io.ReadWriteCloser); ok && resp.StatusCode == http.StatusSwitchingProtocols {
		resp.Body = switched{masker: &masker{src: rwc, formsOf: forms}, w: rwc}
		return nil
	}
	resp.Body = &masker{src: resp.Body, formsOf: forms}
	return nil
}

// switched is the stream a switch of protocols opens, masked as it reads and passed on as it writes.
type switched struct {
	*masker
	w io.Writer
}

// Write passes the cage's bytes on to the host.
func (s switched) Write(p []byte) (int, error) {
	return s.w.Write(p)
}

// maskAll replaces every form in the bytes with filler of the same length.
func maskAll(b []byte, forms [][]byte) []byte {
	// Replace each form in turn
	for _, f := range forms {
		b = bytes.ReplaceAll(b, f, bytes.Repeat([]byte("*"), len(f)))
	}
	return b
}

// masker reads a body and masks the secret in it, holding back a tail that could open a form until the next read
// shows whether it does.
type masker struct {
	src     io.ReadCloser
	formsOf func() [][]byte
	ready   []byte
	held    []byte
	err     error
	buf     [32 << 10]byte
}

// Read hands over masked bytes, reading more from the body as needed.
func (m *masker) Read(p []byte) (int, error) {
	// Read until there is something to hand over or the body ends
	for len(m.ready) == 0 {
		// Hand back the end once all is handed over
		if m.err != nil {
			return 0, m.err
		}
		n, err := m.src.Read(m.buf[:])
		forms := m.formsOf()
		data := maskAll(append(m.held, m.buf[:n]...), forms)
		keep := 0
		// Hold back a tail that could open a form while more may follow
		if err == nil {
			keep = overlap(data, forms)
		}
		m.ready, m.held, m.err = data[:len(data)-keep], data[len(data)-keep:], err
	}
	n := copy(p, m.ready)
	m.ready = m.ready[n:]
	return n, nil
}

// Close closes the body beneath.
func (m *masker) Close() error {
	return m.src.Close()
}

// overlap is the length of the longest tail of the bytes that could open one of the forms.
func overlap(b []byte, forms [][]byte) int {
	most := 0
	// Look at each form
	for _, f := range forms {
		// Take the longest tail first, which is the most that could still be held back
		for k := min(len(b), len(f)-1); k > most; k-- {
			// Keep the tail that opens the form
			if bytes.HasSuffix(b, f[:k]) {
				most = k
				break
			}
		}
	}
	return most
}
