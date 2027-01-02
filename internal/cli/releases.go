package cli

import (
	"context"
	"sync"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// releases checks for a newer cli in the background, once for a run of the menu, from the first time the menu asks,
// until the run ends the check.
type releases struct {
	ctx    context.Context
	cancel context.CancelFunc
	check  func(context.Context) menu.Update
	once   sync.Once
	// done closes once the check is over, with newer the cli's newer version, an empty update for a current one.
	done  chan struct{}
	newer menu.Update
}

// newReleases readies the check of a run of the menu, run within its context once the menu asks.
func newReleases(ctx context.Context, check func(context.Context) menu.Update) *releases {
	ctx, cancel := context.WithCancel(ctx)
	return &releases{ctx: ctx, cancel: cancel, check: check, done: make(chan struct{})}
}

// start runs the check the first time the menu asks.
func (r *releases) start() {
	r.once.Do(func() {
		go func() {
			defer close(r.done)
			r.newer = r.check(r.ctx)
		}()
	})
}

// peek hands back the cli's newer version where the check is over, and reports whether it is.
func (r *releases) peek() (menu.Update, bool) {
	r.start()
	// Report a check still on its way
	select {
	case <-r.done:
		return r.newer, true
	default:
		return menu.Update{}, false
	}
}

// wait hands back the cli's newer version once the check is over.
func (r *releases) wait() menu.Update {
	r.start()
	<-r.done
	return r.newer
}

// end stops a check still running and hands back once it is over, and a check the menu never asked for stays unrun.
func (r *releases) end() {
	r.cancel()
	r.once.Do(func() { close(r.done) })
	<-r.done
}
