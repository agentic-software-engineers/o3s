package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// state is what the app shows.
type state int

const (
	// loading works out the next question or the commands.
	loading state = iota
	// asking shows a question.
	asking
	// running shows the output of commands as they run.
	running
	// done shows the output until the user goes back.
	done
)

// Config is what the app reads and runs.
type Config struct {
	// Home reads the home the menu runs in, anew for each dialog, within a context that ends once the user leaves.
	Home func(ctx context.Context) menu.Home
	// Runner runs the commands the dialogs plan.
	Runner Runner
	// Pick switches the home the menu works on, which Home reads from then on.
	Pick func(home string)
	// Start are the answers the menu opens with, such as the group whose view a command named.
	Start menu.Answers
	// Resume are the answers of a view the menu opens at with the home view behind it, as the view a binary that
	// replaced itself was at.
	Resume menu.Answers
	// Reread tells the app the home changed beside it, which it reads anew at the view the user is on.
	Reread <-chan struct{}
	// Version is the version of o3s the header names.
	Version string
	// Background is the shade the app draws for, asked of the terminal where the caller leaves it open.
	Background Background
	// Options set up the program the app runs in, such as the input, the output and the size of a page that embeds
	// the app.
	Options []tea.ProgramOption
	// Tick is the clock the app's timers wait on, the program's own tick where the caller leaves it open.
	Tick func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd
}

// Messages the app's own commands send.
type (
	homeMsg menu.Home
	// rereadMsg tells the app the home changed beside it.
	rereadMsg struct{}
	askedMsg  struct {
		q     menu.Question
		done  bool
		steps []step
		// refresh marks the view asked again for the rows still on their way, which keeps where the user left it.
		refresh bool
	}
	plannedMsg []menu.Command
)

// model is the whole menu: the dialog so far, what it asks, and the output of what it runs.
type model struct {
	cfg Config
	// read reads the home the app runs in, within the context the app runs in.
	read    func() menu.Home
	home    menu.Home
	answers menu.Answers
	steps   []step
	carry   []string
	state   state
	q       menu.Question
	field   field
	// previewTop is the first line of a long preview in view.
	previewTop int
	queue      []menu.Command
	// stale marks a home that changed beside the menu while a dialog, a reading or a run was under way, which the app
	// reads anew once it stands at a view or the home view again.
	stale bool
	// switched marks a dialog whose commands switched the menu to another home, which it goes on in from the home view.
	switched bool
	// resume are the answers the next reading of the home opens at, such as the view a change came from.
	resume menu.Answers
	// revisit is the review the user edits a row of, which the dialog returns to once the row is answered again.
	revisit *revisit
	// spin turns while the app works, and spinning marks a turn on its way.
	spin     spinner.Model
	spinning bool
	// shown marks a run that left something to read on the screen: a note, or the output of a command that prints
	// into the menu.
	shown bool
	// restart marks commands that replace the binary the menu runs, and reopen is the group whose view the new binary
	// opens at once they succeeded.
	restart bool
	reopen  []string
	out     pane
	// progress is where a command in steps stands, which the screen shows in place of its output.
	progress *progress
	stream   stream
	ran      int
	failed   bool
	width    int
	height   int
	// dark marks a dark background, which the fields draw for.
	dark bool
}

// Run shows the menu until the user leaves, or until commands replaced the binary it runs, where it hands back the path
// of the group whose view the new binary opens at. It hands back once every reading of the home it started is over.
func Run(ctx context.Context, cfg Config) ([]string, error) {
	ctx, cancel := context.WithCancel(ctx)
	r := &readings{}
	read := r.of(cfg.Home)
	home := func() menu.Home { return read(ctx) }
	final, err := tea.NewProgram(newModel(cfg, home), append([]tea.ProgramOption{tea.WithContext(ctx)}, cfg.Options...)...).Run()
	cancel()
	r.end()
	m, _ := final.(model)
	return m.reopen, err
}

// readings are the app's readings of the home, which run while the app runs, and which the app waits for before it
// hands back.
type readings struct {
	mu    sync.Mutex
	ended bool
	wg    sync.WaitGroup
}

// of reads the home as read does while the app runs, and hands back an empty home without reading once it ended.
func (r *readings) of(read func(context.Context) menu.Home) func(context.Context) menu.Home {
	return func(ctx context.Context) menu.Home {
		r.mu.Lock()
		// Leave the home unread once the app ended
		if r.ended {
			r.mu.Unlock()
			return menu.Home{}
		}
		r.wg.Add(1)
		r.mu.Unlock()
		defer r.wg.Done()
		return read(ctx)
	}
}

// end lets no reading start from now on and hands back once every reading under way is over.
func (r *readings) end() {
	r.mu.Lock()
	r.ended = true
	r.mu.Unlock()
	r.wg.Wait()
}

// Init reads the home for the first dialog, and asks the terminal for its background where the caller leaves it open.
func (m model) Init() tea.Cmd {
	// Ask the terminal for the background the caller leaves open
	if m.cfg.Background == TerminalBackground {
		return tea.Batch(m.reload(), tea.RequestBackgroundColor, m.awaitReread())
	}
	return tea.Batch(m.reload(), m.awaitReread())
}

// awaitReread waits for the caller to tell the app the home changed beside it, and waits on nothing where the caller
// tells it nothing.
func (m model) awaitReread() tea.Cmd {
	reread := m.cfg.Reread
	// Wait on nothing where the caller tells nothing
	if reread == nil {
		return nil
	}
	return func() tea.Msg {
		<-reread
		return rereadMsg{}
	}
}

// reread reads the home anew where the user looks at the home view or a group's view, and leaves a dialog under way
// and a run to the next reading of the home, so a change beside the menu never takes the user's answers away.
func (m model) reread() (tea.Model, tea.Cmd) {
	// Mark the home for a reading once a run, a reading or a dialog under way is back at a view
	if m.state != asking || len(m.answers) > len(m.group()) {
		m.stale = true
		return m, m.awaitReread()
	}
	m.resume, m.carry = m.group(), m.place()
	return m, tea.Batch(m.reload(), m.awaitReread())
}

// reload reads the home anew.
func (m model) reload() tea.Cmd {
	read := m.read
	return func() tea.Msg { return homeMsg(read()) }
}

// ask works out the next question of the dialog, or that it is done asking, away from the screen.
func (m model) ask() tea.Cmd {
	h, a := m.home, m.answers
	return func() tea.Msg {
		q, done := menu.Next(h, a)
		return askedMsg{q: q, done: done}
	}
}

// askOpened works out the step each answer the menu opened at takes, as a walk to it does, and the question after
// them, away from the screen.
func (m model) askOpened() tea.Cmd {
	h, a, steps := m.home, m.answers, slices.Clone(m.steps)
	return func() tea.Msg {
		// Ask the question of every answer the menu opened at
		for i, s := range steps {
			// Give the answer the step its question takes
			if s.opened {
				q, _ := menu.Next(h, a[:i])
				steps[i] = step{crumb: crumb(q, a[i].Values), kind: q.Kind, trails: menu.Trails(q)}
			}
		}
		q, done := menu.Next(h, a)
		return askedMsg{q: q, done: done, steps: steps}
	}
}

// plan works out the dialog's commands, away from the screen.
func (m model) plan() tea.Cmd {
	h, a := m.home, m.answers
	return func() tea.Msg { return plannedMsg(menu.Plan(h, a)) }
}

// Update follows a message: a key, a resize, a question worked out, or a line of output.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Turn the spinner while the app works, and let it stop once the app asks or shows a result
	if tick, isTick := msg.(spinner.TickMsg); isTick {
		// Stop turning once the work is over and nothing on the screen loads
		if !m.turns() {
			m.spinning = false
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(tick)
		return m, cmd
	}
	next, cmd := m.update(msg)
	n, _ := next.(model)
	// Start turning the spinner where the app begins to work or the screen shows something loading
	if n.turns() && !n.spinning {
		n.spinning = true
		return n, tea.Batch(cmd, n.spin.Tick)
	}
	return next, cmd
}

// turns reports whether the spinner turns: while the app works, and while the question shows something loading.
func (m model) turns() bool {
	return m.busy() || m.state == asking && loads(m.q)
}

// busy reports whether the app works with its result still to come: reading the home, asking the menu, planning, or
// running commands whose output stays off the screen or that tick off their steps.
func (m model) busy() bool {
	return m.state == loading || m.state == running && (!m.shown || m.progress != nil)
}

// update follows a message in the state the app is in.
func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Draw the fields to come for the background the terminal names, the field that asks taking it below
	if bg, isBackground := msg.(tea.BackgroundColorMsg); isBackground {
		m.dark = bg.IsDark()
	}
	// Follow the message
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		// Fit the field that asks to the new size
		if m.state == asking {
			m.field = m.field.Fit(m.width, m.fieldRoom())
		}
		return m, nil
	case homeMsg:
		start, steps := m.cfg.Start, m.steps
		// Open at the view a change came from, where it asks to
		if m.resume != nil {
			start, m.resume = m.resume, nil
		}
		m.home, m.answers, m.steps, m.stale, m.switched, m.revisit = menu.Home(msg), nil, nil, false, false, nil
		// Open at the answers the menu starts with, each kept as the dialog gave it where it gave it before
		for i, a := range start {
			s := step{crumb: strings.Join(a.Values, ", "), kind: menu.Select, trails: true, opened: true}
			// Keep the step the dialog took for an answer it gave before
			if i < len(steps) {
				s = steps[i]
			}
			m.answers, m.steps = m.answers.With(a.Key, a.Values), append(m.steps, s)
		}
		m.state = loading
		return m, m.askOpened()
	case askedMsg:
		return m.asked(msg)
	case rereadMsg:
		return m.reread()
	case refreshMsg:
		return m.refreshed()
	case plannedMsg:
		m.queue, m.failed, m.ran, m.shown = msg, false, 0, false
		m.restart = slices.ContainsFunc(m.queue, func(c menu.Command) bool { return c.Restart })
		m.out, m.progress = pane{}, nil
		m.state = running
		return m.runNext()
	case lineMsg:
		// Move the steps on where a command in steps starts one, and keep every other line for a failure to show
		if key, isStep := menu.StepOf(msg.text); isStep && m.progress != nil {
			p := m.progress.started(key)
			m.progress = &p
			return m, m.stream.next()
		}
		// Mark a step the command reports waiting, with the step it names to take it on
		if key, label, waits := menu.WaitOf(msg.text); waits && m.progress != nil {
			p := m.progress.waited(key, label)
			m.progress = &p
			return m, m.stream.next()
		}
		// Redraw the last line where the command redraws it, and add a line otherwise
		if msg.redraw {
			m.out.redraw(msg.text)
		} else {
			m.out.add(msg.text)
		}
		return m, m.stream.next()
	case endMsg:
		return m.ended(msg)
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.MouseClickMsg:
		return m.click(msg)
	}
	// Pass anything else to the field that asks, such as its cursor
	if m.state == asking {
		var cmd tea.Cmd
		m.field, _, cmd = m.field.Update(msg)
		m.field = m.field.Fit(m.width, m.fieldRoom())
		return m, cmd
	}
	return m, nil
}

// asked shows the next question, or plans the commands of a dialog that is done asking.
func (m model) asked(msg askedMsg) (tea.Model, tea.Cmd) {
	m.steps = slices.Clone(m.steps)
	// Take the step the question gives each answer the menu opened at
	for i := range min(len(m.steps), len(msg.steps)) {
		// Replace a step the dialog still holds as the menu opened at it
		if m.steps[i].opened && !msg.steps[i].opened {
			m.steps[i] = msg.steps[i]
		}
	}
	// Plan the commands once the dialog is done asking
	if msg.done {
		m.revisit = nil
		return m, m.plan()
	}
	// Read a home that changed beside the menu once the dialog is back at a view or the home view
	if m.stale && len(m.answers) <= len(m.group()) {
		m.stale, m.resume, m.carry = false, m.group(), m.place()
		return m, m.reload()
	}
	// Return to the review past the answers the edit leaves as they were
	if m.revisit != nil {
		next, again := m.revisited(msg.q)
		// Give the next answer the edit leaves as it was
		if again {
			return next, next.ask()
		}
		m = next
	}
	q := msg.q
	// Offer the answer the user stepped back from
	if m.carry != nil {
		q.Default, m.carry = m.carry, nil
	}
	f := newField(q, m.dark)
	earlier, wasView := m.field.(view)
	// Keep the marks, the search and the row of the view a refresh asks again
	if v, isView := f.(view); msg.refresh && wasView && isView && v.q.Key == earlier.q.Key {
		f = v.keep(earlier)
	}
	m.q, m.field, m.state, m.previewTop = q, f, asking, 0
	m.field = m.field.Fit(m.width, m.fieldRoom())
	// Ask again for the rows still on their way
	if q.Pending() {
		return m, m.refresh()
	}
	return m, nil
}

// refreshEvery is how often a view asks again for rows still on their way.
const refreshEvery = 300 * time.Millisecond

// refreshMsg asks a view still waiting for rows to ask again.
type refreshMsg struct{}

// refresh asks the view again once refreshEvery passed on the app's clock.
func (m model) refresh() tea.Cmd {
	tick := m.cfg.Tick
	// Wait on the program's own tick where the caller hands no clock
	if tick == nil {
		tick = tea.Tick
	}
	return tick(refreshEvery, func(time.Time) tea.Msg { return refreshMsg{} })
}

// refreshed asks the view in front of the user again, at the tab and the row the user is on, so the rows that came in
// show where they belong.
func (m model) refreshed() (tea.Model, tea.Cmd) {
	v, isView := m.field.(view)
	// Leave a screen that moved on from the view
	if m.state != asking || !isView {
		return m, nil
	}
	// Ask again later while the user holds a row, which a new view would put back
	if v.holding() {
		return m, m.refresh()
	}
	h, a := m.home, m.answers
	return m, func() tea.Msg {
		q, done := menu.Next(h, a)
		return askedMsg{q: q, done: done, refresh: true}
	}
}

// key follows a key press in the state the app is in.
func (m model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Leave at once on Ctrl+C
	if k.String() == "ctrl+c" {
		return m, tea.Quit
	}
	// Follow the key in the state the app is in
	switch m.state {
	case asking:
		// Page through a preview on the paging keys, the question staying in view
		if k.String() == "pgup" || k.String() == "pgdown" {
			l := m.laidOut()
			// Page a preview longer than its room
			if l.overflows() {
				step := l.previewRoom
				// Page back where the key asks it
				if k.String() == "pgup" {
					step = -step
				}
				m.previewTop = min(max(m.previewTop+step, 0), len(l.preview)-l.previewRoom)
				return m, nil
			}
		}
		var r result
		var cmd tea.Cmd
		m.field, r, cmd = m.field.Update(k)
		m.field = m.field.Fit(m.width, m.fieldRoom())
		return m.follow(r, cmd)
	case done:
		// Take the next step a change in steps offers on Enter
		if k.String() == "enter" && m.offersNext() {
			return m.runAfter(m.progress.offered().Command)
		}
		// Go back to the group's view on Esc, and on Enter alike
		if k.String() == "esc" || k.String() == "enter" {
			m.resume, m.carry = m.group(), m.place()
			return m, m.reload()
		}
		m.scroll(k)
	case running:
		m.scroll(k)
	case loading:
	}
	return m, nil
}

// follow takes the outcome of a key on the field: the next question, a step back, or leaving from the home view.
func (m model) follow(r result, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	// Follow what the key did to the field
	switch r.outcome {
	case answered:
		m.answers = m.answers.With(m.q.Key, r.values)
		m.steps = append(m.steps, step{crumb: crumb(m.q, r.values), kind: m.q.Kind, trails: menu.Trails(m.q)})
		m.state = loading
		return m, m.ask()
	case editRow:
		return m.edit(r.values[0])
	case back:
		// Return to the review unchanged from the row the user edits
		if m.revisit != nil && len(m.answers) == m.revisit.at {
			m.answers, m.steps, m.carry, m.revisit = m.revisit.answers, m.revisit.steps, []string{m.revisit.key}, nil
			m.state = loading
			return m, m.ask()
		}
		// Leave from the screen the menu opened at
		if len(m.answers) <= len(m.cfg.Start) {
			return m, tea.Quit
		}
		n := len(m.answers) - 1
		last, kind := m.answers[n], m.steps[n].kind
		m.answers, m.steps = m.answers[:n], m.steps[:n]
		// Carry a shown answer back into its question, and leave a hidden one out
		if kind != menu.Hidden {
			m.carry = last.Values
		}
		m.state = loading
		return m, m.ask()
	case open:
	}
	return m, cmd
}

// revisit is a review the user edits a row of: the answers and steps it stood on, where the edited answer stands among
// them or joins them, the question it edits, and the questions its rows show, whose answers the edit leaves as they
// were.
type revisit struct {
	answers menu.Answers
	steps   []step
	at      int
	key     string
	rows    []string
}

// edit asks again the question a review's row shows, starting from its answer, or the question the dialog went past
// from its default, and keeps the review to return to.
func (m model) edit(key string) (tea.Model, tea.Cmd) {
	rows := make([]string, 0, len(m.q.Rows))
	var unasked *menu.Question
	// Take the question of every row the user edits, and the one the edited row asks where the dialog went past it
	for _, row := range m.q.Rows {
		// Take a row the user edits
		if row.Edit != "" {
			rows = append(rows, row.Edit)
		}
		// Take the question of the edited row
		if row.Edit == key && row.Question != nil {
			unasked = row.Question
		}
	}
	at := slices.IndexFunc(m.answers, func(a menu.Answer) bool { return a.Key == key })
	// Ask the question the dialog went past from its default, the answer joining the others
	if at < 0 && unasked != nil {
		m.revisit = &revisit{answers: m.answers, steps: m.steps, at: len(m.answers), key: key, rows: rows}
		m.q, m.field, m.previewTop = *unasked, newField(*unasked, m.dark), 0
		m.field = m.field.Fit(m.width, m.fieldRoom())
		return m, nil
	}
	// Keep the review where its row names neither an answer nor a question
	if at < 0 {
		return m, nil
	}
	m.revisit = &revisit{answers: m.answers, steps: m.steps, at: at, key: key, rows: rows}
	// Start the question from its answer, a hidden one left out
	if m.steps[at].kind != menu.Hidden {
		m.carry = m.answers[at].Values
	}
	m.answers, m.steps = slices.Clone(m.answers[:at]), slices.Clone(m.steps[:at])
	m.state = loading
	return m, m.ask()
}

// revisited follows the next question while the user edits a review's row: the review itself shows with its cursor on
// the edited row once every row the dialog went past holds its answer again, another row's question takes its answer as
// it was, and a question between them starts from its answer. It reports whether it gave an answer itself, which then
// asks for the question after it.
func (m model) revisited(q menu.Question) (model, bool) {
	r := m.revisit
	// Show the review on the row the user edited, once the rows the dialog went past hold their answers again
	if q.Kind == menu.Review {
		kept, after := false, min(r.at+1, len(r.answers))
		// Give every row the dialog went past its answer as it was
		for i, a := range r.answers[after:] {
			// Keep the answer of a row's question the dialog went past
			if slices.Contains(r.rows, a.Key) && !slices.ContainsFunc(m.answers, func(b menu.Answer) bool { return b.Key == a.Key }) {
				m.answers, m.steps, kept = m.answers.With(a.Key, a.Values), append(m.steps, r.steps[after+i]), true
			}
		}
		// Ask for the review again where it gained answers, which shows its rows from them
		if kept {
			return m, true
		}
		m.carry, m.revisit = []string{r.key}, nil
		return m, false
	}
	i := slices.IndexFunc(r.answers[r.at+1:], func(a menu.Answer) bool { return a.Key == q.Key })
	// Ask a question the review stood without as it is
	if i < 0 {
		return m, false
	}
	i += r.at + 1
	// Give another row's question its answer as it was
	if slices.Contains(r.rows, q.Key) {
		m.answers, m.steps = m.answers.With(q.Key, r.answers[i].Values), append(m.steps, r.steps[i])
		return m, true
	}
	// Start a question between the rows from its answer, a hidden one left out
	if m.carry == nil && r.steps[i].kind != menu.Hidden {
		m.carry = r.answers[i].Values
	}
	return m, false
}

// runNext runs the next command of the dialog, shows a note in its place, or ends once the commands run out.
func (m model) runNext() (tea.Model, tea.Cmd) {
	// Show every note and switch to every home picked before the next command
	for len(m.queue) > 0 && len(m.queue[0].Args) == 0 && (m.queue[0].Note != "" || m.queue[0].Home != "") {
		// Go on in the home picked, from its home view
		if c := m.queue[0]; c.Home != "" {
			m.switched, m.cfg.Start = true, nil
			// Switch to it where the caller switches homes
			if m.cfg.Pick != nil {
				m.cfg.Pick(c.Home)
			}
		}
		// Show the note in the output
		if m.queue[0].Note != "" {
			m.out.add(m.queue[0].Note)
			m.shown = true
		}
		m.queue = m.queue[1:]
	}
	// End once every command ran
	if len(m.queue) == 0 {
		return m.finish()
	}
	c := m.queue[0]
	m.queue, m.ran = m.queue[1:], m.ran+1
	m.shown = m.shown || !c.Quiet && !c.Terminal
	// Show the steps of a command in steps in place of its output
	if c.Progress != nil {
		p := newProgress(*c.Progress)
		m.progress = &p
	}
	m.out.add(dim.Render("$ o3s " + echoed(c.Args)))
	// Hand the terminal to a command that needs it, and come back when it ends
	if c.Terminal {
		return m, m.cfg.Runner.Terminal(c.Args, func(err error, reason string) tea.Msg { return endMsg{err: err, reason: reason} })
	}
	stdin := ""
	// Hand the value the dialog collected over stdin
	if c.Stdin != nil {
		stdin = *c.Stdin
	}
	m.stream = capture(m.cfg.Runner, c.Args, stdin)
	return m, m.stream.next()
}

// finish ends a run whose commands all succeeded: the new binary takes over where a command replaced this one, the
// result stays on the screen where the run left something to read, and the menu goes straight back to where the change
// came from otherwise, as a quiet change, a declined one and a command on the real terminal leave the screen clear.
func (m model) finish() (tea.Model, tea.Cmd) {
	// Leave for the new binary, which opens at the group's view
	if m.restart {
		m.reopen = m.path()
		return m, tea.Quit
	}
	// Keep the steps of a command in steps on the screen, every one ticked off
	if m.progress != nil {
		p := *m.progress
		p.finished = true
		m.progress, m.state = &p, done
		return m, nil
	}
	// Keep a result to read on the screen, naming that every command succeeded
	if m.shown {
		// Name the success of commands that ran
		if m.ran > 0 {
			m.out.add("")
			m.out.add(stateView(status.Done))
		}
		m.state = done
		return m, nil
	}
	m.resume, m.carry = m.group(), m.place()
	return m, m.reload()
}

// ended takes the end of a command: the next one runs, or the dialog stops at a failure.
func (m model) ended(end endMsg) (tea.Model, tea.Cmd) {
	// Run the next command after one that succeeds
	if end.err == nil {
		return m.runNext()
	}
	// Name each failure once, in the command's own words where it left any
	switch {
	case end.reason != "":
		m.out.add(end.reason)
	case !end.told:
		m.out.add("error: " + end.err.Error())
	}
	m.queue, m.failed, m.state = nil, true, done
	// Mark the step a command in steps failed at, which names the failure
	if m.progress != nil {
		p := *m.progress
		p.failed = true
		m.progress = &p
		return m, nil
	}
	m.out.add("")
	m.out.add(stateView(status.Failed))
	return m, nil
}

// offersNext reports whether the screen shows a change in steps that succeeded and offers a next step.
func (m model) offersNext() bool {
	return m.state == done && m.progress != nil && m.progress.finished && m.progress.offered() != nil
}

// runAfter runs a command after a change that succeeded, as a plan of its own.
func (m model) runAfter(c menu.Command) (tea.Model, tea.Cmd) {
	return m.update(plannedMsg{c})
}

// path is the group the dialog runs in, as the menu opens at it, and empty at the home view.
func (m model) path() []string {
	g := m.group()
	// Name an empty path at the home view
	if len(g) == 0 || len(g[0].Values) == 0 {
		return []string{}
	}
	return g[0].Values[:1]
}

// group is the answers that open the view a change came from: the last view the dialog answered, else the group's
// own view, which the answers the menu started with open where they name the same group, and empty at the home view and
// for a change that switched to another home.
func (m model) group() menu.Answers {
	// Open the home view where the dialog lacks a group, switched to another home, or began with a pick in its tabs
	if m.switched || len(m.answers) == 0 || m.answers[0].Key != "do" || len(m.answers[0].Values) > 1 {
		return nil
	}
	// Open the last view the dialog answered, past the group's own
	if i := m.lastView(); i > 1 {
		return slices.Clone(m.answers[:i])
	}
	// Open where the menu started where it started at this group
	if len(m.cfg.Start) > 0 && m.cfg.Start[0].Values[0] == m.answers[0].Values[0] {
		return m.cfg.Start
	}
	return m.answers[:1]
}

// place is where the question the menu reopens at starts: the answer it took when the change began, a view's tab and
// row, the row a new order names, or the choice a group's own question took.
func (m model) place() []string {
	i := len(m.group())
	// Leave the place empty where the answers end at the group
	if i >= len(m.answers) || i >= len(m.steps) || len(m.answers[i].Values) == 0 {
		return nil
	}
	v := m.answers[i].Values
	// Read a choice as it was taken
	if m.steps[i].kind != menu.View {
		return v
	}
	// Read the row a new order names
	if len(v) > 2 && v[1] == menu.Order {
		return []string{v[0], v[2]}
	}
	return v[:min(len(v), 2)]
}

// lastView is where the last answer a view took stands among the answers, and -1 where every answer came from
// elsewhere.
func (m model) lastView() int {
	// Look back from the last answer for one a view took
	for i, s := range slices.Backward(m.steps) {
		// Take an answer a view took
		if s.kind == menu.View {
			return i
		}
	}
	return -1
}

// echoed writes a command line the way a shell takes it: a value with a space or a sign the shell reads quoted, and a
// flag held to the value that follows it, so a broken line keeps the two together.
func echoed(args []string) string {
	parts := make([]string, len(args))
	// Quote every value the shell would split or read
	for i, a := range args {
		parts[i] = a
		// Quote a value that holds a space or a sign the shell reads
		if a == "" || strings.ContainsAny(a, " \t'\"$&|;<>()*?!`\\#~") {
			parts[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	var b strings.Builder
	previous := ""
	// Join the parts, holding a flag to its value
	for i, a := range args {
		// Join the part to the one before it
		if i > 0 {
			sep := " "
			// Hold a flag to the value that follows it
			if strings.HasPrefix(previous, "--") && !strings.HasPrefix(a, "-") {
				sep = nonBreakingSpace
			}
			b.WriteString(sep)
		}
		b.WriteString(parts[i])
		previous = a
	}
	return b.String()
}

// crumb is how an answer shows in the trail of the dialog: a hidden value hidden, a view's tab with the row picked, and
// a row by its label.
func crumb(q menu.Question, values []string) string {
	// Show what the user picked by how it shows
	switch {
	case q.Kind == menu.Hidden:
		return "***"
	case q.Kind == menu.View && len(values) > 0:
		i := slices.IndexFunc(q.Tabs, func(t menu.Tab) bool { return t.Name == values[0] })
		parts := []string{}
		// Name the tab where the view has several
		if len(q.Tabs) > 1 {
			parts = append(parts, values[0])
		}
		// Name a new order, the row or the key picked on a tab that takes one, and how many on a tab that takes marks
		switch {
		case len(values) > 1 && values[1] == menu.Order:
			parts = append(parts, "order")
		case i >= 0 && q.Tabs[i].Multi:
			parts = append(parts, marksChange(q.Tabs[i].Marked, values[1:]))
		case i >= 0 && len(values) > 1:
			parts = append(parts, label(append(slices.Clone(q.Tabs[i].Options), keyOptions(q.Tabs[i])...), values[1]))
		}
		return strings.Join(parts, " / ")
	}
	shown := make([]string, len(values))
	// Show every value by its label
	for j, v := range values {
		shown[j] = label(q.Options, v)
	}
	return strings.Join(shown, ", ")
}

// marksChange names what the marks a tab hands back change against the ones it started with, and how many are marked
// where it started empty or they stay as they started.
func marksChange(before, after []string) string {
	// Count the marks where the tab started empty
	if len(before) == 0 {
		return fmt.Sprintf("%d marked", len(after))
	}
	var parts []string
	// Name the rows marked and unmarked
	for _, c := range []struct {
		n    int
		verb string
	}{{countMissing(after, before), "marks"}, {countMissing(before, after), "unmarks"}} {
		// Name a change that happened
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", c.verb, c.n))
		}
	}
	// Count the marks where they stay as they started
	if len(parts) == 0 {
		return fmt.Sprintf("%d marked", len(after))
	}
	return strings.Join(parts, ", ")
}

// countMissing counts the values of one list the other lacks.
func countMissing(values, from []string) int {
	n := 0
	// Count every value the other list lacks
	for _, v := range values {
		// Count a value the other list lacks
		if !slices.Contains(from, v) {
			n++
		}
	}
	return n
}

// keyOptions are the keys a tab acts on as options, each shown by what it does, so a key's answer reads as its help.
func keyOptions(t menu.Tab) []menu.Option {
	out := make([]menu.Option, len(t.Keys))
	// Take every key by its help
	for i, k := range t.Keys {
		out[i] = menu.Option{Value: k.Value, Label: k.Help}
	}
	return out
}

// label is how a value shows among options: its label stripped of the sign and the dots of a row that leads on, or the
// value itself.
func label(options []menu.Option, value string) string {
	i := slices.IndexFunc(options, func(o menu.Option) bool { return o.Value == value })
	// Show a value outside the options as it is
	if i < 0 {
		return value
	}
	return strings.TrimSuffix(strings.TrimPrefix(options[i].Shown(), "+ "), "…")
}

// frame is the layout the screen draws through, at the terminal's size, with the header naming the home's place and
// the trail.
func (m model) frame() frame {
	return frame{width: m.width, height: m.height, dark: m.dark, version: m.cfg.Version, place: cmp.Or(paths.Short(m.home.Dir), "home "+m.home.Name), trail: m.trail()}
}

// outputRoom is the room the output has below the header, below the steps and the gap after them where a command runs
// in steps, and above the hints of the keys given.
func (m model) outputRoom(keys []key.Binding) int {
	// Leave the steps their room
	if m.progress != nil {
		return m.frame().room(page{title: m.progress.title()}, keys) - len(m.progress.rows(m.width)) - 1
	}
	return m.frame().room(page{}, keys)
}

// outputShows reports whether the screen shows the output: a run's output once it reaches the screen, and the output
// of a change in steps once a step failed, the steps standing in its place until then.
func (m model) outputShows() bool {
	// Show the output of a change in steps where a step failed
	if m.progress != nil {
		return m.progress.failed
	}
	return !m.busy()
}

// paneHeight is the room the output has on this frame, and whether the output pages: the room the paging keys leave
// where the output on the screen runs longer than it, and the whole room otherwise, so the hints the screen shows are
// the hints the room counts.
func (m model) paneHeight() (int, bool) {
	paged := m.outputRoom(m.runKeys(true))
	// Page through output on the screen longer than the room the paging keys leave
	if m.outputShows() && m.out.overflows(m.width, paged) {
		return paged, true
	}
	return m.outputRoom(m.runKeys(false)), false
}

// outputView draws the output in the room it has on this frame.
func (m model) outputView() string {
	height, _ := m.paneHeight()
	return m.out.View(m.width, height)
}

// previewLines are the lines a question shows above it, broken to the width.
func (m model) previewLines() []string {
	var out []string
	// Break every line of the preview
	for _, line := range m.q.Preview {
		out = append(out, wrapped(Colored(line), m.width)...)
	}
	return out
}

// summaryLines are the summary of a question, broken to the width.
func (m model) summaryLines() []string {
	// Skip the summary where the question lacks one
	if m.q.Summary == "" {
		return nil
	}
	return wrapped(m.q.Summary, m.width)
}

// questionRoom is the room the frame leaves the question's content below its heading, above the hints of the keys it
// names with paging counted in wherever the question shows a preview, so the room holds once a long preview pages.
func (m model) questionRoom() int {
	return m.frame().room(m.field.Head(), m.askingKeys(len(m.q.Preview) > 0))
}

// fieldRoom is the room the screen leaves the field's content below the start of a preview and the summary.
func (m model) fieldRoom() int {
	return m.fieldRoomBeside(m.questionRoom(), m.previewLines(), m.summaryLines())
}

// fieldRoomBeside is the room the question's room leaves the field's content below the start of the preview and the
// summary given.
func (m model) fieldRoomBeside(room int, preview, summary []string) int {
	room -= len(summary)
	// Keep room for the start of a preview and the gap below it
	if len(m.q.Preview) > 0 {
		room -= min(len(preview), minPaneLines) + 1
	}
	return max(room, minPaneLines)
}

// layout is a question laid out for one frame: the preview and the summary broken to the width, the field drawn in
// the room the screen leaves it, and the room the preview gets beside them.
type layout struct {
	preview, summary []string
	field            string
	previewRoom      int
}

// laidOut lays the question out once, so a frame draws its field a single time and shares it with the key hints.
func (m model) laidOut() layout {
	room := m.questionRoom()
	l := layout{preview: m.previewLines(), summary: m.summaryLines()}
	l.field = m.field.View(m.width, m.fieldRoomBeside(room, l.preview, l.summary))
	l.previewRoom = max(room-(strings.Count(l.field, "\n")+1)-len(l.summary)-1, minPaneLines)
	return l
}

// overflows reports whether the preview runs longer than its room.
func (l layout) overflows() bool {
	return len(l.preview) > l.previewRoom
}

// question is the page of the question laid out: its heading, then the preview in the room it has, the summary and
// the answers, which stay in view.
func (m model) question(l layout) page {
	p := m.field.Head()
	p.content = append(m.aboveField(l), l.field)
	return p
}

// aboveField draws the lines of the question laid out above its field: the part of the preview in view, the gap below
// it, and the summary.
func (m model) aboveField(l layout) []string {
	lines := l.preview
	// Show the part of a long preview the user paged to
	if l.overflows() {
		top := min(m.previewTop, len(lines)-l.previewRoom)
		lines = lines[top : top+l.previewRoom]
	}
	var out []string
	// Leave a gap between the preview and what stays in view
	if len(lines) > 0 {
		out = append(out, lines...)
		out = append(out, "")
	}
	return append(out, l.summary...)
}

// click hands a click or a tap of the first button on the field to the field, as the line of its view it lands on, and
// follows what it does there as it follows a key.
func (m model) click(c tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	// Leave a click of another button, or one while no question asks, to the terminal's screen as it is
	if c.Button != tea.MouseLeft || m.state != asking {
		return m, nil
	}
	l := m.laidOut()
	top := len(m.frame().top(m.field.Head())) + len(m.aboveField(l))
	var r result
	var cmd tea.Cmd
	m.field, r, cmd = m.field.Update(clickMsg{line: c.Y - top, width: m.width, height: m.fieldRoom()})
	m.field = m.field.Fit(m.width, m.fieldRoom())
	return m.follow(r, cmd)
}

// step is how the dialog took one answer: its crumb in the trail, the kind of question it answered, and whether the
// answer joins the trail.
type step struct {
	crumb  string
	kind   menu.Kind
	trails bool
	// opened marks the step of an answer the menu opened at, whose question the dialog asks for its crumb and kind.
	opened bool
}

// crumbs are the crumbs of the trail, which stops at the action: every answer that picked the dialog that follows or
// named what it goes on with, the other values the dialog takes left to the screens that show them.
func (m model) crumbs() []string {
	var out []string
	// Take every step that joins the trail
	for _, s := range m.steps {
		// Take a step that picked the dialog or named what it goes on with
		if s.trails {
			out = append(out, s.crumb)
		}
	}
	return out
}

// home is the name the trail gives the start screen, the first place of every path.
const home = "home"

// trail is the path of the dialog so far, from the start screen on.
func (m model) trail() string {
	return strings.Join(append([]string{home}, m.crumbs()...), separator)
}

// keys are the keys the screen takes now, as the hints name them, a question's by the layout it shows in.
func (m model) keys(l layout) []key.Binding {
	// Name the keys of the state the app is in
	switch m.state {
	case asking:
		return m.askingKeys(l.overflows())
	case running, done:
		_, paging := m.paneHeight()
		return m.runKeys(paging)
	case loading:
	}
	return []key.Binding{keyLeave}
}

// runKeys are the keys of a run under way or ended, with the keys that page the output where paging is given.
func (m model) runKeys(paging bool) []key.Binding {
	// Name the keys of a run under way, which the user leaves
	if m.state == running {
		// Name scrolling where the output runs longer than the screen
		if paging {
			return []key.Binding{keyMove, keyPage, keyLeave}
		}
		return []key.Binding{keyLeave}
	}
	var keys []key.Binding
	// Name opening the next step where a change in steps offers one
	if m.offersNext() {
		return []key.Binding{keyOpen, keyBack}
	}
	// Name scrolling where the output runs longer than the screen
	if paging {
		keys = append(keys, keyMove, keyPage)
	}
	return append(keys, keyBack)
}

// askingKeys are the keys of the question asked, Esc as leaving on the screen the menu opened at, and the keys that
// page a long preview where paging is given.
func (m model) askingKeys(paging bool) []key.Binding {
	keys := slices.Clone(m.field.Keys())
	// Name Esc as leaving where it steps back from the screen the menu opened at
	if m.field.Escape() == back && len(m.answers) <= len(m.cfg.Start) {
		// Swap the step back for leaving
		for i, k := range keys {
			// Take the binding of Esc
			if k.Help().Key == "esc" {
				keys[i] = keyQuit
			}
		}
	}
	// Name the keys that page a long preview
	if paging {
		keys = append(keys, keyPage)
	}
	return keys
}

// scroll pages through the output on the screen in the room it has on this frame.
func (m *model) scroll(k tea.KeyPressMsg) {
	// Page only output the screen shows
	if !m.outputShows() {
		return
	}
	height, _ := m.paneHeight()
	m.out.scroll(k, m.width, height)
}

// newModel is the app before it reads the home, opening where the configuration says and reading the home with read.
func newModel(cfg Config, read func() menu.Home) model {
	return model{cfg: cfg, read: read, resume: cfg.Resume, spin: spinner.New(spinner.WithSpinner(spinner.Dot)), dark: cfg.Background != LightBackground}
}

// working says that the app works, beside the spinner that turns in the accent text while it does.
func (m model) working() string {
	spin := m.spin
	spin.Style = accentText(m.dark)
	return spin.View() + dim.Render("Working…")
}

// page is what the screen shows in the frame's slots in the state the app is in.
func (m model) page() page {
	p := page{content: []string{m.working()}}
	var l layout
	// Fill the slots of the state
	switch m.state {
	case asking:
		l = m.laidOut()
		p = m.question(l)
	case running, done:
		// Show the steps of a command in steps, and the output where it reaches the screen
		switch {
		case m.progress != nil:
			p = m.stepsPage()
		case m.outputShows():
			p.content = []string{m.outputView()}
		}
	case loading:
	}
	p.keys = m.keys(l)
	frame := accentText(m.dark).Render(strings.TrimSpace(m.spin.View()))
	content := make([]string, len(p.content))
	// Draw the spinner's current frame and the accent in every place a state holds for them
	for i, line := range p.content {
		content[i] = accented(strings.ReplaceAll(line, turningMark, frame), m.dark)
	}
	p.content = content
	return p
}

// stepsPage is the page of a command in steps: the change it makes as the title, then its steps, and below them the
// next step once it succeeded or the output once it failed.
func (m model) stepsPage() page {
	p := page{title: m.progress.title(), content: m.progress.rows(m.width)}
	// Offer the next step of a change that succeeded, and show the output of one that failed
	switch {
	case m.offersNext():
		p.content = append(p.content, "", m.progress.next(m.width))
	case m.outputShows():
		p.content = append(p.content, "", m.outputView())
	}
	return p
}

// View draws the whole screen through the frame, and asks the terminal to report clicks and taps in the SGR form, so a
// click or a tap takes the row it lands on. Terminals keep selecting text with Shift held, or Option on macOS.
func (m model) View() tea.View {
	v := tea.NewView(m.frame().draw(m.page()))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
