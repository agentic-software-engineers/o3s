//go:build js && wasm

package main

import (
	"bytes"
	"errors"
	"sync"
	"syscall/js"

	"github.com/agentic-software-engineers/o3s/internal/cli"
)

// errNoSettings names a set or a validate without the settings as text.
var errNoSettings = errors.New("set and validate need the settings as the text of o3s.json")

// errNoListener names an onChange without a function to call.
var errNoListener = errors.New("onChange needs a function, which it calls with the text of o3s.json on every change")

// settings keeps the page's editor and the menu in step: it tells every listener the settings as they change, through
// the editor or through a command the menu ran, and tells every running menu to read the home anew.
type settings struct {
	mu sync.Mutex
	// last is the settings file as the listeners heard it last, and nil before they heard it.
	last      []byte
	listeners map[int]js.Value
	next      int
	menus     map[chan struct{}]bool
}

// page is the one keeper of the settings for the page.
var page = &settings{listeners: map[int]js.Value{}, menus: map[chan struct{}]bool{}}

// get reads the settings file as text, and null where the home holds none yet.
func (s *settings) get(js.Value, []js.Value) any {
	return promised(func() (any, error) {
		data, ok, err := cli.Settings()
		// Hand back the failure to read and the absent file
		if err != nil || !ok {
			return nil, err
		}
		s.heard(data)
		return string(data), nil
	})
}

// validate holds the text to the rules the settings file follows, and rejects with the first rule it breaks.
func (s *settings) validate(_ js.Value, args []js.Value) any {
	text, err := settingsText(args)
	// Refuse a call without the text
	if err != nil {
		return rejected(err)
	}
	return promised(func() (any, error) {
		return nil, cli.CheckSettings(text)
	})
}

// set writes the text to the home's settings in the shape o3s writes, tells every listener and every running menu,
// and resolves with the file as written.
func (s *settings) set(_ js.Value, args []js.Value) any {
	text, err := settingsText(args)
	// Refuse a call without the text
	if err != nil {
		return rejected(err)
	}
	return promised(func() (any, error) {
		saved, err := cli.SaveSettings(text)
		// Hand back settings that fail the rules or the write
		if err != nil {
			return nil, err
		}
		s.changed(saved)
		return string(saved), nil
	})
}

// onChange calls the function with the text of the settings on every change, and hands back the function that stops
// the calls.
func (s *settings) onChange(_ js.Value, args []js.Value) any {
	// Refuse a call without a function
	if len(args) < 1 || args[0].Type() != js.TypeFunction {
		return jsError(errNoListener)
	}
	s.mu.Lock()
	id := s.next
	s.next++
	s.listeners[id] = args[0]
	s.mu.Unlock()
	var once sync.Once
	// The stop function stays callable for as long as the page lives, so a second call finds it and does nothing
	return js.FuncOf(func(js.Value, []js.Value) any {
		once.Do(func() {
			s.mu.Lock()
			delete(s.listeners, id)
			s.mu.Unlock()
		})
		return nil
	})
}

// ran reads the settings anew once the menu ran a command, and tells every listener where the command changed them.
func (s *settings) ran() {
	data, ok, err := cli.Settings()
	// Leave a home that fails to read or holds no settings to the next change
	if err != nil || !ok {
		return
	}
	s.mu.Lock()
	differs := !bytes.Equal(data, s.last)
	s.last = data
	listeners := s.current()
	s.mu.Unlock()
	// Tell every listener of settings that changed
	if differs {
		tell(listeners, data)
	}
}

// changed takes settings the editor wrote, tells every listener and tells every running menu to read the home anew.
func (s *settings) changed(data []byte) {
	s.mu.Lock()
	s.last = data
	listeners := s.current()
	// Tell every running menu without waiting on it
	for menu := range s.menus {
		select {
		case menu <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
	tell(listeners, data)
}

// heard takes the settings as a listener reads them, so the next change compares with them.
func (s *settings) heard(data []byte) {
	s.mu.Lock()
	s.last = data
	s.mu.Unlock()
}

// current are the listeners as they stand, read while the keeper is locked.
func (s *settings) current() []js.Value {
	out := make([]js.Value, 0, len(s.listeners))
	// Take every listener
	for _, l := range s.listeners {
		out = append(out, l)
	}
	return out
}

// running keeps a menu's channel for as long as it runs, so a change through the editor reaches it, and hands back
// the function that lets it go.
func (s *settings) running() (<-chan struct{}, func()) {
	menu := make(chan struct{}, 1)
	s.mu.Lock()
	s.menus[menu] = true
	s.mu.Unlock()
	return menu, func() {
		s.mu.Lock()
		delete(s.menus, menu)
		s.mu.Unlock()
	}
}

// tell calls every listener with the settings as text.
func tell(listeners []js.Value, data []byte) {
	// Call every listener
	for _, l := range listeners {
		l.Invoke(string(data))
	}
}

// settingsText reads the settings a call hands over as text.
func settingsText(args []js.Value) ([]byte, error) {
	// Refuse a call without the text
	if len(args) < 1 || args[0].Type() != js.TypeString {
		return nil, errNoSettings
	}
	return []byte(args[0].String()), nil
}
