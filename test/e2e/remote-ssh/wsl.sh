#!/usr/bin/env bash
# NAME
#        wsl.sh — write the cage's SSH entry from WSL, for the Windows SSH client to reach
#
# SYNOPSIS
#        wsl.sh O3S
#
# DESCRIPTION
#        Runs as root in a WSL distribution on a Windows runner, which holds no engine. Puts the cage
#        image's sshd, its configuration and its scripts in place in the distribution, and stands in for
#        the engine with a docker that runs each program of the cage right there, for the devcontainer
#        CLI with one that names that cage, and for the VS Code CLI with one that notes the address it
#        opens. Then runs o3s cage ide for a home of its own, which pairs with that sshd and writes the
#        cage's entry where the Windows SSH client reads it. The workflow then connects from Windows.
#
# SEE ALSO
#        probe.sh, ../../../images/cage/sshd.conf
set -euo pipefail

o3s="${1:?usage: wsl.sh O3S}"
root="$(cd "$(dirname "$0")/../../.." && pwd)"

# The cage's sshd as the image ships it, with the user it lets in
id ubuntu >/dev/null 2>&1 || useradd -m -s /bin/bash ubuntu
install -m 0644 "$root/images/cage/sshd.conf" /etc/ssh/sshd_config.d/10-o3s.conf
install -d /usr/local/libexec/o3s
install -m 0755 "$root"/images/cage/sshd-*.sh /usr/local/libexec/o3s/
rm -f /etc/ssh/ssh_host_*
/usr/local/libexec/o3s/sshd-keys.sh
install -m 0755 "$o3s" /usr/local/bin/o3s

# Stand-ins for the engine, the devcontainer CLI and the VS Code CLI
cat > /usr/local/bin/docker <<'STANDIN'
#!/bin/sh
# Name the one cage, report it running, and run each program as the cage would
case "$1" in
  ps) echo wsl-cage ;;
  inspect) echo true ;;
  exec) while [ "$1" != wsl-cage ]; do shift; done; shift; exec "$@" ;;
esac
STANDIN
cat > /usr/local/bin/devcontainer <<'STANDIN'
#!/bin/sh
echo '{"outcome":"success","containerId":"wsl-cage"}'
STANDIN
cat > /usr/local/bin/code <<'STANDIN'
#!/bin/sh
echo "$@" > /tmp/o3s-opened
STANDIN
chmod 0755 /usr/local/bin/docker /usr/local/bin/devcontainer /usr/local/bin/code

# A home of its own, which its folder and its record describe
home=/root/wsl-home
mkdir -p "$home" "$HOME/.local/state/o3s/homes/o3s"
echo '{}' > "$home/o3s.json"
printf '{"name":"o3s","engine":"process","path":"%s"}\n' "$home" > "$HOME/.local/state/o3s/homes/o3s/home.json"

cd "$home"
o3s --home o3s cage ide
cat /tmp/o3s-opened
grep -q 'vscode-remote://ssh-remote+o3s.cage/' /tmp/o3s-opened
