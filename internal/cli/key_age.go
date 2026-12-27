package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// addAgeKey makes an age key in the home's state on this machine, or takes up the one a name held before, and adds it
// to the home's keys, naming the recipient files encrypt to.
func addAgeKey(cmd *cobra.Command, b config.KeyBinding) error {
	// Turn away hosts and namespaces, which bind SSH keys alone
	if len(b.Destinations) > 0 || len(b.Namespaces) > 0 {
		return fmt.Errorf("%w: --host and --sign bind SSH keys alone, and --age makes an age key", ErrUsage)
	}
	// Turn away a name a job's policy fails to name
	if !config.IsKeyName(b.Name) {
		return fmt.Errorf("%w: name the age key in lowercase words joined by dashes, as in infra-age", ErrUsage)
	}
	r, err := cageHome()
	// Hand back a folder that lacks a home
	if err != nil {
		return err
	}
	dir := agekey.Dir(r.Name)
	k, err := agekey.Load(dir, b.Name)
	made := errors.Is(err, agekey.ErrUnknown)
	// Make the key where this machine holds none under the name
	if made {
		k, err = agekey.Create(dir, b.Name)
	}
	// Hand back a key that fails to read or come about
	if err != nil {
		return err
	}
	b.Kind = config.KeyAge
	// Hand back a key the home turns away, such as an SSH key under the name
	if err := edit(config.Load, func(c *config.Config) error {
		_, err := c.BindKey(b)
		return err
	}); err != nil {
		return err
	}
	verb := "Added"
	// Name a key this command made
	if made {
		verb = "Made"
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "%s %s, an age key on this machine\n", verb, k.Name)
	fmt.Fprintf(out, "Recipient: %s\n", k.Recipient)
	return nil
}

// withRecipients names the recipient of every age key the home holds, from the keys in its state on this machine.
func withRecipients(keys []menu.BoundKey, home string) {
	dir := agekey.Dir(home)
	// Read the recipient of every age key
	for i, k := range keys {
		// Read a key of the age kind, leaving one this machine lacks without a recipient
		if k.Kind == config.KeyAge {
			a, err := agekey.Load(dir, k.Name)
			// Take the recipient of a key that reads
			if err == nil {
				keys[i].Recipient = a.Recipient
			}
		}
	}
}
