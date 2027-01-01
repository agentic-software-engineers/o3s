package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/ide"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/rebuild"
	"github.com/agentic-software-engineers/o3s/internal/restart"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// newCage builds the commands that show the home's cage, start, stop and remove it, step into it, and collect its logs.
func newCage() *cobra.Command {
	c := group("cage", "Show, start, stop or remove the home's cage, open it in VS Code or a shell, or collect its logs", showCage)
	c.AddCommand(newCageExec(), newCageIDE(), newCageLogs(), newCageRebuild(), newCageRm(), newCageShell(), newCageSSHPair(), newCageSSHProxy(), newCageStart(), newCageStop())
	return c
}

// showCage writes where the home's VM stands where it lives in one, and whether each part of its stack runs otherwise.
func showCage(cmd *cobra.Command) error {
	// Show the VM of a home that lives in one
	if m, inVM, err := homeMachine(); inVM {
		// Hand back a VM out of reach
		if err != nil {
			return err
		}
		return m.show(cmd)
	}
	r, err := cageHome()
	// Hand back a folder that lacks a home
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PART\tSTATE")
	// Write where each part of the stack stands
	for _, p := range homeStack(cmd.Context(), r) {
		fmt.Fprintf(w, "%s\t%s\n", p.name, p.shown())
	}
	return w.Flush()
}

// newCageIDE builds the command that opens the home's workspace in VS Code straight in the cage, over the VM's SSH for
// a home in its VM.
func newCageIDE() *cobra.Command {
	return &cobra.Command{
		Use:   "ide",
		Short: "Open the home's workspace in VS Code inside the cage",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			h, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			// Open the cage of a home in its VM over the VM's SSH
			if h.Driven() {
				return openInVM(cmd, h)
			}
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			env := ide.Detect()
			// Hand back what VS Code needs before it opens the cage
			if err := env.Check(cmd.Context()); err != nil {
				return err
			}
			code, err := exec.LookPath("code")
			// Point at the VS Code CLI the command runs
			if err != nil {
				return errors.New(missingProgram["code"])
			}
			workspace := filepath.Base(home.Workspace(r.Path))
			uri, err := processURI(cmd, env, r, workspace)
			// Hand back a cage VS Code fails to reach
			if err != nil {
				return err
			}
			// Hand back a VS Code that fails to start
			if err := exec.CommandContext(cmd.Context(), code, "--file-uri", uri).Run(); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Opening %s in the cage\n", r.Path)
			return nil
		},
	}
}

// processURI is the address VS Code opens the workspace of a home on this machine at: over the SSH entry o3s writes
// for the home's cage, once the cage is up, from a VS Code on this machine or beside WSL, and in the Dev Containers
// extension from a VS Code Remote-SSH window on this machine.
func processURI(cmd *cobra.Command, env ide.Env, r homes.Record, workspace string) (string, error) {
	// Reach the cage over its own SSH entry from a VS Code on this machine or beside WSL
	if ide.OverSSH(env) {
		// Hand back a cage that fails to come up
		if _, err := raise(cmd, r); err != nil {
			return "", err
		}
		alias, err := writeCageSSH(cmd, env, r)
		return ide.SSHURI(alias, workspace), err
	}
	return ide.URI(r.Path, env.SSHHost(), workspace), nil
}

// openInVM opens the workspace of a home in its running VM in VS Code: over an SSH entry o3s writes for the VM's cage,
// which reaches the cage through o3s at every connection and which the user's own SSH config comes to include, from a
// VS Code on this machine, and attached to the running cage over a Docker context through the VM's entry from a VS
// Code Remote-SSH window on this machine.
func openInVM(cmd *cobra.Command, h homes.Record) error {
	env := ide.Detect()
	route := ide.VMRoute(env)
	// Name what a VS Code that reaches the VM on neither route lacks
	if err := ide.VMCheck(cmd.Context(), env); err != nil {
		return err
	}
	// Point at every program the route runs that PATH lacks
	for _, p := range route.Programs() {
		// Name the program and where it comes from
		if _, err := exec.LookPath(p); err != nil {
			return errors.New(missingProgram[p])
		}
	}
	m, err := managed(h)
	// Hand back a VM out of reach
	if err != nil {
		return err
	}
	state, err := m.state(cmd.Context())
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Point a VM that stays down at what starts it
	if state != vmstate.Running {
		return notRunning(m.name, state)
	}
	// Hand back an SSH entry for the VM that stays unwritten
	if err := m.writeSSH(); err != nil {
		return err
	}
	files, workspace := path.Join(vm.GuestHome, paths.FilesFolder), filepath.Base(home.Workspace(h.Path))
	var uri string
	// Reach the cage over its own SSH entry from a VS Code on this machine or beside WSL
	if route == ide.Direct {
		alias, err := writeCageSSH(cmd, env, h)
		// Hand back a cage that stays out of reach
		if err != nil {
			return err
		}
		uri = ide.SSHURI(alias, workspace)
	}
	// Attach to the running cage through this machine from a Remote-SSH window
	if route == ide.ThroughHost {
		uri, err = attachURI(cmd, m, env.SSHHost(), path.Join(files, ".devcontainer"), workspace)
		// Hand back a cage that stays out of reach
		if err != nil {
			return err
		}
	}
	// Hand back a VS Code that fails to start
	if err := exec.CommandContext(cmd.Context(), "code", "--file-uri", uri).Run(); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Opening the home %s in the cage\n", h.Name)
	return nil
}

// missingProgram names each program a route to a VM's cage runs, and where it comes from.
var missingProgram = map[string]string{
	"code":   "o3s cage ide runs the VS Code CLI code, put it on PATH (VS Code: Shell Command: Install 'code' command in PATH)",
	"docker": "o3s cage ide in a VS Code Remote-SSH window reaches the VM's engine with Docker's CLI docker, install it on this machine, or open the cage with o3s cage shell",
}

// attachURI is the address a VS Code Remote-SSH window on this machine opens the running cage in the machine's VM at,
// over the VM's Docker context, which it makes where it is missing.
func attachURI(cmd *cobra.Command, m machine, sshHost, composeDir, workspace string) (string, error) {
	// Hand back a Docker context that stays unmade
	if err := ide.DockerContext(cmd.Context(), m.name); err != nil {
		return "", err
	}
	container, err := ide.RunningCage(cmd.Context(), m.name, composeDir)
	// Hand back a cage that runs nowhere
	if err != nil {
		return "", err
	}
	return ide.AttachURI(container, m.name, sshHost, workspace), nil
}

// newCageStart builds the command that starts the home's VM where it lives in one, and raises its stack and cage
// otherwise. With --existing it starts only the cage made from the home's stack as it stands, as a start at boot does.
func newCageStart() *cobra.Command {
	var existing bool
	c := &cobra.Command{
		Use:   "start",
		Short: "Start the home's VM, or its stack and cage on this machine",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Start the VM of a home that lives in one
			if m, inVM, err := homeMachine(); inVM {
				// Hand back a VM out of reach
				if err != nil {
					return err
				}
				return m.start(cmd)
			}
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			return startCage(cmd, r, existing)
		},
	}
	c.Flags().BoolVar(&existing, "existing", false, "start the cage made from the home's stack as it stands, and name the build where none stands")
	_ = c.Flags().MarkHidden("existing")
	return c
}

// startCage raises the stack and the cage of a home on this machine, and leaves a cage that runs as it is. Kept to the
// existing cage, it starts only the cage made from the home's stack as it stands, naming the build or the rebuild that
// stays the user's otherwise.
func startCage(cmd *cobra.Command, r homes.Record, existing bool) error {
	s := homeStack(cmd.Context(), r)
	// Leave a cage that runs as it is
	if s.caged() {
		fmt.Fprintln(cmd.OutOrStdout(), "The cage runs already")
		return nil
	}
	var args []string
	// Keep to the cage made from the home's stack as it stands, where the start asks for it
	if existing {
		// Hand back the build or the rebuild the start leaves to the user
		if err := madeFromStack(cmd, r); err != nil {
			return err
		}
		args = []string{"--expect-existing-container"}
	}
	// Stop a cage Sysbox restarted under, so the start raises it with Sysbox's state anew
	if reason := s.ended(); reason == sysboxRestarted {
		// Hand back a cage that keeps running
		if err := stopRestartedCage(cmd, r); err != nil {
			return err
		}
	} else if reason != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "The cage ended %s, starting it again\n", reason)
	}
	// Hand back a cage that fails to come up
	if _, err := raise(cmd, r, args...); err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), "The cage runs")
	return nil
}

// stopRestartedCage stops the cage containers of a home Sysbox restarted under, and names the drop-in that keeps
// Sysbox running through the host's updates.
func stopRestartedCage(cmd *cobra.Command, r homes.Record) error {
	out := cmd.OutOrStdout()
	fmt.Fprintln(out, "Sysbox restarted under the running cage, starting it again")
	fmt.Fprintf(out, "To keep Sysbox running through the host's updates, add /%s with:\n%s",
		host.NeedrestartDropInPath, host.NeedrestartDropIn)
	ids, err := restart.Containers(cmd.Context(), r.Path, "cage")
	// Hand back cage containers that stay unlisted
	if err != nil {
		return err
	}
	// Stop every running cage container
	for _, id := range ids {
		// Hand back a container that keeps running
		if err := restart.StopContainer(cmd.Context(), id); err != nil {
			return err
		}
	}
	return nil
}

// madeFromStack reports a home whose cage the home's stack as it stands made, and names the build of a home that holds
// no cage and the rebuild of a cage an earlier stack made.
func madeFromStack(cmd *cobra.Command, r homes.Record) error {
	containers, err := restart.Labeled(cmd.Context(), r.Path, "cage", home.StackLabel)
	// Hand back a cage the engine fails to describe
	if err != nil {
		return err
	}
	// Name the build of a home that holds no cage
	if len(containers) == 0 {
		return fmt.Errorf("the home holds no cage yet, build it with %s", homeCommand(r, "cage start"))
	}
	digest := host.Digest(r.Path)
	// Take a cage the stack as it stands made
	for _, c := range containers {
		// Report the cage that matches the stack
		if c.Label == digest {
			return nil
		}
	}
	return fmt.Errorf("the cage comes from an earlier stack, rebuild the cage to apply it with %s", rebuildCommand(r))
}

// newCageStop builds the command that stops the home's VM where it lives in one, and its stack and cage otherwise.
func newCageStop() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the home's VM, or its stack and cage on this machine",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Stop the VM of a home that lives in one
			if m, inVM, err := homeMachine(); inVM {
				// Hand back a VM out of reach
				if err != nil {
					return err
				}
				return m.stop(cmd)
			}
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			// Leave a stopped stack as it is
			if !homeStack(cmd.Context(), r).up() {
				fmt.Fprintln(cmd.OutOrStdout(), "The cage is stopped already")
				return nil
			}
			n, err := restart.Stop(cmd.Context(), r.Path)
			// Hand back a stack that keeps running
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Stopped %s\n", words.Count(n, "container", "containers"))
			return nil
		},
	}
}

// newCageRm builds the command that removes the home's VM with its disk, or its stack's containers, once the user agrees.
func newCageRm() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm",
		Short: "Remove the home's VM with its disk, or its stack's containers on this machine",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, inVM, err := homeMachine()
			// Hand back a VM out of reach
			if inVM && err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			// Name what goes with the VM, or with the stack on this machine
			if inVM {
				say(out, fmt.Sprintf("  - the VM %s and its disks, with the projects inside", m.name))
				say(out, fmt.Sprintf("  - the home's files in %s", m.r.Path))
				keys, err := agekey.Names(agekey.Dir(m.r.Name))
				// Hand back age keys that fail to read
				if err != nil {
					return err
				}
				// Name every age key that goes with the home's files, and what it leaves closed
				for _, k := range keys {
					say(out, fmt.Sprintf("  - the age key %s, and files encrypted to it can no longer be opened", k))
				}
			} else {
				// Hand back a folder that lacks a home
				if _, err := cageHome(); err != nil {
					return err
				}
				say(out, "  - the stack's containers, with the cage's SSH host key")
				say(out, "  = the home's files and the projects volume stay")
			}
			ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "remove")
			// Hand back an answer that fails to arrive
			if err != nil {
				return err
			}
			// Leave the cage as it was when the user declines
			if !ok {
				fmt.Fprintln(out, "Left the cage as it was")
				return nil
			}
			// Stop the host service of a home that lives in a VM, which serves sockets in the VM's folder, then delete the
			// VM and forget the home that goes with it
			if inVM {
				// Hand back a host service that stays
				if err := removeHostService(cmd, m.r); err != nil {
					return err
				}
				// Hand back a VM that stays
				if err := m.remove(cmd); err != nil {
					return err
				}
				return homes.Remove(m.r.Name)
			}
			dir, err := workingHome()
			// Hand back a working folder that stays unknown
			if err != nil {
				return err
			}
			n, err := restart.Remove(cmd.Context(), dir)
			// Hand back containers that stay
			if err != nil {
				return err
			}
			r, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			// Hand back a cage's SSH entry that outlives the cage's host key
			if err := removeCageSSH(cmd, r); err != nil {
				return err
			}
			fmt.Fprintf(out, "Removed %s\n", words.Count(n, "container", "containers"))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "remove without asking")
	return cmd
}

// newCageShell builds the command that raises the home's cage and opens a shell inside it, through the VM's own o3s for a
// home in its VM, or opens a shell or runs a command in the home's VM.
func newCageShell() *cobra.Command {
	var inVM bool
	cmd := &cobra.Command{
		Use:   "shell [--vm [command] [args...]]",
		Short: "Open a shell inside the home's cage, or with --vm a shell or a command in the home's VM itself",
		Args:  usage(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Open a shell or run a command in the home's VM
			if inVM {
				r, err := currentHome()
				// Hand back a home that stays unknown
				if err != nil {
					return err
				}
				// Point a home on this machine at the shell of its cage
				if !r.Driven() {
					return fmt.Errorf("the home %s runs on this machine without a VM, open its cage with o3s cage shell", r.Name)
				}
				m, err := managed(r)
				// Hand back a VM out of reach
				if err != nil {
					return err
				}
				return m.shell(cmd, args...)
			}
			// Turn away a command, which runs in the VM alone
			if len(args) > 0 {
				return fmt.Errorf("%w: a command runs in the home's VM, as in o3s cage shell --vm -- %s", ErrUsage, strings.Join(args, " "))
			}
			h, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			// Open the cage of a home in its VM through the o3s the VM runs, which holds the cage's files
			if h.Driven() {
				m, err := managed(h)
				// Hand back a VM out of reach
				if err != nil {
					return err
				}
				return m.shell(cmd, m.guest("cage", "shell")...)
			}
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			c, err := raise(cmd, r)
			// Hand back a cage that fails to come up
			if err != nil {
				return err
			}
			return replaceProcess(c.cli, c.exec("bash"))
		},
	}
	cmd.Flags().BoolVar(&inVM, "vm", false, "open the shell in the home's VM, or run the command that follows there")
	return cmd
}

// cageHome finds the home a cage command works on, and turns away one whose files this machine lacks.
func cageHome() (homes.Record, error) {
	dir, err := workingHome()
	// Hand back a home whose files this machine lacks
	if err != nil {
		return homes.Record{}, err
	}
	r, err := currentHome()
	// Hand back a home that stays unknown
	if err != nil {
		return homes.Record{}, err
	}
	_, err = config.Load(dir)
	return r, err
}

// cage is a raised cage: the devcontainer CLI that raised it, its home, and the container up reported.
type cage struct {
	cli, dir, id string
}

// raised is the result devcontainer up prints on stdout.
type raised struct {
	ContainerID string `json:"containerId"`
}

// raise brings the home's cage up with the devcontainer CLI, with the arguments given, its log on stderr and in the
// home's cage log, and hands back the container it reports, so every later command reaches that same container,
// however the cage first came up.
func raise(cmd *cobra.Command, h homes.Record, args ...string) (cage, error) {
	dir := h.Path
	cli, ok := rebuild.CLI()
	// Point at the installer where the devcontainer CLI is missing
	if !ok {
		return cage{}, fmt.Errorf("%s runs the devcontainer CLI, which install.sh installs unless run with --no-devcontainer", cmd.CommandPath())
	}
	var progress bytes.Buffer
	logPath := cageLogPath(h.Name)
	log, err := os.Create(logPath)
	// Keep the progress in memory alone where the log fails to open
	if err != nil {
		log, logPath = nil, ""
	}
	out, err := rebuild.Up(cmd.Context(), cli, dir, io.MultiWriter(cmd.ErrOrStderr(), &progress, orDiscard(log)), args...)
	// Close the log once the build ends
	if log != nil {
		_ = log.Close()
	}
	// Hand back a cage that fails to come up, named by its step and its cause
	if err != nil {
		return cage{}, buildFailure(progress.String()+string(out), logPath, err)
	}
	var r raised
	// Hand back a result that lacks a container
	if err := json.Unmarshal(out, &r); err != nil || r.ContainerID == "" {
		return cage{}, fmt.Errorf("raise the cage: devcontainer up named no container in %q", out)
	}
	return cage{cli: cli, dir: dir, id: r.ContainerID}, nil
}

// cageLogPath is where the devcontainer CLI's log of the cage's last start goes, in the folder o3s keeps for the home.
func cageLogPath(home string) string {
	return filepath.Join(paths.Home(home), "cage.log")
}

// orDiscard hands back a file to write to, or a writer that drops everything where the file is missing.
func orDiscard(f *os.File) io.Writer {
	// Drop everything where the file is missing
	if f == nil {
		return io.Discard
	}
	return f
}

// exec is the devcontainer CLI's command line that runs a command in the cage.
func (c cage) exec(args ...string) []string {
	return append([]string{c.cli, "exec", "--workspace-folder", c.dir, "--container-id", c.id}, args...)
}

// run runs a command inside the cage, its stderr on stderr, and hands back its stdout and exit code.
func (c cage) run(cmd *cobra.Command, args ...string) (string, int, error) {
	return c.pipe(cmd, nil, args...)
}

// pipe runs a command inside the cage with its stdin from a reader, its stderr on stderr, and hands back its stdout and
// exit code.
func (c cage) pipe(cmd *cobra.Command, stdin io.Reader, args ...string) (string, int, error) {
	return c.runWith(cmd, stdin, cmd.ErrOrStderr(), args...)
}

// told runs a command inside the cage, its stderr on stderr, and hands back its stdout, what it told on stderr and its
// exit code.
func (c cage) told(cmd *cobra.Command, args ...string) (string, string, int, error) {
	var errOut bytes.Buffer
	out, code, err := c.runWith(cmd, nil, io.MultiWriter(cmd.ErrOrStderr(), &errOut), args...)
	return out, errOut.String(), code, err
}

// runWith runs a command inside the cage with its stdin from a reader and its stderr on the writer, and hands back its
// stdout and exit code.
func (c cage) runWith(cmd *cobra.Command, stdin io.Reader, errOut io.Writer, args ...string) (string, int, error) {
	line := c.exec(args...)
	run := exec.CommandContext(cmd.Context(), line[0], line[1:]...) //nolint:gosec // o3s runs the devcontainer CLI it found, with the commands it builds itself
	var out bytes.Buffer
	run.Stdin, run.Stdout, run.Stderr = stdin, &out, errOut
	err := run.Run()
	// Hand back the exit code of a command that ran and failed
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.String(), exit.ExitCode(), nil
	}
	return out.String(), 0, err
}
