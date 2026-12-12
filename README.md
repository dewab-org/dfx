# dfx

A filesystem usage reporter for macOS and Linux. `df` with sane defaults,
selectable columns, machine-readable output, and a theme you can configure.

## Why

`duf` and `dysk` each solve part of this, and both get macOS wrong.

**The filtering is broken.** `duf` 0.9.1's `-hide-mp` is silently ignored and
`-only-mp` matches only `/`, so on macOS it cannot hide the APFS system
volumes, `/Volumes/Recovery`, or Time Machine snapshot mounts: 17 mounts
listed where 6 are useful. `dysk` filters correctly but reimplements the rule
with path heuristics, when the macOS kernel already flags every one of those
mounts `MNT_DONTBROWSE`.

**The arithmetic is also broken, which is worse.** `statfs(2)` on APFS reports
*container-wide* figures, so every volume in a container reports the same
usage. On a machine whose `/` is a read-only system volume holding 13 GiB
inside a 460 GiB container:

| | `/` used | `/` use% |
| --- | --- | --- |
| `duf` | 422.9G | 91.8% |
| GNU `df -h` | 423G | 92% |
| macOS `df -h` | 13Gi | 26% |
| `diskutil info /` | 13.76 GB | — |

A broken filter you notice. A wrong percentage you believe. macOS `df` gets it
right by asking `getattrlist` for `ATTR_VOL_SPACEUSED`; dfx does the same.

**Neither has a config file.** `duf` has `-theme dark|light|ansi` and nothing
else; `dysk`'s palette is hardcoded and its documented config URL is a 404.

See [DESIGN.md](DESIGN.md) for the measurements and the reasoning.

## What dfx shows

On macOS, by default, dfx lists real filesystems and reports an APFS container
as a single row carrying the container's real usage:

```text
Filesystem                           Size   Used  Avail  Capacity  Mounted on
/dev/disk3                          460Gi  423Gi   37Gi       92%  /
//user@nas.example.org/sunna         11Ti  790Gi  9.8Ti        7%  /Users/me/.mnt/backups
/dev/disk7                          1.8Ti  1.4Ti  464Gi       75%  /Volumes/2tb_T5
/dev/disk8s2                        3.6Ti  2.8Ti  817Gi       78%  /Volumes/4tb_blue
/dev/disk10                         3.6Ti  3.5Ti  116Gi       97%  /Volumes/Time Machine
//user@nas.example.org/cdimages      10Ti  534Gi  9.8Ti        5%  /Volumes/cdimages
```

That is six rows from seventeen mounts, with no mount-point patterns
configured.

## Status

v0.1 in progress. Mount enumeration, the visibility rules, container
collapsing, snapshot filtering, units, and plain/ANSI/POSIX/JSON output are
implemented and tested. The config file and theming land in v0.2; the filter
expression language in v0.3.

## Usage

```sh
dfx                      # real filesystems, human-readable
dfx -h /                 # df-compatible: -h is human-readable, NOT help
dfx --help               # help
dfx -a                   # everything, with APFS volumes split out
dfx --no-collapse        # per-volume figures, noise still hidden
dfx --only-snapshots     # just APFS/ZFS snapshots
dfx -T noapfs            # exclude a filesystem type
dfx -Y -i                # add type and inode columns
dfx -o size,use,mount    # choose columns
dfx --json               # machine-readable
dfx -P                   # POSIX output for parsers
```

### Aliasing to `df`

`dfx` is meant to be aliased to `df` in interactive shells, so `-h`, `-k`,
`-m`, `-g`, `-i`, `-P`, `-T` and a path argument behave as BSD `df(1)` does.
Help is `--help` only, because `-h` belongs to human-readable.

```sh
alias df=dfx
```

Two things to know:

- Aliases do not apply in scripts, so `/bin/df` stays untouched there. Never
  define a shell *function* named `df`; that would leak into scripts.
- On a Mac boot disk this changes what you see: one row instead of several, and
  the container's usage instead of the sealed root volume's. That is the point,
  but it is a real change. `--no-collapse` gives the old view and `-P` never
  collapses.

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

The visibility rules are pure functions over a `Mount` struct, tested against a
transcribed real macOS mount table and a synthetic Linux one, so they can be
exercised for either platform from either platform. That logic is the whole
point of the tool and the part the alternatives got wrong, so changes there
need tests.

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

MIT. See [LICENSE](LICENSE).
