#!/bin/sh
# gatewatch installer: https://github.com/diegoarias-tech/gatewatch
#
#   curl -fsSL https://github.com/diegoarias-tech/gatewatch/releases/latest/download/install.sh | sh
#   curl -fsSL .../install.sh | sh -s -- --version v1.2.0 --yes
set -eu

REPO="diegoarias-tech/gatewatch"
IDENTITY_RE="^https://github.com/${REPO}/\.github/workflows/release\.yml@refs/tags/v"
ISSUER="https://token.actions.githubusercontent.com"

version=""
dry_run=0
no_setup=0
assume_yes=0
skip_verify=0
tmp=""

usage() {
	cat <<'EOF'
Install gatewatch from its signed GitHub release.

Usage: install.sh [options]

  --version vX.Y.Z   install this release instead of the latest
  --dry-run          download and verify, print every action, change nothing
  --no-setup         install only, do not start 'gatewatch setup'
  --yes              do not ask for confirmation
  --insecure-skip-verify
                     install even when cosign is missing and the
                     signature cannot be checked
  --help             show this help

Supported: Debian 12 and 13, Ubuntu 22.04, 24.04 and 26.04, Arch Linux; amd64 and arm64.
EOF
}

if [ -t 2 ]; then
	bold=$(printf '\033[1m')
	dim=$(printf '\033[2m')
	red=$(printf '\033[31m')
	green=$(printf '\033[32m')
	reset=$(printf '\033[0m')
else
	bold="" dim="" red="" green="" reset=""
fi

say() { printf '  %s\n' "$*" >&2; }
ok() { printf '  %s%s%s %s\n' "$green" "ok" "$reset" "$*" >&2; }
die() {
	printf '  %s%s%s %s\n' "$red" "error" "$reset" "$*" >&2
	exit 1
}

run() {
	if [ "$dry_run" -eq 1 ]; then
		printf '  %swould run:%s %s\n' "$dim" "$reset" "$*" >&2
		return 0
	fi
	"$@"
}

cleanup() {
	if [ -n "$tmp" ]; then
		rm -rf "$tmp"
	fi
}

while [ $# -gt 0 ]; do
	case "$1" in
	--version)
		[ $# -ge 2 ] || die "--version needs a tag, such as v1.2.0"
		version=$2
		shift 2
		;;
	--version=*)
		version=${1#--version=}
		shift
		;;
	--dry-run) dry_run=1 && shift ;;
	--no-setup) no_setup=1 && shift ;;
	--yes | -y) assume_yes=1 && shift ;;
	--insecure-skip-verify) skip_verify=1 && shift ;;
	--help | -h) usage && exit 0 ;;
	*) die "unknown option '$1' (see --help)" ;;
	esac
done

case "$version" in
'' | v[0-9]*.[0-9]*.[0-9]*) ;;
*) die "--version takes a tag such as v1.2.0, got '$version'" ;;
esac

[ "$(uname -s)" = "Linux" ] || die "gatewatch runs on Linux only"

sudo=""
if [ "$(id -u)" -ne 0 ]; then
	command -v sudo >/dev/null 2>&1 || die "run as root, or install sudo"
	sudo="sudo"
fi

for tool in curl sha256sum; do
	command -v "$tool" >/dev/null 2>&1 || die "'$tool' is required"
done

[ -r /etc/os-release ] || die "cannot read /etc/os-release to identify this system"
# shellcheck disable=SC1091
. /etc/os-release
distro=${ID:-unknown}
release=${VERSION_ID:-}

case "$distro:$release" in
debian:12 | debian:13 | ubuntu:22.04 | ubuntu:24.04 | ubuntu:26.04) family=deb ;;
arch:* | archarm:*) family=arch ;;
*) die "${PRETTY_NAME:-$distro $release} is not supported. Supported: Debian 12 and 13, Ubuntu 22.04, 24.04 and 26.04, Arch Linux." ;;
esac

case "$(uname -m)" in
x86_64 | amd64) deb_arch=amd64 pkg_arch=x86_64 ;;
aarch64 | arm64) deb_arch=arm64 pkg_arch=aarch64 ;;
*) die "$(uname -m) is not supported. Supported: amd64 and arm64." ;;
esac

if [ -n "$version" ]; then
	base="https://github.com/${REPO}/releases/download/${version}"
else
	base="https://github.com/${REPO}/releases/latest/download"
fi

tmp=$(mktemp -d "${TMPDIR:-/tmp}/gatewatch.XXXXXX")
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
chmod 0755 "$tmp"

fetch() {
	curl --proto '=https' --tlsv1.2 -fsSL --retry 3 -o "$tmp/$1" "$base/$1" || die "could not download $base/$1"
}

printf '\n  %sgatewatch%s %s%s%s\n\n' "$bold" "$reset" "$dim" "${PRETTY_NAME:-$distro} ($deb_arch)" "$reset" >&2

fetch checksums.txt
fetch checksums.txt.sigstore.json

if [ "$family" = deb ]; then
	pattern="gatewatch_[0-9][^ ]*_${deb_arch}\.deb"
else
	pattern="gatewatch-[0-9][^ ]*-${pkg_arch}\.pkg\.tar\.zst"
fi
pkg=$(awk -v re="^${pattern}\$" '$2 ~ re { print $2; exit }' "$tmp/checksums.txt")
[ -n "$pkg" ] || die "the release has no package for this system"

if command -v cosign >/dev/null 2>&1; then
	cosign verify-blob \
		--bundle "$tmp/checksums.txt.sigstore.json" \
		--certificate-identity-regexp "$IDENTITY_RE" \
		--certificate-oidc-issuer "$ISSUER" \
		"$tmp/checksums.txt" >/dev/null 2>&1 || die "the signature on checksums.txt does not verify"
	ok "signature verified with cosign"
else
	say "${red}cosign not found, so the signature on checksums.txt cannot be checked.${reset}"
	case "$distro:$release" in
	debian:13 | ubuntu:26.04) say "install it with: ${bold}${sudo:+$sudo }apt-get install cosign${reset}" ;;
	arch:* | archarm:*) say "install it with: ${bold}${sudo:+$sudo }pacman -S cosign${reset}" ;;
	*) say "install the cosign .deb from ${bold}https://github.com/sigstore/cosign/releases${reset}" ;;
	esac
	say "${dim}or check it yourself: cosign verify-blob --bundle checksums.txt.sigstore.json --certificate-identity-regexp '$IDENTITY_RE' --certificate-oidc-issuer $ISSUER checksums.txt${reset}"
	if [ "$skip_verify" -eq 1 ] || [ "$dry_run" -eq 1 ]; then
		say "${red}continuing without a signature check${reset}"
	elif [ "$assume_yes" -eq 1 ] || ! (: </dev/tty) 2>/dev/null; then
		die "refusing to install unsigned; install cosign, or pass --insecure-skip-verify"
	else
		printf '  install without a signature check? [y/N] ' >&2
		read -r answer </dev/tty || answer=n
		case "$answer" in
		y | Y | yes | YES) ;;
		*) die "cancelled, nothing was changed" ;;
		esac
	fi
fi

say "downloading $pkg"
fetch "$pkg"
(cd "$tmp" && grep " ${pkg}\$" checksums.txt | sha256sum -c --status -) || die "checksum mismatch for $pkg"
ok "sha256 verified"

if [ "$dry_run" -eq 0 ] && [ "$assume_yes" -eq 0 ]; then
	[ -r /dev/tty ] || die "no terminal to confirm on; pass --yes to install unattended"
	printf '  install %s? [Y/n] ' "$pkg" >&2
	read -r answer </dev/tty || answer=n
	case "$answer" in
	'' | y | Y | yes | YES) ;;
	*) die "cancelled, nothing was changed" ;;
	esac
fi

if [ "$family" = deb ]; then
	run $sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y "$tmp/$pkg"
else
	run $sudo pacman -U --noconfirm "$tmp/$pkg"
fi
[ "$dry_run" -eq 1 ] || ok "installed $(gatewatch version 2>/dev/null || echo "$pkg")"

if [ "$no_setup" -eq 1 ]; then
	say "next: ${bold}sudo gatewatch setup${reset}"
	exit 0
fi
if [ "$dry_run" -eq 1 ]; then
	run $sudo gatewatch setup
	exit 0
fi
if [ ! -r /dev/tty ]; then
	say "no terminal for the setup; run ${bold}sudo gatewatch setup${reset} when you are at one"
	exit 0
fi

cleanup
trap - EXIT
exec $sudo gatewatch setup </dev/tty
