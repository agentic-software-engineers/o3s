//go:build js && wasm

package main

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// keys is the menu's input: what the page's terminal hands over, read by the menu as it comes. A page's call adds to
// it at once and leaves the waiting to the menu, as a call from the page holds the page until it returns. Each text
// the user typed ends in a mark of its own, which the menu meets once it took the whole text, and which a command on
// the terminal passes over as it reads.
type keys struct {
	mu     sync.Mutex
	more   *sync.Cond
	buf    bytes.Buffer
	closed bool
	// hold numbers the holds a command on the terminal took on the input, the one reader while it holds it, and freed
	// the last hold that ended, so the input is held while hold runs ahead of freed.
	hold, freed int
	// taken counts the bytes read so far, the place in the input the marks stand at.
	taken int64
	// marks are the marks still ahead of the reader, in the order they stand.
	marks []mark
	// marked counts the marks handed over so far, which number them.
	marked int
	// waiting holds what waits for each mark, by its number, until a reader meets the mark.
	waiting map[int]chan struct{}
}

// mark is a mark in the input: its number and the bytes it spans.
type mark struct {
	n          int
	start, end int64
}

// newKeys is an input that holds nothing yet.
func newKeys() *keys {
	k := &keys{waiting: map[int]chan struct{}{}}
	k.more = sync.NewCond(&k.mu)
	return k
}

// markStart and markEnd frame the number of a mark, an operating system command of the page's own that the menu
// reads as a terminal's reply, in order with the keys around it.
const markStart, markEnd = "\x1b]7790;took;", "\a"

// typed adds what the user typed on the page's terminal, and hands back a channel that closes once the menu or a
// command on the terminal took all of it.
func (k *keys) typed(text string) <-chan struct{} {
	k.mu.Lock()
	defer k.mu.Unlock()
	took := make(chan struct{})
	// Free the wait at once where the menu is done
	if k.closed {
		close(took)
		return took
	}
	k.marked++
	k.waiting[k.marked] = took
	k.buf.WriteString(text)
	start := k.taken + int64(k.buf.Len())
	k.buf.WriteString(markStart + strconv.Itoa(k.marked) + markEnd)
	k.marks = append(k.marks, mark{n: k.marked, start: start, end: k.taken + int64(k.buf.Len())})
	k.more.Broadcast()
	return took
}

// took frees the wait for each mark the menu meets and keeps the mark from the menu, which sees every other message
// as it comes. The program calls it on every message, before the menu takes the message.
func (k *keys) took(_ tea.Model, msg tea.Msg) tea.Msg {
	reply, isReply := msg.(uv.UnknownOscEvent)
	number, isMark := strings.CutPrefix(string(reply), markStart)
	number, ends := strings.CutSuffix(number, markEnd)
	n, err := strconv.Atoi(number)
	// Hand the menu every message but a mark
	if !isReply || !isMark || !ends || err != nil {
		return msg
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.met(n)
	return nil
}

// met frees what waits for the mark, with the lock held.
func (k *keys) met(n int) {
	// Free the wait of a mark that has one
	if took, ok := k.waiting[n]; ok {
		close(took)
		delete(k.waiting, n)
	}
}

// add adds what the page's terminal reports, such as its size, which carries no mark.
func (k *keys) add(text string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.buf.WriteString(text)
	k.more.Broadcast()
}

// resize tells the menu the terminal's new size, as a terminal reports it in band: rows, columns, and a pixel size the
// page leaves unknown.
func (k *keys) resize(cols, rows int) {
	k.add(fmt.Sprintf("\x1b[48;%d;%d;0;0t", rows, cols))
}

// wait waits for the page's next input while the menu runs, with the lock held, and reports whether any came.
func (k *keys) wait() bool {
	// Wait while the input holds nothing and the menu runs
	for k.buf.Len() == 0 && !k.closed {
		k.more.Wait()
	}
	return k.buf.Len() > 0
}

// Read hands the menu what the page hands over, the marks among it, and ends once the menu is done. A read that meets
// a command's hold on the input waits the hold out and returns without taking anything, however the input stands by
// then, which ends the read the program canceled on handing the terminal over, as a canceled reader that reads
// nothing ends without spinning, and leaves the input to the read the program starts anew.
func (k *keys) Read(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	waited := 0
	// Wait for input, or for the end of a hold the read met
	for {
		// Wait out the hold a command holds the input with
		if waited == 0 && k.hold > k.freed {
			waited = k.hold
		}
		// Return without taking anything once the hold the read met ended
		if waited > 0 && k.freed >= waited {
			return 0, nil
		}
		// End the input once the menu is done
		if k.closed && (waited > 0 || k.buf.Len() == 0) {
			return 0, io.EOF
		}
		// Read the input where no hold stands in the way
		if waited == 0 && k.buf.Len() > 0 {
			break
		}
		k.more.Wait()
	}
	n, _ := k.buf.Read(p)
	k.taken += int64(n)
	// Leave the marks the menu read in full to its filter
	for len(k.marks) > 0 && k.marks[0].end <= k.taken {
		k.marks = k.marks[1:]
	}
	return n, nil
}

// hand gives a command the menu hands the terminal to the input alone from now on, before the program lets go of the
// terminal, and an input that reads what the page types without the marks, each mark freeing its wait as the command
// reaches it.
func (k *keys) hand(c tea.ExecCommand) handed {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.hold++
	k.more.Broadcast()
	return handed{ExecCommand: c, keys: k, hold: k.hold}
}

// handed is a command on the terminal that holds the input, which leaves the marks out.
type handed struct {
	tea.ExecCommand
	keys *keys
	hold int
}

// SetStdin hands the command the page's input without the marks, in the place of the program's input.
func (h handed) SetStdin(io.Reader) {
	h.ExecCommand.SetStdin(unmarked{h.keys})
}

// Run runs the command and gives the input back to the menu once it ends.
func (h handed) Run() error {
	defer h.keys.free(h.hold)
	return h.ExecCommand.Run()
}

// ended gives the input back to the menu once the program calls back, which it also does where it never ran the
// command, and hands the reason on to the callback given.
func (h handed) ended(fn tea.ExecCallback) tea.ExecCallback {
	return func(err error) tea.Msg {
		h.keys.free(h.hold)
		// Hand the reason on where a callback hears of it
		if fn == nil {
			return nil
		}
		return fn(err)
	}
}

// free ends the hold given and every one before it, once however often it is called.
func (k *keys) free(hold int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.freed = max(k.freed, hold)
	k.more.Broadcast()
}

// unmarked reads the page's input past its marks.
type unmarked struct {
	keys *keys
}

// Read hands over the text up to the next mark, passes over every mark it reaches, the one right after the text
// included, and ends once the menu is done.
func (u unmarked) Read(p []byte) (int, error) {
	k := u.keys
	k.mu.Lock()
	defer k.mu.Unlock()
	// Read on until there is text to hand over
	for {
		k.passMarks()
		// End the input once the menu is done
		if !k.wait() {
			return 0, io.EOF
		}
		k.passMarks()
		room := int64(k.buf.Len())
		// Stop at the next mark
		if len(k.marks) > 0 {
			room = k.marks[0].start - k.taken
		}
		// Hand over the text before the next mark
		if room > 0 {
			n, _ := k.buf.Read(p[:min(int64(len(p)), room)])
			k.taken += int64(n)
			k.passMarks()
			return n, nil
		}
	}
}

// passMarks passes over the marks that stand where the reader is, freeing the wait of each, with the lock held.
func (k *keys) passMarks() {
	// Pass every mark the reader reached
	for len(k.marks) > 0 && k.marks[0].start <= k.taken {
		m := k.marks[0]
		k.buf.Next(int(m.end - k.taken))
		k.taken = m.end
		k.marks = k.marks[1:]
		k.met(m.n)
	}
}

// Close ends the input, which frees the menu's reader once the menu is done.
func (k *keys) Close() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.closed = true
	// Free every wait, as the menu takes nothing more
	for n, took := range k.waiting {
		close(took)
		delete(k.waiting, n)
	}
	k.more.Broadcast()
	return nil
}
