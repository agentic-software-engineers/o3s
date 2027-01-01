#!/bin/sh
# NAME
#        sshd-stdio.sh — serve one SSH connection over standard input and output
#
# DESCRIPTION
#        Runs as root for each connection the editor's Remote-SSH route carries into the cage, and hands
#        it to OpenSSH's server in inetd mode, which leaves no port open in the cage. The server shows
#        the host key sshd-keys.sh made when the cage started.
#
# SEE ALSO
#        sshd.conf, sshd-keys.sh, Dockerfile
set -eu

mkdir -p /run/sshd
exec /usr/sbin/sshd -i
