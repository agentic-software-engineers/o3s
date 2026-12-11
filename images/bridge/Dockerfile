# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# NAME
#        Dockerfile — the bridge every home's cage mounts, from an image of its own
#
# DESCRIPTION
#        The static bridge that carries the cage's loopback to the host's sockets, alone at the
#        image's root. The cage mounts the whole image, so a new bridge leaves the cage image
#        and the layers a home builds on it as they are.
#
# USAGE
#        Built from the repository's root, which the bridge's Go source needs:
#        docker build -f images/bridge/Dockerfile .
#
# SEE ALSO
#        cmd/o3s-bridge, internal/home/stack/compose.yaml, .github/workflows/publish.yaml

# Build the bridge on the build machine for the platform the image runs on
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:cf2fc05a29c7c40e7e14c6528ed5ca016d2b82daa1104c8004d9679589c7ed4d AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/o3s-bridge ./cmd/o3s-bridge
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/o3s-bridge ./cmd/o3s-bridge

# The bridge alone, which the cage runs from where it mounts the image
FROM scratch
COPY --from=build /out/o3s-bridge /o3s-bridge
