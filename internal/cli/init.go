package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newInit builds the command that makes the working folder a home, and prepares the host for it on every start.
func newInit() *cobra.Command {
	var skipVM, skipAppArmor, guest, yes bool
	var name string
	c := &cobra.Command{
		Use:   "init",
		Short: "Make this folder an o3s home, or prepare the host for the home it is",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := workingHome()
			// Hand back a working folder that stays unknown
			if err != nil {
				return err
			}
			// Turn away AppArmor's opt-out for a home in its VM, where AppArmor always runs
			if skipAppArmor && !skipVM {
				return fmt.Errorf("%w: AppArmor always runs in the home's VM, pair --dangerously-skip-apparmor with --dangerously-skip-vm", ErrUsage)
			}
			_, vmErr := vm.Find(dir)
			// Turn away a stack's name for a home in its VM, where the VM's own Docker holds one stack alone
			if name != "" && !guest && (vmErr == nil || (!skipVM && !home.Exists(dir))) {
				return fmt.Errorf("%w: the home's VM runs its stack on a Docker of its own, pair --name with --dangerously-skip-vm", ErrUsage)
			}
			// Turn away a stack's name outside the rules compose takes
			if name != "" && !host.ValidStack(name) {
				return fmt.Errorf("%w: name the stack with lowercase letters, digits, dashes and underscores, led by a letter or digit", ErrUsage)
			}
			// Ask a new home at a terminal how it isolates the cage, in the menu's own dialog, where the flags leave it open
			if !guest && !skipVM && !yes && !home.Exists(dir) && vmErr != nil && isInteractive(cmd.InOrStdin(), cmd.OutOrStdout()) {
				return openMenu(cmd.Context(), nil, []string{"init"})
			}
			// Make the home inside its VM, the default, where this folder lacks a home of its own
			if !guest && !skipVM && !home.Exists(dir) {
				return initVM(cmd, dir)
			}
			secretsFile, err := secrets.Path()
			// Hand back a secrets file whose place stays unknown
			if err != nil {
				return err
			}
			// Turn away a home that would show the cage the host's secrets, CA or tools
			if f, ok := home.Holds(dir, filepath.Dir(secretsFile), paths.Config(), paths.State(), paths.Data()); ok {
				return fmt.Errorf("%s holds %s, which the cage would see, so o3s init needs a folder of its own, as in mkdir ~/o3s && cd ~/o3s", dir, f)
			}
			out := cmd.OutOrStdout()
			fresh := !home.Exists(dir)
			// Write a new home into a folder that lacks one
			if fresh {
				written, err := home.Init(dir)
				// Hand back a folder that fails to become a home
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "Wrote %s\n", written[0])
				fmt.Fprintf(out, "Wrote %s%c (%d files)\n", filepath.Join(dir, ".devcontainer"), filepath.Separator, len(written)-1)
				// Record the choice of a home outside its VM, which every later start reads
				if skipVM {
					// Hand back a choice that stays unrecorded
					if err := recordProcess(dir, skipAppArmor); err != nil {
						return err
					}
				}
			}
			seeded, err := home.Seed(dir)
			// Hand back a home whose missing files stay unwritten
			if err != nil {
				return err
			}
			// Name every file the home lacked
			for _, path := range seeded {
				fmt.Fprintf(out, "Wrote %s\n", path)
			}
			// Hand back a host that fails to prepare
			if err := prepare(cmd, dir, name); err != nil {
				return err
			}
			// Point a new home at what comes next
			if fresh {
				nextSteps(out)
				return nil
			}
			changes, err := home.Refresh(dir)
			// Point a stack that differs from this binary at update
			if err == nil && len(changes) > 0 {
				fmt.Fprintln(out, "The stack differs from this o3s, run o3s update")
			}
			return nil
		},
	}
	c.Flags().BoolVar(&skipVM, "dangerously-skip-vm", false, "run the stack on this machine's kernel, without the home's VM")
	c.Flags().BoolVar(&skipAppArmor, "dangerously-skip-apparmor", false, "run the cage without AppArmor, for a home without its VM on a host that lacks it")
	c.Flags().StringVar(&name, "name", "", "name the home's stack on this machine's Docker, o3s unless another home holds it")
	c.Flags().BoolVarP(&yes, "yes", "y", false, "take the recommended answers, the home's VM among them, without asking")
	c.Flags().BoolVar(&guest, "guest", false, "make the home inside the VM it runs in")
	_ = c.Flags().MarkHidden("guest")
	return c
}

// initVM makes the home inside its VM, step by step, each named as it starts: it checks that this machine runs the VM,
// starts the VM, puts this o3s into it where it runs another, makes the home there, and marks it finished. A step that
// fails names its cause, and running init again goes on where it stopped.
func initVM(cmd *cobra.Command, dir string) error {
	current := version()
	folder, err := release.Folder(current)
	// Hand back a build that lacks release files to install from
	if err != nil {
		return err
	}
	lima, err := vm.Manager()
	// Hand back a host that lacks the VM manager
	if err != nil {
		return err
	}
	// Hand back a machine that lacks what runs the VM, before anything is written or downloads
	if err := lima.Check(); err != nil {
		return err
	}
	name, err := vm.Bind(dir)
	// Hand back a folder that fails to hold its VM's ID
	if err != nil {
		return err
	}
	m, err := managed(dir, name)
	// Hand back a host that lacks the VM manager
	if err != nil {
		return err
	}
	ctx, out, errOut := cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	// Warn that the VM runs slowly while the machine's own acceleration is missing
	if !m.lima.Accelerated() {
		warn(errOut, "this machine offers no KVM, so the home's VM runs slowly")
	}
	fmt.Fprintf(out, "Starting the VM %s, its first start downloads Ubuntu and takes a few minutes\n", name)
	// Hand back a VM that fails to come up, in the manager's words
	if err := m.lima.Start(ctx, name, errOut); err != nil {
		return vmFailure("start the VM "+name, err, vmLogPath(dir))
	}
	// Put this o3s into the VM where it runs another, and a dev build every time
	if !release.IsRelease(current) || !m.lima.Installed(ctx, name, current) {
		fmt.Fprintf(out, "Installing o3s %s in the VM\n", current)
		// Hand back o3s that fails to reach the VM
		if err := installInVM(ctx, m.lima, dir, name, folder, errOut); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "Making the home in the VM")
	// Hand back a home that fails to appear in the VM
	if err := m.lima.Init(ctx, name, cmd.InOrStdin(), out, errOut); err != nil {
		return vmFailure("make the home in the VM "+name, err, vmLogPath(dir))
	}
	// Hand back a home whose finish stays unrecorded
	if err := vm.MarkReady(dir); err != nil {
		return err
	}
	fmt.Fprintf(out, "The home runs in its VM %s, step in with: o3s cage shell --vm\n", name)
	return nil
}

// installInVM checks the release files of a folder on this host and installs o3s from them in a home's VM.
func installInVM(ctx context.Context, lima vm.Lima, dir, name, folder string, out io.Writer) error {
	staging, err := os.MkdirTemp("", "o3s")
	// Hand back a host that lacks room for the release files
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	bundle := filepath.Join(staging, "o3s-release")
	// Hand back a folder for the release files that fails to appear
	if err := os.Mkdir(bundle, 0o755); err != nil { //nolint:gosec // the folder goes into the VM, which reads it as its user
		return err
	}
	// Hand back release files that fail to download or differ from their checksums
	if err := release.Bundle(ctx, folder, bundle); err != nil {
		return err
	}
	// Hand back an install that fails in the VM, in the manager's words
	if err := lima.Install(ctx, name, bundle, out); err != nil {
		return vmFailure("install o3s in the VM "+name, err, vmLogPath(dir))
	}
	return nil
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

// prepare readies the host for a home: the secrets file, the proxy's CA, the cage's confinement and the values compose
// reads, the stack's name among them, the one given or else the one the home holds.
func prepare(cmd *cobra.Command, dir, name string) error {
	out := cmd.OutOrStdout()
	path, err := secrets.Path()
	// Hand back a secrets file whose place stays unknown
	if err != nil {
		return err
	}
	// Hand back a secrets file that stays unwritten
	if _, err := home.SeedSecrets(path); err != nil {
		return err
	}
	caDir := paths.Proxy()
	made, err := host.CA(caDir)
	// Hand back a CA that fails to make
	if err != nil {
		return err
	}
	// Say whether the CA is new
	if made {
		fmt.Fprintf(out, "Made the proxy's CA in %s\n", caDir)
	} else {
		fmt.Fprintf(out, "The proxy's CA is ready in %s\n", caDir)
	}
	// Name a home that runs outside its VM on every start
	if c, err := config.Load(dir); err == nil && c.Isolation == config.Process {
		warn(cmd.ErrOrStderr(), `the home runs without its VM, remove "isolation" from o3s.json to go back to the secure default`)
	}
	cage, err := cageRuntime(cmd, dir)
	// Hand back a cage that would lack the confinement it asks for
	if err != nil {
		return err
	}
	// Load the cage's own profile where the cage runs with it
	if cage.AppArmorProfile == cageProfile {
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
	// Hand back a home's state that stays unwritten
	if err := host.HomeState(dir); err != nil {
		return err
	}
	// Name every other home, since this release runs one home per machine
	for _, other := range host.OtherHomes(dir) {
		warn(cmd.ErrOrStderr(), "%s is already an o3s home, and o3s runs one home per machine for now", other)
	}
	stack, err := stackName(cmd, dir, name)
	// Hand back a stack's name another home holds
	if err != nil {
		return err
	}
	// Hand back values compose reads that stay unwritten
	if err := host.Env(dir, stack, cage); err != nil {
		return err
	}
	// Bring up the host process the cage reaches the internet through, before compose mounts its sockets
	if os.Getenv(hostSetting) != hostSkip {
		info, err := ensureHost(cmd, dir)
		// Hand back a host process that stays silent
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "The host process runs, pid %d\n", info.PID)
	}
	waiting(cmd.ErrOrStderr(), dir)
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
	// Look at every host's secret
	for _, h := range c.Hosts {
		_, set := store.Value(h.Secret)
		// Name a secret once while it waits for its value
		if h.Secret != "" && !set && !named[h.Secret] {
			named[h.Secret] = true
			warn(errOut, "%s waits for its value: echo \"$TOKEN\" | o3s secret add %s", h.Secret, h.Secret)
		}
	}
}

// nextSteps points a new home at the commands that fill it and the one that opens its cage.
func nextSteps(out io.Writer) {
	fmt.Fprintf(out, "\nNext steps:\n")
	w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintf(w, "  o3s firewall add <host> --port 443\tallow a host\n")
	fmt.Fprintf(w, "  echo \"$TOKEN\" | o3s secret add <name>\tstore a secret\n")
	fmt.Fprintln(w, "  o3s cage ide\topen it in the cage")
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

// stackName picks the name of a home's stack: the one given, else the one the home holds, else the default. A name
// another home on this machine holds, or another home's stack on its Docker, is an error that points at the flag that
// picks another.
func stackName(cmd *cobra.Command, dir, name string) (string, error) {
	// Keep the name the home holds where none is given, and the default for a home that holds none
	if name == "" {
		name = cmp.Or(host.Stack(dir), host.DefaultStack)
	}
	// Turn away a name another home on this machine holds, whether its stack has run yet or not
	for _, other := range host.OtherHomes(dir) {
		// Read a home that names no stack as one on the default
		if cmp.Or(host.Stack(other), host.DefaultStack) == name {
			return "", taken(name, other)
		}
	}
	owner, err := host.StackOwner(cmd.Context(), name)
	// Hand back the error that reading the stacks meets
	if err != nil {
		return "", err
	}
	// Turn away a name the stack of a home elsewhere holds on this machine's Docker
	if owner != "" && owner != dir {
		return "", taken(name, owner)
	}
	return name, nil
}

// taken reports a stack's name another home holds, and the flag that picks another.
func taken(name, owner string) error {
	return fmt.Errorf("the stack name %s belongs to the home in %s, give this home a name of its own with o3s init --name NAME", name, owner)
}

// cageProfile is the AppArmor profile the stack ships for the cage.
const cageProfile = "o3s-cage"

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
		return "", fmt.Errorf("the cage's profile %s needs AppArmor, but Docker reports it unavailable, so enable AppArmor on the daemon host or set \"appArmorProfile\": %q in %s", cageProfile, config.Unconfined, config.File)
	}
	return cageProfile, nil
}
