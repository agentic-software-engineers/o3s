#!/bin/sh
# NAME
#        sshd-stdio.sh — serve one SSH connection over standard input and output
#
# DESCRIPTION
#        Runs as root for each connection the editor's Remote-SSH route carries into the cage, and hands
#        it to OpenSSH's server in inetd mode, which leaves no port open in the cage. The server shows
#        the host key sshd-keys.sh made when the cage started. Starts sshd-extensions.sh in a session
#        of its own, which installs the editor's extensions once the editor's server arrives.
#
# SEE ALSO
#        sshd.conf, sshd-extensions.sh, sshd-keys.sh, Dockerfile
set -eu

mkdir -p /run/sshd
# Install the editor's extensions as the cage's user, apart from the connection, holding none of its streams
setsid runuser -u ubuntu -- /usr/local/libexec/o3s/sshd-extensions.sh </dev/null >/dev/null 2>&1 &
exec /usr/sbin/sshd -i
