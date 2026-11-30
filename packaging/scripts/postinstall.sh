#!/bin/sh
set -e

[ -d /run/systemd/system ] || exit 0

systemctl daemon-reload >/dev/null 2>&1 || :
# try-restart only restarts a running unit, so a fresh install never starts before setup.
systemctl try-restart gatewatch.service >/dev/null 2>&1 || :

if [ ! -f /etc/gatewatch/config.toml ]; then
	echo "gatewatch is installed. Run 'sudo gatewatch setup' to connect Slack and start it."
fi
