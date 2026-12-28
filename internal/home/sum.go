package home

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/schema"
)

// StackLabel is the label that stamps the cage with the digest of the stack it is made from, the way Compose stamps a
// container with its config hash, so a start sees a cage whose stack moved.
const StackLabel = "io.o3s.stack.digest"

// SumFile is where a home keeps the sums of its stack's files, which the cage reads as it starts.
const SumFile = "stack.sum"

// configFile is the stack's devcontainer config, part of which the home owns.
const configFile = "devcontainer.json"

// editorOnly are the files of the stack that serve the editor alone, which leave the digest as it is.
var editorOnly = []string{schema.Settings}

// sums lists the sum of every file of the home's stack that shapes the cage, in sha256sum's form and sorted by path.
func sums(dir string) ([]byte, error) {
	files, err := stack()
	// Hand back a stack the binary fails to hand over
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(files))
	// Take every file that shapes the cage
	for _, f := range files {
		// Leave out a file that serves the editor alone
		if slices.Contains(editorOnly, f.path) {
			continue
		}
		paths = append(paths, f.path)
	}
	paths = append(paths, TrustCert)
	slices.Sort(paths)
	var out strings.Builder
	// Sum every file as the home holds it
	for _, p := range paths {
		data, err := os.ReadFile(filepath.Join(dir, stackDir, filepath.FromSlash(p)))
		// Leave out a file the home lacks, which a refresh brings
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		// Hand back a file that fails to read
		if err != nil {
			return nil, err
		}
		// Sum the config by the part the binary ships, its features, env and install order left to a rebuild the user asks for
		if p == configFile {
			data, err = withoutHomeKeys(data)
			// Hand back a config that fails to parse
			if err != nil {
				return nil, err
			}
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&out, "%s  %s\n", hex.EncodeToString(sum[:]), p)
	}
	return []byte(out.String()), nil
}

// Stamp writes the sums of the home's stack, which the cage checks its files against as it starts, all but the config,
// which the devcontainer CLI reads on the host, and hands them back.
func Stamp(dir string) ([]byte, error) {
	data, err := sums(dir)
	// Hand back a stack that fails to read
	if err != nil {
		return nil, err
	}
	return data, writeFile(filepath.Join(dir, stackDir, SumFile), data)
}

// DigestVariable names the digest among the values compose reads, the one value the digest leaves out.
const DigestVariable = "O3S_STACK_DIGEST"

// Digest is the digest of the stack a cage made now comes from: the sums of the stack's files and the values compose
// reads at create time, its own value left out and the rest in byte order, so the order they are written in leaves it.
func Digest(sums, env []byte) string {
	var lines []string
	// Take every value but the digest's own
	for line := range strings.Lines(string(env)) {
		line = strings.TrimSuffix(line, "\n")
		// Leave out the digest's own value
		if strings.HasPrefix(line, DigestVariable+"=") {
			continue
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	var values strings.Builder
	// Write every value on a line of its own
	for _, line := range lines {
		values.WriteString(line + "\n")
	}
	sum := sha256.Sum256(append(slices.Clone(sums), values.String()...))
	return hex.EncodeToString(sum[:])
}
