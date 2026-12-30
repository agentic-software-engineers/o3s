// Package homes keeps the record of every o3s home on this machine, each under its name: the engine that runs its stack
// where the record names one, and the folder its files live in where they live on this machine.
package homes

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// Default is the name a home takes unless it names its own.
const Default = "o3s"

// maxName is the longest name a home takes, short enough for the socket paths named after it.
const maxName = 32

// name is the shape compose takes for a project's name, which a home's stack carries.
var name = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// recordFile is the file in a home's state folder that records the home.
const recordFile = "home.json"

// ErrUnknown marks a name this machine keeps no home under.
var ErrUnknown = errors.New("no home named")

// The engines that run a home's stack, by the names a record carries.
const (
	// Browser keeps the home's files in the browser and leaves its stack to a machine.
	Browser = "browser"
	// CloudHypervisor runs the home's stack in its VM on Linux.
	CloudHypervisor = "cloud-hypervisor"
	// HCS runs the home's stack in its VM on Windows, through the Host Compute Service.
	HCS = "hcs"
	// Process runs the home's stack on this machine's own kernel.
	Process = "process"
	// VZ runs the home's stack in its VM on macOS, through Apple's Virtualization framework.
	VZ = "vz"
)

// vmEngines are the engines whose driver answers for a home's VM: each one that runs the home's stack in its VM, and
// the browser, which keeps the home's files and leaves its VM to a machine.
var vmEngines = []string{Browser, CloudHypervisor, HCS, VZ}

// Record is what this machine keeps of one home.
type Record struct {
	// Name is the home's name, which names its state folder and its sockets, and with Stack its VM and its stack.
	Name string `json:"name"`
	// Engine names the engine that runs the home's stack, and is empty for a home its folder alone describes.
	Engine string `json:"engine,omitempty"`
	// Path is the folder that holds the home's files on this machine.
	Path string `json:"path,omitempty"`
	// Guest marks a home inside the VM its host runs it in, whose files are the view the host pushes, the host owning
	// them.
	Guest bool `json:"guest,omitempty"`
	// Boot marks a home its host process starts on its first start after the machine boots.
	Boot bool `json:"boot,omitempty"`
}

// VMHome is the record of a home whose VM the engine runs, its files kept on this machine in the folder o3s keeps for
// the home, from which the host serves the cage and fills the VM.
func VMHome(name, engine string) Record {
	return Record{Name: name, Engine: engine, Path: paths.HomeFiles(name)}
}

// Driven reports whether a driver answers for the home's VM, the home's files kept on this machine.
func (r Record) Driven() bool {
	return slices.Contains(vmEngines, r.Engine)
}

// InVM reports whether the home's stack runs in a VM, on the host that runs the VM and inside the VM alike.
func (r Record) InVM() bool {
	return r.Driven() || r.Guest
}

// Stack is the name everything a home runs carries, its VM and its stack: o3s for the default home, and o3s followed
// by the home's name for every other.
func (r Record) Stack() string {
	// Keep the plain name for the default home
	if r.Name == Default {
		return Default
	}
	return Default + "-" + r.Name
}

// VM is the name of the home's VM.
func (r Record) VM() string {
	return r.Stack()
}

// ValidName reports whether a name fits a home: lowercase letters, digits, dashes and underscores, led by a letter or
// digit, as compose takes for a project's name, and at most 32 characters.
func ValidName(s string) bool {
	return len(s) <= maxName && name.MatchString(s)
}

// NameFrom turns a folder's name into the name of a home: lowercase, each run of other characters a dash, led by a
// letter or a digit, and at most 32 characters, empty where nothing of the name is left.
func NameFrom(folder string) string {
	var b strings.Builder
	// Keep each character a name takes, and a dash for each run of others
	for _, r := range strings.ToLower(folder) {
		// Keep a letter, a digit, an underscore or a dash as it is
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
			continue
		}
		// Stand one dash for a run of other characters
		if !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	n := strings.Trim(b.String(), "-_")
	return strings.TrimRight(n[:min(len(n), maxName)], "-")
}

// Save records a home, in a state folder open to its owner alone.
func Save(r Record) error {
	dir := paths.Home(r.Name)
	// Hand back a state folder that stays uncreated
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	// Hand back a record that fails to encode
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dir, recordFile), append(data, '\n'), 0o600)
}

// Load reads the home this machine keeps under a name.
func Load(name string) (Record, error) {
	data, err := os.ReadFile(filepath.Join(paths.Home(name), recordFile))
	// Name a home this machine lacks
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, fmt.Errorf("%w %s, list them with o3s list", ErrUnknown, name)
	}
	// Hand back any other failure to read
	if err != nil {
		return Record{}, err
	}
	var r Record
	// Hand back a record in another shape
	if err := json.Unmarshal(data, &r); err != nil {
		return Record{}, fmt.Errorf("read the home %s: %w", name, err)
	}
	return r, nil
}

// List hands back every home this machine keeps, sorted by name.
func List() []Record {
	entries, _ := os.ReadDir(paths.Homes())
	var all []Record
	// Read every home's record, passing over one that fails to read
	for _, e := range entries {
		// Take the home whose record reads
		if r, err := Load(e.Name()); err == nil {
			all = append(all, r)
		}
	}
	slices.SortFunc(all, func(a, b Record) int { return strings.Compare(a.Name, b.Name) })
	return all
}

// Holding finds the home whose folder holds a folder, the folder itself or any folder below it, each read through its
// links. Of homes whose folders nest, the innermost one holds it.
func Holding(dir string) (Record, bool) {
	dir = throughLinks(dir)
	var found Record
	depth := -1
	// Look at every home that keeps its files on this machine
	for _, r := range List() {
		rel, err := filepath.Rel(throughLinks(r.Path), dir)
		// Pass over a home whose folder lies apart from this one
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		// Keep the innermost home, whose folder lies deepest
		if d := strings.Count(throughLinks(r.Path), string(filepath.Separator)); d > depth {
			found, depth = r, d
		}
	}
	return found, depth >= 0
}

// throughLinks is a folder read through its links, or as given where it fails to resolve.
func throughLinks(dir string) string {
	// Keep a folder that fails to resolve as given
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

// Remove forgets a home, with the state folder this machine keeps for it.
func Remove(name string) error {
	return os.RemoveAll(paths.Home(name))
}
