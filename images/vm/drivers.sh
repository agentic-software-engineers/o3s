#!/bin/sh
#
# NAME
#        drivers.sh — check that every kernel of the image reaches its disk on each hypervisor
#
# DESCRIPTION
#        Checks each kernel in /boot for the drivers of the disk a home's VM boots from: the
#        Hyper-V bus and its SCSI disk, which HCS gives the disk through, and the virtio PCI
#        transport and block device, which Apple's virtualization and Cloud Hypervisor give it
#        through. Each driver is built into the kernel or sits in its initrd. Names where it
#        finds each driver, so the build's log shows the initrd the image carries. Names every
#        missing driver and fails on any.
#
# SEE ALSO
#        provision.sh, check.sh, rootfs/etc/dracut.conf.d/o3s.conf

set -eu

missing=0
for image in /boot/vmlinuz-*; do
	kernel="${image#/boot/vmlinuz-}"
	# Name a kernel whose initrd fails to list, and check the next
	if ! initrd="$(lsinitrd "/boot/initrd.img-${kernel}")"; then
		echo "the kernel ${kernel} has no initrd at /boot/initrd.img-${kernel}" >&2
		missing=1
		continue
	fi
	# Name a kernel whose list of built-in drivers fails to read, and check the next
	if ! built="$(cat "/usr/lib/modules/${kernel}/modules.builtin")"; then
		echo "the kernel ${kernel} has no list of built-in drivers at /usr/lib/modules/${kernel}/modules.builtin" >&2
		missing=1
		continue
	fi
	for driver in hv_vmbus hv_storvsc virtio_pci virtio_blk; do
		case "${built}" in
		*"/${driver}.ko"*)
			echo "the kernel ${kernel} holds ${driver} built in"
			continue
			;;
		esac
		case "${initrd}" in
		*"/${driver}.ko"*) echo "the kernel ${kernel} holds ${driver} in its initrd" ;;
		*)
			echo "the kernel ${kernel} holds ${driver} neither built in nor in its initrd" >&2
			missing=1
			;;
		esac
	done
done
exit "${missing}"
