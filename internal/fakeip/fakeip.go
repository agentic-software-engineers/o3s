// Package fakeip hands out stand-in addresses for names, so a flow to one of them names the host it was meant for.
//
// Each name holds one address while its entry lives, and an address goes to another name only once no flow uses it and
// it has stayed idle past a guard far longer than the answers' lifetime. Every start of the store takes a window of
// its own from the range, chosen by the start's epoch, so an address a client kept from an earlier start falls
// outside the live window and reads as stale.
package fakeip

import (
	"container/list"
	"encoding/binary"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Range holds every address the store hands out, a block set aside for benchmarking that stays off the internet's
// routes and that the host's proxy refuses as a destination.
var Range = netip.MustParsePrefix("198.18.0.0/15")

// Gate is the gate's own address in the range, which the store keeps for the gate alone.
var Gate = netip.AddrFrom4([4]byte{198, 18, 0, 1})

// TTL is how long a client may keep an answer. The host resolves the real address at every connection, so the
// lifetime only bounds how long a client keeps a name's stand-in address before it asks again.
const TTL = 30 * time.Second

// IdleGuard is how long an address stays with its name after its last flow ends and its last lookup passes. At twenty
// times the answers' lifetime it covers clients that keep an answer well past its TTL, so an address reaches the name
// it was handed for, and a window holds thousands of names across that span for a home's workload.
const IdleGuard = 10 * time.Minute

// windowBits is the prefix length of one window, which splits the range into 32 windows of 4096 addresses each.
const windowBits = 20

// highWater is the share of a window's addresses, in percent, at which the store reports that it fills up.
const highWater = 80

// Errors a lookup hands back.
var (
	// ErrExhausted reports a window whose every address still serves a name.
	ErrExhausted = errors.New("every stand-in address is in use")
	// ErrStale reports an address of the range from outside the live window, which an earlier start handed out.
	ErrStale = errors.New("stand-in address from an earlier start")
	// ErrUnknown reports an address the store holds no name for.
	ErrUnknown = errors.New("stand-in address unknown")
)

// Options are what a store works with.
type Options struct {
	// Epoch numbers the start, and picks the window the store hands addresses from.
	Epoch uint32
	// Now reads the clock, and the system clock does where it is empty.
	Now func() time.Time
	// Log takes the store's diagnostics.
	Log *slog.Logger
}

// entry is one name and the address it holds.
type entry struct {
	name  string
	addr  netip.Addr
	flows int
	last  time.Time
	// idle is the entry's place among the entries without flows, nil while a flow uses it.
	idle *list.Element
}

// Store maps names to stand-in addresses and back.
type Store struct {
	now    func() time.Time
	log    *slog.Logger
	window netip.Prefix

	mu     sync.Mutex
	byName map[string]*entry
	byAddr map[netip.Addr]*entry
	// idle orders the entries without flows by their last use, the oldest first.
	idle list.List
	// next is the window's first address no name has held yet, and stays invalid once every one has.
	next netip.Addr
	// freed queues the addresses given back, the longest free first.
	freed []netip.Addr
	full  bool
}

// New makes a store that hands out addresses from the window the epoch picks.
func New(o Options) *Store {
	// Read the system clock where the options leave the clock empty
	if o.Now == nil {
		o.Now = time.Now
	}
	// Discard the log lines while the options leave the log empty
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	window := windowOf(o.Epoch)
	s := &Store{
		now:    o.Now,
		log:    o.Log,
		window: window,
		byName: map[string]*entry{},
		byAddr: map[netip.Addr]*entry{},
		next:   window.Addr(),
	}
	// Keep the range's first two addresses out of the pool, the network's own and the gate's
	for s.next == Range.Addr() || s.next == Gate {
		s.next = s.next.Next()
	}
	return s
}

// windowOf hands back the window the epoch picks, so consecutive starts take apart ones.
func windowOf(epoch uint32) netip.Prefix {
	count := uint32(1) << (windowBits - Range.Bits())
	start := toUint(Range.Addr()) + epoch%count<<(32-windowBits)
	return netip.PrefixFrom(fromUint(start), windowBits)
}

// capacity is how many names the window holds at once.
func (s *Store) capacity() int {
	size := 1 << (32 - windowBits)
	// Leave out the two addresses the range keeps for itself
	if s.window.Contains(Gate) {
		return size - 2
	}
	// Leave out the range's last address, its broadcast
	if s.window.Contains(last(Range)) {
		return size - 1
	}
	return size
}

// last hands back the prefix's final address.
func last(p netip.Prefix) netip.Addr {
	return fromUint(toUint(p.Addr()) | (uint32(1)<<(32-p.Bits()) - 1))
}

// toUint reads an IPv4 address as a number.
func toUint(a netip.Addr) uint32 {
	return binary.BigEndian.Uint32(a.AsSlice())
}

// fromUint makes an IPv4 address of a number.
func fromUint(n uint32) netip.Addr {
	return netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, n)))
}

// Address hands back the name's stand-in address, giving the name one where it holds none, and counts the lookup as a
// use of the name.
func (s *Store) Address(name string) (netip.Addr, error) {
	name = normal(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	// Hand back the address the name holds, kept for a while longer
	if e, ok := s.byName[name]; ok {
		s.touch(e, now)
		return e.addr, nil
	}
	s.reclaim(now)
	addr, ok := s.take()
	// Report a window with no address to spare
	if !ok {
		return netip.Addr{}, ErrExhausted
	}
	e := &entry{name: name, addr: addr, last: now}
	e.idle = s.idle.PushBack(e)
	s.byName[name] = e
	s.byAddr[addr] = e
	s.watermark()
	return addr, nil
}

// Name hands back the name an address stands for, as a reverse lookup reads it, and leaves its use untouched.
func (s *Store) Name(addr netip.Addr) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.lookup(addr)
	// Report an address that names nothing
	if err != nil {
		return "", err
	}
	return e.name, nil
}

// Open counts a flow to the address and hands back the name it stands for, which keeps the address with the name
// until the flow closes.
func (s *Store) Open(addr netip.Addr) (*Flow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.lookup(addr)
	// Report an address that names nothing
	if err != nil {
		return nil, err
	}
	// Take the entry off the idle ones while its first flow opens
	if e.flows == 0 {
		s.idle.Remove(e.idle)
		e.idle = nil
	}
	e.flows++
	e.last = s.now()
	return &Flow{s: s, e: e}, nil
}

// Contains reports whether the address belongs to the range, live or stale.
func (s *Store) Contains(addr netip.Addr) bool {
	return Range.Contains(addr.Unmap())
}

// lookup finds the entry an address holds, telling a stale address from an unknown one.
func (s *Store) lookup(addr netip.Addr) (*entry, error) {
	addr = addr.Unmap()
	// Report an address from another window of the range
	if Range.Contains(addr) && !s.window.Contains(addr) {
		return nil, ErrStale
	}
	e, ok := s.byAddr[addr]
	// Report an address the live window gave no name
	if !ok {
		return nil, ErrUnknown
	}
	return e, nil
}

// touch counts a use of the entry now, moving it behind every other idle entry.
func (s *Store) touch(e *entry, now time.Time) {
	e.last = now
	// Move an idle entry to the back of the idle ones
	if e.idle != nil {
		s.idle.MoveToBack(e.idle)
	}
}

// reclaim frees every entry that holds no flow and has stayed idle past the guard.
func (s *Store) reclaim(now time.Time) {
	// Free the oldest idle entries while their guard has passed
	for front := s.idle.Front(); front != nil; front = s.idle.Front() {
		e := front.Value.(*entry)
		// Stop at the first entry whose guard still runs
		if now.Sub(e.last) < IdleGuard {
			return
		}
		s.idle.Remove(front)
		delete(s.byName, e.name)
		delete(s.byAddr, e.addr)
		s.freed = append(s.freed, e.addr)
	}
}

// take hands back a free address, one no name has held first and then the one given back the longest ago.
func (s *Store) take() (netip.Addr, bool) {
	// Hand out the window's addresses in order while any is still fresh
	if s.next.IsValid() {
		addr := s.next
		s.next = addr.Next()
		// Mark the fresh ones spent past the window's end or at the range's broadcast
		if !s.window.Contains(s.next) || s.next == last(Range) {
			s.next = netip.Addr{}
		}
		return addr, true
	}
	// Report a window with nothing given back
	if len(s.freed) == 0 {
		return netip.Addr{}, false
	}
	addr := s.freed[0]
	s.freed = s.freed[1:]
	return addr, true
}

// watermark reports once each time the names held reach the high water mark of the window.
func (s *Store) watermark() {
	held, capacity := len(s.byAddr), s.capacity()
	full := held*100 >= capacity*highWater
	// Report the window filling up as it crosses the mark
	if full && !s.full {
		s.log.Warn("stand-in addresses running low", "held", held, "capacity", capacity, "window", s.window.String())
	}
	s.full = full
}

// Flow is one flow to a stand-in address, which keeps the address with its name until it closes.
type Flow struct {
	s    *Store
	e    *entry
	once sync.Once
}

// Name is the name the flow's address stands for.
func (f *Flow) Name() string {
	return f.e.name
}

// Close ends the flow, counting its end as a use of the name, and does nothing the second time.
func (f *Flow) Close() {
	f.once.Do(func() {
		s, e := f.s, f.e
		s.mu.Lock()
		defer s.mu.Unlock()
		e.flows--
		e.last = s.now()
		// Put the entry among the idle ones once its last flow closes
		if e.flows == 0 {
			e.idle = s.idle.PushBack(e)
		}
	})
}

// normal hands back the name in lower case with its closing dot dropped.
func normal(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, "."))
}
