//go:build js && wasm

package main

import (
	"bytes"
	"fmt"
	"io"
	"sync"
)

// keys is the menu's input: what the page's terminal hands over, read by the menu as it comes. A page's call adds to
// it at once and leaves the waiting to the menu, as a call from the page holds the page until it returns.
type keys struct {
	mu     sync.Mutex
	more   *sync.Cond
	buf    bytes.Buffer
	closed bool
}

// newKeys is an input that holds nothing yet.
func newKeys() *keys {
	k := &keys{}
	k.more = sync.NewCond(&k.mu)
	return k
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
	k.more.Broadcast()
	return nil
}
