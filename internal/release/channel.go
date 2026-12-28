package release

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
)

// Channel is the releases a binary updates to, named by its file.
type Channel int

const (
	// Stable follows the latest stable release, the channel of o3s-latest and of a plain o3s or o3s.exe.
	Stable Channel = iota
	// Candidates follows the newest release candidate, or the latest release where it ranks higher, the channel of o3s-rc and
	// o3s-rc.exe.
	Candidates
	// Pinned keeps its version, the channel of o3s-<version> and o3s-<version>.exe.
	Pinned
)

// String names a channel by its binary's suffix.
func (c Channel) String() string {
	// Name the channel
	switch c {
	case Candidates:
		return "rc"
	case Pinned:
		return "pinned"
	case Stable:
	}
	return "latest"
}

// ChannelOf reads a binary's channel from its file's name, apart from the .exe a Windows program ends in, and the
// version a pinned binary keeps.
func ChannelOf(path string) (Channel, string) {
	name := strings.TrimSuffix(filepath.Base(path), ".exe")
	// Read the channel the name ends in
	switch suffix := strings.TrimPrefix(name, "o3s-"); {
	case name == "o3s-rc":
		return Candidates, ""
	case suffix != name && IsRelease(suffix):
		return Pinned, suffix
	}
	return Stable, ""
}

// tagged matches a release's tag in the releases feed.
var tagged = regexp.MustCompile(`/releases/tag/v([0-9A-Za-z.\-]+)"`)

// Newest reads the newest release the release candidates' channel offers: the highest release candidate in the
// releases feed where it ranks above the latest release, and the latest release otherwise. A stable release reaches the
// channel as the latest release, which it becomes once it passes its smoke test.
func Newest(ctx context.Context) (string, error) {
	newest, err := Latest(ctx)
	// Hand back a latest release that stays unknown
	if err != nil {
		return "", err
	}
	data, err := get(ctx, base()+".atom")
	// Hand back a feed out of reach
	if err != nil {
		return "", err
	}
	// Take every release candidate the feed names, keeping the highest
	for _, m := range tagged.FindAllStringSubmatch(string(data), -1) {
		// Keep a release candidate above the highest so far
		if IsRelease(m[1]) && strings.Contains(m[1], "-rc.") && Newer(m[1], newest) {
			newest = m[1]
		}
	}
	return newest, nil
}
