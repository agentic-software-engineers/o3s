#!/bin/sh
#
# NAME
#        provision.sh — install a home's software into the base image, inside the VM that builds it
#
# DESCRIPTION
#        Runs once as root in the build VM, from the payload disk build.sh attaches. Lays the
#        image's own files over the system, installs the pinned container engine and Sysbox,
#        the clock daemon and the vsock tool, keeps the stack's images as one archive for a
#        home's first boot, installs o3s for the VM's user from the release files, and masks the
#        waits for a network. Then moves the engine's, the runtime's and the home's data onto the
#        data disk a home's VM attaches, with the stores of this build emptied, and hands the VM
#        to seal.sh, which runs once cloud-init finishes.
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

# Load the images this build carries and pull the published ones it names, listing each by the name the stack runs it by
mkdir -p /usr/lib/o3s
: > /usr/lib/o3s/images.ref
# Load each archive the build carries
for archive in "${payload}"/images/*.tar; do
	# Pass over the pattern itself where the build carries no archive
	[ -f "${archive}" ] || continue
	docker load -i "${archive}" > /tmp/loaded
	sed -n 's/^Loaded image: //p' /tmp/loaded >> /usr/lib/o3s/images.ref
done
# Pull the published images where the build names them
if [ -f "${payload}/images.ref" ]; then
	# Pull each image by its reference
	while read -r ref; do docker pull "${ref}"; done < "${payload}/images.ref"
	cat "${payload}/images.ref" >> /usr/lib/o3s/images.ref
fi
test -s /usr/lib/o3s/images.ref

# Name each image by its tag as well, which an archive keeps where it drops the name of an image pinned by digest
while read -r ref; do docker tag "${ref}" "${ref%@*}"; done < /usr/lib/o3s/images.ref
# Keep the images as one archive under those names, for the engine on a home's data disk to load
sed 's/@.*//' /usr/lib/o3s/images.ref | xargs docker save -o /usr/lib/o3s/images.tar

# Install o3s for the VM's user from the release files, the way a bare machine installs it
sudo -u ubuntu -H env O3S_RELEASE_URL="file://${payload}/release" sh "${payload}/release/install.sh" --no-lima

# Let the boot reach its targets at once in a VM whose one link is loopback
systemctl mask systemd-networkd-wait-online.service NetworkManager-wait-online.service
systemctl enable fstrim.timer o3s-forward.service o3s-images.service o3s-ready.service

# Empty the stores of this build, whose folders the data disk takes over
systemctl stop docker.socket docker.service containerd.service sysbox.service
rm -rf /var/lib/containerd /var/lib/docker /var/lib/sysbox

# Mount the data disk, made and grown at boot, and keep the engine's, the runtime's and the home's data on it
cat >> /etc/fstab <<'FSTAB'
/dev/disk/by-id/virtio-o3s-data /var/lib/o3s-data ext4 defaults,noatime,nofail,x-systemd.makefs,x-systemd.growfs 0 2
/var/lib/o3s-data/containerd /var/lib/containerd none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/docker /var/lib/docker none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/home /home/ubuntu/o3s none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/sysbox /var/lib/sysbox none bind,nofail,x-systemd.requires=o3s-data.service 0 0
FSTAB

# Seal the image once cloud-init finishes this boot
systemd-run --no-block --unit=o3s-seal --property=After=cloud-final.service \
	--property=StandardOutput=file:/dev/virtio-ports/o3s.build --property=StandardError=inherit sh "${payload}/seal.sh"
