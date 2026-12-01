#!/usr/bin/env bash
#
# NAME
#        build.sh — build the base image a home's VM boots from
#
# SYNOPSIS
#        build.sh <release-dir> <cage> <out-dir>
#
# DESCRIPTION
#        Boots the pinned Ubuntu cloud image under QEMU with a network, its software installed
#        by provision.sh from a payload disk, and sealed by seal.sh, which powers it off. The
#        release dir holds o3s-linux-amd64, checksums.txt and install.sh, the files a bare
#        machine installs o3s from. The cage is an image archive docker load reads, or the
#        reference of a published image to pull. Writes the sparse raw disk, compressed with
#        zstd, and its checksum into the out dir as o3s-vm-amd64.raw.zst and .sha256.
#
# SEE ALSO
#        provision.sh, seal.sh, check.sh, .github/workflows/vm-image.yaml

set -euo pipefail

# The cloud image the VM starts from, pinned by digest
IMAGE_URL=https://cloud-images.ubuntu.com/releases/resolute/release-20261016/ubuntu-26.04-server-cloudimg-amd64.img
IMAGE_SHA256=5645d0318ad21f643ebb1ac4567514620e9893380b07b0201fda163baa5b7eb5
# The disk's size, which a home's copy grows from at its first boot
DISK_SIZE=10G
# How long the build VM may take from boot to power off
BUILD_TIMEOUT=40m

release="$(realpath "$1")"
cage="$2"
out="$(realpath "$3")"
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
name=o3s-vm-amd64.raw

# Fetch the cloud image, checked against its digest, as a sparse raw disk at the image's size
curl -fsSLo "${work}/cloud.img" "${IMAGE_URL}"
echo "${IMAGE_SHA256}  ${work}/cloud.img" | sha256sum -c
qemu-img convert -f qcow2 -O raw "${work}/cloud.img" "${work}/${name}"
rm "${work}/cloud.img"
qemu-img resize -q -f raw "${work}/${name}" "${DISK_SIZE}"

# Gather what the build VM installs on a payload disk
mkdir -p "${work}/payload/release"
cp -R "${here}/rootfs" "${here}/provision.sh" "${here}/seal.sh" "${here}/sysbox.sha256" "${work}/payload/"
cp "${release}/o3s-linux-amd64" "${release}/checksums.txt" "${release}/install.sh" "${work}/payload/release/"
# Carry the cage image's archive, or the reference the VM pulls
if [ -f "${cage}" ]; then
	cp "${cage}" "${work}/payload/cage.tar"
else
	echo "${cage}" > "${work}/payload/cage.ref"
fi
size_mb=$(($(du -sm "${work}/payload" | cut -f1) * 2 + 64))
mkfs.ext4 -q -F -L o3s-payload -d "${work}/payload" "${work}/payload.img" "${size_mb}M"
rm -rf "${work}/payload"

# Run the payload's provisioning at the build VM's first boot, powering off early where it stops
cat > "${work}/user-data" <<'SEED'
#cloud-config
runcmd:
  - [sh, -c, "mkdir -p /run/o3s-payload && mount -o ro LABEL=o3s-payload /run/o3s-payload && sh /run/o3s-payload/provision.sh || systemctl poweroff"]
SEED
echo "instance-id: o3s-image-build" > "${work}/meta-data"
cloud-localds "${work}/seed.img" "${work}/user-data" "${work}/meta-data"

# Boot the build VM with a network until it powers itself off, its console in the build's log
timeout "${BUILD_TIMEOUT}" qemu-system-x86_64 -machine q35,accel=kvm -cpu host -smp "$(nproc)" -m 8G \
	-display none -serial "file:${work}/console.log" \
	-drive "file=${work}/${name},format=raw,if=virtio,discard=unmap" \
	-drive "file=${work}/seed.img,format=raw,if=virtio,readonly=on" \
	-drive "file=${work}/payload.img,format=raw,if=virtio,readonly=on" \
	-netdev user,id=net0 -device virtio-net-pci,netdev=net0 || true
# Require the seal's mark, written once provisioning completes, and show the console to explain a build that stops early
if ! grep -q 'o3s-image: sealed' "${work}/console.log"; then
	tail -n 200 "${work}/console.log"
	exit 1
fi

# Compress the disk, its holes kept for the copy that unpacks it, and write its checksum
mkdir -p "${out}"
zstd -q -T0 -12 -f "${work}/${name}" -o "${out}/${name}.zst"
(cd "${out}" && sha256sum "${name}.zst" > "${name}.zst.sha256")
du -h --apparent-size "${work}/${name}"
du -h "${work}/${name}" "${out}/${name}.zst"
