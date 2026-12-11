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
#        provision.sh, seal.sh, check.sh, internal/vm/versions.env, internal/vm/rootfs,
#        .github/workflows/vm-image.yaml

set -euo pipefail

# The disk's size, which a home's copy grows from at its first boot
DISK_SIZE=10G
# The UEFI firmware the arm64 build VM boots from, as Ubuntu's qemu-efi-aarch64 installs it
ARM64_FIRMWARE=/usr/share/AAVMF/AAVMF_CODE.fd
# How long the build VM may take from boot to power off, with KVM and under emulation
BUILD_TIMEOUT_KVM=40m
BUILD_TIMEOUT_TCG=12m
# The label of the root filesystem in Ubuntu's cloud images
ROOT_LABEL=cloudimg-rootfs

release="$(realpath "$1")"
out="$(realpath "$2")"
shift 2
here="$(cd "$(dirname "$0")" && pwd)"
# The pinned releases, which the VM manager's template reads as well
versions="${here}/../../internal/vm/versions.env"
# shellcheck source=../../internal/vm/versions.env
. "${versions}"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
arch="$(dpkg --print-architecture)"
name="o3s-vm-${arch}.raw"
cloud_image="UBUNTU_IMAGE_${arch^^}"
cloud_image_sum="${cloud_image}_SHA256"

# Boot the build VM on the machine QEMU offers for the architecture, with the firmware the cloud image boots from
case "${arch}" in
amd64) qemu=(qemu-system-x86_64 -machine q35) ;;
arm64) qemu=(qemu-system-aarch64 -machine virt -drive "if=pflash,format=raw,readonly=on,file=${ARM64_FIRMWARE}") ;;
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
	qemu+=(-accel tcg -cpu "${DIAG_CPU:-max}")
	build_timeout=${BUILD_TIMEOUT_TCG}
fi

# Fetch the cloud image, checked against its digest, as a sparse raw disk at the image's size
curl -fsSLo "${work}/cloud.img" "${!cloud_image}"
echo "${!cloud_image_sum}  ${work}/cloud.img" | sha256sum -c
qemu-img convert -f qcow2 -O raw "${work}/cloud.img" "${work}/${name}"
rm "${work}/cloud.img"
qemu-img resize -q -f raw "${work}/${name}" "${DISK_SIZE}"

# Gather what the build VM installs on a payload disk
mkdir -p "${work}/payload/release"
cp -R "${here}/rootfs" "${here}/o3s-seal.service" "${here}/provision.sh" "${here}/seal.sh" "${versions}" "${work}/payload/"
# Lay the guest files every VM carries, which the VM manager's template reads as well, over the image's own
cp -R "${here}/../../internal/vm/rootfs/." "${work}/payload/rootfs/"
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

# DIAG: variants
"${qemu[0]}" --version
diag_dev=()
serial_dev=(-device virtio-serial)
[ "${DIAG_SERIAL:-}" = mmio ] && serial_dev=(-device virtio-serial-device)
seed_dev=(-drive "file=${work}/seed.img,format=raw,if=virtio,readonly=on")
[ "${DIAG_SEED:-}" = scsi ] && seed_dev=(-drive "id=seed,if=none,file=${work}/seed.img,format=raw,readonly=on" -device virtio-scsi-pci,id=scsi0 -device scsi-cd,bus=scsi0.0,drive=seed)
if [ "${DIAG_VARS:-}" = 1 ]; then
	cp /usr/share/AAVMF/AAVMF_VARS.fd "${work}/vars.fd"
	diag_dev+=(-drive "if=pflash,format=raw,file=${work}/vars.fd")
fi
ls -la /usr/share/AAVMF/
partx -s "${work}/${name}" || true
grub_part=""
grub_path=""
while read -r start; do
	echo "=== partition at ${start}: $(blkid -p -O "$((start * 512))" -o export "${work}/${name}" | tr '\n' ' ')"
	for path in /boot/grub/grub.cfg /grub/grub.cfg /EFI/ubuntu/grub.cfg; do
		if debugfs -R "stat ${path}" "${work}/${name}?offset=$((start * 512))" > /dev/null 2>&1; then
			echo "=== ${path} at ${start}"
			debugfs -R "cat ${path}" "${work}/${name}?offset=$((start * 512))" 2>/dev/null | grep -n -E 'linux|terminal|serial|timeout|search|configfile' | head -20 || true
			if [ "${path}" != /EFI/ubuntu/grub.cfg ]; then grub_part=${start}; grub_path=${path}; fi
		fi
	done
done < <(partx -g -o START "${work}/${name}")
root_start=${grub_part}
debugfs -R "dump ${grub_path} ${work}/grub.cfg" "${work}/${name}?offset=$((root_start * 512))" || true
if [ "${DIAG_CONSOLE:-}" = grub ]; then
	sed -i 's/console=ttyS0/console=ttyAMA0/g' "${work}/grub.cfg"
	printf 'rm %s\nwrite %s %s\n' "${grub_path}" "${work}/grub.cfg" "${grub_path}" > "${work}/debugfs.cmd"
	debugfs -w -f "${work}/debugfs.cmd" "${work}/${name}?offset=$((root_start * 512))"
	debugfs -R "cat ${grub_path}" "${work}/${name}?offset=$((root_start * 512))" | grep -n 'linux' | head -5 || true
else
	diag_dev+=(-chardev "file,id=kernel,path=${work}/kernel.log" -device pci-serial,chardev=kernel)
fi
touch "${work}/kernel.log" "${work}/console.log" "${work}/build.log"
(while sleep 60; do echo "=== $(date -u +%T) kernel $(wc -c < "${work}/kernel.log") console $(wc -c < "${work}/console.log") build $(wc -c < "${work}/build.log")"; tail -n 4 "${work}/kernel.log" "${work}/console.log" "${work}/build.log" | tr -d '\r' | cut -c1-200; done) &
diag=$!
set -x

# Boot the build VM from its disk with a network until it powers itself off, its console and the port that carries the
# provisioning's output and the seal's mark each in a log of the build. The network card goes without a boot ROM, as
# the firmware boots the disk and the guest's kernel drives the card.
timeout "${build_timeout}" "${qemu[@]}" "${diag_dev[@]}" -smp "$(nproc)" -m 8G \
	-display none -serial "file:${work}/console.log" \
	-chardev "file,id=build,path=${work}/build.log" "${serial_dev[@]}" -device virtserialport,chardev=build,name=o3s.build \
	-drive "file=${work}/${name},format=raw,if=virtio,discard=unmap" \
	"${seed_dev[@]}" \
	-drive "file=${work}/payload.img,format=raw,if=virtio,readonly=on" \
	-netdev user,id=net0 -device virtio-net-pci,netdev=net0,romfile= || true
set +x
kill "${diag}" || true
echo "=== full kernel.log"; tr -d '\r' < "${work}/kernel.log" || true
echo "=== full console.log"; tr -d '\r' < "${work}/console.log" | cat -v || true
echo "=== full build.log"; cat "${work}/build.log" || true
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
