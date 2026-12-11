#!/bin/sh
# NAME
#        rulesets.sh — keep the repository's live rulesets and settings equal to their files
#
# SYNOPSIS
#        .github/rulesets/rulesets.sh check
#        .github/rulesets/rulesets.sh apply
#
# DESCRIPTION
#        check fails where a live ruleset is missing or differs from the JSON file of this
#        folder that defines it, or where a repository setting differs from .github/repository.json.
#        apply creates or updates the live rulesets from their files and sets the repository's
#        settings from theirs, a step for admins.
#
# SEE ALSO
#        .github/workflows/rulesets.yaml, main.json, .github/repository.json
set -eu

repo="${GITHUB_REPOSITORY:-agentic-software-engineers/o3s}"
dir="$(dirname "$0")"
settings="$(dirname "$dir")/repository.json"

# drift prints how a live ruleset differs from its file: every value of the file must equal the live one, while the
# live ruleset may hold fields the file leaves out, such as its id. Rules compare by type, and a live rule the file
# lacks is a difference too. The bypass actors compare where the API shows them, which it does to admins alone.
drift() {
	jq -rn --argjson want "$1" --argjson live "$2" '
		def diff($path; $w; $l):
			if ($w | type) == "object" then
				$w | keys[] as $k | diff("\($path).\($k)"; $w[$k]; ($l // {})[$k])
			elif ($w | type) == "array" then
				if ($l | type) != "array" or ($w | length) != ($l | length) then "\($path): \($w) in the file, \($l) live"
				else range($w | length) as $i | diff("\($path)[\($i)]"; $w[$i]; $l[$i]) end
			elif $w != $l then "\($path): \($w) in the file, \($l) live"
			else empty end;
		($want | del(.rules, .bypass_actors)) as $top | diff(""; $top; $live),
		(if $live.bypass_actors == null then empty else diff(".bypass_actors"; $want.bypass_actors; $live.bypass_actors) end),
		(($live.rules // []) | map({(.type): .}) | add // {}) as $byType |
		($want.rules[] | if $byType[.type] == null then ".rules.\(.type): in the file, not live" else diff(".rules.\(.type)"; .; $byType[.type]) end),
		(($live.rules // [])[] | select(.type as $t | $want.rules | map(.type) | index($t) | not)
			| ".rules.\(.type): live, not in the file")'
}

# id prints the id of the repository's own ruleset of the name given, empty where it lacks one.
id() {
	gh api "repos/$repo/rulesets?includes_parents=false&per_page=100" --jq ".[] | select(.name == \"$1\") | .id"
}

# settings_drift prints every repository setting whose live value differs from its file, comparing the settings the
# API shows to the caller.
settings_drift() {
	jq -rn --argjson want "$1" --argjson live "$2" '
		$want | keys[] as $k | select($live[$k] != null and $live[$k] != $want[$k])
		| ".\($k): \($want[$k]) in the file, \($live[$k]) live"'
}

# check names every ruleset that is missing or differs from its file, and every repository setting that differs from
# its file, and fails where one does.
check() {
	failed=0
	diffs="$(settings_drift "$(cat "$settings")" "$(gh api "repos/$repo")")"
	# Name every repository setting that drifted from its file
	if [ -n "$diffs" ]; then
		echo "::error file=$settings::The settings of $repo differ from $settings. Apply the file, or update it to match the settings:%0A$(printf '%s' "$diffs" | sed ':a;N;$!ba;s/\n/%0A/g')"
		failed=1
	else
		echo "The settings of $repo match $settings."
	fi
	# Check every ruleset this folder defines
	for file in "$dir"/*.json; do
		name="$(jq -r .name "$file")"
		rid="$(id "$name")"
		# Name a ruleset still waiting to be applied
		if [ -z "$rid" ]; then
			echo "::error file=$file::$repo has no ruleset named \"$name\". An admin applies it with .github/rulesets/rulesets.sh apply."
			failed=1
			continue
		fi
		diffs="$(drift "$(cat "$file")" "$(gh api "repos/$repo/rulesets/$rid")")"
		# Name every difference of a ruleset that drifted from its file
		if [ -n "$diffs" ]; then
			echo "::error file=$file::The ruleset \"$name\" ($rid) differs from $file. Apply the file, or update it to match the settings:%0A$(printf '%s' "$diffs" | sed ':a;N;$!ba;s/\n/%0A/g')"
			failed=1
		else
			echo "The ruleset \"$name\" ($rid) matches $file."
		fi
	done
	return "$failed"
}

# apply creates or updates every ruleset this folder defines and sets the repository's settings from their file,
# which takes an admin of the repository.
apply() {
	gh api -X PATCH "repos/$repo" --input "$settings" --jq '"Updated the settings of \(.full_name)"'
	# Apply every ruleset this folder defines
	for file in "$dir"/*.json; do
		rid="$(id "$(jq -r .name "$file")")"
		# Create a ruleset the repository lacks, and update one it holds
		if [ -z "$rid" ]; then
			gh api -X POST "repos/$repo/rulesets" --input "$file" --jq '"Created \(.name) (\(.id))"'
		else
			gh api -X PUT "repos/$repo/rulesets/$rid" --input "$file" --jq '"Updated \(.name) (\(.id))"'
		fi
	done
}

# Run the command asked for
case "${1:-}" in
check) check ;;
apply) apply ;;
*)
	echo "usage: .github/rulesets/rulesets.sh check|apply" >&2
	exit 2
	;;
esac
