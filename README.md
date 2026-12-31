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
dfx has a TOML config with themeable semantic roles, a configurable usage
graph, and defaults for every flag.

See [DESIGN.md](DESIGN.md) for the measurements and the reasoning.

## What dfx shows

On macOS, by default, dfx lists real filesystems and reports an APFS container
as a single row carrying the container's real usage:

```text
MOUNTED ON               SIZE   USED  AVAIL  CAPACITY
/                       460Gi  427Gi   33Gi  █████████▒  93%
/Users/me/.mnt/backups   11Ti  790Gi  9.8Ti  █▒▒▒▒▒▒▒▒▒   7%
/Volumes/2tb_T5         1.8Ti  1.4Ti  464Gi  ███████▒▒▒  75%
/Volumes/4tb_blue       3.6Ti  2.8Ti  817Gi  ████████▒▒  78%
/Volumes/Time Machine   3.6Ti  3.5Ti  115Gi  ██████████  97%
/Volumes/cdimages        10Ti  534Gi  9.8Ti  █▒▒▒▒▒▒▒▒▒   5%
```

The device node and filesystem type are not in the default set: `/dev/disk3s1s1`
tells a human nothing, and a collapsed APFS container has no single device node
to name. `dfx -o +source,+type` brings both back, and `dfx --layout box` draws
the full framed table.

That is six rows from seventeen mounts, with no mount-point patterns
configured. In a terminal the capacity figure and the graph are coloured by
how full the filesystem is.

## Status

v0.4. Mount enumeration, the visibility rules, container collapsing, snapshot
filtering, units, four selectable output layouts, POSIX and JSON output, the
config file, theming, the usage graph, column modifiers, shell completion of
flag values, `--watch` and the filter expression language are implemented and
tested.

The default layout changed in v0.4: output is frameless, led by the mount
point, with the device node and filesystem type available through
`-o +source,+type`. `--layout box` restores the previous framed table.

Next up are grep-style exit codes and columns that narrow rather
than wrap; see the [open issues](https://github.com/dewab-org/dfx/issues).

## Usage

```sh
dfx                      # real filesystems, human-readable
dfx -h /                 # df-compatible: -h is human-readable, NOT help
dfx --help               # help
dfx -a                   # everything, with APFS volumes split out
dfx --no-collapse        # per-volume figures, noise still hidden
dfx --only-snapshots     # just APFS/ZFS snapshots
dfx -T noapfs            # exclude a filesystem type
dfx -i                   # add inode columns
dfx --layout box         # the framed table
dfx --layout compact     # one line per filesystem, no header
dfx --layout group       # rows sectioned by device
dfx --plain              # no frame and no colour, for plain terminals
dfx -w                   # re-render every 2s until interrupted
dfx -w --interval 10s    # at your own interval
dfx --no-bar             # hide the usage graph
dfx --bar-style braille  # seven styles; see "Usage graph" below
dfx --theme catppuccin-mocha
dfx --json               # machine-readable
dfx -P                   # POSIX output for parsers
```

### Filtering

```sh
dfx -f 'local & use > 90%'      # local disks nearly full
dfx -f local,use'>'90%          # same, no quotes needed
dfx -f 'type = apfs | type = hfs'
dfx -f 'mount ~ volumes'        # case-insensitive substring
dfx -f 'size > 1T & avail < 100G'
dfx -f snapshot                 # snapshots, hidden by default
dfx -f 'inodes > 1M'
```

Fields are the column names (`size`, `used`, `avail`, `use`, `inodes`,
`iused`, `ifree`, `iuse`, `source`, `type`, `mount`, `container`) plus the
flags `local`, `remote`, `snapshot`, `hidden`, `pseudo`, `bind`, `readonly`
and `root`.

Combine with `&`, `|`, `!` and parentheses. `,` is a shell-safe synonym for
`&`, so the common case needs no quoting. Sizes take `k M G T P` (powers of
1000) or `Ki Mi Gi Ti Pi` (powers of 1024); shares are written `90%` or `0.9`.
`=` is exact and `~` is a case-insensitive substring.

Two rules worth knowing:

- **Naming a field lifts its suppression.** dfx hides pseudo filesystems,
  kernel-hidden mounts and snapshots by default, so `-f snapshot` lists
  snapshots while `-f 'size > 1G'` leaves the default view alone rather than
  surfacing every large pseudo mount.
- **Every row shown satisfies the filter.** The predicate is applied after
  APFS container collapsing, so a container row is judged on the figures it
  displays, not on whichever volume inside it happened to match.

Set it permanently with `expr` under `[filters]` in config. An explicitly
named path wins over a filter: `dfx -f 'size > 1T' /` reports `/` regardless.

### Sorting

`--sort` takes any filter field. Use `dfx --sort -use` for the fullest
filesystems first or `dfx --sort avail` for the least free space first.
Sorting uses the figures after container collapsing. Unknown figures come
last in both directions. Ties use mount point order, the default.
`-P` ignores sorting options.

### Columns

```sh
dfx -o size,use,mount    # an explicit set, replacing the defaults
dfx -o +flags            # the defaults plus a column
dfx -o -mount,-size      # the defaults without some columns
dfx -o -mount,+flags     # both at once
```

Available: `source`, `type`, `size`, `used`, `avail`, `use`, `bar`, `inodes`,
`iused`, `ifree`, `iuse`, `mount`, `flags`.

Mixing a bare name with a modifier is rejected, because `size,+flags` could
mean either "exactly these two" or "the defaults plus two".

### Usage graph

Seven styles, `blocks` by default.

```text
blocks     ██████▒▒▒▒      squares    ▪▪▪▪▪▪▫▫▫▫
braille    ⣿⣿⣿⣿⣿⡇⠤⠤⠤⠤      rings      ◉◉◉◉◉◉◌◌◌◌
pips       ▮▮▮▮▮▮▯▯▯▯      ascii      ######----
                           ascii-dot  ######....
```

Set with `--bar-style`, or `bar_style` in config. `--bar-width` sets the
length, `--no-bar` removes it.

`braille` is the one with sub-cell resolution — a half cell is the left dot
column — so it reads more finely than `blocks` at the same width, and it is
exact-width on every terminal.

### Terminals that treat ambiguous-width characters as wide

If your terminal is set to render East-Asian-Ambiguous characters double-width
(iTerm2 has the option, and it is the common default in CJK locales), use:

```sh
dfx --ambiguous-width wide
```

That makes dfx measure columns the way your terminal draws them, and it
switches the table frame to ASCII, because every Unicode box-drawing set —
light, heavy, double and rounded alike — is itself ambiguous-width and cannot
align there. Set `ambiguous_width = "wide"` in config to make it permanent, or
leave it at `auto`, which reads your locale.

Every bar style except `blocks` is exact-width under either setting. `blocks`
is built from `█` and `▒`, which are ambiguous-width, so it renders at double
width there — consistently at any fill, so the table stays square, but
`braille` is the closer-looking alternative if that bothers you.

### Configuration

```sh
dfx config path          # where dfx looks
dfx config show          # what it loaded
dfx config init          # write a commented starter file
```

Read from `$DFX_CONFIG`, else `$XDG_CONFIG_HOME/dfx/config.toml`, else
`~/.config/dfx/config.toml`. Every setting is a default that a flag overrides.

```toml
[defaults]
sort      = "-use"
theme     = "catppuccin-mocha"
bar_style = "blocks"
bar_width = 12
box_style = "unicode"      # or "ascii"
ambiguous_width = "auto"   # auto | narrow | wide
columns   = ["source", "type", "size", "used", "avail", "use", "bar", "mount"]

[filters]
fstypes   = ["noautofs"]
snapshots = "hide"
expr      = "local & use > 10%"

[theme.mine]
header  = "bold #cba6f7"
dim     = "#6c7086"
track   = "#45475a"
low     = "#a6e3a1"
mid     = "#f9e2af"
high    = "#f38ba8"
mid_at  = 0.75
high_at = 0.90
```

Colours accept `#rrggbb`, `#rgb`, a terminal colour name with an optional
`bright-` prefix, a 256-colour index, or `default` — each optionally prefixed
with `bold`, `dim`, `italic`, `underline` or `reverse`. A theme named like a
shipped one shadows it, so `ansi` can be rethemed without renaming it.

Two things to know about config and scripts:

- **`-P` ignores the config file entirely.** It exists so other programs can
  parse dfx, and output meant for a parser must not depend on anyone's
  configuration.
- `--json` does honour config, since its promise is a stable schema while the
  row set is your query. Use `--no-config` when a script wants neither.

An unknown config key warns and dfx runs anyway, so a config written for a
newer dfx will not brick an older binary. A malformed file or an invalid value
is fatal.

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

Homebrew, which also installs the shell completions:

```sh
brew install dewab-org/custom/dfx
```

From source:

```sh
go install github.com/dewab-org/dfx@latest
```

Or download a release archive for darwin/linux × amd64/arm64 from the
[releases page](https://github.com/dewab-org/dfx/releases). Each archive is
named `dfx_<version>_<os>_<arch>.tar.gz` and contains the binary, the docs and
completions for bash, zsh and fish.

### Verifying a download

`SHA256SUMS` is signed with keyless [cosign](https://github.com/sigstore/cosign),
so there is no key to distribute and nothing to trust but the workflow identity
that built it. `SHA256SUMS.bundle` carries the signature, the certificate and
the transparency log entry together:

```sh
cosign verify-blob --bundle SHA256SUMS.bundle --certificate-identity-regexp '^https://github\.com/dewab-org/dfx/' --certificate-oidc-issuer https://token.actions.githubusercontent.com SHA256SUMS
```

Then check the archive against it:

```sh
shasum -a 256 -c SHA256SUMS --ignore-missing
```

### Shell completions

Homebrew and the release archives both ship them. Installed another way, dfx
generates its own:

```sh
dfx completion zsh > "${fpath[1]}/_dfx"
```

`dfx completion bash` and `dfx completion fish` are also available.

Flag values complete too, not just flag names:

```text
dfx --layout <TAB>      airy  box  compact  group
dfx --theme <TAB>       ansi  catppuccin-latte  catppuccin-mocha  none
dfx -T <TAB>            apfs  autofs  devfs  hfs  smbfs
dfx -o size,<TAB>       size,source  size,type  size,used  ...
dfx -f <TAB>            avail  container  local  mount  use  ...
```

`--theme` includes any theme defined in your config file. `-T` offers the
filesystem types actually mounted on this machine rather than every type that
exists, and offers the `no` exclusion forms once the word starts with an `n`.
`-o` and `-f` complete one element at a time, keeping what you have typed.

The completion scripts query the binary, so these stay current when dfx is
upgraded -- there is no need to regenerate a script you have already installed.

### Configuration

```sh
dfx config init
```

writes a fully commented config file, creating the directory if it does not
exist. `dfx config` prints where it would look, `dfx config show` prints what
is loaded.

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
