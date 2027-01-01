#!/bin/sh
# NAME
#        sshd-stdio.sh — serve one SSH connection over standard input and output
#
# DESCRIPTION
#        Runs as root for each connection the editor's Remote-SSH route carries into the cage. Makes
#        the cage's host keys on the first connection, so every cage holds its own, and hands the
#        connection to OpenSSH's server in inetd mode, which leaves no port open in the cage.
#
# SEE ALSO
#        sshd.conf, Dockerfile
set -eu

# Make the host keys a cage lacks, with every word on stderr, as stdout carries the connection
ssh-keygen -A >&2
mkdir -p /run/sshd
exec /usr/sbin/sshd -i
