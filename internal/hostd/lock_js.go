package hostd

import (
	"errors"
	"os"
	"sync"
	"syscall/js"
)

// errNoLocks names a page that offers no Web Locks, through which the tabs of one origin share the home's hold.
var errNoLocks = errors.New("the page offers no Web Locks, which hold the home for one tab at a time")

// holds keeps the release of every hold this page takes, by the lock file it stands for.
var holds = struct {
	sync.Mutex
	release map[*os.File]func()
}{release: map[*os.File]func(){}}

// tryLock takes the Web Lock named after the file at once, which every tab of the page's origin shares, and keeps it
// until unlock lets go of it.
func tryLock(f *os.File) error {
	locks := js.Global().Get("navigator").Get("locks")
	// Turn away a page without Web Locks
	if locks.Type() != js.TypeObject {
		return errNoLocks
	}
	r := newRequest()

	locks.Call("request", f.Name(), js.ValueOf(map[string]any{"ifAvailable": true}), r.granted).Call("catch", r.refused)

	release, err := r.answer()
	// Hand back a hold another holder keeps, or a request the page refused
	if err != nil {
		return err
	}
	holds.Lock()
	holds.release[f] = release
	holds.Unlock()
	return nil
}

// unlock lets go of the Web Lock the file stands for.
func unlock(f *os.File) error {
	holds.Lock()
	release, ok := holds.release[f]
	delete(holds.release, f)
	holds.Unlock()
	// Let go of a hold this page keeps
	if ok {
		release()
	}
	return nil
}

// request is one request for a Web Lock: the functions the page calls back once it grants or refuses the lock, and
// the answer they leave.
type request struct {
	granted, refused js.Func
	keep             js.Func
	release          chan func()
	failure          chan error
}

// newRequest readies the functions the page answers a request through. A granted lock stays held until the release
// the request hands back runs, as the page holds a lock until the promise its callback returns settles.
func newRequest() *request {
	r := &request{release: make(chan func(), 1), failure: make(chan error, 1)}
	r.keep = js.FuncOf(func(_ js.Value, args []js.Value) any {
		resolve := args[0]
		r.release <- func() {
			resolve.Invoke()
			r.free()
		}
		return nil
	})
	r.granted = js.FuncOf(func(_ js.Value, args []js.Value) any {
		// Name a lock another holder keeps, which a request made ifAvailable is handed as null
		if args[0].IsNull() {
			r.failure <- ErrHeld
			return nil
		}
		return js.Global().Get("Promise").New(r.keep)
	})
	r.refused = js.FuncOf(func(_ js.Value, args []js.Value) any {
		r.failure <- errors.New(args[0].Call("toString").String())
		return nil
	})
	return r
}

// answer waits for the page to grant or refuse the lock, and hands back the release of a granted one.
func (r *request) answer() (func(), error) {
	// Wait for whichever answer the page gives first
	select {
	case release := <-r.release:
		return release, nil
	case err := <-r.failure:
		r.free()
		return nil, err
	}
}

// free lets go of the functions the request handed the page, once the page calls none of them again.
func (r *request) free() {
	r.granted.Release()
	r.keep.Release()
	r.refused.Release()
}
