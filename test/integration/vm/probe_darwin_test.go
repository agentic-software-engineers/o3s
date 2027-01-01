//go:build integration

package vm_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

func note(format string, args ...any) {
	f, _ := os.OpenFile(os.Getenv("PROBE_OUT"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	defer f.Close()
	fmt.Fprintf(f, format+"\n", args...)
	fmt.Printf(format+"\n", args...)
}

var checkID string

func publish() {
	if checkID == "" {
		checkID = strings.TrimSpace(sh(`gh api "repos/$GITHUB_REPOSITORY/check-runs" -f name="stall-$PROBE_CPUS-$PROBE_LEG" -f head_sha="$GITHUB_SHA" -f status=in_progress --jq .id`))
	}
	sh(`gh api -X PATCH "repos/$GITHUB_REPOSITORY/check-runs/` + checkID + `" -f "output[title]=probe" -f "output[summary]=$(tail -c 60000 "$PROBE_OUT")" --silent`)
}

// patience is how long a look at the host may take, a debugger's first start included.
var patience = 90 * time.Second

func sh(script string) string {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", script)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out) + " (" + err.Error() + ")"
	}
	return string(out)
}

func TestProbeStall(t *testing.T) {
	cpus, _ := strconv.Atoi(os.Getenv("PROBE_CPUS"))
	minutes, _ := strconv.Atoi(os.Getenv("PROBE_MINUTES"))
	limit, _ := strconv.Atoi(os.Getenv("PROBE_STARTS"))
	end := time.Now().Add(time.Duration(minutes) * time.Minute)
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	d := aDriver(t)
	o3s := d.(vm.VZ).O3s
	name := fixture.VMName
	if err := d.Create(t.Context(), vm.Machine{Name: name, CPUs: cpus, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(paths.VMs(), name)
	serial := filepath.Join(dir, "serial.log")
	if os.Getenv("PROBE_LOAD") == "1" {
		n, _ := strconv.Atoi(strings.TrimSpace(sh("sysctl -n hw.ncpu")))
		for range n {
			load := exec.Command("yes")
			if err := load.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = load.Process.Kill(); _ = load.Wait() }()
		}
		disk := exec.Command("bash", "-c", `while :; do dd if=/dev/zero of="$0" bs=1m count=2048 2>/dev/null; done`, filepath.Join(t.TempDir(), "load"))
		disk.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := disk.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = syscall.Kill(-disk.Process.Pid, syscall.SIGKILL); _ = disk.Wait() }()
		note("load: %d busy processes and a writer", n)
	}
	var times []string
	starts, stalls := 0, 0
	for time.Now().Before(end) && stalls < 1 && starts < limit {
		starts++
		_ = os.Remove(serial)
		cmd := exec.Command(o3s, "vz-run", dir)
		var errs bytes.Buffer
		cmd.Stdout, cmd.Stderr = &errs, &errs
		cmd.WaitDelay = 5 * time.Second
		began := time.Now()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		size := func() int64 {
			i, err := os.Stat(serial)
			if err != nil {
				return 0
			}
			return i.Size()
		}
		for size() == 0 && time.Since(began) < 180*time.Second {
			time.Sleep(100 * time.Millisecond)
		}
		if size() > 0 {
			times = append(times, strconv.Itoa(int(time.Since(began).Seconds())))
			if starts == 1 {
				time.Sleep(20 * time.Second)
				b, _ := os.ReadFile(serial)
				note("FIRST CONSOLE\n%q", b[:min(len(b), 1800)])
			}
		} else {
			stalls++
			trail, _ := os.ReadFile(filepath.Join(dir, "vz.trail.log"))
			lines := strings.Split(string(trail), "\n")
			note("STALL at start %d after %s; stderr %q\ntrail:\n%s", starts, time.Since(began), errs.String(), strings.Join(lines[max(0, len(lines)-6):], "\n"))
			publish()
			note("cpu:\n%s", sh(`for i in 1 2 3; do ps -A -o pid,time,%cpu,comm | grep "Virtualization.VirtualMachine$"; sleep 8; done; uptime`))
			publish()
			note("sample:\n%s", sh(`p=$(ps -A -o pid,comm | awk '/Virtualization.VirtualMachine$/{print $1}' | head -1); sudo sample $p 4 -mayDie 2>&1 | grep -vE "^ *$" | head -120 | cut -c1-170`))
			publish()
			for size() == 0 && time.Since(began) < 4*time.Minute {
				time.Sleep(time.Second)
			}
			note("after %s the console holds %d bytes", time.Since(began), size())
		}
		note("start %d: first byte after %s, ending the VM", starts, time.Since(began).Round(time.Second))
		publish()
		_ = cmd.Process.Signal(syscall.SIGKILL)
		<-done
		left := sh(`for i in $(seq 50); do ps -A -o comm | grep -q "Virtualization.VirtualMachine$" || break; sleep 0.2; done; ps -A -o comm | grep -c "Virtualization.VirtualMachine$"; vm_stat | awk '/Pages free/{print "free pages",$3}'`)
		{
			note("start %d, stalls %d, VMs left and free memory: %s, seconds: %s", starts, stalls, strings.Join(strings.Fields(left), " "), strings.Join(times, " "))
		}
		{
			publish()
		}
	}
	note("TOTAL cpus=%d starts=%d stalls=%d seconds to first console byte: %s", cpus, starts, stalls, strings.Join(times, " "))
	publish()
}

func TestProbeUnits(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	d := aDriver(t)
	name := fixture.VMName
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	if err := d.Create(t.Context(), vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}); err != nil {
		t.Fatal(err)
	}
	for _, boot := range []string{"first", "second"} {
		began := time.Now()
		if err := d.Start(t.Context(), name); err != nil {
			b, _ := os.ReadFile(filepath.Join(paths.VMs(), name, "serial.log"))
			note("%s start: %v; console %d bytes", boot, err, len(b))
			return
		}
		note("== %s boot ready after %s", boot, time.Since(began).Round(time.Second))
		for _, c := range []string{
			"timeout 300 systemctl is-system-running --wait; systemd-analyze time; systemctl --failed --no-legend --plain --no-pager",
			"systemd-analyze blame --no-pager | head -40",
			"systemd-analyze critical-chain --no-pager o3s-ready.service | head -40",
			"for u in $(systemctl --failed --no-legend --plain --no-pager | awk '{print $1}'); do echo \"## $u\"; systemctl cat $u --no-pager; sudo journalctl -b -u $u --no-pager | tail -25; done",
			"ls -l /dev/ptp* /sys/class/ptp; cat /sys/class/ptp/*/clock_name; lsmod | grep -i ptp; systemd-detect-virt; nproc; cat /sys/devices/system/clocksource/clocksource0/current_clocksource; du -h /usr/lib/o3s/*",
			"sudo dmesg | grep -iE 'tsc|clocksource|apic|hypervisor|smp' | head -40",
		} {
			out, err := guest(t, d, name, "sh", "-c", c)
			note("-- %s: %v\n%s", c[:min(len(c), 50)], err, out)
		}
		if boot == "first" {
			out, err := guest(t, d, name, "sh", "-c", `sudo rm -f /etc/modules-load.d/o3s.conf; sudo mkdir -p /etc/systemd/system/chrony.service.d; printf '[Unit]\nWants=modprobe@ptp_kvm.service\nAfter=modprobe@ptp_kvm.service\nConditionPathExists=/dev/ptp0\n' | sudo tee /etc/systemd/system/chrony.service.d/override.conf; systemctl cat chrony.service | head -60; sync`)
			note("-- changed for the second boot: %v\n%s", err, out)
		}
		if err := d.Stop(t.Context(), name); err != nil {
			note("stop: %v", err)
			return
		}
	}
}

func TestProbeClock(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	d := aDriver(t)
	name := fixture.VMName
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	if err := d.Create(t.Context(), vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}); err != nil {
		t.Fatal(err)
	}
	run := func(label, c string) {
		out, err := guest(t, d, name, "sh", "-c", c)
		note("-- %s: %v\n%s", label, err, out)
	}
	measure := `cat /sys/devices/system/clocksource/clocksource0/current_clocksource; perl -MTime::HiRes=time -e '$n=200000; $a=time; time for 1..$n; printf "clock read %.2f us\n", (time-$a)/$n*1e6'; docker rmi -f $(docker images -q) >/dev/null 2>&1; docker builder prune -af >/dev/null 2>&1; sync; S=$(cat /proc/uptime | cut -d. -f1); sudo docker load -q -i /usr/lib/o3s/images.tar >/dev/null; E=$(cat /proc/uptime | cut -d. -f1); echo "docker load $((E-S)) s"; S=$(cat /proc/uptime | cut -d. -f1); head -c 300000000 /dev/zero | gzip -1 | gzip -dc | sha256sum >/dev/null; E=$(cat /proc/uptime | cut -d. -f1); echo "gzip and sha $((E-S)) s"`
	for _, boot := range []string{"plain", "tsc_early_khz"} {
		began := time.Now()
		if err := d.Start(t.Context(), name); err != nil {
			note("%s start: %v", boot, err)
			return
		}
		note("== %s boot ready after %s", boot, time.Since(began).Round(time.Second))
		run("clock", "cat /proc/cmdline; systemd-analyze time | head -1; cat /sys/devices/system/clocksource/clocksource0/available_clocksource; sudo dmesg | grep -iE 'tsc|clocksource|hpet|calibrat|Hypervisor' | tail -n +5 | head -40; grep -m1 'model name' /proc/cpuinfo; grep -m1 flags /proc/cpuinfo | tr ' ' '\n' | grep -iE 'tsc|hypervisor' | xargs")
		run("as booted", measure)
		run("again", measure)
		run("late messages", "sudo dmesg | tail -8")
		if boot == "plain" {
			run("change", `KHZ=`+strings.TrimSpace(sh("echo $(($(sysctl -n machdep.tsc.frequency)/1000))"))+`; echo "khz $KHZ"; printf 'GRUB_CMDLINE_LINUX="$GRUB_CMDLINE_LINUX tsc_early_khz='"$KHZ"' tsc=reliable"\n' | sudo tee /etc/default/grub.d/95-probe.cfg; sudo update-grub 2>&1 | tail -3; sync`)
		}
		if err := d.Stop(t.Context(), name); err != nil {
			note("stop: %v", err)
			return
		}
	}
}

var publishing sync.Mutex

func report() {
	publishing.Lock()
	defer publishing.Unlock()
	publish()
}

// TestProbePairs starts two VMs side by side again and again, one on a new disk each time and one on the same disk,
// and looks at the VM's process from the host where a start stays silent.
// look names the process of a VM through a debugger: where its processors execute and what its kernel logged.
func look(pid int) string {
	return sh(`v="$(ps -A -o ppid,pid,comm | awk '/Virtualization.VirtualMachine$/{print $2}')"
for p in $v; do echo "== $p"; sudo HV_REGS="$HV_REGS" TERM=dumb lldb -p $p --batch -o "command script import $PWD/rip.py" 2>&1 | grep -E "^RIP|^MEMORY|^LOG|^error" | cut -c1-260; done`)
}

// parameter puts a kernel parameter in the place of the guest's two unused consoles, in every copy of the boot
// loader's file on a VM's disk, so both kinds of VM differ in that one word alone.
func parameter(dir, kind string) string {
	old := []byte("console=tty1 console=ttyS0")
	word := map[string]string{"nocheck": "no_timer_check", "plain": "probe=plain"}[kind]
	if word == "" {
		return "left as it is"
	}
	put := append([]byte(word), bytes.Repeat([]byte(" "), len(old)-len(word))...)
	f, err := os.OpenFile(filepath.Join(dir, "disk.raw"), os.O_RDWR, 0)
	if err != nil {
		names, _ := filepath.Glob(filepath.Join(dir, "*"))
		return fmt.Sprint(err, names)
	}
	defer f.Close()
	const chunk = 16 << 20
	b := make([]byte, chunk+len(old))
	count := 0
	for at := int64(0); ; at += chunk {
		n, err := f.ReadAt(b, at)
		for from := 0; ; {
			i := bytes.Index(b[from:n], old)
			if i < 0 || from+i >= chunk {
				break
			}
			if _, err := f.WriteAt(put, at+int64(from+i)); err != nil {
				return err.Error()
			}
			count++
			from += i + len(old)
		}
		if err != nil {
			return fmt.Sprintf("%s in %d places", word, count)
		}
	}
}


func TestProbePairs(t *testing.T) {
	limit, _ := strconv.Atoi(os.Getenv("PROBE_STARTS"))
	minutes, _ := strconv.Atoi(os.Getenv("PROBE_MINUTES"))
	end := time.Now().Add(time.Duration(minutes) * time.Minute)
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	d := aDriver(t)
	o3s := d.(vm.VZ).O3s
	memory, _ := strconv.ParseInt(os.Getenv("PROBE_MEMORY"), 10, 64)
	t.Setenv("HV_REGS", strings.TrimSpace(sh(`d=$(mktemp -d); printf '#include <Hypervisor/hv.h>\n#include <stdio.h>\n#define P(r) printf("%%s=%%d ", #r, (int)HV_X86_##r)\nint main(void){P(RIP);P(RFLAGS);P(RSP);P(RAX);P(RDX);P(CS);P(CR3);P(IDT_BASE);return 0;}\n' > $d/r.c; cc -o $d/r $d/r.c >&2 && $d/r`)))
	patience = 240 * time.Second
	warm := time.Now()
	note("debugger: %s", sh(`sleep 300 & p=$!; sudo HV_REGS="$HV_REGS" TERM=dumb lldb -p $p --batch -o "command script import $PWD/rip.py" 2>&1 | tail -5 | cut -c1-200; kill $p`))
	note("debugger started in %s", time.Since(warm).Round(time.Second))
	report()
	note("registers: %s; %s", os.Getenv("HV_REGS"), sh("csrutil status"))
	note("host: %s", sh("sysctl -n hw.memsize hw.ncpu machdep.cpu.brand_string kern.hv_vmm_present | xargs; sw_vers -buildVersion"))
	watching, unwatch := context.WithCancel(context.Background())
	defer unwatch()
	go func() {
		// Publish the host's state every few seconds, so the last one before a freeze stays readable
		for watching.Err() == nil {
			note("%s %s", time.Now().UTC().Format("15:04:05"), strings.Join(strings.Fields(sh(`vm_stat | awk '/Pages (free|active|inactive|wired down|occupied by compressor)/{gsub("[.]","",$NF); printf "%s=%dM ", $2, $NF*4096/1048576} /Swapouts/{printf "swapouts=%s ", $2}'; sysctl -n kern.memorystatus_vm_pressure_level vm.loadavg | xargs; sysctl -n vm.swapusage | awk '{print "swap=" $6}'; ps -A -o pid,rss,time,comm | awk '/Virtualization.VirtualMachine$/{printf "vm%s=%dM,%s ", $1, $2/1024, $3}'`)), " "))
			report()
			time.Sleep(4 * time.Second)
		}
	}()
	var both sync.WaitGroup
	for _, kind := range strings.Fields(os.Getenv("PROBE_KINDS")) {
		both.Add(1)
		go func() {
			defer both.Done()
			name := fixture.VMName + "-" + kind
			m := vm.Machine{Name: name, CPUs: 2, Memory: memory, Disk: fixture.VMDisk, Data: fixture.VMData}
			dir := filepath.Join(paths.VMs(), name)
			serial := filepath.Join(dir, "serial.log")
			var times []string
			clean := 0
			for n := 1; n <= limit && time.Now().Before(end); n++ {
				if kind == "fresh" && n > 1 {
					_ = os.RemoveAll(dir)
				}
				if kind == "fresh" || n == 1 {
					if err := d.Create(context.Background(), m); err != nil {
						note("%s %d: create: %v", kind, n, err)
						return
					}
					note("%s: %s", kind, parameter(dir, kind))
				}
				_ = os.Remove(serial)
				cmd := exec.Command(o3s, "vz-run", dir)
				cmd.WaitDelay = 5 * time.Second
				began := time.Now()
				if err := cmd.Start(); err != nil {
					note("%s %d: start: %v", kind, n, err)
					return
				}
				done := make(chan struct{})
				go func() { _ = cmd.Wait(); close(done) }()
				size := func() int64 {
					i, err := os.Stat(serial)
					if err != nil {
						return 0
					}
					return i.Size()
				}
				for size() == 0 && time.Since(began) < 75*time.Second {
					time.Sleep(100 * time.Millisecond)
				}
				if size() == 0 {
					trail, _ := os.ReadFile(filepath.Join(dir, "vz.trail.log"))
					lines := strings.Split(string(trail), "\n")
					note("STALL %s start %d after %s\n%s", kind, n, time.Since(began), strings.Join(lines[max(0, len(lines)-6):], "\n"))
					report()
					note("look at pid %d:\n%s", cmd.Process.Pid, look(cmd.Process.Pid))
					report()
				} else {
					clean++
					if n == 1 {
						time.Sleep(4 * time.Second)
						b, _ := os.ReadFile(serial)
						for _, l := range strings.Split(string(b), "\n") {
							if strings.Contains(l, "ommand line") || strings.Contains(l, "TIMER") || strings.Contains(l, "Hypervisor") {
								note("%s console: %q", kind, l)
							}
						}
					}
					times = append(times, strconv.Itoa(int(time.Since(began).Seconds())))
				}
				_ = cmd.Process.Signal(syscall.SIGKILL)
				<-done
				time.Sleep(2 * time.Second)
				note("%s: %d starts, %d clean, seconds: %s", kind, n, clean, strings.Join(times, " "))
				report()
			}
			note("TOTAL %s clean=%d", kind, clean)
			report()
		}()
	}
	both.Wait()
}
