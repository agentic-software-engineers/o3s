package audit

import (
	"cmp"
	"net"
	"net/http"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// The rules that turn an ask away, apart from the allowlist's entries, which only ever let one through.
const (
	// Unlisted turns away what lies outside the phase's allowlist.
	Unlisted = "unlisted"
	// Inward turns away a listed name whose address leads into a network or to a machine's own services.
	Inward = "inward"
	// Misdirected turns away a request for another host inside the tunnel of a host with a secret.
	Misdirected = "misdirected"
	// Unpinned turns away a host with pins whose certificate shows a key its pins leave out.
	Unpinned = "unpinned"
	// Sealed turns away datagrams to a host with a secret, which the proxy places in its streams alone.
	Sealed = "sealed"
	// UnreadableExchange turns away an answer that buys tokens with a secret, which the proxy cannot keep the tokens of.
	UnreadableExchange = "exchange.unreadable"
	// TokenOffEndpoint turns away an answer that hands back a token off its binding's token endpoint.
	TokenOffEndpoint = "exchange.offendpoint"
	// UnknownStandIn turns away a stand-in in an auth header that no grant of the home issued.
	UnknownStandIn = "standin.unknown"
	// EndedStandIn turns away a stand-in of a sign-in whose grant ended.
	EndedStandIn = "standin.ended"
	// UnboundStandIn turns away a stand-in of a sign-in the host binds none of.
	UnboundStandIn = "standin.unbound"
)

// Unreachable names, where a refusal names its verdict, an ask the allowlist let through whose host stayed out of reach.
const Unreachable = "unreachable"

// Passthrough is the mode of a sign-in whose real tokens reach the cage.
const Passthrough = "passthrough"

// The rule types, which say whether a rule lets an ask through or turns it away.
const (
	allowRule = "allow"
	denyRule  = "deny"
)

// Verdict is what decided an ask and whether it went through.
type Verdict struct {
	// Rule names the allowlist's entry that let the ask through, or the rule that turned it away.
	Rule string
	// Allowed reports whether the ask went through.
	Allowed bool
	// Unreached reports an ask the allowlist let through whose host stayed out of reach.
	Unreached bool
}

// Listed is the verdict of the allowlist on an ask: let through by the entry it names, or turned away as unlisted.
func Listed(entry string, ok bool) Verdict {
	// Turn away an ask outside the allowlist
	if !ok {
		return Denied(Unlisted)
	}
	return Verdict{Rule: entry, Allowed: true}
}

// Unreached is the verdict on an ask the entry let through whose host stayed out of reach.
func Unreached(entry string) Verdict {
	return Verdict{Rule: entry, Allowed: true, Unreached: true}
}

// Denied is the verdict of a rule that turns an ask away.
func Denied(rule string) Verdict {
	return Verdict{Rule: rule}
}

// Name is how a refusal names the verdict: the rule that turned the ask away, or Unreachable for a host out of reach.
func (v Verdict) Name() string {
	// Name a host out of reach apart from the entry that let it through
	if v.Unreached {
		return Unreachable
	}
	return v.Rule
}

// Injection names the secret the proxy swapped into a request and the sites it went to.
type Injection struct {
	// Secret is the secret's name.
	Secret string
	// Sites are where in the request the secret went, a header by its name, or cert where it went as the client
	// certificate.
	Sites []string
	// Mode is passthrough for a sign-in whose real tokens the request carries as the cage holds them, and empty where
	// the proxy swapped stand-ins.
	Mode string
}

// side names the parts of a phase that its events name: the phase, who asks, and the services of the host that answer.
type side struct {
	phase  string
	source string
	proxy  relay.Service
	dns    relay.Service
}

// sides holds the parts of the cage's and the builds' phases.
var sides = map[config.Phase]side{
	config.Build: {phase: string(config.Build), source: "build", proxy: relay.BuildProxy, dns: relay.BuildDNS},
	config.Run:   {phase: string(config.Run), source: "cage", proxy: relay.Proxy, dns: relay.DNS},
}

// jobSource leads the name a job asks by, before the job's own name.
const jobSource = "job "

// jobSide is the side of a job's phase: the job asks by its name, through a proxy and DNS of its own that answer on the
// proxy and dns sockets of the job's own folder.
func jobSide(run JobRun) side {
	return side{phase: run.Phase, source: jobSource + run.Job, proxy: relay.Proxy, dns: relay.DNS}
}

// decided fills what every decision carries: the verdict as action, disposition, severity and rule in its phase.
func decided(e Event, s side, v Verdict, profiles ...string) Event {
	e.TypeUID = e.ClassUID*100 + e.ActivityID
	e.Metadata.Profiles = profiles
	e.ActionID, e.DispositionID, e.SeverityID = actionAllowed, dispositionAllowed, severityInformation
	e.FirewallRule = &Rule{Name: v.Rule, Type: allowRule, Condition: "phase=" + s.phase}
	// Mark a turned away ask as blocked and of low severity
	if !v.Allowed {
		e.ActionID, e.DispositionID, e.SeverityID = actionDenied, dispositionBlocked, severityLow
		e.FirewallRule.Type = denyRule
	}
	return e
}

// source is the side that asks, by the side's name and by its address where the ask names one.
func source(s side, ip string) *Endpoint {
	return &Endpoint{Name: s.source, IP: ip}
}

// target is the host an ask goes to, by its address where it is one and by its name otherwise, with the address the
// proxy connected to where it names one.
func target(host string, port int, addr string) *Endpoint {
	// Name an address as an address
	if net.ParseIP(host) != nil {
		return &Endpoint{IP: host, Port: port}
	}
	return &Endpoint{Hostname: host, IP: addr, Port: port}
}

// connect is the event of a tunnel over the network, tcp or udp, the cage asks for, once the proxy decided it: opened
// on the address it connected to, refused where a rule turned it away, and failed where the host stayed out of reach.
func connect(p side, from, network, host string, port int, addr string, v Verdict) Event {
	activity := activityOpen
	// Record a turned away tunnel as refused
	if !v.Allowed {
		activity = activityRefuse
	}
	// Record a tunnel let through to a host out of reach as failed
	if v.Unreached {
		activity = activityFail
	}
	e := Event{
		ActivityID:     activity,
		CategoryUID:    categoryNetwork,
		ClassUID:       classNetwork,
		SrcEndpoint:    source(p, from),
		DstEndpoint:    target(host, port, addr),
		ProxyEndpoint:  &Endpoint{SvcName: string(p.proxy)},
		ConnectionInfo: &Connection{DirectionID: directionOutbound, ProtocolName: network},
	}
	return decided(e, p, v, profileNetworkProxy, profileSecurityControl)
}

// request is the event of one web request the proxy carries or turns away, with the secret it swapped in where it
// swapped one.
func request(p side, from, method string, u URL, v Verdict, in *Injection) Event {
	activity, name := httpActivity(method)
	e := Event{
		ActivityID:    activity,
		ActivityName:  name,
		CategoryUID:   categoryNetwork,
		ClassUID:      classHTTP,
		SrcEndpoint:   source(p, from),
		DstEndpoint:   target(u.Hostname, u.Port, ""),
		ProxyEndpoint: &Endpoint{SvcName: string(p.proxy)},
		HTTPRequest:   &Request{Method: method, URL: u},
	}
	// Name the secret and its sites where the proxy swapped one in
	if in != nil {
		e.Unmapped = &Unmapped{Secret: in.Secret, Sites: in.Sites, Mode: in.Mode}
	}
	return decided(e, p, v, profileNetworkProxy, profileSecurityControl)
}

// httpMethods are the activities OCSF gives the common methods.
var httpMethods = map[string]int{
	http.MethodConnect: 1,
	http.MethodDelete:  2,
	http.MethodGet:     3,
	http.MethodHead:    4,
	http.MethodOptions: 5,
	http.MethodPatch:   9,
	http.MethodPost:    6,
	http.MethodPut:     7,
	http.MethodTrace:   8,
}

// httpActivity is the activity of a method, and the method's own name for one OCSF leaves unnamed.
func httpActivity(method string) (int, string) {
	// Take the activity OCSF gives the method
	if id, ok := httpMethods[method]; ok {
		return id, ""
	}
	return activityOther, method
}

// query is the event of a name lookup the DNS answers from the nameservers, or answers as missing.
func query(p side, name, kind string, v Verdict) Event {
	e := Event{
		ActivityID:  activityQuery,
		CategoryUID: categoryNetwork,
		ClassUID:    classDNS,
		SrcEndpoint: source(p, ""),
		DstEndpoint: &Endpoint{SvcName: string(p.dns)},
		Query:       &Query{Hostname: name, Type: kind},
	}
	// Answer a turned away name as missing
	if !v.Allowed {
		e.RcodeID = rcodeNXDomain
	}
	return decided(e, p, v, profileSecurityControl)
}

// passthrough is the event of a sign-in's real tokens starting or stopping to pass through to the cage, which the host
// takes up from the home's settings.
func passthrough(secret string, on bool, version string) Event {
	activity := activityDisable
	// Name the switch that lets the tokens through
	if on {
		activity = activityEnable
	}
	e := lifecycle(activity, version)
	e.Application.Name = "o3s passthrough"
	e.Unmapped = &Unmapped{Secret: secret}
	return e
}

// lifecycle is the event of the host's service starting or stopping.
func lifecycle(activity int, version string) Event {
	return Event{
		ActivityID:  activity,
		CategoryUID: categoryApplication,
		ClassUID:    classLifecycle,
		TypeUID:     classLifecycle*100 + activity,
		SeverityID:  severityInformation,
		Application: &App{Name: "o3s host", Version: version},
	}
}

// grantee is the side every approval grants to.
const grantee = "cage"

// answer is the event of the user's answer to an approval, or of the timeout or cancel that denied it, which its status
// detail names: the privilege it opens assigned to the cage for its span, or turned away.
func answer(e approval.Entry) Event {
	out := Event{
		ActivityID:  activityAssign,
		CategoryUID: categoryIAM,
		ClassUID:    classAuthorize,
		TypeUID:     classAuthorize*100 + activityAssign,
		User:        &User{Name: grantee},
		Privileges:  []string{string(e.Kind()) + " " + e.Opens()},
		Session:     &Session{UID: e.ID, CreatedTime: e.Asked.UnixMilli()},
		// StatusDetail names how the entry settled: by the user, its timeout, or its producer's cancel.
		StatusDetail: string(e.By),
		Unmapped:     &Unmapped{Approval: approved(e)},
	}
	out.Metadata.Profiles = []string{profileSecurityControl}
	out.ActionID, out.DispositionID, out.SeverityID = actionAllowed, dispositionAllowed, severityInformation
	// Mark a refused approval as blocked and of low severity, and name the end of a granted one
	if e.State == status.Denied {
		out.ActionID, out.DispositionID, out.SeverityID = actionDenied, dispositionBlocked, severityLow
	} else {
		out.Session.ExpirationTime = e.Until().UnixMilli()
	}
	return out
}

// approved names what an entry opens, field by field.
func approved(e approval.Entry) *Approval {
	a := &Approval{Kind: string(e.Kind()), For: e.For.String()}
	// Name the key and its target of a window, and the job's commit and plan of a job
	if w := e.Window; w != nil {
		a.Key, a.Destination, a.Namespace = w.Key, w.Destination, w.Namespace
	} else if j := e.Job; j != nil {
		a.Job, a.Step, a.Project, a.Commit, a.PlanHash = j.Name, string(j.Step), j.Project, j.Commit, j.PlanHash
	}
	return a
}

// The names a process event gives o3s and the machine a job runs on, whose type o3s leaves unknown.
const (
	hostName      = "host"
	deviceUnknown = 0
)

// process is the event of a phase of a job's run starting, or ending with its exit code.
func process(activity int, run JobRun, code *int) Event {
	return Event{
		ActivityID:  activity,
		CategoryUID: categorySystem,
		ClassUID:    classProcess,
		TypeUID:     classProcess*100 + activity,
		SeverityID:  severityInformation,
		Actor:       &Actor{AppName: product},
		Device:      &Device{Name: hostName, TypeID: deviceUnknown},
		Process:     &Process{Name: jobSource + run.Job + " " + run.Phase, UID: run.ID + "-" + run.Phase},
		ExitCode:    code,
		Unmapped:    &Unmapped{Job: &run},
	}
}

// refusedName hands back the name an ask of the cage's own run phase asked for where the allowlist turned it away, the
// host of a tunnel or a request and the name of a lookup, and reports whether the event is one.
func refusedName(e Event) (string, bool) {
	// Pass over an event the allowlist decided otherwise, and an ask of a job or of a build
	if e.ActionID != actionDenied || e.FirewallRule == nil || e.FirewallRule.Name != Unlisted ||
		e.FirewallRule.Condition != "phase="+sides[config.Run].phase || e.SrcEndpoint != nil && strings.HasPrefix(e.SrcEndpoint.Name, jobSource) {
		return "", false
	}
	// Name the host or the lookup by the event's class
	switch {
	case e.HTTPRequest != nil:
		return e.HTTPRequest.URL.Hostname, true
	case e.Query != nil:
		return e.Query.Hostname, true
	case e.DstEndpoint != nil:
		return cmp.Or(e.DstEndpoint.Hostname, e.DstEndpoint.IP), true
	}
	return "", false
}
