package capture

import (
	"bytes"
	"context"
	"net/netip"
	"os/exec"
	"strconv"
	"text/template"

	"github.com/agentic-software-engineers/o3s/internal/fakeip"
)

// Where the capture serves inside the namespace.
const (
	// StreamPort is the port of the listener every captured TCP flow reaches.
	StreamPort = 15001
	// DNSPort is the port of the capture's DNS server on the gate's address.
	DNSPort = 53
	// Link is the dummy link that holds the gate's address and the namespace's default route, so every flow bound
	// out of the namespace leads through it.
	Link = "o3s0"
)

// rulesTemplate is the capture's own nftables table: every TCP flow and DNS query whose route leads out the capture's
// link goes to the capture, whether the namespace sends it or routes it from a container on one of its bridges.
// Traffic to the namespace itself and to its containers keeps its own route. The table is flushed and filled in one
// transaction, so a capture that starts again replaces its rules whole.
var rulesTemplate = template.Must(template.New("rules").Parse(`add table ip o3s_capture
flush table ip o3s_capture
table ip o3s_capture {
	chain output {
		type nat hook output priority dstnat - 10; policy accept;
		oifname != "{{.Link}}" return
		meta l4proto { tcp, udp } th dport 53 dnat to {{.DNS}}
		meta l4proto tcp redirect to :{{.Stream}}
	}
	chain prerouting {
		type nat hook prerouting priority dstnat - 10; policy accept;
		fib daddr oifname != "{{.Link}}" return
		meta l4proto { tcp, udp } th dport 53 dnat to {{.DNS}}
		meta l4proto tcp redirect to :{{.Stream}}
	}
}
`))

// Rules renders the capture's nftables table as nft reads it.
func Rules() []byte {
	var b bytes.Buffer
	_ = rulesTemplate.Execute(&b, struct {
		DNS    string
		Link   string
		Stream string
	}{netip.AddrPortFrom(fakeip.Gate, DNSPort).String(), Link, strconv.Itoa(StreamPort)})
	return b.Bytes()
}

// Apply loads the capture's table into the namespace in one transaction.
func Apply(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = bytes.NewReader(Rules())
	out, err := cmd.CombinedOutput()
	// Name what nft printed along with its failure
	if err != nil {
		return &applyError{err: err, out: bytes.TrimSpace(out)}
	}
	return nil
}

// applyError is a table nft turned away, with what it printed.
type applyError struct {
	err error
	out []byte
}

// Error names the failure and what nft printed.
func (e *applyError) Error() string {
	return "nft -f: " + e.err.Error() + ": " + string(e.out)
}

// Unwrap hands back the failure itself.
func (e *applyError) Unwrap() error {
	return e.err
}
