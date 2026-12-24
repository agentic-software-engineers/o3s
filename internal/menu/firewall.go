package menu

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// Values the firewall's view and its host's detail answer with.
const (
	prune        = "+prune"
	changePorts  = "ports"
	changeEnd    = "end"
	changeSecret = "secret"
	remove       = "remove"
)

// request names the way a secret goes in the sites of a request. The client certificate is the other way.
const request = "request"

// firewallView shows the hosts the cage reaches.
func firewallView(h Home) Question {
	allowed := Tab{Name: "Allowed", About: "The cage reaches only these hosts.", Header: HostHeader, Options: []Option{{Value: add, Label: "+ Allow a host…"}}}
	expired := false
	// Show every host with its ports, when it closes, its secret and who needs it
	for _, host := range h.Hosts {
		allowed.Options = append(allowed.Options, Option{Value: host.Name, Columns: HostRow(host, waits(h, host.Secret), h.Now)})
		expired = expired || host.Expired(h.Now)
	}
	// Offer to prune where a host has expired
	if expired {
		allowed.Keys = []Key{{Key: "p", Help: "prune expired", Value: prune}}
	}
	return Question{Key: "view", Kind: View, Title: "Firewall", Role: "Firewall", Tabs: []Tab{allowed}}
}

// firewallDialog asks what allowing, changing, removing or pruning hosts needs, starting at the firewall's view.
func firewallDialog(h Home, a Answers) (Question, bool) {
	// Show the view first
	if !a.has("view") {
		return firewallView(h), false
	}
	_, picked := view(a)
	// Follow what the user picked
	switch {
	case len(picked) == 0:
		return Question{}, true
	case picked[0] == add:
		// Ask for the hosts first
		if !a.has("hosts") {
			return Question{Key: "hosts", Kind: Input, Title: "Hosts", Role: "New host", About: "A name, a wildcard, an IPv4 address or an IPv4 range. Several, separated by spaces.", Example: "example.com  *.example.com  192.0.2.1  198.51.100.0/24", Check: checkHosts}, false
		}
		return allowDialog(h, a, strings.Fields(a.get("hosts")))
	case picked[0] == prune:
		return ask(a, apply(pruneLines(h), "Removes "+words.Count(len(expiredHosts(h)), "expired host", "expired hosts"), true))
	}
	return hostDialog(h, a, picked[0])
}

// allowDialog asks the ports, the time, the secret and its sites of the hosts to allow, then the confirmation.
func allowDialog(h Home, a Answers, hosts []string) (Question, bool) {
	// Ask the ports, the time and the secret in turn
	for _, step := range []func(Home, Answers) (Question, bool){portsQuestion, forQuestion(true), secretQuestion(true)} {
		// Ask a question awaiting an answer
		if q, open := step(h, a); open {
			return q, false
		}
	}
	return ask(a, apply(allowLines(h, a, hosts), allowSummary(a, hosts), false))
}

// hostDialog asks what to do with an allowed host, then what the change needs.
func hostDialog(h Home, a Answers, name string) (Question, bool) {
	host, _ := (&config.Config{Hosts: h.Hosts}).Find(name)
	// Show the host's facts and what the user can do with it
	if !a.has("action") {
		actions := []Option{{Value: changePorts, Label: "Change ports"}, {Value: changeEnd, Label: "Set an end time"}, {Value: changeSecret, Label: "Change secret"}}
		// Offer the removal of a host the user may remove
		if host.Removable() {
			actions = append(actions, Option{Value: remove, Label: "Remove"})
		}
		return detail(name, hostFacts(h, host), actions...), false
	}
	var steps []func(Home, Answers) (Question, bool)
	// Ask what the chosen change needs
	switch a.get("action") {
	case changePorts:
		steps = []func(Home, Answers) (Question, bool){portsQuestion}
	case changeEnd:
		steps = []func(Home, Answers) (Question, bool){forQuestion(true)}
	case changeSecret:
		steps = []func(Home, Answers) (Question, bool){secretQuestion(true)}
	case remove:
		return ask(a, apply(removeLines(h, name), "Removes "+name, true))
	default:
		return Question{}, true
	}
	// Ask every step the change needs
	for _, step := range steps {
		// Ask a step awaiting an answer
		if q, open := step(h, a); open {
			return q, false
		}
	}
	return ask(a, apply(allowLines(h, a, []string{name}), "Changes "+name, false))
}

// portsQuestion asks the ports, offering the usual ones numbered and a way to type others, and reports whether it asks.
func portsQuestion(_ Home, a Answers) (Question, bool) {
	// Ask the ports first
	if !a.has("ports") {
		return Question{Key: "ports", Kind: Select, Title: "Ports", Role: "Ports", Numbered: true, Options: []Option{
			{Value: strconv.Itoa(443), Label: "443", Badge: "recommended", Note: "HTTPS"},
			{Value: "22,443", Label: "22, 443", Note: "SSH and HTTPS"},
			{Value: typed, Label: "Type ports…", Note: "e.g. 8443 or 22, 8443"},
		}}, true
	}
	// Ask for the ports the user types
	if a.get("ports") == typed && !a.has("portsTyped") {
		return Question{Key: "portsTyped", Completes: "ports", Kind: Input, Title: "Ports", Role: "Ports", About: "Ports from 1 to 65535, separated by commas.", Example: "22, 443, 8443", Check: checkPorts}, true
	}
	return Question{}, false
}

// forQuestion asks how long hosts stay open, offering the usual times numbered and a way to type another, and for good
// where the hosts may stay open, and reports whether it asks.
func forQuestion(forGood bool) func(Home, Answers) (Question, bool) {
	return func(_ Home, a Answers) (Question, bool) {
		// Ask how long first
		if !a.has("for") {
			q := Question{Key: "for", Kind: Select, Title: "For how long", Role: "Duration", Numbered: true}
			// Offer to keep the hosts open for good where they may
			if forGood {
				q.Options = append(q.Options, Option{Value: always, Label: "For good", Note: "stays open until you remove it"})
			}
			q.Options = append(q.Options,
				Option{Value: "1h", Label: "1 hour", Note: "closes on its own in an hour"},
				Option{Value: "8h", Label: "8 hours", Note: "closes on its own in 8 hours"},
				Option{Value: "24h", Label: "1 day", Note: "closes on its own in a day"},
				Option{Value: typed, Label: "Type a duration…", Note: "e.g. 90m or 2h30m"},
			)
			return q, true
		}
		// Ask for the time the user types
		if a.get("for") == typed && !a.has("forTyped") {
			return Question{Key: "forTyped", Completes: "for", Kind: Input, Title: "For how long", Role: "Duration", About: "Seconds alone, or a duration.", Example: "90s  20m  1h  1h30m", Check: checkFor}, true
		}
		return Question{}, false
	}
}

// secretQuestion asks the secret the proxy injects and where it goes, offering an empty choice where hosts may go
// bare, and reports whether it asks.
func secretQuestion(withNone bool) func(Home, Answers) (Question, bool) {
	return func(h Home, a Answers) (Question, bool) {
		// Ask the secret first
		if !a.has("secret") {
			q := Question{Key: "secret", Kind: Select, Title: "Secret the proxy injects", Role: "Secret", Numbered: true}
			// Offer the empty choice where hosts may go bare
			if withNone {
				q.Options = append(q.Options, Option{Value: none, Label: "None", Note: "requests go as they are"})
			}
			// Offer every secret the home knows
			for _, s := range h.Secrets {
				q.Options = append(q.Options, Option{Value: s.Name, State: SecretState(s.Set)})
			}
			q.Options = append(q.Options, Option{Value: fresh, Label: "New secret…", Note: "name one and set its value"})
			return q, true
		}
		// Ask for the name of a new secret
		if a.get("secret") == fresh && !a.has("secretName") {
			return Question{Key: "secretName", Completes: "secret", Kind: Input, Title: "Secret name", Role: "New secret", About: "An uppercase env name, the way the proxy reads it.", Example: "GH_TOKEN", Check: checkSecretName}, true
		}
		// Ask the value of a new secret, so the hosts carry it from the start
		if name := chosenSecret(a); a.get("secret") == fresh && !a.has(valueKey(name)) {
			return valueQuestion(name), true
		}
		// Ask how the secret goes, once the secret is known
		if chosenSecret(a) != "" {
			return injectQuestion(a)
		}
		return Question{}, false
	}
}

// firewallPlan builds the commands the firewall's dialogs lead to.
func firewallPlan(_ Home, a Answers) []Command {
	_, picked := view(a)
	// Go back to the view where the pick is empty or the user stepped back
	if len(picked) == 0 || a.get("action") == back {
		return nil
	}
	// Leave everything as it was where the user declines
	if !confirmed(a) {
		return nil
	}
	var cmds []Command
	// Store the value of a new secret first, so the hosts find it in place
	if a.get("secret") == fresh {
		cmds = storeValue(a, chosenSecret(a))
	}
	// Build the command of what the user picked
	switch {
	case picked[0] == add:
		return append(cmds, Command{Args: allowArgs(a, strings.Fields(a.get("hosts")))})
	case picked[0] == prune:
		return []Command{{Args: []string{"firewall", "prune", "--yes"}}}
	case a.get("action") == remove:
		return []Command{{Args: []string{"firewall", "rm", picked[0], "--yes"}}}
	}
	return append(cmds, Command{Args: allowArgs(a, picked[:1])})
}

// allowArgs builds the command line that allows hosts with what the dialog asked: ports, time and secret.
func allowArgs(a Answers, hosts []string) []string {
	args := append([]string{"firewall", "add"}, hosts...)
	// Name the ports the user chose
	if ports := chosenPorts(a); ports != "" {
		args = append(args, "--port", ports)
	}
	limit := chosenFor(a)
	// Name the time the user chose, opening a host for good again where the user drops its end time
	switch {
	case limit == always && a.get("action") == changeEnd:
		args = append(args, "--for", config.OpenForGood)
	case limit != "" && limit != always:
		args = append(args, "--for", limit)
	}
	// Name the secret and where it goes, or take a host's secret off where the user drops it
	switch s := chosenSecret(a); {
	case s != "":
		args = append(args, "--secret", s, "--inject", strings.Join(chosenInject(a), ","))
	case a.get("secret") == none && a.get("action") == changeSecret:
		args = append(args, "--secret", config.WithoutSecret)
	}
	return append(args, "--yes")
}

// chosenPorts hands back the ports the user picked or typed, free of spaces.
func chosenPorts(a Answers) string {
	// Take the ports the user typed
	if a.get("ports") == typed {
		return strings.ReplaceAll(a.get("portsTyped"), " ", "")
	}
	return a.get("ports")
}

// chosenFor hands back the time the user picked or typed.
func chosenFor(a Answers) string {
	// Take the time the user typed
	if a.get("for") == typed {
		return a.get("forTyped")
	}
	return a.get("for")
}

// chosenSecret hands back the secret hosts are to carry, and empty for the empty choice.
func chosenSecret(a Answers) string {
	s := a.get("secret")
	// Take the name the user typed for a new secret
	if s == fresh {
		return a.get("secretName")
	}
	// Read the empty choice as an empty secret
	if s == none {
		return ""
	}
	return s
}

// allowLines shows what allowing or changing hosts does: each host with its ports, when it closes and its secret, lined
// up as columns.
func allowLines(h Home, a Answers, hosts []string) []string {
	var heads, lines []string
	// Show every host the change reaches
	for _, name := range hosts {
		current, known := (&config.Config{Hosts: h.Hosts}).Find(name)
		sign, ports := "+", chosenPorts(a)
		// Mark a host the allowlist holds already, keeping its ports where the change leaves them empty
		if known {
			sign = "~"
			// Keep the ports the host opens where the change leaves them
			if ports == "" {
				ports = config.JoinPorts(current.Ports)
			}
		}
		heads = append(heads, fmt.Sprintf("%s %s:%s", sign, name, words.Or(ports, "443")))
		line := ""
		d, err := config.ParseFor(chosenFor(a))
		// Name when the host closes, or that it stays open for good where its end time changes
		switch {
		case err == nil:
			line += "   closes at " + config.ClosesAt(config.EndTime(h.Now.Add(d)), h.Now)
		case chosenFor(a) == always && a.get("action") == changeEnd:
			line += "   open for good"
		}
		// Name the secret the host carries, or that it goes bare where its secret changes
		switch s := chosenSecret(a); {
		case s != "":
			line += "   " + carries(s, a)
		case a.get("secret") == none && a.get("action") == changeSecret:
			line += "   no secret"
		}
		lines = append(lines, line)
	}
	width := 0
	// Measure the widest host with its ports
	for _, head := range heads {
		width = max(width, len(head))
	}
	// Put every host's ports and what follows them in line
	for i, head := range heads {
		lines[i] = strings.TrimRight(head+strings.Repeat(" ", width-len(head))+lines[i], " ")
	}
	return lines
}

// allowSummary sums up in one line what the change allows, each host by what it covers, and for how long.
func allowSummary(a Answers, hosts []string) string {
	readings := make([]string, len(hosts))
	// Read what every host covers
	for i, h := range hosts {
		readings[i] = config.Reading(h)
	}
	line := "Allows " + words.JoinAnd(readings)
	// Name how long the hosts stay open
	if d, err := config.ParseFor(chosenFor(a)); err == nil {
		return line + " for " + spoken(d)
	}
	return line + " for good"
}

// removeLines names what removing a host does, and who keeps it open where features still need it.
func removeLines(h Home, name string) []string {
	c := config.Config{Hosts: slices.Clone(h.Hosts)}
	host, _ := c.Find(name)
	_, _ = c.Remove(name)
	// Name the features that keep the host open, by the host as the removal leaves it
	if kept, ok := c.Find(name); ok {
		return []string{fmt.Sprintf("~ %s stays open, still needed by %s", name, words.JoinAnd(NeededBy(kept)))}
	}
	line := fmt.Sprintf("- %s:%s", name, config.JoinPorts(host.Ports))
	// Name the secret that stops being injected
	if host.Secret != "" {
		line += ", " + host.Secret + " stops being injected"
	}
	return []string{line}
}

// pruneLines names every expired host the prune removes and when it expired.
func pruneLines(h Home) []string {
	var lines []string
	// Name every expired host
	for _, host := range expiredHosts(h) {
		lines = append(lines, "- "+host.Name+"   expired "+config.ClosesAt(host.Expires, h.Now))
	}
	return lines
}

// expiredHosts lists the hosts whose end time has come.
func expiredHosts(h Home) []config.Host {
	return (&config.Config{Hosts: h.Hosts}).Expired(h.Now)
}

// hostFacts are the facts a host's detail shows.
func hostFacts(h Home, host config.Host) []Fact {
	secret := Fact{Label: "Secret", Value: none}
	// Name the secret, where it goes, and whether it holds its value
	if host.Secret != "" {
		secret = Fact{Label: "Secret", Value: host.Secret + ", in the " + strings.Join(host.Inject, ", "), State: SecretState(!waits(h, host.Secret))}
	}
	closes := closing(host, h.Now)
	return []Fact{
		{Label: "Ports", Value: config.JoinPorts(host.Ports)},
		{Label: "Closes", Value: closes.Value, State: closes.State},
		secret,
		{Label: "Needed by", Value: words.JoinAnd(NeededBy(host))},
	}
}

// spoken writes a duration the way a sentence says it, in its largest whole unit.
func spoken(d time.Duration) string {
	// Name the largest whole unit the duration fills
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		return words.Count(int(d/(24*time.Hour)), "day", "days")
	case d >= time.Hour && d%time.Hour == 0:
		return words.Count(int(d/time.Hour), "hour", "hours")
	case d >= time.Minute && d%time.Minute == 0:
		return words.Count(int(d/time.Minute), "minute", "minutes")
	}
	return d.String()
}

// HostHeader labels a host's row, piped and in the firewall's view.
var HostHeader = []string{"HOST", "PORTS", "CLOSES", "SECRET", "NEEDED BY"}

// HostRow is how a host shows in a row of the firewall, piped or in its view: its ports, when it closes, its secret
// with whether it holds its value, and who needs it.
func HostRow(host config.Host, waiting bool, now time.Time) []Cell {
	return []Cell{{Value: config.JoinPorts(host.Ports)}, closing(host, now), secretCell(host, waiting), {Value: strings.Join(NeededBy(host), ", ")}}
}

// secretCell is the secret a host carries with whether it holds its value, or none.
func secretCell(host config.Host, waiting bool) Cell {
	// Name a host that carries no secret
	if host.Secret == "" {
		return Cell{Value: none}
	}
	return Cell{Value: host.Secret, State: SecretState(!waiting)}
}

// closing is when a host closes: for good, in a while, or expired once its end has come.
func closing(host config.Host, now time.Time) Cell {
	// Name a host whose end has come as expired
	if host.Expired(now) {
		return Cell{State: status.Expired}
	}
	return Cell{Value: words.Or(config.Until(host.Expires, now), "for good")}
}

// buildMark follows a reason that needs a host while features build the cage's image.
const buildMark = " (build)"

// NeededBy lists who needs a host, those who need it while the cage runs first and then those who need it while
// features build the cage's image, marked as such.
func NeededBy(host config.Host) []string {
	out := slices.Clone(host.NeededBy.Run)
	// Mark every reason the build has
	for _, b := range host.NeededBy.Build {
		out = append(out, b+buildMark)
	}
	return out
}

// needsFor reports whether a host names a reason in any phase, and marks a host the reason needs for the build alone.
func needsFor(host config.Host, reason string) (string, bool) {
	// Take a host the reason needs while the cage runs
	if slices.Contains(host.NeededBy.Run, reason) {
		return host.Name, true
	}
	// Take a host the reason needs while features build, marked as such
	if slices.Contains(host.NeededBy.Build, reason) {
		return host.Name + buildMark, true
	}
	return "", false
}

// SecretHeader labels a secret's row, piped and in the secret view.
var SecretHeader = []string{"NAME", "VALUE", "HOSTS"}

// SecretRow is how a secret shows in a row, piped or in the secret view: whether it holds a value, and the hosts that
// carry it.
func SecretRow(set bool, hosts []string) []Cell {
	return []Cell{{State: SecretState(set)}, {Value: words.Or(strings.Join(hosts, ", "), none)}}
}

// SecretState is the state of a secret's value: set, or waiting for one.
func SecretState(set bool) status.Word {
	// Name a secret that holds a value
	if set {
		return status.Set
	}
	return status.Waiting
}

// waits reports whether a host's secret waits for its value.
func waits(h Home, secret string) bool {
	return secret != "" && !slices.ContainsFunc(h.Secrets, func(s Secret) bool { return s.Name == secret && s.Set })
}

// chosenInject hands back where a secret goes: the client certificate, or the sites of a request the user picked.
func chosenInject(a Answers) []string {
	// Take the client certificate, which fills the secret whole
	if a.get("carry") == config.Cert {
		return []string{config.Cert}
	}
	return a.all("inject")
}

// carries says how a host carries the secret: in the sites of a request, or as the client certificate.
func carries(secret string, a Answers) string {
	sites := chosenInject(a)
	// Name the client certificate, which fills no site of a request
	if slices.Contains(sites, config.Cert) {
		return secret + " as the client certificate"
	}
	return secret + " in " + strings.Join(sites, ", ")
}

// injectQuestion asks how the proxy hands a host the secret, in the request or as the client certificate, then the
// sites of a request, the header from the start, and reports whether it asks.
func injectQuestion(a Answers) (Question, bool) {
	// Ask how the secret goes first
	if !a.has("carry") {
		return Question{Key: "carry", Kind: Select, Title: "How the secret goes", Role: "Injection", Numbered: true, Options: []Option{
			{Value: request, Label: "In the request", Detail: "In a header, the query or the body of each request."},
			{Value: config.Cert, Label: "As the client certificate", Detail: "From a secret that holds the certificate with its key in PEM form."},
		}}, true
	}
	// Ask the sites of a request
	if a.get("carry") == request && !a.has("inject") {
		return Question{Key: "inject", Kind: Multi, Title: "Where in the request", Role: "Sites", Options: []Option{
			{Value: "header", Detail: "In a request header."},
			{Value: "query", Detail: "In the query of the address."},
			{Value: "body", Detail: "In the request body."},
		}, Default: []string{"header"}}, true
	}
	return Question{}, false
}
