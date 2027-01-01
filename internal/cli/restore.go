package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/sops"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// restore is a saved home on its way into a new one, its secrets open.
type restore struct {
	home    portable.Home
	secrets portable.Secrets
	key     portable.Key
}

// readRestore reads a saved home from a folder, shows what it opens and brings, and opens its secrets once the user
// agrees, all before anything is written. It hands back none for a home the user declines.
func readRestore(cmd *cobra.Command, r homes.Record, isNew bool, folder string, yes bool) (*restore, error) {
	// Keep a home this machine holds as it is
	if !isNew {
		return nil, fmt.Errorf("%w: this machine keeps the home %s already, name a new one with --name", ErrUsage, r.Name)
	}
	h, err := portable.Load(folder)
	// Hand back a folder that holds no saved home
	if err != nil {
		return nil, err
	}
	c, err := h.Config()
	// Hand back settings that fail to read
	if err != nil {
		return nil, err
	}
	out := cmd.OutOrStdout()
	brings(out, h, c)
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
	from := &restore{home: h}
	// Leave the key out where the folder holds no secrets
	if !portable.Sealed(folder) {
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

// brings shows everything a saved home opens and brings, since whoever can write its folder decides it.
func brings(out io.Writer, h portable.Home, c config.Config) {
	lines := []string{"This home comes with:"}
	now := time.Now()
	// Show every host with its ports, its secrets and their rules
	for _, host := range c.Hosts {
		lines = append(lines, "  "+allowed(host, now))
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
	// Show every sign-in, and one whose tokens the cage holds itself
	for _, o := range c.OAuth {
		line := "  Sign-in " + o.Name + " at " + o.Token
		// Name tokens that reach the cage
		if o.Passthrough {
			line += ", its real tokens in the cage"
		}
		lines = append(lines, line)
	}
	// Show every key with the hosts it logs in to
	for _, k := range c.Keys {
		lines = append(lines, strings.TrimRight("  Key "+k.Name+" ("+string(k.Kind)+") "+strings.Join(k.Destinations, ", "), " "))
	}
	// Show every job with what it reaches and receives
	for _, j := range c.Jobs {
		lines = append(lines, "  "+jobReading(j))
	}
	// Show every project with where it clones from
	for _, p := range h.Projects {
		lines = append(lines, "  Project "+p.Name+" from "+p.Remote)
	}
	// Show each line with the signs a terminal prints alone, so no text in the folder redraws the screen
	for _, line := range lines {
		say(out, strings.Map(printed, line))
	}
}

// jobReading names a job with the project it runs in, the hosts it reaches, and the secrets and keys it works with.
func jobReading(j config.Job) string {
	parts := []string{"Job " + j.Name + " for " + j.Project}
	// Add every host the job reaches
	for _, h := range j.Hosts {
		parts = append(parts, "reaches "+h.Name+":"+config.JoinPorts(h.Ports))
	}
	// Add every secret with the host it travels to
	for _, b := range j.Secrets {
		parts = append(parts, "sends "+b.Name+" to "+b.Host)
	}
	// Add every value the job receives in plain form
	for _, name := range j.Plain {
		parts = append(parts, "reads "+name)
	}
	// Add every key that decrypts for the job
	for _, k := range j.Keys {
		parts = append(parts, "decrypts with "+k.Name)
	}
	return strings.Join(parts, ", ")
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

// projects starts the new home's cage and clones every saved project into it, and names the ones to add later, such as
// those a sign-in in the cage has yet to open.
func (from *restore) projects(cmd *cobra.Command, r homes.Record) {
	// Leave the cage's first start to the user of a home without projects
	if len(from.home.Projects) == 0 {
		return
	}
	// Name the projects to add later where the cage stays down
	if err := from.clone(cmd, r); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "error: %v\n", err)
		from.later(cmd, r)
	}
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
	var failed error
	from.home.Projects = slices.DeleteFunc(from.home.Projects, func(p portable.Project) bool {
		repo, at, err := p.Repository()
		// Name a host the firewall keeps the clone from
		if err == nil && !c.Allows(config.Run, at.Host, at.Port) {
			err = fmt.Errorf("the firewall blocks %s:%d, which %s clones from", at.Host, at.Port, repo.FullName())
		}
		// Clone a project whose host is open
		if err == nil {
			err = cloneInto(cmd, cg, r.Path, ws, repo)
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

// later names the command that adds each saved project still to clone, and nothing for a home that comes from no saved
// one.
func (from *restore) later(cmd *cobra.Command, r homes.Record) {
	// Leave a home without projects to clone alone
	if from == nil || len(from.home.Projects) == 0 {
		return
	}
	fmt.Fprintln(cmd.OutOrStdout(), "Projects still to clone, once the home runs and is signed in:")
	// Name every project's command
	for _, p := range from.home.Projects {
		fmt.Fprintln(cmd.OutOrStdout(), "  "+homeCommand(r, "project add "+p.Remote))
	}
}
