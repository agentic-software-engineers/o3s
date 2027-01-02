package menu

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// The sections of the home's overview, each a group of the home tab below its own rows.
const (
	reachesGroup = "Reaches"
	tokensGroup  = "Tokens"
	keysGroup    = "Keys"
	machineGroup = "From this machine"
	widenGroup   = "Features widen"
	blockedGroup = "Blocked"
	unreadGroup  = "Access"
)

// The values that name the overview's summaries, and the value every row of what this machine hands the cage holds
// before the way it comes in.
const (
	unreadRow  = "+unread"
	heldRow    = "+held"
	reachesRow = "+reaches"
	blockedRow = "+blocked"
	machineRow = "+machine"
)

// overview holds what the cage can do below the home tab's own rows, each section a group whose rows open the home
// tab that changes them, at the row that changes them there: the hosts it reaches, the tokens the proxy injects, the
// keys it signs with, what this machine hands it, the features that lift its limits and the names the firewall
// refused. A home whose machine home holds the access names it, and a read of the access that failed shows as unread,
// each in one row in place of the sections the read holds. A section without rows stays out.
func overview(t Tab, h Home) Tab {
	sections := []Tab{
		{Name: reachesGroup, Options: reaches(h.Access)},
		{Name: tokensGroup, Options: tokens(h.Access, h.Now)},
		{Name: keysGroup, Options: boundKeys(h)},
		{Name: machineGroup, Options: forwards(h.Access)},
		{Name: widenGroup, Options: widenings(h.Access)},
		{Name: blockedGroup, Options: refused(h)},
	}
	// Name where the access is held, or the read that failed, in place of the sections the read holds
	switch {
	case h.OnMachine && h.Exists:
		held := Option{Value: heldRow, Label: "held by the machine home", Opens: Place{Tab: homeTab, Row: "cage"}}
		sections = []Tab{{Name: unreadGroup, Options: []Option{held}}, sections[2], sections[5]}
	case h.AccessErr != nil:
		unread := Option{Value: unreadRow, Label: "unread", Columns: []Cell{{Value: h.AccessErr.Error()}}, Opens: Place{Tab: homeTab, Row: "cage"}}
		sections = []Tab{{Name: unreadGroup, Options: []Option{unread}}, sections[2], sections[5]}
	}
	// Hold every section that has rows as a group of its own
	for _, s := range sections {
		// Leave a section without rows out
		if len(s.Options) == 0 {
			continue
		}
		t.Groups = append(t.Groups, Group{Name: s.Name})
		// Name every row of the section by its group
		for _, o := range s.Options {
			o.Group = s.Name
			t.Options = append(t.Options, o)
		}
	}
	return t
}

// reaches sums up the hosts the cage reaches while it runs: how many, how many with a secret, and how many close.
func reaches(a access.Access) []Option {
	hosts, secret, closing := 0, 0, 0
	// Count every host of the run
	for _, r := range a.Reach {
		// Leave the hosts the image builds with out
		if r.Phase != config.Run {
			continue
		}
		hosts++
		secret += min(len(r.Secrets), 1)
		closing += min(len(r.Until), 1)
	}
	// Sum up nothing while the cage reaches no host
	if hosts == 0 {
		return nil
	}
	label := words.Count(hosts, "host", "hosts") + fmt.Sprintf(", %d with a secret, %d closing", secret, closing)
	return []Option{{Value: reachesRow, Label: label, Columns: []Cell{{Value: "on " + hostsTab}}, Opens: Place{Tab: hostsTab}}}
}

// tokens lists every secret and sign-in the proxy injects with the host that named its rights, or in its place an end
// that needs the user, what it may do and what it may do beyond the features' needs, each opening its own row of the
// secrets tab.
func tokens(a access.Access, now time.Time) []Option {
	var out []Option
	// Show every secret by the host that named its scopes
	for _, s := range a.Secrets {
		r := secretRights(s, now)
		where := r.Host
		// Name an end that needs the user in place of the host, which the secrets tab still names
		if Ending(s.Expires, now) {
			where = SecretEnd(s.Expires, now)
		}
		out = append(out, Option{Value: aside(secretsTab, s.Name), Label: s.Name, Columns: []Cell{where, held(s, r)}, Opens: Place{Tab: secretsTab, Row: s.Name}})
	}
	// Show every sign-in by its state and what its grant may do
	for _, s := range a.SignIns {
		r := signInRights(s)
		out = append(out, Option{Value: aside(secretsTab, s.Name), Label: s.Name, Columns: []Cell{{Value: "sign-in"}, granted(r)}, Opens: Place{Tab: secretsTab, Row: s.Name}})
	}
	return out
}

// held is what a secret may do in one cell: its scopes, the ones beyond the features' need last after a plus and
// marked, and the mark alone where the host has no way to read them.
func held(s access.Secret, r rights) Cell {
	// Name the rights by what the host knows of them
	switch {
	case r.Scopes.State != "":
		return Cell{State: r.Scopes.State}
	case r.More.State == status.More:
		within := slices.DeleteFunc(slices.Clone(s.Scopes), func(scope string) bool { return slices.Contains(s.More, scope) })
		return Cell{Value: strings.TrimPrefix(strings.Join(within, ", ")+" + "+strings.Join(s.More, ", "), " + "), State: status.More}
	}
	return Cell{Value: r.Scopes.Value}
}

// granted is what a sign-in may do in one cell: the scopes of its grant marked by its state, and the rights unknown
// where a grant at hand named none.
func granted(r rights) Cell {
	// Mark the rights unknown of a grant at hand that named no scopes
	if r.Scopes.State != "" && r.State.State == status.SignedIn {
		return r.Scopes
	}
	return Cell{Value: r.Scopes.Value, State: r.State.State}
}

// boundKeys lists every key the cage's SSH agent signs with: what it logs in to, what it signs, and whether a window is
// open, each opening the key's row of the secrets tab.
func boundKeys(h Home) []Option {
	var out []Option
	// Show every key with its reach and its windows
	for _, k := range h.Keys {
		signs := "signs nothing"
		// Name the namespaces the key signs in
		if len(k.Namespaces) > 0 {
			signs = "signs " + strings.Join(k.Namespaces, ", ")
		}
		open := Cell{Value: "closed"}
		// Name the windows open now
		if len(k.Open) > 0 {
			open = Cell{Value: openWindows(k.Open, h.Now)}
		}
		row := aside(keysTab, k.Name)
		out = append(out, Option{Value: row, Label: k.Name, Columns: []Cell{{Value: words.Or(strings.Join(k.Destinations, ", "), "logs in nowhere")}, {Value: signs}, open}, Opens: Place{Tab: secretsTab, Row: row}})
	}
	return out
}

// forwards sums up what this machine hands the cage, one row for each way it comes in: the folders the engine mounts
// with how, and what each editor forwards, with the issue that tracks a forward o3s is yet to close, each opening the
// cage's row that runs the engine.
func forwards(a access.Access) []Option {
	var ways []string
	parts, issues := map[string][]string{}, map[string][]string{}
	marks := map[string]status.Word{}
	// Gather every forward under the way it comes in
	for _, f := range a.FromMachine {
		// Start a way seen the first time
		if _, ok := parts[f.Via]; !ok {
			ways = append(ways, f.Via)
		}
		mode := forwardMode(f)
		parts[f.Via] = append(parts[f.Via], strings.TrimSpace(f.What+" "+mode.Value))
		// Keep the mark of what the way forwards
		if mode.State != "" {
			marks[f.Via] = mode.State
		}
		// Keep the issue that tracks the forward
		if f.Issue != "" {
			issues[f.Via] = append(issues[f.Via], f.Issue)
		}
	}
	out := make([]Option, len(ways))
	// Show every way with what comes in by it
	for i, w := range ways {
		label := w + " forwards"
		// Name the engine's mounts as the folders they are
		if w == access.Engine {
			label = "mounts"
		}
		what := strings.Join(slices.Concat(parts[w], issues[w]), ", ")
		// Name the engine's mounts as the folders they are, apart from each other
		if w == access.Engine {
			what = strings.Join(slices.Concat(parts[w], issues[w]), " · ")
		}
		out[i] = Option{Value: aside(machineRow, w), Label: label, Columns: []Cell{{Value: what, State: marks[w]}}, Opens: Place{Tab: homeTab, Row: "cage"}}
	}
	return out
}

// widenings lists every installed feature that lifts limits of the cage, each opening the feature's row of the tools
// tab.
func widenings(a access.Access) []Option {
	out := make([]Option, len(a.Widen))
	// Show every feature with the limits it lifts
	for i, w := range a.Widen {
		var columns []Cell
		// Name full privileges by their kind before their mark
		if w.Privileged {
			columns = append(columns, Cell{Value: "privileged", State: status.Privileged})
		}
		columns = append(columns, said([]Cell{widens(w)})...)
		out[i] = Option{Value: aside(installedTab, w.Feature), Label: w.Feature, Columns: columns, Opens: Place{Tab: toolsTab, Row: w.Feature}}
	}
	return out
}

// refused sums up the names the firewall refused lately that the allowlist still lacks, opening the first of them on
// the activity tab.
func refused(h Home) []Option {
	names := Unlisted(h.Hosts, h.Blocked)
	// Sum up nothing while the firewall refused no name
	if len(names) == 0 {
		return nil
	}
	label := words.Count(len(names), "name", "names") + fmt.Sprintf(" in %d days", blocked.SpanDays)
	return []Option{{Value: blockedRow, Label: label, Columns: []Cell{{Value: "on " + activityTab}}, Opens: Place{Tab: activityTab, Row: aside(blockedName, names[0].Name)}}}
}

// said leaves the cells with nothing to say out of a row of the overview, as its sections name no columns to hold a
// place for them.
func said(cells []Cell) []Cell {
	return slices.DeleteFunc(slices.Clone(cells), func(c Cell) bool { return c == Cell{Value: none} })
}
