package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/agentic-software-engineers/o3s/docs"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// ErrNoScreen names a screen the menu's map lacks.
var ErrNoScreen = errors.New("no screen of this name in the menu's map")

// mapped is a screen of the menu's map as the program opens it: the path that leads there and how it opens.
type mapped struct {
	Path  menu.Answers `json:"path"`
	Opens string       `json:"opens"`
}

// screenAt hands back the answers that open the menu at a screen of the map on the home, and the answer the screen
// shows filled in. A done screen opens at its dialog's last question, so opening a screen leaves the home as it is.
func screenAt(h menu.Home, name string) (menu.Answers, []string, error) {
	var m struct {
		States map[string]map[string]mapped `json:"states"`
	}
	// Hand back a map that fails to read
	if err := json.Unmarshal(docs.Menu, &m); err != nil {
		return nil, nil, err
	}
	// Look for the screen in every state, in the order of their names
	for _, state := range slices.Sorted(maps.Keys(m.States)) {
		s, ok := m.States[state][name]
		// Go on to the next state where this one lacks the screen
		if !ok {
			continue
		}
		// Leave a screen of a machine home to a machine home
		if s.Opens == menu.Machine && h.OnMachine {
			return nil, nil, fmt.Errorf("%s: %w", name, vm.ErrOnMachine)
		}
		path, fill := s.Path, []string(nil)
		// Open a done screen at its dialog's last question with its answer filled in
		if s.Opens == menu.Runs {
			path, fill = path[:len(path)-1], path[len(path)-1].Values
		}
		a, err := menu.Replay(h, path)
		return a, fill, err
	}
	return nil, nil, fmt.Errorf("%w: %s", ErrNoScreen, name)
}
