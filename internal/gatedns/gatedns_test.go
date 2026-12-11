package gatedns_test

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/fakeip"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/gatedns"
)

// queryID is the ID every test query carries.
const queryID = 0x4f33

// hostTTL is the time to live the host's DNS gives its records.
const hostTTL = 300

// standInTTL is the time to live the gate gives the records it adds.
const standInTTL = uint32(fakeip.TTL / 1e9)

// errOutOfReach stands for a host's DNS the gate fails to reach.
var errOutOfReach = errors.New("host DNS out of reach")

// name reads a domain name in its absolute form.
func name(n string) dnsmessage.Name {
	return dnsmessage.MustNewName(strings.TrimSuffix(n, ".") + ".")
}

// pack packs a message, stopping the test on a failure.
func pack(t *testing.T, m dnsmessage.Message) []byte {
	t.Helper()
	raw, err := m.Pack()
	// Stop when the message fails to pack
	if err != nil {
		t.Fatalf("Setup: Pack = %v", err)
	}
	return raw
}

// unpack reads a message, stopping the test on a failure.
func unpack(t *testing.T, raw []byte) dnsmessage.Message {
	t.Helper()
	var m dnsmessage.Message
	// Stop when the message fails to read
	if err := m.Unpack(raw); err != nil {
		t.Fatalf("Unpack = %v", err)
	}
	return m
}

// edns is an EDNS record with the DNSSEC bit set.
func edns(t *testing.T, size uint16) dnsmessage.Resource {
	t.Helper()
	var h dnsmessage.ResourceHeader
	// Stop when the record fails to shape
	if err := h.SetEDNS0(int(size), dnsmessage.RCodeSuccess, true); err != nil {
		t.Fatalf("Setup: SetEDNS0 = %v", err)
	}
	return dnsmessage.Resource{Header: h, Body: &dnsmessage.OPTResource{}}
}

// question is the question for the name and type.
func question(n string, typ dnsmessage.Type) dnsmessage.Question {
	return dnsmessage.Question{Name: name(n), Type: typ, Class: dnsmessage.ClassINET}
}

// query builds a recursive query for the name and type, with the additional records given.
func query(t *testing.T, n string, typ dnsmessage.Type, additionals ...dnsmessage.Resource) []byte {
	t.Helper()
	return pack(t, dnsmessage.Message{
		ID: queryID, RecursionDesired: true,
		Questions:   []dnsmessage.Question{question(n, typ)},
		Additionals: additionals,
	})
}

// aRecord is an IPv4 address record for the name.
func aRecord(n string, addr netip.Addr, ttl uint32) dnsmessage.Resource {
	return dnsmessage.Resource{
		Header: dnsmessage.ResourceHeader{Name: name(n), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: ttl},
		Body:   &dnsmessage.AResource{A: addr.As4()},
	}
}

// aaaaRecord is an IPv6 address record for the name.
func aaaaRecord(n string, addr netip.Addr, ttl uint32) dnsmessage.Resource {
	return dnsmessage.Resource{
		Header: dnsmessage.ResourceHeader{Name: name(n), Type: dnsmessage.TypeAAAA, Class: dnsmessage.ClassINET, TTL: ttl},
		Body:   &dnsmessage.AAAAResource{AAAA: addr.As16()},
	}
}

// zone is what the host's DNS holds: the records and the code it answers each question with.
type zone func(q dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource)

// host is a host's DNS that answers from its zone, signs its answers as checked, and keeps every query it reads.
type host struct {
	t    *testing.T
	zone zone
	mu   sync.Mutex
	got  []dnsmessage.Question
}

// exchange answers one query from the zone.
func (h *host) exchange(_ context.Context, raw []byte) ([]byte, error) {
	q := unpack(h.t, raw)
	h.mu.Lock()
	h.got = append(h.got, q.Questions...)
	h.mu.Unlock()
	rc, answers := h.zone(q.Questions[0])
	return pack(h.t, dnsmessage.Message{
		ID: q.ID, Response: true, RecursionDesired: q.RecursionDesired, RecursionAvailable: true, AuthenticData: true, RCode: rc,
		Questions:   q.Questions,
		Answers:     answers,
		Additionals: q.Additionals,
	}), nil
}

// asked hands back every question the host's DNS read.
func (h *host) asked() []dnsmessage.Question {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]dnsmessage.Question(nil), h.got...)
}

// world is a zone that holds Address for every name, apart from AbsentName, which it lacks.
func world(q dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource) {
	addr := netip.MustParseAddr(fixture.Address)
	// Answer the absent name as missing
	if q.Name == name(fixture.AbsentName) {
		return dnsmessage.RCodeNameError, nil
	}
	// Answer an address query with the address
	if q.Type == dnsmessage.TypeA {
		return dnsmessage.RCodeSuccess, []dnsmessage.Resource{aRecord(q.Name.String(), addr, hostTTL)}
	}
	// Answer an IPv6 address query with the IPv6 address
	if q.Type == dnsmessage.TypeAAAA {
		return dnsmessage.RCodeSuccess, []dnsmessage.Resource{aaaaRecord(q.Name.String(), netip.MustParseAddr(fixture.AddressV6), hostTTL)}
	}
	return dnsmessage.RCodeSuccess, []dnsmessage.Resource{{
		Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeTXT, Class: dnsmessage.ClassINET, TTL: hostTTL},
		Body:   &dnsmessage.TXTResource{TXT: []string{fixture.Message}},
	}}
}

// ipv6Only is a zone that holds AddressV6 alone for every name.
func ipv6Only(q dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource) {
	// Answer an IPv6 address query with the IPv6 address
	if q.Type == dnsmessage.TypeAAAA {
		return dnsmessage.RCodeSuccess, []dnsmessage.Resource{aaaaRecord(q.Name.String(), netip.MustParseAddr(fixture.AddressV6), hostTTL)}
	}
	return dnsmessage.RCodeSuccess, nil
}

// gate makes answers on a fresh store of the first epoch, over a host's DNS that answers from the zone.
func gate(t *testing.T, z zone) (*gatedns.Answers, *fakeip.Store, *host) {
	t.Helper()
	s := fakeip.New(fakeip.Options{Now: func() time.Time { return fixture.Now }})
	h := &host{t: t, zone: z}
	return gatedns.New(s, h.exchange), s, h
}

// ask sends the query through the answers and reads the answer, stopping the test on a failure.
func ask(t *testing.T, a *gatedns.Answers, raw []byte) dnsmessage.Message {
	t.Helper()
	answer, err := a.Answer(t.Context(), raw)
	// Stop when the answer fails
	if err != nil {
		t.Fatalf("Answer = %v", err)
	}
	return unpack(t, answer)
}

// opts compares messages by their content: names by their text, empty sections alike, and records apart from the length
// a packed record carries.
var opts = cmp.Options{
	cmp.Comparer(func(a, b dnsmessage.Name) bool { return a.String() == b.String() }),
	cmpopts.EquateEmpty(),
	cmpopts.IgnoreFields(dnsmessage.ResourceHeader{}, "Length"),
}

// An address query the host answers gets the name's stand-in address, with the gate's lifetime and no proof of a
// checked signature.
func TestAnAddressQueryGetsTheStandIn(t *testing.T) {
	a, s, _ := gate(t, world)

	got := ask(t, a, query(t, fixture.Host, dnsmessage.TypeA))

	addr, err := s.Address(fixture.Host)
	// Stop when the store holds no address for the name
	if err != nil {
		t.Fatalf("Address = %v", err)
	}
	want := dnsmessage.Message{
		ID: queryID, Response: true, RecursionDesired: true, RecursionAvailable: true,
		Questions: []dnsmessage.Question{question(fixture.Host, dnsmessage.TypeA)},
		Answers:   []dnsmessage.Resource{aRecord(fixture.Host, addr, standInTTL)},
	}
	// Report an answer other than the stand-in
	if diff := cmp.Diff(want, got, opts); diff != "" {
		t.Errorf("answer (-want +got):\n%s", diff)
	}
}

// An address query whose host answer runs through aliases gets one stand-in for the name asked.
func TestAnAliasChainGetsOneStandIn(t *testing.T) {
	a, s, _ := gate(t, func(q dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource) {
		return dnsmessage.RCodeSuccess, []dnsmessage.Resource{
			{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeCNAME, Class: dnsmessage.ClassINET, TTL: hostTTL},
				Body:   &dnsmessage.CNAMEResource{CNAME: name(fixture.OtherHost)},
			},
			aRecord(fixture.OtherHost, netip.MustParseAddr(fixture.Address), hostTTL),
		}
	})

	got := ask(t, a, query(t, fixture.Host, dnsmessage.TypeA))

	addr, _ := s.Address(fixture.Host)
	// Report answers other than the one stand-in
	if diff := cmp.Diff([]dnsmessage.Resource{aRecord(fixture.Host, addr, standInTTL)}, got.Answers, opts); diff != "" {
		t.Errorf("answers (-want +got):\n%s", diff)
	}
}

// An address query for a name the host holds IPv6 addresses alone for gets the name's stand-in, which the host then
// reaches by name.
func TestAnIPv6OnlyNameGetsTheStandIn(t *testing.T) {
	a, s, h := gate(t, ipv6Only)

	got := ask(t, a, query(t, fixture.Host, dnsmessage.TypeA))

	addr, err := s.Address(fixture.Host)
	// Stop when the store holds no address for the name
	if err != nil {
		t.Fatalf("Address = %v", err)
	}
	want := dnsmessage.Message{
		ID: queryID, Response: true, RecursionDesired: true, RecursionAvailable: true,
		Questions: []dnsmessage.Question{question(fixture.Host, dnsmessage.TypeA)},
		Answers:   []dnsmessage.Resource{aRecord(fixture.Host, addr, standInTTL)},
	}
	// Report an answer other than the stand-in
	if diff := cmp.Diff(want, got, opts); diff != "" {
		t.Errorf("answer (-want +got):\n%s", diff)
	}
	asked := []dnsmessage.Question{question(fixture.Host, dnsmessage.TypeA), question(fixture.Host, dnsmessage.TypeAAAA)}
	// Report a host's DNS asked other than for both address types
	if diff := cmp.Diff(asked, h.asked(), opts); diff != "" {
		t.Errorf("host asked (-want +got):\n%s", diff)
	}
}

// A name the host holds neither address type for keeps the host's missing name or empty answer, and the gate asks
// for IPv6 addresses only where the name exists.
func TestANameWithoutAddressesKeepsTheHostsAnswer(t *testing.T) {
	cases := map[string]struct {
		rcode dnsmessage.RCode
		asked []dnsmessage.Type
	}{
		"missing name": {rcode: dnsmessage.RCodeNameError, asked: []dnsmessage.Type{dnsmessage.TypeA}},
		"no data":      {rcode: dnsmessage.RCodeSuccess, asked: []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA}},
	}
	// Ask through every negative answer in turn
	for label, c := range cases {
		t.Run(label, func(t *testing.T) {
			z := func(dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource) { return c.rcode, nil }
			a, s, h := gate(t, z)
			raw := query(t, fixture.Host, dnsmessage.TypeA)
			want, _ := (&host{t: t, zone: z}).exchange(t.Context(), raw)

			got, err := a.Answer(t.Context(), raw)

			// Report an answer other than the host's
			if err != nil || string(got) != string(want) {
				t.Errorf("Answer = %v, %v, want the host's %v", unpack(t, got), err, unpack(t, want))
			}
			var asked []dnsmessage.Question
			// Name every question the host's DNS should read
			for _, typ := range c.asked {
				asked = append(asked, question(fixture.Host, typ))
			}
			// Report a host's DNS asked other than the want
			if diff := cmp.Diff(asked, h.asked(), opts); diff != "" {
				t.Errorf("host asked (-want +got):\n%s", diff)
			}
			// Report an address taken for a name that holds none
			if next, _ := s.Address(fixture.OtherHost); next != fakeip.Gate.Next() {
				t.Errorf("next address %v, want %v, the window's first", next, fakeip.Gate.Next())
			}
		})
	}
}

// An address query fails where the host's DNS falls out of reach while the gate asks it for IPv6 addresses.
func TestAnIPv6LookupOutOfReachFailsTheQuery(t *testing.T) {
	h := &host{t: t, zone: func(dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource) {
		return dnsmessage.RCodeSuccess, nil
	}}
	a := gatedns.New(fakeip.New(fakeip.Options{}), func(ctx context.Context, raw []byte) ([]byte, error) {
		// Fail every query after the first
		if len(h.asked()) > 0 {
			return nil, errOutOfReach
		}
		return h.exchange(ctx, raw)
	})

	_, err := a.Answer(t.Context(), query(t, fixture.Host, dnsmessage.TypeA))

	// Report an error other than the host's
	if !errors.Is(err, errOutOfReach) {
		t.Errorf("Answer = %v, want %v", err, errOutOfReach)
	}
}

// Every answer that settles nothing keeps the host's answer, and takes no address from the store.
func TestAnAnswerThatSettlesNothingStaysTheHosts(t *testing.T) {
	cases := map[string]zone{
		"missing name": func(dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource) {
			return dnsmessage.RCodeNameError, nil
		},
		"no address": func(dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource) {
			return dnsmessage.RCodeSuccess, nil
		},
		"server failure": func(dnsmessage.Question) (dnsmessage.RCode, []dnsmessage.Resource) {
			return dnsmessage.RCodeServerFailure, nil
		},
	}
	// Ask through every host answer in turn
	for label, z := range cases {
		t.Run(label, func(t *testing.T) {
			a, s, h := gate(t, z)
			raw := query(t, fixture.Host, dnsmessage.TypeA)
			want, _ := h.exchange(t.Context(), raw)

			got, err := a.Answer(t.Context(), raw)

			// Report an answer other than the host's
			if err != nil || string(got) != string(want) {
				t.Errorf("Answer = %v, %v, want the host's %v", unpack(t, got), err, unpack(t, want))
			}
			// Report an address taken for a name that holds none
			if next, _ := s.Address(fixture.OtherHost); next != fakeip.Gate.Next() {
				t.Errorf("next address %v, want %v, the window's first", next, fakeip.Gate.Next())
			}
		})
	}
}

// IPv6 address and service binding queries the host answers come back empty, so no hint leads around the stand-in.
func TestIPv6AndServiceBindingQueriesComeBackEmpty(t *testing.T) {
	// Ask each type in turn
	for _, typ := range []dnsmessage.Type{dnsmessage.TypeAAAA, dnsmessage.TypeHTTPS, dnsmessage.TypeSVCB} {
		t.Run(typ.String(), func(t *testing.T) {
			a, _, h := gate(t, world)

			got := ask(t, a, query(t, fixture.Host, typ))

			want := dnsmessage.Message{
				ID: queryID, Response: true, RecursionDesired: true, RecursionAvailable: true,
				Questions: []dnsmessage.Question{question(fixture.Host, typ)},
			}
			// Report an answer that carries records
			if diff := cmp.Diff(want, got, opts); diff != "" {
				t.Errorf("answer (-want +got):\n%s", diff)
			}
			// Report a host's DNS that missed the query
			if diff := cmp.Diff([]dnsmessage.Question{question(fixture.Host, typ)}, h.asked(), opts); diff != "" {
				t.Errorf("host asked (-want +got):\n%s", diff)
			}
		})
	}
}

// An IPv6 address query for a missing name keeps the host's missing name.
func TestAnIPv6QueryForAMissingNameStaysMissing(t *testing.T) {
	a, _, _ := gate(t, world)

	got := ask(t, a, query(t, fixture.AbsentName, dnsmessage.TypeAAAA))

	// Report a missing name turned into an empty answer
	if got.RCode != dnsmessage.RCodeNameError {
		t.Errorf("code %v, want %v", got.RCode, dnsmessage.RCodeNameError)
	}
}

// Every other type keeps the host's answer.
func TestOtherTypesKeepTheHostsAnswer(t *testing.T) {
	a, _, h := gate(t, world)
	raw := query(t, fixture.Host, dnsmessage.TypeTXT)
	want, _ := h.exchange(t.Context(), raw)

	got, err := a.Answer(t.Context(), raw)

	// Report an answer other than the host's
	if err != nil || string(got) != string(want) {
		t.Errorf("Answer = %v, %v, want the host's %v", unpack(t, got), err, unpack(t, want))
	}
}

// localhost and the names below it keep the host's real answer, while a name that merely starts with it gets a
// stand-in.
func TestLocalhostKeepsItsRealAnswer(t *testing.T) {
	cases := map[string]bool{
		"localhost":                 true,
		"LOCALHOST.":                true,
		"app.localhost":             true,
		"localhost." + fixture.Host: false,
		"notlocalhost":              false,
		fixture.Subdomain:           false,
	}
	// Ask for every name in turn
	for n, keeps := range cases {
		t.Run(n, func(t *testing.T) {
			a, _, h := gate(t, world)
			raw := query(t, n, dnsmessage.TypeA)
			want, _ := h.exchange(t.Context(), raw)

			got, err := a.Answer(t.Context(), raw)

			// Report an answer whose being the host's differs from the want
			if err != nil || (string(got) == string(want)) != keeps {
				t.Errorf("Answer = %v, %v, host's answer kept %v", unpack(t, got), err, keeps)
			}
		})
	}
}

// A reverse query for a stand-in address names its host from the store, without asking the host's DNS.
func TestAReverseQueryNamesTheStandInsHost(t *testing.T) {
	a, s, h := gate(t, world)
	addr, err := s.Address(fixture.Host)
	// Stop when the store holds no address for the name
	if err != nil {
		t.Fatalf("Setup: Address = %v", err)
	}
	reverse := reverseName(addr)

	got := ask(t, a, query(t, reverse, dnsmessage.TypePTR))

	want := []dnsmessage.Resource{{
		Header: dnsmessage.ResourceHeader{Name: name(reverse), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET, TTL: standInTTL},
		Body:   &dnsmessage.PTRResource{PTR: name(fixture.Host)},
	}}
	// Report answers other than the host's name
	if diff := cmp.Diff(want, got.Answers, opts); diff != "" || got.RCode != dnsmessage.RCodeSuccess {
		t.Errorf("code %v, answers (-want +got):\n%s", got.RCode, diff)
	}
	// Report a query the host's DNS saw
	if asked := h.asked(); len(asked) != 0 {
		t.Errorf("host asked %v, want nothing", asked)
	}
}

// A reverse query for a stand-in address the store holds no name for is missing.
func TestAReverseQueryForAnUnknownStandInIsMissing(t *testing.T) {
	a, _, _ := gate(t, world)

	got := ask(t, a, query(t, reverseName(fakeip.Gate.Next()), dnsmessage.TypePTR, edns(t, 4096)))

	// Report a code other than a missing name, or an answer without the gate's EDNS record
	if got.RCode != dnsmessage.RCodeNameError || len(got.Additionals) != 1 {
		t.Errorf("answer %v, want a missing name with one EDNS record", got)
	}
}

// A reverse query for an address outside the range goes to the host's DNS.
func TestAReverseQueryOutsideTheRangeGoesToTheHost(t *testing.T) {
	a, _, h := gate(t, world)
	reverse := reverseName(netip.MustParseAddr(fixture.Address))

	ask(t, a, query(t, reverse, dnsmessage.TypePTR))

	// Report a host's DNS that missed the query
	if diff := cmp.Diff([]dnsmessage.Question{question(reverse, dnsmessage.TypePTR)}, h.asked(), opts); diff != "" {
		t.Errorf("host asked (-want +got):\n%s", diff)
	}
}

// An address query fails while the store has no address to spare.
func TestAnAddressQueryFailsWhileTheStoreRunsOut(t *testing.T) {
	a, s, _ := gate(t, world)
	// Give a name to every address the store has
	for i := 0; ; i++ {
		// Stop once the store runs out
		if _, err := s.Address(fmt.Sprintf("n%d.%s", i, fixture.OtherHost)); err != nil {
			break
		}
	}

	got := ask(t, a, query(t, fixture.Host, dnsmessage.TypeA, edns(t, 4096)))

	// Report a code other than a server failure, or answers that leak through
	if got.RCode != dnsmessage.RCodeServerFailure || len(got.Answers) != 0 || len(got.Additionals) != 1 {
		t.Errorf("answer %v, want a server failure with one EDNS record", got)
	}
}

// An EDNS query's stand-in answer carries the host's EDNS record over.
func TestAStandInAnswerCarriesTheEDNSRecord(t *testing.T) {
	a, _, _ := gate(t, world)
	opt := edns(t, 4096)

	got := ask(t, a, query(t, fixture.Host, dnsmessage.TypeA, opt))

	// Report an EDNS record other than the host's
	if diff := cmp.Diff([]dnsmessage.Resource{opt}, got.Additionals, opts); diff != "" {
		t.Errorf("additionals (-want +got):\n%s", diff)
	}
}

// A message the gate reads no single question in goes to the host's DNS as it is.
func TestAMessageWithoutOneQuestionGoesToTheHost(t *testing.T) {
	var forwarded []byte
	a := gatedns.New(fakeip.New(fakeip.Options{}), func(_ context.Context, raw []byte) ([]byte, error) {
		forwarded = raw
		return raw, nil
	})
	raw := pack(t, dnsmessage.Message{ID: queryID})

	got, err := a.Answer(t.Context(), raw)

	// Report a message changed on its way, or an answer other than the host's
	if err != nil || string(forwarded) != string(raw) || string(got) != string(raw) {
		t.Errorf("forwarded %x and answered %x, %v, want %x both times", forwarded, got, err, raw)
	}
}

// A host's DNS out of reach fails the query.
func TestAHostOutOfReachFailsTheQuery(t *testing.T) {
	a := gatedns.New(fakeip.New(fakeip.Options{}), func(context.Context, []byte) ([]byte, error) {
		return nil, errOutOfReach
	})

	_, err := a.Answer(t.Context(), query(t, fixture.Host, dnsmessage.TypeA))

	// Report an error other than the host's
	if !errors.Is(err, errOutOfReach) {
		t.Errorf("Answer = %v, want %v", err, errOutOfReach)
	}
}

// reverseName is the reverse name of an IPv4 address.
func reverseName(addr netip.Addr) string {
	b := addr.As4()
	return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa", b[3], b[2], b[1], b[0])
}
