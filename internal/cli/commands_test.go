package cli

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/agentic-software-engineers/o3s/internal/goldentest"
)

// docsCommands is the file that lists every command for the docs site, which renders it as the commands page.
var docsCommands = filepath.Join("..", "..", "docs", "commands.json")

// commandDoc is what the docs show of one command.
type commandDoc struct {
	Usage string    `json:"usage"`
	Short string    `json:"short"`
	Flags []flagDoc `json:"flags,omitempty"`
}

// flagDoc is what the docs show of one flag, where global marks a flag every command below takes too.
type flagDoc struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	Type      string `json:"type"`
	Default   string `json:"default,omitempty"`
	Usage     string `json:"usage"`
	Global    bool   `json:"global,omitempty"`
}

// commandDocs gathers every visible command below and with the one given, keyed by its path.
func commandDocs(cmd *cobra.Command, docs map[string]commandDoc) {
	doc := commandDoc{Usage: cmd.UseLine(), Short: cmd.Short}
	global := cmd.PersistentFlags()
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		// Show the flags a user may set, the help flag aside since every command takes it
		if f.Hidden || f.Name == "help" {
			return
		}
		def := f.DefValue
		// Leave out a default that stands for no value
		if f.Value.Type() == "bool" && def == "false" || def == "[]" {
			def = ""
		}
		doc.Flags = append(doc.Flags, flagDoc{
			Name: f.Name, Shorthand: f.Shorthand, Type: f.Value.Type(), Default: def, Usage: f.Usage,
			Global: global.Lookup(f.Name) != nil,
		})
	})
	docs[cmd.CommandPath()] = doc
	// Gather every visible command below
	for _, sub := range cmd.Commands() {
		// Show the commands a user may run
		if sub.IsAvailableCommand() {
			commandDocs(sub, docs)
		}
	}
}

// commandTree builds the command tree as a run of o3s shows it, with the help, completion and version it adds.
func commandTree() *cobra.Command {
	root := newRoot(Streams{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard})
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	root.InitDefaultVersionFlag()
	return root
}

// The docs list every command a user may run with its usage, description and flags, so the site's commands page
// follows the command tree as it is. Run the tests with -update to write the file afresh.
func TestTheDocsListEveryCommand(t *testing.T) {
	docs := map[string]commandDoc{}

	commandDocs(commandTree(), docs)

	goldentest.RequireFile(t, docsCommands, goldentest.JSON(map[string]any{"commands": docs}, 2))
}
