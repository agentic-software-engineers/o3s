package service

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/grants"
)

// signIns follows the mode of each sign-in in the settings: it keeps in the grants what each mode allows and records
// where passthrough starts and each switch of it.
type signIns struct {
	keep *grants.Keep
	rec  *audit.Recorder
	log  *slog.Logger

	mu    sync.Mutex
	modes map[string]grants.Mode
}

// openGrants opens the home's grants, and names the file where it is left out or fails to read.
func openGrants(path string) (*grants.Keep, error) {
	// Refuse a home that names no grants file
	if path == "" {
		return nil, errors.New("the home names no grants file")
	}
	keep, err := grants.Open(path, time.Now)
	// Name the grants file that fails to read
	if err != nil {
		return nil, fmt.Errorf("read the grants in %s: %w", path, err)
	}
	return keep, nil
}

// follow takes up the modes of the sign-ins a snapshot of the settings holds: it records each sign-in under
// passthrough at the first look and each switch of passthrough after it, and keeps in the grants what each mode
// allows.
func (s *signIns) follow(snap *Snapshot) {
	modes := snap.modes()
	s.mu.Lock()
	defer s.mu.Unlock()
	// Leave the grants alone while the modes stay as they were
	if s.modes != nil && maps.Equal(s.modes, modes) {
		return
	}
	s.record(modes)
	s.modes = modes
	// Keep what each mode allows
	if err := s.keep.Prune(modes); err != nil {
		s.log.Error("grants unwritable", "err", err)
	}
}

// record writes one event for each sign-in whose passthrough differs from the last look, the first look starting from
// none under passthrough. The caller holds the lock.
func (s *signIns) record(modes map[string]grants.Mode) {
	names := maps.Clone(s.modes)
	// Start the names at the first look
	if names == nil {
		names = map[string]grants.Mode{}
	}
	maps.Copy(names, modes)
	// Record each sign-in whose passthrough switched
	for _, name := range slices.Sorted(maps.Keys(names)) {
		was, on := s.modes[name] == grants.Passthrough, modes[name] == grants.Passthrough
		// Record a switch alone
		if was != on {
			s.rec.Passthrough(name, on)
		}
	}
}
