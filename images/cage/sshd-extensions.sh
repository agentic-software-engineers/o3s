#!/bin/sh
# NAME
#        sshd-extensions.sh — keep the editor's extensions for the cage, and install the missing ones
#
# SYNOPSIS
#        sshd-extensions.sh --keep < extensions
#        sshd-extensions.sh
#
# DESCRIPTION
#        With --keep, runs as root when o3s raises the cage, and keeps the VS Code extensions the
#        home's merged devcontainer.json names, one publisher.name or publisher.name@version a line, in
#        a file root alone writes. Fails, and keeps the list as it was, on a line that names no
#        extension.
#
#        Without it, runs as the cage's user, apart from each connection sshd-stdio.sh serves, which
#        never waits on it. Waits up to 120 seconds for a VS Code server the editor brings into
#        ~/.vscode-server, takes the newest, and installs every kept extension it lists as missing
#        into the extensions folder every server there shares. The installs run with the variables
#        /etc/environment holds, the cage's proxy among them, read as the NAME="value" lines
#        environment.sh writes, whose values hold everything literally, so nothing in them runs. One
#        run at a time does the work, the whole run ends after 10 minutes, and each extension that
#        fails to install leaves one line in ~/.vscode-server/o3s-extensions.log.
#
# SEE ALSO
#        sshd-stdio.sh, internal/home/stack/cage/environment.sh, Dockerfile
set -eu

LIST=/etc/o3s/vscode-extensions
USER_HOME=/home/ubuntu
SERVERS="$USER_HOME/.vscode-server"
LOG="$SERVERS/o3s-extensions.log"
EXTENSION='^[A-Za-z0-9][A-Za-z0-9-]*\.[A-Za-z0-9][A-Za-z0-9-]*(@[A-Za-z0-9.+-]+)?$'

# Keep the list o3s hands over, where it names extensions alone
if [ "${1-}" = --keep ]; then
  mkdir -p "${LIST%/*}"
  new="$(mktemp "$LIST.XXXXXX")"
  trap 'rm -f "$new"' EXIT
  tr -d '\r' > "$new"
  # Refuse a line that names no extension
  if grep -vE "$EXTENSION" "$new" | grep -q .; then
    echo "sshd-extensions: standard input holds a line that names no extension" >&2
    exit 1
  fi
  chmod 0644 "$new"
  mv "$new" "$LIST"
  exit 0
fi

# Leave a cage without extensions to install alone
if [ ! -s "$LIST" ]; then
  exit 0
fi
# End the whole run after ten minutes
if [ -z "${O3S_EXTENSIONS_TIMED-}" ]; then
  export O3S_EXTENSIONS_TIMED=1
  exec timeout 600 "$0"
fi
mkdir -p "$USER_HOME/.cache"
exec 9> "$USER_HOME/.cache/o3s-extensions.lock"
# Leave the work to the run that holds it already
if ! flock -n 9; then
  exit 0
fi

waited=0
# Wait for a server the editor brings, up to 120 seconds
while :; do
  server="$(ls -1t "$SERVERS"/bin/*/bin/code-server "$SERVERS"/cli/servers/*/server/bin/code-server 2>/dev/null | head -n 1)" || true
  # Take the newest server once it answers
  if [ -n "$server" ] && "$server" --version </dev/null >/dev/null 2>&1; then
    break
  fi
  # Leave a connection that brought no server
  if [ "$waited" -ge 120 ]; then
    exit 0
  fi
  sleep 2
  waited=$((waited + 2))
done

set -- HOME="$USER_HOME" USER=ubuntu LOGNAME=ubuntu PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
environment=/etc/environment
# Run with the session's variables alone where the cage wrote none
if [ ! -r "$environment" ]; then
  environment=/dev/null
fi
# Take every NAME="value" line of /etc/environment, its value as it stands
while IFS= read -r line; do
  name="${line%%=*}"
  # Skip a line in another form
  case "$line" in
    [A-Za-z_]*=\"*\") ;;
    *) continue ;;
  esac
  # Skip a name that holds more than letters, digits and underscores
  case "$name" in
    *[!A-Za-z0-9_]*) continue ;;
  esac
  value="${line#*=\"}"
  set -- "$@" "$name=${value%\"}"
done < "$environment"

installed="$(env -i "$@" "$server" --list-extensions </dev/null 2>/dev/null | tr 'A-Z' 'a-z')" || installed=
# Install every kept extension the server lacks
while IFS= read -r extension; do
  # Skip an empty line
  if [ -z "$extension" ]; then
    continue
  fi
  # Skip an extension the server holds already, whatever its version
  if printf '%s\n' "$installed" | grep -qxF "$(printf '%s' "${extension%%@*}" | tr 'A-Z' 'a-z')"; then
    continue
  fi
  # Name an extension that fails to install in the log
  if ! out="$(env -i "$@" "$server" --install-extension "$extension" </dev/null 2>&1)"; then
    printf '%s %s: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$extension" "$(printf '%s\n' "$out" | tail -n 1)" >> "$LOG"
  fi
done < "$LIST"
