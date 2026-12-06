// Package size settles how much of a machine a home's VM and its cage may take.
package size

// most is the largest number of processors a home's VM or its cage takes.
const most = 4

// VMCPUs is how many processors a home's VM gets on a host: as many as the host offers, up to the most a home takes,
// leaving the host one of its own.
func VMCPUs(host int) int { return max(1, min(most, host-1)) }

// CageCPUs is the cage's processor limit on the machine its stack runs on: the machine's processors up to the most a
// home takes, a limit the machine can grant.
func CageCPUs(machine int) int { return min(most, machine) }
