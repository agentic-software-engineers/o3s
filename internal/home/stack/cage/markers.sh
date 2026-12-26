#!/usr/bin/env bash
#
# NAME
#        markers.sh — expose the home's secret markers to every shell
#
# DESCRIPTION
#        Reads the list the host writes beside the allowlist, the secrets the cage's run binds
#        that hold a value, each as NAME=marker, and writes a profile script that sets each
#        such variable to its own secret's marker, which the proxy swaps for that secret alone
#        on egress.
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

# Set each listed variable to its own secret's marker, which the proxy swaps for that secret alone on egress
{
  echo "# Generated from the home's policy on every container start"
  # Read every line whole, the last one too where it ends without a break, by the rule the host's reader holds
  while IFS= read -r line || [ -n "$line" ]; do
    # Write a line for every entry that pairs a variable's name with a marker, passing over any other line
    if [[ "$line" =~ ^([A-Z_][A-Z0-9_]*)=(o3s-[0-9a-f]{64})$ ]]; then
      echo "export ${BASH_REMATCH[1]}=\"${BASH_REMATCH[2]}\""
    fi
  done < "$FILLED_FILE"
} > "$PROFILE_FILE"
