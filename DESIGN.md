# dfx — design

Working notes. Decisions here are provisional; open questions are marked.

## Decisions made

| | |
| --- | --- |
| Language | Go — `duf` and `gdu` are Go, so their per-platform mount enumeration is readable prior art; a static binary drops into the existing `tools/install.py` release matrix |
| Name / binary | `dfx` |
| Repo | `dewab-org/dfx`, public |
| Config | `$XDG_CONFIG_HOME/dfx/config.toml` |

## Hard constraint: aliasable to `df`

`alias df=dfx` must not surprise. Consequences:

- **`-h` is human-readable, never help.** Help is `--help` only. Go's `flag`
  and most CLI libraries bind `-h` to help by default; this must be overridden
  or a library chosen that allows it. *Open: `flag` vs `pflag` vs `urfave/cli`.*
- Accept and honor `df`'s common flags: `-h`, `-k`, `-m`, `-g`, `-i`, `-P`, `-T`.
- `dfx /path` reports the filesystem containing that path, even when it would
  normally be filtered out.
- `-P` emits POSIX-format output: fixed columns, 1024-byte blocks, no color,
  no box drawing. This is the escape hatch for anything that parses output.
- Aliases do not apply in scripts, so `/bin/df` is unaffected there. Do not
  ship a shell *function* named `df`, which would leak into scripts.

## Phasing

- **v0.1** — mount enumeration (darwin + linux), correct macOS "real
  filesystem" defaults, `--all` to disable them, column selection, SI/IEC
  units, plain + ANSI + JSON output. This already beats `duf` on the only thing
  that made it unusable.
- **v0.2** — config file and theming. The actual differentiator: neither `duf`
  nor `dysk` has a config file.
- **v0.3** — filter expression language.
- **Later / maybe never** — disk technology detection. See below.

## macOS "real filesystem" defaults

Hide by default, show with `--all`. Borrowing `dysk`'s normality rule, which is
the best articulation of this:

- the read-only system volume mounted on `/`
- anything under `/System` except `/System/Volumes/Data`
- anything under `/Library/Developer`
- `/Volumes/Recovery`, `/Volumes/.timemachine/*`
- disk images, bind mounts, filesystems with no underlying disk (except remote)

Observed noise on a real machine: 14 local devices, of which 8 are APFS system
volumes or Recovery, plus a duplicate Time Machine snapshot mount.

## Disk technology detection — the weak requirement

This is the most code for the least value and should not be in v0.1. It is
information you look at approximately once per machine, not something you need
every time you check free space. Candidate for cutting entirely.

If it is built, the difficulty is that mount → physical device is not direct:

| | macOS | Linux |
| --- | --- | --- |
| Source | `diskutil info -plist` (`SolidState`, `Protocol`, `MediaType`), or IOKit | `/sys/block/<dev>/queue/rotational`, `device/transport` |
| Indirection | APFS synthesized disks: `/` on `disk3s1s1` → container `disk3` → physical `disk0`; technology lives on the physical | Stacking: mount → dm/LVM → LUKS → md → partition → disk; must walk the holders chain |
| No answer | SMB/NFS mounts have no local technology — needs a `remote` category | same |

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

Flags like `--only-fs`/`--hide-mp` should be sugar that desugars into the same
filter AST, not a second code path — that is where `duf` went wrong.

## Open questions

1. CLI library, driven by the `-h` constraint.
2. Does `--all` mean "no filters at all" or "default filters off, explicit
   filters still applied"? `dysk` chose the former and documents that `-a` is
   needed even when filtering.
3. Theme format: named palettes shipped in-tree (Catppuccin et al.) vs
   arbitrary 256/truecolor in config, or both.
4. Is a TUI ever in scope, or is this strictly one-shot output? Strongly
   prefer the latter — `gdu` and `ncdu` already own interactive browsing.
5. License.
