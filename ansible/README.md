# diegoarias_tech.gatewatch

Installs gatewatch on Debian, Ubuntu and Arch Linux servers and configures Slack,
without the interactive setup.

The role installs the release package for the host, checks its sha256 against the
release's `checksums.txt` (it does not check the cosign signature), then runs
`gatewatch setup --non-interactive --output json`, passing the secret on stdin. The
binary writes the configuration and the credentials and verifies Slack, exactly as
the interactive setup does, so there is one code path and the role never templates
`config.toml` itself.

## Install

```sh
ansible-galaxy collection install 'git+https://github.com/diegoarias-tech/gatewatch.git#/ansible/,v0.1.2'
```

It needs `community.general` for the Arch package, which `ansible-galaxy` installs with it.

## Use

```yaml
- name: Install gatewatch
  hosts: servers
  become: true
  vars:
    gatewatch_slack_channel: C0123456789
    gatewatch_slack_token: "{{ lookup('ansible.builtin.env', 'GATEWATCH_SLACK_TOKEN') }}"
  roles:
    - role: diegoarias_tech.gatewatch.gatewatch
```

A full playbook and inventory are in
[`examples/ansible/`](../examples/ansible/), and a cloud-init file that installs it
on first boot is in [`examples/cloud-init/`](../examples/cloud-init/).

## Variables

Every variable is typed and described in
[`roles/gatewatch/meta/argument_specs.yml`](roles/gatewatch/meta/argument_specs.yml),
which Ansible checks before the role runs, and `ansible-doc -t role
diegoarias_tech.gatewatch.gatewatch` prints it.

| Variable | Default | |
|---|---|---|
| `gatewatch_state` | `present` | `absent` runs `gatewatch uninstall --purge --yes` and removes the package |
| `gatewatch_version` | `0.1.2` | The release, pinned; change it to upgrade |
| `gatewatch_slack_mode` | `bot` | `bot` edits one message per incident, `webhook` posts each update |
| `gatewatch_slack_token` | none | Bot token, required for `bot` |
| `gatewatch_slack_channel` | `""` | Channel ID, required for `bot` |
| `gatewatch_slack_webhook` | none | Incoming webhook URL, required for `webhook` |
| `gatewatch_watch` | all seven | `logins`, `failures`, `privilege`, `accounts`, `files`, `ports`, `boot` (`--watch`) |
| `gatewatch_quiet_networks` | `[]` | CIDRs whose logins raise no alert (`--quiet-network`) |
| `gatewatch_host_name` | `""` | The name shown in Slack, empty for the host's own (`--host-name`) |
| `gatewatch_pam_hook` | `false` | Also see logins through a PAM session hook in `/etc/pam.d/sshd` (`--pam-hook`) |
| `gatewatch_failure_digest` | `false` | Send a daily digest of failed logins (`--failure-digest`); noisy on a server open to the internet |
| `gatewatch_spike_alert` | `false` | Alert when failed logins pass 30 a minute (`--spike-alert`); noisy on a server open to the internet |
| `gatewatch_release_url` | GitHub releases | A mirror serving the same files |
| `gatewatch_setup_environment` | `{}` | Environment for setup, such as `HTTPS_PROXY` |

## Secrets

The token or webhook has no default and is only ever read from a variable you
supply. It reaches the binary on stdin, the task runs with `no_log`, and the
binary stores it in `/etc/gatewatch/credentials/` with mode 0600. Keep it in
Ansible Vault, an environment variable or a secrets lookup, never in plain text in
the inventory.

## Idempotence

The setup prints `{"changed": true|false, ...}` and the role reports exactly that,
so a second run with the same variables changes nothing and does not restart the
service. A failed setup fails the play with the binary's own message: exit 1 is
invalid input, exit 2 is Slack refusing the token or the channel.

## Testing

```sh
cd ansible
pip install molecule molecule-plugins[docker] ansible-lint yamllint
ansible-lint && yamllint .
ansible-galaxy collection install . --force
cd extensions && molecule test --all
```

Both scenarios run on Debian 12, Ubuntu 24.04 and Arch Linux in systemd
containers, sharing `extensions/molecule/config.yml` and the playbooks in
`extensions/molecule/resources/`. Slack is answered by a fake API on each
container.

- `default` converges, runs the role again to prove a second run changes nothing,
  and checks that `gatewatch.service` is active and enabled, that the token is
  root-only and that `config.toml` holds no secret.
- `remove` converges, applies `gatewatch_state: absent`, and checks that the
  unit, the binary, `/etc/gatewatch` and `/var/lib/gatewatch` are gone.
