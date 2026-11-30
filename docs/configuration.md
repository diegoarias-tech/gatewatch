# Configuration

gatewatch reads one TOML file, `/etc/gatewatch/config.toml`. `gatewatch setup` writes it for you. Edit it by hand afterwards, then reload or restart the service as [Applying a change](#applying-a-change) says.

The file is read over the defaults below, so every key is optional except the ones marked required. Unknown keys are refused, and every problem in the file is reported at once.

The file holds no secrets. See [Secrets](#secrets).

## `[host]`

| Key | Type | Default | Meaning |
|---|---|---|---|
| `name` | string | empty | The name of this machine in every alert. Empty uses the hostname. |

## `[slack]`

| Key | Type | Default | Meaning |
|---|---|---|---|
| `mode` | string | `"bot"` | `"bot"` posts with a bot token and edits each incident's message as it grows. `"webhook"` posts through an incoming webhook. |
| `channel` | string | empty | The channel ID, such as `C0123456789`. Required when `mode` is `"bot"`: it must start with `C` or `G`. A channel name is refused. |

## `[alerts]`

| Key | Type | Default | Meaning |
|---|---|---|---|
| `quiet_networks` | list of CIDR strings | `[]` | Networks you trust, such as your VPN. A login from one of them is Info: it raises no alert, and is only counted in the digest when that is on, and what that session does is not gathered into an incident. |
| `medium_every` | duration | `"10m"` | How often Medium alerts are sent as one batch. At least `1m`. |
| `digest_every` | duration | `"off"` | How often the digest of failed logins and other Info events is sent: `"off"`, or at least `5m`. Setup's `--failure-digest` sets `"24h"`. Off by default because a public server is scanned all day. |
| `failure_spike` | integer | `0` | More failed logins than this in one minute, from all addresses together, raise one High alert, then no other for 10 minutes. `0` turns it off, the default. Setup's `--spike-alert` sets `30`. |

A duration is written the Go way: `"90s"`, `"10m"`, `"1h30m"`. A network is written as a prefix, such as `"100.64.0.0/10"` or `"2001:db8::/32"`.

## `[watch]`

Each family of signals can be turned off. All are on by default except `pam`, which edits `/etc/pam.d/sshd` and so is opt-in.

| Key | Type | Default | Watches |
|---|---|---|---|
| `logins` | bool | `true` | Successful SSH logins |
| `failures` | bool | `true` | Failed SSH logins |
| `privilege` | bool | `true` | sudo and su, granted and refused |
| `accounts` | bool | `true` | Accounts and groups created, changed or removed, as `useradd`, `usermod`, `userdel`, `groupadd`, `groupmod`, `groupdel` and `gpasswd` log them |
| `files` | bool | `true` | `authorized_keys` and `authorized_keys2` of every account with a login shell, `/etc/passwd`, `/etc/shadow`, `/etc/group`, `/etc/gshadow`, sudoers, the sshd configuration and host keys, `/etc/pam.d`, `/etc/ld.so.preload`, systemd units in `/etc/systemd/system`, cron, at and lingering users |
| `ports` | bool | `true` | New listening sockets on any address other than loopback |
| `boot` | bool | `true` | Boots, and whether the previous one ended cleanly |
| `pam` | bool | `false` | Logins also reported by a PAM session hook in `/etc/pam.d/sshd`, so a login is seen even when the journal misses it. Setup adds or removes the hook to match (`--pam-hook`). |
| `extra_paths` | list of strings | `[]` | More paths to watch with the `files` family. Each must be absolute. |

## `[geoip]`

| Key | Type | Default | Meaning |
|---|---|---|---|
| `databases` | list of strings | `["/usr/share/gatewatch/dbip-country-lite.mmdb", "/usr/share/gatewatch/dbip-asn-lite.mmdb"]` | The offline MaxMind-format databases used to place remote addresses by country and network. A field comes from the first database that has it; a missing or unreadable file is logged once and skipped. |

## Secrets

The Slack secret never lives in the configuration file. It is one file in `/etc/gatewatch/credentials/` (mode 0700), and the service reads it through systemd's `LoadCredential=`:

| Mode | File | Holds |
|---|---|---|
| `bot` | `slack-token` | The bot token, `xoxb-...` |
| `webhook` | `slack-webhook` | The incoming webhook URL |

Each file is mode 0600, owned by root. Surrounding whitespace is ignored, and an empty file is an error. The drop-in `/etc/systemd/system/gatewatch.service.d/credentials.conf` names the file in `LoadCredential=`; outside systemd, gatewatch reads `/etc/gatewatch/credentials/` directly.

## Example

```toml
[host]
name = "web-1"

[slack]
mode = "bot"
channel = "C0123456789"

[alerts]
quiet_networks = ["100.64.0.0/10", "fd7a:115c:a1e0::/48"]
medium_every = "10m"
digest_every = "off"
failure_spike = 0

[watch]
logins = true
failures = true
privilege = true
accounts = true
files = true
ports = true
boot = true
pam = false
extra_paths = ["/etc/nginx/nginx.conf"]

[geoip]
databases = [
  "/usr/share/gatewatch/dbip-country-lite.mmdb",
  "/usr/share/gatewatch/dbip-asn-lite.mmdb",
]
```

## Applying a change

A `SIGHUP` to the service reloads the file:

```sh
sudo systemctl kill -s HUP gatewatch
```

A reload applies the quiet networks and the SSH policy (whether sshd allows keys only), and posts `gatewatch reloaded its configuration` in Slack. A file that does not load is logged and the running configuration is kept. `systemctl reload` is not wired. Every other change needs a restart:

```sh
sudo gatewatch doctor
sudo systemctl restart gatewatch
```
