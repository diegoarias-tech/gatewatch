<p align="center">
  <img alt="gatewatch: know who logs in to your server, and what they do. A beam sweeps a watched perimeter, failed attempts fade, and one login is flagged in red" src="docs/assets/cover.gif" width="100%">
</p>

<p align="center">A single Go binary that posts every SSH login to Slack, with where it came from and what the session did next.</p>

<p align="center">
  <a href="https://github.com/diegoarias-tech/gatewatch/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/diegoarias-tech/gatewatch/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/diegoarias-tech/gatewatch/actions/workflows/e2e.yml"><img alt="End to end" src="https://github.com/diegoarias-tech/gatewatch/actions/workflows/e2e.yml/badge.svg"></a>
  <a href="https://github.com/diegoarias-tech/gatewatch/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/diegoarias-tech/gatewatch"></a>
  <a href="https://securityscorecards.dev/viewer/?uri=github.com/diegoarias-tech/gatewatch"><img alt="OpenSSF Scorecard" src="https://api.securityscorecards.dev/projects/github.com/diegoarias-tech/gatewatch/badge"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/github/license/diegoarias-tech/gatewatch"></a>
</p>

<p align="center">
  <img alt="A Critical gatewatch alert in Slack: an SSH login from a flagged country, its reasons and the session steps in one message" src="docs/assets/alert-login.png" width="720">
</p>

## Install

```sh
curl -fsSL https://github.com/diegoarias-tech/gatewatch/releases/latest/download/install.sh | sh
```

The installer checks the package's checksum, and its signature with `cosign`, asks before it installs (and before it goes on without `cosign`), then opens the setup. Packages for Debian, Ubuntu and Arch Linux, on amd64 and arm64, are tested end to end in CI. Verifying a release by hand, automation with Ansible or cloud-init, and everything it writes to your server are in [docs/install.md](docs/install.md).

## Setup

<p align="center">
  <img alt="Recording of gatewatch setup in a terminal" src="docs/assets/setup.gif" width="720">
</p>

`sudo gatewatch setup` checks the host, connects Slack, asks what to watch, then starts the service. Afterwards, `gatewatch status` shows what it last sent, `gatewatch test` posts a test message, and `gatewatch doctor` lists what to fix.

## What it alerts on

- **Every SSH login**, with the account, the address, its country and network, and the key used. A login after failed attempts from the same address is Critical.
- **What that session did next**, in the same message: sudo, new accounts, new SSH keys, new listening ports, changes to sshd, PAM and sudoers.
- **Changes outside a session** to the files an intruder uses to get in or stay in, and refused sudo.
- **Quiet defaults.** Package updates are grouped into one message. The failed-login digest and the spike alert are off until you turn them on, since a public server would trigger them all day.

Every alert and what to do about it: [docs/alerts.md](docs/alerts.md). Every setting: [docs/configuration.md](docs/configuration.md).

## Security

gatewatch blocks nothing and records no keystrokes or commands: it reads the systemd journal and watches files and sockets. It runs as a sandboxed systemd service with one capability, and only the Slack messages leave the server, with no telemetry and no address lookups. It cannot stop an attacker who already has root, which [docs/threat-model.md](docs/threat-model.md) explains. To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Contributing

Issues and pull requests are welcome: [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). gatewatch includes IP to Country Lite and IP to ASN Lite data by [DB-IP](https://db-ip.com), licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
