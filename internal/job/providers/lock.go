package providers

import (
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// The hash schemes a lock file names a package by, as OpenTofu writes them.
const (
	// zipScheme prefixes the SHA-256 checksum of a package's zip archive, in hex.
	zipScheme = "zh:"
	// contentScheme prefixes the hash of the files inside a package, as the Go module checksum database hashes them.
	contentScheme = "h1:"
)

// errNoHashes reports a lock file entry that names nothing to verify its package by.
var errNoHashes = errors.New("names no zh: or h1: hash")

// lock is one provider version a lock file pins, with the hashes its package must match.
type lock struct {
	// host, namespace and kind make the provider's address, hostname/namespace/type, in lower case as OpenTofu reads
	// it.
	host, namespace, kind string
	// version is the exact version the lock file selects.
	version string
	// zips are the zh: checksums the lock file names, in hex.
	zips []string
	// contents are the h1: hashes the lock file names, each with its scheme.
	contents []string
}

// addr is the provider's address, as the lock file names it.
func (l lock) addr() string {
	return l.host + "/" + l.namespace + "/" + l.kind
}

// readLocks reads the provider versions every lock file pins, in the order of their paths, each with its own hashes.
func readLocks(files map[string][]byte) ([]lock, error) {
	var out []lock
	// Read each lock file in turn, in a steady order
	for _, name := range slices.Sorted(maps.Keys(files)) {
		locks, err := parseLock(name, files[name])
		// Hand back a lock file that fails to read
		if err != nil {
			return nil, err
		}
		out = append(out, locks...)
	}
	return out, nil
}

// parseLock reads the provider blocks of one lock file, in the shape OpenTofu writes and reads them.
func parseLock(name string, src []byte) ([]lock, error) {
	file, diags := hclsyntax.ParseConfig(src, name, hcl.InitialPos)
	// Hand back a file that fails to parse
	if diags.HasErrors() {
		return nil, diags
	}
	content, diags := file.Body.Content(&hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
		{Type: "provider", LabelNames: []string{"source_addr"}},
		{Type: "module", LabelNames: []string{"path"}},
	}})
	// Hand back a file with other content than its blocks
	if diags.HasErrors() {
		return nil, diags
	}
	var out []lock
	// Read every provider block, leaving the blocks kept for module locks aside
	for _, block := range content.Blocks.OfType("provider") {
		l, err := parseProvider(block)
		// Hand back a block that fails to read
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, l)
	}
	return out, nil
}

// parseProvider reads one provider block, its address, version and hashes.
func parseProvider(block *hcl.Block) (lock, error) {
	addr := block.Labels[0]
	parts := strings.Split(addr, "/")
	// Turn away an address other than hostname/namespace/type, or one with a part that leaves its folder
	if len(parts) != 3 || slices.ContainsFunc(parts, unsafePart) {
		return lock{}, fmt.Errorf("provider %q is no hostname/namespace/type address", addr)
	}
	l := lock{host: strings.ToLower(parts[0]), namespace: strings.ToLower(parts[1]), kind: strings.ToLower(parts[2])}
	content, diags := block.Body.Content(&hcl.BodySchema{Attributes: []hcl.AttributeSchema{
		{Name: "version", Required: true},
		{Name: "constraints"},
		{Name: "hashes"},
	}})
	// Hand back a block with other content than its attributes
	if diags.HasErrors() {
		return lock{}, diags
	}
	// Hand back a version that is no plain string
	if diags := gohcl.DecodeExpression(content.Attributes["version"].Expr, nil, &l.version); diags.HasErrors() {
		return lock{}, diags
	}
	// Turn away a version that leaves its file name
	if unsafePart(l.version) || strings.ContainsAny(l.version, "_") {
		return lock{}, fmt.Errorf("provider %s pins no plain version: %q", addr, l.version)
	}
	err := l.readHashes(content.Attributes["hashes"])
	// Hand back hashes that fail to read
	if err != nil {
		return lock{}, fmt.Errorf("provider %s %s: %w", addr, l.version, err)
	}
	return l, nil
}

// readHashes reads the zh: and h1: hashes of the hashes attribute, leaving hashes of other schemes aside, and turns
// away an entry that names neither.
func (l *lock) readHashes(attr *hcl.Attribute) error {
	// Turn away an entry without its hashes
	if attr == nil {
		return errNoHashes
	}
	exprs, diags := hcl.ExprList(attr.Expr)
	// Hand back hashes that are no list
	if diags.HasErrors() {
		return diags
	}
	// Sort each hash by its scheme
	for _, expr := range exprs {
		var h string
		// Hand back a hash that is no plain string
		if diags := gohcl.DecodeExpression(expr, nil, &h); diags.HasErrors() {
			return diags
		}
		// Keep a hash by its scheme
		switch {
		case strings.HasPrefix(h, zipScheme):
			sum := strings.TrimPrefix(h, zipScheme)
			// Turn away a checksum other than a SHA-256 checksum in hex
			if b, err := hex.DecodeString(sum); err != nil || len(b) != sha256Size {
				return fmt.Errorf("%q is no SHA-256 checksum", h)
			}
			l.zips = append(l.zips, strings.ToLower(sum))
		case strings.HasPrefix(h, contentScheme):
			l.contents = append(l.contents, h)
		}
	}
	// Turn away an entry with nothing to verify its package by
	if len(l.zips) == 0 && len(l.contents) == 0 {
		return errNoHashes
	}
	return nil
}

// unsafePart reports a part of a path that is empty, leaves its folder or names another.
func unsafePart(part string) bool {
	return part == "" || part == "." || part == ".." || strings.ContainsAny(part, "/\\\x00")
}
