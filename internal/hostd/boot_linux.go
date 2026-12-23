package hostd

import (
	"os"
	"strings"
)

// BootID names the machine's current boot, as the kernel draws a name once for every boot.
func BootID() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}
