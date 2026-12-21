package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/agentic-software-engineers/o3s/docs"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// ErrNoScreen names a screen the menu's map lacks.
var ErrNoScreen = errors.New("no screen of this name in the menu's map")

// way is one way to open the menu at a screen of the map: the path of answers and how the screen opens from it.
type way struct {
	Path  menu.Answers `json:"path"`
	Opens string       `json:"opens"`
}

// screenAt hands back the answers that open the menu at a screen of the map on the home, taking the first way the
// home's rows let the menu follow. A done screen and one past typing open at the question before them, so opening a
// screen leaves the home as it is.
func screenAt(h menu.Home, name string) (menu.Answers, error) {
	var index map[string][]way
	// Hand back an index that fails to read
	if err := json.Unmarshal(docs.Paths, &index); err != nil {
		return nil, err
	}
	ways := index[name]
	// Name a screen the map lacks
	if len(ways) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoScreen, name)
	}
	// Leave a screen of a machine home to a machine home
	if ways[0].Opens == menu.Machine && h.OnMachine {
		return nil, fmt.Errorf("%s: %w", name, vm.ErrOnMachine)
	}
	var first error
	// Take the first way the home lets the menu follow
	for _, w := range ways {
		a, err := menu.Replay(h, w.Path)
		// Hand back a way the menu follows to a question
		if err == nil {
			// Take a way that ends at a question
			if _, done := menu.Next(h, a); !done {
				return a, nil
			}
			err = fmt.Errorf("%w: %s ends its dialog", menu.ErrOffPath, name)
		}
		first = cmp.Or(first, err)
	}
	return nil, first
}
