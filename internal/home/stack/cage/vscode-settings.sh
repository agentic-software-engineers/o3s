#!/usr/bin/env bash
#
# NAME
#        vscode-settings.sh — keep the editor's GitHub sign-in out of git in the cage
#
# DESCRIPTION
#        Runs as the cage's user at every container start. Sets github.gitAuthentication and
#        git.terminalAuthentication to false in the Machine settings the VS Code server in the cage
#        reads for every window that connects to it, so git in the cage asks o3s's credential helper
#        and never the editor's GitHub sign-in through VS Code's askpass. Keeps every other key the
#        settings hold. Fails, and keeps the settings as they are, where they fail to read as JSON,
#        such as JSON with comments or trailing commas, which VS Code allows: these settings only spare
#        the user a sign-in prompt, while o3s's own VS Code instance, which holds no sign-in, keeps the
#        editor's sign-ins out of the cage.
#
# SEE ALSO
#        start.sh, helpers.sh

set -euo pipefail

# The Machine settings of the VS Code server in the cage, open to a test that points them elsewhere
SETTINGS="${O3S_VSCODE_SETTINGS:-$HOME/.vscode-server/data/Machine/settings.json}"

mkdir -p "$(dirname "$SETTINGS")"
# Start from the settings the user kept, and from none where they hold nothing
source_file="$SETTINGS"
if [ ! -s "$SETTINGS" ]; then
  source_file=/dev/null
fi
new="$(mktemp "$SETTINGS.XXXXXX")"
trap 'rm -f "$new"' EXIT
yq -p=json -o=json '.["github.gitAuthentication"] = false | .["git.terminalAuthentication"] = false' "$source_file" > "$new"
chmod 0644 "$new"
mv "$new" "$SETTINGS"
