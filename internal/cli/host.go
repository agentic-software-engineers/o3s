package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/rotate"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// Limits the CLI keeps a host process running with.
const (
	// hostLogLimit is the size at which the process's log moves aside.
	hostLogLimit = 10 << 20
	// hostReady is how long a new process may take to answer.
	hostReady = 10 * time.Second
	// hostGone is how long a process asked to stop may take to go.
	hostGone = 5 * time.Second
	// hostAttempts is how often the CLI starts a process before it gives up.
	hostAttempts = 3
)

// The setting that leaves the host process to the caller, for runs that bring their own.
const (
	hostSetting = "O3S_HOST"
	hostSkip    = "skip"
)

// errNoDriver marks a home whose VM runs on an engine this system lacks the driver of.
var errNoDriver = errors.New("this system lacks its driver")

// placeOf settles where the host process of a home keeps its files: beside the VM's vsock for a home whose VM a driver
// runs, and beside the cage's sockets on this machine otherwise.
func placeOf(r homes.Record) (hostd.Place, error) {
	// Serve a home whose VM a driver runs over the VM's vsock
	if r.Driven() {
		return vmPlace(r)
	}
	return hostd.PlaceOf(r.Name, r.Path)
}

// hostCarried are the variables the host process reads, which place the home's files and the CAs it trusts, and which
// the home's service carries, since the service manager starts it with an environment of its own.
var hostCarried = []string{"O3S_SECRETS_DIR", "SSL_CERT_DIR", "SSL_CERT_FILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "XDG_STATE_HOME"}

// homeOOM is the watch of a home's out-of-memory kills: the guest's watch followed through the VM's shell for a home
// whose VM a driver runs, and the cgroups of the system the host process runs in otherwise.
func homeOOM(r homes.Record) func(context.Context, func(oom.Kill)) error {
	// Follow the guest's watch for a home whose VM a driver runs
	if r.Driven() {
		return vmOOM(r)
	}
	return oomWatch(r.Path)
}

// newHost builds the commands that run the home's host process, install it as a service, start, stop and show it,
// remove its service, stream the out-of-memory kills of the system it runs in, and ready a host job in a home's VM.
func newHost() *cobra.Command {
	c := &cobra.Command{
		Use:    "host",
		Short:  "Run the home's host process, which serves its cage's connections",
		Hidden: true,
		Args:   usage(cobra.NoArgs),
	}
	c.AddCommand(newHostCapture(), newHostClock(), newHostForward(), newHostInstall(), newHostJob(), newHostServe(), newHostStart(), newHostStatus(), newHostStop(), newHostUninstall(), newHostWatch())
	return c
}

// newHostServe builds the command that is the host process itself, for the home --home names.
func newHostServe() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Serve a home's cage until a signal or a shutdown arrives",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			p, err := placeOf(r)
			// Hand back a place that fails to settle
			if err != nil {
				return err
			}
			w, err := rotate.Open(p.Log(), hostLogLimit)
			// Hand back a log that fails to open
			if err != nil {
				return err
			}
			defer w.Close()
			audit := rotate.Deferred(p.Audit(), hostLogLimit)
			defer audit.Close()
			jobs, err := jobsOn(r)
			// Hand back an engine whose driver this system lacks
			if err != nil {
				return err
			}
			o := hostd.ServeOptions{Version: release.Running(), Log: slog.New(slog.NewJSONHandler(w, nil)), Audit: audit, OOM: homeOOM(r), Boot: hostd.BootID(), Jobs: jobs}
			// Bring a home recorded for boot up on the process's first start since the machine booted
			if r.Boot {
				o.Start = bootStart(r)
			}
			// Fill the VM of a home whose VM a driver runs from the home's files, on every change
			if r.Driven() {
				o.Push, err = pushInto(r)
				// Hand back an engine whose driver this system lacks
				if err != nil {
					return err
				}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return hostd.Serve(ctx, p, o)
		},
	}
}

// newHostInstall builds the command that installs the home's host process as a service of the user's own, which the
// system starts at login and again after a failure.
func newHostInstall() *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Install the home's host process as a service of the user's own",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			m, err := hostService(r)
			// Hand back a service that stays unknown
			if err != nil {
				return err
			}
			// Hand back a service that fails to install
			if err := m.Install(cmd.Context()); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "host service installed")
			return nil
		},
	}
}

// newHostUninstall builds the command that stops the home's service and removes it from the user's service manager.
func newHostUninstall() *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Stop the home's host service and remove it",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			// Hand back a service the manager keeps
			if err := removeHostService(cmd, r); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "host service removed")
			return nil
		},
	}
}

// hostService is the home's host process as the user's service manager runs it, from this binary.
func hostService(r homes.Record) (supervise.Manager, error) {
	exe, err := executable()
	// Hand back a binary whose path stays unknown
	if err != nil {
		return nil, err
	}
	output := hostd.Place{State: paths.Home(r.Name)}.Crash()
	return supervise.New(supervise.Service{Name: r.Name, Binary: exe, Env: hostEnv(), Output: output})
}

// hostEnv is every variable the home's service carries that holds a value, as KEY=VALUE.
func hostEnv() []string {
	var env []string
	// Carry every variable the host process reads
	for _, name := range hostCarried {
		// Carry the variable where it holds a value
		if value := os.Getenv(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// removeHostService stops the home's host service and removes it from the user's service manager, where the system
// keeps one.
func removeHostService(cmd *cobra.Command, r homes.Record) error {
	m, err := hostService(r)
	// Take a system outside the ones o3s supervises on as holding nothing to remove
	if errors.Is(err, supervise.ErrUnsupported) {
		return nil
	}
	// Hand back a service that stays unknown
	if err != nil {
		return err
	}
	return m.Uninstall(cmd.Context())
}

// newHostStart builds the command that keeps the home's host process running at this version.
func newHostStart() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Start the home's host process, or keep the one that runs",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			info, err := ensureHost(cmd, r)
			// Hand back a process that stays silent
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "host process running, pid %d\n", info.PID)
			return nil
		},
	}
}

// ensureHost keeps the home's host process running at this version under the user's service manager, its service
// installed or brought up to date first, and tells it of the shell's agent, which the manager leaves out of its start.
func ensureHost(cmd *cobra.Command, r homes.Record) (hostd.Info, error) {
	p, err := placeOf(r)
	// Hand back a home whose place fails to settle
	if err != nil {
		return hostd.Info{}, err
	}
	m, err := hostService(r)
	// Hand back a service that stays unknown
	if err != nil {
		return hostd.Info{}, err
	}
	// Hand back a service that fails to install
	if err := m.Install(cmd.Context()); err != nil {
		return hostd.Info{}, err
	}
	info, err := hostd.Ensure(cmd.Context(), p, hostd.EnsureOptions{
		Version:    release.Running(),
		Supervisor: m,
		Ready:      hostReady,
		Gone:       hostGone,
		Attempts:   hostAttempts,
	})
	// Tell a host process that runs of the shell's agent
	if err == nil {
		reportAgentTo(cmd.Context(), r)
	}
	return info, err
}

// newHostStop builds the command that stops the home's host process.
func newHostStop() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the home's host process",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			// Hand back a process that fails to stop
			if err := hostd.Stop(cmd.Context(), hostd.Locate(r.Name, r.Path), hostGone); err != nil {
				return fmt.Errorf("host process: %w", err)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "host process stopped")
			return nil
		},
	}
}

// newHostStatus builds the command that shows whether the home's host process runs.
func newHostStatus() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show whether the home's host process runs, with its pid and version",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			control, err := hostControl()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			info, err := hostd.GetInfo(cmd.Context(), control)
			// Report a process that stays silent
			if err != nil {
				return fmt.Errorf("host process out of reach: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "host process running, pid %d, version %s\n", info.PID, info.Version)
			return nil
		},
	}
}

// hostControl works out the control socket of the host process of the home the command runs in, by reading alone.
func hostControl() (string, error) {
	r, err := cageHome()
	// Hand back a folder that lacks a home
	if err != nil {
		return "", err
	}
	return hostd.Locate(r.Name, r.Path).Control(), nil
}
