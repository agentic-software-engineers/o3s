#!/usr/bin/env bash
#
# NAME
#        update.sh — fetch the OCSF JSON schemas the audit tests check events against
#
# SYNOPSIS
#        update.sh [v<version>/<class>[@<profile>+<profile>].json]...
#
# DESCRIPTION
#        Fetches one JSON schema per event class and set of profiles from the OCSF schema server,
#        at https://schema.ocsf.io/schema/<version>/classes/<class>?profiles=<profile>,<profile>.
#        The server serves the route /schema/classes/:id (ocsf/ocsf-server,
#        lib/schema_web/router.ex) and schema.ocsf.io puts each version's server under its
#        version. The files follow OpenShell's crates/openshell-ocsf-validate/schemas/update.sh:
#        each is v<version>/<class>@<profile>+<profile>.json with the profiles sorted, written
#        with sorted keys so a fetch shows changed content alone.
#
#        Fetches the files named, new ones included, or every file under v*/ when the call names
#        none, and prints for each whether it changed. Running it with no arguments produces every
#        vendored file, and git diff shows what a fetch changed.
#
# SEE ALSO
#        ../../schema_test.go

set -euo pipefail

# The server every schema comes from
SERVER=https://schema.ocsf.io

# Fetch one file's class with its profiles and report whether its content changed
fetch() {
	set -euo pipefail
	local file="$1" name version class profiles="" tmp state
	name="$(basename "${file}" .json)"
	version="$(basename "$(dirname "${file}")")"
	version="${version#v}"
	class="${name%%@*}"
	# Join the profiles the name lists with commas
	if [[ "${name}" == *@* ]]; then
		profiles="${name#*@}"
		profiles="${profiles//+/,}"
	fi
	tmp="$(mktemp)"
	curl -sSfL --retry 3 --max-time 600 "${SERVER}/schema/${version}/classes/${class}?profiles=${profiles}" |
		python3 -I -m json.tool --indent 2 --sort-keys >"${tmp}"
	chmod 644 "${tmp}"
	mkdir -p "$(dirname "${file}")"
	state=updated
	# Name a file whose content stayed the same
	if cmp -s "${tmp}" "${file}"; then
		state=unchanged
	fi
	mv "${tmp}" "${file}"
	echo "${state} v${version}/${name}.json"
}
export SERVER
export -f fetch

# Take the files named, or every file vendored
if [[ $# -gt 0 ]]; then
	printf '%s\0' "$@"
else
	find "$(cd "$(dirname "$0")" && pwd)" -path '*/v*/*.json' -print0 | sort -z
fi | xargs -0 -n 1 -P 2 bash -c 'fetch "$0"'
