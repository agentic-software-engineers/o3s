//go:build e2e

// Package process_test covers the whole o3s stack raised straight on a real host, the way the editor raises it.
package process_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/size"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// A host whose kernel lost the cage's profile still raises a cage the kernel confines.
func TestTheCageIsConfinedAfterTheKernelLosesTheProfile(t *testing.T) {
	stacktest.AHostThatLostTheProfile(t)

	raised, err := stacktest.DevcontainerUp(t)

	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("DevcontainerUp() = %v, want the stack raised", err)
	}
	out, err := stacktest.ContainerExec(t, raised.ContainerID, "cat", "/proc/self/attr/current")
	// Stop when reading the confinement fails
	if err != nil {
		t.Fatalf("ContainerExec(cage, cat /proc/self/attr/current) = %v", err)
	}
	// Require the cage to run under its profile in enforce mode
	if got, want := strings.TrimSpace(out), "o3s-cage (enforce)"; got != want {
		t.Errorf("cage confinement = %q, want %q", got, want)
	}
}

// Left to the defaults, the cage shares the processors and memory of the host it shares a kernel with, within the
// process limit.
func TestTheCageSharesTheHostWithinThePidsLimit(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	out, err := exec.CommandContext(t.Context(), "docker", "inspect", "--format", "{{.HostConfig.NanoCpus}} {{.HostConfig.Memory}} {{.HostConfig.MemorySwap}} {{.HostConfig.PidsLimit}}", raised.ContainerID).Output()

	// Require no processor, memory or swap limit, and the process limit
	if want := fmt.Sprintf("0 0 0 %d", size.Pids); err != nil || strings.TrimSpace(string(out)) != want {
		t.Errorf("docker inspect of the cage's limits = %v, %q, want %q", err, out, want)
	}
}

// limits are the cage's limits as the stack renders them, its swap beside them, each empty where it stays unset.
type limits struct {
	CPUs    float64 `json:"cpus"`
	Memory  string  `json:"memory"`
	Pids    int     `json:"pids"`
	Memswap string  `json:"-"`
}

// The stack gives the cage the processors and memory a home sets, its swap held within that memory, and leaves each
// one a home leaves out unset.
func TestTheStackTakesTheLimitsAHomeSets(t *testing.T) {
	memory, _ := size.ParseMemory(fixture.CageMemory)
	memoryBytes := strconv.FormatInt(memory, 10)
	tests := []struct {
		name         string
		cpus, memory int64
		want         limits
	}{
		{"left out", 0, 0, limits{Pids: size.Pids}},
		{"set", fixture.CageCPUs, memory, limits{CPUs: fixture.CageCPUs, Memory: memoryBytes, Pids: size.Pids, Memswap: memoryBytes}},
	}
	// Render the stack with every home's limits
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("O3S_CPUS", strconv.FormatInt(tt.cpus, 10))
			t.Setenv("O3S_MEMORY", strconv.FormatInt(tt.memory, 10))

			out, err := stacktest.Compose(t, "config", "--format", "json")

			var rendered struct {
				Services map[string]struct {
					Deploy struct {
						Resources struct {
							Limits limits `json:"limits"`
						} `json:"resources"`
					} `json:"deploy"`
					MemswapLimit string `json:"memswap_limit"`
				} `json:"services"`
			}
			// Stop when the stack fails to render
			if err != nil || json.Unmarshal([]byte(out), &rendered) != nil {
				t.Fatalf("docker compose config = %v\n%s", err, out)
			}
			cage := rendered.Services["cage"]
			got := cage.Deploy.Resources.Limits
			got.Memswap = cage.MemswapLimit
			// Require the limits the home sets alone, the swap within the memory
			if got != tt.want {
				t.Errorf("cage limits = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// The cage drops NET_ADMIN, which leaves its routes, interfaces and firewall to the network it sits on.
func TestTheCageDropsNetAdmin(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	status, err := stacktest.ContainerExec(t, raised.ContainerID, "cat", "/proc/1/status")

	// Stop when reading the capabilities fails
	if err != nil {
		t.Fatalf("ContainerExec(cage, cat /proc/1/status) = %v", err)
	}
	held, err := stacktest.Holds(status, stacktest.CapNetAdmin)
	// Stop when the capability set stays unread
	if err != nil {
		t.Fatalf("Holds(cage status, CAP_NET_ADMIN) = %v", err)
	}
	// Require the cage to have dropped NET_ADMIN
	if held {
		t.Errorf("cage holds CAP_NET_ADMIN, want it dropped")
	}
}

// The cage holds the loopback alone, so the host's sockets are its one way out.
func TestTheCageHoldsTheLoopbackAlone(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	links, err := stacktest.ContainerExec(t, raised.ContainerID, "ls", "/sys/class/net")

	// Require the loopback as the cage's one interface
	if err != nil || strings.TrimSpace(links) != "lo" {
		t.Errorf("cage interfaces = %q, %v, want lo alone", links, err)
	}
}

// A direct connection from the cage to a public address stays refused, past any proxy.
func TestTheCageIsRefusedADirectConnection(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	_, err = stacktest.ContainerExec(t, raised.ContainerID, "curl", "--noproxy", "*", "--connect-timeout", "3", "-s", "-o", "/dev/null", "https://"+fixture.PublicAddress)

	// Require the connection refused
	if err == nil {
		t.Errorf("a direct connection from the cage to %s went through, want it refused", fixture.PublicAddress)
	}
}

// The cage reads the CPUs' thermal throttle counters as denied, as the runtime's mask would.
func TestTheCageDeniesTheThermalThrottleCounters(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	dir, err := stacktest.ContainerExec(t, raised.ContainerID, "sh", "-c", "ls -d /sys/devices/system/cpu/cpu*/thermal_throttle | head -n1")
	// Skip a host whose CPUs lack thermal throttle counters
	if err != nil || strings.TrimSpace(dir) == "" {
		t.Skipf("the host exposes no thermal_throttle folder: %v", err)
	}

	out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "sh", "-c", "cat "+strings.TrimSpace(dir)+"/*")

	// Require the counters to read as denied
	if err == nil {
		t.Errorf("cat %s/* as ubuntu = %q, want it denied", strings.TrimSpace(dir), out)
	}
}

// mountProcElsewhere mounts a procfs outside /proc from a fresh user, mount and pid namespace.
const mountProcElsewhere = "mkdir -p /tmp/p && unshare -Urmpf mount -t proc p /tmp/p"

// The dev user's mount of a procfs outside /proc is denied.
func TestTheDevUserIsDeniedAProcMountElsewhere(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "sh", "-c", mountProcElsewhere)

	// Require the mount to be denied
	if err == nil {
		t.Errorf("%s as ubuntu = %q, want it denied", mountProcElsewhere, out)
	}
}

// Root's mount of a procfs outside /proc is denied.
func TestRootIsDeniedAProcMountElsewhere(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	out, err := stacktest.ContainerExec(t, raised.ContainerID, "sh", "-c", mountProcElsewhere)

	// Require the mount to be denied
	if err == nil {
		t.Errorf("%s as root = %q, want it denied", mountProcElsewhere, out)
	}
}

// A procfs on another folder named proc keeps the masked files denied.
func TestAProcOnAnotherProcFolderKeepsTheMaskedFilesDenied(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	script := "mkdir -p /tmp/x/proc && unshare -Urmpf sh -c 'mount -t proc p /tmp/x/proc && cat /tmp/x/proc/timer_list'"

	out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "sh", "-c", script)

	// Require the masked file to read as denied
	if err == nil {
		t.Errorf("%s as ubuntu = %q, want the read denied", script, out)
	}
}

// The nested engine pulls an image through the cage's proxy, from a registry the firewall lets through.
func TestTheNestedEnginePullsThroughTheProxy(t *testing.T) {
	stacktest.ANestedEngine(t)
	// Let the registry and the store it hands layers out from through, as a home that pulls images does
	for _, host := range []string{fixture.ImageRegistry, fixture.LayerHost} {
		// Stop when the firewall keeps a host closed
		if _, err := stacktest.O3s(t, "firewall", "add", host, "--port", "443"); err != nil {
			t.Fatalf("Setup: o3s firewall add %s = %v", host, err)
		}
	}
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	dockerfile, err := os.ReadFile("testdata/pull/Dockerfile")
	// Stop when the Dockerfile fails to read
	if err != nil {
		t.Fatalf("Setup: read the Dockerfile = %v", err)
	}

	out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "sh", "-c",
		"for _ in $(seq 30); do docker info >/dev/null 2>&1 && break; sleep 1; done; echo "+
			base64.StdEncoding.EncodeToString(dockerfile)+" | base64 -d | docker build -q -")

	// Require the image the Dockerfile names pulled through the proxy
	if err != nil {
		t.Errorf("docker build of the pinned image in the cage = %q, %v, want the image pulled", out, err)
	}
}

// The nested engine runs a container, whose procfs it mounts under the profile.
func TestTheNestedEngineRunsAContainer(t *testing.T) {
	stacktest.ANestedEngine(t)
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	// Build a one-file image from the cage's static yq, so the container builds free of a registry
	if out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "sh", "-c", "for _ in $(seq 30); do docker info >/dev/null 2>&1 && break; sleep 1; done; tar -C /usr/local/bin -cf - yq | docker import - o3s-probe"); err != nil {
		t.Fatalf("Setup: import the probe image = %v\n%s", err, out)
	}

	out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "docker", "run", "--rm", "o3s-probe", "/yq", "--version")

	// Require the nested container to run
	if err != nil || !strings.Contains(out, "yq") {
		t.Errorf("docker run o3s-probe /yq --version = %q, %v, want yq's version", out, err)
	}
}
