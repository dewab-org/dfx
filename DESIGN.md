# dfx — design

Working notes. Decisions here are provisional; open questions are marked.

## Decisions made

| | |
| --- | --- |
| Language | Go — `duf` and `gdu` are Go, so their per-platform mount enumeration is readable prior art; a static binary drops into the existing `tools/install.py` release matrix |
| Name / binary | `dfx` |
| Repo | `dewab-org/dfx`, public |
| Config | `$XDG_CONFIG_HOME/dfx/config.toml` |
| CLI library | Cobra (see below) |
| License | MIT |
| Interface shape | Flags, not verbs (see below) |
| `df` compatibility | Flags accepted with BSD semantics; `-h` is human-readable, help is `--help` |

## Aliasable to `df`

`alias df=dfx` must not surprise, because the point is not to retrain muscle
memory. Consequences:

- **`-h` is human-readable, never help.** Help is `--help` only. Human-readable
  is also the default, so `-h` is strictly a no-op that exists to keep `df -h`
  working — which is reason enough. See the Cobra section for how `-h` is
  reclaimed, and note the regression test that guards it.
- Accept and honour `df`'s common flags with **BSD semantics**, since BSD `df`
  is what the alias shadows on macOS:
  - `-T type` *filters* by filesystem type, and a `no` prefix excludes
    (`-T noapfs`). Long form `--fstype`.
  - `-Y`, BSD's filesystem-type *column* flag, is **not** accepted. The type
    column is in dfx's default set, so `-Y` was a no-op in every invocation
    except against a config `columns` list that omitted it — and `-o +type`
    already covers that, generally and without a second mechanism. Nobody's
    muscle memory types `-Y` to ask for something already on screen. Note
    that GNU `df` spells this flag `-T`, which collides with the filter
    above; BSD wins there, as everywhere else here.
  - `-P` emits 512-byte blocks, and `-P -k` emits 1024, per POSIX. GNU `df -P`
    uses 1024, which is the other collision; BSD wins again.
  - `-h -H -k -m -g -b -i -I -l -c` behave as BSD `df` does, except that inode
    columns are **off** by default and `-i` adds them. BSD `df` shows them by
    default to conform to SUSv3, but APFS reports a nominal several-hundred-
    million free inodes that tells nobody anything, and the columns crowd out
    the useful ones on a narrow terminal. `-I` is accepted and is a no-op.
- `dfx /path` reports the filesystem containing that path, even one the default
  rules would hide.
- `-P` is the escape hatch for anything that parses output: fixed columns, no
  colour, no box drawing, and no container collapsing.
- Aliases do not apply in scripts, so `/bin/df` is unaffected there. Do not
  ship a shell *function* named `df`, which would leak into scripts.

### Rejected: dispatching on `argv[0]`

Considered and rejected: installing a `df` symlink and switching flag dialects
when invoked under that name, optionally gated by a config setting.

- It makes the grammar depend on invisible state. `dfx -h` and `df -h` would be
  the same binary doing opposite things, and with a config gate the answer
  would depend on a file in `~/.config` that nothing on the command line
  reveals. Every bug report would need "how did you invoke it, and what is in
  your config".
- A symlink named `df` early in `PATH` **does** apply in scripts, unlike an
  alias. That is strictly more dangerous than the shell function this document
  already forbids. Placed later in `PATH`, nothing would ever invoke it as
  `df` and the feature would be dead code.
- It buys nothing that is not already had. The muscle-memory problem is
  essentially one flag, `-h`, and that is solved directly by keeping `-h` as
  human-readable. The rest of BSD `df`'s surface is accepted as dfx flags
  anyway, so `df -hi /` and `df -P` work however they are invoked.
- The precedents differ in kind. busybox multiplexes genuinely different
  programs behind one binary; `gzip`/`gunzip` flips one boolean. Neither
  maintains two incompatible flag grammars for the same program.

## CLI library: Cobra

Cobra, decided. Rationale:

- Shell completions for bash/zsh/fish come for free (tracked as issue #1, not
  in v0.1).
- POSIX-style combined shorthands (`-ha`) work. Go's stdlib `flag` cannot do
  this — `-hi` fails with "flag provided but not defined: -hi" — and also
  treats `-help` and `--help` as the same flag.
- A root command with its own `Run` can gain subcommands later without
  breaking bare `dfx`, which keeps the "verbs later if ever" door open.

### Reclaiming `-h` from help

Cobra's `InitDefaultHelpFlag` only adds its own `-h` shorthand if no flag
already claims `h`, and it merges persistent flags before checking. So
declaring help **without** a shorthand first frees `-h`:

```go
root.PersistentFlags().Bool("help", false, "show help")
root.Flags().BoolVarP(&human, "human-readable", "h", false, "human-readable sizes")
```

Tested against a real build (Cobra latest, Go 1.27): `-h /` set human and left
`/` as a positional arg; `--help` still printed usage.

`TestDashHIsHumanReadableNotHelp` calls `InitDefaultHelpFlag` directly and
asserts that `-h` resolves to `human-readable` and that `--help` has no
shorthand. **Do not give `--help` a `-h` shorthand to tidy this up.** `df -h`
printing a usage screen instead of a table is the one bug that would make the
alias user-hostile, which is why it is pinned by a test rather than a comment.

## Interface shape: flags, not verbs

dfx has one operation — print a table of filesystems. A verb structure would
mean typing `dfx list` for the common case to buy nothing. The only plausible
future verb is `dfx config` (print config path, write a starter file) in v0.2,
and Cobra adds that to a root command that already has a default action without
breaking bare `dfx`. So this is reversible at zero cost and is not being done
now.

One edge case if verbs are ever added: Cobra resolves `args[0]` against
subcommand names before treating it as a positional, so a directory literally
named `config` would need `dfx ./config`. Acceptable.

## The correctness bug in duf and dysk

This is the strongest reason for dfx to exist and it was missing from the
original brief.

`statfs(2)` on APFS reports **container-wide** numbers. Every volume in a
container reports the same totals, so anything built on `statfs` alone shows
the container's usage on every volume. Measured on a real machine where `/` is
a read-only system volume holding 13 GiB inside a 460 GiB container:

| source | `/` used | `/` use% |
| --- | --- | --- |
| `duf -only-mp /` | 422.9G | 91.8% |
| `gdf -h /` | 423G | 92% |
| macOS `df -h /` | 13Gi | 26% |
| `diskutil info /` "Volume Used Space" | 13.76 GB | — |

duf and dysk are not merely noisy on macOS — their Used and Use% columns are
wrong for every APFS volume. A broken filter is visible; a wrong percentage is
believed.

### Per-volume usage: `getattrlist`, no cgo

macOS `df` does not use `statfs` for Used. The correct source is
`getattrlist(2)` with `ATTR_VOL_INFO | ATTR_VOL_SIZE | ATTR_VOL_SPACEAVAIL |
ATTR_VOL_SPACEUSED`, reached through `syscall.Syscall6` — roughly 40 lines, no
cgo, and it cross-compiles to darwin/amd64. Verified output matches `df`
exactly:

```text
/                        size=460.4Gi avail=37.5Gi used=12.82Gi
/System/Volumes/Data     size=460.4Gi avail=37.5Gi used=399.43Gi
/System/Volumes/VM       size=460.4Gi avail=37.5Gi used=0.00Gi
```

`golang.org/x/sys/unix` does not wrap `getattrlist` (checked v0.51.0), so this
is hand-rolled either way.

Risk: `syscall.Syscall6` on darwin routes through libSystem's deprecated
`syscall()` shim. If that is ever removed, the replacement is a
`//go:cgo_import_dynamic libc_getattrlist getattrlist "/usr/lib/libSystem.B.dylib"`
trampoline — the same shape `x/sys/unix` uses, still no cgo.

## APFS container collapsing

On macOS the honest single row for the boot disk is the **container**, not any
volume in it. With per-volume usage, `/` reports 13 GiB, which is not the answer
to "how full is my Mac"; that is the container's 423 GiB. Showing one row per
volume with identical container totals — what duf and dysk do — is the worst of
both.

So, by default, dfx collapses the volumes of one APFS container into a single
row:

- Group by container id, derived by stripping the volume/snapshot suffix from
  `f_mntfromname`: `/dev/disk3s1s1` and `/dev/disk3s5` both → `disk3`. No
  `diskutil` call needed.
- The row's mount point is the container's `MNT_ROOTFS` volume if it has one,
  otherwise its shortest mount path.
- The row's figures come from `statfs` (`used = blocks - bfree`), which is
  exactly the container-wide number that is wrong per-volume and right here.

Consequence: the collapsed path needs no `getattrlist` at all. `getattrlist` is
needed only for the split view, which is where per-volume usage is the correct
figure.

`--all` splits containers back out, and `--no-collapse` splits them while
keeping the noise rules, so "split volumes but still hide the noise" is
expressible.

### Collapsing is human output only

Collapsing does **not** apply to `-P` or `--json`. A collapsed row is not a
filesystem: it has no single mount point and its device is a container rather
than anything `df` would ever name, so emitting one would invent a row no
parser expects. `--json` consumers want the real mount list and can aggregate
themselves; every row carries its `container` field for exactly that. `-P`
exists to be parsed, so it gets the real list too.

`--collapse` forces it back on for either, for the rare case of wanting the
aggregate in JSON.

### This is the project's largest behavioural departure

Collapsing by default means `alias df=dfx` visibly changes what `df` prints on
a Mac boot disk: one row where there were several, and a different Used figure
(the container's 423 GiB rather than the sealed root volume's 13 GiB). That is
the intended improvement — the 13 GiB figure answers a question nobody asked —
but it is a real change to a familiar command's output and should be read here
rather than discovered. `--no-collapse` reproduces the old per-volume view, and
`-P` and `--json` never collapse at all.

## macOS "real filesystem" defaults

An earlier draft borrowed dysk's path-based normality rule. That turns out to be
reimplementing a flag the kernel already sets. `MNT_DONTBROWSE` alone separates
signal from noise — no `/System` prefix matching, no `/Volumes/Recovery` special
case, no `.timemachine` glob.

Measured: `getfsstat(2)` returns 17 mounts on a real machine, and
`!MNT_DONTBROWSE` yields exactly the 6 real filesystems with zero noise.

| mount | type | `DONTBROWSE` | kept |
| --- | --- | --- | --- |
| `/` | apfs | clear | yes |
| `/dev` | devfs | set | no |
| `/System/Volumes/{VM,Preboot,Update,xarts,iSCPreboot,Hardware,Data}` | apfs | set | no |
| `/System/Volumes/Data/home` | autofs | set | no |
| `/Volumes/Recovery` | apfs | set | no |
| `/Volumes/.timemachine/<uuid>/<date>.backup` | apfs | set | no |
| `/Volumes/2tb_T5`, `/Volumes/Time Machine` | apfs | clear | yes |
| `/Volumes/4tb_blue` | hfs | clear | yes |
| `/Volumes/cdimages`, `/Users/<user>/.mnt/backups` | smbfs | clear | yes |

dysk's path rules are kept only as a documented fallback in case a future macOS
stops setting the flag.

Note `/System/Volumes/Data` is hidden by this rule even though it holds the
399 GiB. Container collapsing is what makes that correct rather than
misleading: the collapsed `/` row carries the container's full usage.

The same `statfs` struct also provides, for free: `MNT_LOCAL` (the local/remote
distinction that disk technology detection was going to be needed for),
`MNT_RDONLY`, `MNT_ROOTFS`, `f_mntfromname` and `f_fstypename`.

## Snapshot filtering

Mounted filesystem snapshots are hidden by default and selectable with
`--snapshots` (include) or `--only-snapshots` (exclusively). A machine with
Time Machine local snapshots or periodic ZFS snapshots can have dozens mounted,
and none of them answer "how much room is left".

Detection is per platform:

- **macOS**: `MNT_SNAPSHOT`, **excluding** `MNT_ROOTFS`. The exclusion is not
  optional: macOS boots from a sealed APFS snapshot, so `MNT_SNAPSHOT` is set
  on `/` as well. Testing the flag alone hides the root filesystem. Measured on
  a real machine, `/` has flags `0x4480d001` (`SNAPSHOT|ROOTFS|RDONLY`) and the
  Time Machine snapshot mount has `0x44909019` (`SNAPSHOT|DONTBROWSE|RDONLY`).
- **ZFS**: a dataset named `pool/dataset@snapname`, or a mount point under
  `<dataset>/.zfs/snapshot/`. The dataset name is checked rather than only the
  path, because a snapshot can be mounted anywhere with
  `mount -t zfs pool/ds@snap /mnt`.

A tempting shortcut that does not work: testing for `@` in the mount source.
SMB sources contain one too (`//user@host/share`). The macOS APFS snapshot form
is `com.apple.TimeMachine.<date>.backup@/dev/disk10s2`, so only the flag is
reliable there.

Asking for snapshots overrides the normality rules for snapshot rows. Every
macOS snapshot mount also carries `MNT_DONTBROWSE`, so applying the noise
filter to them would make `--snapshots` and `--only-snapshots` silently return
nothing — the same class of bug as duf's ignored `-hide-mp`. There is a test
for this.

btrfs snapshots are **not** detected. A btrfs snapshot is a subvolume and is
indistinguishable from any other subvolume without btrfs ioctls. Out of scope
unless someone asks.

## Linux defaults

No `DONTBROWSE` equivalent, so the rule is type- and source-based: hide pseudo
filesystems (`proc`, `sysfs`, `devtmpfs`, `cgroup*`, `securityfs`, `tracefs`,
`bpf`, `pstore`, `debugfs`, `configfs`, `fusectl`, `squashfs` snap mounts,
`overlay` where the source is not a device), and hide bind mounts that duplicate
a filesystem already listed. There is no container indirection to collapse.

## Phasing

- **v0.1** — mount enumeration (darwin + linux), correct macOS defaults and
  container collapsing, `--all`, snapshot filtering, column selection, SI/IEC
  units, and plain + ANSI + POSIX + JSON output. This fixes both the filtering
  duf got wrong and the arithmetic duf and dysk got wrong.
- **v0.2** — config file, theming, the usage graph, and column modifiers.
  Neither `duf` nor `dysk` has a config file at all.
- **v0.3** — filter expression language. `-f`, plus `filters.expr` in config.
- **Tabled** — disk technology detection. See below.

## Disk technology detection — tabled

Tabled, not cut. It is the most code for the least value: it is information you
read about once per machine, not every time you check free space.

Beyond cost, it has no correct answer in exactly the cases where someone would
ask. A Fusion drive, a RAID set, or an LVM volume group spanning rotational and
non-rotational members needs one value for the column and the truth is "both".
NVMe-versus-SATA also changes no decision anyone makes while looking at free
space.

What `statfs` already gives for free — device node, local versus remote,
read-only — answers "what is this" at zero cost, and is in v0.1.

If it is ever built:

| | macOS | Linux |
| --- | --- | --- |
| Source | `diskutil info -plist` (`SolidState`, `Protocol`, `MediaType`), or IOKit | `/sys/block/<dev>/queue/rotational`, `device/transport` |
| Indirection | APFS synthesized disks: `/` on `disk3s1s1` → container `disk3` → physical `disk0`; technology lives on the physical | Stacking: mount → dm/LVM → LUKS → md → partition → disk; must walk the holders chain |
| No answer | SMB/NFS mounts have no local technology | same |

Linux is cheap (sysfs reads). macOS is the expensive side: shelling out to
`diskutil` per device contradicts "lightweight", and IOKit is real work.
Technology never changes between runs, so cache by device UUID if built at all.

## Filtering

`dysk`'s expression language is the right model:

```sh
dfx -f 'free<100G | use>65%'
dfx -f 'type=apfs & !mount=/System'
```

Operators `<  <=  >  >=  <>  =  ==`, combined with `|  &  !` and parentheses;
sizes accept SI and IEC units; shares accept `65%` or `0.65`.

Convenience flags such as `--type` should be sugar that desugars into the same
filter AST, not a second code path — that is where `duf` went wrong.

### `--all` semantics

`--all` means **default filters off; explicitly requested filters still
applied**. So `dfx --all --type apfs` still filters by type. `dysk` chose the
other reading and had to document that `-a` is needed even when filtering,
which is evidence against it; GNU `df -a -t ext4` also still filters.

`--all` additionally splits APFS containers back into their volumes.

## Theming

Both named palettes and arbitrary color, with named palettes shipped in-tree.

The default is **16-color ANSI**, so dfx inherits whatever the terminal is
already themed as. Shipping Catppuccin Mocha as the default would be wrong on
every machine but the author's.

Config addresses semantic roles rather than individual cells, so a palette can
be swapped without touching the renderer and a config file has stable names to
bind to:

| role | paints |
| --- | --- |
| `header` | column headings |
| `dim` | type and flags cells, read-only and snapshot sources, unknown values |
| `track` | the unfilled part of the usage graph |
| `low` / `mid` / `high` | the capacity figure and the filled part of the graph |
| `mid_at` / `high_at` | the thresholds between those three, as fractions |

Each color role accepts `#rrggbb`, `#rgb`, one of the sixteen terminal color
names with an optional `bright-` prefix, a 256-color index, or `default`, each
optionally prefixed with `bold`, `dim`, `italic`, `underline`, `blink`,
`reverse` or `strike`.

Named colors are deliberately the terminal's own palette rather than fixed RGB,
so a theme written in them follows the terminal. A theme name defined in config
shadows a shipped one, so `ansi` can be rethemed without renaming it everywhere.

## The usage graph

The default view carries a graph of capacity alongside the percentage, because
the shape of a row is readable at a glance in a way a number is not.

### Styles

| style | full | track | partials | sub-steps per cell | width |
| --- | --- | --- | --- | --- | --- |
| `blocks` (default) | `█` | `▒` | — | 1 | ambiguous |
| `braille` | `⣿` | `⠤` | `⡇` | 2 | narrow |
| `pips` | `▮` | `▯` | — | 1 | narrow |
| `squares` | `▪` | `▫` | — | 1 | narrow |
| `rings` | `◉` | `◌` | — | 1 | narrow |
| `ascii` | `#` | `-` | — | 1 | narrow |
| `ascii-dot` | `#` | `.` | — | 1 | narrow |

`braille` gets exactly two sub-steps, because a braille cell is two dot
columns wide: a half cell is the left column, `⡇`. Its track is `⠤`, a dotted
baseline. `⠿` was rejected as too dense to contrast with `⣿`, and the blank
`⠀` as invisible, which loses the "how much is left" cue entirely. It is the
only style with sub-cell resolution, and the only non-ASCII one that is
exact-width everywhere, which makes it the one to reach for when either
property matters.

### Rejected: `smooth`, `dots` and `vertical`

Three styles were shipped and then removed, which is worth recording so they
are not reinvented.

`smooth` subdivided each cell eight ways with partial-width blocks
(`▏▎▍▌▋▊▉`) and was the original default. `vertical` did the same with
partial-*height* blocks (`▂▃▄▅▆▇`), giving a ramped trailing edge. `dots` used
`●` against a `·` track.

All three are built from East-Asian-Width Ambiguous glyphs, and the two
partial sets are the worst case: a style's resolution then depends entirely on
glyphs that some terminals draw at twice the intended width. A usage graph
that silently halves its own precision depending on a terminal setting is
worse than one that never claimed the precision. `braille` delivers sub-cell
resolution with Narrow glyphs instead, so the capability survives the cut.

The accepted cost is that the default bar has one step per cell, so at width
10 it cannot tell 91% from 94% — both round to nine cells. The `use` column
sits immediately beside the bar and carries the exact figure, so the bar is a
glance value and the number is the answer. Anyone who wants the bar itself to
resolve further has `braille` and `--bar-width`.

### Why `blocks` uses a `▒` track

`blocks` is the one surviving style with Ambiguous glyphs, because `█` against
a flat track is the conventional shape for this and worth keeping as the
default.

Its track is `▒`, not the `░` it originally shipped with, because `█` is
Ambiguous while `░` is Narrow. That mixed pair made the bar's own display
width vary with its fill: measured on a wide-ambiguous terminal, a ten-glyph
bar occupied 10 cells empty, 15 at half and 20 full. `▒` is Ambiguous like
`█`, so every glyph is the same width and the bar is uniform at any fill —
doubled under a wide-ambiguous policy, but consistently so, which is what the
column measurement needs.

### Resolution and rounding

The partial-glyph arithmetic is generic in the number of partials. With `k`
partial glyphs the sub-cell divides into `k+1` buckets, and
`bucket = int(remainder * (k+1))` selects one, with bucket 0 meaning no
partial glyph. `braille` is now the only style with partials, and the
generalisation is what keeps it honest: the original hardcoded eighths would
have treated any 1% remainder as a half cell.

Where a style has no partial glyphs it **rounds to the nearest cell** rather
than truncating. Truncating would make 99% of a ten-cell bar read as 90%,
which is the one thing a usage graph must not do.

### Other properties

- Width is configurable, default 10, capped at 100. A bar is a glance-value
  graph, not a chart. The width counts **glyphs**, not display cells; see the
  ambiguous-width section for when those differ.
- The filled and unfilled portions are colored separately — capacity color and
  `track` — so an empty bar reads as background rather than as data.
- Disableable with `--no-bar`, or `bar = false` in config, or by dropping the
  `bar` column.
- Omitted from `-P` and absent from `--json`, both of which carry the capacity
  as a number instead.

## Display width, and the ambiguous-width problem

Column alignment needs the *display width* of a string, not its rune count.
dfx got this wrong until the two were measured, and there were two distinct
bugs.

### Ambiguous-width glyphs

`█`, the partial blocks `▏▎▍▌▋▊▉`, `●` and `·` are all Unicode
East-Asian-Width **Ambiguous**. A terminal configured to treat ambiguous
characters as wide — iTerm2 has the setting, and it is common in CJK locales —
renders them double-width, which made the table ragged there.

Worse than simply doubling: a bar's own length *varied with its fill* wherever
a style mixed width classes, as the original `smooth` and `blocks` both did by
pairing an Ambiguous `█` with a Narrow `░` track. Measured, a ten-glyph
`smooth` bar occupied 10 cells empty, **17 at 50%**, and 20 full. That is what
drove `blocks` to a `▒` track and contributed to dropping `smooth` outright.

Counter-intuitively, braille is the safest non-ASCII option: all of
U+2800–28FF is Narrow, as are `▮▯`, `▪▫`, `◼◻` and `◉◌`. So every style except
`blocks` is exact-width under either policy.

### Decomposed Unicode

macOS APFS stores filenames in NFD. `/Volumes/Café` therefore arrives as 14
runes occupying 13 cells, so *every* non-ASCII volume name was misaligned,
independently of any terminal setting. The same fix covers both: measure with
`github.com/mattn/go-runewidth` rather than counting runes.

### The policy

`--ambiguous-width auto|narrow|wide`, or `ambiguous_width` in config. `auto`
resolves from the locale via `runewidth.IsEastAsian`, which reads
`LC_ALL`/`LC_CTYPE`/`LANG`.

The measurer is built from `runewidth.NewCondition` rather than the package's
global condition, so loading a config never mutates process-wide state and two
policies can coexist within one process. That is what makes the tests able to
assert both at once.

`-P` is unaffected by the config file, as with everything else, so it resolves
`auto` from the locale. It still aligns correctly; the config simply cannot
reach it.

### Frame style

Box-drawing characters are Ambiguous too — and not just the light set:
`┃━┏┳┓`, `║═╔╦╗` and `╭╮╰╯` are all Ambiguous as well. There is **no** Unicode
frame that aligns under a wide-ambiguous terminal, and no amount of cell
padding fixes the frame itself.

So `--box-style unicode|ascii`, or `box_style` in config. The ASCII frame uses
`+`, `-` and `|`, all Narrow.

When the resolved width policy is `wide`, the box style defaults to `ascii`,
because there the Unicode frame is *known broken* rather than merely less
pretty. An explicit `--box-style unicode` still wins. This is the same shape of
decision as collapsing being a human-output default: the default follows what
can actually work, and the flag overrides it.

### Color and the frame are independent

`--plain` is the only thing that removes the frame. Terminal detection governs
color alone.

This was originally conflated — the renderer was chosen from the color
decision — and it was wrong in both directions. `--color never` silently
dropped the box as well as the escapes, which made `--box-style` unreachable
for the very person most likely to want it, someone whose terminal mangles the
Unicode frame. And `--color always` lost its color whenever stdout was not a
terminal, which defeats the only reason to write `--color always`.

The consequence is that a pipe keeps the box. That is deliberate: the shape of
the output should not depend on context the command line does not reveal, and
`-P` and `--json` are the explicit ways to ask for something a program can
read.

`--plain` is not one of them. It drops the frame and the escapes for a terminal
that cannot render them, or for a human paging the output, but it stays a human
format: the columns are space-padded with the mount point first, so a mount
point containing a space (`/Volumes/Time Machine`) shifts every field after it
and `awk '{print $2}'` yields `Machine` rather than a size. It also keeps the
usage bar unless `--no-bar` is passed. Parsers want `--json`, or `-P` for the
`df` shape, where POSIX puts `Mounted on` last so the one field that can hold a
space is recoverable.

### Known limitation

`bar_width` counts glyphs, not cells. Under a wide-ambiguous policy an
ambiguous-glyph bar therefore occupies more cells than its configured width.
Padding keeps the table square, but such a bar is not a consistent visual
length across rows.

Making width mean cells would need per-glyph accounting across mixed-width
glyph sets — `█` is two cells while `░` is one — and the effective resolution
would silently halve. Not worth it: under the default policy on a non-CJK
locale every style is exact, and the five Narrow styles are exact under either.

## The filter expression language

`-f EXPR` / `--filter EXPR` filters rows by a predicate over a mount's fields.
It exists because the convenience flags do not compose: `-l`, `--remote` and
`-T` cover the three questions people ask most often, and nothing covers "the
local disks over a terabyte that are more than 90% full".

### Grammar

```text
Expr      := Or
Or        := And ( '|' And )*
And       := Not ( ( '&' | ',' ) Not )*
Not       := '!' Not | Primary
Primary   := '(' Expr ')' | Predicate
Predicate := Ident | Ident Op Value
Op        := '=' | '==' | '!=' | '<>' | '<' | '<=' | '>' | '>=' | '~'
```

Precedence is `!` then `&` then `|`, which is the convention everywhere else
and so needs no explanation. Parentheses override it.

`,` is a synonym for `&`. Every shell treats `&` and `|` as metacharacters, so
an expression using them must be quoted; `,` lets the common conjunctive case
go unquoted, as in `dfx -f local,use>90%`. That is worth one line of grammar.

### Fields

| field | type | from |
| --- | --- | --- |
| `size` | bytes | `Total` |
| `used` | bytes | `Used` |
| `avail` | bytes | `Free` |
| `inodes` `iused` `ifree` | count | inode figures |
| `use` | fraction | `Capacity()` |
| `iuse` | fraction | `InodeCapacity()` |
| `source` `type` `mount` `container` | string | the matching field |
| `local` `remote` `snapshot` `hidden` `pseudo` `bind` `readonly` `root` | bool | the matching flag |

The names are the column names wherever a column exists, so `-o` and `-f`
never disagree about what something is called.

### Values

- **Sizes** take a unit suffix: `k M G T P` are powers of 1000 and `Ki Mi Gi
  Ti Pi` powers of 1024, matching `--si` and the default respectively. A bare
  number is bytes. `1.5T` is accepted.
- **Fractions** are written `90%` or `0.9`. A bare number above 1 with no `%`
  is an **error**, not a silent 9000%: `use > 90` is the most natural thing to
  type and the most dangerous thing to guess at, so it is rejected with a
  message naming both accepted forms.
- **Strings** are a bare word (letters, digits and `_-./@:`) or a quoted
  string. `=` is exact and `~` is a case-insensitive substring match, which is
  what mount paths actually need. Globs and regexes are deliberately absent;
  if `~` proves insufficient, a regex operator can be added without
  disturbing anything.
- **Booleans** take no operator. `local` is the predicate; negate it with
  `!local`.

Comparison operators are rejected where they make no sense — `type > apfs` is
an error, not false — and the message names the field, its type and the
operators it accepts.

### How an expression meets the default visibility rules

This is the only genuinely hard decision here. dfx hides pseudo filesystems,
kernel-hidden mounts, bind duplicates and snapshots by default, and a filter
has to compose with that without either ignoring it or defeating it.

**Naming a field lifts that field's suppression.** An expression is otherwise
ANDed with the default rules.

So `-f 'size > 1G'` lists real filesystems over a gigabyte — it does not
suddenly surface every pseudo mount that happens to be large. But `-f
snapshot` lists snapshots, and `-f pseudo` lists pseudo filesystems, because
asking about a thing that is hidden by default is a request to see it.

The alternative readings are both worse. ANDing unconditionally would make
`-f snapshot` return nothing on macOS, where every snapshot mount also carries
`MNT_DONTBROWSE` — precisely the bug that makes duf's `-hide-mp` useless, and
the one dfx already fixed once for `--snapshots`. Lifting everything on any
expression would mean `-f 'use > 90%'` quietly changed which filesystems
exist.

`--all` still lifts every suppression, and an explicit path argument still
wins outright: `dfx -f 'size > 1T' /` reports `/` whatever its size, because
naming a filesystem is a stronger request than describing one.

### The convenience flags are equivalent to expressions

Every existing filter flag has an exact expression equivalent:

| flag | desugars to |
| --- | --- |
| `-l` | `local` |
| `--remote` | `remote` |
| `-T apfs` | `type = apfs` |
| `-T noapfs` | `!(type = apfs)` |
| `--only-snapshots` | `snapshot` |
| `--snapshots` | no predicate; lifts the snapshot suppression |

`--snapshots` is the case that proves the model: it was never a predicate but
a suppression override, and "lifts a suppression without adding a conjunct" is
already a thing the rule above can express. The three `SnapshotMode` values
map onto it exactly — hide is suppression on, show is suppression lifted, only
is suppression lifted plus the `snapshot` conjunct.

The flags are **not** implemented by desugaring into the parser. They remain
`Options.LocalOnly`, `Options.Types` and friends, which are the programmatic
API and are independently tested; routing them through the parser would be a
risky refactor for no behavioural gain. What that risks is drift — `local`
meaning one thing in `filterexpr` and another in `mountinfo` — so the
equivalence above is asserted by a test that runs each flag and its expression
and compares the output. That is cheaper than the refactor and catches the
same bug.

Flags and `-f` compose with AND, consistent with `--all --type apfs` already
filtering.

### The predicate runs after container collapsing

Order: default visibility, then collapsing, then the predicate.

The predicate must come last so that **every row shown satisfies it**. It was
originally applied inside `visible()`, before collapsing, and that was wrong in
a way that only shows up on APFS: a container row surfaced whenever any one of
its volumes matched, and then displayed the container's own aggregate.
Measured, `-f 'use < 10%'` reported `/` at 74% full, because the boot volume
alone is 10%, it matched, and collapsing replaced it with the container total.
A filter whose output does not satisfy the filter is worse than no filter.

The suppression-lift rule still runs first, in `visible()`. Which filesystems
exist is a separate question from which rows match, and only the former can
affect collapsing.

A useful consequence: a predicate and its negation partition the default
listing exactly, which there is a test for.

### Package boundary

The parser lives in `internal/filterexpr` and the evaluator is a method on
its AST. `internal/mountinfo` must not import it, or the dependency is
circular, so `mountinfo` declares the interface it needs:

```go
type Matcher interface {
    Match(Mount) bool
    Fields() []string
}
```

`Fields` is what the suppression-lift rule consults, which is why it is part
of the interface rather than an implementation detail.

### Unknown data makes a predicate false, and its negation true

A filesystem with no inode figures fails every inode predicate, whatever the
operator. `iused < 10` on such a mount is false rather than true, because
`InodesTotal == 0` is "we do not know" and not "zero inodes used" — APFS and
several network filesystems report nothing here. The same holds for `use`
where `Used+Free == 0`.

The consequence is that **negating an unknown is true**: `!(iuse > 90%)`
matches a filesystem with no inode data, because the inner predicate is false.
So a negated inode filter quietly includes filesystems that have no inodes at
all.

This is deliberate, and left as plain boolean logic rather than given
three-valued semantics. Making an unknown propagate through `!` would mean
every operator needed an unknown case, `&` and `|` needed truth tables, and
the language would acquire SQL's `NULL` problem — a large amount of machinery
and a new concept for users to learn, to improve one expression that is
already better written as `iuse <= 90%`. There is a test asserting the current
behaviour so it does not get "fixed" by accident.

### Numeric suffixes are the same everywhere

Inode counts take the same unit suffixes sizes do, so `inodes > 1M` works.
APFS reports inode totals in the hundreds of millions, which makes `1M` the
natural thing to type; rejecting it would be an exception to look up for no
reason. A count must still come out whole — `1.5M` is 1500000 and fine, a bare
`1.5` is not a number of inodes at all, and truncating it to 1 would accept
nonsense silently.

## Output layouts

`--layout airy|box|compact|group` selects the shape of human-readable output. `-P` and
`--json` are deliberately outside it: their shape is a contract with whatever
parses them, so no layout may touch it, and there is a test asserting a layout
cannot reach them.

The default is `airy`: no frame, dim uppercase labels, two-space gutters. The
frame was the default until v0.4. Two reasons it is not any more.

It costs width. The frame adds four columns of its own plus two per column
boundary, and on the 78-column terminal this was designed against that is the
difference between fitting and wrapping. A wrapped table is not a slightly
worse table; the alignment that the whole display-width exercise existed to
guarantee is gone, because the rows no longer start where the columns are.

It also draws the eye to the furniture. The figures are what someone ran `dfx`
to see, and in a framed table they compete with the rules for attention.
Removing the frame leaves them as the only loud thing on the line.

`box` remains, unchanged, for anyone who wants it, and `--box-style` still
chooses its glyphs. `--plain` is now the airy layout with colour forced off
rather than a third renderer: "no frame, no colour" was already what airy
produced with colour unset, and two code paths emitting almost the same bytes
is how they drift apart.

### Colour may reinforce a distinction, never carry it

This came out of mocking up layouts. One candidate drew the filled and unfilled
halves of the usage bar with the same glyph and distinguished them by colour
alone. It looked good, and it was broken: piped through anything that strips
colour, every bar rendered identically, so a filesystem at 5% and one at 97%
became indistinguishable. The bug was invisible in the mockup because the
mockup was coloured.

So: every distinction dfx draws must survive colour being stripped. The bar
uses different glyphs for filled and empty. The capacity thresholds colour the
figure, but the figure is already there to read. `NO_COLOR`, `--color never`,
a pipe, and a terminal with a broken palette all have to produce output that
still says the same thing.

The practical test is `dfx | cat`. If two rows that mean different things look
the same, the design is wrong, not the terminal.

### `compact`: one line per filesystem

No header, one line each: percentage, bar, available space and the word
`free`, then the mount point.

```text
 10% █▒▒▒▒▒▒▒▒▒  120Gi free  /
 75% ████████▒▒  470Gi free  /Volumes/2tb_T5
```

It answers "is anything full?" and nothing else, which is the right question
for a glance in a shell prompt or a tmux pane. The mount point goes last
because it is the only variable-width field, so nothing after it needs
padding. It is the real mount point: an earlier mockup showed `2tb_T5`, but
that was the mock script stripping `/Volumes/`, and dfx does not shorten what
it prints. `--total` appends a `total` line, since every row is a peer in one
flat list.

### `group`: sections keyed by device

A rule line per device, then its filesystems indented three spaces: mount
point, bar, percentage, `<avail> free of <size>`.

```text
── disk3 ───────────────────────────────────────────────────
   /                █▒▒▒▒▒▒▒▒▒  10%  414Gi free of 460Gi
```

Groups appear in the order their first row does and rows keep their input
order inside a group; both are held in slices, so output never depends on map
iteration. The heading is the basename of a `/dev/` source (`/dev/disk3` is
`disk3`). Any other source is used whole, because a network source such as
`//user@host/share` has a basename, `share`, that drops the host and would
mislabel the group. The rule is a fixed 60 cells, not the terminal width: dfx
does not query the terminal, and output should not change when piped. Its glyph
follows the box style, so under a wide ambiguous-width policy it falls back to
ASCII for the reason given under Frame style.

The heading is the APFS container when the volume is in one, and the device
node otherwise. The container is what the volumes genuinely share, and it is
what the figures describe; the slices' own device nodes are not. Keying on the
source would scatter one container's volumes into a section each under
`--no-collapse` -- `disk3s1s1` here, `disk3s5` there -- which is precisely the
case the layout exists for. With collapsing on, the container is already one
row and the heading simply names it.

The mount column is measured across every section but capped at 32 cells,
because the two obvious widths are both wrong. Measured across every row with
no cap, one outlier pads all of them: `dfx -a --layout group` turns up a
90-character `/Volumes/.timemachine/<uuid>/<date>.backup` path, and every
other row then carries about eighty columns of nothing. Measured within each
section instead, the common case goes ragged -- with APFS collapsing on, a Mac
yields one row per section, so no two bars would start in the same column.

So rows align on the widest mount point up to the cap, and anything past it
overflows on its own line rather than taxing the rest. The cap keeps the
longest aligned row inside the 78 columns these layouts target.

Honestly: `group` is still most useful with `--no-collapse`, or on a Linux host
with several volumes on one device. With APFS collapsing on, a Mac typically
yields one row per group, and the grouping is pure overhead. `--total` is
ignored here: a grand total under device sections would read as the last
device's own figure, and a per-group total would repeat the only row in the
common case.

Both layouts have a fixed shape, so like `-P` they ignore `--columns` rather
than rejecting it. `--no-bar` is honoured all the same, through its own option
rather than the column list: declining to reshape for a column selection is a
documented property of these layouts, but silently dropping a flag someone
typed is just a bug. `--bar-style` and `--bar-width` are honoured too. Colour
reinforces and never carries, as everywhere: they are tested with colour off.

### Why the default column set changed with it

Airy only reads as intended with fewer columns, so the default set lost the
device node and the filesystem type, and gained the mount point in first
position.

The device node is the weaker of the two. `/dev/disk3s1s1` tells a human
nothing they came to find out, and for a collapsed APFS container there is no
single device node to name, so the column is either noise or a half-truth.
The mount point identifies a filesystem to a person; it leads.

The filesystem type matters when it matters -- telling an `smbfs` mount from a
local one -- and not otherwise, which makes it a reasonable thing to drop from
a set that has to fit a terminal. Both are one modifier away with
`-o +source,+type`, and there is a test asserting they still are, so dropping
them from the default did not remove them.

The usage graph now precedes the percentage so the two read as one statement,
which is also why airy labels the pair once, as `CAPACITY` over the bar. That
label only applies when the two are genuinely adjacent in that order; reorder
them with `--columns` and each gets its own name back, because a combined
label over the wrong column is worse than a plain one.

## Column selection

`--columns` takes three forms:

```sh
dfx -o size,use,mount     # an explicit set, replacing the defaults
dfx -o +flags             # the defaults plus a column
dfx -o -mount,-size       # the defaults without some columns
dfx -o -mount,+flags      # both at once
```

Mixing a bare name with a modifier is an error. `size,+flags` could reasonably
mean "exactly these two" or "the defaults plus two", and guessing wrong would
silently produce the wrong table.

`--no-bar` and `-i` are sugar over the default set and are applied before a
modifier spec is resolved, so `dfx -i -o -mount` means "the usual columns,
plus inodes, without the mount point". An explicit list replaces everything,
sugar flags included: explicit means explicit.

A configured `columns` list is the base that modifiers resolve against, not a
default that `--columns` overrides. The two are kept apart internally for
exactly this reason: folding the config list into the flag's value made a flag
overwrite it wholesale, so `-o +type` quietly reverted to the shipped defaults
and brought back columns the user had removed. Config column names are also
validated at load, so a typo names itself and the file it came from rather than
surfacing later as a complaint about a flag nobody passed.

Removing a column the set does not contain is not an error, since the name
itself is still validated. That keeps a config shared between machines from
failing on a column one of them does not show.

## No TUI

No interactive browsing: no keys, no navigation, no panes. `gdu` and `ncdu`
already own that and do it better than a side quest would.

### --watch, and why this section used to rule it out

This section said `--watch` was "the same mistake in smaller clothing: `watch
dfx` already exists". That was wrong on both halves, and `-w/--watch` now
ships.

**`watch dfx` does not already exist on macOS.** There is no `watch(1)` in the
base system. The one on this machine is at `/opt/homebrew/bin/watch`, from a
Homebrew package. For a tool whose entire reason to exist is that macOS gets
APFS figures wrong, telling a Mac user to install a GNU utility before they can
see a figure twice is a poor answer.

**And it would not have worked plainly even where it exists.** `watch` runs its
command with stdout on a pipe, so dfx's automatic colour detection correctly
turns colour off, and `watch` strips escapes anyway unless given `-c`. The
incantation that actually works is `watch -c dfx --color always`, which is
three separate things to know.

Built in, it is also simply better. Each pass renders into a buffer and reaches
the terminal in one write, so a half-drawn table is never visible and there is
no flicker from clearing before drawing; the erase happens after the frame, not
before it. Nothing is spent on a banner. Colour is resolved once against the
real terminal before the loop starts, because each frame is rendered into a
buffer and a buffer is not a terminal -- deciding per frame would silently
drop colour for the whole session.

The principle this section is really about survives intact: **watch mode takes
no input.** It draws and sleeps. There is no key handling, nothing to navigate
and no state, so it is not the first step toward a TUI; adding one would still
be the mistake this section warns about.

The guard rails:

- It requires a terminal. Without the alternate screen every pass would
  append, so a few minutes of watching a redirected dfx would produce a file
  of near-identical tables.
- `--json` and `-P` are refused. Both are formats for programs, and neither
  gains anything from being redrawn over itself.
- `--interval` has a 100ms floor. Every pass stats every mount and a network
  mount can block, so a shorter interval would queue calls faster than they
  return, to produce figures nobody can read at that rate.
- `--interval` without `--watch` is an error, not a no-op, so nobody is left
  believing they changed something. The config file's `interval` is exempt:
  a default that only applies when a flag is passed is the point of a default,
  and erroring on every run because the file mentions it would be absurd.
- An error ends the loop. A path that has stopped resolving is worth being
  told about, and a message that reappears under a redrawn table every two
  seconds is not a way of telling anyone.
- The alternate screen and the cursor are restored unconditionally on the way
  out, interrupt included. Leaving a terminal with a hidden cursor is the kind
  of mess that outlives the process and needs `reset`.

`interval` is settable under `[defaults]`, as a Go duration string -- `"2s"`,
`"500ms"` -- because TOML has no duration type. It is validated when the file
is read, like every other default, so a typo is reported then rather than the
first time someone reaches for `--watch`. The default and the floor are defined
in the config package, which is the one that validates them, and the flag reads
them from there; a bound with a copy of itself in another package is a bound
that will eventually disagree with itself.

An interrupt exits 0: ending the view is what the user asked for, not a
failure. Worth revisiting alongside the exit-code work, where a shell may want
to tell an interrupted run from a finished one.

## Configuration

`$DFX_CONFIG`, else `$XDG_CONFIG_HOME/dfx/config.toml`, else
`~/.config/dfx/config.toml`. XDG is honoured on macOS too: anyone keeping
dotfiles across macOS and Linux wants one path, and `~/.config` is what they
have.

`dfx config path` prints where it looks, `dfx config show` prints what it
loaded, and `dfx config init` writes a commented starter file. These are the
only subcommands, and they are the `dfx config` verb this document anticipated.

### Precedence

Flags > config file > built-in defaults.

Implemented by asking pflag which flags were actually `Changed`, not by
comparing against zero values. That distinction is load-bearing: `--inodes=false`
against `inodes = true` in config has a value identical to the flag's own
default, so nothing but `Changed` can tell it was set. Every config field is a
pointer or a slice for the same reason — `collapse = false` has to be
distinguishable from a config that says nothing about collapsing.

### `-P` ignores the config file entirely

`-P` exists so other programs can parse dfx. A `-P` whose column set, units,
row set or total row depended on the invoking user's config file would not be
an escape hatch at all. It already ignores `--columns` and never collapses
containers; this is the same promise extended to configuration.

`--json` does honour config, because its promise is a stable *schema* while the
row set is the user's query. `--no-config` is the documented opt-out for
scripts that want neither.

One consequence worth stating: a config default for `collapse` applies only
where the built-in default would, which is human output. Without that guard,
`collapse = true` in config would make `--json` collapse and contradict the
rule that only an explicit `--collapse` does.

### Unknown keys warn; bad values fail

An unknown key produces a warning on stderr and dfx runs anyway, so a config
written for a newer dfx does not brick an older binary. A typo still gets
reported rather than silently doing nothing.

A *malformed* file, or a key with an invalid value — a bad enum, an
unparseable colour, a threshold outside 0 to 1, `local` and `remote` both true
— is fatal. Silently ignoring a broken config is worse than refusing to start.

The starter file written by `dfx config init` has every setting commented out,
so it changes nothing just by existing. A test uncomments it and asserts it
parses with no unknown keys, which is what catches a config key being renamed
in code but not in the starter file.

## Resolved open questions

1. ~~CLI library~~ — Cobra.
2. ~~`--all` semantics~~ — default filters off, explicit filters still applied;
   also splits APFS containers.
3. ~~Theme format~~ — both; named palettes in-tree, arbitrary color in config,
   16-color ANSI as the default. Roles are `header`, `dim`, `track` and
   `low`/`mid`/`high`.
4. ~~TUI~~ — no, and no `--watch` either.
5. ~~License~~ — MIT.
