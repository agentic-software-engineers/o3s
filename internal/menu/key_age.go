package menu

import (
	"fmt"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// addAge is the key view's answer that makes a new age key.
const addAge = "+age"

// ageKeyOption is the key view's entry that makes a new age key on this machine.
var ageKeyOption = Option{Value: addAge, Label: "+ Make an age key…"}

// ageKeyDialog asks a new age key's name, then the review.
func ageKeyDialog(a Answers) (Question, bool) {
	// Ask the name first
	if !a.has("keyName") {
		return Question{Key: "keyName", Kind: Input, Title: "What is the key called?", Role: "New age key", Names: true, About: "Lowercase words joined by dashes, the way a job names it.", Example: "infra-age", Check: checkAgeKeyName}, false
	}
	name := strings.TrimSpace(a.get("keyName"))
	rows := []Row{{Label: "Key", Value: name, Edit: "keyName"}, {Label: "Kind", Value: string(config.KeyAge)}}
	return ask(a, review("Make "+name+"?", "The key stays on this machine. o3s shows its recipient, which files encrypt to.", rows, Action{Verb: "Make", Note: "makes the key on this machine"}))
}

// ageKeyPlan makes the new age key once the user takes the review.
func ageKeyPlan(a Answers) []Command {
	// Leave the keys as they were where the user steps back
	if !confirmed(a) {
		return nil
	}
	return []Command{{Args: []string{"key", "add", strings.TrimSpace(a.get("keyName")), "--age"}}}
}

// ageKeys lists the age keys the home holds.
func ageKeys(h Home) []BoundKey {
	var out []BoundKey
	// Take every key of the age kind
	for _, k := range h.Keys {
		// Keep an age key
		if k.Kind == config.KeyAge {
			out = append(out, k)
		}
	}
	return out
}

// checkAgeKeyName reads the name of a new age key.
func checkAgeKeyName(line string) (string, error) {
	name := strings.TrimSpace(line)
	// Name a key name a job's policy fails to name
	if !config.IsKeyName(name) {
		return "", fmt.Errorf("%q is not lowercase words joined by dashes", name)
	}
	return "a new age key", nil
}

// recipientShown is how many characters of an age key's recipient a row shows, enough to tell keys apart, since a
// post-quantum recipient runs to about two thousand.
const recipientShown = 12

// shortRecipient is the start of an age key's recipient, enough to tell keys apart, and a short recipient whole.
func shortRecipient(r string) string {
	// Cut a long recipient after its start
	if len(r) > recipientShown {
		return r[:recipientShown] + "…"
	}
	return r
}

// agentCell shows whether an agent holds an SSH key, and the start of an age key's recipient, which no agent holds, or
// that this machine lacks the age key.
func agentCell(k BoundKey) Cell {
	// Show the start of an age key's recipient where this machine holds the key
	if k.Kind == config.KeyAge && k.Recipient != "" {
		return Cell{Value: shortRecipient(k.Recipient)}
	}
	// Show an age key this machine lacks as missing
	if k.Kind == config.KeyAge {
		return Cell{State: status.Missing}
	}
	return Cell{State: k.Agent}
}

// agentFact names whether an agent holds an SSH key, and the recipient of an age key.
func agentFact(k BoundKey) Fact {
	c := agentCell(k)
	// Name an age key's recipient as its row shows it
	if k.Kind == config.KeyAge {
		return Fact{Label: "Recipient", Value: c.Value, State: c.State}
	}
	return Fact{Label: "Agent", State: c.State}
}
