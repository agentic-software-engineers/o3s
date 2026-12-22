package menutest

import (
	"slices"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// BrowserHome is the home of the map that stands for the browser's home beside a machine home.
const BrowserHome = "on-machine"

// Shortest is the ways of the shortest walk from the main menu to every screen, going only forward.
func Shortest(nodes map[string]Node) map[string][]Edge {
	out := map[string][]Edge{menu.MainScreen: nil}
	queue := []string{menu.MainScreen}
	// Visit the screens nearest first
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		// Follow every way forward to a screen not reached yet
		for _, e := range nodes[at].Options {
			// Skip a way back and a screen reached already
			if _, seen := out[e.Next]; e.Back || seen {
				continue
			}
			out[e.Next] = append(slices.Clone(out[at]), e)
			queue = append(queue, e.Next)
		}
	}
	return out
}
