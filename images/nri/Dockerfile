# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# NAME
#        Dockerfile — the plugin the engine inside every home's cage runs, from an image of its own
#
# DESCRIPTION
#        The static NRI plugin that hands every container of the engine inside the cage the
#        cage's CA bundle and trust variables, alone at the image's root under the name the
#        engine starts it by. The stack's nri service runs it to copy itself into the volume
#        the cage mounts where that engine looks for plugins, so a new plugin leaves the cage
#        image and the layers a home builds on it as they are.
#
# USAGE
#        Built from the repository's root, which the plugin's Go source needs:
#        docker build -f images/nri/Dockerfile .
#
# SEE ALSO
#        cmd/o3s-nri, internal/home/stack/compose.yaml, .github/workflows/publish.yaml

# Build the plugin on the build machine for the platform the image runs on
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/o3s-nri ./cmd/o3s-nri
COPY internal ./internal
COPY schema ./schema
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/10-o3s-trust ./cmd/o3s-nri

# The plugin alone, under the name the engine starts it by, an index and a name
FROM scratch
COPY --from=build /out/10-o3s-trust /10-o3s-trust
