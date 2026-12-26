package home_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/home"
)

// assignments hands back the variables a file of the stack sets, by name.
func assignments(t *testing.T, file string) map[string]string {
	t.Helper()
	data, err := home.Files.ReadFile("stack/" + file)
	// Stop when the stack lacks the file
	if err != nil {
		t.Fatalf("Setup: read %s = %v", file, err)
	}
	set := map[string]string{}
	// Take every assignment, past comments and blank lines
	for line := range strings.Lines(string(data)) {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		// Take a line that assigns a variable
		if ok && !strings.HasPrefix(name, "#") {
			set[name] = value
		}
	}
	return set
}

// The stack's proxy file points every proxy variable, in both spellings tools read, at one proxy.
func TestTheProxyFileSetsEveryProxyVariableToOneProxy(t *testing.T) {
	set := assignments(t, "proxy.env")

	proxy := set["HTTP_PROXY"]
	got, want := map[string]string{}, map[string]string{}
	// Gather each proxy variable in both spellings, all on the one proxy
	for _, name := range []string{"ALL_PROXY", "HTTP_PROXY", "HTTPS_PROXY", "all_proxy", "http_proxy", "https_proxy"} {
		got[name], want[name] = set[name], proxy
	}

	// Require a proxy, and every variable on it
	if diff := cmp.Diff(want, got); proxy == "" || diff != "" {
		t.Errorf("proxy.env proxy variables (-want +got), want them on %q:\n%s", proxy, diff)
	}
}

// The stack's proxy file and its trust file set variables apart, so the containers inside the cage take the trust
// variables alone.
func TestTheProxyFileSharesNoVariableWithTheTrustFile(t *testing.T) {
	set := assignments(t, "proxy.env")

	var shared []string
	// Name every trust variable the proxy file sets too
	for _, name := range home.TrustVariables() {
		// Name a variable both files set
		if _, ok := set[name]; ok {
			shared = append(shared, name)
		}
	}

	// Require the files to set variables apart
	if len(shared) > 0 || len(set) == 0 {
		t.Errorf("proxy.env sets %d variables, %v of them trust variables, want proxy variables alone", len(set), shared)
	}
}

// The proxy variables a job's container gets are the stack's proxy file's, each as NAME=value, in its order.
func TestProxyEnvSetsTheProxyFilesVariables(t *testing.T) {
	set := assignments(t, "proxy.env")

	got := home.ProxyEnv()

	env := map[string]string{}
	// Read back every entry as its name and value
	for _, entry := range got {
		name, value, _ := strings.Cut(entry, "=")
		env[name] = value
	}
	// Require every assignment of the file, once each
	if diff := cmp.Diff(set, env); diff != "" || len(got) != len(set) {
		t.Errorf("ProxyEnv() (-file +env):\n%s", diff)
	}
}
