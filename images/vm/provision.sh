#!/bin/sh
#
# NAME
#        provision.sh — install a home's software into the base image, in the chroot that builds it
#
# DESCRIPTION
#        Runs once as root in the chroot build.sh mounts the image in, from the payload it
#        carries in beside this script, with no service started. Brings the cloud image's
#        packages up to the pinned snapshot of Ubuntu's archive, which every install of the build
#        reads and an apt run in the VM leaves for the live one. Lays the image's own files over
#        the system, makes every kernel's initrd for any machine, creates the VM's user the way
#        cloud-init creates it at a first boot, installs the pinned container engine and Sysbox,
#        held at their pins, the clock daemon and the vsock tool, leaves snapd and in-place
#        updates out, keeps the stack's images as one archive for a home's first boot, installs
#        o3s for the VM's user from the release files, enables the image's units and masks the
#        waits for a network. Then moves the engine's, the runtime's and the home's data onto the
#        data disk a home's VM attaches, with the stores of this build emptied.
#
# SEE ALSO
#        build.sh, drivers.sh, fetch.sh, seal.sh, rootfs, internal/vm/versions.env

set -eu

payload="$(cd "$(dirname "$0")" && pwd)"
export DEBIAN_FRONTEND=noninteractive

# The pinned releases the image builds from
. "${payload}/versions.env"
# The one download function, which retries a transient failure
. "${payload}/fetch.sh"

# Read Ubuntu's archive as the pinned snapshot for every install of this build, once a read of the live archive names
# the snapshot service its index points at, and bring the cloud image's packages up to it
apt-get update -q
printf 'APT::Snapshot "%s";\n' "${UBUNTU_SNAPSHOT}" > /etc/apt/apt.conf.d/50o3s-snapshot
apt-get update -q
apt-get full-upgrade -y -q

# Lay the image's own files over the system, owned by root
cp -R "${payload}/rootfs/." /
# Boot with the kernel's command line the image's files add to
update-grub
# Make every kernel's initrd again under the image's dracut config, for any machine rather than the build's, and check
# that each kernel reaches its disk on every hypervisor
dracut --regenerate-all --force
sh "${payload}/drivers.sh"

# Create the VM's user from the image's cloud-init config, as its module does at a first boot, so the user's files
# install into the user's home
cloud-init single --name cc_users_groups --frequency always

# Put the guest's o3s on every command's path, so the cage's hooks and every command the host runs in the VM find it
ln -sf /home/ubuntu/.local/bin/o3s /usr/local/bin/o3s

# Give every command the host runs in the VM the variables the cage's tools read the system's trust store by
grep -v '^#' "${payload}/trust.env" >> /etc/environment

# Install the pinned container engine through its pinned installer, checked against its checksum, which the image's
# units start at boot
fetch "${DOCKER_INSTALL_URL}" /tmp/install-docker.sh
echo "${DOCKER_INSTALL_SHA256}  /tmp/install-docker.sh" | sha256sum -c
sh /tmp/install-docker.sh --version "${DOCKER_VERSION}" --no-autostart

# Install the pinned Sysbox runtime, checked against its checksum, which runs the cage in a user namespace of its own
deb="sysbox-ce_${SYSBOX_VERSION}.linux_$(dpkg --print-architecture).deb"
(cd /tmp && fetch "https://github.com/nestybox/sysbox/releases/download/v${SYSBOX_VERSION}/${deb}" "${deb}" &&
	printf '%s  %s\n' "${SYSBOX_AMD64_SHA256}" "sysbox-ce_${SYSBOX_VERSION}.linux_amd64.deb" \
		"${SYSBOX_ARM64_SHA256}" "sysbox-ce_${SYSBOX_VERSION}.linux_arm64.deb" | sha256sum -c --ignore-missing)
apt-get install -y -q "/tmp/${deb}"
# Hold the container engine and Sysbox at the image's pins, which apt's upgrades pass over, so the stack moves with a
# new image alone and never under a running cage
apt-mark hold containerd.io docker-ce docker-ce-cli sysbox-ce

# Install the clock daemon, the tool that tells the host the system is up, and the one that loads the capture's rules
apt-get install -y -q chrony nftables socat
# Leave the clock to the hypervisor's, with the image's step rule in place of the stock one
sed -i 's/^\(server \|pool \|peer \|makestep \)/# &/' /etc/chrony/chrony.conf
rm -f /etc/chrony/sources.d/*.sources

# Leave snapd out, as the image runs no snaps, so a home's first boot does not wait on its seeding
apt-get purge -y -q snapd

# Leave every update to a new image, which the VM boots in place of its own: purge what upgrades the system and
# restarts its services in place, and mask the timers that fetch and install updates
apt-get purge -y -q unattended-upgrades needrestart
systemctl mask apt-daily.service apt-daily.timer apt-daily-upgrade.service apt-daily-upgrade.timer

# Keep the stack's images, which build.sh saved, as one archive with the names the stack runs them by, for the engine
# on a home's data disk to load
mkdir -p /usr/lib/o3s
cp "${payload}/images.tar" "${payload}/images.ref" /usr/lib/o3s/

# Install o3s for the VM's user from the release files, the way a bare machine installs it
sudo -u ubuntu -H env O3S_RELEASE_URL="file://${payload}/release" sh "${payload}/release/install.sh"

# Let the boot reach its targets at once in a VM whose links never reach a network
systemctl mask systemd-networkd-wait-online.service NetworkManager-wait-online.service
systemctl enable fstrim.timer o3s-capture.service o3s-clock.service o3s-forward.service o3s-images.service o3s-job-forward.service o3s-ready.service sshd-vsock.socket systemd-networkd.service

# Hand an apt run in the VM back to the live archive
rm /etc/apt/apt.conf.d/50o3s-snapshot

# Empty the stores of this build, whose folders the data disk takes over
rm -rf /var/lib/containerd /var/lib/docker /var/lib/sysbox

# Mount the data disk, made and grown at boot, and keep the engine's, the runtime's and the home's data on it
cat >> /etc/fstab <<'FSTAB'
/dev/disk/o3s-data /var/lib/o3s-data ext4 defaults,noatime,nofail,x-systemd.makefs,x-systemd.growfs 0 2
/var/lib/o3s-data/containerd /var/lib/containerd none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/docker /var/lib/docker none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/home /home/ubuntu/o3s none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/sysbox /var/lib/sysbox none bind,nofail,x-systemd.requires=o3s-data.service 0 0
FSTAB
