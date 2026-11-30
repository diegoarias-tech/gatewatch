# Security policy

gatewatch runs on servers and reports who logs in to them, so a flaw in it can matter. Reports are welcome.

## Reporting a vulnerability

Please report it privately through GitHub, at https://github.com/diegoarias-tech/gatewatch/security/advisories/new, or open the repository's **Security** tab and choose **Report a vulnerability**. This creates a private security advisory that only the maintainers can see.

Please do not open a public issue, pull request or discussion for a vulnerability.

A useful report says:

- The version (`gatewatch version`) and the distribution.
- What an attacker can do, and what they need first.
- Steps or a proof of concept to reproduce it.

## What happens next

| Step | Target |
|---|---|
| First reply | 3 working days |
| Assessment and severity | 7 days |
| Fix released, for a High or Critical issue | 30 days |

You are kept up to date in the advisory. Once a fix is released, the advisory is published with credit to you, unless you would rather stay anonymous.

## Supported versions

Only the latest release receives security fixes. Upgrade to it before you report, if you can.

| Version | Supported |
|---|---|
| Latest release | Yes |
| Anything older | No |

## Scope

In scope: the `gatewatch` binary, the installer, the packages, the systemd unit and the PAM hook as shipped in this repository's releases.

Out of scope: an attacker who already has root on the host. gatewatch cannot defend against root, and [docs/threat-model.md](docs/threat-model.md) says so. A way for root to stop gatewatch silently is still worth a report, as an ordinary issue.

## Verifying a release

Every release's `checksums.txt` is signed with keyless cosign in the release workflow, and its assets carry build provenance attestations. The steps are in the [install guide](docs/install.md#verified-install).
