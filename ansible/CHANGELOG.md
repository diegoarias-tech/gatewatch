# Changelog

## 0.1.2

- The `gatewatch` role installs the release package on Debian, Ubuntu and Arch
  Linux, checked against `checksums.txt`, and configures it through
  `gatewatch setup --non-interactive`.
- `gatewatch_state: absent` uninstalls it with `--purge`.
