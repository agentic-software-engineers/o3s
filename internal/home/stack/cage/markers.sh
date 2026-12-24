#!/usr/bin/env bash
#
# NAME
#        markers.sh — expose the home's secret markers to every shell
#
# DESCRIPTION
#        Reads the names the host lists beside the allowlist, the secrets the cage's run binds
#        that hold a value, and writes a profile script pointing each such variable at the
#        marker, which the proxy swaps for the real token on egress.
#
# SEE ALSO
#        secrets.filled, start.sh

set -euo pipefail

# Read the host's list from the home mount and expose the markers where every shell picks them up, each path open to a
# test that points it elsewhere
FILLED_FILE="${O3S_FILLED_FILE:-/home/ubuntu/o3s/secrets.filled}"
PROFILE_FILE="${O3S_PROFILE_FILE:-/etc/profile.d/o3s-secrets.sh}"

# Read a home whose host is yet to list the secrets as one with none to expose
if [ ! -f "$FILLED_FILE" ]; then
  FILLED_FILE=/dev/null
fi

# Point each listed variable at the marker, which the proxy swaps for the real token on egress
{
  echo "# Generated from the home's policy on every container start"
  while IFS= read -r name; do
    # Write a line for every name the list holds
    if [ -n "$name" ]; then
      echo "export $name=\"\$O3S_MARKER\""
    fi
  done < "$FILLED_FILE"
} > "$PROFILE_FILE"
