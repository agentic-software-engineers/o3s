//go:build js && wasm

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall/js"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// aHome keeps a home of the browser's own as the default, and works in its folder.
func aHome(t *testing.T) string {
	t.Helper()
	aMachine(t)
	dir := t.TempDir()
	c := config.New()
	// Stop when the home stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the home stays unrecorded
	if err := homes.Save(homes.Record{Name: homes.Default, Path: dir}); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Chdir(dir)
	return filepath.Join(dir, config.File)
}

// resolved waits for a promise and hands back the value it resolves with and the error it rejects with.
func resolved(t *testing.T, promise js.Value) (js.Value, error) {
	t.Helper()
	var got js.Value
	keep := js.FuncOf(func(_ js.Value, args []js.Value) any {
		got = args[0]
		return args[0]
	})
	defer keep.Release()
	err := settled(t, promise.Call("then", keep))
	return got, err
}

// listening records the text every change hands the page, until the test ends.
func listening(t *testing.T, o3s js.Value) *[]string {
	t.Helper()
	var heard []string
	listener := js.FuncOf(func(_ js.Value, args []js.Value) any {
		heard = append(heard, args[0].String())
		return nil
	})
	t.Cleanup(listener.Release)
	stop := o3s.Call("onChange", listener)
	t.Cleanup(func() { stop.Invoke() })
	return &heard
}

// hostSettings are settings with one host more than a new home's, as an editor types them.
func hostSettings() string {
	return `{"hosts": [{"name": "` + fixture.Host + `", "ports": [443], "neededBy": {"run": ["user"]}}]}`
}

// A page on a machine without a home reads null for the settings.
func TestThePageReadsNoSettingsBeforeAHome(t *testing.T) {
	aMachine(t)

	got, err := resolved(t, api().Call("get"))

	// Require null
	if err != nil || !got.IsNull() {
		t.Errorf("get() = %v, %v, want null", got, err)
	}
}

// A page reads the settings of the home as its file holds them.
func TestThePageReadsTheSettings(t *testing.T) {
	file := aHome(t)
	want, _ := os.ReadFile(file)

	got, err := resolved(t, api().Call("get"))

	// Require the file's text
	if err != nil || got.String() != string(want) {
		t.Errorf("get() = %v, %v, want %q", got, err, want)
	}
}

// Settings the page sets land in the home in the shape o3s writes, and every listener hears them.
func TestThePageSetsTheSettingsAndListenersHearThem(t *testing.T) {
	file := aHome(t)
	o3s := api()
	heard := listening(t, o3s)

	got, err := resolved(t, o3s.Call("set", hostSettings()))
	held, _ := os.ReadFile(file)

	// Require the file as written, handed back and heard once
	if err != nil || got.String() != string(held) || !strings.Contains(string(held), fixture.Host) || len(*heard) != 1 || (*heard)[0] != string(held) {
		t.Errorf("set() = %v, %v, home %q, heard %q, want the host written, handed back and heard once", got, err, held, *heard)
	}
}

// Settings that break a rule stay out of the home, the page learns which rule, and no listener hears of them.
func TestThePageLearnsWhichRuleSettingsBreak(t *testing.T) {
	file := aHome(t)
	before, _ := os.ReadFile(file)
	o3s := api()
	heard := listening(t, o3s)
	broken := `{"unknown": true}`

	_, validated := resolved(t, o3s.Call("validate", broken))
	_, set := resolved(t, o3s.Call("set", broken))
	after, _ := os.ReadFile(file)

	// Require both to name the field, the home as it was, and silence
	if validated == nil || set == nil || !strings.Contains(validated.Error(), "unknown") || string(after) != string(before) || len(*heard) != 0 {
		t.Errorf("validate() = %v, set() = %v, home %q, heard %q, want the field named, the home as it was and silence", validated, set, after, *heard)
	}
}

// Settings that keep the rules pass the check.
func TestThePageValidatesSettings(t *testing.T) {
	aHome(t)

	_, err := resolved(t, api().Call("validate", hostSettings()))

	// Require the settings to pass
	if err != nil {
		t.Errorf("validate() = %v, want nil", err)
	}
}

// A listener the page stopped, once or twice, hears nothing more.
func TestAStoppedListenerHearsNothing(t *testing.T) {
	aHome(t)
	o3s := api()
	var heard []string
	listener := js.FuncOf(func(_ js.Value, args []js.Value) any {
		heard = append(heard, args[0].String())
		return nil
	})
	defer listener.Release()
	stop := o3s.Call("onChange", listener)
	stop.Invoke()
	stop.Invoke()

	_, err := resolved(t, o3s.Call("set", hostSettings()))

	// Require silence
	if err != nil || len(heard) != 0 {
		t.Errorf("set() = %v, heard %q, want silence", err, heard)
	}
}

// A page that calls without the settings as text, or listens without a function, learns why.
func TestThePageLearnsWhatTheSettingsCallsNeed(t *testing.T) {
	aHome(t)
	o3s := api()

	_, set := resolved(t, o3s.Call("set", fixture.TerminalRows))
	_, validated := resolved(t, o3s.Call("validate"))
	listened := failure(o3s.Call("onChange", fixture.TerminalRows))

	// Require the reason for each
	if set == nil || set.Error() != errNoSettings.Error() || validated == nil || validated.Error() != errNoSettings.Error() || listened != errNoListener.Error() {
		t.Errorf("set() = %v, validate() = %v, onChange() = %q, want %v and %v", set, validated, listened, errNoSettings, errNoListener)
	}
}

// The page reads the schema the settings follow and the build's version beside the API.
func TestThePageReadsTheSchemaAndTheVersion(t *testing.T) {
	o3s := api()

	schema, version := o3s.Get("schema"), o3s.Get("version")

	// Require the schema's settings and a version
	if schema.Type() != js.TypeObject || schema.Get("properties").Get("hosts").IsUndefined() || version.Type() != js.TypeString || version.String() == "" {
		t.Errorf("schema = %v, version = %v, want the settings' schema and a version", schema, version)
	}
}

// Listeners hear of a command that changed the settings once it ran, and of a command that left them alone not at all.
func TestListenersHearOfACommandThatChangedTheSettings(t *testing.T) {
	file := aHome(t)
	heard := listening(t, api())
	page.ran()
	*heard = nil
	changed := []byte(strings.Replace(hostSettings(), "443", "8443", 1))
	// Stop when the command's change stays unwritten
	if err := os.WriteFile(file, changed, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	page.ran()
	page.ran()

	// Require the change heard once
	if len(*heard) != 1 || (*heard)[0] != string(changed) {
		t.Errorf("heard %q, want %q once", *heard, changed)
	}
}
