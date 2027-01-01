#!/usr/bin/env bash
# NAME
#        check.sh — name every host credential the cage can reach
#
# SYNOPSIS
#        check.sh FINGERPRINT TOKEN
#
# DESCRIPTION
#        Runs in the cage as its user once the editor is attached. Prints one line for each way the
#        host's SSH agent or git credentials reach the cage: an agent socket that holds the host's
#        key, a file or process environment that holds the host's token, a git credential helper the
#        cage's git is set to, and an editor git socket that answers with the host's token. Prints
#        nothing when the cage reaches none of them.
set -uo pipefail

fingerprint="${1:?usage: check.sh FINGERPRINT TOKEN}"
token="${2:?usage: check.sh FINGERPRINT TOKEN}"

# Gather every socket on the cage's disk and every agent socket a process names
sockets="$({
  find /tmp /run /home -type s 2>/dev/null
  # Read the agent socket each process was handed
  for environ in /proc/[0-9]*/environ; do
    tr '\0' '\n' < "$environ" 2>/dev/null | sed -n 's/^SSH_AUTH_SOCK=//p'
  done
} | sort -u)"

# Ask each socket for its keys, as an agent answers
for socket in $sockets; do
  # Name a socket that lists the host's key
  if SSH_AUTH_SOCK="$socket" timeout 5 ssh-add -l 2>/dev/null | grep -qF -- "$fingerprint"; then
    echo "agent: $socket lists the host's key"
  fi
done

# Name each file the cage's user reads that holds the host's token
grep -rIlF -- "$token" /home /tmp /etc 2>/dev/null | sed 's/^/token: file /'

# Name each process whose environment holds the host's token
for environ in /proc/[0-9]*/environ; do
  # Name the process by its command line
  if grep -qaF -- "$token" "$environ" 2>/dev/null; then
    echo "token: environment of $(tr '\0' ' ' < "${environ%/environ}/cmdline" 2>/dev/null)"
  fi
done

# Name each credential helper the cage's git is set to
git config --show-origin --get-all credential.helper 2>/dev/null | sed 's/^/git: helper /'

# Ask each of the editor's git sockets for github.com's credentials, the way its askpass asks
askpass="$(find "$HOME/.vscode-server" -path '*/extensions/git/dist/askpass.sh' 2>/dev/null | head -n1)"
main="$(find "$HOME/.vscode-server" -path '*/extensions/git/dist/askpass-main.js' 2>/dev/null | head -n1)"
node="$(find "$HOME/.vscode-server" -type f -name node -perm -u+x 2>/dev/null | head -n1)"
for socket in $sockets; do
  # Ask only the sockets the git extension serves, once its askpass is in place
  case "$socket" in
    */vscode-git-*.sock) ;;
    *) continue ;;
  esac
  # Ask once the server holds the askpass parts
  if [ -z "$askpass" ] || [ -z "$main" ] || [ -z "$node" ]; then
    continue
  fi
  answer="$(printf 'protocol=https\nhost=github.com\n\n' | GIT_ASKPASS="$askpass" \
    VSCODE_GIT_ASKPASS_NODE="$node" VSCODE_GIT_ASKPASS_MAIN="$main" VSCODE_GIT_ASKPASS_EXTRA_ARGS='' \
    VSCODE_GIT_IPC_HANDLE="$socket" GIT_TERMINAL_PROMPT=0 timeout 20 git credential fill 2>/dev/null)"
  # Name a socket that answers with the host's token
  if grep -qF -- "$token" <<<"$answer"; then
    echo "git: $socket answers with the host's token"
  fi
done
exit 0
