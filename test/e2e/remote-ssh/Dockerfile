# NAME
#        Dockerfile — the cage image with an sshd, for the Remote-SSH probe
#
# DESCRIPTION
#        Builds on the cage image and adds OpenSSH's server, which takes the login key alone and
#        holds agent forwarding to the setting the probe names. A git repository in the projects
#        folder gives the editor's git extension a workspace to start on.
#
# SEE ALSO
#        probe.sh, check.sh

ARG CAGE_IMAGE
FROM ${CAGE_IMAGE}

# Whether the sshd grants an agent request: no for the probe, yes for its control run
ARG AGENT_FORWARDING

RUN apt-get update && apt-get install -y --no-install-recommends openssh-server \
  && rm -rf /var/lib/apt/lists/* \
  && mkdir -p /run/sshd \
  && printf 'AllowAgentForwarding %s\nPasswordAuthentication no\nKbdInteractiveAuthentication no\n' \
       "${AGENT_FORWARDING:?name yes or no}" > /etc/ssh/sshd_config.d/10-probe.conf

COPY --chown=ubuntu:ubuntu authorized_keys /home/ubuntu/.ssh/authorized_keys

USER ubuntu
RUN git init -q /home/ubuntu/projects/probe
USER root

CMD ["/usr/sbin/sshd", "-D", "-e"]
