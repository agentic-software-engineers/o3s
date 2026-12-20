# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# NAME
#        Dockerfile — the bridge every home's cage runs, from an image of its own
#
# DESCRIPTION
#        The static bridge that carries the cage's loopback to the host's sockets, alone at the
#        image's root. The stack's bridge service runs it to copy itself into the volume the
#        cage mounts, so a new bridge leaves the cage image and the layers a home builds on it
#        as they are.
#
# USAGE
#        Built from the repository's root, which the bridge's Go source needs:
#        docker build -f images/bridge/Dockerfile .
#
# SEE ALSO
#        cmd/o3s-bridge, internal/home/stack/compose.yaml, .github/workflows/publish.yaml

# Build the bridge on the build machine for the platform the image runs on
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/o3s-bridge ./cmd/o3s-bridge
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/o3s-bridge ./cmd/o3s-bridge

# The bridge alone, which copies itself into the volume the cage runs it from
FROM scratch
COPY --from=build /out/o3s-bridge /o3s-bridge
