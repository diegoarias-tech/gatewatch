#!/bin/sh
set -eu

usage() {
	cat <<'EOF'
Usage: fetch-geoip.sh TARGET_DIR

Downloads the current month's DB-IP Lite country and ASN databases (MMDB),
falling back to last month's while the new ones are not yet published, and
writes dbip-country-lite.mmdb and dbip-asn-lite.mmdb to TARGET_DIR.

The DB-IP Lite databases are licensed under Creative Commons Attribution 4.0
(CC BY 4.0). Anything that ships them must credit DB-IP with a link:
  IP Geolocation by DB-IP (https://db-ip.com)
EOF
}

base_url=${GEOIP_BASE_URL:-https://download.db-ip.com/free}

die() {
	printf 'fetch-geoip: %s\n' "$*" >&2
	exit 1
}

last_month() {
	year=$(date -u +%Y)
	month=$(date -u +%m)
	month=${month#0}
	if [ "$month" -eq 1 ]; then
		year=$((year - 1))
		month=12
	else
		month=$((month - 1))
	fi
	printf '%04d-%02d\n' "$year" "$month"
}

is_mmdb() {
	[ -s "$1" ] || return 1
	tail -c 131072 "$1" | od -An -tx1 | tr -d ' \n' | grep -q 'abcdef4d61784d696e642e636f6d'
}

fetch() {
	edition=$1
	dest="$target/dbip-$edition-lite.mmdb"
	tmp=$(mktemp "$target/.dbip-$edition.XXXXXX")
	for month in "$(date -u +%Y-%m)" "$(last_month)"; do
		url="$base_url/dbip-$edition-lite-$month.mmdb.gz"
		if curl -fsSL --retry 3 --proto '=https' "$url" | gunzip -c >"$tmp" 2>/dev/null && is_mmdb "$tmp"; then
			mv "$tmp" "$dest"
			printf 'fetch-geoip: %s from %s\n' "$dest" "$url"
			return 0
		fi
	done
	rm -f "$tmp"
	die "no valid $edition database for this month or last month"
}

[ $# -eq 1 ] || {
	usage >&2
	exit 2
}
case $1 in
-h | --help)
	usage
	exit 0
	;;
esac

target=$1
mkdir -p "$target"
fetch country
fetch asn
