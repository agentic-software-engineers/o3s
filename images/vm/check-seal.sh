#!/usr/bin/env bash
#
# NAME
#        check-seal.sh — check that a failed seal powers the build VM off at once
#
# SYNOPSIS
#        check-seal.sh
#
# DESCRIPTION
#        Boots systemd in a container with the seal's unit enabled and its command swapped for
#        one that fails. Requires the container's systemd to power off within a minute, with
#        the failure's output on the port build.sh reads, so a build whose seal fails names the
#        cause at once.
#
# SEE ALSO
#        o3s-seal.service, provision.sh, build.sh

set -euo pipefail

# How long the failed seal may take to power the machine off
POWEROFF_TIMEOUT=60
# The line the swapped command leaves on the port
FAILURE="the seal stops here"

here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
name="o3s-seal-check-$$"
trap 'docker rm -f "${name}" >/dev/null 2>&1 || true; docker rmi "${name}" >/dev/null 2>&1 || true; rm -rf "${work}"' EXIT

# Lay out the seal's unit, enabled at boot, its command swapped for one that fails
mkdir -p "${work}/context" "${work}/ports"
cp "${here}/o3s-seal.service" "${work}/context/"
cat > "${work}/context/check.conf" <<CONF
[Service]
ExecStart=
ExecStart=/bin/sh -c 'echo "${FAILURE}" >&2; exit 1'
CONF
cat > "${work}/context/Dockerfile" <<'DOCKERFILE'
FROM ubuntu:26.04
RUN apt-get update -q && apt-get install -y -q --no-install-recommends systemd && rm -rf /var/lib/apt/lists/*
COPY o3s-seal.service /etc/systemd/system/
COPY check.conf /etc/systemd/system/o3s-seal.service.d/
RUN mkdir -p /etc/systemd/system/multi-user.target.wants && \
	ln -s /etc/systemd/system/o3s-seal.service /etc/systemd/system/multi-user.target.wants/o3s-seal.service
CMD ["/usr/lib/systemd/systemd"]
DOCKERFILE
docker build -q -t "${name}" "${work}/context"

# Boot systemd with the port as a folder of the host, and wait for it to power off
docker run -d -t --name "${name}" --privileged -v "${work}/ports:/dev/virtio-ports" "${name}" > /dev/null
start=${SECONDS}
# Show the machine's log where it keeps running past its time
if ! timeout "${POWEROFF_TIMEOUT}" docker wait "${name}" > /dev/null; then
	docker logs "${name}" 2>&1 | tail -n 50
	echo "FAIL the failed seal leaves the machine running past ${POWEROFF_TIMEOUT}s"
	exit 1
fi
echo "failed seal to power off: $((SECONDS - start))s"

# Require the power off to come from the seal's failure, as systemd names it on the console
if ! docker logs "${name}" 2>&1 | grep -qF "unit o3s-seal.service failed"; then
	docker logs "${name}" 2>&1 | head -n 120
	echo "--- port:"; cat "${work}/ports/o3s.build" || true
	docker run --rm --entrypoint /usr/lib/systemd/systemd "${name}" --version || true
	echo "FAIL the power off names a cause other than the seal"
	exit 1
fi

# Require the failure's output on the port
if ! grep -qx "${FAILURE}" "${work}/ports/o3s.build"; then
	docker logs "${name}" 2>&1 | tail -n 50
	echo "FAIL the port lacks the failure's output"
	exit 1
fi
echo "PASS a failed seal powers the machine off with its output on the port"
