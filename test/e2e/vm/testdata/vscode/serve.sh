#!/bin/sh
#
# NAME
#        serve.sh — start VS Code's server the way the editor's extensions start it
#
# SYNOPSIS
#        serve.sh <network> <commit> <token> <file>
#
# DESCRIPTION
#        Starts the server unpacked in ~/.vscode-server/bin/<commit> with the connection token,
#        waits for the line the extensions wait for, and prints the file below the home folder
#        that the server serves to a client holding the token. With the network "none" the
#        server runs in a network namespace that holds the loopback alone and listens on a
#        socket, which reaches across the namespace, as Remote - SSH starts it with
#        remote.SSH.remoteServerListenOnSocket. With "shared" it listens on a port of the
#        loopback, as Dev Containers starts it.
#
# SEE ALSO
#        ../../vm_test.go

set -eu

network="$1"
commit="$2"
token="$3"
file="$4"
data="${HOME}/.vscode-server"
log="${data}/.${commit}.log"

umask 077
printf '%s\n' "${token}" > "${data}/.${commit}.token"
set -- "${data}/bin/${commit}/bin/code-server" --start-server --host=127.0.0.1 --accept-server-license-terms \
  --telemetry-level off --server-data-dir "${data}" --connection-token-file "${data}/.${commit}.token"
# Run the server as this user in a network namespace of its own, on a socket that reaches across it
if [ "${network}" = none ]; then
  set -- sudo -n unshare --net -- setpriv --reuid="$(id -u)" --regid="$(id -g)" --init-groups env HOME="${HOME}" \
    "$@" --socket-path="${data}/.${commit}.sock"
# Run the server on a port the loopback picks
else
  set -- "$@" --port=0
fi
"$@" > "${log}" 2>&1 < /dev/null &

tries=0
# Wait for the line that names where the server listens
until at="$(sed -n 's/^Extension host agent listening on //p' "${log}")" && [ -n "${at}" ]; do
  # Give up on a server that stays silent, with what it printed
  if [ "${tries}" -ge 60 ]; then
    cat "${log}" >&2
    exit 1
  fi
  tries=$((tries + 1))
  sleep 1
done

resource="vscode-remote-resource?path=${HOME}/${file}&tkn=${token}"
# Ask over the socket the server names, or over its port
case "${at}" in
  /*) curl -fsS --unix-socket "${at}" "http://localhost/${resource}" ;;
  *) curl -fsS --noproxy '*' "http://127.0.0.1:${at}/${resource}" ;;
esac
