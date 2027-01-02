#!/bin/sh
# NAME
#        sshd-keys.sh — make the cage's SSH host key once
#
# DESCRIPTION
#        Runs as root when the cage starts. Makes the cage's one ed25519 host key where sshd.conf names
#        it, in the folder the stack keeps in a volume of its own, only where that folder lacks it, so a
#        recreated cage shows the key the host pinned. The key and its own folder stay root's alone.
#
# SEE ALSO
#        sshd.conf, sshd-stdio.sh, compose.yaml, start.sh
set -eu

KEY=/etc/ssh/o3s/host/ssh_host_ed25519_key

umask 077
install -d -m 0755 "$(dirname "$(dirname "$KEY")")"
install -d -m 0700 "$(dirname "$KEY")"
rm -f "$KEY.pub.new"
# Finish a key whose start ended before its public half: derive that half from the key, and drop a key cut short, which
# the host never pinned, as it pins only what it reads from that half
if [ -e "$KEY" ] && [ ! -s "$KEY.pub" ]; then
  # Keep a key that yields its public half, and drop one that fails to
  if ssh-keygen -y -f "$KEY" > "$KEY.pub.new" 2>/dev/null; then
    mv "$KEY.pub.new" "$KEY.pub"
  else
    rm -f "$KEY" "$KEY.pub.new"
  fi
fi
# Make the key where the folder lacks it, and keep the one it holds
if [ ! -e "$KEY" ]; then
  ssh-keygen -q -t ed25519 -N '' -C o3s-cage -f "$KEY"
fi
