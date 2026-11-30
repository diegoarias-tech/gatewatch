# Alerts

Every message gatewatch posts, why it is sent, and what to do about it. The examples are the rendered test fixtures in [`internal/notify/slack/testdata`](../internal/notify/slack/testdata), shown as text; open [`preview.md`](../internal/notify/slack/testdata/preview.md) there to see each one in Slack's Block Kit Builder.

## How a message is built

- **Each incident is one message.** A login opens an incident. For the next 15 minutes, what that account does joins it, and so do, while the session holds root, the changes root can make (an account change, a new port, a change to a file root or any other account owns). A change an account makes to its own files joins that account's own session first. The account files a session's account change rewrites (`passwd`, `shadow`, `group`, `gshadow`) are not repeated after it, and identical steps in a row read as one line with a count.
- **Every message has the same parts, in this order:** a bold heading led by the message's one emoji; who did what, in chips, with the flag, country and network of a remote address; the reasons on one line; the session's steps, each with its time since the login; and a grey footer with the state, severity, time and host. A part with nothing in it is left out. In bot mode the message is edited in place as the incident grows; in webhook mode each new step is posted as a short follow-up.
- **One emoji per message,** the first character of its heading, plus a flag when it names a country.
- **The state is a label.** `OPEN` when it is posted, `UPDATED` once a step joins it, `CLOSED` when the session ends. The preview on the lock screen reads: state, severity, one plain sentence.
- **No repeated reasons.** A reason that only repeats the heading is left out.
- **Severity sets the timing.** Critical and High are sent at once. Medium waits for the next batch, every `alerts.medium_every` (10 minutes by default). Info goes into the digest, which is off by default.
- **Noisy alerts are off by default.** The failed-login digest and the spike alert stay off until you turn them on, in setup or with `alerts.digest_every` and `alerts.failure_spike`: bots try passwords on every public server all day, so both post often. Failed logins are still watched either way, so a login that follows them is still Critical.

An address in a private, loopback, CGNAT or ULA range reads `Local network` instead of a country.

## Critical

### Login after failed attempts

A login from an address that failed to log in during the 15 minutes before.

```text
🔐  SSH login on web-1
deploy  from  203.0.113.7  with key  q2Xh8m3Rk1vZ
🇳🇱  Netherlands, DigitalOcean AS14061
41 failed attempts from this address in the last 15 minutes, first login from this country
OPEN  |  Critical  |  Today at 17:04:12  |  web-1  |  gatewatch 0.1.2
```

As the session goes on, each step joins the message and the state turns to `UPDATED`:

```text
+0:42  deploy became root with sudo, 3 times
+1:10  added 1 key to /root/.ssh/authorized_keys
+3:05  opened port 4444/tcp for nc
```

**What to do:** if the login was not yours, treat the host as compromised. Remove the key named in the message from every `authorized_keys` file, look at each step of the session, and rotate what the account could reach.

### Password login on a key-only host

A password login while the sshd configuration allows keys only. gatewatch reads that policy at start, on a reload and on a timer.

**What to do:** check the sshd configuration and PAM for a change you did not make, then treat the host as compromised.

### A new key during a session

A key added to an `authorized_keys` file while a session is open raises that session to Critical, with the reason `a new key was added to authorized_keys during this session`.

**What to do:** if you did not add it, remove it and look at what else the session did.

## High

### Login

Any login that is neither Critical nor from a quiet network. It has the same parts as the Critical login, and the reasons line says what is new: the country, the network or the address, such as `First login from this network`.

**What to do:** if it was you or someone you expect, nothing. Add the networks you log in from to `alerts.quiet_networks` so they raise no alert.

### sudo or su refused

```text
⛔  Failed privilege escalation on web-1
www-data  tried to become  root  with  sudo
OPEN  |  High  |  Today at 17:04:12  |  web-1  |  gatewatch 0.1.2
```

**What to do:** a service account asking for root is a common sign of a web shell. Check what runs as that account and what it served at that time.

### Account or group change

An account or group created, changed or removed, as `useradd`, `usermod`, `userdel`, `groupadd`, `groupmod`, `groupdel` and `gpasswd` log it.

**What to do:** if no one on your team made it, look for the session that did and remove the account.

### A change to sshd, PAM or sudoers

A change to a file under `/etc/ssh/` or `/etc/pam.d/`, or to `/etc/sudoers` and `/etc/sudoers.d/`.

```text
📝  Watched file changed on web-1
/etc/sudoers  modified  by  vi
OPEN  |  High  |  Today at 17:04:12  |  web-1  |  gatewatch 0.1.2
```

**What to do:** read the change. A new sudo rule, a new `AuthorizedKeysFile` or a new PAM module is how access is kept.

A change made while `dpkg` or `pacman` runs is part of a package update instead, and goes into its Medium incident below.

### Failed login spike

Off by default. With `--spike-alert` in setup, or `alerts.failure_spike = 30`: more than that many failed logins in one minute, from all addresses together. One alert, then none for 10 minutes.

**What to do:** usually nothing: it is a scan. Check that password logins are off. The addresses are in the next digest.

## Medium

Sent as one batch every `alerts.medium_every`.

### New listening port

A socket that starts listening on any address other than loopback, outside a session. The message names the port, the protocol and the process, such as `4444/tcp opened by nc`. Inside a session it is a step of that session instead.

**What to do:** if no deploy explains it, find the process with `ss -tlnp` and stop it.

### Package update changed watched files

Watched files that change while `dpkg` or `pacman` runs, such as the PAM files a security update rewrites. One incident per update, edited in place as the update goes on, naming every file and what the package manager installed meanwhile. A key added to an `authorized_keys` file, any other change to one and `/etc/ld.so.preload` keep their own alert: no package touches them.

```text
📦  Package update on web-1
dpkg  changed 4 watched files  in  /etc/pam.d
common-auth, common-password, common-session, common-session-noninteractive
libpam0g 1.5.3-5ubuntu5.7, libpam-modules 1.5.3-5ubuntu5.7 and libpam-runtime 1.5.3-5ubuntu5.7
OPEN  |  Medium  |  Today at 17:04:12  |  web-1  |  gatewatch 0.1.2
```

**What to do:** usually nothing: it is the update. Check any file no listed package would touch, since a change made during an update goes into this incident too.

### Unclean boot

The host started after a boot that did not shut down cleanly.

**What to do:** a crash or a power loss explains most. For an unplanned reboot on an otherwise stable host, read the previous boot's journal with `journalctl -b -1`.

## Info, in the digest

Off by default. With `--failure-digest` in setup, or `alerts.digest_every = "24h"`, it is sent once a day. The digest is named `Failed SSH logins on <host>`, covers the time since the last one, and is never sent empty. It lists the failed logins by address, with their count, their place, the accounts tried that exist and how many tried accounts did not. Every other Info event is counted in its footer. It names countries without flags, keeping to one emoji per message.

```text
📊  Failed SSH logins on web-1
203.0.113.7  912 attempts  Netherlands, DigitalOcean
root, ubuntu and 37 accounts that do not exist
198.51.100.99  388 attempts  China, Chinanet
root and 112 accounts that do not exist
192.0.2.14  11 attempts
11 accounts that do not exist
1311 attempts from 3 addresses  |  Yesterday at 17:04:12 to Today at 17:04:12  |  web-1  |  gatewatch 0.1.2
```

Info is:

- every failed login;
- a login from a quiet network;
- a sudo or su granted outside a session;
- a clean boot.

Every watched file raises its own alert: High for accounts, sudoers, sshd, PAM, host keys, cron, at, systemd units, linger and `authorized_keys`, Critical for a new key and for `/etc/ld.so.preload`, and Medium for the paths in `watch.extra_paths`.

The name of an account that does not exist on the host is never sent: it is counted as an invalid account.

## gatewatch itself

Grey messages, outside any incident:

```text
✅  gatewatch started on web-1  |  Today at 17:04:12  |  Debian 13  |  version 0.1.2
⚙️  gatewatch reloaded its configuration on web-1  |  ...
🛑  gatewatch stopped on web-1  |  ...
🔄  gatewatch restarted 3 times on web-1  |  last down less than a second  |  ...
```

A start less than 2 minutes after a stop edits the stop's message into `restarted`, and a stop less than 2 minutes after such a restart joins it, so a run of restarts is one message. Any other stop posts its own. On Debian and Ubuntu the package also tells `needrestart` not to restart gatewatch after a library update: it is one static binary, and its own upgrades restart it.

**What to do:** a stop you did not make means someone with root stopped the service. A host that goes silent without a stop message needs an external heartbeat to notice: see the [threat model](threat-model.md).

## The test message

`gatewatch test` posts `[TEST] gatewatch test message`, then edits it to `[PASSED]` with `Posting and editing both work`. Through a webhook it posts the message without the edit.
