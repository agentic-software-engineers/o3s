# shellcheck shell=sh
#
# NAME
#        fetch.sh — the one function every download of the image's scripts runs through
#
# SYNOPSIS
#        . fetch.sh
#        fetch <url> <file>
#
# DESCRIPTION
#        Downloads the URL into the file, failing on an HTTP error. Retries a transient
#        failure, a timeout, a refused connection or an HTTP 408, 429, 500, 502, 503, 504, 522
#        or 524, five times with curl's growing wait between tries and the server's
#        Retry-After, and starts each try on an empty file. Sourced by build.sh and check.sh on the host and by
#        provision.sh in the build VM.
#
# SEE ALSO
#        build.sh, check.sh, provision.sh

# How many times a download retries a transient failure
FETCH_RETRIES=5

# Download a URL into a file, retrying a transient failure
fetch() {
	curl -fsSL --retry "${FETCH_RETRIES}" --retry-connrefused -o "$2" "$1"
}
