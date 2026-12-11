#!/usr/bin/env bash
#
# NAME
#        check-stack.sh — hold the cage to the stack it was made from
#
# DESCRIPTION
#        Compares the digest of the stack the cage was made from with the home's stack as it
#        stands, the sums and the values for compose o3s wrote on its last start and the files
#        those sums cover, and stops the start where any of them moved, so the home's scripts run
#        with the images and values they ship with.
#
# SEE ALSO
#        start.sh, compose.yaml

set -euo pipefail

# The stack's folder, which holds the sums beside the files they cover
STACK_DIR="$(dirname "$0")/.."

# Stop the start and name the way to a cage made from the stack as it stands
changed() {
  echo "[o3s] ERROR: the stack changed since this cage was made, rebuild the cage" >&2
  exit 1
}

# Take a cage made before stacks carried a digest as one made from another stack
if [ -z "${O3S_STACK_DIGEST:-}" ]; then
  changed
fi

# Require the sums and the values of the stack the cage was made from, the digest's own value left out and the rest in
# byte order
if [ ! -f "$STACK_DIR/stack.sum" ] || [ ! -f "$STACK_DIR/.env" ] ||
  [ "$({ cat "$STACK_DIR/stack.sum"; sed '/^O3S_STACK_DIGEST=/d' "$STACK_DIR/.env" | LC_ALL=C sort; } | sha256sum | cut -d' ' -f1)" != "$O3S_STACK_DIGEST" ]; then
  changed
fi

# Require the files those sums cover that the cage runs with, the config left to the host that reads it, the one message
# above naming any that moved
if ! (cd "$STACK_DIR" && grep -v '  devcontainer\.json$' stack.sum | sha256sum --check --status --strict - >/dev/null 2>&1); then
  changed
fi
