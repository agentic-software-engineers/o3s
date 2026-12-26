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
// the user typed ends in a mark of its own, which the menu meets once it took the whole text.
type keys struct {
	mu     sync.Mutex
	more   *sync.Cond
	buf    bytes.Buffer
	closed bool
	// marked counts the marks handed over so far, which number them.
	marked int
	// waiting holds what waits for each mark, by its number, until the menu meets the mark.
	waiting map[int]chan struct{}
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

// typed adds what the user typed on the page's terminal, and hands back a channel that closes once the menu took all
// of it.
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
	k.buf.WriteString(text + markStart + strconv.Itoa(k.marked) + markEnd)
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
	// Free what waits for the mark
	if took, ok := k.waiting[n]; ok {
		close(took)
		delete(k.waiting, n)
	}
	return nil
}

// add adds what the user typed on the page's terminal.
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

// Read waits for what the page hands over, and ends once the menu is done.
func (k *keys) Read(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	// Wait for the page's next input while the menu runs
	for k.buf.Len() == 0 && !k.closed {
		k.more.Wait()
	}
	// End the input once the menu is done
	if k.buf.Len() == 0 {
		return 0, io.EOF
	}
	return k.buf.Read(p)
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
