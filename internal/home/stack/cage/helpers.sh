#!/usr/bin/env bash
#
# NAME
#        helpers.sh — hand the cage's tools o3s's credential helpers
#
# DESCRIPTION
#        Links git's and docker's helpers from the tool volume onto the path under the names
#        their protocols look for, has the bridge write npm's and pip's credentials for each
#        bound registry, and names o3s as the credential store of docker's config, keeping the
#        rest of that config.
#
# SEE ALSO
#        helpers.env, o3s.json, start.sh

set -euo pipefail

# The folders the helpers come from and go to, and docker's config, each open to a test that points it elsewhere
TOOLS_DIR="${O3S_TOOLS_DIR:-/opt/o3s}"
BIN_DIR="${O3S_BIN_DIR:-/usr/local/bin}"
CREDENTIALS_DIR="${O3S_CREDENTIALS_DIR:-/etc/o3s}"
DOCKER_CONFIG_FILE="${O3S_DOCKER_CONFIG:-/home/ubuntu/.docker/config.json}"

# Put each helper on the path under its protocol's name
for name in git-credential-o3s docker-credential-o3s; do
  ln -sfn "$TOOLS_DIR/$name" "$BIN_DIR/$name"
done

# Write npm's and pip's credentials for each registry whose binding names them
"$TOOLS_DIR/o3s-bridge" credentials "$CREDENTIALS_DIR"

# Name o3s as docker's credential store, keeping the rest of its config
mkdir -p "$(dirname "$DOCKER_CONFIG_FILE")"
[ -s "$DOCKER_CONFIG_FILE" ] || echo '{}' > "$DOCKER_CONFIG_FILE"
yq -i -p=json -o=json '.credsStore = "o3s"' "$DOCKER_CONFIG_FILE"

# Hand docker's config to the cage's user where the start runs as root
if [ "$(id -u)" = 0 ] && id ubuntu >/dev/null 2>&1; then
  chown -R ubuntu:ubuntu "$(dirname "$DOCKER_CONFIG_FILE")"
fi
