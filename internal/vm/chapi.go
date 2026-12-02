//go:build linux

package vm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
)

// apiBase is where every request of the hypervisor's API goes, the host standing for the socket each request dials.
const apiBase = "http://localhost/api/v1/"

// errRefused marks a request the hypervisor turned away, for a VM it lacks or one in a state that refuses it.
var errRefused = errors.New("the hypervisor refused the request")

// api speaks to the hypervisor of one VM over its API socket, on a connection of its own for every request, so each
// request finds the hypervisor afresh.
type api struct {
	http *http.Client
}

// newAPI reaches the hypervisor that listens on a socket.
func newAPI(socket string) api {
	return api{http: &http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}}}
}

// ping succeeds once the hypervisor answers on its socket.
func (a api) ping(ctx context.Context) error {
	_, err := a.do(ctx, http.MethodGet, "vmm.ping")
	return err
}

// state reads the state the hypervisor names for its VM, such as Running.
func (a api) state(ctx context.Context) (string, error) {
	body, err := a.do(ctx, http.MethodGet, "vm.info")
	// Hand back a VM whose state stays unknown
	if err != nil {
		return "", err
	}
	var info struct {
		State string `json:"state"`
	}
	return info.State, json.Unmarshal(body, &info)
}

// powerButton presses the VM's power button, which asks its system to power off.
func (a api) powerButton(ctx context.Context) error {
	_, err := a.do(ctx, http.MethodPut, "vm.power-button")
	return err
}

// shutdown ends the hypervisor and its VM at once.
func (a api) shutdown(ctx context.Context) error {
	_, err := a.do(ctx, http.MethodPut, "vmm.shutdown")
	return err
}

// do sends one request and hands back the answer's body, an answer outside success read as a refusal.
func (a api) do(ctx context.Context, method, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, apiBase+endpoint, http.NoBody)
	// Hand back a request that fails to build
	if err != nil {
		return nil, err
	}
	resp, err := a.http.Do(req)
	// Hand back a hypervisor out of reach
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	// Hand back an answer that breaks off
	if err != nil {
		return nil, err
	}
	// Turn away an answer outside success, with the hypervisor's own words
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("%s %s: %w: %s %s", method, endpoint, errRefused, resp.Status, bytes.TrimSpace(body))
	}
	return body, nil
}
