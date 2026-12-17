# Install

Run the installer, then the setup:

```sh
curl -fsSL https://github.com/diegoarias-tech/gatewatch/releases/latest/download/install.sh | sh
```

The installer is one POSIX `sh` file. It picks the package for your system from the latest release, checks the cosign signature on `checksums.txt`, checks the package's sha256, asks before it installs, then starts `gatewatch setup`. `--version vX.Y.Z` pins a release, `--dry-run` changes nothing, `--no-setup` stops after the install and `--yes` skips the question.

Without `cosign` the installer cannot check the signature. It says where to get `cosign` for your system, then asks before it goes on, with no as the default. Unattended, with `--yes` or without a terminal, it stops instead, unless you pass `--insecure-skip-verify`. Debian 13, Ubuntu 26.04 and Arch Linux package `cosign`; on Debian 12 and Ubuntu 22.04 and 24.04, install the `.deb` from [its releases](https://github.com/sigstore/cosign/releases).

## Verified install

Every release ships `checksums.txt`, signed in the release workflow with a keyless cosign bundle, `checksums.txt.sigstore.json`.

```sh
VERSION=0.1.2
BASE=https://github.com/diegoarias-tech/gatewatch/releases/download/v$VERSION

curl -fsSLO $BASE/gatewatch_${VERSION}_amd64.deb
curl -fsSLO $BASE/checksums.txt
curl -fsSLO $BASE/checksums.txt.sigstore.json

cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/diegoarias-tech/gatewatch/.github/workflows/release.yml@refs/tags/v$VERSION" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
sha256sum --ignore-missing -c checksums.txt

sudo apt install ./gatewatch_${VERSION}_amd64.deb
sudo gatewatch setup
```

On Arch Linux the asset is `gatewatch-${VERSION}-1-x86_64.pkg.tar.zst`, installed with `sudo pacman -U`. Every package is built for amd64 and arm64, and carries a build provenance attestation: `gh attestation verify <file> --repo diegoarias-tech/gatewatch`.

## Setup

`sudo gatewatch setup` checks the host, connects Slack, asks what to watch, then installs and starts the service. It checks the token with Slack, and that the bot is in the channel, before it writes anything, and a second run with the same answers changes nothing. Two ways to reach Slack:

- **Bot token** (default): a bot token and a channel ID. A bot can edit its own messages, so each incident stays one message.
- **Webhook**: an incoming webhook URL. A webhook cannot edit, so each new step of an incident is posted as a short follow-up.

To give the Slack app gatewatch's icon, upload [slack-icon.png](assets/slack-icon.png) in the app's settings, under Basic Information, Display Information.

## Automated setup

`gatewatch setup` runs without the interface from flags, reads the secret from a file or stdin, and prints JSON:

```sh
printf %s "$TOKEN" | sudo gatewatch setup --non-interactive \
  --slack-mode bot --slack-channel C0123456789 --slack-token-file - \
  --watch logins,failures,privilege,accounts,files,ports,boot \
  --quiet-network 10.0.0.0/8 --output json
```

It exits 1 on invalid input and 2 when Slack refuses the token or the channel. The other flags are `--host-name`, `--pam-hook`, `--slack-webhook-file`, `--failure-digest` and `--spike-alert`.

- **Ansible**: the `diegoarias_tech.gatewatch` collection in [ansible/](../ansible/) installs the package, checks its sha256 and runs this setup, so a second run changes nothing. Its variables are in [ansible/README.md](../ansible/README.md), and a playbook is in [examples/ansible/](../examples/ansible/).
- **cloud-init**: [examples/cloud-init/user-data.yaml](../examples/cloud-init/user-data.yaml) installs and sets it up on first boot.

## What it changes on your server

| Path | Holds | Written by | Removed by |
|---|---|---|---|
| `/usr/bin/gatewatch` | The binary | The package | The package manager |
| `/usr/lib/systemd/system/gatewatch.service` | The hardened unit | The package | The package manager |
| `/usr/share/gatewatch/dbip-country-lite.mmdb`, `dbip-asn-lite.mmdb` | The offline databases | The package | The package manager |
| `/usr/share/doc/gatewatch/` | README and license | The package | The package manager |
| `/etc/needrestart/conf.d/gatewatch.conf` | Tells `needrestart` not to restart gatewatch after a library update, on Debian and Ubuntu | The package | A purge |
| `/etc/gatewatch/config.toml` | The configuration, no secrets (0644) | `gatewatch setup` | A purge, or `gatewatch uninstall --purge` |
| `/etc/gatewatch/credentials/` | `slack-token` or `slack-webhook` (directory 0700, file 0600) | `gatewatch setup` | A purge, or `gatewatch uninstall --purge` |
| `/etc/systemd/system/gatewatch.service.d/credentials.conf` | The `LoadCredential=` line that hands the secret to the service | `gatewatch setup` | Removing the package, or `gatewatch uninstall` |
| `/etc/pam.d/sshd` | One marked `session optional pam_exec.so` line, only with `--pam-hook` | `gatewatch setup` | Removing the package, or `gatewatch uninstall` |
| `/var/lib/gatewatch/` | Journal position, login history, outbox, the last start or stop message | The service | A purge, or `gatewatch uninstall --purge` |
| `/run/gatewatch/` | The PAM hook's inbox | The service | Cleared at reboot |

It adds no cron job or firewall rule and does not change the sshd configuration.

## Uninstall

```sh
sudo gatewatch uninstall --purge
```

This stops and disables the service, removes the PAM line, the credentials drop-in and any unit the setup wrote, then, with `--purge`, the configuration, the secret and the state. Without `--purge`, the configuration, the secret and the history stay, so a new setup picks up where it stopped. Remove the package afterwards with `apt remove gatewatch` or `pacman -R gatewatch`.

Removing the package (`apt-get remove`, `pacman -R`) runs `gatewatch uninstall` for you: the service stops and the PAM line and drop-ins go, while the configuration stays. An upgrade never does. `apt-get purge gatewatch` also removes `/etc/gatewatch` and `/var/lib/gatewatch`; on Arch, run `gatewatch uninstall --purge` before `pacman -Rns gatewatch`.
