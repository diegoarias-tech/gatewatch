#!/bin/sh
# Usage: packaging/aur/update.sh VERSION CHECKSUMS_FILE  (VERSION without the leading v)
set -eu

[ $# -eq 2 ] || {
	echo "usage: $0 VERSION CHECKSUMS_FILE" >&2
	exit 2
}
version=$1
checksums=$2
dir=$(cd "$(dirname "$0")" && pwd)

sum() {
	awk -v f="gatewatch_${version}_linux_$1.tar.gz" '$2 == f { print $1 }' "$checksums"
}
amd64=$(sum amd64)
arm64=$(sum arm64)
[ -n "$amd64" ] && [ -n "$arm64" ] || {
	echo "no tarball checksums for $version in $checksums" >&2
	exit 1
}

for f in "$dir/PKGBUILD" "$dir/.SRCINFO"; do
	sed -e "s/^pkgver=.*/pkgver=${version}/" \
		-e "s/^pkgrel=.*/pkgrel=1/" \
		-e "s/^sha256sums_x86_64=.*/sha256sums_x86_64=('${amd64}')/" \
		-e "s/^sha256sums_aarch64=.*/sha256sums_aarch64=('${arm64}')/" \
		-e "s/\(pkgver = \).*/\1${version}/" \
		-e "s/\(pkgrel = \).*/\11/" \
		-e "s/\(sha256sums_x86_64 = \).*/\1${amd64}/" \
		-e "s/\(sha256sums_aarch64 = \).*/\1${arm64}/" \
		-e "s/[0-9][0-9.]*-x86_64\.tar\.gz::/${version}-x86_64.tar.gz::/" \
		-e "s/[0-9][0-9.]*-aarch64\.tar\.gz::/${version}-aarch64.tar.gz::/" \
		-e "s#download/v[^/]*/gatewatch_[^_]*_#download/v${version}/gatewatch_${version}_#" \
		"$f" >"$f.new"
	mv "$f.new" "$f"
done
