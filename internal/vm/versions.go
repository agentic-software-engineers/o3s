package vm

import (
	"bufio"
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

// versionsEnv holds the pinned releases every home's VM is built from, one NAME=value per line.
//
//go:embed versions.env
var versionsEnv string

// marker matches a place in the template that names a pinned release.
var marker = regexp.MustCompile(`@@([A-Z0-9_]+)@@`)

// Versions reads the pinned releases, one NAME=value per line, past comments and blank lines.
func Versions() map[string]string {
	v := map[string]string{}
	s := bufio.NewScanner(strings.NewReader(versionsEnv))
	// Take every line that names a release
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		name, value, ok := strings.Cut(line, "=")
		// Keep the lines that name a release
		if ok && !strings.HasPrefix(line, "#") {
			v[name] = value
		}
	}
	return v
}

// guestFiles are the files every VM carries, each at its path in the guest under rootfs.
//
//go:embed all:rootfs
var guestFiles embed.FS

// Template is the machine every home's VM boots from, with every pinned release and guest file filled in.
func Template() ([]byte, error) {
	values := Versions()
	entries, err := guestEntries()
	// Stop at a guest file that fails to read
	if err != nil {
		return nil, err
	}
	values["GUEST_FILES"] = entries
	return fill(template, values)
}

// guestEntries writes each guest file as a data entry of the template's provision list.
func guestEntries() (string, error) {
	var entries []string
	err := fs.WalkDir(guestFiles, "rootfs", func(name string, d fs.DirEntry, err error) error {
		// Hand a failed walk on, and pass the folders by
		if err != nil || d.IsDir() {
			return err
		}
		content, err := guestFiles.ReadFile(name)
		// Hand a file that fails to read on
		if err != nil {
			return err
		}
		lines := strings.Split(strings.TrimRight(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n"), "\n")
		entry := []string{"  - mode: data", "    path: " + strings.TrimPrefix(name, "rootfs"), "    content: |"}
		// Indent each line to the depth of the content block
		for _, line := range lines {
			indented := "      " + line
			// Leave a blank line blank
			if line == "" {
				indented = ""
			}
			entry = append(entry, indented)
		}
		entries = append(entries, strings.Join(entry, "\n"))
		return nil
	})
	return strings.Join(entries, "\n"), err
}

// fill puts each pinned release where the template names it, and turns away a name the releases lack.
func fill(tmpl []byte, versions map[string]string) ([]byte, error) {
	var missing []string
	out := marker.ReplaceAllFunc(tmpl, func(m []byte) []byte {
		name := string(marker.FindSubmatch(m)[1])
		value, ok := versions[name]
		// Note a name the releases lack
		if !ok {
			missing = append(missing, name)
		}
		return []byte(value)
	})
	// Name the releases the template asks for and the pins lack
	if len(missing) > 0 {
		return nil, fmt.Errorf("the VM's template names releases versions.env lacks: %s", strings.Join(missing, ", "))
	}
	return out, nil
}
