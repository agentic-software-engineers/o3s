package cli

import (
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/portable"
)

// A saved home shows each job with the hosts it reaches and the secrets and keys it works with.
func TestBringsShowsWhatAJobWorksWith(t *testing.T) {
	var out strings.Builder
	c := config.Config{Jobs: []config.Job{{
		Name:    fixture.Job,
		Project: fixture.Project,
		Hosts:   []config.JobHost{{Name: fixture.Subdomain, Ports: []int{fixture.Port}}},
		Secrets: []config.JobSecret{{Name: fixture.Secret, Host: fixture.Subdomain}},
		Plain:   []string{fixture.PlainName},
		Keys:    []config.JobKey{{Name: fixture.AgeKey}},
	}}}

	brings(&out, portable.Home{}, c)

	want := "  Job " + fixture.Job + " for " + fixture.Project + ", reaches " + fixture.Subdomain + ":" + config.JoinPorts([]int{fixture.Port}) +
		", sends " + fixture.Secret + " to " + fixture.Subdomain + ", reads " + fixture.PlainName + ", decrypts with " + fixture.AgeKey + "\n"
	// Require the whole job on its line
	if !strings.Contains(out.String(), want) {
		t.Errorf("brings() printed\n%s\nwant %q", out.String(), want)
	}
}
