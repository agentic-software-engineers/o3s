#!/bin/sh
#
# NAME
#        install.sh — trust the home's proxy CA while the cage's image builds
#
# DESCRIPTION
#        Installs the proxy's CA the home's host process hands this folder into the system's
#        trust store, ahead of every other feature, so their downloads through the proxy trust
#        it. A home whose machine holds no CA yet builds with the system's store as it is.
#
# SEE ALSO
#        devcontainer-feature.json, ../devcontainer.json, ../compose.yaml

set -eu

# The CA the home's host process hands the feature, beside this script
ca="$(dirname "$0")/ca.crt"

# Build with the system's store as it is where the machine holds no CA yet
if [ ! -f "${ca}" ]; then
  exit 0
fi

# Install the CA where the cage mounts it at run time, and fold it into the system's bundle
install -D -m 0644 "${ca}" /usr/local/share/ca-certificates/o3s-proxy-ca.crt
update-ca-certificates
