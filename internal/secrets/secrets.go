// Package secrets reads and writes the values the proxy injects, keeping every other line.
package secrets

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// File is the name of the secrets file.
const File = "secrets.env"

// FilledFile is the name of the list in a home's folder, beside its allowlist, that names the secrets the home binds
// for the run that hold a value, one per line as NAME=marker, so the cage exports each one's own marker for those
// alone.
const FilledFile = "secrets.filled"

var (
	// ErrInvalid marks a name or value the proxy would refuse.
	ErrInvalid = errors.New("invalid")
	// ErrUnknown marks a name the file lacks.
	ErrUnknown = errors.New("unknown secret")
)

// Store is the secrets file, line by line.
type Store struct {
	lines []string
}

// Path finds the secrets file the stack mounts into the proxy.
func Path() (string, error) {
	// Follow the folder the stack is told to use
	if dir := os.Getenv("O3S_SECRETS_DIR"); dir != "" {
		return filepath.Join(dir, File), nil
	}
	return filepath.Join(paths.Config(), File), nil
}

// Load reads a secrets file, and hands back an empty store for a file that is yet to exist.
func Load(path string) (Store, error) {
	data, err := read(path)
	// Start empty where the file is yet to exist
	if errors.Is(err, fs.ErrNotExist) {
		return Store{}, nil
	}
	// Hand back any other failure to read
	if err != nil {
		return Store{}, err
	}
	text := strings.TrimSuffix(string(data), "\n")
	// Keep an empty file empty
	if text == "" {
		return Store{}, nil
	}
	return Store{lines: strings.Split(text, "\n")}, nil
}

// Value returns a secret's value the way the proxy reads it, the last set line winning.
func (s Store) Value(name string) (string, bool) {
	var value string
	// Read every line, keeping the last value of the name
	for _, line := range s.lines {
		n, v, ok := parse(line)
		// Keep a value of the name that holds anything
		if ok && n == name && v != "" {
			value = v
		}
	}
	return value, value != ""
}

// Names lists every name the file holds, valued or empty, in order.
func (s Store) Names() []string {
	var names []string
	// Collect the name of every entry line
	for _, line := range s.lines {
		// Keep the name of a line that holds one
		if n, _, ok := parse(line); ok && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// Filled lists every name that holds a value, sorted.
func (s Store) Filled() []string {
	return slices.DeleteFunc(s.Names(), func(name string) bool {
		_, ok := s.Value(name)
		return !ok
	})
}

// WriteFilled keeps the list of the bound secrets that hold a value in a home's folder, each name beside the marker
// the home's key derives for it, and leaves a list that already reads so as it is. A secret the home binds nowhere
// stays off the list, whatever it holds, and no value ever reaches the list.
func WriteFilled(home string, s Store, bound []string, key string) error {
	var list strings.Builder
	// Name every bound secret that holds a value on a line of its own, beside its marker
	for _, name := range s.Filled() {
		// Keep a secret the home binds
		if slices.Contains(bound, name) {
			list.WriteString(name + "=" + standin.Marker(key, name) + "\n")
		}
	}
	path := filepath.Join(home, FilledFile)
	// Keep a list that already reads so, so the home's watchers see no change
	if held, err := os.ReadFile(path); err == nil && string(held) == list.String() {
		return nil
	}
	return atomicfile.Write(path, []byte(list.String()), 0o644)
}

// ReadFilled reads the list of filled secrets at the path, each secret's marker by its name, and passes over a line
// that pairs no secret's name with a marker. A line reads whole, its break aside, by the rule the cage's markers.sh
// holds, so the cage and the host take the same pairs.
func ReadFilled(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	// Hand back a list that fails to read
	if err != nil {
		return nil, err
	}
	markers := map[string]string{}
	// Take every line that pairs a secret's name with a marker
	for line := range strings.Lines(string(data)) {
		name, marker, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		// Keep a line that names a secret and holds a marker
		if ok && config.IsSecretName(name) && standin.IsMarker(marker) {
			markers[name] = marker
		}
	}
	return markers, nil
}

// Set stores a secret so it outranks every older value, and reports whether it replaced one.
func (s *Store) Set(name, value string) (bool, error) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
	// Turn away a name outside the proxy's variable names
	if !config.IsSecretName(name) {
		return false, fmt.Errorf("%w secret %q, want an uppercase env name", ErrInvalid, name)
	}
	// Turn away a value the proxy reads as empty
	if value == "" || strings.Contains(value, "\r") {
		return false, fmt.Errorf("%w value for %s, want text that holds something", ErrInvalid, name)
	}
	_, replaced := s.Value(name)
	entry := name + "=" + value
	// Keep a value that spans lines, such as a certificate with its key, or one that reads as quoted, on one
	// double-quoted line, so it reads back as it was given
	if _, back, _ := parse(entry); strings.Contains(value, "\n") || back != value {
		entry = name + `="` + quoted.Replace(value) + `"`
	}
	var lines []string
	stored := false
	// Rewrite the lines of the name, keeping every other line as it was
	for _, line := range s.lines {
		n, _, ok := parse(line)
		// Keep a line of another name, or any comment
		if !ok || n != name {
			lines = append(lines, line)
			continue
		}
		// Put the value on the first line of the name, and drop the rest
		if !stored {
			lines = append(lines, entry)
			stored = true
		}
	}
	// Append a name the file lacks
	if !stored {
		lines = append(lines, entry)
	}
	s.lines = lines
	return replaced, nil
}

// Remove drops every line of a name, and reports whether the file held it.
func (s *Store) Remove(name string) bool {
	before := len(s.lines)
	s.lines = slices.DeleteFunc(s.lines, func(line string) bool {
		n, _, ok := parse(line)
		return ok && n == name
	})
	return len(s.lines) < before
}

// String hands back the file as it would be written.
func (s Store) String() string {
	// Write an empty store as an empty file
	if len(s.lines) == 0 {
		return ""
	}
	return strings.Join(s.lines, "\n") + "\n"
}

// Save keeps the file where the secrets stay, for its owner alone and replaced in a single step on a machine, and in
// the page's memory in the browser.
func (s Store) Save(path string) error {
	return write(path, []byte(s.String()))
}

// Seed starts a secrets file with the data given where none exists yet, and reports whether it wrote one.
func Seed(path string, data []byte) (bool, error) {
	_, err := read(path)
	// Keep a secrets file the user holds
	if err == nil {
		return false, nil
	}
	// Hand back any failure other than a file yet to exist
	if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return true, write(path, data)
}

// parse reads one line the way the proxy does.
func parse(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	// Skip a line that lacks an entry
	if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
		return "", "", false
	}
	name, value, _ := strings.Cut(line, "=")
	value = strings.TrimSpace(value)
	// Read a value with a carriage return as empty
	if strings.Contains(value, "\r") {
		value = ""
	}
	// Read a double-quoted value with its escapes, the way a dotenv file does, and a single-quoted one as written
	switch {
	case len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"':
		value = unquoted.Replace(value[1 : len(value)-1])
	case len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'':
		value = value[1 : len(value)-1]
	}
	return strings.TrimSpace(name), value, true
}

// quoted escapes a value for a double-quoted line, and unquoted reads the escapes back, leaving any other as written.
var (
	quoted   = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	unquoted = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n")
)
