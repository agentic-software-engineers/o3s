#!/usr/bin/env bash
#
# NAME
#        markers.sh — expose the allowlist's secret markers to every shell
#
# DESCRIPTION
#        Reads the secret names each credential-inject host the cage reaches binds and writes a profile
#        script pointing that variable at the marker, which the proxy swaps for the real
#        token on egress.
#
# SEE ALSO
#        o3s.json, start.sh

set -euo pipefail

die() { echo "[o3s] ERROR: $*" >&2; exit 1; }

# Read the allowlist from the home mount and expose the markers where every shell picks them up,
# both paths open to a test that points them elsewhere
CONFIG_FILE="${O3S_CONFIG_FILE:-/home/ubuntu/o3s/o3s.json}"
PROFILE_FILE="${O3S_PROFILE_FILE:-/etc/profile.d/o3s-secrets.sh}"

# Collect the name of every secret each credential-inject host binds for the cage's own traffic, each once, apart from
# the sign-ins, whose tokens the host keeps
ROWS="$(yq -p=json -o=tsv '(.oauth // [] | map(.name)) as $signins | [ .hosts[] | select((.neededBy.run // []) | length > 0) | .secrets // [] | .[] | .name | select(. as $n | $signins | any_c(. == $n) | not) ] | unique | .[] | [.]' "$CONFIG_FILE")" \
  || die "$CONFIG_FILE is not valid JSON, markers not updated"
SECRETS="$(printf '%s\n' "$ROWS" | grep -v '^$' || true)"

# Point each provider variable at the marker, which the proxy swaps for the real token on egress
{
  echo "# Generated from the home's policy on every container start"
  for name in $SECRETS; do
    echo "export $name=\"\$O3S_MARKER\""
  done
} > "$PROFILE_FILE"
