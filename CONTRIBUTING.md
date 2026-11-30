# Contributing

Thank you for helping. This page covers the development setup, the tests and how a change is written.

Read [docs/architecture.md](docs/architecture.md) first. It covers the data flow, the packages and the rules each one follows.

## Development setup

You need Go (the version in [`go.mod`](go.mod)) and `git`. The binary builds with `CGO_ENABLED=0`; `make test` turns cgo on for the race detector, so it also needs a C compiler.

```sh
git clone https://github.com/diegoarias-tech/gatewatch.git
cd gatewatch
make build
make test
```

gatewatch runs on Linux. The unit tests run anywhere Go runs, because time and the filesystem are injected where a test needs them.

## Make targets

| Target | Does |
|---|---|
| `make help` | Lists the targets |
| `make build` | Builds `./gatewatch` for this machine, with `CGO_ENABLED=0` |
| `make test` | Runs every test with the race detector, in shuffled order, with coverage |
| `make lint` | Runs `golangci-lint` and `shellcheck` |
| `make fmt` | Formats the code with gofumpt and goimports |
| `make vuln` | Checks dependencies with `govulncheck` |
| `make snapshot` | Builds every release artifact into `dist/`, unsigned, with goreleaser |
| `make clean` | Removes the build output |

## Tests

- Tests are table-driven.
- The parsers have fuzz tests. Run one with `go test -run='^$' -fuzz=FuzzName ./internal/source/journal`, naming one fuzz test.
- Rendered output is checked against golden files under each package's `testdata/`: the Slack messages in `internal/notify/slack`, and the parsers in `internal/source/journal`, `internal/source/files` and `internal/source/ports`.

### Golden files

When a change alters rendered output on purpose, refresh that package's golden files with `-update` and read the diff before you commit it:

```sh
go test ./internal/notify/slack -update
git diff -- '*/testdata/*'
```

The Slack tests also rewrite `internal/notify/slack/testdata/preview.md`, which links each message to Block Kit Builder. Review that diff: an unintended change to a golden file is a bug.

The README's cover is drawn from the splash animation, one full turn on GitHub's dark background, so it loops without a seam. Draw it again when the splash or the demo version changes; it needs ffmpeg, gifsicle and the JetBrains Mono font:

```sh
scripts/render-cover.sh
```

The setup recording is a [VHS](https://github.com/charmbracelet/vhs) tape that drives `gatewatch setup --demo`, which changes nothing on the machine. Record it again from the repository root when the setup screens change:

```sh
vhs docs/tapes/setup.tape
```

### End to end

`test/e2e/run.sh` installs the real package in a systemd container, runs the non-interactive setup against a fake Slack API, logs in over SSH, takes root with sudo and adds a key, then checks that one incident was posted and edited for each step, that no secret reached the journal, that `systemd-analyze security` rates the unit 2.0 or lower, and that `gatewatch uninstall --purge` leaves nothing behind. It needs Docker and the packages in `dist/`:

```sh
make snapshot
test/e2e/run.sh debian-12
```

The distribution is one of `debian-12`, `debian-13`, `ubuntu-22.04`, `ubuntu-24.04`, `ubuntu-26.04` or `archlinux`. CI runs all six on every pull request and every push to `main`, in [`e2e.yml`](.github/workflows/e2e.yml).

## Code style

- Standard library first. Add a dependency only when it earns its place.
- `log/slog` for logs. `context.Context` is the first argument of every blocking call.
- Wrap errors with `%w`. Never log an error and return it in the same place.
- No package-level mutable state.
- A one-line doc comment on every exported identifier. Any other comment only for what would cause a wrong change if missed.

## Commits

- One concern per commit.
- An imperative, lowercase, one-line message with no body: `add the ports source`, `fix the digest window at midnight`.
- If the message needs an "and", split the commit.

## Pull requests

- Keep each one small and about one thing.
- Link the issue it serves.
- CI must pass: [`ci.yml`](.github/workflows/ci.yml) (lint, tests, `govulncheck`, shellcheck, the unit's `systemd-analyze security` check and a snapshot release) and [`e2e.yml`](.github/workflows/e2e.yml).
- A change to what gatewatch watches, sends or touches on a host also updates the README, [docs/alerts.md](docs/alerts.md) or [docs/threat-model.md](docs/threat-model.md).

## Security issues

Never in a public issue. See [SECURITY.md](SECURITY.md).
