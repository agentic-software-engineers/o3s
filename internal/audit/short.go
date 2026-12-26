package audit

import (
	"net"
	"strconv"
	"strings"
)

// The short names of the activities, as the log's lines spell them.
var (
	netActivities       = map[int]string{activityFail: "FAIL", activityOpen: "OPEN", activityRefuse: "REFUSE"}
	lifecycleActivities = map[int]string{activityStart: "START", activityStop: "STOP", activityEnable: "ENABLE", activityDisable: "DISABLE"}
	processActivities   = map[int]string{activityLaunch: "LAUNCH", activityTerminate: "TERMINATE"}
)

// defaultPorts are the ports a URL leaves unnamed for its scheme.
var defaultPorts = map[string]int{"http": 80, "https": 443}

// short renders an event as one readable line: its class and activity, its verdict, what it is about, and the rule
// and phase that decided it.
func short(e Event) string {
	// Render each class in its own words
	switch e.ClassUID {
	case classNetwork:
		return "NET:" + netActivities[e.ActivityID] + " " + verdict(e) + " " + from(e) + hostPort(e.DstEndpoint) + datagrams(e) + tags(e)
	case classHTTP:
		u := e.HTTPRequest.URL
		return "HTTP:" + e.HTTPRequest.Method + " " + verdict(e) + " " + from(e) + e.HTTPRequest.Method + " " + link(u) + tags(e)
	case classDNS:
		return "DNS:QUERY " + verdict(e) + " " + e.Query.Hostname + " " + e.Query.Type + tags(e)
	case classAuthorize:
		a := e.Unmapped.Approval
		return "AUTHZ:ASSIGN " + verdict(e) + " " + e.Privileges[0] + " for " + a.For + " [approval:" + e.Session.UID + "]"
	case classProcess:
		return "PROCESS:" + processActivities[e.ActivityID] + " " + e.Process.Name + " at " + shortCommit(e.Unmapped.Job.Commit) + exited(e) + " [run:" + e.Unmapped.Job.ID + "]"
	case classAuthenticate:
		return signed(e)
	case classLifecycle:
		line := "LIFECYCLE:" + lifecycleActivities[e.ActivityID] + " " + e.Application.Name + " " + e.Application.Version
		// Name the sign-in a switch of passthrough is about
		if e.Unmapped != nil {
			line += " [secret:" + e.Unmapped.Secret + "]"
		}
		return line
	}
	return "EVENT " + strconv.Itoa(e.TypeUID)
}

// verdict spells the event's action.
func verdict(e Event) string {
	// Spell a turned away ask as denied
	if e.ActionID == actionDenied {
		return "DENIED"
	}
	return "ALLOWED"
}

// from names the address of the source that asked, where the event names one.
func from(e Event) string {
	// Leave the source out where it is the phase's own side
	if e.SrcEndpoint == nil || e.SrcEndpoint.IP == "" {
		return ""
	}
	return e.SrcEndpoint.IP + " -> "
}

// hostPort spells an endpoint as host and port.
func hostPort(ep *Endpoint) string {
	host := ep.Hostname
	// Take the address where the endpoint goes by its address alone
	if host == "" {
		host = ep.IP
	}
	return net.JoinHostPort(host, strconv.Itoa(ep.Port))
}

// datagrams marks a tunnel that carries UDP after its host and port, as /udp.
func datagrams(e Event) string {
	// Mark the tunnel of datagrams
	if e.ConnectionInfo != nil && e.ConnectionInfo.ProtocolName == "udp" {
		return "/udp"
	}
	return ""
}

// link spells a URL, its port left out where the scheme takes it anyway.
func link(u URL) string {
	host := u.Hostname
	// Name a port other than the scheme's own
	if defaultPorts[u.Scheme] != u.Port {
		host = net.JoinHostPort(u.Hostname, strconv.Itoa(u.Port))
	}
	return u.Scheme + "://" + host + u.Path
}

// exited spells the exit code of a process that ended.
func exited(e Event) string {
	// Name the code of a process that ended
	if e.ExitCode != nil {
		return " exit " + strconv.Itoa(*e.ExitCode)
	}
	return ""
}

// shortCommit is the first twelve characters of a commit ID, enough to tell it apart.
func shortCommit(c string) string {
	return c[:min(len(c), 12)]
}

// tags spells the rule and phase that decided, and the secret and its sites where the proxy swapped one in.
func tags(e Event) string {
	_, phase, _ := strings.Cut(e.FirewallRule.Condition, "=")
	fields := []string{"rule:" + e.FirewallRule.Name, "phase:" + phase}
	// Name the job whose own proxy or DNS decided
	if job, ok := strings.CutPrefix(e.SrcEndpoint.Name, jobSource); ok {
		fields = append([]string{"job:" + job}, fields...)
	}
	// Name the secret and its sites where the proxy swapped one in
	if e.Unmapped != nil {
		fields = append(fields, "secret:"+e.Unmapped.Secret)
		// Name the sites where the secret went to any
		if len(e.Unmapped.Sites) > 0 {
			fields = append(fields, "sites:"+strings.Join(e.Unmapped.Sites, ","))
		}
		// Name the mode of a sign-in whose tokens pass through
		if e.Unmapped.Mode != "" {
			fields = append(fields, "mode:"+e.Unmapped.Mode)
		}
	}
	return " [" + strings.Join(fields, " ") + "]"
}
