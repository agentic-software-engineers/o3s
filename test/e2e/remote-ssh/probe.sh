#!/usr/bin/env bash
# NAME
#        probe.sh — attach the real VS Code over Remote-SSH to a cage sshd and name what it forwards
#
# SYNOPSIS
#        probe.sh no|yes O3S
#
# DESCRIPTION
#        Builds the cage image, whose sshd serves each connection over docker exec, with agent
#        forwarding as the image refuses it, or granted for the control run. Holds a key in an SSH
#        agent, a token in a git credential store and the same token in the editor's GitHub sign-in
#        in the user's own VS Code profile on the host. Once the editor's remote extension host runs
#        in the cage and its git extension serves its socket, check.sh names every host credential the
#        cage reaches.
#
#        With no, the given o3s opens the cage's workspace with o3s cage ide for a home of the probe's
#        own, which pairs with the cage, writes its entry and opens it in o3s's own VS Code instance,
#        set up once as a user does, beside the profile that holds the sign-in. The probe passes when
#        the editor works and the cage reaches no host credential: not the agent, not the host's git
#        credentials, and not the sign-in's token through the editor's git socket.
#
#        With yes, the control run, the probe opens the cage's projects folder in the user's own
#        profile over an entry whose client asks for agent forwarding. It passes when the cage reaches
#        the agent and the sign-in's token through the editor's git socket, which shows the check sees
#        each where it arrives.
#
#        Runs on Linux with Docker, Xvfb, OpenSSH, git, curl, jq and Python.
set -euo pipefail

forwarding="${1:?usage: probe.sh no|yes O3S}"
o3s="$(realpath "${2:?usage: probe.sh no|yes O3S}")"
case "$forwarding" in
  no|yes) ;;
  *) echo "usage: probe.sh no|yes O3S" >&2; exit 2 ;;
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
# The profile the editor's window runs in, whose logs show what Remote-SSH did
profile="$work/user-data"
# Stop the editor, the cage and the agent, and remove the scratch folder, when the probe ends
cleanup() {
  # Stop the editor and wait for it to leave, so its files stay put while the folder goes
  if [ -n "$code_pid" ]; then
    kill "$code_pid" 2>/dev/null || true
    # Wait a while for an editor the probe started through o3s, which is no child of this shell
    for _ in 1 2 3 4 5 6 7 8 9 10; do
      kill -0 "$code_pid" 2>/dev/null || break
      sleep 1
    done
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
  find "$profile/logs" -name '*Remote - SSH*' -exec tail -n 200 {} + >&2 2>/dev/null || true
  echo "--- sshd" >&2
  docker logs "$name" >&2 2>&1 || true
}

# Build the cage image, and on it the cage
ssh-keygen -q -t ed25519 -N '' -C probe-login -f "$work/login"
mkdir "$work/context"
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

# Pair with the cage as o3s does, over the engine once the cage has made its host key: hand it the login key, and pin
# the host key it hands back
tries=0
until pub="$(docker exec -i "$name" /usr/local/libexec/o3s/sshd-pair.sh < "$work/login.pub" 2>/dev/null)"; do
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

# Open the cage's workspace with o3s cage ide, as a user does, in o3s's own VS Code instance
if [ "$forwarding" = no ]; then
  home="$work/home"
  instance="$home/.local/share/o3s/vscode"
  profile="$instance/data"
  mkdir -p "$home/.ssh" "$profile/User" "$home/.local/state/o3s/homes/o3s" "$work/o3s" "$work/bin"
  # A home of the probe's own, which its folder and its record describe, and its workspace in the cage, which opens the
  # projects folder
  echo '{}' > "$work/o3s/o3s.json"
  printf '{"name":"o3s","engine":"process","path":"%s"}\n' "$work/o3s" > "$home/.local/state/o3s/homes/o3s/home.json"
  docker exec -u ubuntu "$name" sh -c 'mkdir -p /home/ubuntu/o3s \
    && echo "{\"folders\":[{\"path\":\"/home/ubuntu/projects/probe\"}]}" > /home/ubuntu/o3s/o3s.code-workspace'

  # Set the instance up once, as a user does: Remote-SSH at the release above, and the platform and the quiet start the
  # user's own profile holds. ssh reads ~/.ssh/config from the account's home folder rather than HOME, so the instance
  # names the probe's own config, which o3s makes include the cage's entry
  jq -n --arg config "$home/.ssh/config" '{
    "remote.SSH.configFile": $config,
    "remote.SSH.remotePlatform": { "o3s.cage": "linux" },
    "security.workspace.trust.enabled": false,
    "telemetry.telemetryLevel": "off",
    "update.mode": "none",
    "extensions.autoUpdate": false,
    "workbench.startupEditor": "none"
  }' > "$profile/User/settings.json"
  "$work/vscode/bin/code" --extensions-dir "$instance/extensions" --user-data-dir "$profile" \
    --install-extension "ms-vscode-remote.remote-ssh@$remote_ssh" --force

  # Stand-ins for the engine, which name the probe's cage as the home's and run each program in it, for the
  # devcontainer CLI, which names that cage, and for the VS Code CLI, which notes each run and runs the editor on the
  # probe's display
  docker_bin="$(command -v docker)"
  cat > "$work/bin/docker" <<STANDIN
#!/bin/sh
# Name the one cage, report it running, and run each program in it
case "\$1" in
  ps) echo $name ;;
  inspect) echo true ;;
  exec) exec $docker_bin "\$@" ;;
esac
STANDIN
  cat > "$work/bin/devcontainer" <<STANDIN
#!/bin/sh
echo '{"outcome":"success","containerId":"$name"}'
STANDIN
  cat > "$work/bin/code" <<STANDIN
#!/bin/sh
echo "\$*" >> $work/code-runs
# Run the CLI for the instance's extensions, and open a window on the probe's display otherwise
case "\$*" in
  *--list-extensions*|*--install-extension*) exec $work/vscode/bin/code "\$@" ;;
esac
xvfb-run -a $work/vscode/code --no-sandbox --disable-gpu "\$@" > $work/code.log 2>&1 &
echo \$! > $work/code.pid
STANDIN
  chmod 0755 "$work/bin/docker" "$work/bin/devcontainer" "$work/bin/code"

  (cd "$work/o3s" && env -u XDG_CONFIG_HOME -u XDG_DATA_HOME -u XDG_STATE_HOME \
    HOME="$home" PATH="$work/bin:$PATH" "$o3s" --home o3s cage ide)
  code_pid="$(cat "$work/code.pid")"
  cat "$work/code-runs"
  # Require the window in the instance the probe set up, with Remote-SSH found there, and the data VS Code shares
  # between its instances kept there too
  grep -qF -- "--user-data-dir $profile --extensions-dir $instance/extensions --shared-data-dir $instance/shared --file-uri vscode-remote://ssh-remote+o3s.cage/" "$work/code-runs" \
    || { echo "o3s opened the cage outside its own VS Code instance" >&2; exit 1; }
  ! grep -qF -- --install-extension "$work/code-runs" \
    || { echo "o3s installed Remote-SSH in an instance that holds it" >&2; exit 1; }
else
  # Open the cage's projects folder in the user's own profile, with the sign-in
  PROBE_GITHUB_TOKEN="$token" xvfb-run -a "${code[@]}" --disable-extension vscode.github-authentication \
    --folder-uri "vscode-remote://ssh-remote+cage-probe/home/ubuntu/projects/probe" \
    > "$work/code.log" 2>&1 &
  code_pid=$!
fi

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

# Pass the probe on a cage that reaches no host credential, and the control run on a cage that reaches the agent and
# the sign-in
if [ "$forwarding" = no ]; then
  [ -z "$findings" ] || { show_logs; exit 1; }
else
  grep -q '^agent: ' <<<"$findings" || { echo "the control run saw no forwarded agent" >&2; show_logs; exit 1; }
  grep -q '^git: .* answers ' <<<"$findings" || { echo "the control run saw no sign-in token" >&2; show_logs; exit 1; }
fi
