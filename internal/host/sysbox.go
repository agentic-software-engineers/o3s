package host

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// SysboxUnits are the system units of Sysbox that hold the state of the containers it runs, which a restart of
// either leaves behind.
var SysboxUnits = []string{"sysbox-fs.service", "sysbox-mgr.service"}

// NeedrestartDropInPath is where needrestart reads the drop-in that keeps the container engine and Sysbox out of its
// restarts, below the system's root.
const NeedrestartDropInPath = "etc/needrestart/conf.d/o3s.conf"

// NeedrestartDropIn keeps the container engine and Sysbox out of the restarts needrestart makes after an update of
// their libraries, the drop-in the VM image carries and a host's admin adds.
const NeedrestartDropIn = "" +
	"# Keep the container engine and Sysbox out of the restarts needrestart makes after an update " +
	"of their libraries, as a\n" +
	"# restart under the running cage leaves sysbox-fs without the cage's state. " +
	"They take the update at the VM's next boot\n" +
	"$nrconf{override_rc}{qr(^containerd)} = 0;\n" +
	"$nrconf{override_rc}{qr(^docker)} = 0;\n" +
	"$nrconf{override_rc}{qr(^sysbox)} = 0;\n"

// SysboxStarted reads when Sysbox last started on this host, the later start of its units as the system's service
// manager names them, and the zero time where neither has started.
func SysboxStarted(ctx context.Context) (time.Time, error) {
	args := append([]string{"show", "--property=ActiveEnterTimestamp", "--timestamp=unix"}, SysboxUnits...)
	out, err := exec.CommandContext(ctx, "systemctl", args...).Output()
	// Hand back a service manager that fails to answer
	if err != nil {
		return time.Time{}, fmt.Errorf("systemctl show %s: %w", strings.Join(SysboxUnits, " "), err)
	}
	var latest time.Time
	// Take the later start among the units that started
	for field := range strings.FieldsSeq(string(out)) {
		value, ok := strings.CutPrefix(field, "ActiveEnterTimestamp=@")
		// Pass over a unit that has yet to start
		if !ok {
			continue
		}
		seconds, err := strconv.ParseInt(value, 10, 64)
		// Hand back a start in another form
		if err != nil {
			return time.Time{}, fmt.Errorf("systemctl show %s: start %q: %w", strings.Join(SysboxUnits, " "), value, err)
		}
		// Keep the later start
		if start := time.Unix(seconds, 0); start.After(latest) {
			latest = start
		}
	}
	return latest, nil
}
