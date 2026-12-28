package release

import (
	"runtime/debug"
	"strings"
)

// Version is the version a release build sets, and empty in any other build.
var Version string

// Running names the running build, whose release every download of o3s's own files comes from.
func Running() string {
	info, _ := debug.ReadBuildInfo()
	return runningOf(Version, info)
}

// runningOf names a build by the version its release set, else by the module version it was installed at, else as dev.
func runningOf(released string, info *debug.BuildInfo) string {
	// Take the version the release set
	if released != "" {
		return released
	}
	// Take the module version a go install at a tag records
	if info != nil && strings.HasPrefix(info.Main.Version, "v") {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}
