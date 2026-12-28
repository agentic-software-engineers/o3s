# NAME
#        Dockerfile — the cage's image: the o3s-cage image with the proxy's CA in its trust store
#
# DESCRIPTION
#        Builds on the cage image the release pins, and folds the proxy's CA into the system's
#        trust store, so every feature the devcontainer CLI layers on this image trusts the proxy
#        as it builds. The cage mounts the CA at run time too, which start.sh folds in again.
#
# SEE ALSO
#        compose.yaml, devcontainer.json, cage/start.sh

# The cage image the release pins, which compose names
ARG CAGE_IMAGE
FROM ${CAGE_IMAGE}

# The proxy's CA, from the folder that holds its cert alone
COPY --from=proxy ca.crt /usr/local/share/ca-certificates/o3s-proxy-ca.crt
RUN update-ca-certificates
