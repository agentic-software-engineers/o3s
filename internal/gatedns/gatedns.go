// Package gatedns answers the names asked inside the gate. Every query goes to the host's DNS first, which keeps the
// allowlist, the missing names and the audit there, and the gate then turns each address it learns into a stand-in
// address from its store, so a flow to that address names the host it was meant for.
package gatedns

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/fakeip"
)

// ednsSize is the message size the gate's own EDNS record names.
const ednsSize = 1232

// reverseZone is the zone that holds the reverse names of IPv4 addresses.
const reverseZone = ".in-addr.arpa."

// realNames are the names that keep the host's real answer, each with every name below it: localhost stays on the
// loopback inside the gate's namespace.
var realNames = []string{
	"localhost",
}

// emptied are the types the gate answers as empty where the host answers them: IPv6 addresses, which lead around the
// IPv4 stand-in, and service bindings, whose address hints, encrypted hello keys and protocol lists do.
var emptied = []dnsmessage.Type{
	dnsmessage.TypeAAAA,
	dnsmessage.TypeHTTPS,
	dnsmessage.TypeSVCB,
}

// Exchange asks the host's DNS one query and hands back its answer.
type Exchange func(ctx context.Context, query []byte) ([]byte, error)

// Answers answers the gate's queries from the host's DNS and the store.
type Answers struct {
	store *fakeip.Store
	host  Exchange
}

// New makes the answers on the store, asking the host's DNS through the exchange.
func New(store *fakeip.Store, host Exchange) *Answers {
	return &Answers{store: store, host: host}
}

// Answer hands back the answer to one query, and an error where the host's DNS stays out of reach.
//
// An address query for a name the host holds an IPv4 or IPv6 address for gets the name's stand-in address. IPv6
// address and service binding queries the host answers come back empty, so a client takes the IPv4 stand-in alone and
// finds no hints that lead around it. A reverse query for a stand-in address names its host from the store, and every
// other query keeps the host's answer.
func (a *Answers) Answer(ctx context.Context, query []byte) ([]byte, error) {
	q, ok := parse(query)
	// Hand a message the gate reads no single question in to the host as it is
	if !ok {
		return a.host(ctx, query)
	}
	// Answer a reverse query for a stand-in address from the store, which alone knows it
	if addr, ok := reverse(q.question.Name.String()); ok && q.question.Type == dnsmessage.TypePTR && a.store.Contains(addr) {
		return a.pointer(q, addr), nil
	}
	answer, err := a.host(ctx, query)
	// Hand back a host's DNS out of reach
	if err != nil {
		return nil, err
	}
	reply, ok := parse(answer)
	// Keep a host's answer that settles nothing, one outside the internet class, or one for a name that keeps its real
	// answer
	if !ok || reply.header.RCode != dnsmessage.RCodeSuccess || q.question.Class != dnsmessage.ClassINET ||
		keepsReal(q.question.Name.String()) {
		return answer, nil
	}
	// Answer an address query with the name's stand-in
	if q.question.Type == dnsmessage.TypeA {
		return a.address(ctx, q, reply, answer)
	}
	// Answer the types whose records lead around the stand-in as empty
	if slices.Contains(emptied, q.question.Type) {
		return reply.build(q.question, nil), nil
	}
	return answer, nil
}

// address answers an address query with the name's stand-in address where the host holds an address of either type
// for it, keeps the host's empty answer where it holds none, and fails where the store runs out.
func (a *Answers) address(ctx context.Context, q, reply message, answer []byte) ([]byte, error) {
	held, err := a.holdsAddress(ctx, q, reply)
	// Hand back a host's DNS out of reach
	if err != nil {
		return nil, err
	}
	// Keep the host's answer for a name it holds no address for
	if !held {
		return answer, nil
	}
	addr, err := a.store.Address(q.question.Name.String())
	// Fail the query while the store has no address to spare
	if err != nil {
		return q.own(dnsmessage.RCodeServerFailure, nil), nil
	}
	return reply.build(q.question, func(b *dnsmessage.Builder) error {
		return b.AResource(header(q.question.Name), dnsmessage.AResource{A: addr.As4()})
	}), nil
}

// holdsAddress reports whether the host holds an address of either type for the name. The gate connects to a name by
// the name alone, so the host reaches a name with IPv6 addresses alone as well, and an answer without IPv4 addresses
// leads to a query for IPv6 addresses through the host's DNS.
func (a *Answers) holdsAddress(ctx context.Context, q, reply message) (bool, error) {
	// Settle on the IPv4 addresses the host's answer holds
	if reply.answered {
		return true, nil
	}
	question := q.question
	question.Type = dnsmessage.TypeAAAA
	answer, err := a.host(ctx, compose(q.header, question, nil, q.opt))
	// Hand back a host's DNS out of reach
	if err != nil {
		return false, err
	}
	ipv6, ok := parse(answer)
	return ok && ipv6.header.RCode == dnsmessage.RCodeSuccess && ipv6.answered, nil
}

// pointer answers a reverse query for a stand-in address with the name it stands for, or as missing where it stands
// for none.
func (a *Answers) pointer(q message, addr netip.Addr) []byte {
	name, err := a.store.Name(addr)
	// Answer an address the store holds no name for as missing
	if err != nil {
		return q.own(dnsmessage.RCodeNameError, nil)
	}
	target, err := dnsmessage.NewName(name + ".")
	// Answer a name too long to carry as missing
	if err != nil {
		return q.own(dnsmessage.RCodeNameError, nil)
	}
	return q.own(dnsmessage.RCodeSuccess, func(b *dnsmessage.Builder) error {
		return b.PTRResource(header(q.question.Name), dnsmessage.PTRResource{PTR: target})
	})
}

// header is the header of a record the gate adds, which lives as long as the store allows.
func header(name dnsmessage.Name) dnsmessage.ResourceHeader {
	return dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: uint32(fakeip.TTL.Seconds())}
}

// keepsReal reports whether a name keeps the host's real answer.
func keepsReal(name string) bool {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	return slices.ContainsFunc(realNames, func(r string) bool { return name == r || strings.HasSuffix(name, "."+r) })
}

// reverse reads the IPv4 address a reverse name stands for.
func reverse(name string) (netip.Addr, bool) {
	labels, ok := strings.CutSuffix(strings.ToLower(name), reverseZone)
	// Pass over a name outside the IPv4 reverse zone
	if !ok {
		return netip.Addr{}, false
	}
	parts := strings.Split(labels, ".")
	// Pass over a name that holds no full address
	if len(parts) != 4 {
		return netip.Addr{}, false
	}
	var a [4]byte
	// Read the address's bytes, which the name lists last first
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 8)
		// Pass over a label that holds no byte
		if err != nil {
			return netip.Addr{}, false
		}
		a[3-i] = byte(n)
	}
	return netip.AddrFrom4(a), true
}

// message is what the gate reads of a query or an answer.
type message struct {
	header   dnsmessage.Header
	question dnsmessage.Question
	answered bool
	opt      *dnsmessage.Resource
}

// parse reads a message with exactly one question, noting whether its answer holds a record of the type the question
// asks and keeping its EDNS record, and reports false for any other.
func parse(raw []byte) (message, bool) {
	var p dnsmessage.Parser
	h, err := p.Start(raw)
	// Pass over a message whose header fails to parse
	if err != nil {
		return message{}, false
	}
	questions, err := p.AllQuestions()
	// Pass over a message without exactly one question
	if err != nil || len(questions) != 1 {
		return message{}, false
	}
	m := message{header: h, question: questions[0]}
	answers, err := p.AllAnswers()
	// Pass over a message whose answers fail to parse
	if err != nil {
		return message{}, false
	}
	m.answered = slices.ContainsFunc(answers, func(r dnsmessage.Resource) bool { return r.Header.Type == m.question.Type })
	// Pass over a message whose authorities fail to parse
	if err := p.SkipAllAuthorities(); err != nil {
		return message{}, false
	}
	additionals, err := p.AllAdditionals()
	// Pass over a message whose additionals fail to parse
	if err != nil {
		return message{}, false
	}
	// Keep the EDNS record among the additionals
	if i := slices.IndexFunc(additionals, func(r dnsmessage.Resource) bool { return r.Header.Type == dnsmessage.TypeOPT }); i >= 0 {
		m.opt = &additionals[i]
	}
	return m, true
}

// build makes the gate's answer out of the host's: its header without the proof of a checked signature, which the
// gate's own records lack, the question, the records the function adds, and the host's EDNS record.
func (m message) build(question dnsmessage.Question, add func(*dnsmessage.Builder) error) []byte {
	h := m.header
	h.AuthenticData = false
	return compose(h, question, add, m.opt)
}

// own makes the gate's own answer to a query: the code, the question, the records the function adds, and an EDNS
// record of the gate's where the query carried one.
func (m message) own(rc dnsmessage.RCode, add func(*dnsmessage.Builder) error) []byte {
	var opt *dnsmessage.Resource
	// Answer an EDNS query with an EDNS record of the gate's own
	if m.opt != nil {
		var rh dnsmessage.ResourceHeader
		_ = rh.SetEDNS0(ednsSize, dnsmessage.RCodeSuccess, m.opt.Header.DNSSECAllowed())
		opt = &dnsmessage.Resource{Header: rh, Body: &dnsmessage.OPTResource{}}
	}
	return compose(dnsmessage.Header{
		ID:                 m.header.ID,
		Response:           true,
		OpCode:             m.header.OpCode,
		RecursionDesired:   m.header.RecursionDesired,
		RecursionAvailable: true,
		RCode:              rc,
	}, m.question, add, opt)
}

// compose packs a message of the header, the question, the records the function adds and the EDNS record.
func compose(h dnsmessage.Header, question dnsmessage.Question, add func(*dnsmessage.Builder) error, opt *dnsmessage.Resource) []byte {
	b := dnsmessage.NewBuilder(nil, h)
	b.EnableCompression()
	_ = b.StartQuestions()
	_ = b.Question(question)
	_ = b.StartAnswers()
	// Add the records the answer carries
	if add != nil {
		_ = add(&b)
	}
	_ = b.StartAdditionals()
	// Carry the EDNS record over
	if opt != nil {
		_ = b.OPTResource(opt.Header, *opt.Body.(*dnsmessage.OPTResource))
	}
	msg, _ := b.Finish()
	return msg
}
