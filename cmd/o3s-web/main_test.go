//go:build js && wasm

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
	"syscall/js"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/go-cmp/cmp"
	"github.com/muesli/cancelreader"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// aMachine keeps the test's home and the homes it records in folders of its own.
func aMachine(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
}

// settled waits for a promise and hands back the error it rejects with.
func settled(t *testing.T, promise js.Value) error {
	t.Helper()
	ended := make(chan error, 1)
	resolved := js.FuncOf(func(js.Value, []js.Value) any {
		ended <- nil
		return nil
	})
	defer resolved.Release()
	rejected := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ended <- errors.New(args[0].Get("message").String())
		return nil
	})
	defer rejected.Release()

	promise.Call("then", resolved, rejected)

	return <-ended
}

// The manifest the release publishes names the API version and the homes the page's API offers.
func TestTheManifestNamesTheAPIAndItsHomes(t *testing.T) {
	data, err := os.ReadFile(manifestFile)
	// Stop when the manifest stays unread
	if err != nil {
		t.Fatalf("ReadFile(%s) = %v", manifestFile, err)
	}
	var got manifest

	err = json.Unmarshal(data, &got)

	// Require the manifest to name what the API offers
	if diff := cmp.Diff(published, got); err != nil || diff != "" {
		t.Errorf("%s = %v, differs from the API (-want +got):\n%s", manifestFile, err, diff)
	}
}

// The page reads the API version and the homes from the API, as the manifest names them.
func TestThePageReadsTheAPIVersionAndItsHomes(t *testing.T) {
	o3s := api()

	version, homeKinds := o3s.Get("apiVersion").Int(), o3s.Get("homes")

	// Require the version and the one home kept in the browser
	if version != published.APIVersion || homeKinds.Length() != 1 || homeKinds.Index(0).String() != homes.Browser {
		t.Errorf("apiVersion = %d, homes = %v, want %d and [%s]", version, homeKinds, published.APIVersion, homes.Browser)
	}
}

// The page starts the menu, sees it drawn on the terminal it writes to, and learns once the user leaves it.
func TestThePageStartsTheMenuUntilTheUserLeaves(t *testing.T) {
	aMachine(t)
	var drawn strings.Builder
	write := js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := make([]byte, args[0].Length())
		js.CopyBytesToGo(data, args[0])
		drawn.Write(data)
		return nil
	})
	defer write.Release()
	options := js.ValueOf(map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write})

	session := api().Call("start", options)
	session.Call("input", "\x03")
	err := settled(t, session.Get("done"))

	// Require a clean leave on ctrl+c, the menu drawn on the page's terminal under its wordmark
	if err != nil || !markRow.MatchString(ansi.Strip(drawn.String())) {
		t.Errorf("done = %v, terminal:\n%q\nwant a clean leave and the menu drawn", err, drawn.String())
	}
}

// A page learns once the menu took a line it typed, however long it runs, and finds the screen showing all of it.
func TestThePageLearnsOnceTheMenuTookALine(t *testing.T) {
	aMachine(t)
	term := &terminal{}
	write := js.FuncOf(term.write)
	defer write.Release()
	options := js.ValueOf(map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write, "at": nameScreen})
	session := api().Call("start", options)
	ended := watched(session.Get("done"))
	line := strings.Repeat("a", longLine) + lineEnd
	_, asked := term.showing(nameQuestion)

	typedIn(t, session, line)
	card, ok := term.showing(lineEnd)
	session.Call("input", "\x03")

	// Require the screen to show the end of the line, and a clean leave
	if err := <-ended; !asked || !ok || err != nil {
		t.Errorf("done = %v, terminal:\n%s\nwant the line's end %q and a clean leave", err, card, lineEnd)
	}
}

// nameScreen is a screen that asks for a line.
const nameScreen = "job/Jobs/+add/jobName"

// nameQuestion is the question the screen asks for the line.
const nameQuestion = "What is the job called?"

// longLine is a length of line the menu takes key by key over many frames.
const longLine = 500

// lineEnd ends the line the page types, a word the screen shows nowhere else.
const lineEnd = "-" + fixture.Feature + "-end"

// A command the menu hands the terminal to reads what the page types without the marks, and the page learns once the
// command took the text, as it does from the menu.
func TestACommandOnTheTerminalTakesTheTextWithoutItsMark(t *testing.T) {
	k := newKeys()
	want := strings.Repeat(typedLine, 2)
	c := &reading{want: len(want)}
	handed := k.hand(c)
	handed.SetStdin(k)
	ran := make(chan error, 1)
	go func() { ran <- handed.Run() }()

	first, _ := typed(k)(js.Undefined(), []js.Value{js.ValueOf(typedLine)}).(js.Value)
	firstErr := settled(t, first)
	second, _ := typed(k)(js.Undefined(), []js.Value{js.ValueOf(typedLine)}).(js.Value)
	secondErr := settled(t, second)

	// Require both promises settled and the lines alone read by the command
	if runErr := <-ran; firstErr != nil || secondErr != nil || runErr != nil || c.got != want {
		t.Errorf("input() = %v, %v, Run() = %v, command read %q, want %q", firstErr, secondErr, runErr, c.got, want)
	}
}

// A command the menu hands the terminal to reads all the page types, the first line typed while the program still
// hands the terminal over, while the menu's read that the program canceled on the way, still waiting on the input,
// ends and takes nothing.
func TestACommandOnTheTerminalReadsBeforeTheMenusCanceledRead(t *testing.T) {
	k := newKeys()
	entered := make(chan struct{})
	menuInput, err := uv.NewCancelReader(entering{k, entered})
	// Stop on an input the menu fails to read through
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	type read struct {
		n   int
		err error
	}
	menuRead := make(chan read, 1)
	go func() {
		n, err := menuInput.Read(make([]byte, 64))
		menuRead <- read{n, err}
	}()
	<-entered
	want := strings.Repeat(typedLine, 2)
	c := &reading{want: len(want)}
	handed := k.hand(c)
	menuInput.Cancel()
	first, _ := typed(k)(js.Undefined(), []js.Value{js.ValueOf(typedLine)}).(js.Value)
	runtime.Gosched()
	handed.SetStdin(k)
	ran := make(chan error, 1)
	go func() { ran <- handed.Run() }()

	took := []bool{settledIn(t, first), tookIn(t, k, typedLine)}
	_ = k.Close()

	// Require both lines taken by the command and the menu's read ended with nothing
	if got, runErr := <-menuRead, <-ran; !took[0] || !took[1] || runErr != nil || c.got != want || got.n != 0 || !errors.Is(got.err, cancelreader.ErrCanceled) {
		t.Errorf("took %v, Run() = %v, command read %q, menu read %d bytes and %v, want both taken, %q and the menu's read canceled", took, runErr, c.got, got.n, got.err, want)
	}
}

// A hand-over that fails to release the terminal gives the input back to the menu, which reads what the page types
// next.
func TestTheMenuReadsAgainAfterAHandOverThatFailed(t *testing.T) {
	k := newKeys()
	handed := k.hand(&reading{})
	released := errors.New("the terminal stays with the menu")
	back := handed.ended(func(err error) tea.Msg { return err })(released)
	typed(k)(js.Undefined(), []js.Value{js.ValueOf(typedLine)})
	got := make(chan string, 1)
	go func() {
		read := make([]byte, 64)
		n, _ := k.Read(read)
		got <- string(read[:n])
	}()

	// Require the callback's message and the menu reading the line
	select {
	case line := <-got:
		// Require the line the page typed, and the reason handed on
		if err, _ := back.(error); !errors.Is(err, released) || !strings.HasPrefix(line, typedLine) {
			t.Errorf("ended() = %v, menu read %q, want %v and %q first", back, line, released, typedLine)
		}
	case <-time.After(inputPatience):
		t.Errorf("the menu reads nothing after a hand-over that failed")
	}
}

// entering is the input of a reader that says once it starts to read, so a test cancels the reader while it waits.
type entering struct {
	keys    *keys
	entered chan struct{}
}

// Read says the reader started, then reads the keys.
func (e entering) Read(p []byte) (int, error) {
	close(e.entered)
	return e.keys.Read(p)
}

// tookIn types the text and reports whether its input settled while the test waits, as a page awaits the promise.
func tookIn(t *testing.T, k *keys, text string) bool {
	t.Helper()
	took, _ := typed(k)(js.Undefined(), []js.Value{js.ValueOf(text)}).(js.Value)
	return settledIn(t, took)
}

// settledIn reports whether the promise of an input resolved while the test waits.
func settledIn(t *testing.T, took js.Value) bool {
	t.Helper()
	ended := make(chan error, 1)
	go func() { ended <- settled(t, took) }()
	// Wait for the input to settle within the test's patience
	select {
	case err := <-ended:
		return err == nil
	case <-time.After(inputPatience):
		return false
	}
}

// inputPatience is how long the test waits for an input to settle before it names the input lost.
const inputPatience = 5 * time.Second

// typedLine is a line the page types while a command has the terminal, ended by Enter.
const typedLine = "x\r"

// reading is a command on the terminal that reads as many bytes as it wants from its input.
type reading struct {
	in   io.Reader
	want int
	got  string
}

// SetStdin takes the stream the command reads.
func (c *reading) SetStdin(r io.Reader) { c.in = r }

// SetStdout takes the stream the command writes to, which it leaves unused.
func (c *reading) SetStdout(io.Writer) {}

// SetStderr takes the stream the command writes its errors to, which it leaves unused.
func (c *reading) SetStderr(io.Writer) {}

// Run reads the bytes the command wants.
func (c *reading) Run() error {
	got := make([]byte, c.want)
	_, err := io.ReadFull(c.in, got)
	c.got = string(got)
	return err
}

// markRow matches a row of the wordmark, a run of braille cells.
var markRow = regexp.MustCompile(`[\x{2801}-\x{28ff}]{16}`)

// boldColor matches a run the terminal draws in a color and in bold, as the wordmark's first cell is.
var boldColor = regexp.MustCompile(`\x1b\[38;[0-9;]*;1m[\x{2801}-\x{28ff}]`)

// A page's terminal shows the menu's styles as a terminal at a machine does, its wordmark in bold color.
func TestThePageTerminalShowsTheMenuStyles(t *testing.T) {
	aMachine(t)
	var drawn strings.Builder
	write := js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := make([]byte, args[0].Length())
		js.CopyBytesToGo(data, args[0])
		drawn.Write(data)
		return nil
	})
	defer write.Release()
	options := js.ValueOf(map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write})

	session := api().Call("start", options)
	session.Call("input", "\x03")
	err := settled(t, session.Get("done"))

	// Require the wordmark drawn in bold color
	if err != nil || !boldColor.MatchString(drawn.String()) {
		t.Errorf("done = %v, terminal:\n%q\nwant the wordmark in bold color", err, drawn.String())
	}
}

// A page that starts the menu without a terminal to write to learns why.
func TestThePageLearnsTheMenuNeedsATerminal(t *testing.T) {
	options := js.ValueOf(map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows})

	session := api().Call("start", options)

	err := settled(t, session.Get("done"))

	// Require the reason the menu stays closed
	if err == nil || err.Error() != errNoTerminal.Error() {
		t.Errorf("done = %v, want %v", err, errNoTerminal)
	}
}

// A page that names a screen by the map's name finds the menu opened there.
func TestThePageStartsTheMenuAtAScreen(t *testing.T) {
	aMachine(t)
	var session js.Value
	var drawn strings.Builder
	write := js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := make([]byte, args[0].Length())
		js.CopyBytesToGo(data, args[0])
		drawn.Write(data)
		// Leave once the group's screen shows
		if strings.Contains(ansi.Strip(drawn.String()), secretsScreen) {
			session.Call("input", "\x03")
		}
		return nil
	})
	defer write.Release()
	options := js.ValueOf(map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write, "at": "credential"})

	session = api().Call("start", options)
	// Leave once the menu had time enough to draw the screen
	stop := time.AfterFunc(5*time.Second, func() { session.Call("input", "\x03") })
	defer stop.Stop()
	err := settled(t, session.Get("done"))

	// Require a clean leave from the secrets' screen
	if err != nil || !strings.Contains(ansi.Strip(drawn.String()), secretsScreen) {
		t.Errorf("done = %v, terminal:\n%q\nwant a clean leave from the secrets' screen", err, drawn.String())
	}
}

// cageScreen is a screen of a machine home alone.
const cageScreen = "cage"

// notAName is a value a page may pass as at that names no screen.
const notAName = 7

// secretsScreen is a line only the secrets' screen shows.
const secretsScreen = "Add a secret"

// A page that passes null as at finds the menu opened at the main menu, as one that leaves at out.
func TestThePageStartsTheMenuAtNull(t *testing.T) {
	aMachine(t)
	var drawn strings.Builder
	write := js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := make([]byte, args[0].Length())
		js.CopyBytesToGo(data, args[0])
		drawn.Write(data)
		return nil
	})
	defer write.Release()
	options := js.ValueOf(map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write, "at": js.Null()})

	session := api().Call("start", options)
	session.Call("input", "\x03")
	err := settled(t, session.Get("done"))

	// Require a clean leave
	if err != nil {
		t.Errorf("start(at null): done = %v, want a clean leave", err)
	}
}

// A page that names a screen the map lacks, one of a machine home, or one by anything but its name learns why.
func TestThePageLearnsTheScreenIsOutOfReach(t *testing.T) {
	aMachine(t)
	write := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	defer write.Release()
	calls := map[any]string{fixture.AbsentName: cli.ErrNoScreen.Error(), notAName: errNoScreenName.Error(), cageScreen: vm.ErrOnMachine.Error()}

	// Start at every screen out of reach
	for at, want := range calls {
		options := js.ValueOf(map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write, "at": at})

		err := settled(t, api().Call("start", options).Get("done"))

		// Require the reason the menu stays closed
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("start(at %v): done = %v, want %q", at, err, want)
		}
	}
}

// A page that resizes its terminal tells the menu as a terminal does, through an in-band size report on its input.
func TestThePageReportsANewSizeOnTheInput(t *testing.T) {
	k := newKeys()
	got := make([]byte, 64)

	k.resize(fixture.TerminalColumns, fixture.TerminalRows)
	n, err := k.Read(got)

	// Require the report of the rows and the columns
	if want := sizeReport(); err != nil || string(got[:n]) != want {
		t.Errorf("Read() = %q, %v, want %q", got[:n], err, want)
	}
}

// A page that types without text learns why, and the input stays as it was.
func TestThePageLearnsInputNeedsText(t *testing.T) {
	k := newKeys()
	calls := [][]js.Value{nil, {js.ValueOf(fixture.TerminalColumns)}}

	// Hand every call that lacks the text
	for _, args := range calls {
		got, _ := typed(k)(js.Undefined(), args).(js.Value)

		err := settled(t, got)

		// Require the reason the promise rejects with
		if err == nil || err.Error() != errNoText.Error() || k.buf.Len() != 0 {
			t.Errorf("input(%v) = %v, input holds %q, want %q and nothing held", args, err, k.buf.String(), errNoText)
		}
	}
}

// A page that resizes without a size the terminal takes learns why, and the input stays as it was.
func TestThePageLearnsResizeNeedsASize(t *testing.T) {
	k := newKeys()
	calls := [][]js.Value{
		nil,
		{js.ValueOf(fixture.TerminalColumns)},
		{js.ValueOf("wide"), js.ValueOf(fixture.TerminalRows)},
		{js.ValueOf(fixture.TerminalColumns), js.ValueOf(0)},
		{js.ValueOf(fixture.TerminalColumns), js.ValueOf(0.5)},
	}

	// Hand every call that lacks a size the terminal takes
	for _, args := range calls {
		got := resized(k)(js.Undefined(), args)

		// Require the reason as an error the page reads
		if message := failure(got); message != errNoSize.Error() || k.buf.Len() != 0 {
			t.Errorf("resize(%v) = %q, input holds %q, want %q and nothing held", args, message, k.buf.String(), errNoSize)
		}
	}
}

// A page that types and resizes as the API names it hands both to the menu's input, the text with the mark the menu
// meets once it took it.
func TestThePageTypesAndResizes(t *testing.T) {
	k := newKeys()

	typedBack, _ := typed(k)(js.Undefined(), []js.Value{js.ValueOf("q")}).(js.Value)
	resizedBack := resized(k)(js.Undefined(), []js.Value{js.ValueOf(fixture.TerminalColumns), js.ValueOf(fixture.TerminalRows)})

	// Require a promise for the text, nothing back for the size, and both held for the menu
	if want := "q" + markStart + "1" + markEnd + sizeReport(); !typedBack.InstanceOf(js.Global().Get("Promise")) || resizedBack != nil || k.buf.String() != want {
		t.Errorf("input = %v, resize = %v, input holds %q, want a promise, nothing back and %q", typedBack, resizedBack, k.buf.String(), want)
	}
}

// The menu meeting the mark of a text frees the wait for it and leaves the mark out of the menu's messages, while
// every other message reaches the menu as it came.
func TestTheMenuMeetingAMarkFreesTheWait(t *testing.T) {
	k := newKeys()
	took := k.typed("q")
	mark := uv.UnknownOscEvent(markStart + "1" + markEnd)
	other := uv.UnknownOscEvent(markStart + "x" + markEnd)

	kept, passed := k.took(nil, mark), k.took(nil, other)

	// Require the wait freed once the menu meets the mark
	select {
	case <-took:
		// Require the mark kept and the other reply passed on
		if kept != nil || passed != other {
			t.Errorf("took() = %v, %v, want nil and %v", kept, passed, other)
		}
	default:
		t.Errorf("the wait for the text holds after its mark")
	}
}

// failure reads the message of the error a call hands back, and nothing for any other value.
func failure(got any) string {
	v, ok := got.(js.Value)
	// Read the message of an error alone
	if !ok || !v.InstanceOf(js.Global().Get("Error")) {
		return ""
	}
	return v.Get("message").String()
}

// sizeReport is the in-band size report a terminal of the fixture's size writes, rows before columns.
func sizeReport() string {
	return fmt.Sprintf("\x1b[48;%d;%d;0;0t", fixture.TerminalRows, fixture.TerminalColumns)
}
