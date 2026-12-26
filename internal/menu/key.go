package menu

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// Values a key's detail answers with, and the prefixes its windows' targets carry.
const (
	openWindow = "open"
	toHost     = "host:"
	inSpace    = "sign:"
	// commitSigning is the namespace git signs commits and tags in.
	commitSigning = "git"
)

// BoundKey is a key the home binds, with what the host process knows of it.
type BoundKey struct {
	config.Key
	// Agent is whether one of the user's agents the host knows holds the key: ready, missing, or unknown while the host
	// process is down.
	Agent status.Word
	// Open are the key's windows open now.
	Open []KeyWindow
	// Recipient is what files encrypt to for an age key, which shows in its agent's place.
	Recipient string
}

// KeyWindow is a key's window open toward a destination or in a namespace until its end.
type KeyWindow struct {
	Target string
	Until  time.Time
}

// KeyHeader labels a key's row, piped and in the key view.
var KeyHeader = []string{"NAME", "KIND", "AGENT", "DESTINATIONS", "NAMESPACES", "OPEN"}

// KeyRow is how a key shows in a row, piped or in the key view: its kind, whether an agent holds it, the destinations
// it logs in to, the namespaces it signs in, and the windows open for it.
func KeyRow(k BoundKey, now time.Time) []Cell {
	return []Cell{
		{Value: string(k.Kind)},
		agentCell(k),
		{Value: words.Or(strings.Join(k.Destinations, ", "), none)},
		{Value: words.Or(strings.Join(k.Namespaces, ", "), none)},
		{Value: words.Or(openWindows(k.Open, now), none)},
	}
}

// openWindows names each open window with the local clock time it closes at.
func openWindows(open []KeyWindow, now time.Time) string {
	out := make([]string, len(open))
	// Name each window with its end
	for i, w := range open {
		out[i] = w.Target + " until " + config.ClosesAt(config.EndTime(w.Until), now)
	}
	return strings.Join(out, ", ")
}

// keyTab shows the keys the home holds, each with its kind, agent, destinations, namespaces and open windows.
func keyTab(h Home) Tab {
	t := Tab{Name: keysTab, About: "Keys the home holds. They stay on this machine.", Header: KeyHeader, Options: []Option{{Value: add, Label: "+ Bind a key…"}, ageKeyOption}}
	// Show every key with its state and its windows
	for _, k := range h.Keys {
		t.Options = append(t.Options, Option{Value: k.Name, Columns: KeyRow(k, h.Now)})
	}
	return t
}

// keyDialog asks what binding, opening or removing a key needs, once the user picked in the keys' tab.
func keyDialog(h Home, a Answers) (Question, bool) {
	_, picked := view(a)
	// End an empty pick
	if len(picked) == 0 {
		return Question{}, true
	}
	// Ask the new key's name, its hosts and whether it signs commits
	if picked[0] == add {
		return bindKeyDialog(a)
	}
	// Ask the new age key's name
	if picked[0] == addAge {
		return ageKeyDialog(a)
	}
	k, _ := findKey(h, picked[0])
	// Show the key's facts and what the user can do with it
	if !a.has("action") {
		facts := []Fact{
			{Label: "Kind", Value: string(k.Kind)},
			{Label: "Fingerprint", Value: words.Or(k.Fingerprint, none)},
			agentFact(k),
			{Label: "Destinations", Value: words.Or(strings.Join(k.Destinations, ", "), none)},
			{Label: "Namespaces", Value: words.Or(strings.Join(k.Namespaces, ", "), none)},
			{Label: "Open", Value: words.Or(openWindows(k.Open, h.Now), none)},
		}
		actions := []Option{{Value: remove, Label: "Remove"}}
		// Offer a window for an SSH key, which signs in them
		if k.Kind == config.KeySSH {
			actions = slices.Insert(actions, 0, Option{Value: openWindow, Label: "Open a window…"})
		}
		return detail(facts, actions...), false
	}
	// Follow what the user chose
	switch a.get("action") {
	case openWindow:
		return openDialog(k, a)
	case remove:
		rows := []Row{{Label: "Key", Value: k.Name}, {Label: "Destinations", Value: words.Or(words.JoinAnd(k.Destinations), none)}, {Label: "Namespaces", Value: words.Or(words.JoinAnd(k.Namespaces), none)}}
		return ask(a, removal("Remove "+k.Name+"?", "The home stops using it. The key itself stays where it is.", rows, "takes the key off the home", ""))
	}
	return Question{}, true
}

// bindKeyDialog asks a new key's name, the hosts it logs in to and whether it signs commits, then the review.
func bindKeyDialog(a Answers) (Question, bool) {
	// Ask the name first
	if !a.has("keyName") {
		return Question{Key: "keyName", Kind: Input, Title: "What is the key called?", Role: "New key", Names: true, About: "The key's comment or its SHA256 fingerprint, as ssh-add -l lists it.", Example: "work", Check: checkKeyName}, false
	}
	// Ask the hosts it logs in to
	if !a.has("destinations") {
		return Question{Key: "destinations", Kind: Input, Title: "Which hosts does it log in to?", Role: "Destinations", About: "The hosts it logs in to, as known_hosts lists them. A bare host allows any user, user@host that user alone. Several, separated by spaces, or none.", Example: "remote.example  remote.example:2222", Check: checkDestinations}, false
	}
	// Ask whether it signs commits
	if !a.has("sign") {
		return Question{Key: "sign", Kind: Select, Title: "Sign commits?", Role: "Namespaces", Numbered: true, Options: []Option{{Value: yes, Label: "Yes, in git"}, {Value: none, Label: "No"}}}, false
	}
	name := strings.TrimSpace(a.get("keyName"))
	signs := none
	// Name commit signing where the user chose it
	if a.get("sign") == yes {
		signs = commitSigning
	}
	rows := []Row{
		{Label: "Key", Value: name, Edit: "keyName"},
		{Label: "Destinations", Value: words.Or(words.JoinAnd(strings.Fields(a.get("destinations"))), none), Edit: "destinations"},
		{Label: "Namespaces", Value: signs, Edit: "sign"},
	}
	return ask(a, review("Bind "+name+"?", "Each login and signature waits for a window you open or approve.", rows, Action{Verb: "Bind", Note: "binds the key in o3s.json"}))
}

// openDialog asks which of the key's destinations and namespaces to open and for how long, then the review.
func openDialog(k BoundKey, a Answers) (Question, bool) {
	// Ask the destination or namespace to open
	if !a.has("target") {
		q := Question{Key: "target", Kind: Select, Title: "Which host or namespace?", Role: "Window", Numbered: true}
		// Offer every destination
		for _, d := range k.Destinations {
			q.Options = append(q.Options, Option{Value: toHost + d, Label: d, Detail: "logins to this host"})
		}
		// Offer every namespace
		for _, ns := range k.Namespaces {
			q.Options = append(q.Options, Option{Value: inSpace + ns, Label: ns, Detail: "signatures in this namespace"})
		}
		return q, false
	}
	// Ask how long the window stays open
	if !a.has("for") {
		return Question{Key: "for", Kind: Select, Title: "For how long?", Role: "Span", Numbered: true, Options: []Option{
			{Value: "15m", Label: "15 minutes"}, {Value: "1h", Label: "1 hour", Badge: "recommended"}, {Value: "8h", Label: "8 hours"},
		}}, false
	}
	target := strings.TrimPrefix(strings.TrimPrefix(a.get("target"), toHost), inSpace)
	rows := []Row{{Label: "Key", Value: k.Name}, {Label: "Toward", Value: target, Edit: "target"}, {Label: "For", Value: a.get("for"), Edit: "for"}}
	return ask(a, review(fmt.Sprintf("Open %s toward %s?", k.Name, target), "The cage signs without asking until the window closes.", rows, Action{Verb: "Open", Note: "opens the window on the host"}))
}

// keyPlan builds the commands the key view's dialogs lead to.
func keyPlan(a Answers) []Command {
	_, picked := view(a)
	// Go back to the view where the pick is empty or the user stepped back
	if len(picked) == 0 || a.get("action") == back {
		return nil
	}
	// Bind the new key once the user takes the review
	if picked[0] == add {
		// Leave the keys as they were where the user steps back
		if !confirmed(a) {
			return nil
		}
		args := []string{"key", "add", strings.TrimSpace(a.get("keyName"))}
		// Bind each host the user named
		for d := range strings.FieldsSeq(a.get("destinations")) {
			args = append(args, "--host", d)
		}
		// Bind commit signing where the user chose it
		if a.get("sign") == yes {
			args = append(args, "--sign", commitSigning)
		}
		return []Command{{Args: args}}
	}
	// Make the new age key once the user takes the review
	if picked[0] == addAge {
		return ageKeyPlan(a)
	}
	// Follow what the user chose for the key
	switch a.get("action") {
	case openWindow:
		// Leave the windows as they were where the user steps back
		if !confirmed(a) {
			return nil
		}
		flag, target := "--host", strings.TrimPrefix(a.get("target"), toHost)
		// Open a namespace by its own flag
		if ns, ok := strings.CutPrefix(a.get("target"), inSpace); ok {
			flag, target = "--sign", ns
		}
		return []Command{{Args: []string{"key", "open", picked[0], flag, target, "--for", a.get("for")}}}
	case remove:
		// Leave the key bound where the user steps back
		if !removes(a, "") {
			return nil
		}
		return []Command{{Args: []string{"key", "rm", picked[0], "--yes"}}}
	}
	return nil
}

// findKey finds a key the home binds by its name.
func findKey(h Home, name string) (BoundKey, bool) {
	// Look at every key
	for _, k := range h.Keys {
		// Take the key of that name
		if k.Name == name {
			return k, true
		}
	}
	return BoundKey{Name: name, Agent: status.Unknown}, false
}

// checkKeyName reads a key's name, its comment or its fingerprint.
func checkKeyName(line string) (string, error) {
	name := strings.TrimSpace(line)
	// Wait for a name
	if name == "" {
		return "", errEmpty
	}
	// Read a fingerprint as one
	if strings.HasPrefix(name, "SHA256:") {
		return "a key by its fingerprint", nil
	}
	return "a key by its comment", nil
}

// checkDestinations reads the hosts a key logs in to, none among them.
func checkDestinations(line string) (string, error) {
	hosts := strings.Fields(line)
	// Take no hosts for a key that signs alone
	if len(hosts) == 0 {
		return "no logins", nil
	}
	// Check every host
	for _, d := range hosts {
		// Name the host a binding would turn away
		if err := config.CheckDestination(d); err != nil {
			return "", fmt.Errorf("%q is not a host name", d)
		}
	}
	return "logs in to " + words.JoinAnd(hosts), nil
}
