package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// sopsTarget names where a value goes into a SOPS file: the file, the project it lies in and the age key it is
// encrypted to.
type sopsTarget struct {
	file, project, key string
}

// cageFile reads the file a SOPS target names as a path in the cage: relative to the project where the target names
// one, and else an absolute path in the projects volume.
func cageFile(t sopsTarget) (string, error) {
	// Read the file relative to the project the target names
	if t.project != "" {
		repo, err := project.Parse(t.project)
		// Hand back a project o3s fails to read
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrUsage, err)
		}
		clean := path.Clean(t.file)
		// Turn away a path that leaves the project
		if path.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return "", fmt.Errorf("%w: --sops %s leaves the project, want a path inside it", ErrUsage, t.file)
		}
		return path.Join(repo.Path(), clean), nil
	}
	clean := path.Clean(t.file)
	// Turn away a path outside the projects volume
	if !strings.HasPrefix(clean, project.Dir+"/") {
		return "", fmt.Errorf("%w: --sops %s lies outside %s, name its project with --project", ErrUsage, t.file, project.Dir)
	}
	return clean, nil
}

// pickKey hands back the age key a value is encrypted to: the one the target names, and else the home's sole age key.
func pickKey(c config.Config, dir, name string) (agekey.Key, error) {
	keys := config.KeysOfKind(c.Keys, config.KeyAge)
	names := make([]string, len(keys))
	// Name every age key the home holds
	for i, k := range keys {
		names[i] = k.Name
	}
	// Take the home's sole age key where the target names none
	if name == "" && len(names) == 1 {
		name = names[0]
	}
	// Ask for the key where the home holds none or several
	if name == "" {
		// Point a home without an age key at the command that makes one
		if len(names) == 0 {
			return agekey.Key{}, fmt.Errorf("%w: the home holds no age key, make one with: o3s key add <name> --age", ErrUsage)
		}
		return agekey.Key{}, fmt.Errorf("%w: name the age key with --key, one of %s", ErrUsage, strings.Join(names, ", "))
	}
	// Point a key the home lacks at the command that makes it
	if !slices.Contains(names, name) {
		return agekey.Key{}, fmt.Errorf("%w %s, make it with: o3s key add %s --age", agekey.ErrUnknown, name, name)
	}
	return agekey.Load(dir, name)
}

// readValue reads a secret's value: hidden at a terminal, and from stdin otherwise.
func readValue(cmd *cobra.Command, name string) (string, error) {
	value, err := readHidden(cmd, "Value for "+name)
	// Turn away an empty value
	if err == nil && value == "" {
		return "", fmt.Errorf("%w: the value for %s is empty", ErrUsage, name)
	}
	return value, err
}

// readHidden reads a text that stays off the screen: it asks at a terminal with the input hidden, and reads stdin whole
// otherwise.
func readHidden(cmd *cobra.Command, ask string) (string, error) {
	in := cmd.InOrStdin()
	var raw []byte
	var err error
	// Ask at a terminal with the input hidden, and read a pipe whole
	if f, ok := in.(*os.File); ok && isTerminal(in) {
		fmt.Fprint(cmd.ErrOrStderr(), ask+": ")
		raw, err = term.ReadPassword(f.Fd())
		fmt.Fprintln(cmd.ErrOrStderr())
	} else {
		raw, err = io.ReadAll(in)
	}
	return strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), err
}

// addSOPS encrypts a secret's value with the pinned SOPS on the host into a file of the cage's projects, writing back
// only the encrypted file, so the value and the key stay on the host.
func addSOPS(cmd *cobra.Command, name string, t sopsTarget) error {
	// Turn away a name a job's policy fails to name
	if !config.IsSecretName(name) {
		return fmt.Errorf("%w: %s is no uppercase env name", ErrUsage, name)
	}
	file, err := cageFile(t)
	// Hand back a file outside a project
	if err != nil {
		return err
	}
	// Turn away a format without a top-level key before anything else runs
	if _, err := sops.FormatOf(file); err != nil {
		return fmt.Errorf("%w: %w", ErrUsage, err)
	}
	r, err := cageHome()
	// Hand back a folder that lacks a home
	if err != nil {
		return err
	}
	c, err := config.Load(r.Path)
	// Hand back a home whose settings fail to load
	if err != nil {
		return err
	}
	keys := agekey.Dir(r.Name)
	k, err := pickKey(c, keys, t.key)
	// Hand back a key that stays unknown
	if err != nil {
		return err
	}
	value, err := readValue(cmd, name)
	// Hand back a value that fails to arrive
	if err != nil {
		return err
	}
	cg, err := cageOf(cmd, r)
	// Hand back a cage out of reach
	if err != nil {
		return err
	}
	doc, err := readCageFile(cmd, cg, file)
	// Hand back a file that fails to read
	if err != nil {
		return err
	}
	tool, err := sops.Ensure(cmd.Context())
	// Hand back a SOPS release out of reach
	if err != nil {
		return err
	}
	identity, err := agekey.Identity(keys, k.Name)
	// Hand back a key that fails to read
	if err != nil {
		return err
	}
	encrypted, err := sops.Put(cmd.Context(), tool, file, doc, identity, k.Recipient, name, value)
	// Hand back a value SOPS fails to encrypt
	if err != nil {
		return err
	}
	// Hand back a file that fails to land in the cage
	if err := writeCageFile(cmd, cg, file, encrypted); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Stored %s in %s, encrypted to %s\n", name, file, k.Name)
	return nil
}

// readCageFile reads a file in the cage, and hands back none for a file yet to exist.
func readCageFile(cmd *cobra.Command, cg inCage, file string) ([]byte, error) {
	_, code, err := cg.run(cmd, "test", "-e", file)
	// Hand back a look that fails to run
	if err != nil {
		return nil, err
	}
	// Start without a document where the file is yet to exist
	if code != 0 {
		return nil, nil
	}
	out, code, err := cg.run(cmd, "cat", file)
	// Hand back a read that fails to run
	if err != nil {
		return nil, err
	}
	// Hand back a read the cage turned down, its reason on stderr already
	if code != 0 {
		return nil, fmt.Errorf("cat %s exited with %d", file, code)
	}
	return []byte(out), nil
}

// writeCageFile writes a file in the cage with the folders above it, open to everyone to read since it holds only
// encrypted values.
func writeCageFile(cmd *cobra.Command, cg inCage, file string, data []byte) error {
	_, code, err := cg.pipe(cmd, bytes.NewReader(data), "install", "-D", "-m", "0644", "/dev/stdin", file)
	// Hand back a write that fails to run
	if err != nil {
		return err
	}
	// Hand back a write the cage turned down, its reason on stderr already
	if code != 0 {
		return fmt.Errorf("writing %s exited with %d", file, code)
	}
	return nil
}
