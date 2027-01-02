package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/rights"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// renewDays is how many days a renewed secret lasts where the user names no other length.
const renewDays = 90

// The days GitHub's page of fine-grained tokens lets a token last, as GitHub Docs (github/docs 42fad8b,
// managing-your-personal-access-tokens.md) list them.
const (
	fewestDays = 1
	mostDays   = 366
)

// renewal is what the user names of a secret beside its value: what it is for, the page that renews it, the day it
// ends, and whether to renew it now, lasting a number of days.
type renewal struct {
	describe, link, expires string
	renew                   bool
	days                    int
}

// check turns away fields that break their rules, before anything is stored.
func (a renewal) check(cmd *cobra.Command) error {
	// Require the day in its one form
	if _, err := time.Parse(time.DateOnly, a.expires); a.expires != "" && err != nil {
		return fmt.Errorf("%w: --expires %q, want a day like 2006-01-02", ErrUsage, a.expires)
	}
	// Require the page as an HTTPS address
	if u, err := url.Parse(a.link); a.link != "" && (err != nil || u.Scheme != "https" || u.Host == "") {
		return fmt.Errorf("%w: --link %q, want an address like https://example.com/settings/tokens", ErrUsage, a.link)
	}
	// Require the days within what GitHub lets a token last, and only for a renewal
	switch {
	case a.days < fewestDays || a.days > mostDays:
		return fmt.Errorf("%w: --days %d, want %d to %d", ErrUsage, a.days, fewestDays, mostDays)
	case cmd.Flags().Changed("days") && !a.renew:
		return fmt.Errorf("%w: --days goes with --renew", ErrUsage)
	case a.renew && a.expires != "":
		return fmt.Errorf("%w: --expires and --renew name the end twice, --days sets a renewal's length", ErrUsage)
	}
	return nil
}

// point names the page that renews a secret, filled in with what the features need of it, and the projects to pick
// on it, as the page has no field for them.
func (a renewal) point(cmd *cobra.Command, name string) error {
	r, err := currentHome()
	// Hand back a renewal outside a home, which keeps no page
	if err != nil {
		return err
	}
	dc, err := devcontainer.Load(r.Path)
	// Hand back a dev container config that fails to read
	if err != nil {
		return err
	}
	kept, _ := dc.Secret(name)
	page, describe := cmp.Or(a.link, kept.DocumentationURL), cmp.Or(a.describe, kept.Description)
	// Turn away a renewal without a page to renew at
	if page == "" {
		return fmt.Errorf("%w: name the page that renews %s with --link, such as %s", ErrUsage, name, rights.NewFineGrained)
	}
	c, _ := config.Load(r.Path)
	need, _ := c.RightsOf(name)
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Renew %s on its page, filled in with what the features need:\n", name)
	fmt.Fprintln(out, "  "+rights.Prefilled(page, rights.Prefill{Name: "o3s " + r.Name + " " + name, Description: describe, Days: a.days, Need: need.Needed()}))
	// Name the projects the page has no field for
	if picks := forgeProjects(r.Path, page); len(picks) > 0 {
		fmt.Fprintf(out, "Pick these repositories on the page: %s\n", strings.Join(picks, ", "))
	}
	return nil
}

// forgeProjects lists the home's projects on the forge a page belongs to, by owner and name.
func forgeProjects(dir, page string) []string {
	u, err := url.Parse(page)
	ws, wsErr := workspace.Load(home.Workspace(dir))
	// List nothing for a page or a workspace that fails to read
	if err != nil || wsErr != nil {
		return nil
	}
	var out []string
	// Take every project on the page's forge
	for _, p := range projects(ws) {
		// Take a project whose host is the page's
		if p.Host == u.Hostname() {
			out = append(out, p.FullName())
		}
	}
	return out
}

// readRenewed reads a secret's value: hidden at a terminal for a renewal, and whole from stdin otherwise.
func readRenewed(cmd *cobra.Command, name string, renew bool) (string, error) {
	// Ask for a renewal's value hidden at a terminal
	if renew {
		return readValue(cmd, name)
	}
	value, err := io.ReadAll(cmd.InOrStdin())
	return string(value), err
}

// keep saves what the home keeps of a secret beside its value: what it is for and the page that renews it in the dev
// container config, and the day it ends in the settings. The end is the day the user names, the one a renewal's
// length gives, or else the one the host's read found, so a new value never keeps the end of the one it replaced. It
// names when the renewed secret ends and what its rights are, as the host read them.
func (a renewal) keep(cmd *cobra.Command, name string, got read) error {
	end := config.EndTime(got.Expires)
	// Take the end by the source the user names first
	switch day, err := time.Parse(time.DateOnly, a.expires); {
	case err == nil:
		end = config.EndTime(day)
	case a.renew:
		end = config.Renewed(time.Now().UTC(), a.days)
	case got.Expires.IsZero():
		end = ""
	}
	dir, err := workingHome()
	// Keep nothing outside a home, where nothing names the secret beside its value
	if err != nil {
		return a.outsideHome()
	}
	// Hand back the page or its description that fails to save
	if err := a.describeIn(dir, name); err != nil {
		return err
	}
	// Hand back an end that fails to save
	if err := edit(config.Load, func(c *config.Config) error { c.SetSecretEnd(name, end); return nil }); err != nil {
		return err
	}
	// Name what a renewal brought
	if a.renew {
		say(cmd.OutOrStdout(), renewedWords(name, end, got))
	}
	return nil
}

// outsideHome turns away fields a home keeps, asked for outside one.
func (a renewal) outsideHome() error {
	// Turn away what only a home keeps
	if a.describe != "" || a.link != "" || a.expires != "" || a.renew {
		return fmt.Errorf("%w: --describe, --link, --expires and --renew go with a home", ErrUsage)
	}
	return nil
}

// describeIn keeps what a secret is for and the page that renews it in a home's dev container config, each where the
// user names it.
func (a renewal) describeIn(dir, name string) error {
	// Leave the config as it is where the user names neither
	if a.describe == "" && a.link == "" {
		return nil
	}
	dc, err := devcontainer.Load(dir)
	// Hand back a dev container config that fails to read
	if err != nil {
		return err
	}
	kept, _ := dc.Secret(name)
	dc.SetSecret(name, devcontainer.Secret{Description: cmp.Or(a.describe, kept.Description), DocumentationURL: cmp.Or(a.link, kept.DocumentationURL)})
	return dc.Save(dir)
}

// renewedWords names when a renewed secret ends and what its rights are as the host read them: unknown where the
// host has no way to read them, the ones beyond the features' need, or that they stay within it.
func renewedWords(name, end string, got read) string {
	line := name + " ends " + menu.SecretEnd(end, time.Now()).Plain()
	// Name the rights by what the read found
	switch {
	case !got.done:
		return line
	case got.Unknown:
		return line + ", " + string(status.RightsUnknown) + ", listed on " + cmp.Or(got.Link, "the page that renews it")
	case len(rights.Beyond(got.Rights.Rights, got.need)) > 0:
		return line + ", holding " + string(status.More) + " than the features need: " + strings.Join(rights.Beyond(got.Rights.Rights, got.need), ", ")
	}
	return line + ", holding what the features need"
}

// forget drops what the home keeps of secrets beside their values, once the values leave.
func forget(names []string) error {
	dir, err := workingHome()
	// Drop nothing outside a home
	if err != nil {
		return nil
	}
	// Hand back pages and descriptions that fail to drop
	if err := forgetDescribed(dir, names); err != nil {
		return err
	}
	return edit(config.LoadToRemove, func(c *config.Config) error {
		// Drop the end of every secret that leaves
		for _, n := range names {
			c.SetSecretEnd(n, "")
		}
		return nil
	})
}

// forgetDescribed drops the page and the description of secrets from a home's dev container config, and leaves a
// home without one, or one that names none of them, as it is.
func forgetDescribed(dir string, names []string) error {
	dc, err := devcontainer.Load(dir)
	// Leave a home without a dev container config as it is
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	// Hand back a config that fails to read
	if err != nil {
		return err
	}
	dropped := false
	// Drop every secret the config names
	for _, n := range names {
		// Note a secret the config named
		if dc.RemoveSecret(n) {
			dropped = true
		}
	}
	// Leave a config that named none of them as it is
	if !dropped {
		return nil
	}
	return dc.Save(dir)
}

// warnEnding names every secret of the working home that ends within the days o3s warns ahead or has ended, with the
// command that renews it. The warning leaves the start to go on, as a lapsed token fails only the requests it carries.
func warnEnding(cmd *cobra.Command) {
	c, err := homeConfig()
	// Warn of nothing outside a home
	if err != nil {
		return
	}
	now := time.Now()
	// Warn of every secret in the order of its name
	for _, name := range slices.Sorted(maps.Keys(c.Secrets)) {
		// Warn of a secret whose end needs the user
		if end := c.Secrets[name].Expires; menu.Ending(end, now) {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s: %s, renew it with: o3s secret add %s --renew\n", name, menu.SecretEnd(end, now).Plain(), name)
		}
	}
}
