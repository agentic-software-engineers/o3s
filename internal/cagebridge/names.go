package cagebridge

import (
	"net"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

// Names answers the queries for names the bridge holds itself, and hands back false for every other name.
type Names func(q []byte, from net.Addr) ([]byte, bool)

// answer hands back the bridge's own answer to the query, and false for a query the socket answers.
func (n Names) answer(q []byte, from net.Addr) ([]byte, bool) {
	// Hand every query to the socket where the bridge answers none itself
	if n == nil {
		return nil, false
	}
	return n(q, from)
}

// ProxyName answers the queries for the proxy's name. An address query gets the cage's own address on the network the
// asker sits on, as facing reads it, so the name leads to the proxy from the cage and from every container inside it.
// Any other record type gets an empty answer, so a resolver takes the address alone.
func ProxyName(name string, facing func(net.IP) (net.IP, bool)) Names {
	fqdn := strings.ToLower(strings.TrimSuffix(name, ".") + ".")
	return func(q []byte, from net.Addr) ([]byte, bool) {
		var p dnsmessage.Parser
		h, err := p.Start(q)
		// Pass on a query whose header fails to parse
		if err != nil {
			return nil, false
		}
		question, err := p.Question()
		// Pass on a query for another name
		if err != nil || strings.ToLower(question.Name.String()) != fqdn {
			return nil, false
		}
		udp, ok := from.(*net.UDPAddr)
		// Pass on a query whose asker names no IP address
		if !ok {
			return nil, false
		}
		at, ok := facing(udp.IP)
		// Pass on a query from a network the cage holds no address on
		if !ok {
			return nil, false
		}
		b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: h.ID, Response: true, Authoritative: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true})
		_ = b.StartQuestions()
		_ = b.Question(question)
		// Answer an address query with the facing address
		if v4 := at.To4(); question.Type == dnsmessage.TypeA && v4 != nil {
			_ = b.StartAnswers()
			_ = b.AResource(dnsmessage.ResourceHeader{Name: question.Name, Class: dnsmessage.ClassINET, TTL: 60}, dnsmessage.AResource{A: [4]byte(v4)})
		}
		a, err := b.Finish()
		return a, err == nil
	}
}

// Facing hands back the cage's own address on the network that holds the IP.
func Facing(ip net.IP) (net.IP, bool) {
	addrs, err := net.InterfaceAddrs()
	// Pass on the name where the cage's addresses fail to read
	if err != nil {
		return nil, false
	}
	return facingIn(addrs, ip)
}

// facingIn hands back the address among the ones given whose network holds the IP.
func facingIn(addrs []net.Addr, ip net.IP) (net.IP, bool) {
	// Look for the network that holds the IP
	for _, a := range addrs {
		// Take the address of the network that holds the IP
		if n, ok := a.(*net.IPNet); ok && n.Contains(ip) {
			return n.IP, true
		}
	}
	return nil, false
}
