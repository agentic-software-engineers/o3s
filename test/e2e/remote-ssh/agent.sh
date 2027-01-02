#!/usr/bin/env bash
# NAME
#        agent.sh — bind a key of the user's agent and list it through the cage's agent
#
# SYNOPSIS
#        agent.sh COMMENT
#
# DESCRIPTION
#        Runs where the user's agent holds a key under the comment: in a WSL distribution whose shell names no
#        agent of its own while Windows' own OpenSSH agent holds the key, or in an SSH session whose client
#        forwards its agent. Makes a home of its own, binds the key from the shell, starts the home's host
#        process, and lists the keys the cage's agent hands out, which hold the key once the shell's next command
#        reports its agent to the host process.
#
# SEE ALSO
#        wsl.sh, ../../../internal/sshagent/pipe.go
set -euo pipefail

comment="${1:?usage: agent.sh COMMENT}"

# A home of its own, which its folder and its record describe, with its sockets apart from any other home's
work="$(mktemp -d)"
export XDG_STATE_HOME="$work/state" XDG_CONFIG_HOME="$work/config" XDG_RUNTIME_DIR="$work/run"
home="$work/home"
mkdir -p "$home" "$XDG_STATE_HOME/o3s/homes/agent"
install -d -m 0700 "$XDG_RUNTIME_DIR"
echo '{}' > "$home/o3s.json"
printf '{"name":"agent","engine":"process","path":"%s"}\n' "$home" > "$XDG_STATE_HOME/o3s/homes/agent/home.json"
cd "$home"

# Name the agent the shell hands o3s: its socket, or in WSL without one, the Windows PowerShell that relays
# Windows' agent
echo "SSH_AUTH_SOCK=${SSH_AUTH_SOCK:-} WSL_DISTRO_NAME=${WSL_DISTRO_NAME:-} relay=$(command -v powershell.exe || true)"

# Bind the key from the shell
o3s --home agent key add "$comment" --host github.com

# Start the home's host process, and show its log however the proof ends
o3s --home agent host serve > "$work/host.log" 2>&1 &
trap 'kill %1 2>/dev/null || true; cat "$work/host.log"' EXIT
# Wait until the host process holds the key, from the agent each command of the shell reports to it
for _ in $(seq 60); do
  o3s --home agent key > "$work/keys" 2>&1 || true
  grep -Eq "^${comment} +ssh +ready " "$work/keys" && break
  sleep 0.5
done
cat "$work/keys"
grep -Eq "^${comment} +ssh +ready " "$work/keys"

# The cage's agent lists the key
SSH_AUTH_SOCK="$XDG_RUNTIME_DIR/o3s/agent/cage/agent.sock" ssh-add -l | tee "$work/cage-keys"
grep -q " ${comment} " "$work/cage-keys"
echo "The cage's agent lists ${comment}"
