#!/usr/bin/env bash
#
# NAME
#        environment.sh — hand the cage's variables to every SSH session in it
#
# DESCRIPTION
#        Writes the variables the cage container runs with, the ones compose hands it among them, to
#        /etc/environment, which pam_env reads into every session the cage's sshd opens, so the
#        editor's Remote-SSH server and its tools run with the proxy, the trust store, the credential
#        helpers and the SSH agent the cage's own processes run with. Each value goes in double
#        quotes, which pam_env takes off whole. The variables that name the session itself stay with
#        the session, and a value pam_env cuts short, one with a # or a line break or a closing
#        backslash, stays out with a warning.
#
# SEE ALSO
#        start.sh, compose.yaml, pam_env(8), images/cage/sshd.conf

set -euo pipefail

ENV_FILE="${O3S_ENV_FILE:-/etc/environment}"

skipped=()
{
  echo "# Generated from the cage's variables on every container start"
  # Write every variable the container runs with, by name
  while IFS= read -r name; do
    # Leave the variables that name the session itself to the session
    case "$name" in
      HOME|HOSTNAME|LOGNAME|MAIL|OLDPWD|PWD|SHELL|SHLVL|TERM|USER|_) continue ;;
    esac
    value="${!name}"
    # Leave out a value pam_env cuts short, and name it below
    if [[ "$value" == *'#'* || "$value" == *$'\n'* || "$value" == *'\' ]]; then
      skipped+=("$name")
      continue
    fi
    printf '%s="%s"\n' "$name" "$value"
  done < <(compgen -e | sort)
} > "$ENV_FILE.new"
mv "$ENV_FILE.new" "$ENV_FILE"

# Name every variable the sessions go without
if [ "${#skipped[@]}" -gt 0 ]; then
  echo "[o3s] WARNING: the cage's SSH sessions go without ${skipped[*]}, whose values /etc/environment cannot hold" >&2
fi
