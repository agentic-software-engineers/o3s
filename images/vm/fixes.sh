#!/usr/bin/env bash
#
# NAME
#        fixes.sh — list the security fixes a new build of the VM image carries over the one homes take
#
# SYNOPSIS
#        fixes.sh <new-packages.txt> <current-packages.txt> <security.txt>
#
# DESCRIPTION
#        Compares two builds' package lists, the o3s-vm-<arch>.packages.txt build.sh writes,
#        against what the security pocket publishes, the list security.sh prints. A package
#        both builds hold counts where the pocket publishes a version above the current
#        build's and at or below the new build's, by dpkg's order of versions, so a fix counts
#        too where the new build takes a later version from the -updates pocket that carries
#        it. Prints each such package as "package<TAB>current<TAB>new<TAB>fix", one per line;
#        an empty list means the new build carries no security fix over the current one.
#
# SEE ALSO
#        security.sh, build.sh, .github/workflows/vm-image-release.yaml

set -euo pipefail

# The packages both builds hold at different versions, each by its name without an architecture
changed() {
	join -t $'\t' <(sed 's/:[a-z0-9]*\t/\t/' "$2" | sort -t $'\t' -k 1,1) \
		<(sed 's/:[a-z0-9]*\t/\t/' "$1" | sort -t $'\t' -k 1,1) |
		awk -F '\t' '$2 != $3'
}

# Pair each changed package with every version the pocket publishes of it, and keep the first that the new build
# reaches and the current one lacks
join -t $'\t' <(changed "$1" "$2") <(sort -t $'\t' -k 1,1 "$3") |
	while IFS=$'\t' read -r package current new fix; do
		if dpkg --compare-versions "${current}" lt "${fix}" && dpkg --compare-versions "${new}" ge "${fix}"; then
			printf '%s\t%s\t%s\t%s\n' "${package}" "${current}" "${new}" "${fix}"
		fi
	done | sort -u -t $'\t' -k 1,1
