package vm

import (
	"bufio"
	_ "embed"
	"fmt"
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

// sysboxFSRestart starts Sysbox's filesystem service again when a start of it fails, a guest file every VM carries.
//
//go:embed rootfs/etc/systemd/system/sysbox-fs.service.d/restart.conf
var sysboxFSRestart string

// Template is the machine every home's VM boots from, with every pinned release and shared guest file filled in.
func Template() ([]byte, error) {
	values := Versions()
	// Indent the guest file's lines to the depth of the template's content block
	values["SYSBOX_FS_RESTART"] = strings.ReplaceAll(strings.TrimRight(sysboxFSRestart, "\r\n"), "\n", "\n      ")
	return fill(template, values)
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
