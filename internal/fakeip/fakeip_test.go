package fakeip_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fakeip"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// windowSize is how many addresses one window spans.
const windowSize = 1 << 12

// clock is a clock a test moves by hand.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

// read hands back the clock's moment.
func (c *clock) read() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// advance moves the clock on by the span.
func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// aStore makes a store for the epoch on a clock the test moves.
func aStore(epoch uint32) (*fakeip.Store, *clock) {
	c := &clock{now: fixture.Now}
	return fakeip.New(fakeip.Options{Epoch: epoch, Now: c.read}), c
}

// nameOf hands back the i-th of a set of apart names below Host.
func nameOf(i int) string {
	return nameIn(fixture.Host, i)
}

// nameIn hands back the i-th of a set of apart names below the domain.
func nameIn(domain string, i int) string {
	return fmt.Sprintf("n%d.%s", i, domain)
}

// fill gives names below Host to every address the store has to spare and hands back the addresses in the order they
// came.
func fill(t *testing.T, s *fakeip.Store) []netip.Addr {
	t.Helper()
	return fillIn(t, s, fixture.Host)
}

// fillIn gives names below the domain to every address the store has to spare and hands back the addresses in the
// order they came.
func fillIn(t *testing.T, s *fakeip.Store, domain string) []netip.Addr {
	t.Helper()
	var out []netip.Addr
	// Ask for new names until the store runs out
	for i := 0; ; i++ {
		addr, err := s.Address(nameIn(domain, i))
		// Stop once the store runs out
		if errors.Is(err, fakeip.ErrExhausted) {
			return out
		}
		// Stop at any other failure
		if err != nil {
			t.Fatalf("Setup: Address(%s) = %v", nameIn(domain, i), err)
		}
		out = append(out, addr)
	}
}

// address hands back the name's address, stopping the test on a failure.
func address(t *testing.T, s *fakeip.Store, name string) netip.Addr {
	t.Helper()
	addr, err := s.Address(name)
	// Stop when the store hands out no address
	if err != nil {
		t.Fatalf("Address(%s) = %v", name, err)
	}
	return addr
}

// A name keeps its address on every lookup, whatever its case and closing dot.
func TestANameKeepsItsAddress(t *testing.T) {
	s, _ := aStore(0)
	first := address(t, s, fixture.Host)

	again := []netip.Addr{address(t, s, fixture.Host), address(t, s, strings.ToUpper(fixture.Host)), address(t, s, fixture.Host+".")}

	// Report a lookup that hands out another address
	if diff := cmp.Diff([]netip.Addr{first, first, first}, again, cmp.Comparer(func(a, b netip.Addr) bool { return a == b })); diff != "" {
		t.Errorf("addresses of %s (-want +got):\n%s", fixture.Host, diff)
	}
}

// Apart names take apart addresses inside the range.
func TestNamesTakeApartAddresses(t *testing.T) {
	s, _ := aStore(0)

	host, other := address(t, s, fixture.Host), address(t, s, fixture.OtherHost)

	// Report two names sharing an address, or an address outside the range
	if host == other || !fakeip.Range.Contains(host) || !fakeip.Range.Contains(other) {
		t.Errorf("addresses %v and %v, want two apart ones in %v", host, other, fakeip.Range)
	}
}

// The window of the first epoch starts past the range's network address and the gate's own.
func TestTheGateAddressStaysOutOfThePool(t *testing.T) {
	s, _ := aStore(0)

	addrs := fill(t, s)

	// Report a window that hands out more or fewer addresses than it holds
	if len(addrs) != windowSize-2 {
		t.Errorf("window handed out %d addresses, want %d", len(addrs), windowSize-2)
	}
	// Report a window that hands out the gate's address or the network's own
	if addrs[0] != fakeip.Gate.Next() {
		t.Errorf("first address %v, want %v, past the gate's %v", addrs[0], fakeip.Gate.Next(), fakeip.Gate)
	}
}

// The last window keeps the range's broadcast address out of the pool.
func TestTheLastWindowLeavesOutTheBroadcast(t *testing.T) {
	s, _ := aStore(31)

	addrs := fill(t, s)

	// Report a window that hands out the broadcast address
	if got := addrs[len(addrs)-1]; len(addrs) != windowSize-1 || got != netip.MustParseAddr("198.19.255.254") {
		t.Errorf("window handed out %d addresses up to %v, want %d up to 198.19.255.254", len(addrs), got, windowSize-1)
	}
}

// An address leads back to its name, for a reverse lookup and for a flow.
func TestAnAddressLeadsBackToItsName(t *testing.T) {
	s, _ := aStore(0)
	addr := address(t, s, fixture.Host)

	name, err := s.Name(addr)
	flow, ferr := s.Open(addr)

	// Report a reverse lookup that fails or names another host
	if err != nil || name != fixture.Host {
		t.Errorf("Name(%v) = %q, %v, want %q", addr, name, err, fixture.Host)
	}
	// Report a flow that fails to open or names another host
	if ferr != nil || flow.Name() != fixture.Host {
		t.Fatalf("Open(%v) = %v, want a flow to %q", addr, ferr, fixture.Host)
	}
	flow.Close()
}

// An address inside the live window that no name holds is unknown.
func TestAnAddressNoNameHoldsIsUnknown(t *testing.T) {
	s, _ := aStore(0)
	addr := address(t, s, fixture.Host).Next()

	_, err := s.Open(addr)

	// Report an address that opens a flow or fails for another reason
	if !errors.Is(err, fakeip.ErrUnknown) {
		t.Errorf("Open(%v) = %v, want %v", addr, err, fakeip.ErrUnknown)
	}
}

// An address a client kept from the start before lies outside the live window and reads as stale.
func TestAnAddressFromAnEarlierStartIsStale(t *testing.T) {
	before, _ := aStore(0)
	kept := address(t, before, fixture.Host)
	after, _ := aStore(1)
	address(t, after, fixture.Host)

	_, nerr := after.Name(kept)
	_, ferr := after.Open(kept)

	// Report a stale address that names a host
	if !errors.Is(nerr, fakeip.ErrStale) || !errors.Is(ferr, fakeip.ErrStale) {
		t.Errorf("Name and Open of %v = %v and %v, want %v", kept, nerr, ferr, fakeip.ErrStale)
	}
}

// Consecutive starts hand out addresses from apart windows, and every window lies inside the range.
func TestConsecutiveStartsTakeApartWindows(t *testing.T) {
	seen := map[netip.Addr]uint32{}

	// Take the first address of every epoch across all windows
	for epoch := range uint32(32) {
		s, _ := aStore(epoch)
		addr := address(t, s, fixture.Host)

		// Report an address outside the range, or one an earlier epoch handed out
		if prev, ok := seen[addr]; ok || !fakeip.Range.Contains(addr) {
			t.Errorf("epoch %d handed out %v, which epoch %d took or which lies outside %v", epoch, addr, prev, fakeip.Range)
		}
		seen[addr] = epoch
	}
}

// An address a flow still uses stays with its name when the window runs out, where stores that hand out addresses in
// a ring take it back on the wrap.
func TestAnAddressInUseStaysWithItsNameAcrossAWrap(t *testing.T) {
	s, c := aStore(0)
	addrs := fill(t, s)
	flow, err := s.Open(addrs[0])
	// Stop when the flow fails to open
	if err != nil {
		t.Fatalf("Setup: Open = %v", err)
	}
	defer flow.Close()
	c.advance(time.Hour)

	next := address(t, s, fixture.OtherHost)
	name, err := s.Name(addrs[0])

	// Report the address in use handed to the new name, or the name it serves lost
	if next == addrs[0] || err != nil || name != nameOf(0) {
		t.Errorf("new name took %v, address in use names %q (%v), want it kept for %q", next, name, err, nameOf(0))
	}
}

// A window whose every address serves a flow hands out none.
func TestAWindowOfFlowsRunsOut(t *testing.T) {
	s, c := aStore(0)
	// Open a flow to every address
	for _, addr := range fill(t, s) {
		flow, err := s.Open(addr)
		// Stop when a flow fails to open
		if err != nil {
			t.Fatalf("Setup: Open(%v) = %v", addr, err)
		}
		defer flow.Close()
	}
	c.advance(time.Hour)

	_, err := s.Address(fixture.OtherHost)

	// Report a window that hands out an address in use
	if !errors.Is(err, fakeip.ErrExhausted) {
		t.Errorf("Address = %v, want %v", err, fakeip.ErrExhausted)
	}
}

// An idle address goes to another name only once the guard has passed, the oldest one first.
func TestAnIdleAddressReturnsPastTheGuard(t *testing.T) {
	s, c := aStore(0)
	addrs := fill(t, s)
	c.advance(fakeip.IdleGuard - time.Nanosecond)

	_, early := s.Address(fixture.OtherHost)
	c.advance(time.Nanosecond)
	late, err := s.Address(fixture.OtherHost)

	// Report an address handed on before the guard passed
	if !errors.Is(early, fakeip.ErrExhausted) {
		t.Errorf("Address inside the guard = %v, want %v", early, fakeip.ErrExhausted)
	}
	// Report an address other than the oldest handed on once it passed
	if err != nil || late != addrs[0] {
		t.Errorf("Address past the guard = %v, %v, want %v", late, err, addrs[0])
	}
}

// A lookup of a name starts its guard anew.
func TestALookupKeepsTheAddress(t *testing.T) {
	s, c := aStore(0)
	addrs := fill(t, s)
	c.advance(fakeip.IdleGuard / 2)
	address(t, s, nameOf(0))
	c.advance(fakeip.IdleGuard / 2)

	next := address(t, s, fixture.OtherHost)

	// Report the address just looked up handed to the new name
	if next != addrs[1] {
		t.Errorf("new name took %v, want %v, the oldest idle one", next, addrs[1])
	}
}

// A flow's end starts its address's guard anew, so the address stays with its name while every other idle one goes.
func TestAClosedFlowStartsTheGuardAnew(t *testing.T) {
	s, c := aStore(0)
	addrs := fill(t, s)
	flow, err := s.Open(addrs[0])
	// Stop when the flow fails to open
	if err != nil {
		t.Fatalf("Setup: Open = %v", err)
	}
	c.advance(fakeip.IdleGuard)
	flow.Close()

	taken := fillIn(t, s, fixture.OtherHost)
	c.advance(fakeip.IdleGuard)
	last := address(t, s, fixture.ThirdHost)

	// Report an address handed on while its guard ran, or one other than the rest of the window
	if diff := cmp.Diff(addrs[1:], taken, cmp.Comparer(func(a, b netip.Addr) bool { return a == b })); diff != "" {
		t.Errorf("addresses handed on inside the guard (-want +got):\n%s", diff)
	}
	// Report the closed flow's address kept past its own guard
	if last != addrs[0] {
		t.Errorf("Address past the guard = %v, want %v", last, addrs[0])
	}
}

// A flow closed twice counts once, so the address stays with its name while another flow still uses it.
func TestAFlowClosedTwiceCountsOnce(t *testing.T) {
	s, c := aStore(0)
	addrs := fill(t, s)
	first, ferr := s.Open(addrs[0])
	second, serr := s.Open(addrs[0])
	// Stop when a flow fails to open
	if ferr != nil || serr != nil {
		t.Fatalf("Setup: Open = %v, %v", ferr, serr)
	}
	defer second.Close()
	first.Close()
	first.Close()
	c.advance(time.Hour)

	next := address(t, s, fixture.OtherHost)

	// Report the address in use handed to the new name
	if next == addrs[0] {
		t.Errorf("new name took %v, which a flow still uses", next)
	}
}

// The store reports once as its window fills past the high water mark.
func TestTheStoreReportsHighWaterOnce(t *testing.T) {
	var out bytes.Buffer
	s := fakeip.New(fakeip.Options{Log: slog.New(slog.NewTextHandler(&out, nil))})

	fill(t, s)

	// Report a count of high water lines other than one
	if got := strings.Count(out.String(), "level=WARN"); got != 1 {
		t.Errorf("logged %d high water lines, want 1:\n%s", got, out.String())
	}
}

// Lookups and flows at once keep one address per name and apart addresses across names.
func TestConcurrentLookupsKeepOneAddressPerName(t *testing.T) {
	s, _ := aStore(0)
	const names, workers = 16, 32
	got := make([][]netip.Addr, workers)
	var wg sync.WaitGroup

	// Look up every name from every worker, a flow opened and closed on each
	for w := range workers {
		wg.Go(func() {
			// Look up each name in turn
			for i := range names {
				addr, err := s.Address(nameOf(i))
				// Note a failed lookup as an invalid address
				if err != nil {
					got[w] = append(got[w], netip.Addr{})
					continue
				}
				flow, err := s.Open(addr)
				// Close the flow that opened
				if err == nil {
					flow.Close()
				}
				got[w] = append(got[w], addr)
			}
		})
	}
	wg.Wait()

	want := got[0]
	// Compare every worker's addresses with the first one's
	for w := range workers {
		// Report a worker that saw another address for a name
		if diff := cmp.Diff(want, got[w], cmp.Comparer(func(a, b netip.Addr) bool { return a == b })); diff != "" {
			t.Errorf("worker %d addresses (-want +got):\n%s", w, diff)
		}
	}
	apart := map[netip.Addr]bool{}
	// Note each name's address
	for _, addr := range want {
		apart[addr] = true
	}
	// Report names sharing an address, or failed lookups
	if len(apart) != names || apart[netip.Addr{}] {
		t.Errorf("%d names took %d apart valid addresses: %v", names, len(apart), want)
	}
}
