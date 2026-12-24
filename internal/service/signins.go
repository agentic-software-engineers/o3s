package service

import (
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// signIns hands the proxy the sign-ins that run while the cage runs, and follows the mode of each in the settings: it
// keeps in the grants what each mode allows and records each switch of passthrough.
type signIns struct {
	live *Live
	keep *grants.Keep
	rec  *audit.Recorder
	log  *slog.Logger

	mu    sync.Mutex
	modes map[string]grants.Mode
}

// openGrants opens the home's grants, and hands back none where the file is left out or fails to read, which keeps
// every sign-in sealed.
func openGrants(path string, log *slog.Logger) *grants.Keep {
	// Keep every sign-in sealed while the home names no grants file
	if path == "" {
		return nil
	}
	keep, err := grants.Open(path, time.Now)
	// Keep every sign-in sealed while the grants fail to read
	if err != nil {
		log.Error("grants unreadable, keeping every sign-in sealed", "err", err)
		return nil
	}
	return keep
}

// SignIns hands back the sign-ins that run while the cage runs, once the grants follow their modes.
func (s *signIns) SignIns() []proxy.SignIn {
	snap := s.live.latest()
	s.follow(snap.modes())
	return snap.SignIns(config.Run)
}

// follow takes up the modes of the sign-ins: it records each switch of passthrough since the last look and keeps in
// the grants what each mode allows.
func (s *signIns) follow(modes map[string]grants.Mode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Leave the grants alone while the modes stay as they were
	if s.modes != nil && maps.Equal(s.modes, modes) {
		return
	}
	// Record each switch of passthrough after the first look, which sets where the modes start
	if s.modes != nil {
		s.record(modes)
	}
	s.modes = modes
	// Keep what each mode allows
	if err := s.keep.Prune(modes); err != nil {
		s.log.Error("grants unwritable", "err", err)
	}
}

// record writes one event for each sign-in whose passthrough switched since the last look. The caller holds the lock.
func (s *signIns) record(modes map[string]grants.Mode) {
	names := maps.Clone(s.modes)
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
