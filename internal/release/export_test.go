package release

import "testing"

// AHost plays a host of a system and architecture until the test ends.
func AHost(t *testing.T, system, arch string) {
	t.Helper()
	oldSystem, oldArch := goos, goarch
	t.Cleanup(func() { goos, goarch = oldSystem, oldArch })
	goos, goarch = system, arch
}
