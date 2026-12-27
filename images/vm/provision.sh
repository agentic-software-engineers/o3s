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
#        to seal.sh through o3s-seal.service, which runs it once cloud-init finishes.
#
# SEE ALSO
#        build.sh, fetch.sh, seal.sh, o3s-seal.service, rootfs, internal/vm/versions.env

set -eu

payload="$(cd "$(dirname "$0")" && pwd)"
export DEBIAN_FRONTEND=noninteractive

# MEASURE: sample the guest's memory every two seconds, used excluding cache, total less available, and cache, into a
# log the seal reports
while :; do
	awk '/^MemTotal:/{t=$2}/^MemFree:/{f=$2}/^Buffers:/{b=$2}/^Cached:/{c=$2}/^SReclaimable:/{r=$2}/^MemAvailable:/{a=$2}/^Shmem:/{h=$2}
		END{printf "o3s-mem used=%d notavail=%d cache=%d shmem=%d\n",(t-f-b-c-r)/1024,(t-a)/1024,(c+b+r)/1024,h/1024}' /proc/meminfo
	sleep 2
done >> /run/o3s-mem.log 2>&1 &

# The pinned releases the image builds from
. "${payload}/versions.env"
# The one download function, which retries a transient failure
. "${payload}/fetch.sh"

# Lay the image's own files over the system, owned by root
cp -R "${payload}/rootfs/." /
systemctl daemon-reload
# Boot with the kernel's command line the image's files add to
update-grub

# Put the guest's o3s on every command's path, so the cage's hooks and every command the host runs in the VM find it
ln -sf /home/ubuntu/.local/bin/o3s /usr/local/bin/o3s

# Give every command the host runs in the VM the variables the cage's tools read the system's trust store by
grep -v '^#' "${payload}/trust.env" >> /etc/environment

# Install the pinned container engine through its pinned installer, checked against its checksum
fetch "${DOCKER_INSTALL_URL}" /tmp/install-docker.sh
echo "${DOCKER_INSTALL_SHA256}  /tmp/install-docker.sh" | sha256sum -c
sh /tmp/install-docker.sh --version "${DOCKER_VERSION}"

# Install the pinned Sysbox runtime, checked against its checksum, which runs the cage in a user namespace of its own
apparmor_parser -r /etc/apparmor.d/fusermount3
deb="sysbox-ce_${SYSBOX_VERSION}.linux_$(dpkg --print-architecture).deb"
(cd /tmp && fetch "https://github.com/nestybox/sysbox/releases/download/v${SYSBOX_VERSION}/${deb}" "${deb}" &&
	printf '%s  %s\n' "${SYSBOX_AMD64_SHA256}" "sysbox-ce_${SYSBOX_VERSION}.linux_amd64.deb" \
		"${SYSBOX_ARM64_SHA256}" "sysbox-ce_${SYSBOX_VERSION}.linux_arm64.deb" | sha256sum -c --ignore-missing)
apt-get install -y -q "/tmp/${deb}"

# Install the clock daemon, the tool that tells the host the system is up, and the one that loads the capture's rules
apt-get install -y -q chrony nftables socat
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
sudo -u ubuntu -H env O3S_RELEASE_URL="file://${payload}/release" sh "${payload}/release/install.sh"

# Let the boot reach its targets at once in a VM whose links never reach a network
systemctl mask systemd-networkd-wait-online.service NetworkManager-wait-online.service
systemctl enable fstrim.timer o3s-capture.service o3s-clock.service o3s-forward.service o3s-images.service o3s-job-forward.service o3s-ready.service sshd-vsock.socket systemd-networkd.service

# Empty the stores of this build, whose folders the data disk takes over
systemctl stop docker.socket docker.service containerd.service sysbox.service
rm -rf /var/lib/containerd /var/lib/docker /var/lib/sysbox

# Mount the data disk, made and grown at boot, and keep the engine's, the runtime's and the home's data on it
cat >> /etc/fstab <<'FSTAB'
/dev/disk/o3s-data /var/lib/o3s-data ext4 defaults,noatime,nofail,x-systemd.makefs,x-systemd.growfs 0 2
/var/lib/o3s-data/containerd /var/lib/containerd none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/docker /var/lib/docker none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/home /home/ubuntu/o3s none bind,nofail,x-systemd.requires=o3s-data.service 0 0
/var/lib/o3s-data/sysbox /var/lib/sysbox none bind,nofail,x-systemd.requires=o3s-data.service 0 0
FSTAB

# Seal the image once cloud-init finishes this boot, through the unit that powers the VM off where the seal fails
cp "${payload}/o3s-seal.service" /run/systemd/system/
systemctl daemon-reload
systemctl start --no-block o3s-seal.service
