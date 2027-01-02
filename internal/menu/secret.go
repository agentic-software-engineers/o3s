package menu

import (
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// Values a secret's detail and its binding answer with.
const (
	setValue     = "set"
	replaceValue = "replace"
	notNow       = "+later"
)

// secretTab shows the secrets the proxy injects, each with whether it holds a value, the hosts that carry it and when
// it ends.
func secretTab(h Home) Tab {
	t := Tab{Name: secretsTab, About: "Values the proxy injects. The cage never sees them.", Header: SecretHeader, Options: []Option{{Value: add, Label: "+ Add a secret…"}}}
	// Offer to encrypt a value into a file where the workspace lists a project
	if len(h.Projects) > 0 {
		t.Options = append(t.Options, encryptOption)
	}
	// Show every secret with its state and its hosts
	for _, s := range h.Secrets {
		t.Options = append(t.Options, Option{Value: s.Name, Columns: SecretRow(s, carrying(h, s.Name), h.Now)})
	}
	// Show every sign-in with its state in place of a value, and its hosts
	for _, s := range h.SignIns {
		t.Options = append(t.Options, Option{Value: s.Name, Columns: SignInRow(s, carrying(h, s.Name))})
	}
	return t
}

// secretDialog asks what adding, setting or removing a secret needs, once the user picked in the secrets' tab.
func secretDialog(h Home, a Answers) (Question, bool) {
	_, picked := view(a)
	// End an empty pick
	if len(picked) == 0 {
		return Question{}, true
	}
	// Encrypt a value into a project's file
	if picked[0] == encrypt {
		return encryptDialog(h, a)
	}
	// Ask the new secret's name, its value, then whether to bind it to a host
	if picked[0] == add {
		// Ask the name first
		if !a.has("name") {
			return Question{Key: "name", Kind: Input, Title: "What is the secret called?", Role: "New secret", Names: true, About: "An uppercase env name, the way the proxy reads it.", Example: "GH_TOKEN", Check: checkSecretName}, false
		}
		// Ask the value
		if !a.has("value") {
			return Question{Key: "value", Kind: Hidden, Title: "What is the secret's value?", Role: "Value"}, false
		}
		return bindDialog(h, a)
	}
	name := picked[0]
	// Lead a sign-in, which holds no value, to its own detail
	if s, ok := h.signIn(name); ok {
		return signInDialog(h, a, s)
	}
	// Show the secret's facts and what the user can do with it
	if !a.has("action") {
		actions := []Option{{Value: setValue, Label: "Set a value"}}
		// Offer to replace and to remove a value the secret holds
		if holdsValue(h, name) {
			actions = []Option{{Value: replaceValue, Label: "Replace the value"}, {Value: remove, Label: "Remove"}}
		}
		facts := []Fact{{Label: "Value", State: SecretState(!waits(h, name))}, {Label: "Hosts", Value: words.Or(strings.Join(carrying(h, name), ", "), none)}}
		return detail(facts, actions...), false
	}
	// Follow what the user chose
	switch a.get("action") {
	case setValue, replaceValue:
		// Ask the new value first
		if !a.has("value") {
			return Question{Key: "value", Kind: Hidden, Title: "What is the secret's value?", Role: "Value"}, false
		}
		rows := []Row{{Label: "Secret", Value: name}, {Label: "Value", Value: hiddenValue, State: valueState(a.get("value") != ""), Edit: "value"}}
		// Review a value that replaces the one the secret holds, naming the hosts that receive it
		if a.get("action") == replaceValue {
			rows = append(rows, Row{Label: "Hosts", Value: words.Or(words.JoinAnd(carrying(h, name)), none)})
			return ask(a, review("Replace the value of "+name+"?", "The proxy injects the new value from the next request on.", rows, Action{Verb: "Replace", Note: "stores the new value"}))
		}
		return ask(a, review("Set the value of "+name+"?", "The proxy injects the value wherever a host carries the secret.", rows, Action{Verb: "Set", Note: "stores the value"}))
	case remove:
		rows := []Row{{Label: "Secret", Value: name}, {Label: "Hosts", Value: words.Or(words.JoinAnd(carrying(h, name)), none)}}
		return ask(a, removal("Remove the value of "+name+"?", "The proxy stops injecting it, and the hosts that carry it go without.", rows, "deletes the value", ""))
	}
	return Question{}, true
}

// bindDialog asks whether to bind a new secret to a host the proxy then injects it for, and which, where the home allows
// a host, then the review of the new secret.
func bindDialog(h Home, a Answers) (Question, bool) {
	name := strings.TrimSpace(a.get("name"))
	rows := []Row{{Label: "Name", Value: name, Edit: "name"}, {Label: "Value", Value: hiddenValue, State: valueState(a.get("value") != ""), Edit: "value"}}
	adding := Action{Verb: "Add", Note: "stores the value"}
	about := "The proxy injects the value wherever a host carries the secret."
	// Name the hosts that carry the secret already, which leaves the binding out
	if hosts := carrying(h, name); len(hosts) > 0 {
		return ask(a, review("Add "+name+"?", about, append(rows, Row{Label: "Hosts", Value: words.JoinAnd(hosts)}), adding))
	}
	// Skip the binding where the allowlist is empty
	if len(h.Hosts) == 0 {
		return ask(a, review("Add "+name+"?", about, rows, adding))
	}
	// Ask whether to bind the secret now
	if !a.has("bind") {
		return Question{Key: "bind", Kind: Select, Title: "Bind the secret to a host?", Role: "Binding", Numbered: true, Options: []Option{{Value: yes, Label: "Yes, choose a host…"}, {Value: notNow, Label: "Not now"}}}, false
	}
	// Review the secret unbound where the user binds it later
	if a.get("bind") != yes {
		return ask(a, review("Add "+name+"?", about, append(rows, Row{Label: "Host", Value: none, Edit: "bind"}), adding))
	}
	// Ask which host, each with the secret it carries and when it closes
	if !a.has("host") {
		q := Question{Key: "host", Kind: Select, Title: "Which host carries the secret?", Role: "Host", Names: true}
		// Offer every allowed host
		for _, host := range h.Hosts {
			q.Options = append(q.Options, Option{Value: host.Name, Columns: []Cell{secretCell(host, hostValue(h, host)), closing(host, h.Now)}})
		}
		return q, false
	}
	// Ask how the secret goes
	if q, ok := injectQuestion(a, nil); ok {
		return q, false
	}
	host, _ := (&config.Config{Hosts: h.Hosts}).Find(a.get("host"))
	binding := Row{Label: "Host", Value: host.Name + " " + carriedHow(a), Edit: "bind"}
	return ask(a, review("Add "+name+"?", about, append(rows, binding), Action{Verb: "Add", Note: "stores the value and binds it to the host"}))
}

// hiddenValue stands for a value the screen keeps hidden.
const hiddenValue = "••••••••"

// secretPlan builds the commands the secret view's dialogs lead to.
func secretPlan(h Home, a Answers) []Command {
	_, picked := view(a)
	// Go back to the view where the pick is empty or the user stepped back
	if len(picked) == 0 || a.get("action") == back {
		return nil
	}
	// Build the command of a sign-in's change
	if s, ok := h.signIn(picked[0]); ok {
		return signInPlan(a, s)
	}
	taken := confirmed(a)
	// Take a removal on the check every removal shares
	if a.get("action") == remove {
		taken = removes(a, "")
	}
	// Leave everything as it was where the user steps back
	if !taken {
		return nil
	}
	// Encrypt the value into the file the user chose
	if picked[0] == encrypt {
		return encryptPlan(a)
	}
	value := a.get("value")
	// Store the new secret, and bind it to the host the user chose
	if picked[0] == add {
		name := strings.TrimSpace(a.get("name"))
		cmds := []Command{{Args: []string{"secret", "add", name, "--no-bind-hint"}, Stdin: &value}}
		// Bind the secret to the host the user chose
		if a.get("bind") == yes {
			cmds = append(cmds, Command{Args: []string{"firewall", "add", a.get("host"), "--secret", name, "--inject", strings.Join(chosenInject(a), ","), "--yes"}})
		}
		return cmds
	}
	// Store the value the user typed
	if slices.Contains([]string{setValue, replaceValue}, a.get("action")) {
		return []Command{{Args: []string{"secret", "add", picked[0], "--no-bind-hint"}, Stdin: &value}}
	}
	return []Command{{Args: []string{"secret", "rm", picked[0], "--yes"}}}
}

// carrying lists the hosts that carry a secret.
func carrying(h Home, name string) []string {
	var out []string
	// Take every host that carries the secret
	for _, host := range h.Hosts {
		// Take a host that binds the secret
		if host.Carries(name) {
			out = append(out, host.Name)
		}
	}
	return out
}

// valueKey names the answer that holds a secret's value.
func valueKey(name string) string {
	return "value:" + name
}

// valueQuestion asks a secret's value, an empty line leaving the secret waiting for one.
func valueQuestion(name string) Question {
	return Question{Key: valueKey(name), Kind: Hidden, Title: "What is the secret's value?", Role: "Value", About: "Enter alone leaves it waiting, echo \"$TOKEN\" | o3s secret add " + name + " sets it later."}
}

// storeValue stores the value the user gave a secret, and stays idle where the user left the secret waiting.
func storeValue(a Answers, name string) []Command {
	value := a.get(valueKey(name))
	// Leave a skipped secret waiting
	if value == "" {
		return nil
	}
	return []Command{{Args: []string{"secret", "add", name, "--no-bind-hint"}, Stdin: &value}}
}

// holdsValue reports whether a secret holds a value.
func holdsValue(h Home, name string) bool {
	return slices.ContainsFunc(h.Secrets, func(s Secret) bool { return s.Name == name && s.Set })
}
