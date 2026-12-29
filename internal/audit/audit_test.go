package audit_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// rendered is what a recorder wrote: the log's records and the file's lines.
type rendered struct {
	log  bytes.Buffer
	file bytes.Buffer
}

// records reads the log's records.
func (r *rendered) records(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	// Read every record the log holds
	for line := range strings.Lines(r.log.String()) {
		var rec map[string]any
		// Stop at a record that is no JSON
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log record %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

// events reads the file's events.
func (r *rendered) events(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	// Read every line the file holds
	for line := range strings.Lines(r.file.String()) {
		var e map[string]any
		// Stop at a line that is no JSON
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("audit line %q: %v", line, err)
		}
		out = append(out, e)
	}
	return out
}

// aRecorder makes a recorder at the fixture's moment and version, with the OCSF file switched as given.
func aRecorder(ocsf bool) (*audit.Recorder, *rendered) {
	out := &rendered{}
	r := audit.New(audit.Options{
		Log:     slog.New(slog.NewJSONHandler(&out.log, nil)),
		File:    &out.file,
		OCSF:    func() bool { return ocsf },
		Version: fixture.Version,
		Now:     func() time.Time { return fixture.Now },
	})
	return r, out
}

// aRun is the fixture's job in a phase, at its commit and plan.
func aRun(phase string) audit.JobRun {
	return audit.JobRun{ID: fixture.JobRunID, Job: fixture.Job, Phase: phase, Project: fixture.GitHost + "/" + fixture.Repo, Commit: fixture.Commit, PlanHash: fixture.PlanHash}
}

// decisions are the decisions o3s records, one for every class and case.
var decisions = map[string]func(r *audit.Recorder){
	"approval of a window allowed": func(r *audit.Recorder) {
		w := approval.Request{Window: &approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, For: time.Hour}
		r.Approval(approval.Entry{Request: w, ID: fixture.ApprovalID, Asked: fixture.Now, Answered: fixture.Now, State: status.Allowed, By: approval.ByUser})
	},
	"approval of a signing window allowed": func(r *audit.Recorder) {
		w := approval.Request{Window: &approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}, For: time.Hour}
		r.Approval(approval.Entry{Request: w, ID: fixture.ApprovalID, Asked: fixture.Now, Answered: fixture.Now, State: status.Allowed, By: approval.ByUser})
	},
	"approval of a job denied": func(r *audit.Recorder) {
		j := approval.Request{Job: &approval.Job{Name: fixture.Job, Step: approval.StepPlan, Project: fixture.GitHost + "/" + fixture.Repo, Commit: fixture.Commit, PlanHash: fixture.PlanHash}, For: time.Hour}
		r.Approval(approval.Entry{Request: j, ID: fixture.OtherApprovalID, Asked: fixture.Now, Answered: fixture.InAnHour, State: status.Denied, By: approval.ByTimeout})
	},
	"approval of a job's policy allowed": func(r *audit.Recorder) {
		j := approval.Request{Job: &approval.Job{Name: fixture.Job, Step: approval.StepPolicy, Project: fixture.GitHost + "/" + fixture.Repo, Commit: fixture.Commit}, For: time.Hour}
		r.Approval(approval.Entry{Request: j, ID: fixture.ApprovalID, Asked: fixture.Now, Answered: fixture.Now, State: status.Allowed, By: approval.ByUser})
	},
	"signature of a login allowed": func(r *audit.Recorder) {
		r.Signature(audit.Signature{Key: fixture.Key, Fingerprint: fixture.Fingerprint, User: fixture.SSHUser, Destination: fixture.SSHHost, Rule: audit.Window, Allowed: true})
	},
	"signature in a namespace denied": func(r *audit.Recorder) {
		r.Signature(audit.Signature{Key: fixture.Key, Fingerprint: fixture.Fingerprint, Namespace: fixture.OtherNamespace, Rule: audit.Elsewhere})
	},
	"signature of a login to an unbound session denied": func(r *audit.Recorder) {
		r.Signature(audit.Signature{Key: fixture.Key, Fingerprint: fixture.Fingerprint, User: fixture.SSHUser, Rule: audit.UnboundSession})
	},
	"signature of an unread request denied": func(r *audit.Recorder) {
		r.Signature(audit.Signature{Key: fixture.Key, Fingerprint: fixture.Fingerprint, Rule: audit.Unknown})
	},
	"build query allowed": func(r *audit.Recorder) {
		r.In(config.Build).Query(fixture.Host, "A", audit.Listed(fixture.Host, true))
	},
	"connect allowed": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "tcp", fixture.Host, fixture.Port, fixture.Address, audit.Listed(fixture.Host, true))
	},
	"connect allowed from a container": func(r *audit.Recorder) {
		r.In(config.Run).Connect(fixture.Source, "tcp", fixture.Host, fixture.Port, fixture.Address, audit.Listed(fixture.Host, true))
	},
	"connect allowed to an address": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "tcp", fixture.Address, fixture.Port, fixture.Address, audit.Listed(fixture.Address, true))
	},
	"connect allowed to an address in a range": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "tcp", fixture.RangeAddress, fixture.Port, fixture.RangeAddress, audit.Listed(fixture.Range, true))
	},
	"connect inward": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "tcp", fixture.Host, fixture.Port, "", audit.Denied(audit.Inward))
	},
	"connect intercepted": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "tcp", fixture.Subdomain, fixture.Port, "", audit.Listed(fixture.Subdomain, true))
	},
	"connect refused": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "tcp", fixture.RefusedName, fixture.Port, "", audit.Listed("", false))
	},
	"connect over udp allowed": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "udp", fixture.Host, fixture.Port, fixture.Address, audit.Listed(fixture.Host, true))
	},
	"connect over udp sealed": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "udp", fixture.Subdomain, fixture.Port, "", audit.Denied(audit.Sealed))
	},
	"connect unreached": func(r *audit.Recorder) {
		r.In(config.Run).Connect("", "tcp", fixture.Host, fixture.Port, "", audit.Unreached(fixture.Host))
	},
	"job apply ended": func(r *audit.Recorder) {
		r.Ended(aRun(config.ApplyPhase), 1)
	},
	"job plan started": func(r *audit.Recorder) {
		r.Started(aRun(config.PlanPhase))
	},
	"job query refused": func(r *audit.Recorder) {
		r.Job(aRun(config.PlanPhase)).Query(fixture.RefusedName, "A", audit.Listed("", false))
	},
	"job request with a secret": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.Subdomain, Path: "/", Port: fixture.Port, Scheme: "https"}
		r.Job(aRun(config.ApplyPhase)).Request("", http.MethodPost, u, audit.Listed(fixture.Subdomain, true), &audit.Injection{Secret: fixture.Secret, Sites: []string{fixture.HeaderSite}})
	},
	"query allowed": func(r *audit.Recorder) {
		r.In(config.Run).Query(fixture.Host, "A", audit.Listed(fixture.Host, true))
	},
	"query refused": func(r *audit.Recorder) {
		r.In(config.Run).Query(fixture.RefusedName, "AAAA", audit.Listed("", false))
	},
	"request allowed": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.Host, Path: "/", Port: 80, Scheme: "http"}
		r.In(config.Run).Request("", http.MethodGet, u, audit.Listed(fixture.Host, true), nil)
	},
	"request misdirected": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.OtherHost, Path: "/", Port: fixture.Port, Scheme: "https"}
		r.In(config.Run).Request("", http.MethodGet, u, audit.Denied(audit.Misdirected), nil)
	},
	"request of an unnamed method": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.Host, Path: "/", Port: 80, Scheme: "http"}
		r.In(config.Run).Request("", "PROPFIND", u, audit.Listed(fixture.Host, true), nil)
	},
	"request refused": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.RefusedName, Path: "/", Port: 80, Scheme: "http"}
		r.In(config.Run).Request("", http.MethodGet, u, audit.Listed("", false), nil)
	},
	"request with a secret": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.Subdomain, Path: "/v1", Port: fixture.Port, Scheme: "https"}
		in := &audit.Injection{Secret: fixture.Secret, Sites: []string{"header:authorization", "query"}}
		r.In(config.Run).Request(fixture.Source, http.MethodPost, u, audit.Listed(fixture.Subdomain, true), in)
	},
	"request with an unreadable exchange": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.Subdomain, Path: fixture.TokenPath, Port: fixture.Port, Scheme: "https"}
		r.In(config.Run).Request(fixture.Source, http.MethodGet, u, audit.Denied(audit.UnreadableExchange), &audit.Injection{Secret: fixture.Secret})
	},
	"request with a token off the endpoint": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.Subdomain, Path: fixture.TokenPath + ".json", Port: fixture.Port, Scheme: "https"}
		r.In(config.Run).Request(fixture.Source, http.MethodPost, u, audit.Denied(audit.TokenOffEndpoint), &audit.Injection{Secret: fixture.Secret})
	},
	"request with a sign-in passing through": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.Host, Path: fixture.EndpointPath, Port: fixture.Port, Scheme: "https"}
		in := &audit.Injection{Secret: fixture.SignIn, Mode: audit.Passthrough}
		r.In(config.Run).Request("", http.MethodPost, u, audit.Listed(fixture.Host, true), in)
	},
	"request with an unvouched stand-in": func(r *audit.Recorder) {
		u := audit.URL{Hostname: fixture.Host, Path: "/v1", Port: fixture.Port, Scheme: "https"}
		r.In(config.Run).Request("", http.MethodGet, u, audit.Denied(audit.UnknownStandIn), nil)
	},
	"passthrough on":  func(r *audit.Recorder) { r.Passthrough(fixture.SignIn, true) },
	"passthrough off": func(r *audit.Recorder) { r.Passthrough(fixture.SignIn, false) },
	"service started": func(r *audit.Recorder) { r.Start() },
	"service stopped": func(r *audit.Recorder) { r.Stop() },
}

// Every decision lands in the file as the OCSF event its golden holds.
func TestEveryDecisionWritesItsEvent(t *testing.T) {
	// Record every decision with a recorder of its own
	for name, decide := range decisions {
		t.Run(name, func(t *testing.T) {
			r, out := aRecorder(true)

			decide(r)

			var indented bytes.Buffer
			// Stop at a file that holds other than one line of JSON
			if err := json.Indent(&indented, bytes.TrimSuffix(out.file.Bytes(), []byte("\n")), "", "  "); err != nil || strings.Count(out.file.String(), "\n") != 1 {
				t.Fatalf("audit file = %q, %v, want one line of JSON", out.file.String(), err)
			}
			golden.RequireEqual(t, indented.String()+"\n")
		})
	}
}

// Every decision lands in the log as the short line its golden holds.
func TestEveryDecisionLogsItsShortLine(t *testing.T) {
	// Record every decision with a recorder of its own
	for name, decide := range decisions {
		t.Run(name, func(t *testing.T) {
			r, out := aRecorder(false)

			decide(r)

			records := out.records(t)
			// Stop at a log that holds other than one record
			if len(records) != 1 {
				t.Fatalf("log records = %v, want one", records)
			}
			// Require the record at the info level
			if records[0]["level"] != "INFO" {
				t.Errorf("level = %v, want INFO", records[0]["level"])
			}
			golden.RequireEqual(t, records[0]["msg"].(string)+"\n")
		})
	}
}

// Every decision's event follows OCSF 1.10 for its class and the profiles it declares.
func TestEveryEventFollowsOCSF(t *testing.T) {
	schemas := theVendoredSchemas(t)
	// Record every decision with a recorder of its own
	for name, decide := range decisions {
		t.Run(name, func(t *testing.T) {
			r, out := aRecorder(true)
			decide(r)

			err := schemas.check(out.events(t)[0])

			// Report an event OCSF turns away
			if err != nil {
				t.Errorf("event breaks OCSF: %v\n%s", err, out.file.String())
			}
		})
	}
}

// The file stays untouched while the setting is off, and the log takes the line either way.
func TestTheFileTakesEventsWhileTheSettingIsOn(t *testing.T) {
	r, out := aRecorder(false)

	r.In(config.Run).Connect("", "tcp", fixture.Host, fixture.Port, fixture.Address, audit.Listed(fixture.Host, true))

	// Require the line in the log and the file left empty
	if out.file.Len() != 0 || len(out.records(t)) != 1 {
		t.Errorf("file = %q, log = %q, want an empty file and one line", out.file.String(), out.log.String())
	}
}

// A change to the setting holds for the next event, as the recorder asks the setting at every event.
func TestTheSettingHoldsAtTheNextEvent(t *testing.T) {
	on := false
	var file bytes.Buffer
	r := audit.New(audit.Options{File: &file, OCSF: func() bool { return on }})
	trail := r.In(config.Run)
	trail.Connect("", "tcp", fixture.Host, fixture.Port, fixture.Address, audit.Listed(fixture.Host, true))
	on = true

	trail.Connect("", "tcp", fixture.OtherHost, fixture.Port, fixture.Address, audit.Listed(fixture.OtherHost, true))

	// Require the event after the change alone
	if lines := strings.Count(file.String(), "\n"); lines != 1 || !strings.Contains(file.String(), fixture.OtherHost) {
		t.Errorf("file = %q, want the second event alone", file.String())
	}
}

// The cage's asks the allowlist turns away hand their name to the record of refused names, and no other decision
// does, a job's own asks included, since a name allowed from that record opens to the cage alone.
func TestTheCagesUnlistedAsksNameTheirHost(t *testing.T) {
	got := map[string][]string{}
	// Record every decision with a recorder of its own
	for name, decide := range decisions {
		r := audit.New(audit.Options{Now: func() time.Time { return fixture.Now }, Refused: func(host string, at time.Time) {
			// Require the event's own time
			if !at.Equal(fixture.Now) {
				t.Errorf("%s: refused at %v, want %v", name, at, fixture.Now)
			}
			got[name] = append(got[name], host)
		}})

		decide(r)
	}

	// Require the refused connect, query and request of the cage to name their host
	want := map[string][]string{
		"connect refused": {fixture.RefusedName},
		"query refused":   {fixture.RefusedName},
		"request refused": {fixture.RefusedName},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("refused names (-want +got):\n%s", diff)
	}
}
