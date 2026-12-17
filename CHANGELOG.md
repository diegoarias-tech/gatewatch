# Changelog

All notable changes to gatewatch are recorded here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and gatewatch uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Ubuntu 26.04 is tested in CI, by the end-to-end suite and the one-line installer, and listed as supported.

### Changed

- The installer no longer installs without checking the release signature when `cosign` is missing: it says where to get `cosign`, asks with no as the default, and stops when unattended unless given `--insecure-skip-verify`.

## [0.1.2] - 2026-11-30

### Added

- Slack alerts for SSH logins, failed logins, sudo and su, account and group changes, watched files, new listening ports and boots, read from the systemd journal, the filesystem and the socket table.
- Incidents: a login and what that account does in the next 15 minutes, including, while it holds root, account changes and changes to files and ports of root or any other account (or seen up to 3 seconds before it gains root), with the account files an account change rewrites left out and repeated steps shown once with a count, in one Slack message edited in place (bot mode) or with one follow-up per step (webhook mode).
- Four severities: Critical and High sent at once, Medium batched every `alerts.medium_every`, Info in a digest every `alerts.digest_every`, off by default.
- A login is Critical after failed attempts from the same address or by password on a key-only host, and a key added during a session raises it to Critical.
- A failed login spike alert above `alerts.failure_spike` per minute, off by default like the digest, both offered in setup as noisy on a public server, and quiet networks whose logins go to the digest.
- Watched files changed while `dpkg` or `pacman` runs go into one Medium incident per package update, naming the files and the packages, instead of a High alert each.
- A restart is one message: a start less than 2 minutes after a stop edits the stop's message, and the Debian and Ubuntu package keeps `needrestart` from restarting gatewatch after library updates.
- Country and network for remote addresses from bundled DB-IP Lite databases, with no lookup leaving the host.
- A durable, ordered outbox in `/var/lib/gatewatch/`, retried at the rate Slack allows.
- An optional PAM session hook, `--pam-hook`.
- `gatewatch setup`, interactive or with `--non-interactive` and JSON output, and the `run`, `test`, `status`, `doctor`, `uninstall` and `version` commands.
- Configuration reload on `SIGHUP` for the quiet networks and the SSH policy.
- A hardened systemd unit, rated 1.8 by `systemd-analyze security`, with the Slack secret passed by `LoadCredential=`.
- Packages for Debian, Ubuntu and Arch Linux on amd64 and arm64, an installer, and releases signed with cosign and attested with build provenance.
- An Ansible collection, `diegoarias_tech.gatewatch`, and a cloud-init example.
- End-to-end tests on Debian 12 and 13, Ubuntu 22.04 and 24.04 and Arch Linux in CI, and Molecule tests of the Ansible role on Debian 12, Ubuntu 24.04 and Arch Linux.

[Unreleased]: https://github.com/diegoarias-tech/gatewatch/compare/v0.1.2...HEAD
[0.1.2]: https://github.com/diegoarias-tech/gatewatch/releases/tag/v0.1.2
