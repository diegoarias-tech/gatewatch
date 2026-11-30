#!/bin/sh
set -e

# deb: remove|purge|upgrade|... ; rpm: 0 on erase, 1+ on upgrade ; pacman: old version, never on upgrade.
case "${1:-}" in
	upgrade | failed-upgrade | deconfigure) exit 0 ;;
	0 | '' | *[!0-9]*) ;;
	*) exit 0 ;;
esac

if ! gatewatch uninstall --yes >/dev/null 2>&1; then
	echo "gatewatch: could not remove the PAM line and drop-ins; check /etc/pam.d/sshd and /etc/systemd/system/gatewatch.service.d" >&2
fi

[ -d /run/systemd/system ] || exit 0

systemctl --no-reload disable --now gatewatch.service >/dev/null 2>&1 || :
