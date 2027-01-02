# NAME
#        Dockerfile — the cage image every home's dev container starts from
#
# DESCRIPTION
#        A pinned Ubuntu with the everyday tools of a dev container, the allowlist's markers
#        loaded into every shell, one PATH entry per directory, and the system's CA bundle as
#        the trust store of every runtime, so the proxy's certificates hold everywhere.
#
# USAGE
#        Built from the repository's root:
#        docker build -f images/cage/Dockerfile .
#
# SEE ALSO
#        dedupe-path.sh, sshd.conf, sshd-authorize.sh, sshd-extensions.sh, sshd-keys.sh, sshd-pair.sh, sshd-stdio.sh, compose.yaml, images/bridge, images/nri, .github/workflows/publish.yaml

FROM ubuntu:26.04@sha256:a8417def3fc37c2d8cf513fe69ef871d415a45a27847779fae461c5047710edd

# Predictable UTF-8 locale
ENV LANG=C.UTF-8

# Base packages
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates \
      curl \
      git \
      iproute2 \
      iptables \
      less \
      openssh-client \
      openssh-server \
      vim \
  && rm -rf /var/lib/apt/lists/*

# OpenSSH's server for the editor's Remote-SSH route, started per connection, with the one host key each cage makes for
# itself in a folder root alone reads, and the cage user's one login key in a file root alone writes
COPY images/cage/sshd.conf /etc/ssh/sshd_config.d/10-o3s.conf
COPY images/cage/sshd-authorize.sh images/cage/sshd-extensions.sh images/cage/sshd-keys.sh images/cage/sshd-pair.sh images/cage/sshd-stdio.sh /usr/local/libexec/o3s/
RUN rm -f /etc/ssh/ssh_host_* \
 && install -d -m 0755 /etc/ssh/o3s \
 && install -d -m 0700 /etc/ssh/o3s/host

# JSON parser for the policy
COPY --from=mikefarah/yq:4.55.1@sha256:fa87b3ad7c976c0bed64906caf15d7038da29b47d70259a613aa7694de6dc71b /usr/bin/yq /usr/local/bin/yq

# Load the markers into every interactive shell
RUN printf '\n# Export the markers the allowlist declares\nif [ -f /etc/profile.d/o3s-secrets.sh ]; then . /etc/profile.d/o3s-secrets.sh; fi\n' \
      >> /etc/bash.bashrc

# Fold the PATH prepends of every profile script into one entry per directory
COPY images/cage/dedupe-path.sh /usr/local/share/o3s/dedupe-path.sh
RUN printf '\n. /usr/local/share/o3s/dedupe-path.sh\n' >> /home/ubuntu/.profile

RUN mkdir -p /home/ubuntu/features /home/ubuntu/projects \
 && chown -R ubuntu:ubuntu /home/ubuntu
