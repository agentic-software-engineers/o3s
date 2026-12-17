//go:build !linux && !darwin && !windows

package cli

import (
	"context"
	"fmt"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/oom"
)

// pushInto names the engine of a home whose VM driver this system lacks.
func pushInto(r homes.Record) (func(context.Context) error, error) {
	return nil, fmt.Errorf("the home %s runs its VM on %s, and %w", r.Name, r.Engine, errNoDriver)
}

// vmPlace names the engine of a home whose VM driver this system lacks.
func vmPlace(r homes.Record) (hostd.Place, error) {
	return hostd.Place{}, fmt.Errorf("the home %s runs its VM on %s, and %w", r.Name, r.Engine, errNoDriver)
}

// vmOOM names the engine of a home whose VM driver this system lacks.
func vmOOM(r homes.Record) func(context.Context, func(oom.Kill)) error {
	return func(context.Context, func(oom.Kill)) error {
		return fmt.Errorf("the home %s runs its VM on %s, and %w", r.Name, r.Engine, errNoDriver)
	}
}
