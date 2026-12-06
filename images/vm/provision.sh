#!/bin/sh
#
# NAME
#        provision.sh — install a home's software into the base image, inside the VM that builds it
#
# DESCRIPTION
#        Runs once as root in the build VM, from the payload disk build.sh attaches. Lays the
#        image's own files over the system, installs the pinned container engine and Sysbox,
#        the clock daemon and the vsock tool, loads or pulls the stack's images, installs o3s for
#        the VM's user from the release files, and masks the waits for a network. Then hands
#        the VM to seal.sh, which runs once cloud-init finishes.
#
# SEE ALSO
#        build.sh, seal.sh, rootfs, internal/vm/versions.env

set -eu

payload="$(cd "$(dirname "$0")" && pwd)"
export DEBIAN_FRONTEND=noninteractive

# The pinned releases, shared with the VM manager's template
. "${payload}/versions.env"

# Read the Ubuntu archive at its pinned moment, so every build installs the same packages, naming the moment on every
# source so the build stops at a source that lacks it
cp /etc/apt/sources.list.d/ubuntu.sources /root/ubuntu.sources
sed -i "/^Types:/a Snapshot: ${UBUNTU_SNAPSHOT}" /etc/apt/sources.list.d/ubuntu.sources

# Lay the image's own files over the system, owned by root
cp -R "${payload}/rootfs/." /
systemctl daemon-reload

# Install the pinned container engine through its pinned installer, checked against its checksum
curl -fsSLo /tmp/install-docker.sh "${DOCKER_INSTALL_URL}"
echo "${DOCKER_INSTALL_SHA256}  /tmp/install-docker.sh" | sha256sum -c
sh /tmp/install-docker.sh --version "${DOCKER_VERSION}"

# Install the pinned Sysbox runtime, checked against its checksum, which runs the cage in a user namespace of its own
apparmor_parser -r /etc/apparmor.d/fusermount3
deb="sysbox-ce_${SYSBOX_VERSION}.linux_$(dpkg --print-architecture).deb"
(cd /tmp && curl -fsSLO "https://github.com/nestybox/sysbox/releases/download/v${SYSBOX_VERSION}/${deb}" &&
	printf '%s  %s\n' "${SYSBOX_AMD64_SHA256}" "sysbox-ce_${SYSBOX_VERSION}.linux_amd64.deb" \
		"${SYSBOX_ARM64_SHA256}" "sysbox-ce_${SYSBOX_VERSION}.linux_arm64.deb" | sha256sum -c --ignore-missing)
apt-get install -y -q "/tmp/${deb}"

# Install the clock daemon and the tool that tells the host the system is up
apt-get install -y -q chrony socat
# Leave the clock to the hypervisor's, with the image's step rule in place of the stock one
sed -i 's/^\(server \|pool \|peer \|makestep \)/# &/' /etc/chrony/chrony.conf
rm -f /etc/chrony/sources.d/*.sources

# Load the images this build carries, and pull the published ones it names
for archive in "${payload}"/images/*.tar; do
	[ -f "${archive}" ] && docker load -i "${archive}"
done
if [ -f "${payload}/images.ref" ]; then
	while read -r ref; do docker pull "${ref}"; done < "${payload}/images.ref"
fi

# Install o3s for the VM's user from the release files, the way a bare machine installs it
sudo -u ubuntu -H env O3S_RELEASE_URL="file://${payload}/release" sh "${payload}/release/install.sh" --no-lima

# Let the boot reach its targets at once in a VM whose one link is loopback
systemctl mask systemd-networkd-wait-online.service NetworkManager-wait-online.service
systemctl enable o3s-forward.service o3s-ready.service

# Seal the image once cloud-init finishes this boot
systemd-run --no-block --unit=o3s-seal --property=After=cloud-final.service sh "${payload}/seal.sh"
