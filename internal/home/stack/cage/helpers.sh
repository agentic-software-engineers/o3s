#!/usr/bin/env bash
#
# NAME
#        helpers.sh — hand the cage's tools o3s's credential helpers
#
# DESCRIPTION
#        Links git's and docker's helpers and the job command from the tool volume onto the
#        path under the names their protocols and the cage's tools look for, and writes the
#        docker config helpers.env points docker at: the config docker kept so far and the
#        user's own, with o3s as the one credential store.
#
# SEE ALSO
#        helpers.env, o3s.json, start.sh

set -euo pipefail

# The folders the helpers come from and go to, docker's config folder and the user's own config, each open to a test
# that points it elsewhere
TOOLS_DIR="${O3S_TOOLS_DIR:-/opt/o3s}"
BIN_DIR="${O3S_BIN_DIR:-/usr/local/bin}"
DOCKER_DIR="${O3S_DOCKER_DIR:-/etc/o3s/docker}"
USER_DOCKER_CONFIG="${O3S_USER_DOCKER_CONFIG:-/home/ubuntu/.docker/config.json}"

# Put each helper on the path under its protocol's name, and the job command under its own
for name in git-credential-o3s docker-credential-o3s o3s-job; do
  ln -sfn "$TOOLS_DIR/$name" "$BIN_DIR/$name"
done

# Merge the config docker kept so far with the user's own, leave every token out, and name o3s as the one store
mkdir -p "$DOCKER_DIR"
CONFIG="$DOCKER_DIR/config.json"
SOURCES=()
# Take each config that holds keys, the one docker kept first so the user's own keys stand over it
for file in "$CONFIG" "$USER_DOCKER_CONFIG"; do
  [ -s "$file" ] && SOURCES+=("$file")
done
# Merge the configs that hold keys, and start one with the store alone otherwise
if [ "${#SOURCES[@]}" -gt 0 ]; then
  yq eval-all -p=json -o=json '. as $item ireduce ({}; . * $item) | del(.credHelpers, .auths[].auth, .auths[].identitytoken) | .credsStore = "o3s"' "${SOURCES[@]}" > "$CONFIG.new"
else
  echo '{"credsStore": "o3s"}' > "$CONFIG.new"
fi
mv "$CONFIG.new" "$CONFIG"

# Hand docker's folder to the cage's user where the start runs as root, since docker writes its state there
if [ "$(id -u)" = 0 ] && id ubuntu >/dev/null 2>&1; then
  chown -R ubuntu:ubuntu "$DOCKER_DIR"
fi
