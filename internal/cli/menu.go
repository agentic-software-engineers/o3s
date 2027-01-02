package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/ide"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/size"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
	"github.com/agentic-software-engineers/o3s/internal/tui"
	"github.com/agentic-software-engineers/o3s/internal/update"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
	"github.com/agentic-software-engineers/o3s/internal/words"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// runMenu shows the menu in its own screen, running each dialog's commands as this binary, until the user leaves.
func runMenu(ctx context.Context, s Streams) int {
	// Report a menu that fails to run
	if err := openMenu(ctx, menuAt(), nil); err != nil {
		say(s.Err, fmt.Sprintf("error: %v", err))
		return 1
	}
	return 0
}

// openMenu shows the menu in its own screen, opened at the view of the group a command path names, or at the view a
// binary that replaced itself was at with the home view behind it, until the user leaves.
func openMenu(ctx context.Context, resume, path []string) error {
	self, err := executable()
	// Hand back a binary that fails to find itself
	if err != nil {
		return err
	}
	cats, rel := newCatalogs(ctx), newReleases(ctx, newerCLI)
	defer cats.end()
	defer rel.end()
	reopen, err := tui.Run(ctx, tui.Config{
		Home:    func(ctx context.Context) menu.Home { return menuHome(ctx, cats, rel) },
		Start:   menu.Open(path...),
		Resume:  menu.Open(resume...),
		Pick:    func(name string) { homeName = name },
		Version: release.Running(),
		Runner: tui.Process{Command: func(args []string) *exec.Cmd {
			return exec.CommandContext(ctx, self, onTheHome(args)...) //nolint:gosec // the menu runs its own binary with the arguments its dialogs plan
		}},
	})
	// End where the user left the menu
	if err != nil || reopen == nil {
		return err
	}
	// Hand back a place the new binary fails to learn
	if err := os.Setenv(menuAtEnv, strings.Join(reopen, " ")); err != nil {
		return err
	}
	return restartAs(self, append([]string{self}, onTheHome(nil)...))
}

// Page is what a page that embeds the menu hands it: the screen to open at, what hears of every command the menu ran,
// what tells it the home changed beside it, and the program it runs on.
type Page struct {
	// At names the screen of docs/menu.json the menu opens at, with the home view behind it, and the home view where
	// it is empty.
	At string
	// Ran hears of every command the menu ran, once it ends.
	Ran func()
	// Reread tells the menu the home changed beside it, such as through the page's editor.
	Reread <-chan struct{}
	// Options set up the program, such as the input, the output and the size of the page's terminal.
	Options []tea.ProgramOption
	// Exec hands the terminal to a command, the program's own way where it is left empty.
	Exec func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd
}

// Menu shows the menu on the page's program, running each dialog's commands inside this process, until the user
// leaves.
func Menu(ctx context.Context, p Page) error {
	cats, rel := newCatalogs(ctx), newReleases(ctx, newerCLI)
	defer cats.end()
	defer rel.end()
	var resume menu.Answers
	// Follow the map's path to the screen the page names
	if p.At != "" {
		var err error
		resume, err = screenAt(menuHome(ctx, cats, rel), p.At)
		// Hand back a screen the path fails to reach
		if err != nil {
			return err
		}
	}
	runner := InProcess(ctx)
	runner.Exec = p.Exec
	run := runner.Run
	runner.Run = func(args []string, in io.Reader, out, errOut io.Writer) (string, error) {
		reason, err := run(args, in, out, errOut)
		// Tell the page of the command that ran
		if p.Ran != nil {
			p.Ran()
		}
		return reason, err
	}
	_, err := tui.Run(ctx, tui.Config{
		Home:    func(ctx context.Context) menu.Home { return menuHome(ctx, cats, rel) },
		Resume:  resume,
		Reread:  p.Reread,
		Runner:  runner,
		Options: p.Options,
		Version: release.Running(),
	})
	return err
}

// onTheHome runs a command on the home --home names, which the working folder leaves open.
func onTheHome(args []string) []string {
	// Name the home where --home names one
	if homeName != "" {
		return append([]string{"--home", homeName}, args...)
	}
	return args
}

// menuAtEnv names the group whose view a new binary's menu opens at, which the old one leaves for it when it replaced
// itself.
const menuAtEnv = "O3S_MENU_AT"

// menuAt takes the group whose view the menu opens at from an old binary that replaced itself, so it serves one
// menu alone.
func menuAt() []string {
	at := os.Getenv(menuAtEnv)
	_ = os.Unsetenv(menuAtEnv)
	return strings.Fields(at)
}

// menuLookup answers the menu's questions to the stores, reading each store once.
type menuLookup struct {
	// ctx is the run's context, which the menu's questions ask the stores within.
	ctx context.Context
	r   *registry.Resolver
	// cats reads the stores' catalogs in the background for the run.
	cats *catalogs
	// rel checks for a newer cli in the background for the run, and none where it is nil.
	rel *releases
}

// Catalog lists the features a store offers, with how it names them and what they do.
func (l menuLookup) Catalog(store string) ([]menu.Offer, error) {
	return l.cats.wait(store)
}

// Peek lists the features a store offers where its catalog is read already, and reports whether it is.
func (l menuLookup) Peek(store string) ([]menu.Offer, bool, error) {
	return l.cats.peek(store)
}

// Release names the cli's newer version where the run's check for it is over, and reports whether it is.
func (l menuLookup) Release() (menu.Update, bool) {
	// Name no newer version where the run checks for none
	if l.rel == nil {
		return menu.Update{}, true
	}
	return l.rel.peek()
}

// newerCLI is the update to the newer release of the binary's channel, and an empty one for a current binary.
func newerCLI(ctx context.Context) menu.Update {
	target, current, ok := newerRelease(ctx)
	// Name no update for a current binary
	if !ok {
		return menu.Update{}
	}
	return menu.Update{Target: menu.CLI, Name: menu.CLI, Change: current + " -> " + target}
}

// Updates lists every part with a newer version, as update would bring it: the cli, the image and each feature.
func (l menuLookup) Updates() ([]menu.Update, error) {
	var out []menu.Update
	// Name the newer release of the binary's channel
	if u := newerCLI(l.ctx); u.Change != "" {
		out = append(out, u)
	}
	r, err := currentHome()
	// Hand back a working folder that stays unknown
	if err != nil {
		return nil, err
	}
	plan, err := update.Check(l.ctx, r.Path, r.InVM())
	// Hand back a home that fails to compare
	if err != nil {
		return nil, err
	}
	_, swap, err := newVMImage(l.ctx, io.Discard, targets{image: true})
	// Hand back a VM whose image stays unknown
	if err != nil {
		return nil, err
	}
	// Name the stack's files and images that change, and the VM's new image
	if len(plan.Files) > 0 || len(plan.Images) > 0 || swap {
		change := words.Count(len(plan.Files), "file", "files") + ", " + words.Count(len(plan.Images), "image", "images")
		// Name the VM's new image beside them
		if swap {
			change += ", new VM image"
		}
		out = append(out, menu.Update{Target: menu.Image, Name: menu.Image, Change: change})
	}
	// Name every feature that moves
	for _, fc := range plan.Features {
		change := fc.OldTag + " -> " + fc.NewTag
		// Name a feature whose hosts or env change on the same tag
		if fc.OldTag == fc.NewTag {
			change = "hosts and env"
		}
		out = append(out, menu.Update{Target: fc.Package, Name: path.Base(fc.Package), Change: change})
	}
	return out, nil
}

// Add shows what adding a feature brings, as feature add prints it.
func (l menuLookup) Add(id string) (menu.Preview, error) {
	ref, err := registry.ParseRef(id)
	// Hand back an id that names an unknown feature
	if err != nil {
		return menu.Preview{}, err
	}
	s, err := l.r.Resolve(l.ctx, ref)
	// Hand back a feature its store fails to offer
	if err != nil {
		return menu.Preview{}, err
	}
	_, store, err := loadSecrets()
	// Hand back a secrets file that fails to load
	if err != nil {
		return menu.Preview{}, err
	}
	_, waiting := addLines(s, store)
	pv := menu.Preview{Waiting: waiting, Options: userOptions(s.Offered)}
	// Name every host the feature opens with its ports
	for _, h := range s.Hosts {
		pv.Hosts = append(pv.Hosts, h.Name+":"+config.JoinPorts(registry.PortsOf(h)))
	}
	// Name every variable the feature sets
	for _, e := range s.Env {
		pv.Env = append(pv.Env, e.Name+"="+e.Value)
	}
	return pv, nil
}

// userOptions are the options a feature offers that are the user's to set, the folder o3s gives the feature left out.
func userOptions(offered []registry.Option) []menu.FeatureOption {
	var out []menu.FeatureOption
	// Take every option the user may set
	for _, o := range offered {
		// Take an option that is the user's to set
		if o.Name != registry.StateDir {
			out = append(out, menu.FeatureOption{Name: o.Name, Type: o.Type, Default: o.Default, Enum: o.Enum, Proposals: o.Proposals, Description: o.Description})
		}
	}
	return out
}

// Remove shows what leaves with a feature, as feature rm prints it.
func (l menuLookup) Remove(pkg string) (menu.Preview, error) {
	ref, err := registry.ParseRef(pkg)
	// Hand back an id that names an unknown feature
	if err != nil {
		return menu.Preview{}, err
	}
	s, err := l.r.Resolve(l.ctx, ref)
	// Hand back a feature whose env stays unknown
	if err != nil {
		return menu.Preview{}, err
	}
	_, c, dc, err := loadHome()
	// Hand back a home that fails to load
	if err != nil {
		return menu.Preview{}, err
	}
	r := removal(c, dc, s)
	pv := menu.Preview{Hosts: r.hosts}
	// Name every variable the removal drops
	for _, e := range r.env {
		pv.Env = append(pv.Env, e.Name+"="+e.Value)
	}
	return pv, nil
}

// MenuHome reads what the menu offers from the home in the working folder, the way the menu reads it, for the tests
// that walk the menu of a real home.
func MenuHome(ctx context.Context) menu.Home {
	return menuHome(ctx, newCatalogs(ctx), nil)
}

// menuHome reads what the menu offers from the home a command works on, and as much as there is before one stands.
func menuHome(ctx context.Context, cats *catalogs, rel *releases) menu.Home {
	lookup := menuLookup{ctx: ctx, r: &registry.Resolver{}, cats: cats, rel: rel}
	now := time.Now()
	r, err := currentHome()
	// Offer a new home where none stands, made by this system's own driver, and the homes to pick from among several
	if err != nil {
		h := freshHome(ctx, lookup, now)
		h.Pick = errors.Is(err, errSeveralHomes)
		return h
	}
	h := menu.Home{Name: r.Name, Lookup: lookup, Now: now, OnMachine: leftToMachine(r.Engine) != nil, Boots: bootsHomes() && !r.Guest, AtBoot: r.Boot}
	// Show the folder of a home the user's own folder holds, and keep the one o3s keeps a VM home's files in out of view
	if !r.Driven() {
		h.Dir = r.Path
	}
	c, err := config.Load(r.Path)
	// Take the home's hosts, sign-ins and stores where it holds settings
	if err == nil {
		h.Exists, h.Hosts, h.Jobs, h.Keys, h.SignIns = true, c.Hosts, c.Jobs, homeKeys(ctx, c), signIns(c, r.Name, now)
		h.Size = homeSize(r, c, h.OnMachine)
		// Offer every store by its id
		for _, s := range c.Stores {
			h.Stores = append(h.Stores, s.ID)
		}
		cats.fetch(h.Stores)
	}
	dc, err := devcontainer.Load(r.Path)
	// Offer every feature the home installs from a store, in the order the cage installs them
	if err == nil {
		h.Installed = installed(dc)
	}
	// Show where the VM of a home in one stands, in place of the stack it runs inside, and neither for a home whose VM
	// and stack a machine home runs
	switch {
	case h.OnMachine:
	case r.Driven():
		h.VM, h.Stack = vmFacts(ctx, r)
	default:
		h.Stack = stackFacts(ctx, r, h.Exists)
	}
	ws, err := workspace.Load(home.Workspace(r.Path))
	// Offer every project the workspace lists
	if err == nil {
		// Offer each project in the short form rm takes
		for _, p := range projects(ws) {
			h.Projects = append(h.Projects, p.Short())
		}
	}
	h.Secrets = menuSecrets(h.Hosts, c)
	h.Approvals = approvalQueue(ctx, r, h.OnMachine)
	h.Access, h.AccessErr = liveAccess(ctx, r, h.OnMachine)
	h.Blocked = blockedNames(r, h.OnMachine, now)
	return h
}

// blockedNames are the names a home's firewall refused, the most recent first, and none where its host process runs on
// the machine or its record stays unread.
func blockedNames(r homes.Record, onMachine bool, now time.Time) []blocked.Name {
	// Leave the record to the machine whose host process keeps it
	if onMachine {
		return nil
	}
	names, _ := blocked.Read(hostd.Locate(r.Name, r.Path).Blocked(), now)
	return names
}

// approvalQueue is the approval queue of a home's host process, and empty where the process runs elsewhere or stays silent.
func approvalQueue(ctx context.Context, r homes.Record, onMachine bool) []approval.Entry {
	// Leave the queue to the machine whose host process holds it
	if onMachine {
		return nil
	}
	entries, _ := hostd.Approvals(ctx, hostd.Locate(r.Name, r.Path).Control())
	return entries
}

// liveAccess is what a home's host process lets the cage do at the moment of the read, or why the read failed, and
// empty where the process runs elsewhere.
func liveAccess(ctx context.Context, r homes.Record, onMachine bool) (access.Access, error) {
	// Leave the access to the machine whose host process holds it
	if onMachine {
		return access.Access{}, nil
	}
	return hostd.GetAccess(ctx, hostd.Locate(r.Name, r.Path).Control())
}

// freshHome is the home the menu offers to make where none stands: named as --home names it, else as the working folder
// is, else as the default, beside the folder it runs in, with what this machine has to run it in its VM or on its
// own kernel, to start it at boot, and to open its VM's cage in VS Code.
func freshHome(ctx context.Context, lookup menu.Lookup, now time.Time) menu.Home {
	dir, _ := os.Getwd()
	native := vm.Native{}
	h := menu.Home{
		Name: cmp.Or(homeName, homes.NameFrom(filepath.Base(dir)), homes.Default), Dir: dir, Lookup: lookup, Now: now,
		OnMachine: leftToMachine(native.Engine()) != nil, ProcessNeeds: host.AwayNeeds(),
		VMNeeds: host.VMNeeds(ctx, native.Needs()), IDE: ide.Opens(ide.Detect()),
	}
	// Read what this machine's Docker has where the stack may run on it
	if !h.OnMachine {
		h.ProcessNeeds = host.ProcessNeeds(ctx)
	}
	h.Boots = bootsHomes()
	// Keep every home this machine keeps apart from the new one's name
	for _, r := range homes.List() {
		h.Homes = append(h.Homes, r.Name)
	}
	return h
}

// bootsHomes reports whether this machine starts homes at boot, before anyone logs in.
func bootsHomes() bool {
	_, err := supervise.NewLinger()
	return err == nil
}

// vmFacts reads where the VM of a home in one stands, absent where its driver stays silent, with the fact that names it
// and, where a new image waits for the VM's next start, the fact that names the day it was staged and the urgent fix it
// brings.
func vmFacts(ctx context.Context, r homes.Record) (vmstate.State, []menu.Fact) {
	state := vmstate.Absent
	var waits vm.Waiting
	// Read the VM's state and its waiting image where its driver answers
	if m, err := managed(r); err == nil {
		// Take the state the driver names
		if s, err := m.state(ctx); err == nil {
			state = s
		}
		waits, _ = m.d.Waiting(ctx, m.name)
	}
	facts := []menu.Fact{{Label: "VM", State: state.Word()}}
	// Name the new image that waits for the VM's next start
	if !waits.Since.IsZero() {
		image := menu.Fact{Label: "VM image", Value: "new" + since(waits), State: status.Waiting}
		// Name the urgent fix the image brings
		if waits.Urgent != "" {
			image.Value, image.State = image.Value+", fixes "+waits.Urgent, status.Urgent
		}
		facts = append(facts, image)
	}
	return state, facts
}

// homeSize names the processors and memory the cage runs within: in a VM home each part the home sets for the cage or
// else the VM's at the size it settles to on this machine, and elsewhere the cage's own. It stays empty for a home a
// machine home runs and for settings that fail to read.
func homeSize(r homes.Record, c config.Config, onMachine bool) string {
	cage, err := c.CageSettings()
	// Leave out a size a machine home settles, or one in another shape
	if onMachine || err != nil {
		return ""
	}
	// Name the cage's own size outside a VM
	if !r.Driven() {
		return sizeWords(cage.CPUs, cage.Memory)
	}
	set, err := c.VMSettings()
	// Leave out a VM size in another shape
	if err != nil {
		return ""
	}
	machine, err := size.VM(size.Host(), set)
	// Leave out a VM size beyond this machine
	if err != nil {
		return ""
	}
	return sizeWords(cmp.Or(cage.CPUs, machine.CPUs), cmp.Or(cage.Memory, machine.Memory))
}

// sizeWords names processors and memory, each part left at zero shared with the machine.
func sizeWords(cpus int, memory int64) string {
	// Name a cage that shares the whole machine
	if cpus == 0 && memory == 0 {
		return "shared with this machine"
	}
	processors, held := "shared CPUs", "shared memory"
	// Count the processors the home sets
	if cpus > 0 {
		processors = words.Count(cpus, "CPU", "CPUs")
	}
	// Name the memory the home sets
	if memory > 0 {
		held = size.FormatMemory(memory)
	}
	return processors + " · " + held
}

// installed lists the features the config installs from a store, in the order the cage installs them, each with its
// tag and the options it sets.
func installed(dc *devcontainer.Config) []menu.Installed {
	var out []menu.Installed
	// Take every feature that names a store
	for _, key := range inInstallOrder(dc) {
		ref, err := registry.ParseRef(key)
		// Leave out a feature outside every store
		if err != nil {
			continue
		}
		f := menu.Installed{Package: ref.Package(), Tag: words.Or(ref.Tag, "latest"), Options: map[string]string{}}
		// Take every option the feature sets, the folder o3s gives it left out
		for name, v := range dc.FeatureOptions(ref.Package()) {
			// Take an option that is the user's to set
			if name != registry.StateDir {
				f.Options[name] = fmt.Sprint(v)
			}
		}
		out = append(out, f)
	}
	return out
}

// stackFacts names where each part of a home's stack stands, and stays empty for a folder that holds no home yet.
func stackFacts(ctx context.Context, r homes.Record, exists bool) []menu.Fact {
	// Hand back an empty list for a folder that holds no home yet
	if !exists {
		return nil
	}
	return homeStack(ctx, r).facts()
}

// menuSecrets lists every secret the hosts carry or the secrets file names, once each, noting whether it holds a
// value and when it ends, and leaves out the sign-ins, which hold none.
func menuSecrets(hosts []config.Host, c config.Config) []menu.Secret {
	var names []string
	// Take every secret a host carries
	for _, host := range hosts {
		names = append(names, host.SecretNames()...)
	}
	_, store, err := loadSecrets()
	// Take every secret the secrets file names where it reads
	if err == nil {
		names = append(names, store.Names()...)
	}
	slices.Sort(names)
	var out []menu.Secret
	// Offer every secret once, noting whether it holds a value
	for _, name := range slices.Compact(names) {
		// Leave out a sign-in
		if _, ok := c.FindSignIn(name); ok {
			continue
		}
		_, set := store.Value(name)
		out = append(out, menu.Secret{Name: name, Set: set, Expires: c.Secrets[name].Expires})
	}
	return out
}

// isInteractive reports whether both ends of a stream reach a terminal, as a menu needs.
func isInteractive(in io.Reader, out io.Writer) bool {
	return isTerminal(in) && isTerminal(out)
}
