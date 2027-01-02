package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/ide"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/restart"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/size"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newInit builds the command that makes a home, and prepares the host for it on every start.
func newInit() *cobra.Command {
	var skipVM, skipAppArmor, guest, yes, atBoot, named bool
	var name, folder string
	c := &cobra.Command{
		Use:   "init",
		Short: "Make an o3s home, or prepare the host for one",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Turn away AppArmor's opt-out for a home in its VM, where AppArmor always runs
			if skipAppArmor && !skipVM {
				return fmt.Errorf("%w: AppArmor always runs in the home's VM, pair --dangerously-skip-apparmor with --dangerously-skip-vm", ErrUsage)
			}
			// Turn away a name outside the rules a home's name follows
			if name != "" && !homes.ValidName(name) {
				return fmt.Errorf("%w: name the home with up to 32 lowercase letters, digits, dashes and underscores, led by a letter or digit", ErrUsage)
			}
			// Turn away a home outside its VM where this system leaves every stack to a machine home, naming why
			if skipVM {
				// Name the machine home that runs the stack
				if err := leftToMachine(vm.Native{}.Engine()); err != nil {
					return fmt.Errorf("%w: a home without its VM runs on a machine's own kernel, as %w", ErrUsage, err)
				}
			}
			r, isNew, err := initTarget(name)
			asks := isNew && !guest && !skipVM && !yes && folder == "" && isInteractive(cmd.InOrStdin(), cmd.OutOrStdout())
			// Hand back a home that stays unknown, and one among several that no terminal names
			if err != nil && (!asks || !errors.Is(err, errSeveralHomes)) {
				return err
			}
			// Ask a new home at a terminal its name and where it runs, in the menu's own dialog, where the flags leave it
			// open, the name the user gives offered first
			if asks {
				homeName = cmp.Or(name, homeName)
				return openMenu(cmd.Context(), nil, []string{"init"})
			}
			// Give a new home on this machine its folder in the user's home folder, named as its stack
			if isNew && (guest || skipVM) {
				userHome, err := os.UserHomeDir()
				// Hand back a user's home folder that stays unknown
				if err != nil {
					return err
				}
				r.Path = filepath.Join(userHome, r.Stack())
			}
			// Record the engine of a new home whose stack runs on this machine's own kernel
			if isNew && skipVM {
				r.Engine = homes.Process
			}
			// Give a new home its VM, the default, run by this system's own engine
			if isNew && !guest && !skipVM {
				r = homes.VMHome(r.Name, vm.Native{}.Engine())
			}
			// Ready the stack of a home its host pushed into this VM, the host keeping what it owns
			if r.Guest {
				return stage(cmd, r)
			}
			s := steps{out: cmd.OutOrStdout(), named: named}
			var from *restore
			// Read the saved home the new one comes from, and have the user agree to it before anything is written
			if folder != "" {
				from, err = readRestore(cmd, r, isNew, folder, yes)
				// Hand back a folder that fails to read, and leave a home the user declines unmade
				if err != nil || from == nil {
					return err
				}
			}
			// Hand back a home that fails to appear, naming the command that goes on for one from a saved home
			if err := makeHome(cmd, r, isNew && skipVM, skipAppArmor, from, s); err != nil {
				from.later(cmd, r)
				return err
			}
			// Bring the saved projects back into the new home's cage
			if from != nil {
				// Hand back a finish that stays unnoted
				if err := from.projects(cmd, r); err != nil {
					return err
				}
			}
			// Leave the home's start to the user where the start at boot stays unasked
			if !atBoot {
				return nil
			}
			s.start(menu.StepBoot)
			return startAtBoot(cmd, r, s)
		},
	}
	c.Flags().BoolVar(&skipVM, "dangerously-skip-vm", false, "run the stack on this machine's kernel, without the home's VM")
	c.Flags().BoolVar(&skipAppArmor, "dangerously-skip-apparmor", false, "run the cage without AppArmor, for a home without its VM on a host that lacks it")
	c.Flags().StringVar(&name, "name", "", "name a home of its own, apart from the default home o3s")
	c.Flags().BoolVarP(&yes, "yes", "y", false, "take the recommended answers, the home's VM among them, without asking")
	c.Flags().StringVar(&folder, "from", "", "make the home o3s save kept in this folder, its projects cloned again")
	c.Flags().BoolVar(&atBoot, "start-at-boot", false, "start the home at boot, before anyone logs in")
	c.Flags().BoolVar(&guest, "guest", false, "make the home inside the VM it runs in")
	c.Flags().BoolVar(&named, strings.TrimPrefix(menu.StepsFlag, "--"), false, "name each step on a line of its own as it starts")
	_ = c.Flags().MarkHidden("guest")
	_ = c.Flags().MarkHidden(strings.TrimPrefix(menu.StepsFlag, "--"))
	return c
}

// makeHome makes a home whose VM a driver runs, its files kept on this machine, and a home whose files live on this
// machine otherwise.
func makeHome(cmd *cobra.Command, r homes.Record, process, skipAppArmor bool, from *restore, s steps) error {
	// Make the home whose VM a driver runs, its files kept on this machine
	if r.Driven() {
		return initDriven(cmd, r, from, s)
	}
	return initHere(cmd, r, process, skipAppArmor, from, s)
}

// steps names each step of init on a line of its own as it starts it, where the caller asks for them.
type steps struct {
	out   io.Writer
	named bool
}

// start names the step init starts, where the caller asks for the steps.
func (s steps) start(key string) {
	// Name the step where the caller asks for the steps
	if s.named {
		fmt.Fprintln(s.out, menu.StepLine(key))
	}
}

// wait reports a step waiting on the step it names, where the caller asks for the steps.
func (s steps) wait(key, label string) {
	// Report the wait where the caller asks for the steps
	if s.named {
		fmt.Fprintln(s.out, menu.WaitLine(key, label))
	}
}

// initTarget picks the home init works on: the one --name or --home names, new where this machine keeps none under that
// name, else the home the working folder or the default names, and a new default home where this machine keeps none.
func initTarget(name string) (homes.Record, bool, error) {
	name = cmp.Or(name, homeName)
	// Take the home the working folder or the default names, where no name is given
	if name == "" {
		r, err := currentHome()
		// Take the home that stands
		if err == nil {
			return r, false, nil
		}
		// Offer a new home among several, its name left for the user to give
		if errors.Is(err, errSeveralHomes) {
			return homes.Record{}, true, err
		}
		// Hand back any failure other than a machine that keeps no home
		if !errors.Is(err, errNoHomeYet) {
			return homes.Record{}, false, err
		}
		name = homes.Default
	}
	r, err := homes.Load(name)
	// Take the home this machine keeps under the name
	if err == nil {
		return r, false, nil
	}
	// Hand back any failure other than a name this machine keeps no home under
	if !errors.Is(err, homes.ErrUnknown) {
		return homes.Record{}, false, err
	}
	return homes.Record{Name: name}, true, nil
}

// initHere makes a home whose files live on this machine, where its folder lacks them, and prepares the host for it.
// A new home outside its VM records that choice, which every later start reads.
func initHere(cmd *cobra.Command, r homes.Record, process, skipAppArmor bool, from *restore, s steps) error {
	secretsFile, err := secrets.Path()
	// Hand back a secrets file whose place stays unknown
	if err != nil {
		return err
	}
	// Turn away a home that would show the cage the host's secrets, CA or tools
	if f, ok := home.Holds(r.Path, filepath.Dir(secretsFile), paths.Config(), paths.State(), paths.Data()); ok {
		return fmt.Errorf("%s holds %s, which the cage would see, so the home needs a folder apart from it", r.Path, f)
	}
	// Hand back a stack's name another home's stack holds on this machine's Docker
	if err := stackFree(cmd, r); err != nil {
		return err
	}
	s.start(menu.StepFiles)
	// Hand back a folder that fails to appear, open to read as a folder a user makes, since the cage's user reads it
	// through its mount
	if err := os.MkdirAll(r.Path, 0o755); err != nil { //nolint:gosec // the cage's user reads the home through its mount
		return err
	}
	fresh, err := writeHome(cmd, r, from)
	// Hand back a folder that fails to become a home
	if err != nil {
		return err
	}
	// Record the choice of a home outside its VM, which every later start reads
	if process {
		// Hand back a choice that stays unrecorded
		if err := recordProcess(r.Path, skipAppArmor); err != nil {
			return err
		}
	}
	// Hand back a home that stays unrecorded
	if err := homes.Save(r); err != nil {
		return err
	}
	// Hand back a host that fails to prepare
	if err := prepare(cmd, r, s); err != nil {
		return err
	}
	pointOn(cmd.OutOrStdout(), r, fresh)
	return nil
}

// onMachine leads the line init prints for each step the home's own machine runs, where the driver keeps the home's
// files alone.
const onMachine = "Left to a machine home: "

// machineSteps name the steps of init that need the machine the home's VM runs on, in the order init takes them. The
// host process makes the proxy's CA as it starts.
var machineSteps = []string{"make the VM", "start the host process", "ready the stack"}

// initDriven makes a home whose VM a driver answers for, its files kept on this machine, step by step: it checks that
// this machine runs the VM, writes the home's files and what this machine owns for it, and runs the steps of the VM,
// or names each of them where the driver leaves the VM to the home's own machine. A step that fails names its cause,
// and running init again goes on where it stopped.
func initDriven(cmd *cobra.Command, r homes.Record, from *restore, s steps) error {
	m, err := managed(r)
	// Hand back an engine whose driver this system lacks
	if err != nil {
		return err
	}
	checked := vm.Check(m.d)
	// Hand back a machine that lacks what runs the VM, before anything is written or downloads
	if checked != nil && !errors.Is(checked, vm.ErrOnMachine) {
		return checked
	}
	s.start(menu.StepFiles)
	// Hand back a folder that fails to appear, open to its owner alone, since the VM gets its own copy
	if err := os.MkdirAll(r.Path, 0o700); err != nil {
		return err
	}
	fresh, err := writeHome(cmd, r, from)
	// Hand back a folder that fails to become a home
	if err != nil {
		return err
	}
	// Hand back a home that stays unrecorded
	if err := homes.Save(r); err != nil {
		return err
	}
	// Hand back what the home's files need, where it fails to appear
	if err := own(); err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	// Name every step the home's own machine runs, where the driver keeps the home's files alone
	if checked != nil {
		// Name each step on a line of its own
		for _, step := range machineSteps {
			fmt.Fprintln(out, onMachine+step)
		}
		waiting(cmd.ErrOrStderr(), r.Path)
		pointOn(out, r, fresh)
		return nil
	}
	return runVM(cmd, m, r, fresh, s)
}

// runVM runs the steps of init that need the machine the home's VM runs on: it makes and starts the VM at the size the
// home sets, brings up the host process, hands the VM the home's files, has the o3s there ready the stack, and marks
// the VM finished.
func runVM(cmd *cobra.Command, m machine, r homes.Record, fresh bool, s steps) error {
	s.start(menu.StepVM)
	// Hand back a VM whose finish stays recorded, so a VM made again reads as unfinished until its guest init ends
	if err := vm.MarkUnfinished(r.Name); err != nil {
		return err
	}
	ctx, out := cmd.Context(), cmd.OutOrStdout()
	fmt.Fprintf(out, "Making the VM %s, its first start downloads its image and takes a few minutes\n", m.name)
	// Hand back a VM that fails to appear or stays down
	if err := m.boot(cmd); err != nil {
		return err
	}
	s.start(menu.StepHost)
	// Hand back a host process that stays silent
	if err := hostUp(cmd, r); err != nil {
		return err
	}
	s.start(menu.StepStack)
	// Hand back files that fail to reach the VM
	if err := m.push(ctx); err != nil {
		return err
	}
	fmt.Fprintln(out, "Readying the stack in the VM")
	// Hand back a stack that fails to ready in the VM, with the exit code of the o3s there
	if err := m.run(cmd, m.guest("init")...); err != nil {
		return err
	}
	// Hand back a home whose finish stays unrecorded
	if err := vm.MarkReady(r.Name); err != nil {
		return err
	}
	waiting(cmd.ErrOrStderr(), r.Path)
	pointOn(out, r, fresh)
	return nil
}

// writeHome writes a new home into a folder that lacks one, and the files a home needs where it lacks them, naming
// each, puts what a saved home holds into a new one, and reports whether the home is new.
func writeHome(cmd *cobra.Command, r homes.Record, from *restore) (bool, error) {
	out := cmd.OutOrStdout()
	fresh := !home.Exists(r.Path)
	// Write a new home into a folder that lacks one
	if fresh {
		written, err := home.Init(r.Path, r.InVM())
		// Hand back a folder that fails to become a home
		if err != nil {
			return false, err
		}
		fmt.Fprintf(out, "Wrote %s\n", written[0])
		fmt.Fprintf(out, "Wrote %s%c (%d files)\n", filepath.Join(r.Path, ".devcontainer"), filepath.Separator, len(written)-1)
	}
	seeded, err := home.Seed(r.Path)
	// Hand back a home whose missing files stay unwritten
	if err != nil {
		return false, err
	}
	// Name every file the home lacked
	for _, path := range seeded {
		fmt.Fprintf(out, "Wrote %s\n", path)
	}
	// Leave a home that comes from no saved one, and one the saved home's files landed in, as it is
	if from == nil || from.landed {
		return fresh, nil
	}
	return fresh, from.apply(cmd, r)
}

// pointOn points a new home at what comes next, and a home whose stack differs from this binary at update.
func pointOn(out io.Writer, r homes.Record, fresh bool) {
	// Point a new home at what comes next
	if fresh {
		nextSteps(out, r)
		return
	}
	changes, err := home.Refresh(r.Path, r.InVM())
	// Point a stack that differs from this binary at update
	if err == nil && len(changes) > 0 {
		fmt.Fprintln(out, "The stack differs from this o3s, run o3s update")
	}
}

// homeCommand is the command line that runs an o3s command on a home from any folder, which names a home other than
// the default with --home.
func homeCommand(r homes.Record, command string) string {
	// Leave the default home unnamed, since every command finds it
	if r.Name == homes.Default {
		return "o3s " + command
	}
	return "o3s --home " + r.Name + " " + command
}

// recordProcess records in a home's settings that its stack runs on this machine's kernel, and free of AppArmor where
// the home chose so.
func recordProcess(dir string, skipAppArmor bool) error {
	c, err := config.Load(dir)
	// Hand back settings that fail to load
	if err != nil {
		return err
	}
	c.Isolation = config.Process
	// Record the cage's run outside AppArmor
	if skipAppArmor {
		c.AppArmorProfile = config.Unconfined
	}
	return c.Save(dir)
}

// own readies what a home's files need from where they live: the secrets file.
func own() error {
	path, err := secrets.Path()
	// Hand back a secrets file whose place stays unknown
	if err != nil {
		return err
	}
	_, err = home.SeedSecrets(path)
	return err
}

// prepare readies the host for a home whose stack runs on this machine: what the home's files need, the machine the
// stack runs on, and the host process the cage reaches the internet through, which makes the proxy's CA the cage's
// stack mounts.
func prepare(cmd *cobra.Command, r homes.Record, s steps) error {
	// Hand back what the home's files need, where it fails to appear
	if err := own(); err != nil {
		return err
	}
	s.start(menu.StepStack)
	// Hand back a machine that fails to ready itself for the stack
	if err := stage(cmd, r); err != nil {
		return err
	}
	s.start(menu.StepHost)
	// Bring up the host process the cage reaches the internet through, before compose mounts its sockets
	if err := hostUp(cmd, r); err != nil {
		return err
	}
	waiting(cmd.ErrOrStderr(), r.Path)
	return nil
}

// hostUp brings up the home's host process and names its pid, where the user leaves it to o3s.
func hostUp(cmd *cobra.Command, r homes.Record) error {
	// Leave the host process to a user who runs it apart
	if os.Getenv(hostSetting) == hostSkip {
		return nil
	}
	info, err := ensureHost(cmd, r)
	// Hand back a host process that stays silent
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "The host process runs, pid %d\n", info.PID)
	return nil
}

// stage readies the machine a home's stack runs on: the cage's confinement and limits, the values compose reads, the
// stack's name among them, and the renewal of a cage made from an earlier stack.
func stage(cmd *cobra.Command, r homes.Record) error {
	dir := r.Path
	out := cmd.OutOrStdout()
	// Name a home that runs outside its VM on every start
	if c, err := config.Load(dir); err == nil && c.Isolation == config.Process {
		warn(cmd.ErrOrStderr(), `the home runs without its VM, remove "isolation" from o3s.json to go back to the secure default`)
	}
	// Wait for the stack's images the VM's image carries, which load beside the boot
	if r.Guest {
		// Hand back images that fail to load
		if err := startUnit(cmd.Context(), vm.ImagesUnit); err != nil {
			return fmt.Errorf("load the stack's images: %w", err)
		}
	}
	// Hand back an engine too old to mount the cage's tools
	if err := host.CheckEngine(cmd.Context()); err != nil {
		return err
	}
	cage, err := cageRuntime(cmd, dir)
	// Hand back a cage that would lack the confinement it asks for
	if err != nil {
		return err
	}
	// Load the cage's own profile where the cage runs with it
	if cage.AppArmorProfile == config.CageProfile {
		note, err := host.Profile(cmd.Context(), filepath.Join(dir, ".devcontainer", "apparmor.conf"))
		// Hand back a profile that fails to read
		if err != nil {
			return err
		}
		// Say what the confinement step found or did
		if note != "" {
			fmt.Fprintln(out, note)
		}
	}
	machine := size.Host()
	// Size the cage against the home's VM where the stack runs in one
	if r.Guest {
		machine = size.Guest()
	}
	limits, err := cageLimits(cmd, dir, machine)
	// Hand back limits the machine fails to grant
	if err != nil {
		return err
	}
	cage.Limits = limits
	cage.Sums, err = home.Stamp(dir)
	// Hand back a stack whose sums stay unwritten
	if err != nil {
		return err
	}
	// Name every other home on this machine, since this release runs one home per machine
	for _, other := range homes.List() {
		// Name a home apart from this one whose stack runs on this machine
		if other.Name != r.Name && !other.Driven() {
			warn(cmd.ErrOrStderr(), "the home %s in %s runs on this machine too, and o3s runs one home per machine for now", other.Name, other.Path)
		}
	}
	digest, err := host.Env(r, cage)
	// Hand back values compose reads that stay unwritten
	if err != nil {
		return err
	}
	return renew(cmd, dir, digest)
}

// renew removes a stopped cage made from another stack than the one a cage made now comes from, its volumes kept, so
// the start that follows makes it anew, the way Compose recreates a container whose config hash moved. A running cage
// keeps its stack until its next start, which renews it.
func renew(cmd *cobra.Command, dir, digest string) error {
	containers, err := restart.Labeled(cmd.Context(), dir, "cage", home.StackLabel)
	// Hand back a cage the engine fails to describe
	if err != nil {
		return err
	}
	// Weigh every container of the cage
	for _, c := range containers {
		// Keep a cage made from the stack as it stands
		if c.Label == digest {
			continue
		}
		// Name the start that renews a cage that runs
		if c.Running {
			fmt.Fprintln(cmd.OutOrStdout(), "The cage runs an earlier stack, its next start renews it")
			continue
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Removed the cage made from an earlier stack, its next start makes it anew")
		// Hand back a cage that stays
		if err := restart.RemoveContainer(cmd.Context(), c.ID); err != nil {
			return err
		}
	}
	return nil
}

// waiting warns about every secret a host carries that still waits for its value, with the command that gives it one.
func waiting(errOut io.Writer, dir string) {
	c, err := config.Load(dir)
	// Leave the names to the commands that read the settings, which report a broken file themselves
	if err != nil {
		return
	}
	_, store, err := loadSecrets()
	// Leave the names where the secrets file fails to read
	if err != nil {
		return
	}
	named := map[string]bool{}
	// Look at every host's secrets
	for _, h := range c.Hosts {
		// Look at every secret the host carries
		for _, name := range h.SecretNames() {
			_, set := store.Value(name)
			_, signIn := c.FindSignIn(name)
			// Name a secret once while it waits for its value, leaving out the sign-ins, which hold none
			if !set && !signIn && !named[name] {
				named[name] = true
				warn(errOut, "%s waits for its value: echo \"$TOKEN\" | o3s secret add %s", name, name)
			}
		}
	}
}

// nextSteps points a new home at the commands that fill it and the one that opens its cage: VS Code where it reaches
// the cage from here, and a shell for a home in its VM that VS Code leaves out.
func nextSteps(out io.Writer, r homes.Record) {
	fmt.Fprintf(out, "\nNext steps:\n")
	w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintf(w, "  %s\tallow a host\n", homeCommand(r, "firewall add <host> --port 443"))
	fmt.Fprintf(w, "  echo \"$TOKEN\" | %s\tstore a secret\n", homeCommand(r, "secret add <name>"))
	open, note := "cage ide", "open it in the cage"
	// Point a home in its VM that VS Code leaves out at the shell in its cage
	if r.Driven() && !ide.Opens(ide.Detect()) {
		open, note = "cage shell", "open a shell in the cage"
	}
	fmt.Fprintf(w, "  %s\t%s\n", homeCommand(r, open), note)
	_ = w.Flush()
}

// cageRuntime picks how the cage runs. Where Docker offers Sysbox, the cage runs in a user namespace of its own, its
// processes keep the privileges they start with, and Sysbox's isolation stands in for AppArmor. Elsewhere it runs under runc
// with its own AppArmor profile, and exec grants the file capabilities the nested engine's id-mapping helpers hold.
func cageRuntime(cmd *cobra.Command, dir string) (host.Cage, error) {
	sysbox, err := host.DaemonSysbox(cmd.Context())
	// Hand back the error that reading the runtimes meets
	if err != nil {
		return host.Cage{}, err
	}
	// Run the cage under Sysbox where Docker offers it
	if sysbox {
		return host.Cage{Runtime: host.SysboxRuntime, AppArmorProfile: config.Unconfined, NoNewPrivileges: true}, nil
	}
	profile, err := appArmorProfile(cmd, dir)
	// Hand back the error that picking the profile meets
	if err != nil {
		return host.Cage{}, err
	}
	return host.Cage{Runtime: "runc", AppArmorProfile: profile}, nil
}

// cageLimits settles the cage's limits on the machine its stack runs on from the home's settings, and leaves out each
// one Docker leaves unenforced, naming it. A cage that shares the host's own kernel and its processors and memory has
// the way to limits of its own named.
func cageLimits(cmd *cobra.Command, dir string, machine size.Machine) (size.Limits, error) {
	c, err := config.Load(dir)
	// Hand back a home whose settings fail to load
	if err != nil {
		return size.Limits{}, err
	}
	set, err := c.CageSettings()
	// Hand back resources in another shape
	if err != nil {
		return size.Limits{}, err
	}
	limits, err := size.Cage(machine, set)
	// Hand back limits beyond the machine, in the settings' words
	if err != nil {
		return size.Limits{}, fmt.Errorf("size the cage: %w", err)
	}
	// Name the way to limits for a cage that shares the host's processors and memory
	if c.Isolation == config.Process && set == (size.Settings{}) {
		fmt.Fprintf(cmd.OutOrStdout(), "The cage shares this machine's processors and memory. Set %s in %s to give it limits of its own.\n", `"resources": {"cpus": 4, "memory": "8GiB"}`, config.File)
	}
	enforced, err := host.DaemonLimits(cmd.Context())
	// Hand back the error that reading the daemon's limits meets
	if err != nil {
		return size.Limits{}, err
	}
	limits, unenforced := enforced.Apply(limits)
	// Name every limit the engine leaves unenforced
	if len(unenforced) > 0 {
		warn(cmd.ErrOrStderr(), "the cage runs free of its %s limits, which Docker enforces once it holds their cgroup controllers, through cgroup delegation for rootless Docker", strings.Join(unenforced, ", "))
	}
	return limits, nil
}

// stackFree turns away a home whose stack's name another home's stack holds on this machine's Docker, with the flag
// that picks another name.
func stackFree(cmd *cobra.Command, r homes.Record) error {
	owner, err := host.StackOwner(cmd.Context(), r.Stack())
	// Hand back the error that reading the stacks meets
	if err != nil {
		return err
	}
	// Turn away a name the stack of a home elsewhere holds
	if owner != "" && owner != r.Path {
		return fmt.Errorf("the stack %s belongs to the home in %s, give this home a name of its own with o3s init --name NAME", r.Stack(), owner)
	}
	return nil
}

// appArmorProfile picks the cage's AppArmor profile: unconfined where the home opts out, its own where Docker confines
// with AppArmor, and turns the cage away otherwise, since it would run less confined than it asks.
func appArmorProfile(cmd *cobra.Command, dir string) (string, error) {
	c, err := config.Load(dir)
	// Hand back a home whose settings fail to load
	if err != nil {
		return "", err
	}
	// Run unconfined where the home opts out, and say so
	if c.AppArmorProfile == config.Unconfined {
		warn(cmd.ErrOrStderr(), `the cage runs without AppArmor, remove "appArmorProfile" from o3s.json to go back to the secure default`)
		return config.Unconfined, nil
	}
	confines, err := host.DaemonAppArmor(cmd.Context())
	// Hand back the error that reading the security options meets
	if err != nil {
		return "", err
	}
	// Refuse a cage Docker would start unconfined by its profile
	if !confines {
		return "", host.NoConfinement(cmd.Context())
	}
	return config.CageProfile, nil
}
