#!/bin/sh
#
# NAME
#        seal.sh â leave the base image as a fresh machine
#
# DESCRIPTION
#        Runs in the chroot once provision.sh finishes. Resets cloud-init, so every home's
#        first boot reads its own seed, along with the machine ID, the SSH host keys, the
#        package caches and the files of the build. build.sh then hands the freed blocks back
#        to the disk, so the image stays sparse.
#
# SEE ALSO
#        provision.sh, build.sh

set -eu

# Reset cloud-init with its logs and seed, and the machine ID every home makes afresh
cloud-init clean --logs --seed --machine-id
rm -f /etc/ssh/ssh_host_*

# Drop the package caches and the files of the build
apt-get clean
rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*
