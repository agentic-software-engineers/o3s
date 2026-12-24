package hostd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
)

// grant is the body of an allow: the span the user gives a window, empty to keep the span it asked for.
type grant struct {
	For string `json:"for,omitempty"`
}

// answerCodes are the statuses the control socket answers each refusal of an answer with, and the client reads back.
var answerCodes = map[int]error{
	http.StatusNotFound:            approval.ErrNoEntry,
	http.StatusConflict:            approval.ErrAnswered,
	http.StatusUnprocessableEntity: approval.ErrJobSpan,
}

// handleApprovals serves the queue's entries and the user's answers to them.
func handleApprovals(mux *http.ServeMux, version string, q *approval.Queue) {
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(versionHeader, version)
		writeJSON(w, q.List())
	})
	mux.HandleFunc("POST /v1/approvals/{id}/allow", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, version)
		var g grant
		// Turn away a body that fails to read as a grant
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&g); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var span time.Duration
		// Read the user's own span where they gave one
		if g.For != "" {
			d, err := time.ParseDuration(g.For)
			// Turn away a span that fails to read, or one of zero or below
			if err != nil || d <= 0 {
				http.Error(w, fmt.Sprintf("invalid span %q, want a duration above zero", g.For), http.StatusBadRequest)
				return
			}
			span = d
		}
		e, err := q.Allow(r.PathValue("id"), span)
		answered(w, e, err)
	})
	mux.HandleFunc("POST /v1/approvals/{id}/deny", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, version)
		e, err := q.Deny(r.PathValue("id"))
		answered(w, e, err)
	})
}

// answered writes the entry as answered, or the refusal under its own status.
func answered(w http.ResponseWriter, e approval.Entry, err error) {
	// Write the answered entry where the answer went through
	if err == nil {
		writeJSON(w, e)
		return
	}
	// Name the refusal by its own status
	for code, want := range answerCodes {
		// Take the status of the refusal at hand
		if errors.Is(err, want) {
			http.Error(w, err.Error(), code)
			return
		}
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// writeJSON writes a value as the JSON answer.
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// Approvals asks the process on the control socket for its approval queue, in the order the entries were asked.
func Approvals(ctx context.Context, path string) ([]approval.Entry, error) {
	var out []approval.Entry
	err := call(ctx, path, http.MethodGet, "/v1/approvals", nil, &out)
	return out, err
}

// Allow asks the process on the control socket to grant the entry under the ID, a window for the span given, or for
// the span it asked where the span is zero, and hands back the entry as answered.
func Allow(ctx context.Context, path, id string, span time.Duration) (approval.Entry, error) {
	var g grant
	// Send the user's own span where they gave one
	if span != 0 {
		g.For = span.String()
	}
	body, _ := json.Marshal(g)
	var e approval.Entry
	err := call(ctx, path, http.MethodPost, "/v1/approvals/"+url.PathEscape(id)+"/allow", body, &e)
	return e, err
}

// Deny asks the process on the control socket to refuse the entry under the ID, and hands back the entry as answered.
func Deny(ctx context.Context, path, id string) (approval.Entry, error) {
	var e approval.Entry
	err := call(ctx, path, http.MethodPost, "/v1/approvals/"+url.PathEscape(id)+"/deny", nil, &e)
	return e, err
}

// refusal is an answer the process turned away, in its own words, that unwraps to the queue's error for it.
type refusal struct {
	reason string
	kind   error
}

// Error is the process's own words.
func (r refusal) Error() string { return r.reason }

// Unwrap is the queue's error for the refusal.
func (r refusal) Unwrap() error { return r.kind }

// call sends a request to the control socket and reads its JSON answer into out, handing back a refusal in the
// process's own words.
func call(ctx context.Context, path, method, route string, body []byte, out any) error {
	var in io.Reader
	// Send the body where the request carries one
	if body != nil {
		in = strings.NewReader(string(body))
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://o3s"+route, in)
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
	// Read a refusal in the process's own words
	if resp.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		reason := strings.TrimSpace(string(text))
		// Unwrap a refusal the queue names to its error
		if kind, ok := answerCodes[resp.StatusCode]; ok {
			return refusal{reason: reason, kind: kind}
		}
		return fmt.Errorf("control answered %s: %s", resp.Status, reason)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
