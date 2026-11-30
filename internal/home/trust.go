package home

import (
	"io/fs"
	"path"
	"strings"
)

// trustFile is the stack's file of the variables tools read their trusted CAs from.
const trustFile = "cage/trust.env"

// TrustVariables names the variables tools read their trusted CAs from ahead of the system store, as the stack's trust
// file lists them, in its order.
func TrustVariables() []string {
	data, _ := fs.ReadFile(files, path.Join(source, trustFile))
	var names []string
	// Take the name of every assignment, past comments and blank lines
	for line := range strings.Lines(string(data)) {
		name, _, ok := strings.Cut(strings.TrimSpace(line), "=")
		// Take a line that assigns a variable
		if ok && !strings.HasPrefix(name, "#") {
			names = append(names, name)
		}
	}
	return names
}
