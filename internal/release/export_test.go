package release

import "testing"

// AHost plays a host of a system and architecture until the test ends.
func AHost(t *testing.T, system, arch string) {
	t.Helper()
	old := Host
	t.Cleanup(func() { Host = old })
	Host = Platform{OS: system, Arch: arch}
}
