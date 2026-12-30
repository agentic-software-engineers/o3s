package audit

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/config"
)

// product is the name every event gives o3s.
const product = "o3s"

// Options are what a recorder renders its events to.
type Options struct {
	// Log takes the short line of every event, and the lines go nowhere while it is empty.
	Log *slog.Logger
	// File takes every event whole, as one line of OCSF JSON, while OCSF reports true.
	File io.Writer
	// OCSF reports whether the file takes the events, asked at every event so a change to the setting holds at once.
	OCSF func() bool
	// Version is the o3s version the events name.
	Version string
	// Refused takes the name of every ask of the cage the allowlist turns away, at the time its event names, and the
	// names go nowhere while it is empty.
	Refused func(name string, at time.Time)
	// Now tells the time of an event, and the clock does where it is empty.
	Now func() time.Time
}

// Recorder renders each event twice from the same value, a short line in the log and the whole event in the file, so
// the two always agree.
type Recorder struct {
	o  Options
	mu sync.Mutex
}

// New makes a recorder with the options, filling the ones left empty.
func New(o Options) *Recorder {
	// Discard the lines while the options leave the log empty
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	// Keep the file shut while the options leave it or its switch empty
	if o.OCSF == nil || o.File == nil {
		o.OCSF = func() bool { return false }
	}
	// Tell the time by the clock while the options leave it empty
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Recorder{o: o}
}

// record stamps the event with its time and product, logs its short line, and writes it whole where the file takes it.
func (r *Recorder) record(e Event) {
	// Drop the event of a recorder left out
	if r == nil {
		return
	}
	now := r.o.Now()
	e.Time = now.UnixMilli()
	e.Metadata.Product = Product{Name: product, Version: r.o.Version}
	e.Metadata.Version = Version
	r.o.Log.LogAttrs(context.Background(), slog.LevelInfo, short(e))
	// Hand the name of an ask the cage was refused on to the record of refused names
	if name, ok := refusedName(e); ok && r.o.Refused != nil {
		r.o.Refused(name, now)
	}
	// Leave the file alone while the setting is off
	if !r.o.OCSF() {
		return
	}
	line, err := json.Marshal(e)
	// Note an event that fails to encode in the log
	if err != nil {
		r.o.Log.Error("audit event unencodable", "err", err)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// Note a file that fails to take the event in the log
	if _, err := r.o.File.Write(append(line, '\n')); err != nil {
		r.o.Log.Error("audit file unwritable", "err", err)
	}
}

// Start records the host's service starting.
func (r *Recorder) Start() {
	r.record(lifecycle(activityStart, r.version()))
}

// Stop records the host's service stopping.
func (r *Recorder) Stop() {
	r.record(lifecycle(activityStop, r.version()))
}

// Passthrough records a sign-in's real tokens starting or stopping to pass through to the cage.
func (r *Recorder) Passthrough(secret string, on bool) {
	r.record(passthrough(secret, on, r.version()))
}

// Approval records the answer to an approval, the user's own or its timeout's.
func (r *Recorder) Approval(e approval.Entry) {
	r.record(answer(e))
}

// Signature records a signature the cage asked a key for, let through or turned away.
func (r *Recorder) Signature(s Signature) {
	r.record(signature(s))
}

// version is the o3s version the recorder names, empty for a recorder left out.
func (r *Recorder) version() string {
	// Name an empty version for a recorder left out
	if r == nil {
		return ""
	}
	return r.o.Version
}

// In hands back the trail of one phase, which records the decisions of that phase's proxy and DNS.
func (r *Recorder) In(p config.Phase) Trail {
	return Trail{r: r, side: sides[p]}
}

// Job hands back the trail of one phase of a job's run, which records the decisions of that phase's own proxy and DNS.
func (r *Recorder) Job(run JobRun) Trail {
	return Trail{r: r, side: jobSide(run)}
}

// Started records a phase of a job's run starting.
func (r *Recorder) Started(run JobRun) {
	r.record(process(activityLaunch, run, nil))
}

// Ended records a phase of a job's run ending with its exit code.
func (r *Recorder) Ended(run JobRun, code int) {
	r.record(process(activityTerminate, run, &code))
}

// Trail records the decisions of one phase, and records nothing while it is left empty.
type Trail struct {
	r    *Recorder
	side side
}

// Connect records a tunnel over the network, tcp or udp, the cage asked for from a source, empty for the cage's own
// tools, to a host and port, with the address the proxy connected to, empty where it connected to none.
func (t Trail) Connect(from, network, host string, port int, addr string, v Verdict) {
	t.r.record(connect(t.side, from, network, host, port, addr, v))
}

// Request records a web request from a source to a URL, with the secret the proxy swapped in where it swapped one.
func (t Trail) Request(from, method string, u URL, v Verdict, in *Injection) {
	t.r.record(request(t.side, from, method, u, v, in))
}

// Query records a lookup of a name of a record type.
func (t Trail) Query(name, kind string, v Verdict) {
	t.r.record(query(t.side, name, kind, v))
}
