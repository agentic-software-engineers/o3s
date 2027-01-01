#!/bin/sh
# NAME
#        sshd-authorize.sh — let the cage accept one more key the user logs in with, or take it out again
#
# SYNOPSIS
#        sshd-authorize.sh < user.pub > host.pub
#        sshd-authorize.sh --remove < user.pub
#
# DESCRIPTION
#        Runs as root, over the engine, when the user hands the cage the key of the machine their VS
#        Code runs on. Takes exactly one line from standard input, its carriage returns dropped, as
#        Windows PowerShell ends its lines with them, that holds one public key of an allowed type
#        alone, with neither options nor a private key, keeps its type and key, without the comment,
#        once, through a file of the run's own, in the file beside the host's own login key, which
#        sshd.conf reads too and root alone writes, and prints the public half of the host key
#        sshd-keys.sh made, which the user pins. With --remove it takes the key out again. Both pass
#        where the key stands as asked already, and both keep the host's own login key as sshd-pair.sh
#        wrote it. Fails, and keeps the keys sshd accepts as they were, on any other input or where the
#        cage lacks its host key.
#
# SEE ALSO
#        sshd.conf, sshd-keys.sh, sshd-pair.sh, sshd-stdio.sh
set -eu

DIR=/etc/ssh/o3s
ADDED="$DIR/authorized_keys.added"

fail() {
  echo "sshd-authorize: $*" >&2
  exit 1
}

remove=
# Take the one flag that takes the key out again, and nothing else
case "${1-}" in
  --remove) remove=1 ;;
  "") ;;
  *) fail "usage: sshd-authorize.sh [--remove] < key.pub" ;;
esac

# Take the line as Windows PowerShell sends it too, whose lines end in a carriage return
input="$(cat | tr -d '\r')"
newline='
'
# Refuse a private key, and take one line alone otherwise
case "$input" in
  *"PRIVATE KEY"*) fail "standard input holds a private key, hand the cage the public one" ;;
  "" | *"$newline"*) fail "standard input holds more or less than one line" ;;
esac
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
printf '%s\n' "$input" > "$tmp"
# Refuse a line ssh-keygen reads as a private key
if ssh-keygen -y -P '' -f "$tmp" >/dev/null 2>&1; then
  fail "standard input holds a private key, hand the cage the public one"
fi
set -f
# shellcheck disable=SC2086 # the line splits into its fields on purpose
set -- $input
set +f
# Take a type and a key at least
if [ $# -lt 2 ]; then
  fail "standard input holds no public key"
fi
# Take a key of an allowed type in the first field, which leaves no room for options
case "$1" in
  ssh-ed25519 | sk-ssh-ed25519@openssh.com | ecdsa-sha2-nistp256 | ecdsa-sha2-nistp384 | ecdsa-sha2-nistp521 | sk-ecdsa-sha2-nistp256@openssh.com | ssh-rsa) ;;
  *) fail "standard input holds no public key of an allowed type" ;;
esac
key="$1 $2"
# Take a key ssh-keygen reads as one public key
if ! printf '%s\n' "$key" | ssh-keygen -l -f - >/dev/null 2>&1; then
  fail "standard input holds no public key"
fi
# Hand back nothing where the cage lacks the host key the user pins
if [ -z "$remove" ] && [ ! -s "$DIR/host/ssh_host_ed25519_key.pub" ]; then
  fail "the cage lacks its host key"
fi
umask 022
touch "$ADDED"
# Take the key out again where the user asks for it, through a file of this run's own
if [ -n "$remove" ]; then
  new="$(mktemp "$ADDED.XXXXXX")"
  grep -vxF -- "$key" "$ADDED" > "$new" || true
  chmod 0644 "$new"
  mv "$new" "$ADDED"
  exit 0
fi
# Add the key once, through a file of this run's own
if ! grep -qxF -- "$key" "$ADDED"; then
  new="$(mktemp "$ADDED.XXXXXX")"
  { cat "$ADDED"; printf '%s\n' "$key"; } > "$new"
  chmod 0644 "$new"
  mv "$new" "$ADDED"
fi
cat "$DIR/host/ssh_host_ed25519_key.pub"
