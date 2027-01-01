package hostd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
)

// handleRefused serves the names the firewall refused since the time the ask names, in RFC 3339 form.
func handleRefused(mux *http.ServeMux, version string, refused func(time.Time) []blocked.Name) {
	mux.HandleFunc("GET /v1/refused", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, version)
		since, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
		// Turn away an ask whose time fails to read
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(refused(since))
	})
}

// Refused asks the process on the control socket for the names its firewall refused since the time.
func Refused(ctx context.Context, path string, since time.Time) ([]blocked.Name, error) {
	var out []blocked.Name
	route := "/v1/refused?since=" + url.QueryEscape(since.Format(time.RFC3339Nano))
	err := controlCall(ctx, path, http.MethodGet, route, nil, &out)
	return out, err
}
