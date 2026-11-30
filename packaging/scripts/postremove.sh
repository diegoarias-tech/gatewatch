#!/bin/sh
set -e

if [ "${1:-}" = purge ]; then
	rm -rf /etc/gatewatch /var/lib/gatewatch /var/lib/private/gatewatch
fi

[ -d /run/systemd/system ] || exit 0

systemctl daemon-reload >/dev/null 2>&1 || :
