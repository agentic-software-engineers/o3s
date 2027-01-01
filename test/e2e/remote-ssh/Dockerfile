# NAME
#        Dockerfile — the cage image as the Remote-SSH probe reaches it
#
# DESCRIPTION
#        Builds on the cage image, with its sshd as the image ships it, and adds the login key the
#        probe connects with. The control run also grants agent forwarding, in a file sshd reads
#        before the cage's own. A git repository in the projects folder gives the editor's git
#        extension a workspace to start on.
#
# SEE ALSO
#        probe.sh, check.sh, images/cage/sshd.conf

ARG CAGE_IMAGE
FROM ${CAGE_IMAGE}

# Whether the probe grants an agent request: no keeps the cage's refusal, yes is the control run
ARG AGENT_FORWARDING

COPY authorized_keys /etc/ssh/authorized_keys.d/ubuntu
RUN case "${AGENT_FORWARDING:?name yes or no}" in \
      yes) echo 'AllowAgentForwarding yes' > /etc/ssh/sshd_config.d/05-probe.conf ;; \
      no) ;; \
      *) exit 1 ;; \
    esac

USER ubuntu
RUN git init -q /home/ubuntu/projects/probe
USER root

# Make the host key as the cage's start does, then hold the cage open
CMD ["sh", "-c", "/usr/local/libexec/o3s/sshd-keys.sh && exec sleep infinity"]
