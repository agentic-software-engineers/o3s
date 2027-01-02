#!/usr/bin/env bash
#
# NAME
#        check.sh — boot the base image the way a home runs it and check what it holds
#
# SYNOPSIS
#        check.sh <image.raw.zst> <image-reference>...
#
# DESCRIPTION
#        Checks the image against its checksum, unpacks it and boots it in the pinned static
#        Cloud Hypervisor and firmware for the host's architecture, with an empty data disk, a
#        seed that names an SSH key and the hostname, and vsock as its one link to the host.
#        Waits for the ready line on the host's socket for the ready port, then checks that the
#        boot ends with every unit up, sshd over vsock with the socket systemd binds it to, the
#        links the guest lists, the data disk with the stores and the home on it, the drivers
#        every kernel reaches its disk by on each hypervisor, the container engine with Sysbox,
#        the clock against the hypervisor's, the stack's images, o3s and Sysbox coming up after a
#        start of its filesystem service times out. Prints each check's outcome and fails on any
#        failed check.
#
# SEE ALSO
#        build.sh, drivers.sh, fetch.sh, rootfs/etc/systemd/system/o3s-ready.service, internal/vm/versions.env

set -euo pipefail

# The pinned releases, Cloud Hypervisor and its firmware among them
# shellcheck source=../../internal/vm/versions.env
. "$(dirname "$0")/../../internal/vm/versions.env"
# The one download function, which retries a transient failure
# shellcheck source=fetch.sh
. "$(dirname "$0")/fetch.sh"
# The vsock port the image's ready unit writes to, as the unit names it
READY_PORT=$(sed -n 's/.*VSOCK-CONNECT:2:\([0-9]*\).*/\1/p' "$(dirname "$0")/rootfs/etc/systemd/system/o3s-ready.service")
# How long the VM may take from start to its ready line
READY_TIMEOUT=600
# The size of the data disk, which stays sparse
DATA_SIZE=100G

image="$(realpath "$1")"
shift
work="$(mktemp -d)"
sock="${work}/vsock.sock"
failed=0

# Stop the VM and the listener, keeping the console for a failed run
cleanup() {
	kill "${ch_pid:-}" "${ready_pid:-}" 2>/dev/null || true
	# Show the console where a check failed
	if [ "${failed}" -ne 0 ]; then
		tail -n 100 "${work}/console.log" || true
	fi
	rm -rf "${work}"
}
trap cleanup EXIT

# Run a named check and print its outcome, counting the failed ones
check() {
	local name=$1
	shift
	# Print the outcome either way, so every check lands in the log
	if "$@"; then
		echo "PASS ${name}"
	else
		echo "FAIL ${name}"
		failed=$((failed + 1))
	fi
}

# Run a command in the guest over SSH, through Cloud Hypervisor's vsock socket
guest() {
	timeout 60 ssh -i "${work}/key" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR \
		-o ProxyCommand="sh -c '{ printf \"CONNECT 22\\n\"; cat; } | socat - UNIX-CONNECT:${sock}'" ubuntu@home "$@"
}

# Fetch the hypervisor and its firmware for the host's architecture, checked against their pins
arch="$(dpkg --print-architecture)"
hypervisor="CLOUD_HYPERVISOR_${arch^^}"
hypervisor_sum="${hypervisor}_SHA256"
firmware="CLOUD_HYPERVISOR_FIRMWARE_${arch^^}"
firmware_sum="${firmware}_SHA256"
fetch "${!hypervisor}" "${work}/cloud-hypervisor"
fetch "${!firmware}" "${work}/firmware.fd"
printf '%s  %s\n' "${!hypervisor_sum}" "${work}/cloud-hypervisor" "${!firmware_sum}" "${work}/firmware.fd" | sha256sum -c
chmod +x "${work}/cloud-hypervisor"
# Name the serial port the hypervisor gives the architecture, which the image keeps as the system's console
case "${arch}" in
amd64) serial=ttyS0 ;;
arm64) serial=ttyAMA0 ;;
esac

# Unpack the image, checked against its checksum, into the sparse disk a home's copy is
(cd "$(dirname "${image}")" && sha256sum -c "$(basename "${image}").sha256")
zstd -q -d "${image}" -o "${work}/disk.raw"
# Make the empty data disk a home's VM starts with
truncate -s "${DATA_SIZE}" "${work}/data.raw"

# Write the seed a home's VM boots with, its SSH key and its hostname
ssh-keygen -q -t ed25519 -N '' -f "${work}/key"
cat > "${work}/user-data" <<SEED
#cloud-config
ssh_authorized_keys:
  - $(cat "${work}/key.pub")
SEED
printf 'instance-id: home\nlocal-hostname: home\n' > "${work}/meta-data"
cloud-localds "${work}/seed.img" "${work}/user-data" "${work}/meta-data"

# Listen for the ready line where the hypervisor carries the guest's connection to the ready port
socat -u "UNIX-LISTEN:${sock}_${READY_PORT}" "CREATE:${work}/ready" &
ready_pid=$!

# Boot the VM with vsock alone and the data disk known by its serial
start=${SECONDS}
"${work}/cloud-hypervisor" --cpus boot=2 --memory size=4G --firmware "${work}/firmware.fd" \
	--disk path="${work}/disk.raw",image_type=raw path="${work}/data.raw",image_type=raw,sparse=on,serial=o3s-data \
	path="${work}/seed.img",image_type=raw,readonly=on \
	--vsock cid=3,socket="${sock}" --serial file="${work}/console.log" \
	--console file="${work}/hvc0.log" > "${work}/ch.log" 2>&1 &
ch_pid=$!

# Wait for the ready line, or the time to run out
ready() {
	# Poll until the line arrives or the time runs out
	until grep -qx ready "${work}/ready" 2>/dev/null; do
		[ $((SECONDS - start)) -lt "${READY_TIMEOUT}" ] || return 1
		sleep 1
	done
}
check "the ready line reaches the host over vsock" ready
echo "boot to ready: $((SECONDS - start))s"

# Succeed where the boot ends with every unit up, and name the failed ones otherwise
every_unit_up() {
	guest systemctl is-system-running --wait && return
	guest systemctl --failed --no-legend --plain --no-pager
	return 1
}
check "every unit of the boot comes up" every_unit_up

# Succeed where the kernel's messages reach the virtio console's log
virtio_console_logs() {
	wc -c < "${work}/hvc0.log"
	head -n 5 "${work}/hvc0.log"
	guest "cat /proc/cmdline; sudo dmesg | grep -iE 'console|hvc'" || true
	[ -s "${work}/hvc0.log" ]
}
check "the kernel writes its console to the virtio console" virtio_console_logs
# Succeed where the architecture's serial port stays the system's console, the last one the guest lists
serial_is_the_console() {
	local consoles
	consoles="$(guest cat /sys/class/tty/console/active)"
	echo "${consoles}"
	[ "${consoles##* }" = "${serial}" ]
}
check "the serial port stays the system's console" serial_is_the_console

# Succeed where sshd answers the hypervisor's CONNECT handshake on port 22 with its banner
sshd_answers() {
	local answer
	answer="$(printf 'CONNECT 22\n' | timeout 20 socat -t 5 - "UNIX-CONNECT:${sock}")"
	echo "${answer}"
	grep -q '^OK ' <<< "${answer}" && grep -q '^SSH-2.0-' <<< "${answer}"
}
check "sshd answers over vsock" sshd_answers
check "systemd binds sshd to vsock" guest systemctl is-active sshd-vsock.socket
check "the image binds sshd to vsock on every hypervisor" \
	test "$(guest systemctl show -P FragmentPath sshd-vsock.socket)" = /etc/systemd/system/sshd-vsock.socket

# Succeed where the guest lists loopback as its one link with a device behind it
loopback_alone() {
	guest ip -o link
	[ "$(guest 'ls -d /sys/class/net/*/device 2>/dev/null | wc -l')" -eq 0 ] && guest test -d /sys/class/net/lo
}
check "the guest lists loopback alone" loopback_alone

# Succeed where the data disk holds an ext4 filesystem and each store and the home's folder are folders on it
data_disk() {
	local disk mounts want
	disk="$(guest readlink -f /dev/disk/o3s-data)"
	mounts="$(guest 'for p in /var/lib/o3s-data /var/lib/containerd /var/lib/docker /var/lib/sysbox /home/ubuntu/o3s; do findmnt -rn -o SOURCE,FSTYPE --target "$p"; done')"
	echo "${mounts}"
	want="$(printf '%s ext4\n' "${disk}" "${disk}[/containerd]" "${disk}[/docker]" "${disk}[/sysbox]" "${disk}[/home]")"
	[ "${mounts}" = "${want}" ]
}
check "the stores and the home live on the data disk" data_disk

# Succeed where the container engine answers and offers Sysbox
docker_sysbox() {
	local runtimes
	runtimes="$(guest "docker info --format '{{json .Runtimes}}'")"
	echo "${runtimes}"
	grep -q '"sysbox-runc"' <<< "${runtimes}"
}
check "docker info works with the sysbox-runc runtime" docker_sysbox

# Succeed where the clock daemon follows the hypervisor's clock, waiting a minute for its first samples
chrony_phc() {
	local until=$((SECONDS + 60))
	# Poll until the daemon names the hypervisor's clock as its reference or the time runs out
	until guest chronyc -n tracking | grep '^Reference ID.*(PHC0)'; do
		[ "${SECONDS}" -lt "${until}" ] || {
			guest chronyc -n sources
			return 1
		}
		sleep 5
	done
	guest chronyc -n tracking
}
check "chrony is synced to the PHC" chrony_phc

for ref in "$@"; do
	check "${ref} is present" guest docker image inspect --format '{{.Id}}' "${ref}"
done
check "every kernel reaches its disk on Hyper-V, Apple's virtualization and Cloud Hypervisor" \
	guest 'sudo sh -s' < "$(dirname "$0")/drivers.sh"
check "o3s runs for the VM's user" guest .local/bin/o3s --version
check "o3s is on every command's path" guest o3s --version
check "every command reads the system's trust store" guest 'test "${NODE_EXTRA_CA_CERTS}" = /etc/ssl/certs/ca-certificates.crt'
check "the image installs the proxy's CA into the trust store" guest systemctl cat o3s-trust.service
check "the engine notes the trust bundle it started with" guest 'test "$(cat /run/o3s-engine/ca.sum)" = "$(sha256sum < /etc/ssl/certs/ca-certificates.crt | cut -d " " -f 1)"'
check "a restart of the engine returns once it answers" guest 'test "$(systemctl show -P Type docker.service)" = notify'
check "the cage's sockets wait for it" guest test -S /run/o3s-cage/proxy.sock -a -S /run/o3s-cage/dns.sock -a -S /run/o3s-cage/agent.sock
check "a host job's sockets wait for it" guest test -S /run/o3s-job/proxy.sock -a -S /run/o3s-job/dns.sock
check "the host jobs' shares lie on the data disk for the VM's user" guest test -O /var/lib/o3s-data/jobs
check "the capture runs" guest systemctl is-active o3s-capture.service
check "the guest waits for the host's clock" guest systemctl is-active o3s-clock.service
check "the capture's rules are loaded" guest sudo nft list table ip o3s_capture
# Succeed where the guest holds one default route, through the capture's link
default_route_on_the_capture() {
	routes="$(guest ip route show default)"
	printf '%s\n' "${routes}"
	[ "$(printf '%s\n' "${routes}" | grep -c .)" -eq 1 ] && printf '%s\n' "${routes}" | grep -q '^default dev o3s0 '
}
check "the default route leads to the capture's link alone" default_route_on_the_capture
# Succeed where the datagrams the capture marks turn back in through loopback
marked_datagrams_route_locally() {
	rules="$(guest ip rule show fwmark 0x6f33)"
	routes="$(guest ip route show table 28467)"
	printf '%s\n%s\n' "${rules}" "${routes}"
	printf '%s\n' "${rules}" | grep -q 'lookup 28467' && printf '%s\n' "${routes}" | grep -q '^local default '
}
check "the datagrams the capture marks route locally" marked_datagrams_route_locally

# Succeed where the runtime comes up although the first start of its filesystem service outlasts the start timeout
sysbox_outlasts_a_failed_start() {
	guest sudo sh -s <<'GUEST'
set -eu
# Hold the filesystem service's next start past its start timeout, once, for this boot alone
mkdir -p /run/systemd/system/sysbox-fs.service.d
printf '%s\n' '[Service]' \
	'ExecStartPre=/bin/sh -c "[ -e /run/o3s-check-held ] || { touch /run/o3s-check-held; exec sleep 30; }"' \
	> /run/systemd/system/sysbox-fs.service.d/held.conf
systemctl daemon-reload
systemctl stop sysbox.service
systemctl start sysbox.service
rm /run/systemd/system/sysbox-fs.service.d/held.conf
systemctl daemon-reload
restarts="$(systemctl show --property NRestarts --value sysbox-fs.service)"
echo "sysbox-fs restarts: ${restarts}"
[ "${restarts}" -ge 1 ] && systemctl is-active sysbox.service
GUEST
}
check "sysbox comes up after a timed-out start of sysbox-fs" sysbox_outlasts_a_failed_start

# Succeed where nothing updates the system in place, so every fix comes with a new image and the running cage keeps
# its container engine and Sysbox
nothing_updates_in_place() {
	guest sh -s <<'GUEST'
for pkg in unattended-upgrades needrestart; do
	status="$(dpkg-query -W -f '${db:Status-Status}' "${pkg}" 2>/dev/null)"
	[ "${status:-not-installed}" = not-installed ] || { echo "${pkg} is ${status}"; exit 1; }
done
for unit in apt-daily.service apt-daily.timer apt-daily-upgrade.service apt-daily-upgrade.timer; do
	state="$(systemctl is-enabled "${unit}")"
	[ "${state}" = masked ] || { echo "${unit} is ${state}"; exit 1; }
done
GUEST
}
check "nothing updates the system in place" nothing_updates_in_place

# Succeed where apt holds every package that ships a unit of the container engine or Sysbox, which unattended-upgrades
# passes over, so an update never upgrades the stack under the running cage
updates_leave_the_stack_held() {
	guest sh <<'GUEST'
held="$(apt-mark showhold)"
for unit in containerd docker sysbox sysbox-fs sysbox-mgr; do
	pkgs="$(dpkg -S "systemd/system/${unit}.service" | cut -d: -f1 | sort -u)"
	[ -n "${pkgs}" ] || { echo "no package ships ${unit}.service"; exit 1; }
	for pkg in ${pkgs}; do
		echo "${held}" | grep -qx "${pkg}" || { echo "apt upgrades ${pkg}, which ships ${unit}.service"; exit 1; }
	done
done
GUEST
}
check "an update leaves the container engine and Sysbox at their pins" updates_leave_the_stack_held

# Fail the run where any check failed
[ "${failed}" -eq 0 ]
