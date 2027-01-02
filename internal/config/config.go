// Package config reads and writes the hosts and stores of an o3s home.
package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

const (
	// File is the name of the settings file in an o3s home.
	File = "o3s.json"
	// schema is where the settings file finds the schema o3s writes beside it.
	schema = "./.devcontainer/o3s.schema.json"
)

var (
	// ErrNoHome marks a folder that lacks an o3s home.
	ErrNoHome = errors.New("no o3s home")
	// ErrMalformed marks a settings file that breaks a rule o3s writes it by.
	ErrMalformed = errors.New("holds a broken entry")
	// ErrInvalid marks a change that breaks one of the allowlist's rules.
	ErrInvalid = errors.New("invalid")
	// ErrUnknownHost marks a host the allowlist lacks.
	ErrUnknownHost = errors.New("unknown host")
	// ErrUnknownStore marks a store the list lacks.
	ErrUnknownStore = errors.New("unknown store")
	// ErrOwnedByFeatures marks a host that features alone brought, so removing them removes it.
	ErrOwnedByFeatures = errors.New("needed by features alone")
	// ErrUnknownSignIn marks a name the settings hold no sign-in under.
	ErrUnknownSignIn = errors.New("unknown sign-in")
)

// The names in a host's needed-by list apart from the features: what the user added by hand, and what o3s's own tools
// need.
const (
	o3s  = "o3s"
	user = "user"
)

// removable lists the reasons the user may take off a host, their own and o3s's.
var removable = []string{o3s, user}

// Config is what an o3s home holds, in the order o3s writes it, the order its schema names the settings in.
type Config struct {
	Schema string `json:"$schema"`
	// AppArmorProfile names the AppArmor profile the cage runs under, its own where it is empty.
	AppArmorProfile string `json:"appArmorProfile,omitempty"`
	Hosts           []Host `json:"hosts"`
	// Isolation names where the stack runs, the home's VM where it is empty.
	Isolation string `json:"isolation,omitempty"`
	// Jobs are the policies of the jobs the cage may ask the host to run.
	Jobs []Job `json:"jobs,omitempty"`
	// Keys are the keys in the user's SSH agent the cage may sign with, each bound to its destinations and namespaces.
	Keys []Key `json:"keys,omitempty"`
	// OAuth lists the sign-ins whose tokens the proxy keeps on the host.
	OAuth []OAuth `json:"oauth,omitempty"`
	// OCSF writes every allow decision as an OCSF event to the home's audit file where it is set.
	OCSF bool `json:"ocsf,omitempty"`
	// Resources set the cage's processor and memory limits, each one shared with the machine where the home leaves it out.
	Resources *Resources `json:"resources,omitempty"`
	// Rights are how the host reads the rights of the tokens features declare, with what each feature needs.
	Rights []Rights `json:"rights,omitempty"`
	// Secrets hold when each secret the user set ends, by its name.
	Secrets map[string]Secret `json:"secrets,omitempty"`
	Stores  []Store           `json:"stores"`
	// VM sets the processors and memory of the home's VM, each the default share of the host where the home leaves it
	// out.
	VM *Resources `json:"vm,omitempty"`
}

// Resources are the processors and memory a home sets for its cage or its VM, each left to the default where empty.
type Resources struct {
	CPUs   int    `json:"cpus,omitempty"`
	Memory string `json:"memory,omitempty"`
}

// CageSettings reads the cage's resources as the sizes they name, and none for a home that leaves them out.
func (c Config) CageSettings() (size.Settings, error) {
	return c.Resources.settings("resources", "a cage")
}

// VMSettings reads the size of the home's VM as the sizes it names, and none for a home that leaves it out.
func (c Config) VMSettings() (size.Settings, error) {
	return c.VM.settings("vm", "a VM")
}

// settings reads the resources as the sizes they name, each error naming the setting and what it sizes, and none for
// a home that leaves them out.
func (r *Resources) settings(setting, sized string) (size.Settings, error) {
	// Hand back empty settings where the home sets none
	if r == nil {
		return size.Settings{}, nil
	}
	// Turn away a negative number of processors
	if r.CPUs < 0 {
		return size.Settings{}, fmt.Errorf("%s.cpus %d, where %s takes one processor or more", setting, r.CPUs, sized)
	}
	set := size.Settings{CPUs: r.CPUs}
	// Read the memory the home names
	if r.Memory != "" {
		memory, err := size.ParseMemory(r.Memory)
		// Name memory in another shape
		if err != nil {
			return size.Settings{}, fmt.Errorf("%s.memory %w", setting, err)
		}
		set.Memory = memory
	}
	return set, nil
}

// The values of AppArmorProfile, the cage's own profile by default, and unconfined for a Docker daemon without AppArmor.
const (
	CageProfile = "o3s-cage"
	Unconfined  = "unconfined"
)

// The values of Isolation, the home's VM by default, and the process that shares the kernel of the machine it runs on.
const (
	Process = "process"
	VM      = "vm"
)

// Store is a feature collection the menu offers features from.
type Store struct {
	ID string `json:"id"`
}

// Host is one allowlist entry, where the cage may connect and what the proxy injects there.
type Host struct {
	Name  string `json:"name"`
	Ports []int  `json:"ports"`
	// Secrets are the secrets the proxy injects for the host, each bound with the rules it travels under.
	Secrets []Binding `json:"secrets,omitempty"`
	// UDP opens the host's ports to datagrams as well as streams.
	UDP bool `json:"udp,omitempty"`
	// NeededBy lists who needs the host in each phase: the user, o3s for its own tools, or a feature by its id.
	NeededBy NeededBy `json:"neededBy"`
	// Expires is when the host closes, in UTC with whole seconds, and empty for a host that stays open.
	Expires string `json:"expires,omitempty"`
	// Pins are the keys the proxy holds a host with a secret to, on top of the checks of its CAs, each as sha256/ and the
	// base64 SHA-256 of the key's SubjectPublicKeyInfo.
	Pins []string `json:"pins,omitempty"`
}

// NeededBy lists who needs a host in each phase, and holds a phase only while someone needs the host in it.
type NeededBy struct {
	// Build lists who needs the host while features build the cage's image.
	Build []string `json:"build,omitempty"`
	// Run lists who needs the host while the cage runs.
	Run []string `json:"run,omitempty"`
}

// Binding is one secret a host carries, with where the proxy places it and the rules it travels under. A rule left
// empty lets every request through.
type Binding struct {
	// Name is the secret's name, the environment variable it travels in.
	Name string `json:"name"`
	// Protocol is the protocol whose login the proxy places the secret in, HTTPS where it is empty.
	Protocol string `json:"protocol,omitempty"`
	// Inject lists where in a request the proxy places the secret: the header, one header by its name, the query or
	// the body, or cert alone.
	Inject []string `json:"inject,omitempty"`
	// Methods lists the HTTP methods a request with the secret may use.
	Methods []string `json:"methods,omitempty"`
	// Paths lists the path globs a request with the secret may reach, * within one segment and ** across segments.
	Paths []string `json:"paths,omitempty"`
	// Ports are the ports of its host a request with the secret may reach, every port of the host where empty.
	Ports []int `json:"ports,omitempty"`
	// Exchange declares the endpoint of the host that hands back tokens bought with the secret, none where empty.
	Exchange Exchange `json:"exchange,omitzero"`
	// Helper lists the credential helpers that hand the secret's marker to the tools in the cage.
	Helper []string `json:"helper,omitempty"`
	// Username is the name the helpers answer beside the marker, o3s where it is empty.
	Username string `json:"username,omitempty"`
	// Expires is when the binding ends, in UTC with whole seconds, and empty for a binding that ends with its host.
	Expires string `json:"expires,omitempty"`
	// NeededBy lists who needs the secret in each phase, whose proxy holds it there. A binding that names no one is
	// the user's for the run alone.
	NeededBy *NeededBy `json:"neededBy,omitempty"`
}

// Cert is the inject site that shows a host's secret, a client certificate with its key in PEM form, to the host.
const Cert = "cert"

// The words firewall add takes to open a host for good and to take its secrets off.
const (
	OpenForGood   = "good"
	WithoutSecret = "none"
)

// Change names a host and the fields to set, an empty field keeping its value or default.
type Change struct {
	Name  string
	Ports []int
	// Secrets are the bindings to add or change, each by its secret's name, an empty rule keeping the one it has.
	Secrets []Binding
	// Expires is the end time to give the host, and empty to keep the one it has.
	Expires string
	// ForGood opens the host for good, taking any end time off.
	ForGood bool
	// SecretsWithHost ends every binding the change names with its host again, taking its own end time off.
	SecretsWithHost bool
	// NoSecret takes every secret off the host.
	NoSecret bool
	// AnyMethod clears the methods rule of every binding the change names, so it goes with every method again.
	AnyMethod bool
	// AnyPath clears the paths rule of every binding the change names, so it goes to every path again.
	AnyPath bool
	// Phase is when the host is needed, the run where it is empty.
	Phase Phase
}

// New hands back the settings of a new home, with both feature stores and the registry their builds fetch features and
// images from, which o3s needs while the cage's image builds. docs/stores.json names the same stores for the docs site.
func New() Config {
	own := NeededBy{Build: []string{o3s}}
	return Config{
		Stores: []Store{{ID: release.FeatureStore}, {ID: "ghcr.io/devcontainers/features"}},
		Hosts: []Host{
			{Name: "ghcr.io", Ports: []int{443}, NeededBy: own},
			{Name: "pkg-containers.githubusercontent.com", Ports: []int{443}, NeededBy: own},
		},
	}
}

// Load reads the settings of the o3s home in a folder, and turns away a file with an entry no rule opens, naming the
// command that removes it.
func Load(home string) (Config, error) {
	c, err := LoadToRemove(home)
	// Hand back a home that fails to read
	if err != nil {
		return Config{}, err
	}
	// Turn away settings with an entry no rule opens
	if err := c.allOpen(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Parse reads settings as a home's file holds them, by the rules Load holds the file to.
func Parse(data []byte) (Config, error) {
	c, err := parse(data)
	// Hand back settings that break a rule of the file
	if err != nil {
		return Config{}, err
	}
	// Turn away settings with an entry no rule opens
	if err := c.allOpen(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// allOpen turns away settings with an entry no rule opens, naming the command that removes it.
func (c Config) allOpen() error {
	var names []string
	var first error
	// Name every entry that reaches a range no rule opens, the first with the range it reaches
	for _, h := range c.Hosts {
		// Note an entry no rule opens
		if err := checkOpen(h.Name); err != nil {
			names = append(names, h.Name)
			first = cmp.Or(first, err)
		}
	}
	// Turn away a file with an entry no rule opens, naming the command that removes it
	if first != nil {
		them := "it"
		// Speak of several entries as them
		if len(names) > 1 {
			them = "them"
		}
		return fmt.Errorf("%s %w, %w, remove %s with o3s firewall rm %s", File, ErrMalformed, first, them, strings.Join(names, " "))
	}
	return nil
}

// LoadToRemove reads the settings of the o3s home in a folder for a command that removes entries, keeping the entries
// no rule opens so the command can remove them.
func LoadToRemove(home string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(home, File))
	// Point a folder that lacks a home at the command that starts one
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("%w in %s, start one with o3s init", ErrNoHome, home)
	}
	// Hand back any other failure to read
	if err != nil {
		return Config{}, err
	}
	return parse(data)
}

// parse reads the settings a file holds, and turns away a file whose entries break the rules o3s writes them by.
func parse(data []byte) (Config, error) {
	c, err := decode(data)
	// Turn away a file that holds anything but the settings o3s writes
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", File, err)
	}
	// Turn away a file whose entries break the rules o3s writes them by
	if err := c.check(); err != nil {
		return Config{}, fmt.Errorf("%s %w, %w", File, ErrMalformed, err)
	}
	c.leaveDefaultsOut()
	return c, nil
}

// leaveDefaultsOut clears every setting that holds its default, so a setting named at its default reads and writes as
// one left out.
func (c *Config) leaveDefaultsOut() {
	// Leave out who needs every binding the user needs in the run alone
	for i := range c.Hosts {
		// Write who needs each binding in its short form
		for j := range c.Hosts[i].Secrets {
			c.Hosts[i].Secrets[j] = withNeedsWritten(c.Hosts[i].Secrets[j])
		}
	}
	// Read the cage's own profile as the profile left out
	if c.AppArmorProfile == CageProfile {
		c.AppArmorProfile = ""
	}
	// Read the home's VM as the isolation left out
	if c.Isolation == VM {
		c.Isolation = ""
	}
	// Read a sign-in that takes stand-ins as one that leaves the mark out
	for i := range c.OAuth {
		// Leave out the mark that holds its default
		if c.OAuth[i].StandIns() {
			c.OAuth[i].Standins = nil
		}
	}
}

// stored is the settings file as o3s reads it, whose hosts may still name who needs them the way an earlier o3s wrote.
type stored struct {
	Config
	Hosts []storedHost `json:"hosts"`
}

// storedHost is a host as o3s reads it, who needs it named by phase or, as an earlier o3s wrote, by alone for the run.
type storedHost struct {
	Host
	By       *[]string `json:"by"`
	NeededBy *NeededBy `json:"neededBy"`
}

// decode reads the settings file and takes the run's reasons a host lists under by as its reasons for the run, so the
// next save writes them by phase.
func decode(data []byte) (Config, error) {
	var s stored
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	// Hand back a file that holds anything but the settings o3s writes
	if err := dec.Decode(&s); err != nil {
		return Config{}, err
	}
	c := s.Config
	c.Hosts = nil
	// Keep the empty host list a file writes
	if s.Hosts != nil {
		c.Hosts = make([]Host, 0, len(s.Hosts))
	}
	// Take who needs each host from the field the file names it in
	for _, sh := range s.Hosts {
		h := sh.Host
		// Turn away a host that names who needs it in both shapes at once
		if sh.By != nil && sh.NeededBy != nil {
			return Config{}, fmt.Errorf("%w, host %s lists who needs it under both by and neededBy", ErrMalformed, h.Name)
		}
		// Read the run's reasons from by, as an earlier o3s wrote them
		if sh.By != nil {
			h.NeededBy = NeededBy{Run: *sh.By}
		}
		// Read the reasons of each phase
		if sh.NeededBy != nil {
			h.NeededBy = *sh.NeededBy
		}
		c.Hosts = append(c.Hosts, h)
	}
	return c, nil
}

// check holds every store and host to the rules o3s writes them by, and names the first that breaks one.
func (c Config) check() error {
	// Name an AppArmor profile outside the two the cage runs under
	if !slices.Contains([]string{"", CageProfile, Unconfined}, c.AppArmorProfile) {
		return fmt.Errorf("appArmorProfile %q, where the cage runs under %q or %q", c.AppArmorProfile, CageProfile, Unconfined)
	}
	// Name an isolation outside the two the stack runs in
	if !slices.Contains([]string{"", Process, VM}, c.Isolation) {
		return fmt.Errorf("isolation %q, where the stack runs in %q or %q", c.Isolation, Process, VM)
	}
	cage, err := c.CageSettings()
	// Name resources in another shape
	if err != nil {
		return err
	}
	vm, err := c.VMSettings()
	// Name a VM size in another shape
	if err != nil {
		return err
	}
	// Name resources beyond the size of the home's VM
	if err := size.Fits(vm, cage); err != nil {
		return err
	}
	stores := map[string]bool{}
	// Check every store
	for _, s := range c.Stores {
		// Name a store that lacks an id or is listed twice
		if s.ID == "" || stores[s.ID] {
			return fmt.Errorf("store %q is empty or listed twice", s.ID)
		}
		stores[s.ID] = true
	}
	keys := map[string]bool{}
	// Check every key
	for _, k := range c.Keys {
		// Name a key that breaks a rule of its fields
		if err := checkKey(k); err != nil {
			return err
		}
		// Name a key listed twice, by its name or its fingerprint
		if keys[k.Name] || keys[k.Fingerprint] {
			return fmt.Errorf("key %s is listed twice", k.Name)
		}
		keys[k.Name] = true
		// Hold the fingerprint of an SSH key apart from the names
		if k.Fingerprint != "" {
			keys[k.Fingerprint] = true
		}
	}
	hosts := map[string]bool{}
	// Check every host
	for _, h := range c.Hosts {
		// Name a host that breaks a rule of a single field, leaving the ranges no rule opens to the load
		if err := validateFields(Change{Name: h.Name, Ports: h.Ports, Secrets: h.Secrets, Expires: h.Expires}); err != nil {
			return err
		}
		// Name a host whose fields contradict each other
		if err := validateHost(h); err != nil {
			return err
		}
		// Name a host that lacks a port or a reason, lists a phase without a reason, or is listed twice in any spelling
		if len(h.Ports) == 0 || !needed(h) || !h.NeededBy.listed() || hosts[spelling(h.Name)] {
			return fmt.Errorf("host %s lacks a port or a reason, lists a phase without one, or is listed twice", h.Name)
		}
		hosts[spelling(h.Name)] = true
	}
	jobs := map[string]bool{}
	// Check every job
	for _, j := range c.Jobs {
		// Name a job that breaks a rule of a job
		if err := validateJob(spelledJob(j)); err != nil {
			return err
		}
		// Name a job listed twice
		if jobs[j.Name] {
			return fmt.Errorf("job %s is listed twice", j.Name)
		}
		jobs[j.Name] = true
	}
	// Name a sign-in that breaks a rule of its own
	if err := c.checkOAuth(); err != nil {
		return err
	}
	// Name a declaration of rights that breaks a rule of its own
	if err := c.checkRights(); err != nil {
		return err
	}
	// Name a secret whose end breaks a rule of its own
	if err := c.checkSecrets(); err != nil {
		return err
	}
	// Name a host that binds a sign-in outside a header
	for _, h := range c.Hosts {
		// Name the host's first binding of a sign-in outside a header
		if err := c.signInSites(h); err != nil {
			return err
		}
	}
	return nil
}

// Save writes the settings in one stable shape and replaces the file in a single step. It turns away settings that
// break a rule o3s writes them by, as the next load would refuse them, and leaves the file as it was.
func (c *Config) Save(home string) error {
	c.Schema = schema
	c.order()
	c.leaveDefaultsOut()
	// Write empty lists as lists, so the shape stays the same
	if c.Stores == nil {
		c.Stores = []Store{}
	}
	// Write empty lists as lists, so the shape stays the same
	if c.Hosts == nil {
		c.Hosts = []Host{}
	}
	// Turn away settings the next load would refuse
	if err := c.check(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	// Hand back a config that fails to encode
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(home, File), append(data, '\n'), 0o644)
}
