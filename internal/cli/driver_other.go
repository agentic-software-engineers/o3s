//go:build !linux

package cli

import (
	"fmt"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
)

// vmPlace names the engine of a home whose VM driver this system lacks.
func vmPlace(r homes.Record) (hostd.Place, error) {
	return hostd.Place{}, fmt.Errorf("the home %s runs its VM on %s, and %w", r.Name, r.Engine, errNoDriver)
}
