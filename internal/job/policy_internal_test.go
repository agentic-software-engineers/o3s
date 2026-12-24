package job

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// aJob is a job that reaches one host, binding its secret with GET alone in the plan and with every method in the
// apply.
func aJob() config.Job {
	b := config.Binding{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}}
	read := b
	read.Methods = []string{fixture.Method}
	return config.Job{
		Name:  fixture.Job,
		Hosts: []config.JobHost{{Name: fixture.Host, Ports: []int{fixture.Port}}},
		Secrets: []config.JobSecret{
			{Binding: read, Host: fixture.Host, Ports: []int{fixture.Port}, Phases: []string{config.PlanPhase}},
			{Binding: b, Host: fixture.Host, Phases: []string{config.ApplyPhase}},
		},
	}
}

// A job's phase reaches its hosts on their ports, over TCP alone.
func TestPolicyLetsTheJobsHostsThroughOnTheirPorts(t *testing.T) {
	p := newPolicy(aJob(), config.PlanPhase, nil)

	rule, ok := p.Rule("tcp", fixture.Host, fixture.Port)
	_, otherPort := p.Rule("tcp", fixture.Host, fixture.OtherPort)
	_, otherHost := p.Rule("tcp", fixture.OtherHost, fixture.Port)
	_, datagrams := p.Rule("udp", fixture.Host, fixture.Port)

	// Require the host on its port alone
	if rule != fixture.Host || !ok || otherPort || otherHost || datagrams {
		t.Errorf("Rule = %q %v, other port %v, other host %v, udp %v, want %s alone", rule, ok, otherPort, otherHost, datagrams, fixture.Host)
	}
}

// A job's phase resolves the names of its hosts alone.
func TestPolicyResolvesTheJobsHostsAlone(t *testing.T) {
	p := newPolicy(aJob(), config.PlanPhase, nil)

	_, own := p.NameRule(fixture.Host)
	_, other := p.NameRule(fixture.OtherHost)

	// Require the job's host alone
	if !own || other {
		t.Errorf("NameRule = own %v, other %v, want the job's host alone", own, other)
	}
}

// Each phase binds the secrets its bindings name, with their rules and the value from the host.
func TestPolicyBindsEachPhasesOwnSecrets(t *testing.T) {
	values := map[string]string{fixture.Secret: fixture.TokenValue}

	plan := newPolicy(aJob(), config.PlanPhase, values).Secrets(fixture.Host)
	apply := newPolicy(aJob(), config.ApplyPhase, values).Secrets(fixture.Host)

	wantPlan := []proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{fixture.HeaderSite}, Methods: []string{fixture.Method}, Ports: []int{fixture.Port}}}
	wantApply := []proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{fixture.HeaderSite}}}
	// Require GET alone in the plan, and every method in the apply
	if diff := cmp.Diff(wantPlan, plan); diff != "" {
		t.Errorf("plan's secrets, diff (-want +got):\n%s", diff)
	}
	// Require every method in the apply
	if diff := cmp.Diff(wantApply, apply); diff != "" {
		t.Errorf("apply's secrets, diff (-want +got):\n%s", diff)
	}
}

// A binding that names no sites carries its secret in the headers.
func TestPolicyCarriesASecretInTheHeadersByDefault(t *testing.T) {
	j := aJob()
	j.Secrets = []config.JobSecret{{Binding: config.Binding{Name: fixture.Secret}, Host: fixture.Host}}

	got := newPolicy(j, config.PlanPhase, nil).Secrets(fixture.Host)

	// Require the header site
	if len(got) != 1 || !cmp.Equal(got[0].Sites, []string{proxy.Header}) {
		t.Errorf("Secrets = %+v, want one in the headers", got)
	}
}
