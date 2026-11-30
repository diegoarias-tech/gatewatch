# Threat model

What gatewatch detects, its limits, what it trusts and the data it sends.

## What it detects

gatewatch detects and reports; it does not block anything. It posts to one Slack channel when someone logs in to a Linux server, and what they do next:

- Who logged in, how (key or password, and which key), from where, and whether that address, network or country is new for this host.
- Failed logins, which make a login that follows them Critical, and, when turned on, a daily digest and a spike alert.
- sudo and su, granted and refused.
- Changes to accounts, groups, keys, sudoers, the SSH and PAM configuration, and the usual ways to persist.
- New listening ports on any address other than loopback, and unclean boots.

A login with a stolen key looks like a normal login. What the attacker does next (a new key, a new account, a new listener) does not, so gatewatch follows each session for 15 minutes.

## What it cannot do

- **It cannot stop an attacker who already has root.** Root can stop the service, edit its files or remove it. gatewatch posts to Slack when it stops, so a stop you did not make is itself an alert. Root can still stop it silently in ways no process on the host can report, so **set up an external heartbeat**: a check on another machine that alerts when gatewatch stops posting.
- **It does not block anything.** It bans no addresses and adds no firewall rules; use your own controls for that.
- **It relies on the host's logs.** It reads the systemd journal and watches files and sockets. An attacker who can rewrite the journal before gatewatch reads it can hide from it.
- **Some things are only counted.** A login from a quiet network, a sudo or su outside a session and a clean boot are Info: they go to the digest, which is off by default, so nothing reports them unless you turn it on.
- **A change made while a package manager runs is Medium.** gatewatch groups it with the update rather than alerting on it alone, so a change slipped in during an update arrives in that Medium incident. A new key and `/etc/ld.so.preload` keep their own alert.
- **It does not record sessions.** It does not see keystrokes, commands or sudo arguments.
- **Alerts are readable by anyone in the Slack channel.** Keep the channel private.

## Trust boundaries

| Boundary | What crosses it | How it is handled |
|---|---|---|
| The journal and watched files | Text an attacker can influence, such as usernames and SSH client strings | Parsed as untrusted input, and the parsers are fuzzed. Text sent to Slack loses its control characters, mentions and links, and is posted with `verbatim` set. |
| The PAM hook | One message per session from `gatewatch pam-hook` | Optional, added only with `--pam-hook` as a `session optional pam_exec.so` line in `/etc/pam.d/sshd`. It writes only to the service's inbox, `/run/gatewatch/pam`. |
| Secrets | The Slack token or webhook URL | Kept in `/etc/gatewatch/credentials/` (0700, each file 0600) and passed to the service by systemd's `LoadCredential=`. Never on the command line, never in the configuration file. |
| The service | Everything above | A systemd dynamic user in the `systemd-journal` group, `CAP_DAC_READ_SEARCH` as its only capability, `ProtectSystem=strict`, a system call filter. `systemd-analyze security` rates it 1.8, and CI fails above 2.0. |
| The network | Slack API calls over HTTPS | The only outbound traffic. The unit allows only Unix and IP sockets. |

## What it sends, and where

gatewatch connects only to Slack, over HTTPS, with either a bot token or an incoming webhook.

**What a message can contain:** the host name, the time, the kind of event, the local username, the remote address and its country and network, the authentication method and key fingerprint, the TTY, a watched path and how it changed, a port, its protocol and the process name, and the reasons for the severity.

**What is never sent:**

- Passwords.
- The usernames tried in failed logins that do not exist on the host.
- sudo command arguments.
- The contents or diffs of any file.

**What never leaves the host at all:**

- Address lookups. Country and network come from a bundled offline database ([DB-IP Lite](https://db-ip.com), CC BY 4.0).
- Reverse DNS. A remote address is never reverse-resolved.
- Telemetry: gatewatch has none.

## Durability

Every outgoing message is written to the outbox in `/var/lib/gatewatch/` before it is sent, then sent in order at the rate Slack allows and retried, so a restart, a reboot or a Slack outage does not lose it. The outbox is bounded: when it is full, the oldest Info message is dropped first.

## Reporting a vulnerability

See [SECURITY.md](../SECURITY.md).
