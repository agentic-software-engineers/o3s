#!/bin/sh
# NAME
#        sshd-pair.sh — take the host's login key for the cage, and hand back the cage's host key
#
# SYNOPSIS
#        sshd-pair.sh < login.pub > host.pub
#
# DESCRIPTION
#        Runs as root, over the engine, when o3s writes the SSH entry of a home's cage. Takes the one
#        public key the cage's user logs in with from standard input, keeps it where sshd.conf reads it,
#        in a file root alone writes and the cage's user reads, since sshd reads it as that user, and
#        prints the public half of the host key sshd-keys.sh made, which the host pins. Fails, and keeps
#        the key sshd accepts as it was, where the input holds no public key or the cage lacks its host
#        key.
#
# SEE ALSO
#        sshd.conf, sshd-authorize.sh, sshd-keys.sh, sshd-stdio.sh
set -eu

DIR=/etc/ssh/o3s

key="$(head -n 1)"
# Take a line that holds one public key alone
if ! printf '%s\n' "$key" | ssh-keygen -l -f - >/dev/null 2>&1; then
  echo "sshd-pair: standard input holds no public key" >&2
  exit 1
fi
# Hand back nothing where the cage lacks the host key the host pins
if [ ! -s "$DIR/host/ssh_host_ed25519_key.pub" ]; then
  echo "sshd-pair: the cage lacks its host key" >&2
  exit 1
fi
umask 022
printf '%s\n' "$key" > "$DIR/authorized_keys.new"
mv "$DIR/authorized_keys.new" "$DIR/authorized_keys"
cat "$DIR/host/ssh_host_ed25519_key.pub"
