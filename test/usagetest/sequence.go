// Package usagetest plans how the usage suite uses o3s: the orders its commands run in and the setups it runs them on.
package usagetest

import (
	"iter"
	"math/rand/v2"
	"slices"
)

// trials is how many candidate orders each step weighs.
const trials = 1000

// Orders are orders of n events, each event once in every order, such that every three events appear in every one of
// their six orders across them: a sequence covering array of strength 3. It starts with the events in order and
// reversed, then adds the candidate that covers the most triples still open, and its reverse from six events on, until
// every triple is covered. A fixed seed draws the candidates, so the orders are the same on every run.
func Orders(n int) [][]int {
	first := make([]int, n)
	// Start with the events in order
	for i := range first {
		first[i] = i
	}
	last := slices.Clone(first)
	slices.Reverse(last)
	orders := [][]int{first, last}
	open := triples(n)
	cover(open, first)
	cover(open, last)
	rng := rand.New(rand.NewPCG(uint64(n), uint64(n))) //nolint:gosec // a fixed seed keeps the orders the same on every run
	// Add the order that covers the most open triples until every triple is covered
	for open.left > 0 {
		best, most := []int(nil), -1
		// Weigh every candidate the seed draws
		for range trials {
			candidate := rng.Perm(n)
			// Keep the candidate that covers the most
			if c := covers(open, candidate); c > most {
				best, most = candidate, c
			}
		}
		orders = append(orders, best)
		cover(open, best)
		// Add the reverse too from six events on, which covers the triples the order holds backwards
		if n > 5 {
			back := slices.Clone(best)
			slices.Reverse(back)
			orders = append(orders, back)
			cover(open, back)
		}
	}
	return orders
}

// triple is three distinct events in the order they happen.
type triple [3]int

// openTriples are the triples of n events no order covers yet, each marked at its place in a table of every three
// events, and how many of them are left.
type openTriples struct {
	n    int
	open []bool
	left int
}

// at is a triple's place in the table.
func (o *openTriples) at(t triple) int {
	return (t[0]*o.n+t[1])*o.n + t[2]
}

// triples are every three distinct events of n in every order, each of them open.
func triples(n int) *openTriples {
	out := &openTriples{n: n, open: make([]bool, n*n*n)}
	// Take every event first, second and third
	for i := range n {
		// Take every second event apart from the first
		for j := range n {
			// Take every third event apart from the other two
			for k := range n {
				// Keep three distinct events
				if i != j && i != k && j != k {
					out.open[out.at(triple{i, j, k})] = true
					out.left++
				}
			}
		}
	}
	return out
}

// covered are the triples an order holds, each three events in the order they happen in it.
func covered(order []int) iter.Seq[triple] {
	return func(yield func(triple) bool) {
		// Take every first position in the order
		for i := range order {
			// Take every later second position
			for j := i + 1; j < len(order); j++ {
				// Take every later third position
				for k := j + 1; k < len(order); k++ {
					// End where the caller has seen enough
					if !yield(triple{order[i], order[j], order[k]}) {
						return
					}
				}
			}
		}
	}
}

// covers counts the open triples an order holds.
func covers(o *openTriples, order []int) int {
	n := 0
	// Count every triple of the order still open
	for t := range covered(order) {
		// Count a triple still open
		if o.open[o.at(t)] {
			n++
		}
	}
	return n
}

// cover closes the triples an order holds.
func cover(o *openTriples, order []int) {
	// Close every triple of the order
	for t := range covered(order) {
		// Count a triple closed for the first time
		if o.open[o.at(t)] {
			o.open[o.at(t)] = false
			o.left--
		}
	}
}
