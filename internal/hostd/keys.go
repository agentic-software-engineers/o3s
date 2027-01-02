package hostd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
)

// ErrOutsideBinding reports a window toward a destination or in a namespace the key's binding leaves out.
var ErrOutsideBinding = errors.New("outside the key's binding")

// Keys are what the control socket tells about the keys the cage signs with, and how it opens their windows.
type Keys struct {
	// Bound hands back the keys the home binds, as its settings hold them now.
	Bound func() []config.Key
	// Agents are the user's agents the signatures go to.
	Agents *sshagent.Agents
	// Windows are the windows open on the host.
	Windows *sshagent.Windows
	// Now tells the time a window opens at, and the clock does where it is empty.
	Now func() time.Time
}

// KeyState is a key the home binds, whether one of the user's agents holds it, and the windows open for it.
type KeyState struct {
	config.Key
	// Held reports whether one of the user's agents the host knows holds the key.
	Held bool `json:"held"`
	// Windows are the key's windows open now.
	Windows []sshagent.Open `json:"windows"`
}

// opening is the body of a window opened ahead of time: the key, its destination or namespace, and how long.
type opening struct {
	approval.Window
	For string `json:"for"`
}

// closing is the body of a close of a key's windows, by the key's fingerprint.
type closing struct {
	Fingerprint string `json:"fingerprint"`
}

// Agent is one of the user's agents a shell reports: a socket on the host, or an agent pipe on the Windows side of WSL
// with the Windows PowerShell that relays it.
type Agent struct {
	// Path is the agent's socket on the host.
	Path string `json:"path,omitempty"`
	// Pipe is the agent's pipe on the Windows side.
	Pipe string `json:"pipe,omitempty"`
	// Relay is the Windows PowerShell that relays the pipe, by its path in WSL.
	Relay string `json:"relay,omitempty"`
}

// handleKeys serves the keys with their windows, a window opened ahead of time, and the reports of the user's agents.
func handleKeys(mux *http.ServeMux, version string, k Keys) {
	// Tell the time by the clock where the keys name no other
	if k.Now == nil {
		k.Now = time.Now
	}
	mux.HandleFunc("GET /v1/keys", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, version)
		writeJSON(w, k.states(r.Context()))
	})
	mux.HandleFunc("POST /v1/keys/open", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, version)
		var o opening
		// Turn away a body that fails to read as an opening
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&o); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		open, code, err := k.open(o)
		// Name a window that fails to open by its own status
		if err != nil {
			http.Error(w, err.Error(), code)
			return
		}
		writeJSON(w, open)
	})
	mux.HandleFunc("POST /v1/keys/close", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, version)
		var c closing
		// Turn away a body that fails to read as a close, or names no fingerprint
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&c); err != nil || c.Fingerprint == "" {
			http.Error(w, "name the key's fingerprint", http.StatusBadRequest)
			return
		}
		k.Windows.Close(c.Fingerprint)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, version)
		var b Agent
		// Turn away a body that fails to read as a report
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&b); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// Turn away a socket of another user, or a pipe or relay o3s starts none of
		if err := k.report(b); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, k.states(r.Context()))
	})
}

// report takes the agent a shell names: a pipe on the Windows side through its relay, and a socket on the host.
func (k Keys) report(b Agent) error {
	// Take a Windows agent through its relay
	if b.Pipe != "" {
		return k.Agents.ReportPipe(b.Pipe, b.Relay)
	}
	return k.Agents.Report(b.Path)
}

// states are the SSH keys the home binds, each with whether an agent holds it and its open windows.
func (k Keys) states(ctx context.Context) []KeyState {
	held := k.Agents.Fingerprints(ctx)
	open := k.Windows.List()
	out := []KeyState{}
	// Tell each key's state
	for _, key := range config.KeysOfKind(k.Bound(), config.KeySSH) {
		s := KeyState{Key: key, Held: held[key.Fingerprint], Windows: []sshagent.Open{}}
		// Take the windows open for the key
		for _, o := range open {
			// Take a window of this key's fingerprint
			if o.Key == key.Fingerprint {
				s.Windows = append(s.Windows, o)
			}
		}
		out = append(out, s)
	}
	return out
}

// open opens a window ahead of time for the key the opening names, by its fingerprint, where the key's binding covers
// it, and names the status of a refusal.
func (k Keys) open(o opening) (sshagent.Open, int, error) {
	span, err := config.ParseFor(o.For)
	// Turn away a span that fails to read
	if err != nil {
		return sshagent.Open{}, http.StatusBadRequest, err
	}
	// Turn away a window toward both a destination and a namespace, or neither
	if (o.Destination == "") == (o.Namespace == "") {
		return sshagent.Open{}, http.StatusBadRequest, fmt.Errorf("%w: a window opens toward one destination or in one namespace", approval.ErrInvalid)
	}
	bound := config.KeysOfKind(k.Bound(), config.KeySSH)
	i := slices.IndexFunc(bound, func(b config.Key) bool { return b.Name == o.Key })
	// Turn away a key the home binds nowhere among its SSH keys
	if i < 0 {
		return sshagent.Open{}, http.StatusNotFound, fmt.Errorf("%w %s", config.ErrUnknownKey, o.Key)
	}
	b := bound[i]
	// Turn away a destination or namespace the binding leaves out
	if o.Destination != "" && !slices.Contains(b.Destinations, o.Destination) || o.Namespace != "" && !slices.Contains(b.Namespaces, o.Namespace) {
		return sshagent.Open{}, http.StatusUnprocessableEntity, fmt.Errorf("%s %s: %w, bind it with o3s key add", o.Key, strings.TrimSpace(o.Destination+" "+o.Namespace), ErrOutsideBinding)
	}
	until := k.Now().Add(span)
	win := approval.Window{Key: b.Fingerprint, Destination: o.Destination, Namespace: o.Namespace}
	k.Windows.Open(win, until)
	return sshagent.Open{Window: win, Until: until}, http.StatusOK, nil
}

// KeyStates asks the process on the control socket for the keys the home binds, with whether an agent holds each and
// the windows open for it.
func KeyStates(ctx context.Context, path string) ([]KeyState, error) {
	var out []KeyState
	err := controlCall(ctx, path, http.MethodGet, "/v1/keys", nil, &out)
	return out, err
}

// OpenWindow asks the process on the control socket to open a window for the span, for the key the window names by
// its binding's name, and hands back the window open, keyed by the key's fingerprint.
func OpenWindow(ctx context.Context, path string, w approval.Window, span time.Duration) (sshagent.Open, error) {
	body, _ := json.Marshal(opening{Window: w, For: span.String()})
	var out sshagent.Open
	err := controlCall(ctx, path, http.MethodPost, "/v1/keys/open", body, &out)
	return out, err
}

// CloseWindows asks the process on the control socket to close every window of the key with the fingerprint.
func CloseWindows(ctx context.Context, path, fingerprint string) error {
	body, _ := json.Marshal(closing{Fingerprint: fingerprint})
	return controlCall(ctx, path, http.MethodPost, "/v1/keys/close", body, nil)
}

// ReportAgent tells the process on the control socket of an agent of the user a shell names, and hands back the key
// states the process answers with once it took the agent, so the keys the agent holds show as held.
func ReportAgent(ctx context.Context, path string, agent Agent) ([]KeyState, error) {
	body, _ := json.Marshal(agent)
	var out []KeyState
	err := controlCall(ctx, path, http.MethodPost, "/v1/agents", body, &out)
	return out, err
}

// controlCall sends a request to the control socket and reads its JSON answer into out, where it asks for one, handing
// back a refusal in the process's own words.
func controlCall(ctx context.Context, path, method, route string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, "http://o3s"+route, strings.NewReader(string(body)))
	// Hand back a request that fails to build
	if err != nil {
		return err
	}
	resp, err := client(path).Do(req)
	// Hand back a process that stays silent
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// Hand back a refusal in the process's own words
	if resp.StatusCode/100 != 2 {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return errors.New(strings.TrimSpace(string(text)))
	}
	// Leave an answer without a body unread
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
