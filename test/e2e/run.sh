#!/usr/bin/env bash
# Usage: test/e2e/run.sh <debian-12|debian-13|ubuntu-22.04|ubuntu-24.04|ubuntu-26.04|archlinux> [dist-dir]
set -euo pipefail

distro=${1:?usage: test/e2e/run.sh <debian-12|debian-13|ubuntu-22.04|ubuntu-24.04|ubuntu-26.04|archlinux> [dist-dir]}
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
dist=$(cd "${2:-$root/dist}" && pwd)
[ -f "$here/images/$distro/Dockerfile" ] || { echo "unknown distro: $distro" >&2; exit 64; }

name="gatewatch-e2e-$distro"
image="gatewatch-e2e:$distro"
user=gwtester
second=gwtest2
channel=C0123456789
port=${FAKESLACK_PORT:-8099}
work=$(mktemp -d)
out=${E2E_OUT:-$work/out}
mkdir -p "$out"
token="xoxb-e2e-$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')"
ghost="ghost$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
watch=logins,failures,privilege,accounts,files,ports,boot
current=""
fake_pid=""

step_started=$SECONDS
say() { printf '\n==> %s\n' "$*"; current=$*; step_started=$SECONDS; }
pass() { printf 'PASS  %s (%ss)\n' "${1:-$current}" "$((SECONDS - step_started))"; }
fail() { printf 'FAIL  %s\n' "${1:-$current}" >&2; exit 1; }
check() {
	local what=$1
	shift
	step_started=$SECONDS
	if "$@"; then pass "$what"; else fail "$what"; fi
}

in_box() { docker exec "$name" "$@"; }
requests() { curl -fsS "$fake/requests"; }
reset_fake() { curl -fsS -X POST "$fake/reset" >/dev/null; }
jqe() { jq -e "$@" >/dev/null; }
count_method() { requests | jq -s --arg m "$1" '[.[] | select(.method == $m)] | length'; }

diagnostics() {
	in_box journalctl -u gatewatch --no-pager >"$out/gatewatch.journal" 2>&1 || true
	in_box journalctl --no-pager >"$out/full.journal" 2>&1 || true
	cp "$work/fakeslack.jsonl" "$out/" 2>/dev/null || true
	printf '\n--- gatewatch journal (last 80 lines) ---\n' >&2
	tail -n 80 "$out/gatewatch.journal" >&2 || true
	printf '\n--- fakeslack calls ---\n' >&2
	jq -c '{seq, method, authorized, ts}' "$work/fakeslack.jsonl" >&2 || true
}

cleanup() {
	local status=$?
	if [ "$status" -ne 0 ]; then
		printf '\nFAIL  %s: e2e on %s stopped at "%s"\n' "$distro" "$distro" "$current" >&2
		diagnostics
	fi
	docker rm -f "$name" >/dev/null 2>&1 || true
	if [ -n "$fake_pid" ]; then kill "$fake_pid" 2>/dev/null || true; fi
	rm -rf "$work"
	exit "$status"
}
trap cleanup EXIT

for tool in docker go jq curl ssh ssh-keygen ssh-keyscan; do
	command -v "$tool" >/dev/null || fail "required tool missing on the runner: $tool"
done

say "start fakeslack on the runner"
gateway=$(docker network inspect bridge --format '{{(index .IPAM.Config 0).Gateway}}')
fake="http://$gateway:$port"
api="$fake/api"
(cd "$root" && go build -o "$work/fakeslack" ./test/e2e/fakeslack)
"$work/fakeslack" -addr "$gateway:$port" -log "$work/fakeslack.jsonl" -token "$token" -channel "$channel" 2>"$out/fakeslack.log" &
fake_pid=$!
for _ in $(seq 50); do curl -fsS "$fake/healthz" >/dev/null 2>&1 && break; sleep 0.2; done
check "fakeslack answers on $fake" curl -fsS "$fake/healthz" -o /dev/null

say "boot $distro with systemd as PID 1"
docker build --pull --quiet -t "$image" -f "$here/images/$distro/Dockerfile" "$here/images" >/dev/null
docker run -d --name "$name" --hostname "$name" --privileged --cgroupns=host \
	-v /sys/fs/cgroup:/sys/fs/cgroup:rw -v "$dist:/dist:ro" "$image" >/dev/null
state=""
for _ in $(seq 90); do
	state=$(in_box systemctl is-system-running 2>/dev/null || true)
	case $state in running | degraded) break ;; esac
	sleep 1
done
case $state in running | degraded) pass "systemd is up ($state)" ;; *) fail "systemd did not finish booting (state: ${state:-none})" ;; esac
ip=$(docker inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$name")

say "install the package"
case $distro in
archlinux)
	pkg=$(find "$dist" -maxdepth 1 -name 'gatewatch-*-x86_64.pkg.tar.zst' | head -n 1)
	installer=(pacman -U --noconfirm)
	remover=(pacman -R --noconfirm gatewatch)
	;;
*)
	pkg=$(find "$dist" -maxdepth 1 -name 'gatewatch_*_amd64.deb' | head -n 1)
	installer=(dpkg -i)
	remover=(apt-get remove -y gatewatch)
	;;
esac
[ -n "$pkg" ] || fail "no package for $distro in $dist"
in_box "${installer[@]}" "/dist/$(basename "$pkg")" >"$out/install.log" 2>&1 || { cat "$out/install.log" >&2; fail "install $(basename "$pkg")"; }
pass "installed $(basename "$pkg")"
check "gatewatch version runs" in_box gatewatch version
check "the service does not start before setup" sh -c "! docker exec $name systemctl is-active --quiet gatewatch"
case $distro in
archlinux) check "no needrestart rule is installed on Arch" sh -c "! docker exec $name test -e /etc/needrestart" ;;
*) check "the needrestart rule is installed" in_box test -f /etc/needrestart/conf.d/gatewatch.conf ;;
esac

say "prepare SSH for $user"
ssh-keygen -q -t ed25519 -N '' -C e2e-login -f "$work/login_key"
ssh-keygen -q -t ed25519 -N '' -C e2e-added -f "$work/added_key"
docker exec -i "$name" sh -c "cat >> /home/$user/.ssh/authorized_keys && chown $user:$user /home/$user/.ssh/authorized_keys && chmod 0600 /home/$user/.ssh/authorized_keys" <"$work/login_key.pub"
for _ in $(seq 30); do ssh-keyscan -T 2 "$ip" >"$work/known_hosts" 2>/dev/null && [ -s "$work/known_hosts" ] && break; sleep 1; done
check "sshd answers on $ip:22" test -s "$work/known_hosts"
ssh_opts=(-o BatchMode=yes -o IdentitiesOnly=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=yes -o UserKnownHostsFile="$work/known_hosts" -o LogLevel=ERROR)

setup() {
	printf '%s' "$1" | docker exec -i -e GATEWATCH_SLACK_API_URL="$api" "$name" \
		gatewatch setup --non-interactive --slack-mode bot --slack-channel "$2" --slack-token-file - \
		--watch "$watch" --host-name "$name" --pam-hook --output json
}
exit_code() {
	local rc=0
	"$@" >/dev/null 2>&1 || rc=$?
	echo "$rc"
}

say "setup refuses bad input and a failed Slack check"
check "an invalid channel exits 1" test "$(exit_code setup "$token" not-a-channel)" = 1
check "a token Slack rejects exits 2" test "$(exit_code setup xoxb-e2e-wrong "$channel")" = 2
check "a failed setup writes no configuration" sh -c "! docker exec $name test -e /etc/gatewatch/config.toml"

say "setup against fakeslack"
reset_fake
setup "$token" "$channel" >"$work/setup.json" || fail "setup exited non-zero"
check "setup reports a change and the config path" jqe '.changed == true and .config == "/etc/gatewatch/config.toml"' "$work/setup.json"
check "setup verified the token with auth.test" test "$(requests | jq -s '[.[] | select(.method == "auth.test" and .authorized)] | length')" -ge 1
check "setup checked channel membership" test "$(count_method conversations.info)" -ge 1
for _ in $(seq 30); do in_box systemctl is-active --quiet gatewatch && break; sleep 1; done
check "gatewatch.service is active" in_box systemctl is-active --quiet gatewatch
check "the unit drop-in carries the Slack API URL" sh -c "docker exec $name systemctl show gatewatch -p Environment | grep -qF 'GATEWATCH_SLACK_API_URL=$api'"
check "the token file is root-only" test "$(in_box stat -c '%a %U' /etc/gatewatch/credentials/slack-token)" = "600 root"
check "the token is not in config.toml" sh -c "! docker exec $name grep -qF '$token' /etc/gatewatch/config.toml"
check "the PAM hook line is in /etc/pam.d/sshd" in_box grep -q gatewatch /etc/pam.d/sshd
setup "$token" "$channel" >"$work/setup-again.json" || fail "second setup exited non-zero"
check "a second identical setup changes nothing" jqe '.changed == false' "$work/setup-again.json"

say "doctor, status and test"
check "gatewatch doctor passes" docker exec -e GATEWATCH_SLACK_API_URL="$api" "$name" gatewatch doctor
check "gatewatch status runs" in_box gatewatch status
reset_fake
check "gatewatch test exits 0" docker exec -e GATEWATCH_SLACK_API_URL="$api" "$name" gatewatch test
requests >"$work/test.jsonl"
test_calls='[.[] | select(.body | tostring | test("gatewatch test message"))]'
check "gatewatch test posted once and edited that message" jqe -s \
	"$test_calls | (map(select(.method == \"chat.postMessage\")) | length) == 1 and (map(select(.method == \"chat.update\")) | length) == 1 and (map(.ts) | unique | length) == 1" "$work/test.jsonl"

say "scenario: key login, sudo, a second account, a new key"
reset_fake
remote="sleep 2 && sudo -n true && sleep 2 && sudo -n useradd -m -U $second"
remote+=" && sudo -n install -d -m 0700 -o $second -g $second /home/$second/.ssh"
remote+=" && sudo -n install -m 0600 -o $second -g $second .ssh/authorized_keys /home/$second/.ssh/authorized_keys"
remote+=" && sleep 2 && cat >> .ssh/authorized_keys && sleep 2"
ssh "${ssh_opts[@]}" -i "$work/login_key" "$user@$ip" "$remote" <"$work/added_key.pub" ||
	fail "SSH session as $user"
pass "logged in as $user, ran sudo -n true, created $second with a key, added a key, logged out"

login_posts='[.[] | select(.method == "chat.postMessage" and (.body | tostring | test("SSH login on")))]'
critical=false
for _ in $(seq 90); do
	if requests | jq -se "($login_posts | length) == 1 and (${login_posts}[0].ts as \$ts | [.[] | select(.method == \"chat.update\" and .ts == \$ts)] | last | .body | tostring | test(\"Critical\") and test(\"authorized_keys\"))" >/dev/null 2>&1; then
		critical=true
		break
	fi
	sleep 1
done
requests >"$work/scenario.jsonl"
check "exactly one login incident was opened" test "$(jq -s "$login_posts | length" "$work/scenario.jsonl")" = 1
ts=$(jq -rs "${login_posts}[0].ts" "$work/scenario.jsonl")
updates=$(jq -s --arg ts "$ts" '[.[] | select(.method == "chat.update" and .ts == $ts)]' "$work/scenario.jsonl")
check "the login opened below Critical" jqe -s "${login_posts}[0].body | tostring | test(\"Critical\") | not" "$work/scenario.jsonl"
check "the incident was edited for each step (at least 2 updates)" test "$(jq 'length' <<<"$updates")" -ge 2
check "the incident shows the sudo step" jqe 'last | .body | tostring | test("became root with sudo")' <<<"$updates"
check "the incident shows the added key" jqe 'last | .body | tostring | test("authorized_keys")' <<<"$updates"
check "the incident escalated to Critical" test "$critical" = true
check "every Slack call carried the bot token" jqe -s 'all(.authorized)' "$work/scenario.jsonl"
sleep 5
standalone='[.[] | select(.method == "chat.postMessage" and (.body | tostring | test("SSH login on") | not))]'
check "/etc/passwd raised no alert of its own" jqe -s "$standalone | map(select(.body | tostring | test(\"/etc/passwd\"))) | length == 0" < <(requests)
check "$second's authorized_keys raised no alert of its own" jqe -s "$standalone | map(select(.body | tostring | test(\"/home/$second/\"))) | length == 0" < <(requests)

say "what must never leave the host"
# These share the runner's address with the login above, so they run only once its incident is checked.
for i in 1 2 3; do
	if ssh "${ssh_opts[@]}" -o PubkeyAuthentication=no -o PreferredAuthentications=password "$ghost@$ip" true 2>/dev/null; then
		fail "password login $i as a nonexistent account was accepted"
	fi
done
pass "three password logins as a nonexistent account were refused"
sleep 5
check "sshd logged the nonexistent account" sh -c "docker exec $name journalctl --no-pager | grep -q 'Invalid user $ghost'"
check "the nonexistent account is in no Slack payload" sh -c "! curl -fsS '$fake/requests' | grep -qF '$ghost'"
in_box journalctl -u gatewatch --no-pager >"$work/gatewatch.journal" 2>&1
check "journalctl -u gatewatch has output" test -s "$work/gatewatch.journal"
check "the token is not in journalctl -u gatewatch" sh -c "! grep -qF '$token' '$work/gatewatch.journal'"

say "scenario: a package update changes a PAM file"
in_box sh -c "printf '#!/bin/sh\nsleep \"\$1\"\n' > /tmp/dpkg && chmod +x /tmp/dpkg"
docker exec -d "$name" /tmp/dpkg 30
sleep 1
in_box sh -c 'printf "# e2e package update\n" > /etc/pam.d/e2e-update'
pass "changed /etc/pam.d/e2e-update while a process named dpkg ran"
sleep 6
check "the update raised no High alert of its own" jqe -s '[.[] | select(.body | tostring | test("e2e-update"))] | length == 0' < <(requests)
in_box rm -f /etc/pam.d/e2e-update

say "systemd-analyze security"
in_box systemd-analyze security --no-pager gatewatch.service >"$work/security.txt" 2>&1 || true
exposure=$(sed -n 's/.*Overall exposure level for gatewatch.service: *\([0-9.]*\).*/\1/p' "$work/security.txt")
[ -n "$exposure" ] || { cat "$work/security.txt" >&2; fail "read the exposure level"; }
check "exposure level $exposure is 2.0 or lower" awk -v e="$exposure" 'BEGIN { exit !(e <= 2.0) }'

say "remove the package"
in_box "${remover[@]}" >"$out/remove.log" 2>&1 || { cat "$out/remove.log" >&2; fail "remove the package with ${remover[*]}"; }
pass "removed the package with ${remover[*]}"
check "the service is stopped" sh -c "! docker exec $name systemctl is-active --quiet gatewatch"
check "no gatewatch line is left in PAM after removal" sh -c "! docker exec $name grep -rq gatewatch /etc/pam.d"
check "no gatewatch drop-in is left after removal" sh -c "! docker exec $name test -e /etc/systemd/system/gatewatch.service.d"
check "removal keeps the configuration" in_box test -f /etc/gatewatch/config.toml
check "stopping sent the package update as one Medium incident naming the file" jqe -s \
	'[.[] | select(.method == "chat.postMessage" and (.body | tostring | test("Package update on") and test("e2e-update")))] | length == 1' < <(requests)

say "purge"
case $distro in
archlinux)
	if ! { in_box pacman -U --noconfirm "/dist/$(basename "$pkg")" && in_box gatewatch uninstall --purge --yes && in_box pacman -Rns --noconfirm gatewatch; } >"$out/purge.log" 2>&1; then
		cat "$out/purge.log" >&2
		fail "purge with gatewatch uninstall --purge and pacman -Rns"
	fi
	;;
*)
	in_box apt-get purge -y gatewatch >"$out/purge.log" 2>&1 || { cat "$out/purge.log" >&2; fail "purge with apt-get purge"; }
	;;
esac
pass "purged the package"
check "/etc/gatewatch is gone" sh -c "! docker exec $name test -e /etc/gatewatch"
check "/var/lib/gatewatch is gone" sh -c "! docker exec $name test -e /var/lib/gatewatch"
check "/var/lib/private/gatewatch is gone" sh -c "! docker exec $name test -e /var/lib/private/gatewatch"
check "no gatewatch unit is left" sh -c "test -z \"\$(docker exec $name systemctl list-unit-files --no-legend 'gatewatch*')\""
check "no gatewatch line is left in PAM" sh -c "! docker exec $name grep -rq gatewatch /etc/pam.d"
check "no needrestart rule is left" sh -c "! docker exec $name test -e /etc/needrestart/conf.d/gatewatch.conf"

printf '\nPASS  %s: every end-to-end check passed\n' "$distro"
