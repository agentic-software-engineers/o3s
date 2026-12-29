#!/usr/bin/env bash
#
# NAME
#        build.sh — build one image of the stack from its Dockerfile, the way the workflows build it
#
# SYNOPSIS
#        build.sh <image> <tag>
#
# DESCRIPTION
#        Builds images/<image>/Dockerfile from the repository's root for the host's architecture
#        into the host's engine under the tag, as a plain image without attestations, so a run
#        saves it as an archive docker load reads. Every image's content hash reads this script,
#        so a change to how the images build makes new hashes.
#
# SEE ALSO
#        images/images.go, .github/actions/stack-images/action.yaml

set -euo pipefail

cd "$(dirname "$0")/.."
docker buildx build --load --provenance=false -t "$2" -f "images/$1/Dockerfile" .
