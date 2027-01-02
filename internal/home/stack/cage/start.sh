#!/usr/bin/env bash
#
# NAME
#        start.sh — bring the cage up with its bridge to the host's sockets
#
# DESCRIPTION
#        The cage container's command: makes the cage's SSH host key once, trusts this host's
#        proxy CA, exports the markers the host lists, hands the tools o3s's credential helpers,
#        hands every SSH session the cage's variables, keeps the editor's GitHub sign-in out of git
#        in the cage, leads the way out of the containers inside through the bridge where the
#        runtime allows it, then runs o3s-bridge, which carries the cage's proxy and DNS ports and
#        those containers' connections to the host's sockets for as long as the container runs.
#
# SEE ALSO
#        compose.yaml, environment.sh, helpers.sh, markers.sh, redirect.sh, vscode-settings.sh

set -euo pipefail

# This script's own directory, holding the helpers it calls
CAGE_DIR="$(dirname "$0")"

# Start on the stack the cage was made from alone
bash "$CAGE_DIR/check-stack.sh"

# Make the cage's SSH host key once, in the volume a recreated cage keeps, so the host's pin on it holds
/usr/local/libexec/o3s/sshd-keys.sh || echo "[o3s] WARNING: the editor's SSH route stays closed, since making the cage's SSH host key failed" >&2

# Trust this host's proxy CA
update-ca-certificates >/dev/null 2>&1 || true

# Export the markers the host lists
bash "$CAGE_DIR/markers.sh" || true

# Hand the tools o3s's credential helpers, which answer with the marker for the hosts whose binding names them
bash "$CAGE_DIR/helpers.sh" || echo "[o3s] WARNING: the cage's tools keep their own credential helpers, since handing them o3s's failed" >&2

# Hand every SSH session in the cage the variables the cage runs with
bash "$CAGE_DIR/environment.sh" || echo "[o3s] WARNING: the cage's SSH sessions run without its proxy and helpers, since writing their variables failed" >&2

# Keep the editor's GitHub sign-in out of git in the cage, in the settings its VS Code server reads for every window
runuser -u ubuntu -- bash "$CAGE_DIR/vscode-settings.sh" || echo "[o3s] WARNING: git in the cage may ask the editor's GitHub sign-in, since setting the cage's VS Code server failed" >&2

# Lead the way out of the containers inside through the bridge, where the runtime hands the cage its own network to manage
if [ "${O3S_RUNTIME:-runc}" = sysbox-runc ]; then
  bash "$CAGE_DIR/redirect.sh" || echo "[o3s] WARNING: the containers inside the cage keep to it, since their redirect failed" >&2
fi

# Carry the proxy and DNS ports to the host's sockets, holding the container open
exec /opt/o3s/o3s-bridge serve -sockets /run/o3s
