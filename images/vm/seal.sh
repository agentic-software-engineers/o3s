#!/bin/sh
#
# NAME
#        seal.sh — leave the base image as a fresh machine and power the build VM off
#
# DESCRIPTION
#        Runs once provision.sh finishes and cloud-init with it. Resets cloud-init, so every
#        home's first boot reads its own seed, along with the machine ID, the SSH host keys,
#        the network config of the build VM, the package caches and the logs. Then hands the
#        freed blocks back to the disk, so the image stays sparse, marks the console as sealed
#        and powers off.
#
# SEE ALSO
#        provision.sh, build.sh

set -eu

# Reset cloud-init with its logs and seed, and the machine ID every home makes afresh
cloud-init clean --logs --seed --machine-id
rm -f /etc/ssh/ssh_host_* /etc/netplan/50-cloud-init.yaml

# Let a home's VM read the archive as it stands, and drop the package caches and the files of this boot
mv /root/ubuntu.sources /etc/apt/sources.list.d/ubuntu.sources
apt-get clean
rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*
journalctl --rotate
journalctl --vacuum-time=1s

# Hand the freed blocks back, so the image stays sparse
fstrim -av

# Mark the build as sealed on the console build.sh reads, then power off
echo "o3s-image: sealed" > /dev/ttyS0
systemctl poweroff
