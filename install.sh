#!/bin/sh
# NAME
#        install.sh — installs the o3s binary and the devcontainer CLI it rebuilds the cage with
#
# SYNOPSIS
#        curl -fsSL https://github.com/agentic-software-engineers/o3s/releases/latest/download/install.sh | sh
#        sh install.sh [--rc | --version <X.Y.Z[-rc.N]>] [--no-devcontainer]
#
# DESCRIPTION
#        Downloads the o3s binary of a release for this host, checks it against the release's
#        checksums, installs it to ~/.local/bin under its channel's name, and names the command
#        that verifies its build attestation by hand. The latest stable release goes to
#        o3s-latest, which o3s links to. --rc takes the newest release candidate where it ranks
#        above the latest release, and the latest release otherwise, as o3s-rc, and --version a
#        given release as o3s-<version>. Each updates within its channel. Then installs the
#        devcontainer CLI o3s rebuilds the cage with, with its own Node, into
#        ~/.local/share/o3s/devcontainers.
#
# ENVIRONMENT
#        O3S_INSTALL_DIR             where the binary goes (default: ~/.local/bin)
#        O3S_RELEASE_URL             where the release's files come from (default: GitHub releases)
#        O3S_RELEASES_FEED           the releases feed --rc reads (default: GitHub's releases.atom)
#        O3S_RELEASES_URL            the releases page --rc reads the latest from (default: GitHub releases)
#        XDG_DATA_HOME               the data folder o3s keeps its devcontainer CLI in (default: ~/.local/share)
#
# SEE ALSO
#        o3s init, .github/workflows/publish.yaml
set -eu

repo="agentic-software-engineers/o3s"
signer="${repo}/.github/workflows/publish.yaml"

# The devcontainer CLI's installer at a pinned tag, and the checksum it has there.
devcontainers_version="0.90.0"
devcontainers_installer_sha256="137e273aea49666a6ed9b5b0796153efc5873d8778f69ce552beb6ff3fab2d69"

# say prints a line for the user.
say() {
	printf '%s\n' "$*"
}

# die names why the install stops, and stops it.
die() {
	printf 'install.sh: %s\n' "$*" >&2
	exit 1
}

# fetch downloads a URL into a file, over HTTPS alone for the default addresses, and retries a transient failure, a
# timeout, a refused connection or a passing HTTP error such as 503, with curl's growing wait between tries. Any further
# arguments go to curl as they stand.
fetch() {
	url="$1"
	out="$2"
	shift 2
	# The protocol flags split into words on purpose
	# shellcheck disable=SC2086
	curl -fsSL --retry 5 --retry-connrefused ${proto} -o "${out}" "$@" "${url}"
}

# latest_release reads the version the releases page's latest address leads to, as o3s update does.
latest_release() {
	fetch "$1/latest" /dev/null --head --write-out '%{url_effective}' | sed 's|.*/tag/v||'
}

# check_sums checks every file a checksum list names in the folder that holds it, with the checksum tool the host carries.
check_sums() {
	# Check with sha256sum where the host has it, and with macOS's shasum otherwise
	if command -v sha256sum >/dev/null 2>&1; then
		(cd "$1" && sha256sum -c "$2" >/dev/null 2>&1)
	else
		(cd "$1" && shasum -a 256 -c "$2" >/dev/null 2>&1)
	fi
}

# highest_release picks the highest release among the versions it reads, one per line, as o3s update does: a release
# names three numbers and a release candidate's -rc.N where it is one, ranks by semver, and stands above its
# candidates.
highest_release() {
	awk '
		# Rank every version that names a release, as major, minor, patch, release over candidate, and candidate
		/^(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)(-rc[.](0|[1-9][0-9]*))?$/ {
			n = split($0, part, /[.-]/)
			key[1] = part[1] + 0
			key[2] = part[2] + 0
			key[3] = part[3] + 0
			key[4] = (n == 3)
			key[5] = (n == 5) ? part[5] + 0 : 0
			# Compare the version with the highest so far, number by number
			for (i = 1; i <= 5; i++) {
				# Stop at the first number that differs, or at once for the first version
				if (best == "" || key[i] != top[i]) {
					break
				}
			}
			# Take the version as the highest where it ranks above
			if (best == "" || (i <= 5 && key[i] > top[i])) {
				best = $0
				# Keep every number of the new highest
				for (j = 1; j <= 5; j++) {
					top[j] = key[j]
				}
			}
		}
		END {
			print best
		}
	'
}

version=""
channel="latest"
devcontainer="yes"
# Read every option
while [ $# -gt 0 ]; do
	# Take each option the script knows, and name any other
	case "$1" in
	--version)
		[ $# -ge 2 ] || die "--version needs a version, as in --version 1.0.0 or --version 1.0.0-rc.1"
		version="${2#v}"
		channel="pinned"
		shift 2
		;;
	--rc)
		channel="rc"
		shift
		;;
	--no-devcontainer)
		devcontainer="no"
		shift
		;;
	--preview)
		# Take the flag of the VM's preview as it stands, the VM being the default now
		shift
		;;
	-h | --help)
		say "Usage: sh install.sh [--rc | --version <X.Y.Z[-rc.N]>] [--no-devcontainer]"
		exit 0
		;;
	*)
		die "unknown option $1, see --help"
		;;
	esac
done

kernel=$(uname -s)
arch=$(uname -m)
# Accept the kernels o3s ships for
case "${kernel}" in
Linux | Darwin) ;;
*) die "o3s runs on Linux and macOS, and this host runs ${kernel}" ;;
esac
# Name each architecture by the name the release gives it
case "${arch}" in
x86_64 | amd64) arch="amd64" ;;
aarch64 | arm64) arch="arm64" ;;
*) die "o3s ships for amd64 and arm64, and this host is ${arch}" ;;
esac
os=$(printf '%s' "${kernel}" | tr '[:upper:]' '[:lower:]')
asset="o3s-${os}-${arch}"

data="${HOME}/.local/share"
# Follow the data folder the environment names, where it is absolute as the XDG spec asks
case "${XDG_DATA_HOME:-}" in
/*) data="${XDG_DATA_HOME}" ;;
esac
prefix="${data}/o3s/devcontainers"
# Name the tools the devcontainer CLI's installer unpacks Node with, before anything installs
if [ "${devcontainer}" = "yes" ] && [ ! -x "${prefix}/bin/devcontainer" ]; then
	# Check each tool in turn
	for tool in tar xz; do
		command -v "${tool}" >/dev/null 2>&1 ||
			die "the devcontainer CLI's installer needs tar and xz to unpack Node, so install them, or run install.sh with --no-devcontainer"
	done
fi

proto="--proto =https --tlsv1.2"
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT
# Take the newest release for the release candidates' channel: the highest candidate the releases feed names where it
# ranks above the latest release, which a stable release becomes once it passes its smoke test
if [ "${channel}" = "rc" ]; then
	page="https://github.com/${repo}/releases"
	# Read the releases page from where the environment points, a mirror or a test, over any protocol
	if [ -n "${O3S_RELEASES_URL:-}" ]; then
		page="${O3S_RELEASES_URL%/}"
		proto=""
	fi
	latest=$(latest_release "${page}" | highest_release) || latest=""
	[ -n "${latest}" ] || die "no latest release on the releases page ${page}"
	proto="--proto =https --tlsv1.2"
	feed="https://github.com/${repo}/releases.atom"
	# Read the feed from where the environment points, a mirror or a test, over any protocol
	if [ -n "${O3S_RELEASES_FEED:-}" ]; then
		feed="${O3S_RELEASES_FEED}"
		proto=""
	fi
	fetch "${feed}" "${tmp}/releases.atom" || die "failed to read the releases feed ${feed}"
	version=$({
		grep -o 'releases/tag/v[^"]*-rc[.][^"]*' "${tmp}/releases.atom" | sed 's|.*/tag/v||' || true
		echo "${latest}"
	} | highest_release)
	say "Taking the newest release, ${version}"
	proto="--proto =https --tlsv1.2"
fi
base="https://github.com/${repo}/releases/latest/download"
# Take the release the user named
if [ -n "${version}" ]; then
	base="https://github.com/${repo}/releases/download/v${version}"
fi
# Take the files from where the environment points, a mirror or a test, over any protocol
if [ -n "${O3S_RELEASE_URL:-}" ]; then
	base="${O3S_RELEASE_URL}"
	proto=""
fi

fetch "${base}/${asset}" "${tmp}/${asset}" || die "failed to download ${asset} from ${base}"
fetch "${base}/checksums.txt" "${tmp}/checksums.txt" || die "failed to download checksums.txt from ${base}"
grep "  ${asset}\$" "${tmp}/checksums.txt" >"${tmp}/${asset}.sha256" || die "checksums.txt names no ${asset}"
check_sums "${tmp}" "${asset}.sha256" || die "${asset} differs from its line in checksums.txt, so the download stays uninstalled"

dir="${O3S_INSTALL_DIR:-${HOME}/.local/bin}"
mkdir -p "${dir}"
name="o3s-${channel}"
# Name a pinned binary after the release it keeps
if [ "${channel}" = "pinned" ]; then
	name="o3s-${version}"
fi
install -m 0755 "${tmp}/${asset}" "${dir}/${name}"
# Link o3s to the stable channel's binary
if [ "${channel}" = "latest" ]; then
	ln -sfn "${name}" "${dir}/o3s"
fi
say "Installed $("${dir}/${name}" --version) to ${dir}/${name}"
say "Verify its build attestation with: gh attestation verify ${dir}/${name} --repo ${repo} --signer-workflow ${signer}"
# Show how to reach the binary from a folder outside the PATH
case ":${PATH}:" in
*":${dir}:"*) ;;
*) say "Add ${dir} to your PATH: export PATH=\"${dir}:\$PATH\"" ;;
esac

# Install the devcontainer CLI, which o3s rebuilds the cage with
if [ "${devcontainer}" = "yes" ]; then
	# Keep a devcontainer CLI the host holds already
	if [ -x "${prefix}/bin/devcontainer" ]; then
		say "Found the devcontainer CLI in ${prefix}"
	else
		proto="--proto =https --tlsv1.2"
		fetch "https://raw.githubusercontent.com/devcontainers/cli/v${devcontainers_version}/scripts/install.sh" "${tmp}/devcontainers.sh" ||
			die "failed to download the devcontainer CLI's installer"
		printf '%s  devcontainers.sh\n' "${devcontainers_installer_sha256}" >"${tmp}/devcontainers.sha256"
		check_sums "${tmp}" "devcontainers.sha256" || die "the devcontainer CLI's installer differs from its pinned checksum"
		# Make the folder above the CLI's, which its installer asks to be writable
		mkdir -p "$(dirname "${prefix}")" || die "failed to create $(dirname "${prefix}")"
		sh "${tmp}/devcontainers.sh" --prefix "${prefix}" --version "${devcontainers_version}"
	fi
fi

say ""
command="${name}"
# Call the stable channel by its link
if [ "${channel}" = "latest" ]; then
	command="o3s"
fi
say "Next: ${command} init"
