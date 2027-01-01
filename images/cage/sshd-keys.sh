#!/bin/sh
# NAME
#        sshd-keys.sh — make the cage's SSH host key once
#
# DESCRIPTION
#        Runs as root when the cage starts. Makes the cage's one ed25519 host key where sshd.conf names
#        it, in the folder the stack keeps in a volume of its own, only where that folder lacks it, so a
#        recreated cage shows the key the host pinned. The folder and the key stay root's alone.
#
# SEE ALSO
#        sshd.conf, sshd-stdio.sh, compose.yaml, start.sh
set -eu

KEY=/etc/ssh/o3s/ssh_host_ed25519_key

umask 077
install -d -m 0700 "$(dirname "$KEY")"
# Make the key where the folder lacks it, and keep the one it holds
if [ ! -e "$KEY" ]; then
  ssh-keygen -q -t ed25519 -N '' -C o3s-cage -f "$KEY"
fi
# Derive the public half from the key where a start ended before writing it, as the host reads that half
if [ ! -s "$KEY.pub" ]; then
  ssh-keygen -y -f "$KEY" > "$KEY.pub.new"
  mv "$KEY.pub.new" "$KEY.pub"
fi
