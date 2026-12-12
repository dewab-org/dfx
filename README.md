# dfx

A filesystem usage reporter for macOS and Linux. `df` with sane defaults,
selectable columns, a filter language, machine-readable output, and a theme you
can actually configure.

## Why

`duf` and `dysk` each solve half of this:

- `duf` has themes but its `-hide-mp`/`-only-mp` filters are **broken** (0.9.1:
  `-hide-mp` is silently ignored, `-only-mp` matches only `/`), so on macOS it
  cannot hide the APFS system volumes, `/Volumes/Recovery`, or Time Machine
  snapshot mounts. 14 rows where 6 are useful.
- `dysk` filters correctly and knows which macOS volumes are noise, but has
  **no config file at all** — the palette is hardcoded.

Neither reports disk technology, and neither can be aliased to `df`.

## Status

Pre-implementation. The skeleton builds; nothing works yet. See
[DESIGN.md](DESIGN.md) for the design, the phasing, and the open questions.

## Usage

```sh
dfx                 # real filesystems, human-readable
dfx -h /            # df-compatible: -h is human-readable, NOT help
dfx --help          # help
dfx --all           # include pseudo/system filesystems
dfx --json          # machine-readable
```

`dfx` is meant to be aliased to `df` in interactive shells, so `-h`, `-k`,
`-i`, `-P` and a path argument behave as `df(1)` does. Aliases do not apply in
scripts, so `/bin/df` stays untouched there.

## Install

```sh
go install github.com/dewab-org/dfx@latest
```

Release binaries (darwin/linux × amd64/arm64) are published per tag.

## Development

```sh
go build ./...
go test ./...
go vet ./...
```

### Development setup

After cloning, install the git hooks — they live in `.git/`, which is not
cloned, so a fresh clone has no protection until you do:

```sh
pre-commit install
pre-commit run --all-files
```

Linting and secret scanning run locally at commit time, not in CI. A commit
that trips the secret scanner means the credential is burned: rotate it, then
scrub it. Never pass `--no-verify` to get around a leak finding.

## License

Not yet chosen — see DESIGN.md.
