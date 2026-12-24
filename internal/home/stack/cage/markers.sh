#!/usr/bin/env bash
#
# NAME
#        markers.sh — expose the allowlist's secret markers to every shell
#
# DESCRIPTION
#        Reads the secret names each credential-inject host the cage reaches binds, keeps the
#        names the host lists as holding a value, and writes a profile script pointing each such
#        variable at the marker, which the proxy swaps for the real token on egress.
#
# SEE ALSO
#        o3s.json, secrets.filled, start.sh

set -euo pipefail

die() { echo "[o3s] ERROR: $*" >&2; exit 1; }

# Read the allowlist and the host's list of the secrets that hold a value from the home mount, and expose the markers
# where every shell picks them up, each path open to a test that points it elsewhere
CONFIG_FILE="${O3S_CONFIG_FILE:-/home/ubuntu/o3s/o3s.json}"
FILLED_FILE="${O3S_FILLED_FILE:-/home/ubuntu/o3s/secrets.filled}"
PROFILE_FILE="${O3S_PROFILE_FILE:-/etc/profile.d/o3s-secrets.sh}"

# Collect the name of every secret each credential-inject host binds for the cage's own traffic, each once
ROWS="$(yq -p=json -o=tsv '[ .hosts[] | select((.neededBy.run // []) | length > 0) | .secrets // [] | .[] | .name ] | unique | .[] | [.]' "$CONFIG_FILE")" \
  || die "$CONFIG_FILE is not valid JSON, markers not updated"
SECRETS="$(printf '%s\n' "$ROWS" | grep -v '^$' || true)"

# Read a home whose host is yet to list the secrets as one where none holds a value
if [ ! -f "$FILLED_FILE" ]; then
  FILLED_FILE=/dev/null
fi

# Keep the names whose secret holds a value, so a tool without one turns to its own sign-in
SECRETS="$(printf '%s\n' "$SECRETS" | grep -Fx -f "$FILLED_FILE" || true)"

# Point each provider variable at the marker, which the proxy swaps for the real token on egress
{
  echo "# Generated from the home's policy on every container start"
  for name in $SECRETS; do
    echo "export $name=\"\$O3S_MARKER\""
  done
} > "$PROFILE_FILE"
