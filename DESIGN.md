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
  - `-Y` adds the filesystem type *column*. Long form `--type`. GNU `df`
    spells this `-T`, which is the collision; BSD wins here.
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
- **v0.2** — config file and theming. Neither `duf` nor `dysk` has a config
  file at all.
- **v0.3** — filter expression language.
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

Config addresses semantic roles rather than individual cells — header, bar
low/mid/high thresholds, dim, type, error — and each role accepts either a
named palette color or a hex/256-color literal.

## No TUI

Strictly one-shot output. `gdu` and `ncdu` already own interactive browsing and
do it better than a side quest would.

This also rules out `--watch`, which is the same mistake in smaller clothing:
`watch dfx` already exists.

## Resolved open questions

1. ~~CLI library~~ — Cobra.
2. ~~`--all` semantics~~ — default filters off, explicit filters still applied;
   also splits APFS containers.
3. ~~Theme format~~ — both; named palettes in-tree, arbitrary color in config,
   16-color ANSI as the default.
4. ~~TUI~~ — no, and no `--watch` either.
5. ~~License~~ — MIT.
