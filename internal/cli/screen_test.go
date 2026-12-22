package cli

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/docs"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// Every home opens at each screen the map draws for it that opens at itself, along the first way its rows let the
// menu follow, so a home with rows of its own opens on them.
func TestEveryHomeOpensAtItsScreens(t *testing.T) {
	var index map[string][]way
	// Stop on an index that fails to read
	if err := json.Unmarshal(docs.Paths, &index); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Open every home at its screens
	for _, h := range menutest.Homes() {
		nodes, err := menutest.Map(h.Home, nil)
		// Stop on a menu the walk fails to follow
		if err != nil {
			t.Fatalf("Setup: %s: %v", h.Name, err)
		}
		// Open at every screen that opens at itself
		for id, n := range nodes {
			// Skip a screen that opens before itself or on a machine home alone
			if n.Opens != "" {
				continue
			}
			a, err := screenAt(h.Home, id)

			// Require the screen itself
			if got := menutest.ShownAt(h.Home, a); err != nil || got != id {
				t.Errorf("%s: screenAt(%s) shows %s, %v", h.Name, id, got, err)
			}
		}
	}
}

// A screen of a machine home alone stays closed beside a machine home, and names why.
func TestAMachineScreenStaysClosedBesideAMachineHome(t *testing.T) {
	const cage = "cage"

	_, err := screenAt(menu.Home{OnMachine: true}, cage)

	// Require the machine home named
	if !errors.Is(err, vm.ErrOnMachine) {
		t.Errorf("screenAt(%s) = %v, want %v", cage, err, vm.ErrOnMachine)
	}
}
