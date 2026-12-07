//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// decision is what the audit file holds of one event: its class, its action and the host it names.
type decision struct {
	Class  int
	Action int
	Host   string
}

// auditedDecisions reads the decisions the home's audit file holds.
func auditedDecisions(t *testing.T) []decision {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(paths.Home(homes.Default), "audit.jsonl"))
	// Stop when the audit file stays unread
	if err != nil {
		t.Fatalf("read the audit file: %v", err)
	}
	var out []decision
	// Read every event the file holds
	for line := range strings.Lines(string(data)) {
		var e struct {
			ClassUID    int `json:"class_uid"`
			ActionID    int `json:"action_id"`
			DstEndpoint struct {
				Hostname string `json:"hostname"`
			} `json:"dst_endpoint"`
			Query struct {
				Hostname string `json:"hostname"`
			} `json:"query"`
		}
		// Stop at a line that is no JSON
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("audit line %q: %v", line, err)
		}
		out = append(out, decision{Class: e.ClassUID, Action: e.ActionID, Host: e.DstEndpoint.Hostname + e.Query.Hostname})
	}
	return out
}

// The host process writes the cage's decisions as OCSF events to the audit file beside its log, the allowed host and
// the refused one alike, where the home's settings ask for it.
func TestTheHostWritesTheCagesDecisionsToTheAuditFile(t *testing.T) {
	aCage(t, fmt.Sprintf(`{"ocsf": true, "hosts": [{"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port))

	_, _ = stacktest.Exec(t, "cage", "curl", "-fsS", "--max-time", "20", "-o", "/dev/null", "https://"+fixture.Host)
	_, _ = stacktest.Exec(t, "cage", "curl", "-fsS", "--max-time", "20", "-o", "/dev/null", "https://"+fixture.OtherHost)

	got := auditedDecisions(t)
	// Require an allowed event for the listed host and a denied one for the other
	for host, action := range map[string]int{fixture.Host: 1, fixture.OtherHost: 2} {
		found := false
		// Look for an event that names the host with the action
		for _, d := range got {
			found = found || d.Host == host && d.Action == action
		}
		// Report a host whose decision the file lacks
		if !found {
			t.Errorf("audit file lacks action %d for %s:\n%v", action, host, got)
		}
	}
}
