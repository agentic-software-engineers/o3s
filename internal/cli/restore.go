package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sops"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// restore is a saved home on its way into a new one, its secrets open.
type restore struct {
	folder string
	home   portable.Home
	// landed marks a home an earlier init wrote the saved one's files and secrets for, its projects perhaps to come.
	landed  bool
	secrets portable.Secrets
	key     portable.Key
}

// readRestore reads a saved home from a folder, shows what it opens and brings, and opens its secrets once the user
// agrees, all before anything is written. A home an earlier init began from the same folder goes on where it stopped,
// and every other home this machine holds stays as it is. It hands back none for a home the user declines.
func readRestore(cmd *cobra.Command, r homes.Record, isNew bool, folder string, yes bool) (*restore, error) {
	h, err := portable.Load(folder)
	// Hand back a folder that holds no saved home
	if err != nil {
		return nil, err
	}
	// Keep a home this machine holds as it is, apart from one this folder began
	if (!isNew || home.Exists(r.Path)) && !h.Begun(r.Name) {
		return nil, fmt.Errorf("%w: this machine keeps the home %s already, name a new one with --name", ErrUsage, r.Name)
	}
	c, err := h.Config()
	// Hand back settings that fail to read
	if err != nil {
		return nil, err
	}
	_, store, err := loadSecrets()
	// Hand back a secrets file that fails to load
	if err != nil {
		return nil, err
	}
	out := cmd.OutOrStdout()
	brings(out, h, c, store)
	ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "make this home")
	// Hand back an answer that fails to arrive
	if err != nil {
		return nil, err
	}
	// Leave everything as it was when the user declines
	if !ok {
		fmt.Fprintln(out, "Made no home")
		return nil, nil
	}
	// Read a recorded home as one the files landed in, since init records a home after it writes its files
	from := &restore{folder: folder, home: h, landed: !isNew}
	// Leave the key out where the secrets landed already or the folder holds none
	if from.landed || !portable.Sealed(folder) {
		return from, nil
	}
	identity, err := readHidden(cmd, "Key that opens the secrets, empty to leave them out")
	// Hand back a key that fails to arrive
	if err != nil {
		return nil, err
	}
	// Make the home without its secrets where the user has lost the key
	if identity == "" {
		fmt.Fprintln(out, "Left the secrets out, store each one with o3s secret add <name>")
		return from, nil
	}
	from.secrets, from.key, err = h.Open(cmd.Context(), sops.Ensured{}, folder, identity)
	return from, err
}

// brings shows everything a saved home opens and brings, since whoever can write its folder decides it, and names each
// secret whose value comes from this machine.
func brings(out io.Writer, h portable.Home, c config.Config, store secrets.Store) {
	lines := []string{"This home comes with:"}
	now := time.Now()
	// Show every host with its ports, its secrets and their rules
	for _, host := range c.Hosts {
		lines = append(lines, "  "+allowed(host, now)+rest(host, "name", "ports", "secrets", "expires", "neededBy"))
		// Show what a secret's line leaves out, and a value of this machine's that goes to the host
		for _, b := range host.Secrets {
			// Add what the host's line leaves out
			if more := rest(b, "name", "inject", "methods", "paths", "ports", "helper", "username", "expires", "neededBy"); more != "" {
				lines = append(lines, "    "+b.Name+more)
			}
			lines = append(lines, held(store, b.Name, "goes to "+host.Name)...)
		}
	}
	var features map[string]json.RawMessage
	_ = json.Unmarshal(h.Features, &features)
	// Show every feature with its options
	for _, name := range h.FeatureNames() {
		lines = append(lines, "  Feature "+name+" "+string(features[name]))
	}
	var env map[string]string
	_ = json.Unmarshal(h.ContainerEnv, &env)
	// Show every variable with its value
	for _, name := range h.EnvNames() {
		lines = append(lines, "  Variable "+name+"="+env[name])
	}
	lines = append(lines, described(h.Own, c)...)
	// Show every sign-in, and one whose tokens the cage holds itself
	for _, o := range c.OAuth {
		line := "  Sign-in " + o.Name + " at " + o.Token
		// Name tokens that reach the cage
		if o.Passthrough {
			line += ", its real tokens in the cage"
		}
		lines = append(lines, line+rest(o, "name", "token", "passthrough", "neededBy"))
	}
	// Show every key with the hosts it logs in to
	for _, k := range c.Keys {
		lines = append(lines, "  Key "+k.Name+rest(k, "name"))
	}
	// Show every job with its whole policy, and each value of this machine's it receives
	for _, j := range c.Jobs {
		lines = append(lines, "  Job "+j.Name+rest(j, "name"))
		// Name a value of this machine's that goes to a host
		for _, b := range j.Secrets {
			lines = append(lines, held(store, b.Name, "goes to "+b.Host)...)
		}
		// Name a value of this machine's that the job reads
		for _, name := range j.Plain {
			lines = append(lines, held(store, name, "goes to the job "+j.Name)...)
		}
	}
	// Show every project with where it clones from
	for _, p := range h.Projects {
		lines = append(lines, "  Project "+p.Name+" from "+p.Remote)
	}
	// Show every store the menu offers features from
	for _, s := range c.Stores {
		lines = append(lines, "  Feature store "+s.ID)
	}
	audit := "off"
	// Name an audit file the home writes
	if c.OCSF {
		audit = "on"
	}
	lines = append(lines, "  Audit events "+audit)
	// Show the settings and the config's keys that have no line of their own
	for _, more := range []string{
		rest(c, "$schema", "hosts", "oauth", "keys", "jobs", "secrets", "stores", "ocsf"),
		rest(h.Own, "features", "containerEnv", "secrets"),
	} {
		// Leave out a part that holds nothing more
		if more != "" {
			lines = append(lines, "  Settings"+more)
		}
	}
	// Show each line with the signs a terminal prints alone, so no text in the folder redraws the screen
	for _, line := range lines {
		say(out, strings.Map(printed, line))
	}
}

// described shows every secret the saved home describes or dates, by its name: what it is for, the page that renews
// it, which a renewal points the user at, and when it ends.
func described(own home.Own, c config.Config) []string {
	var about map[string]devcontainer.Secret
	_ = json.Unmarshal(own.Secrets, &about)
	names := append(slices.Collect(maps.Keys(about)), slices.Collect(maps.Keys(c.Secrets))...)
	slices.Sort(names)
	var lines []string
	// Show each secret once with what the home names of it
	for _, name := range slices.Compact(names) {
		parts := []string{"  Secret " + name}
		// Name what the secret is for, its page and its end, each where the home names it
		for _, part := range []struct{ label, value string }{{"for", about[name].Description}, {"renewed at", about[name].DocumentationURL}, {"ends", c.Secrets[name].Expires}} {
			// Leave out a part the home leaves unnamed
			if part.value != "" {
				parts = append(parts, part.label+" "+part.value)
			}
		}
		lines = append(lines, strings.Join(parts, ", "))
	}
	return lines
}

// held names a secret this machine holds a value for and where the home takes it, since the saved home names the secret
// alone and the value is the user's own.
func held(store secrets.Store, name, where string) []string {
	// Leave out a secret whose value comes from the folder
	if _, ok := store.Value(name); !ok {
		return nil
	}
	return []string{"  ! This machine's own value of " + name + " " + where}
}

// rest shows the fields of a part of the settings that its line leaves out, as JSON after a space, and nothing where
// the line shows all of them. A field the settings gain later shows here from the start.
func rest(part any, shown ...string) string {
	data, _ := json.Marshal(part)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(data, &fields)
	// Leave out each field the line shows
	for _, name := range shown {
		delete(fields, name)
	}
	// Show nothing where the line shows every field
	if len(fields) == 0 {
		return ""
	}
	more, _ := json.Marshal(fields)
	return " " + string(more)
}

// printed keeps a sign a terminal prints, and puts a mark in the place of any other.
func printed(r rune) rune {
	// Keep a sign that prints
	if unicode.IsPrint(r) {
		return r
	}
	return unicode.ReplacementChar
}

// apply puts the saved home into the new one's files and its secrets on this machine, and keeps its key for the saves
// to come.
func (from *restore) apply(cmd *cobra.Command, r homes.Record) error {
	// Hand back a beginning that stays unnoted, which the next init goes on from
	if err := from.home.Begin(r.Name); err != nil {
		return err
	}
	// Hand back files that stay unwritten
	if err := from.home.Apply(r.Path); err != nil {
		return err
	}
	// Leave this machine's secrets as they are for a home without its own
	if from.secrets.Empty() {
		return nil
	}
	// Hand back a secrets file that fails to start
	if err := own(); err != nil {
		return err
	}
	path, store, err := loadSecrets()
	// Hand back a secrets file that fails to load
	if err != nil {
		return err
	}
	kept, err := from.secrets.Put(&store, agekey.Dir(r.Name))
	// Hand back secrets that fail to land
	if err != nil {
		return err
	}
	// Hand back a secrets file that fails to save
	if err := store.Save(path); err != nil {
		return err
	}
	// Name what this machine holds with another value
	if len(kept) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "Kept this machine's own value, which differs from the saved one: %s\n", strings.Join(kept, ", "))
	}
	return from.key.Keep(r.Name)
}

// projects starts the new home's cage and clones every saved project into it, and names the ones still to come, such as
// those a sign-in in the cage has yet to open, and the command that goes on.
func (from *restore) projects(cmd *cobra.Command, r homes.Record) error {
	// Leave the cage's first start to the user of a home without projects
	if len(from.home.Projects) == 0 {
		return portable.Finish(r.Name)
	}
	// Name what is still to come where the cage stays down or a clone fails
	if err := from.clone(cmd, r); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "error: %v\n", err)
		from.later(cmd, r)
		return nil
	}
	return portable.Finish(r.Name)
}

// clone starts the cage and clones every saved project, dropping each one that lands from those left.
func (from *restore) clone(cmd *cobra.Command, r homes.Record) error {
	cg, err := startedCage(cmd, r)
	// Hand back a cage that stays down
	if err != nil {
		return err
	}
	c, err := config.Load(r.Path)
	// Hand back settings that fail to load
	if err != nil {
		return err
	}
	ws, err := workspace.Load(home.Workspace(r.Path))
	// Hand back a workspace that fails to load
	if err != nil {
		return err
	}
	// Pass over the projects an earlier init cloned
	from.home.Projects = slices.DeleteFunc(from.home.Projects, func(p portable.Project) bool {
		repo, _, err := p.Repository()
		return err == nil && slices.ContainsFunc(ws.Folders(), func(f workspace.Folder) bool { return f.Path == repo.Path() })
	})
	var failed error
	from.home.Projects = slices.DeleteFunc(from.home.Projects, func(p portable.Project) bool {
		repo, at, err := p.Repository()
		// Name a host the firewall keeps the clone from
		if err == nil && !c.Allows(config.Run, at.Host, at.Port) {
			err = fmt.Errorf("the firewall blocks %s:%d, which %s clones from", at.Host, at.Port, repo.FullName())
		}
		// Clone a project whose host is open
		if err == nil {
			err = cloneInto(cmd, cg, r.Path, ws, repo, agentless(r), firewallRefused(cmd, r))
		}
		// Keep the first failure, with the rest of the projects still to come
		if err != nil && failed == nil {
			failed = err
		}
		return err == nil
	})
	return failed
}

// startedCage starts the cage of a home, in its VM or on this machine, and reaches it.
func startedCage(cmd *cobra.Command, r homes.Record) (inCage, error) {
	// Start the cage of a home in its VM
	if r.Driven() {
		m, err := managed(r)
		// Hand back a VM out of reach
		if err != nil {
			return nil, err
		}
		// Hand back a cage that stays down
		if err := m.start(cmd); err != nil {
			return nil, err
		}
	}
	return cageOf(cmd, r)
}

// later names the projects still to clone and the command that goes on, and nothing for a home that comes from no saved
// one.
func (from *restore) later(cmd *cobra.Command, r homes.Record) {
	// Leave a home that comes from no saved one alone
	if from == nil {
		return
	}
	out := cmd.OutOrStdout()
	// Name every project still to clone
	for _, p := range from.home.Projects {
		fmt.Fprintf(out, "Still to clone: %s\n", p.Name)
	}
	fmt.Fprintf(out, "To go on once the cause is gone or the home is signed in, run:\n  %s\n", homeCommand(r, "init --from "+from.folder))
}
