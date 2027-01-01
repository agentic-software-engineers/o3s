#!/usr/bin/env bash
# NAME
#        probe.sh — attach the real VS Code over Remote-SSH to a cage sshd and name what it forwards
#
# SYNOPSIS
#        probe.sh no|yes
#
# DESCRIPTION
#        Builds the cage image, whose sshd serves each connection over docker exec, with agent
#        forwarding as the image refuses it, or granted for the control run. Holds a key in an SSH
#        agent, a token in a git credential store and the same token in the editor's GitHub sign-in
#        on the host, and opens the cage's projects folder in VS Code over Remote-SSH, whose client
#        asks for agent forwarding. Once the editor's remote extension host runs and its git
#        extension serves its socket, check.sh names every host credential the cage reaches.
#
#        With no, the probe passes when the editor works and the cage reaches neither the agent nor the
#        host's git credentials. It names the sign-in's token where the editor's git socket hands it
#        out, which the editor's own sign-ins keep apart from the cage in #1188. With yes, the control
#        run, it passes when the cage reaches the agent and the sign-in's token through the editor's
#        git socket, which shows the check sees each where it arrives.
#
#        Runs on Linux with Docker, Xvfb, OpenSSH, git, curl, jq and Python.
set -euo pipefail

forwarding="${1:?usage: probe.sh no|yes}"
case "$forwarding" in
  no|yes) ;;
  *) echo "usage: probe.sh no|yes" >&2; exit 2 ;;
esac
root="$(cd "$(dirname "$0")/../../.." && pwd)"
here="$root/test/e2e/remote-ssh"

# The VS Code release the editor runs, and the Remote-SSH release it connects with
commit=5333c1dd678257d8b3d71cbd683e0923ad2d3d0d # 1.151.1
remote_ssh=0.128.0
name="remote-ssh-probe-$forwarding"
# How long the editor may take to attach and start its git extension in the cage
attach_wait=300

work="$(mktemp -d)"
code_pid=""
# Stop the editor, the cage and the agent, and remove the scratch folder, when the probe ends
cleanup() {
  # Stop the editor and wait for it to leave, so its files stay put while the folder goes
  if [ -n "$code_pid" ]; then
    kill "$code_pid" 2>/dev/null || true
    wait "$code_pid" 2>/dev/null || true
  fi
  docker rm -f "$name" >/dev/null 2>&1 || true
  if [ -n "${SSH_AGENT_PID:-}" ]; then ssh-agent -k >/dev/null 2>&1 || true; fi
  rm -rf "$work" 2>/dev/null || true
}
trap cleanup EXIT

# Print what the editor, Remote-SSH and the sshd wrote, for a run that stops
show_logs() {
  echo "--- editor" >&2
  tail -n 100 "$work/code.log" >&2 || true
  echo "--- Remote-SSH" >&2
  find "$work/user-data/logs" -name '*Remote - SSH*' -exec tail -n 200 {} + >&2 2>/dev/null || true
  echo "--- sshd" >&2
  docker logs "$name" >&2 2>&1 || true
}

# Build the cage image, and on it the cage with an sshd that takes the login key alone
ssh-keygen -q -t ed25519 -N '' -C probe-login -f "$work/login"
mkdir "$work/context"
cp "$work/login.pub" "$work/context/authorized_keys"
docker build -q -t o3s-cage-probe -f "$root/images/cage/Dockerfile" "$root" >/dev/null
docker build -q -t "$name" --build-arg CAGE_IMAGE=o3s-cage-probe --build-arg AGENT_FORWARDING="$forwarding" \
  -f "$here/Dockerfile" "$work/context" >/dev/null
docker run -d --name "$name" "$name" >/dev/null

# Hold the host's credentials: a key in an SSH agent, and a fresh token in a git credential store
eval "$(ssh-agent -s)" >/dev/null
ssh-keygen -q -t ed25519 -N '' -C probe-host -f "$work/host"
ssh-add -q "$work/host"
fingerprint="$(ssh-keygen -lf "$work/host.pub" | awk '{ print $2 }')"
token="$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')"
printf 'https://probe:%s@github.com\n' "$token" > "$work/git-credentials"
export GIT_CONFIG_GLOBAL="$work/gitconfig"
git config --global credential.helper "store --file $work/git-credentials"

# Pin the cage's host key as the host reads it over the engine, once the cage has made it
tries=0
until pub="$(docker exec "$name" cat /etc/ssh/o3s/ssh_host_ed25519_key.pub 2>/dev/null)"; do
  tries=$((tries + 1))
  # Stop at a cage that never makes its key
  if [ "$tries" -ge 30 ]; then
    docker logs "$name" >&2 || true
    exit 1
  fi
  sleep 1
done
printf 'o3s-cage-probe %s\n' "$pub" > "$work/known_hosts"

# Reach the cage as a user's SSH config does, asking for agent forwarding, through the cage's
# per-connection sshd, with its host key pinned
cat > "$work/ssh_config" <<CONFIG
Host cage-probe
  User ubuntu
  ProxyCommand docker exec -i $name /usr/local/libexec/o3s/sshd-stdio.sh
  IdentityFile $work/login
  IdentitiesOnly yes
  ForwardAgent yes
  HostKeyAlias o3s-cage-probe
  UserKnownHostsFile $work/known_hosts
  StrictHostKeyChecking yes
  LogLevel ERROR
CONFIG
tries=0
# Wait for the cage to take the login
until ssh -F "$work/ssh_config" -o BatchMode=yes cage-probe true 2>/dev/null; do
  tries=$((tries + 1))
  # Stop at a cage that never answers
  if [ "$tries" -ge 30 ]; then
    docker logs "$name" >&2 || true
    exit 1
  fi
  sleep 1
done

# Fetch the editor and Remote-SSH at the releases above
case "$(uname -m)" in
  x86_64) arch=x64 ;;
  aarch64) arch=arm64 ;;
  *) echo "no VS Code for $(uname -m)" >&2; exit 1 ;;
esac
mkdir "$work/vscode" "$work/extensions" "$work/user-data" "$work/user-data/User"
curl -fsSL "https://update.code.visualstudio.com/commit:$commit/linux-$arch/stable" \
  | tar -xz -C "$work/vscode" --strip-components=1
code=("$work/vscode/code" --no-sandbox --disable-gpu --extensions-dir "$work/extensions" --user-data-dir "$work/user-data")
jq -n --arg config "$work/ssh_config" '{
  "remote.SSH.configFile": $config,
  "remote.SSH.remotePlatform": { "cage-probe": "linux" },
  "remote.SSH.enableAgentForwarding": true,
  "security.workspace.trust.enabled": false,
  "telemetry.telemetryLevel": "off",
  "update.mode": "none",
  "extensions.autoUpdate": false,
  "workbench.startupEditor": "none"
}' > "$work/user-data/User/settings.json"
"$work/vscode/bin/code" --extensions-dir "$work/extensions" --user-data-dir "$work/user-data" \
  --install-extension "ms-vscode-remote.remote-ssh@$remote_ssh" --force
"$work/vscode/bin/code" --extensions-dir "$work/extensions" --user-data-dir "$work/user-data" \
  --list-extensions --show-versions

# Sign the editor in to GitHub with the host's token: the probe's own sign-in in place of the built-in one, with the
# grant a user gives the editor's GitHub extension at their first push
python3 - "$here/github" "$work/github-signin.vsix" "$work/user-data/User/globalStorage/state.vscdb" <<'SEED'
import json, os, sqlite3, sys, zipfile
source, vsix, state = sys.argv[1:]
with zipfile.ZipFile(vsix, "w") as archive:
    # Pack each file of the sign-in where an extension's package holds it
    for name in ("package.json", "extension.js"):
        archive.write(os.path.join(source, name), "extension/" + name)
os.makedirs(os.path.dirname(state), exist_ok=True)
db = sqlite3.connect(state)
db.execute("CREATE TABLE IF NOT EXISTS ItemTable (key TEXT UNIQUE ON CONFLICT REPLACE, value BLOB)")
db.execute("INSERT INTO ItemTable VALUES (?, ?)",
           ("github-probe", json.dumps([{"id": "vscode.github", "name": "GitHub", "allowed": True}])))
db.commit()
SEED
"$work/vscode/bin/code" --extensions-dir "$work/extensions" --user-data-dir "$work/user-data" \
  --install-extension "$work/github-signin.vsix" --force

# Open the cage's projects folder over Remote-SSH, as a user does
PROBE_GITHUB_TOKEN="$token" xvfb-run -a "${code[@]}" --disable-extension vscode.github-authentication \
  --folder-uri "vscode-remote://ssh-remote+cage-probe/home/ubuntu/projects/probe" \
  > "$work/code.log" 2>&1 &
code_pid=$!

# Wait for the editor's remote extension host and the socket its git extension serves in the cage
waited=0
until docker exec -u ubuntu "$name" sh -c \
  'grep -qa "type=extensionHost" /proc/[0-9]*/cmdline 2>/dev/null \
    && find /tmp /run -type s -name "vscode-git-*.sock" 2>/dev/null | grep -q .'; do
  waited=$((waited + 5))
  # Stop at an editor that never attaches, and show why
  if [ "$waited" -ge "$attach_wait" ]; then
    echo "VS Code did not attach to the cage over Remote-SSH within ${attach_wait}s" >&2
    show_logs
    exit 1
  fi
  sleep 5
done
echo "VS Code attached over Remote-SSH, and its git extension runs in the cage"
docker exec -u ubuntu "$name" sh -c 'ls -d ~/.vscode-server/*/ ~/.vscode-server/cli/servers/*/ 2>/dev/null' || true

# Name every host credential the cage reaches
findings="$(docker exec -i -u ubuntu -e HOME=/home/ubuntu "$name" bash -s -- "$fingerprint" "$token" \
  < "$here/check.sh")"
printf '%s\n' "${findings:-the cage reaches no host credential}"

# Pass the probe on a cage that reaches neither the agent nor the host's git credentials, and the control run on a cage
# that reaches the agent and the sign-in
if [ "$forwarding" = no ]; then
  ! grep -v '^git: .* answers ' <<<"$findings" | grep -q . || { show_logs; exit 1; }
else
  grep -q '^agent: ' <<<"$findings" || { echo "the control run saw no forwarded agent" >&2; show_logs; exit 1; }
  grep -q '^git: .* answers ' <<<"$findings" || { echo "the control run saw no sign-in token" >&2; show_logs; exit 1; }
fi
