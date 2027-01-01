#!/usr/bin/env bash
#
# NAME
#        build.sh — build the base image a home's VM boots from
#
# SYNOPSIS
#        build.sh <release-dir> <out-dir> <image>...
#
# DESCRIPTION
#        Runs as root on a host of the image's architecture, amd64 or arm64. Mounts the
#        pinned Ubuntu cloud image's filesystems from a loop device, grown to the disk's size,
#        and installs a home's software into them through provision.sh in a chroot, with no
#        VM booted. Then resets the image as a fresh machine through seal.sh and hands its
#        freed blocks back to the disk. The chroot runs in a mount and process namespace of
#        its own, so its mounts and processes end with it, and with a policy that keeps the
#        packages from starting their services. The release dir holds o3s-linux-<arch>,
#        checksums.txt and install.sh, the files a bare machine installs o3s from. Each image
#        is the reference of an image the host's container engine holds, or one it pulls: the
#        cage and the images it mounts its tools from. Writes the sparse raw disk, compressed
#        with zstd, and its checksum into the out dir as o3s-vm-<arch>.raw.zst and .sha256,
#        and the packages the image holds, each with its version, as
#        o3s-vm-<arch>.packages.txt.
#
#        Builds the way image builders that assemble a disk in a chroot do, such as OpenStack's
#        diskimage-builder, mkosi and debos.
#
# SEE ALSO
#        provision.sh, seal.sh, check.sh, fetch.sh, internal/vm/versions.env, internal/vm/rootfs,
#        .github/workflows/vm-image.yaml

set -euo pipefail

# The disk's size, which a home's copy grows from at its first boot
DISK_SIZE=10G
# The label of the root filesystem in Ubuntu's cloud images
ROOT_LABEL=cloudimg-rootfs

release="$(realpath "$1")"
out="$(realpath "$2")"
shift 2
here="$(cd "$(dirname "$0")" && pwd)"
# The pinned releases the image builds from
versions="${here}/../../internal/vm/versions.env"
# shellcheck source=../../internal/vm/versions.env
. "${versions}"
# The one download function, which retries a transient failure
# shellcheck source=fetch.sh
. "${here}/fetch.sh"
work="$(mktemp -d)"
loop=""
# Detach the image's loop device and drop the build's files
cleanup() {
	if [ -n "${loop}" ]; then
		losetup -d "${loop}"
	fi
	rm -rf "${work}"
}
trap cleanup EXIT
arch="$(dpkg --print-architecture)"
name="o3s-vm-${arch}.raw"
cloud_image="UBUNTU_IMAGE_${arch^^}"
cloud_image_sum="${cloud_image}_SHA256"

# Build for the architectures a home's VM runs on, each on a host of its own architecture
case "${arch}" in
amd64 | arm64) ;;
*)
	echo "build.sh builds the image for amd64 and arm64, and this host is ${arch}" >&2
	exit 1
	;;
esac

# Fetch the cloud image, checked against its digest, as a sparse raw disk at the image's size
fetch "${!cloud_image}" "${work}/cloud.img"
echo "${!cloud_image_sum}  ${work}/cloud.img" | sha256sum -c
qemu-img convert -f qcow2 -O raw "${work}/cloud.img" "${work}/${name}"
rm "${work}/cloud.img"
qemu-img resize -q -f raw "${work}/${name}" "${DISK_SIZE}"

# Gather what the chroot installs
payload="${work}/payload"
mkdir -p "${payload}/release"
cp -R "${here}/rootfs" "${here}/drivers.sh" "${here}/fetch.sh" "${here}/provision.sh" "${here}/seal.sh" "${versions}" "${payload}/"
# Lay the guest files every VM carries over the image's own
cp -R "${here}/../../internal/vm/rootfs/." "${payload}/rootfs/"
# Carry the variables the cage's tools read the trust store by, for every command in the VM
cp "${here}/../../internal/home/stack/trust.env" "${payload}/"
cp "${release}/o3s-linux-${arch}" "${release}/checksums.txt" "${release}/install.sh" "${payload}/release/"

# Keep the stack's images as one archive, saved by the host's engine, each listed by the name the stack runs it by. The
# archive keeps the index of an image pulled by digest, with the image's architecture alone inside, so the digest
# still names it once loaded
: > "${payload}/images.ref"
for ref in "$@"; do
	# Pull an image the host's engine lacks
	docker image inspect "${ref}" > /dev/null 2>&1 || docker pull --platform "linux/${arch}" "${ref}"
	# Name it by its tag as well, which an archive keeps where it drops the name of an image pinned by digest
	docker tag "${ref}" "${ref%@*}"
	echo "${ref}" >> "${payload}/images.ref"
done
test -s "${payload}/images.ref"
sed 's/@.*//' "${payload}/images.ref" | xargs docker save -o "${payload}/images.tar"

# Attach the disk with its partitions, and grow the root partition and its filesystem to the disk's size, as a home's
# first boot does
loop="$(losetup --find --show --partscan "${work}/${name}")"
udevadm settle
root_part="$(lsblk -nrpo NAME,LABEL "${loop}" | awk -v label="${ROOT_LABEL}" '$2 == label { print $1 }')"
test -n "${root_part}"
growpart "${loop}" "$(cat "/sys/class/block/$(basename "${root_part}")/partition")"
e2fsck -pf "${root_part}"
resize2fs "${root_part}"

# The partition of the image's loop device that holds the filesystem with the label
partition() {
	lsblk -nrpo NAME,LABEL "$1" | awk -v label="$2" '$2 == label { print $1 }'
}

# Provision and seal the image in a chroot, from the root's mount to its unmount, in the mount and process namespace
# the caller makes for it
in_image() {
	set -euo pipefail
	local loop="$1" root="$2" payload="$3" packages="$4" root_label="$5"

	# Mount the root, then each filesystem the image's fstab names by label, in the fstab's order
	mount "$(partition "${loop}" "${root_label}")" "${root}"
	while read -r spec dir type _; do
		# Take the image's own filesystems besides the root, and leave every other line
		case "${spec}:${dir}:${type}" in
		LABEL=*:/:* | LABEL=*:*:swap | \#*) ;;
		LABEL=*) mount "$(partition "${loop}" "${spec#LABEL=}")" "${root}${dir}" ;;
		esac
	done < "${root}/etc/fstab"

	# Give the chroot the host's devices and kernel interfaces, a /proc of its own process namespace and a /run of its
	# own
	mount --rbind /dev "${root}/dev"
	mount --make-rslave "${root}/dev"
	mount --rbind /sys "${root}/sys"
	mount --make-rslave "${root}/sys"
	mount -t proc proc "${root}/proc"
	mount -t tmpfs tmpfs "${root}/run"
	# Carry the payload in read-only, where provision.sh finds its files beside it
	mkdir -p "${root}/run/o3s-payload"
	mount --bind -o ro "${payload}" "${root}/run/o3s-payload"
	# Resolve names through the host's resolver, at the path under /run the image's resolv.conf links to
	resolv="$(chroot "${root}" readlink -m /etc/resolv.conf)"
	case "${resolv}" in
	/run/*) ;;
	*)
		echo "the image's /etc/resolv.conf resolves to ${resolv}, outside /run" >&2
		return 1
		;;
	esac
	mkdir -p "${root}$(dirname "${resolv}")"
	cp -L /etc/resolv.conf "${root}${resolv}"

	# Keep the packages from starting their services in the chroot, as Debian's policy-rc.d interface lets a build
	printf '#!/bin/sh\nexit 101\n' > "${root}/usr/sbin/policy-rc.d"
	chmod 755 "${root}/usr/sbin/policy-rc.d"
	chroot "${root}" /bin/sh /run/o3s-payload/provision.sh
	rm "${root}/usr/sbin/policy-rc.d"
	chroot "${root}" /bin/sh /run/o3s-payload/seal.sh

	# List the packages the sealed image holds, each with its version, so two builds compare by their lists
	dpkg-query --admindir "${root}/var/lib/dpkg" -W -f '${db:Status-Abbrev}${binary:Package}\t${Version}\n' |
		sed -n 's/^ii *//p' | sort > "${packages}"
	test -s "${packages}"

	# Hand the freed blocks of the image's filesystems back to the disk, so the image stays sparse, and unmount them
	findmnt -rno TARGET,SOURCE -R "${root}" | awk -v loop="${loop}" 'index($2, loop) == 1 { print $1 }' |
		xargs -r -n 1 fstrim -v
	umount -R "${root}"
}

mkdir -p "${work}/root" "${out}"
unshare --mount --pid --fork bash -c "$(declare -f partition in_image); in_image \"\$@\"" in_image \
	"${loop}" "${work}/root" "${payload}" "${out}/o3s-vm-${arch}.packages.txt" "${ROOT_LABEL}"
losetup -d "${loop}"
loop=""

# Compress the disk, its holes kept for the copy that unpacks it, and write its checksum
zstd -q -T0 -12 -f "${work}/${name}" -o "${out}/${name}.zst"
(cd "${out}" && sha256sum "${name}.zst" > "${name}.zst.sha256")
du -h --apparent-size "${work}/${name}"
du -h "${work}/${name}" "${out}/${name}.zst"
