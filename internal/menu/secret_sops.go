package menu

import (
	"fmt"
	"path"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/sops"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// Values the secret view and the encryption into a file answer with.
const (
	encrypt = "encrypt"
	newKey  = "+new"
)

// encryptOption is the secret view's entry that encrypts a value into a project's SOPS file.
var encryptOption = Option{Value: encrypt, Label: "+ Encrypt into a file…"}

// encryptDialog asks the secret's name, the project and file it goes into, the age key it is encrypted to and its
// value, then the review.
func encryptDialog(h Home, a Answers) (Question, bool) {
	// Ask the name first
	if !a.has("name") {
		return Question{Key: "name", Kind: Input, Title: "What is the secret called?", Role: "New secret", Names: true, About: "The key the value goes under in the file.", Example: "GH_TOKEN", Check: checkSecretName}, false
	}
	// Ask the project the file lies in
	if !a.has("project") {
		q := Question{Key: "project", Kind: Select, Title: "Which project?", Role: "Project", Names: true}
		// Offer every project the workspace lists
		for _, p := range h.Projects {
			q.Options = append(q.Options, Option{Value: p})
		}
		return q, false
	}
	// Ask the file inside the project
	if !a.has("file") {
		return Question{Key: "file", Kind: Input, Title: "Which file holds the secret?", Role: "SOPS file", Names: true, About: "A path inside the project. A new file starts with this value.", Example: "secrets/app.yaml", Check: checkSOPSFile}, false
	}
	// Ask the age key the file is encrypted to, offering a new one
	if !a.has("key") {
		q := Question{Key: "key", Kind: Select, Title: "Which age key does the file open with?", Role: "Key", Names: true, About: "The key stays on this machine. The file names its recipient alone."}
		// Offer every age key the home holds
		for _, k := range ageKeys(h) {
			q.Options = append(q.Options, Option{Value: k.Name, Detail: "encrypts to " + words.Or(shortRecipient(k.Recipient), "a recipient this machine lacks")})
		}
		q.Options = append(q.Options, Option{Value: newKey, Label: "+ New age key…", Detail: "makes one on this machine"})
		return q, false
	}
	// Ask the new key's name
	if a.get("key") == newKey && !a.has("keyName") {
		return Question{Key: "keyName", Kind: Input, Title: "What is the key called?", Role: "New age key", Names: true, About: "Lowercase words joined by dashes, the way a job names it.", Example: "infra-age", Check: checkAgeKeyName}, false
	}
	name := strings.TrimSpace(a.get("name"))
	// Ask the value
	if !a.has("value") {
		return Question{Key: "value", Kind: Hidden, Title: "What is the secret's value?", Role: "Value"}, false
	}
	file := path.Join(a.get("project"), strings.TrimSpace(a.get("file")))
	key, note := chosenKey(a), "encrypts the value on this machine"
	keyRow := Row{Label: "Key", Value: key, Edit: "key"}
	// Name a key the action makes first
	if a.get("key") == newKey {
		keyRow.Value, note = key+" (new)", "makes the key and encrypts the value on this machine"
	}
	rows := []Row{
		{Label: "Name", Value: name, Edit: "name"},
		{Label: "File", Value: file, Edit: "file"},
		keyRow,
		{Label: "Value", Value: hiddenValue, State: valueState(a.get("value") != ""), Edit: "value"},
	}
	return ask(a, review("Encrypt "+name+" into "+path.Base(file)+"?", "The cage receives the encrypted file alone.", rows, Action{Verb: "Encrypt", Note: note}))
}

// encryptPlan makes a new age key where the user asked for one, then encrypts the value into the file.
func encryptPlan(a Answers) []Command {
	value := a.get("value")
	key := chosenKey(a)
	var cmds []Command
	// Make the new key first
	if a.get("key") == newKey {
		cmds = append(cmds, Command{Args: []string{"key", "add", key, "--age"}})
	}
	add := []string{"secret", "add", strings.TrimSpace(a.get("name")), "--sops", strings.TrimSpace(a.get("file")), "--project", a.get("project"), "--key", key}
	return append(cmds, Command{Args: add, Stdin: &value})
}

// chosenKey names the age key the user chose or typed.
func chosenKey(a Answers) string {
	// Take the name typed for a new key
	if a.get("key") == newKey {
		return strings.TrimSpace(a.get("keyName"))
	}
	return a.get("key")
}

// checkSOPSFile reads a path inside a project whose format holds a value under a top-level key.
func checkSOPSFile(line string) (string, error) {
	clean := path.Clean(strings.TrimSpace(line))
	// Name a path that leaves the project
	if strings.TrimSpace(line) == "" || path.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%q is no path inside the project", strings.TrimSpace(line))
	}
	format, err := sops.FormatOf(clean)
	// Name a format without a top-level key
	if err != nil {
		return "", fmt.Errorf("%q is no .yaml, .yml, .json or .env file", clean)
	}
	return "a " + string(format) + " file", nil
}
