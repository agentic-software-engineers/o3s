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
	// FlowPort is the port of the listener every captured UDP flow's first datagram reaches.
	FlowPort = 15002
	// DNSPort is the port of the capture's DNS server on the gate's address.
	DNSPort = 53
	// Link is the dummy link that holds the gate's address and the namespace's default route, so every flow bound
	// out of the namespace leads through it.
	Link = "o3s0"
	// Mark marks a UDP datagram the namespace sends out, so policy routing turns it back in through loopback, where
	// the capture's listener takes it.
	Mark = 0x6f33
	// Table is the routing table the marked datagrams take, whose one route delivers every address locally.
	Table = 0x6f33
)

// rulesTemplate is the capture's own nftables table: every TCP flow, UDP flow and DNS query whose route leads out the
// capture's link goes to the capture, whether the namespace sends it or routes it from a container on one of its
// bridges. TCP and DNS are redirected to the capture's listeners. A UDP datagram keeps its destination and reaches the
// capture's listener through the kernel's transparent proxy, the datagrams the namespace sends marked on their way
// out and turned back in through loopback by policy routing. Traffic to the namespace itself and to its containers
// keeps its own route. The table is flushed and filled in one transaction, so a capture that starts again replaces its
// rules whole.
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
	chain steer {
		type route hook output priority mangle; policy accept;
		oifname != "{{.Link}}" return
		udp dport 53 return
		meta l4proto udp meta mark set {{.Mark}}
	}
	chain divert {
		type filter hook prerouting priority mangle; policy accept;
		udp dport 53 return
		meta mark {{.Mark}} meta l4proto udp tproxy to :{{.Flow}}
		fib daddr oifname != "{{.Link}}" return
		meta l4proto udp meta mark set {{.Mark}} tproxy to :{{.Flow}}
	}
}
`))

// Rules renders the capture's nftables table as nft reads it.
func Rules() []byte {
	var b bytes.Buffer
	_ = rulesTemplate.Execute(&b, struct {
		DNS    string
		Flow   string
		Link   string
		Mark   string
		Stream string
	}{netip.AddrPortFrom(fakeip.Gate, DNSPort).String(), strconv.Itoa(FlowPort), Link, "0x" + strconv.FormatUint(Mark, 16), strconv.Itoa(StreamPort)})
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
