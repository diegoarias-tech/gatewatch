# Architecture

gatewatch is one static Go binary that reports, in Slack, who logged in to a
Linux server, how, from where, and what they changed in the minutes after.

## Data flow

```
sources ──events──▶ pipeline ──incidents──▶ spool ──▶ notifier ──▶ Slack
 journal             enrich                  durable    bot token or webhook
 files               correlate               paced
 ports               route                   retried
 pam
```

1. A **source** turns something on the host into `event.Event` values.
2. The **pipeline** enriches each event (place, network, history), groups
   related events into an `event.Incident`, and gives it a severity.
3. The **spool** writes every outgoing message to disk before it is sent, so a
   restart, a reboot or a Slack outage loses nothing.
4. The **notifier** renders an incident as a Slack message and edits that same
   message as new events arrive.

## Packages

| Package | Owns |
|---|---|
| `cmd/gatewatch` | The command line: `setup`, `run`, `test`, `doctor`, `status`, `uninstall`, `pam-hook`, `version` |
| `internal/event` | The shared types: `Event`, `Incident`, `Digest`, `Severity` |
| `internal/config` | The configuration file, its defaults, validation and secrets |
| `internal/source` | The `Source` interface |
| `internal/source/journal` | sshd, sudo, su, account tools and boots, read from the systemd journal |
| `internal/source/files` | Watched paths: keys, accounts, sudoers, SSH and PAM config, persistence |
| `internal/source/ports` | New listening sockets on public addresses |
| `internal/source/pam` | The optional PAM session hook and its inbox |
| `internal/enrich` | Offline GeoIP and ASN, quiet networks, the host's SSH policy |
| `internal/state` | Addresses, networks, countries and keys seen before, per user |
| `internal/rules` | Correlation into incidents, severity and routing |
| `internal/spool` | The durable outbox and its paced sender |
| `internal/notify` | The `Notifier` and optional `Tester` interfaces, and the errors every destination shares |
| `internal/notify/slack` | Block Kit rendering, posting, editing and verification |
| `internal/tui` | The interactive setup |
| `internal/system` | Distro detection, install, uninstall, the systemd unit, `doctor` |

## Severity and routing

| Severity | Sent | Examples |
|---|---|---|
| Critical | At once | A login after failures from the same address, a password login on a key-only host, a new key in any `authorized_keys` file, in a session or not, any change to `/etc/ld.so.preload` |
| High | At once | Any login outside the quiet networks, a sudo or su refusal, a burst of failed logins, an account or group change (the account tools, `passwd`, `shadow`, `group`, `gshadow`, `sudoers`), a change to sshd or PAM config, host keys, cron, at, systemd units or linger, any other change to `authorized_keys` |
| Medium | Batched every `alerts.medium_every` | A new public listening port, an unclean boot, a package update's file changes, a change to a path from `watch.extra_paths` |
| Info | In the digest, off by default | Failed logins, logins from quiet networks, a clean boot, sudo or su outside a session |

With `alerts.failure_spike` set, a burst of failed logins over it per minute raises
one High spike alert. Both it and the digest are off by default, since a public
server is scanned all day.

## Incidents

A login opens an incident. For the next 15 minutes, what that user does (sudo,
su, a key added, a unit created, a port opened) is added to the same incident,
and the Slack message is edited in place, so the whole incident stays in one message.
While the session holds root it also claims account changes and changes to
files and ports owned by root or any other account, since root can write
anyone's files; a change owned by an account with its own session joins that
session first. Such a change seen before the session's sudo or root login
waits up to 3 seconds for it, so it joins the session instead of going out on
its own. A modification of `/etc/passwd`, `/etc/shadow`, `/etc/group` or
`/etc/gshadow` up to 5 seconds from an account change already in the session
is left out, since the account change already covers it.
When that session logs out, up to a day later, the incident is closed with one last edit that keeps
its severity and says how long the session lasted.

## What is never sent

Passwords, the usernames of failed logins that do not exist on the host, sudo
command arguments, and the contents or diffs of any file. A remote address is
never reverse-resolved.

## Runtime layout

| Path | Mode | Holds |
|---|---|---|
| `/usr/bin/gatewatch` | 0755 | The binary |
| `/etc/gatewatch/config.toml` | 0644 | The configuration, no secrets |
| `/etc/gatewatch/credentials/` | 0700 | `slack-token` or `slack-webhook`, each 0600 |
| `/var/lib/gatewatch/` | StateDirectory | Journal cursor, history, spool |
| `/run/gatewatch/` | RuntimeDirectory | The PAM hook's inbox |
| `gatewatch.service` | | Hardened unit; secrets arrive by `LoadCredential=` |

## Supported systems

Debian 12 and 13, Ubuntu 22.04, 24.04 and 26.04, and Arch Linux, on amd64 and
arm64. OpenSSH 9.8 and later logs sessions as `sshd-session` and 10.0 adds
`sshd-auth`; Ubuntu 24.04 and later start sshd by socket activation. The SSH unit is
`ssh.service` on Debian and Ubuntu and `sshd.service` on Arch.

## Conventions

- Standard library first. `CGO_ENABLED=0`; no package needs cgo.
- `log/slog` for logs, `context.Context` first in every blocking call, errors
  wrapped with `%w` and never logged and returned at once.
- No package-level mutable state. Time and the filesystem are injected where a
  test needs to control them.
- Table-driven tests; golden files under `testdata/` refreshed with `-update`;
  every parser fuzzed.
- One-line doc comments on exported identifiers; any other comment only for
  what would cause a wrong change if missed.
