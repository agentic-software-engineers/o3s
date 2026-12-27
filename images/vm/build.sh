#!/usr/bin/env bash
#
# NAME
#        build.sh — build the base image a home's VM boots from
#
# SYNOPSIS
#        build.sh <release-dir> <out-dir> <image>...
#
# DESCRIPTION
#        Boots the pinned Ubuntu cloud image under QEMU with a network, its software installed
#        by provision.sh from a payload disk, and sealed by seal.sh, which powers it off. Builds
#        for the host's architecture, amd64 or arm64, with KVM where the host offers it and
#        QEMU's emulation otherwise. The release dir holds o3s-linux-<arch>, checksums.txt and
#        install.sh, the files a bare machine installs o3s from. Each image is an archive docker
#        load reads, or the reference of a published image to pull: the cage and the images it
#        mounts its tools from. Writes the sparse raw disk, compressed with zstd, and its
#        checksum into the out dir as o3s-vm-<arch>.raw.zst and .sha256, and the packages the
#        image holds, each with its version, as o3s-vm-<arch>.packages.txt.
#
# SEE ALSO
#        provision.sh, seal.sh, check.sh, fetch.sh, internal/vm/versions.env, internal/vm/rootfs,
#        .github/workflows/vm-image.yaml

set -euo pipefail

# The disk's size, which a home's copy grows from at its first boot
DISK_SIZE=10G
# The UEFI firmware the arm64 build VM boots from, as Ubuntu's qemu-efi-aarch64 installs it
ARM64_FIRMWARE=/usr/share/AAVMF/AAVMF_CODE.fd
# The processor the arm64 build VM emulates, a named model with 48-bit physical addresses, which that firmware maps
# its memory with
ARM64_EMULATED_CPU=neoverse-n1
# How long the build VM may take from boot to power off, with KVM and under emulation
BUILD_TIMEOUT_KVM=40m
BUILD_TIMEOUT_TCG=150m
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
trap 'rm -rf "${work}"' EXIT
arch="$(dpkg --print-architecture)"
name="o3s-vm-${arch}.raw"
cloud_image="UBUNTU_IMAGE_${arch^^}"
cloud_image_sum="${cloud_image}_SHA256"

# Boot the build VM on the machine QEMU offers for the architecture, with the firmware the cloud image boots from
case "${arch}" in
amd64)
	qemu=(qemu-system-x86_64 -machine q35)
	emulated_cpu=max
	;;
arm64)
	qemu=(qemu-system-aarch64 -machine virt -drive "if=pflash,format=raw,readonly=on,file=${ARM64_FIRMWARE}")
	emulated_cpu=${ARM64_EMULATED_CPU}
	;;
*)
	echo "build.sh builds the image for amd64 and arm64, and this host is ${arch}" >&2
	exit 1
	;;
esac
# Run the build VM on the host's processor through KVM where the user holds it, and on QEMU's emulation otherwise
if [ -r /dev/kvm ] && [ -w /dev/kvm ]; then
	qemu+=(-accel kvm -cpu host)
	build_timeout=${BUILD_TIMEOUT_KVM}
else
	echo "build.sh builds under QEMU's emulation, which takes a few times longer than KVM" >&2
	qemu+=(-accel tcg -cpu "${emulated_cpu}")
	build_timeout=${BUILD_TIMEOUT_TCG}
fi

# Fetch the cloud image, checked against its digest, as a sparse raw disk at the image's size
fetch "${!cloud_image}" "${work}/cloud.img"
echo "${!cloud_image_sum}  ${work}/cloud.img" | sha256sum -c
qemu-img convert -f qcow2 -O raw "${work}/cloud.img" "${work}/${name}"
rm "${work}/cloud.img"
qemu-img resize -q -f raw "${work}/${name}" "${DISK_SIZE}"

# Gather what the build VM installs on a payload disk
mkdir -p "${work}/payload/release"
cp -R "${here}/rootfs" "${here}/fetch.sh" "${here}/o3s-seal.service" "${here}/provision.sh" "${here}/seal.sh" "${versions}" "${work}/payload/"
# Lay the guest files every VM carries over the image's own
cp -R "${here}/../../internal/vm/rootfs/." "${work}/payload/rootfs/"
# Carry the variables the cage's tools read the trust store by, for every command in the VM
cp "${here}/../../internal/home/stack/trust.env" "${work}/payload/"
cp "${release}/o3s-linux-${arch}" "${release}/checksums.txt" "${release}/install.sh" "${work}/payload/release/"
# Carry each image's archive, or the reference the VM pulls
mkdir -p "${work}/payload/images"
for image in "$@"; do
	if [ -f "${image}" ]; then
		cp "${image}" "${work}/payload/images/$(basename "${image}")"
	else
		echo "${image}" >> "${work}/payload/images.ref"
	fi
done
size_mb=$(($(du -sm "${work}/payload" | cut -f1) * 2 + 64))
mkfs.ext4 -q -F -L o3s-payload -d "${work}/payload" "${work}/payload.img" "${size_mb}M"
rm -rf "${work}/payload"

# Run the payload's provisioning at the build VM's first boot, its output on the build's port, powering off early where
# it stops
cat > "${work}/user-data" <<'SEED'
#cloud-config
runcmd:
  - [sh, -c, "mkdir -p /run/o3s-payload && mount -o ro LABEL=o3s-payload /run/o3s-payload && sh /run/o3s-payload/provision.sh > /dev/virtio-ports/o3s.build 2>&1 || systemctl poweroff"]
SEED
echo "instance-id: o3s-image-build" > "${work}/meta-data"
cloud-localds "${work}/seed.img" "${work}/user-data" "${work}/meta-data"

# Boot the build VM from its disk with a network until it powers itself off, its console and the port that carries the
# provisioning's output and the seal's mark each in a log of the build. The network card goes without a boot ROM, as
# the firmware boots the disk and the guest's kernel drives the card.
timeout "${build_timeout}" "${qemu[@]}" -smp "$(nproc)" -m "${O3S_BUILD_MEMORY:-8G}" \
	-display none -serial "file:${work}/console.log" \
	-chardev "file,id=build,path=${work}/build.log" -device virtio-serial -device virtserialport,chardev=build,name=o3s.build \
	-drive "file=${work}/${name},format=raw,if=virtio,discard=unmap" \
	-drive "file=${work}/seed.img,format=raw,if=virtio,readonly=on" \
	-drive "file=${work}/payload.img,format=raw,if=virtio,readonly=on" \
	-netdev user,id=net0 -device virtio-net-pci,netdev=net0,romfile= || true
# MEASURE: report the guest's memory samples and their peaks
mkdir -p "${out}"
grep '^o3s-mem' "${work}/build.log" > "${out}/guest-mem.log" || true
awk '{for(i=2;i<=NF;i++){split($i,kv,"=");if(kv[2]+0>p[kv[1]])p[kv[1]]=kv[2]+0}} END{for(k in p)print "guest peak " k "=" p[k] " MiB"}' "${out}/guest-mem.log" || true
grep -i 'out of memory\|oom' "${work}/console.log" | tail -n 5 || true
# Require the seal's mark, written once provisioning completes, and show the console and the provisioning's output to
# explain a build that stops early
if ! grep -q 'o3s-image: sealed' "${work}/build.log"; then
	tail -n 100 "${work}/console.log" "${work}/build.log"
	exit 1
fi

# Find the root filesystem among the image's partitions by its label
root_start=""
while read -r start; do
	# Take the partition whose filesystem carries the root's label
	if [ "$(blkid -p -O "$((start * 512))" -s LABEL -o value "${work}/${name}")" = "${ROOT_LABEL}" ]; then
		root_start=${start}
	fi
done < <(partx -g -o START "${work}/${name}")
test -n "${root_start}"

# List the packages the sealed image holds, each with its version, read from the package database on its root
# filesystem, so two builds compare by their lists
mkdir -p "${work}/dpkg" "${out}"
debugfs -R "dump /var/lib/dpkg/status ${work}/dpkg/status" "${work}/${name}?offset=$((root_start * 512))"
dpkg-query --admindir "${work}/dpkg" -W -f '${db:Status-Abbrev}${binary:Package}\t${Version}\n' |
	sed -n 's/^ii *//p' | sort > "${out}/o3s-vm-${arch}.packages.txt"
test -s "${out}/o3s-vm-${arch}.packages.txt"

# Compress the disk, its holes kept for the copy that unpacks it, and write its checksum
zstd -q -T0 -12 -f "${work}/${name}" -o "${out}/${name}.zst"
(cd "${out}" && sha256sum "${name}.zst" > "${name}.zst.sha256")
du -h --apparent-size "${work}/${name}"
du -h "${work}/${name}" "${out}/${name}.zst"
