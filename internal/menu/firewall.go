package menu

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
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

// allowedTab is the firewall view's tab of the hosts the cage reaches.
const allowedTab = "Allowed"

// request names the way a secret goes in the sites of a request. The client certificate is the other way.
const request = "request"

// firewallView shows the hosts the cage reaches, open at the tab the answers name.
func firewallView(h Home, a Answers) Question {
	allowed := Tab{Name: allowedTab, About: "The cage reaches only these hosts.", Header: HostHeader, Options: []Option{{Value: add, Label: "+ Allow a host…"}}}
	expired := false
	secrets := Tab{Name: "Secrets", About: "The proxy injects each secret on the requests its rules allow.", Empty: "No host binds a secret yet.", Header: BindingHeader}
	// Show every host with its ports, when it closes, its secrets and who needs it, and each of its secrets with its rules
	for _, host := range h.Hosts {
		allowed.Options = append(allowed.Options, Option{Value: host.Name, Columns: HostRow(host, hostValue(h, host), h.Now)})
		expired = expired || host.Expired(h.Now)
		// Show each secret the host binds, leading to the host's detail, and each sign-in, leading to its own
		for _, b := range host.Secrets {
			pick := host.Name
			// Lead a sign-in's binding to the sign-in
			if _, ok := h.signIn(b.Name); ok {
				pick = signInPick(b.Name, host.Name)
			}
			secrets.Options = append(secrets.Options, Option{Value: pick, Label: b.Name, Columns: BindingRow(host, b, valueOf(h, b.Name), h.Now)})
		}
	}
	// Offer to prune where a host has expired
	if expired {
		allowed.Keys = []Key{{Key: "p", Help: "prune expired", Value: prune}}
	}
	return Question{Key: "view", Kind: View, Title: "Which host?", Role: "Firewall", Tabs: []Tab{allowed, secrets, blockedTab(h)}, Default: []string{a.get("tab")}}
}

// firewallDialog asks what allowing, changing, removing or pruning hosts needs, starting at the firewall's view.
func firewallDialog(h Home, a Answers) (Question, bool) {
	// Show the view first
	if !a.has("view") {
		return firewallView(h, a), false
	}
	tab, picked := view(a)
	// Follow what the user picked
	switch {
	case len(picked) == 0:
		return Question{}, true
	case tab == blockedName:
		return allowDialog(h, a, picked)
	case picked[0] == add:
		// Ask for the hosts first
		if !a.has("hosts") {
			return Question{Key: "hosts", Kind: Input, Title: "Which hosts?", Role: "New host", Names: true, About: "A name, a wildcard, an IPv4 address or an IPv4 range. Several, separated by spaces.", Example: "example.com  *.example.com  192.0.2.1  198.51.100.0/24", Check: checkHosts}, false
		}
		return allowDialog(h, a, strings.Fields(a.get("hosts")))
	case picked[0] == prune:
		return ask(a, pruneReview(h))
	}
	// Lead a sign-in's binding to the sign-in
	if s, ok := pickedSignIn(h, picked[0]); ok {
		return signInDialog(h, a, s)
	}
	return hostDialog(h, a, picked[0])
}

// allowDialog asks the ports, the time, the secret and its sites of the hosts to allow, then the review.
func allowDialog(h Home, a Answers, hosts []string) (Question, bool) {
	// Ask the ports, the time and the secret in turn
	for _, step := range []func(Home, Answers) (Question, bool){portsQuestion(nil), forQuestion(true, nil), secretQuestion(true, nil)} {
		// Ask a question awaiting an answer
		if q, open := step(h, a); open {
			return q, false
		}
	}
	return ask(a, allowReview(h, a, hosts))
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
		return detail(hostFacts(h, host), actions...), false
	}
	var step func(Home, Answers) (Question, bool)
	// Ask what the chosen change needs, starting from the value the host holds
	switch a.get("action") {
	case changePorts:
		step = portsQuestion(&host)
	case changeEnd:
		step = forQuestion(true, &host)
	case changeSecret:
		step = secretQuestion(true, &host)
	case remove:
		return ask(a, removeReview(h, name))
	default:
		return Question{}, true
	}
	// Ask the step while it awaits an answer
	if q, open := step(h, a); open {
		return q, false
	}
	return ask(a, changeReview(h, a, host))
}

// portsQuestion asks the ports, offering the usual ones numbered and a way to type others, starting from the ports a
// host opens where it changes one, and reports whether it asks.
func portsQuestion(host *config.Host) func(Home, Answers) (Question, bool) {
	return func(_ Home, a Answers) (Question, bool) {
		q := Question{Key: "ports", Kind: Select, Title: "Which ports?", Role: "Ports", Numbered: true, Options: []Option{
			{Value: strconv.Itoa(443), Label: "443", Badge: "recommended", Detail: "HTTPS"},
			{Value: "22,443", Label: "22, 443", Detail: "SSH and HTTPS"},
			{Value: typed, Label: "Type ports…", Detail: "e.g. 8443 or 22, 8443"},
		}}
		current := ""
		// Start from the ports the host opens, typed where the usual ones miss them
		if host != nil {
			current = config.JoinPorts(host.Ports)
			q.Default = []string{typed}
			// Start on the usual ports that match the host's
			if slices.ContainsFunc(q.Options, func(o Option) bool { return o.Value == current }) {
				q.Default = []string{current}
			}
		}
		// Ask the ports first
		if !a.has("ports") {
			return q, true
		}
		// Ask for the ports the user types
		if a.get("ports") == typed && !a.has("portsTyped") {
			typedQ := Question{Key: "portsTyped", Completes: "ports", Kind: Input, Title: "Which ports?", Role: "Ports", About: "Ports from 1 to 65535, separated by commas.", Example: "22, 443, 8443", Check: checkPorts}
			// Start the typing from the host's ports
			if current != "" {
				typedQ.Default = []string{strings.ReplaceAll(current, ",", ", ")}
			}
			return typedQ, true
		}
		return Question{}, false
	}
}

// forQuestion asks how long hosts stay open, offering the usual times numbered and a way to type another, and for good
// where the hosts may stay open, starting at for good for a host that stays open for good, and reports whether it asks.
func forQuestion(forGood bool, host *config.Host) func(Home, Answers) (Question, bool) {
	return func(_ Home, a Answers) (Question, bool) {
		// Ask how long first
		if !a.has("for") {
			q := Question{Key: "for", Kind: Select, Title: "For how long?", Role: "Duration", Numbered: true}
			// Start at for good where the host stays open for good
			if host != nil && host.Expires == "" {
				q.Default = []string{always}
			}
			// Offer to keep the hosts open for good where they may
			if forGood {
				q.Options = append(q.Options, Option{Value: always, Label: "For good", Detail: "stays open until you remove it"})
			}
			q.Options = append(q.Options,
				Option{Value: "1h", Label: "1 hour", Detail: "closes on its own in an hour"},
				Option{Value: "8h", Label: "8 hours", Detail: "closes on its own in 8 hours"},
				Option{Value: "24h", Label: "1 day", Detail: "closes on its own in a day"},
				Option{Value: typed, Label: "Type a duration…", Detail: "e.g. 90m or 2h30m"},
			)
			return q, true
		}
		// Ask for the time the user types
		if a.get("for") == typed && !a.has("forTyped") {
			return Question{Key: "forTyped", Completes: "for", Kind: Input, Title: "For how long?", Role: "Duration", About: "Seconds alone, or a duration.", Example: "90s  20m  1h  1h30m", Check: checkFor}, true
		}
		return Question{}, false
	}
}

// secretQuestion asks the secret the proxy injects and where it goes, offering an empty choice where hosts may go
// bare, starting from the secret a host carries and the way it carries it where it changes one, and reports whether it
// asks.
func secretQuestion(withNone bool, host *config.Host) func(Home, Answers) (Question, bool) {
	return func(h Home, a Answers) (Question, bool) {
		// Ask the secret first
		if !a.has("secret") {
			q := Question{Key: "secret", Kind: Select, Title: "Which secret?", Role: "Secret", Numbered: true}
			// Start at the secret the host carries, or at none for a bare host
			if host != nil {
				q.Default = []string{words.Or(firstSecret(*host), none)}
			}
			// Offer the empty choice where hosts may go bare
			if withNone {
				q.Options = append(q.Options, Option{Value: none, Label: "None", Detail: "requests go as they are"})
			}
			// Offer every secret the home knows
			for _, s := range h.Secrets {
				q.Options = append(q.Options, Option{Value: s.Name, Columns: []Cell{{State: SecretState(s.Set)}}})
			}
			q.Options = append(q.Options, Option{Value: fresh, Label: "New secret…", Detail: "name one and set its value"})
			return q, true
		}
		// Ask for the name of a new secret
		if a.get("secret") == fresh && !a.has("secretName") {
			return Question{Key: "secretName", Completes: "secret", Kind: Input, Title: "What is the secret called?", Role: "New secret", Names: true, About: "An uppercase env name, the way the proxy reads it.", Example: "GH_TOKEN", Check: checkSecretName}, true
		}
		// Ask the value of a new secret, so the hosts carry it from the start
		if name := chosenSecret(a); a.get("secret") == fresh && !a.has(valueKey(name)) {
			return valueQuestion(name), true
		}
		// Ask how the secret goes, once the secret is known, from the way the host carries its secret
		if chosenSecret(a) != "" {
			var current []string
			// Start from the way the host carries the chosen secret
			if host != nil {
				current = injectOf(*host, chosenSecret(a))
			}
			return injectQuestion(a, current)
		}
		return Question{}, false
	}
}

// firewallPlan builds the commands the firewall's dialogs lead to.
func firewallPlan(h Home, a Answers) []Command {
	tab, picked := view(a)
	// Go back to the view where the pick is empty or the user stepped back
	if len(picked) == 0 || a.get("action") == back {
		return nil
	}
	// Build the command of a sign-in's change
	if s, ok := pickedSignIn(h, picked[0]); ok {
		return signInPlan(a, s)
	}
	taken := confirmed(a)
	// Take a removal, which loses nothing the cage keeps, on the check every removal shares
	if picked[0] == prune || a.get("action") == remove {
		taken = removes(a, "")
	}
	// Leave everything as it was where the user declines
	if !taken {
		return nil
	}
	var cmds []Command
	// Store the value of a new secret first, so the hosts find it in place
	if a.get("secret") == fresh {
		cmds = storeValue(a, chosenSecret(a))
	}
	// Build the command of what the user picked
	switch {
	case tab == blockedName:
		return append(cmds, Command{Args: allowArgs(a, picked)})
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

// allowReview shows the hosts to allow with the ports, the time and the secret the user chose, each on a row the user
// edits.
func allowReview(h Home, a Answers, hosts []string) Question {
	label, about, note := "Host", "The cage reaches the host on its next request.", "adds the host to the firewall"
	// Speak of several hosts
	if len(hosts) > 1 {
		label, about, note = "Hosts", "The cage reaches the hosts on their next request.", "adds the hosts to the firewall"
	}
	rows := []Row{{Label: label, Value: strings.Join(hosts, ", ")}}
	// Let the user edit hosts typed in, the names picked from the Blocked tab standing as picked
	if a.has("hosts") {
		rows[0].Edit = "hosts"
	}
	rows = append(rows, portsRow(a), forRow(a), secretRow(h, a))
	return review("Allow "+words.JoinAnd(hosts)+"?", about, rows, Action{Verb: "Allow", Note: note})
}

// changeReview shows the host with the value the user changes on its row, which the user edits.
func changeReview(h Home, a Answers, host config.Host) Question {
	rows := []Row{{Label: "Host", Value: host.Name}}
	// Show the value the user changes
	switch a.get("action") {
	case changePorts:
		rows = append(rows, portsRow(a))
	case changeEnd:
		rows = append(rows, forRow(a))
	case changeSecret:
		rows = append(rows, secretRow(h, a))
	}
	return review("Change "+host.Name+"?", "The cage reaches the host this way from its next request.", rows, Action{Verb: "Apply", Note: "changes the host in the firewall"})
}

// portsRow shows the ports the user picked or typed.
func portsRow(a Answers) Row {
	return Row{Label: "Ports", Value: strings.ReplaceAll(chosenPorts(a), ",", ", "), Edit: "ports"}
}

// forRow shows how long the hosts stay open: for good, or for the time the user picked or typed.
func forRow(a Answers) Row {
	closes := "for good"
	// Name the time the hosts stay open
	if d, err := config.ParseFor(chosenFor(a)); err == nil {
		closes = "in " + spoken(d)
	}
	return Row{Label: "Closes", Value: closes, Edit: "for"}
}

// secretRow shows the secret the hosts carry and how, with whether it holds a value, or none.
func secretRow(h Home, a Answers) Row {
	s := chosenSecret(a)
	// Show a host that goes bare
	if s == "" {
		return Row{Label: "Secret", Value: none, Edit: "secret"}
	}
	held := holdsValue(h, s) || a.get("secret") == fresh && a.get(valueKey(s)) != ""
	return Row{Label: "Secret", Value: s + " " + carriedHow(a), State: valueState(held), Edit: "secret"}
}

// valueState names whether a secret holds a value or waits for one.
func valueState(held bool) status.Word {
	// Name a secret that holds a value
	if held {
		return status.Set
	}
	return status.Waiting
}

// removeReview names the host that goes with its ports and its secret, or the features that keep it open.
func removeReview(h Home, name string) Question {
	c := config.Config{Hosts: slices.Clone(h.Hosts)}
	host, _ := c.Find(name)
	_, _ = c.Remove(name)
	rows := []Row{{Label: "Host", Value: name}, {Label: "Ports", Value: strings.ReplaceAll(config.JoinPorts(host.Ports), ",", ", ")}}
	about := "The cage stops reaching the host."
	// Name the features that keep the host open, by the host as the removal leaves it
	if kept, ok := c.Find(name); ok {
		rows = append(rows, Row{Label: "Needed by", Value: words.JoinAnd(NeededBy(kept))})
		about = "The host stays open, since features still need it."
	}
	// Name each secret that stops being injected
	for _, b := range host.Secrets {
		rows = append(rows, Row{Label: "Secret", Value: b.Name + " stops being injected"})
	}
	return removal("Remove "+name+"?", about, rows, "takes the host off the firewall", "")
}

// pruneReview names every expired host the prune removes and when it expired.
func pruneReview(h Home) Question {
	var rows []Row
	// Name every expired host
	for _, host := range expiredHosts(h) {
		rows = append(rows, Row{Label: "Host", Value: host.Name + ", expired " + config.ClosesAt(host.Expires, h.Now)})
	}
	return removal("Remove the expired hosts?", "The cage stops reaching them.", rows, "takes "+words.Count(len(rows), "expired host", "expired hosts")+" off the firewall", "")
}

// expiredHosts lists the hosts whose end time has come.
func expiredHosts(h Home) []config.Host {
	return (&config.Config{Hosts: h.Hosts}).Expired(h.Now)
}

// hostFacts are the facts a host's detail shows.
func hostFacts(h Home, host config.Host) []Fact {
	closes := closing(host, h.Now)
	facts := []Fact{
		{Label: "Ports", Value: config.JoinPorts(host.Ports)},
		{Label: "Closes", Value: closes.Value, State: closes.State},
	}
	// Name a host that binds no secret
	if len(host.Secrets) == 0 {
		facts = append(facts, Fact{Label: "Secret", Value: none})
	}
	// Name each secret, where it goes, the rules it keeps to, when it ends, and whether it holds its value
	for _, b := range host.Secrets {
		facts = append(facts, Fact{Label: "Secret", Value: b.Name + ", " + BindingReading(host, b, h.Now), State: valueOf(h, b.Name)})
	}
	return append(facts, Fact{Label: "Needed by", Value: words.JoinAnd(NeededBy(host))})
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

// HostRow is how a host shows in a row of the firewall, piped or in its view: its ports, when it closes, its secrets
// with the state of their values, and who needs it.
func HostRow(host config.Host, value status.Word, now time.Time) []Cell {
	return []Cell{{Value: config.JoinPorts(host.Ports)}, closing(host, now), secretCell(host, value), {Value: strings.Join(NeededBy(host), ", ")}}
}

// secretCell names the secrets a host binds with the state of their values, or none.
func secretCell(host config.Host, value status.Word) Cell {
	// Name a host that binds no secret
	if len(host.Secrets) == 0 {
		return Cell{Value: none}
	}
	return Cell{Value: strings.Join(host.SecretNames(), ", "), State: value}
}

// HostValue is the state of the values a host's secrets hold: waiting where one waits for its value, set where every
// secret holds one, and none for a host that binds sign-ins alone, which hold no value.
func HostValue(host config.Host, waits, signIn func(name string) bool) status.Word {
	// Name the state of the values the host's secrets hold
	switch names := host.SecretNames(); {
	case slices.ContainsFunc(names, waits):
		return status.Waiting
	case slices.ContainsFunc(names, func(name string) bool { return !signIn(name) }):
		return status.Set
	}
	return ""
}

// hostValue is the state of the values a host's secrets hold, as the home knows them.
func hostValue(h Home, host config.Host) status.Word {
	return HostValue(host, func(name string) bool { return waits(h, name) }, func(name string) bool {
		_, ok := h.signIn(name)
		return ok
	})
}

// BindingHeader labels a secret's binding row, piped and in the firewall's view.
var BindingHeader = []string{"SECRET", "VALUE", "HOST", "INJECT", "METHODS", "PATHS", "HELPERS", "ENDS"}

// BindingRow is how a secret a host binds shows in a row, piped or in the firewall's view: whether it holds its value,
// or a sign-in's state, the host, where it goes, the methods, paths and helpers it keeps to, and when it ends.
func BindingRow(host config.Host, b config.Binding, value status.Word, now time.Time) []Cell {
	return []Cell{
		{State: value},
		{Value: host.Name},
		{Value: strings.Join(b.Inject, ", ")},
		{Value: words.Or(strings.Join(b.Methods, ", "), every)},
		{Value: words.Or(strings.Join(b.Paths, ", "), every)},
		{Value: helpers(b)},
		ending(host, b, now),
	}
}

// helpers names the helpers that hand out a binding's marker with the name they answer beside it, or none.
func helpers(b config.Binding) string {
	// Name a binding without helpers
	if len(b.Helper) == 0 {
		return none
	}
	return strings.Join(b.Helper, ", ") + " as " + cmp.Or(b.Username, config.DefaultUsername)
}

// every stands for a rule a binding leaves open.
const every = "any"

// ending is when a binding ends: with its host, in a while, or expired once its end or its host's has come.
func ending(host config.Host, b config.Binding, now time.Time) Cell {
	// Name a binding whose end or whose host's end has come as expired
	if host.Expired(now) || b.Expired(now) {
		return Cell{State: status.Expired}
	}
	return Cell{Value: words.Or(config.Until(b.Expires, now), "with the host")}
}

// BindingReading says a binding in a sentence: where the secret goes, the methods, paths and helpers it keeps to, and
// when it ends.
func BindingReading(host config.Host, b config.Binding, now time.Time) string {
	parts := []string{carried(b.Inject)}
	// Name the methods a binding keeps to
	if len(b.Methods) > 0 {
		parts = append(parts, "for "+words.JoinOr(b.Methods))
	}
	// Name the paths a binding keeps to
	if len(b.Paths) > 0 {
		parts = append(parts, "on "+words.JoinOr(b.Paths))
	}
	// Name the ports a binding keeps to
	if len(b.Ports) > 0 {
		parts = append(parts, "to port "+words.JoinOr(strings.Split(config.JoinPorts(b.Ports), ",")))
	}
	// Name the helpers that hand out its marker, with the name they answer beside it
	if len(b.Helper) > 0 {
		parts = append(parts, "through "+words.JoinAnd(b.Helper)+" as "+cmp.Or(b.Username, config.DefaultUsername))
	}
	end := ending(host, b, now)
	// Name when the binding ends where it ends before its host
	if b.Expires != "" {
		parts = append(parts, "ends "+end.Plain())
	}
	return strings.Join(parts, ", ")
}

// carried says where a secret goes: as the client certificate, or in the sites of a request.
func carried(sites []string) string {
	// Name the client certificate, which fills no site of a request
	if slices.Contains(sites, config.Cert) {
		return "as the client certificate"
	}
	return "in the " + words.JoinAnd(sites)
}

// firstSecret names the first secret a host binds, and empty for a host that binds none.
func firstSecret(host config.Host) string {
	// Name nothing for a host that binds no secret
	if len(host.Secrets) == 0 {
		return ""
	}
	return host.Secrets[0].Name
}

// injectOf hands back where a host places a secret, and none for a secret the host leaves unbound.
func injectOf(host config.Host, secret string) []string {
	i := slices.IndexFunc(host.Secrets, func(b config.Binding) bool { return b.Name == secret })
	// Start from nothing for a secret the host leaves unbound
	if i < 0 {
		return nil
	}
	return host.Secrets[i].Inject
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
var SecretHeader = []string{"NAME", "VALUE", "HOSTS", "ENDS"}

// SecretRow is how a secret shows in a row, piped or in the secret view: whether it holds a value, the hosts that
// carry it, and when it ends.
func SecretRow(s Secret, hosts []string, now time.Time) []Cell {
	return []Cell{{State: SecretState(s.Set)}, {Value: words.Or(strings.Join(hosts, ", "), none)}, SecretEnd(s.Expires, now)}
}

// SignInRow is how a sign-in shows in a row, piped or in the secret view: its state in place of a value, the hosts
// that bind it, and who renews its tokens as they run out.
func SignInRow(s SignIn, hosts []string) []Cell {
	return []Cell{{State: s.State()}, {Value: words.Or(strings.Join(hosts, ", "), none)}, signInEnd(s)}
}

// signInEnd names who renews a sign-in's tokens as they run out: its tool where they pass through, the host where it
// holds a grant, and none where no grant is at hand to end.
func signInEnd(s SignIn) Cell {
	// Name who renews the tokens by where they are kept
	switch {
	case s.Passthrough:
		return Cell{Value: "renewed by its tool"}
	case s.SignedIn:
		return Cell{Value: "renewed by the host"}
	}
	return Cell{Value: none}
}

// unnamedEnd stands for the end of a secret the home names none for, which may end at any time or never.
const unnamedEnd = "not named"

// SecretEnd is how a secret's end shows: the day it ends, the time left and marked as expiring within the days o3s
// warns ahead, the day it ended marked as expired once it has come, and unnamed where the home names no end.
func SecretEnd(expires string, now time.Time) Cell {
	end, err := time.Parse(config.EndTimeLayout, expires)
	// Name an end by how near it lies
	switch {
	case expires == "" || err != nil:
		return Cell{Value: unnamedEnd}
	case !now.Before(end):
		return Cell{Value: "since " + end.Format(time.DateOnly), State: status.Expired}
	case end.Sub(now) <= config.RenewWarnDays*24*time.Hour:
		return Cell{Value: config.Until(expires, now), State: status.Expiring}
	}
	return Cell{Value: "on " + end.Format(time.DateOnly)}
}

// Ending reports whether a secret's end calls for a warning, as it comes within the days o3s warns ahead or has come.
func Ending(expires string, now time.Time) bool {
	return SecretEnd(expires, now).State != ""
}

// SecretState is the state of a secret's value: set, or waiting for one.
func SecretState(set bool) status.Word {
	// Name a secret that holds a value
	if set {
		return status.Set
	}
	return status.Waiting
}

// waits reports whether a host's secret waits for its value, which a sign-in never does.
func waits(h Home, secret string) bool {
	_, signIn := h.signIn(secret)
	return secret != "" && !signIn && !slices.ContainsFunc(h.Secrets, func(s Secret) bool { return s.Name == secret && s.Set })
}

// chosenInject hands back where a secret goes: the client certificate, or the sites of a request the user picked.
func chosenInject(a Answers) []string {
	// Take the client certificate, which fills the secret whole
	if a.get("carry") == config.Cert {
		return []string{config.Cert}
	}
	return a.all("inject")
}

// carriedHow says how a host carries the secret: in the sites of a request, or as the client certificate.
func carriedHow(a Answers) string {
	sites := chosenInject(a)
	// Name the client certificate, which fills no site of a request
	if slices.Contains(sites, config.Cert) {
		return "as the client certificate"
	}
	return "in the " + words.JoinAnd(sites)
}

// injectQuestion asks how the proxy hands a host the secret, in the request or as the client certificate, then the
// sites of a request, each starting from the way given or else the header, and reports whether it asks.
func injectQuestion(a Answers, current []string) (Question, bool) {
	way, sites := request, []string{"header"}
	// Start from the way given: the client certificate, or its sites of a request
	switch {
	case slices.Contains(current, config.Cert):
		way = config.Cert
	case len(current) > 0:
		sites = current
	}
	// Ask how the secret goes first
	if !a.has("carry") {
		return Question{Key: "carry", Kind: Select, Title: "How does the proxy inject the secret?", Role: "Injection", Numbered: true, Default: []string{way}, Options: []Option{
			{Value: request, Label: "In the request", Detail: "In a header, the query or the body of each request."},
			{Value: config.Cert, Label: "As the client certificate", Detail: "From a secret that holds the certificate with its key in PEM form."},
		}}, true
	}
	// Ask the sites of a request
	if a.get("carry") == request && !a.has("inject") {
		return Question{Key: "inject", Kind: Multi, Title: "Where in the request?", Role: "Sites", Options: []Option{
			{Value: "header", Detail: "In a request header."},
			{Value: "query", Detail: "In the query of the address."},
			{Value: "body", Detail: "In the request body."},
		}, Default: sites}, true
	}
	return Question{}, false
}

// blockedName names the tab of the names the firewall refused.
const blockedName = "Blocked"

// blockedTab lists the names the cage asked for and the firewall refused, the most recent first, to allow several at
// once, a name the allowlist holds by now left out.
func blockedTab(h Home) Tab {
	tab := Tab{Name: blockedName, About: fmt.Sprintf("Names the cage asked for and the firewall refused, last %d days.", blocked.SpanDays), Empty: "Nothing blocked yet.", Header: BlockedHeader, Multi: true}
	// Offer every refused name the allowlist still lacks
	for _, n := range Unlisted(h.Hosts, h.Blocked) {
		tab.Options = append(tab.Options, Option{Value: n.Name, Columns: BlockedRow(n, h.Now)})
	}
	return tab
}

// BlockedHeader labels a refused name's row, piped and in the firewall's view.
var BlockedHeader = []string{"NAME", "ATTEMPTS", "LAST SEEN"}

// BlockedRow is how a refused name shows in a row, piped or in the firewall's view: how often and when it was last
// refused.
func BlockedRow(n blocked.Name, now time.Time) []Cell {
	return []Cell{{Value: strconv.FormatInt(n.Attempts, 10)}, {Value: ago(n.LastSeen, now)}}
}

// ago names how long ago a moment was, in the largest unit that holds it, a part of a unit left out.
func ago(t, now time.Time) string {
	past := now.Sub(t)
	// Name a moment within the last minute as just now
	if past < time.Minute {
		return "just now"
	}
	// Name the time in the largest unit that holds it
	for _, u := range []struct {
		size  time.Duration
		limit int64
		name  string
	}{{time.Minute, 60, "m"}, {time.Hour, 24, "h"}} {
		// Name a time that stays below the next unit
		if n := int64(past / u.size); n < u.limit {
			return strconv.FormatInt(n, 10) + u.name + " ago"
		}
	}
	return strconv.FormatInt(int64(past/(24*time.Hour)), 10) + "d ago"
}

// Unlisted keeps the refused names the allowlist still lacks, in their order, a name an entry or a wildcard of the
// cage's allowlist holds by now left out.
func Unlisted(hosts []config.Host, names []blocked.Name) []blocked.Name {
	allowlist := config.Config{Hosts: hosts}
	return slices.DeleteFunc(slices.Clone(names), func(n blocked.Name) bool {
		_, held := allowlist.NameRule(config.Run, n.Name)
		return held
	})
}
