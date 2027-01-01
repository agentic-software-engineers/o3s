package hostd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
)

// askTimeout bounds one question to the control socket.
const askTimeout = 3 * time.Second

// dial reaches the control socket at the path, the way a test replaces with a connection of its own.
var dial = func(ctx context.Context, path string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", path)
}

// client reaches the control socket at the path.
func client(path string) *http.Client {
	return &http.Client{
		Timeout: askTimeout,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx, path)
		}},
	}
}

// GetInfo asks the process on the control socket about itself.
func GetInfo(ctx context.Context, path string) (Info, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://o3s/v1/info", nil)
	// Hand back a request that fails to build
	if err != nil {
		return Info{}, err
	}
	resp, err := client(path).Do(req)
	// Hand back a process that stays silent
	if err != nil {
		return Info{}, err
	}
	defer resp.Body.Close()
	// Hand back an answer other than the info
	if resp.StatusCode != http.StatusOK {
		return Info{}, fmt.Errorf("control answered %s", resp.Status)
	}
	var info Info
	err = json.NewDecoder(resp.Body).Decode(&info)
	return info, err
}

// Shutdown asks the process on the control socket to stop, and waits for its answer for as long as the context lasts,
// since the caller waits for the stop it asks for.
func Shutdown(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://o3s/v1/shutdown", nil)
	// Hand back a request that fails to build
	if err != nil {
		return err
	}
	c := client(path)
	c.Timeout = 0
	resp, err := c.Do(req)
	// Hand back a process that stays silent
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	// Hand back an answer other than the acceptance
	if resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("control answered %s", resp.Status)
	}
	return nil
}

// pushTimeout bounds a push asked for through the control socket, which carries the home's files into the VM.
const pushTimeout = 2 * time.Minute

// Push asks the process on the control socket to push the home's files into its VM at once, and hands back how the
// push went.
func Push(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://o3s/v1/push", nil)
	// Hand back a request that fails to build
	if err != nil {
		return err
	}
	c := client(path)
	c.Timeout = pushTimeout
	resp, err := c.Do(req)
	// Hand back a process that stays silent
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	reason := strings.TrimSpace(string(body))
	// Map the answer to a push that landed, a process that pushes nothing, or the reason a push failed
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		return ErrNoPush
	default:
		return fmt.Errorf("push the home's files: %s", reason)
	}
}

// GetAccess asks the process on the control socket what the live policy lets the cage do.
func GetAccess(ctx context.Context, path string) (access.Access, error) {
	var out access.Access
	err := call(ctx, path, http.MethodGet, "/v1/access", nil, &out)
	return out, err
}
