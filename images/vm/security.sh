#!/usr/bin/env bash
#
# NAME
#        security.sh — list what Ubuntu's security pocket publishes for the VM image's release
#
# SYNOPSIS
#        security.sh <arch>
#
# DESCRIPTION
#        Reads the Ubuntu release and the archive snapshot the image builds from out of
#        internal/vm/versions.env, reads the release's -security pocket at that snapshot
#        through apt in a folder of its own, and prints every package the pocket publishes for
#        the architecture with each of its versions, one "package<TAB>version" per line, the
#        list fixes.sh compares two builds against.
#
# SEE ALSO
#        fixes.sh, internal/vm/versions.env, .github/workflows/vm-image-release.yaml

set -euo pipefail

arch="$1"
here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=../../internal/vm/versions.env
. "${here}/../../internal/vm/versions.env"
image_var="UBUNTU_IMAGE_${arch^^}"
# The Ubuntu release the cloud image belongs to, named in its address
series="$(sed -n 's|.*/releases/\([a-z]*\)/.*|\1|p' <<< "${!image_var}")"
test -n "${series}"
# Ubuntu keeps amd64 in its archive and every other architecture among its ports
archive=http://archive.ubuntu.com/ubuntu
if [ "${arch}" != amd64 ]; then
	archive=http://ports.ubuntu.com/ubuntu-ports
fi

apt="$(mktemp -d)"
trap 'rm -rf "${apt}"' EXIT
mkdir -p "${apt}/etc/sources.list.d" "${apt}/etc/preferences.d" "${apt}/state/lists/partial" "${apt}/cache"
touch "${apt}/status"
cat > "${apt}/etc/sources.list.d/security.sources" <<SOURCES
Types: deb
URIs: ${archive}
Suites: ${series}-security
Components: main restricted universe multiverse
Architectures: ${arch}
Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg
SOURCES
opts=(
	-o "Dir::Etc=${apt}/etc" -o "Dir::State=${apt}/state" -o "Dir::State::status=${apt}/status"
	-o "Dir::Cache=${apt}/cache" -o "APT::Architecture=${arch}" -o "APT::Snapshot=${UBUNTU_SNAPSHOT}"
	-o Acquire::GzipIndexes=false -o Debug::NoLocking=true
)
apt-get "${opts[@]}" update -q >&2

# Every package and version the pocket publishes at the snapshot
awk '/^Package: / { p = $2 } /^Version: / { print p "\t" $2 }' "${apt}"/state/lists/*_Packages | sort -u
