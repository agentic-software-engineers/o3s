#!/usr/bin/env bash
#
# NAME
#        release.sh — write the release files a bare machine installs o3s from, built from this checkout
#
# SYNOPSIS
#        release.sh <release-dir> <arch>
#
# DESCRIPTION
#        Builds o3s for Linux on the architecture, static and free of the commit's name like a
#        release's build, and writes it as o3s-linux-<arch> beside install.sh and their
#        checksums.txt into the release dir, the files build.sh takes. The VM image's content
#        hash reads this script and the build's sources, so the hash names every input of the
#        binary.
#
# SEE ALSO
#        build.sh, images/images.go, .github/workflows/vm-image-build.yaml

set -euo pipefail

mkdir -p "$1"
release="$(realpath "$1")"
arch="$2"
cd "$(dirname "$0")/../.."
CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -trimpath -buildvcs=false -o "${release}/o3s-linux-${arch}" ./cmd/o3s
cp install.sh "${release}/"
(cd "${release}" && sha256sum "o3s-linux-${arch}" install.sh > checksums.txt)
