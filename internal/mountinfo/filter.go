package mountinfo

import (
	"path/filepath"
	"sort"
	"strings"
)

// SnapshotMode controls whether mounted filesystem snapshots are listed.
type SnapshotMode int

const (
	// SnapshotsHide omits snapshots. The default: a machine with Time Machine
	// local snapshots or periodic ZFS snapshots can mount dozens, and none of
	// them answer "how much room is left".
	SnapshotsHide SnapshotMode = iota
	// SnapshotsShow lists snapshots alongside ordinary filesystems.
	SnapshotsShow
	// SnapshotsOnly lists nothing but snapshots.
	SnapshotsOnly
)

// Options selects which mounts to show. The zero value is dfx's default
// behaviour: real filesystems, no snapshots, APFS containers collapsed.
type Options struct {
	// GOOS names the platform whose rules apply. Empty means runtime.GOOS.
	// It is a field rather than a build-time constant so the rules can be
	// tested for both platforms from either one.
	GOOS string

	// All disables default visibility rules: pseudo filesystems, kernel-hidden
	// mounts, bind-mount duplicates and snapshots are all listed, and APFS
	// containers are split back into their volumes.
	//
	// All does NOT disable explicitly requested filters. `dfx --all --type
	// apfs` still filters by type. dysk chose the opposite reading and had to
	// document that -a is needed even when filtering; GNU df agrees with dfx
	// here, since `df -a -t ext4` still filters.
	All bool

	// Snapshots overrides snapshot visibility independently of All.
	Snapshots SnapshotMode

	// LocalOnly lists only local filesystems; RemoteOnly only network ones.
	// Setting both yields nothing, which is the honest answer.
	LocalOnly  bool
	RemoteOnly bool

	// Types restricts output by filesystem type. A bare name includes that
	// type; a name prefixed with "no" excludes it, as in "noapfs". Mixing
	// include and exclude terms applies the excludes to the included set.
	Types []string

	// Paths names filesystems requested explicitly on the command line. A
	// mount containing one of these paths is always shown, whatever the other
	// rules say, because the user asked for it by name.
	Paths []string

	// Collapse merges the volumes of one APFS container into a single row.
	// Nil means the default, which is to collapse unless All is set. A
	// non-nil value overrides that.
	Collapse *bool
}

// Filter applies the visibility rules to an enumerated mount list and returns
// the rows to display, sorted by mount point.
//
// It is pure: no syscalls, no reference to the running system. That is what
// makes the rules testable, and the rules are the reason dfx exists.
func Filter(mounts []Mount, opts Options) []Mount {
	goos := opts.GOOS
	if goos == "" {
		goos = runtimeGOOS
	}

	explicit := explicitTargets(mounts, opts.Paths)

	kept := make([]Mount, 0, len(mounts))
	for _, m := range mounts {
		if explicit[m.MountPoint] {
			kept = append(kept, m)
			continue
		}
		if !visible(m, opts, goos) {
			continue
		}
		kept = append(kept, m)
	}

	if shouldCollapse(opts) && goos == "darwin" {
		kept = collapseContainers(kept)
	}

	sort.SliceStable(kept, func(i, j int) bool {
		return kept[i].MountPoint < kept[j].MountPoint
	})
	return kept
}

func shouldCollapse(opts Options) bool {
	if opts.Collapse != nil {
		return *opts.Collapse
	}
	return !opts.All
}

// visible decides one mount, ignoring explicit path requests.
func visible(m Mount, opts Options, goos string) bool {
	// Snapshot visibility is independent of All so that --only-snapshots is
	// meaningful without also unhiding every pseudo filesystem.
	requested := false
	switch opts.Snapshots {
	case SnapshotsOnly:
		if !m.Snapshot {
			return false
		}
		requested = true
	case SnapshotsHide:
		if m.Snapshot && !opts.All {
			return false
		}
	case SnapshotsShow:
		requested = m.Snapshot
	}

	// A snapshot the user asked to see must not then be discarded as noise.
	// On macOS every snapshot mount also carries MNT_DONTBROWSE, so applying
	// the normality rule to it would make --snapshots and --only-snapshots
	// silently return nothing — the same class of bug as duf's ignored
	// -hide-mp.
	if !opts.All && !requested {
		if !isReal(m, goos) {
			return false
		}
	}

	if opts.LocalOnly && !m.Local {
		return false
	}
	if opts.RemoteOnly && !m.Remote() {
		return false
	}
	if !matchesTypes(m.FSType, opts.Types) {
		return false
	}
	return true
}

// isReal reports whether a mount is a filesystem someone would want to see
// free space for.
//
// On darwin the kernel already answers this: MNT_DONTBROWSE marks exactly the
// mounts that are not for browsing. Measured on a real machine, getfsstat
// returns 17 mounts and !MNT_DONTBROWSE yields exactly the 7 wanted rows,
// hiding /dev, all seven /System/Volumes/* APFS volumes, the autofs home map,
// /Volumes/Recovery and the Time Machine snapshot mount, with no path
// matching, no /Volumes/Recovery special case and no .timemachine glob. dysk's
// path-prefix rules reimplement a flag the kernel sets.
//
// Linux has no equivalent, so the rule there is type- and source-based.
func isReal(m Mount, goos string) bool {
	if m.Pseudo {
		return false
	}
	if m.Bind {
		return false
	}

	if goos == "darwin" {
		// The root filesystem is never hidden even though it is a sealed APFS
		// snapshot, because it is the filesystem the user is standing on.
		if m.Root {
			return true
		}
		return !m.Hidden
	}

	// Linux: a filesystem with no backing device and no size is noise
	// regardless of type, which catches overlay and fuse mounts that are not
	// in the pseudo-type list.
	if m.Total == 0 {
		return false
	}
	if strings.HasPrefix(m.MountPoint, "/snap/") {
		return false
	}
	return true
}

// matchesTypes applies --type terms. An empty list matches everything.
//
// Include terms and "no"-prefixed exclude terms can be mixed: includes
// establish the set, then excludes remove from it. With only excludes, the
// starting set is everything.
func matchesTypes(fsType string, types []string) bool {
	if len(types) == 0 {
		return true
	}
	fsType = strings.ToLower(fsType)

	var (
		includes   []string
		excludes   []string
		hasInclude bool
	)
	for _, t := range types {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(t, "no"); ok && rest != "" {
			excludes = append(excludes, rest)
			continue
		}
		includes = append(includes, t)
		hasInclude = true
	}

	in := !hasInclude
	for _, t := range includes {
		if t == fsType {
			in = true
			break
		}
	}
	if !in {
		return false
	}
	for _, t := range excludes {
		if t == fsType {
			return false
		}
	}
	return true
}

// explicitTargets resolves command-line paths to the mount points that serve
// them, by longest-prefix match. A mount named this way is shown even when the
// visibility rules would hide it, which is how `dfx /System/Volumes/Data`
// works.
func explicitTargets(mounts []Mount, paths []string) map[string]bool {
	if len(paths) == 0 {
		return nil
	}
	targets := make(map[string]bool, len(paths))
	for _, p := range paths {
		abs := p
		if !filepath.IsAbs(abs) {
			if a, err := filepath.Abs(abs); err == nil {
				abs = a
			}
		}
		abs = filepath.Clean(abs)

		best := ""
		for _, m := range mounts {
			if !underMount(abs, m.MountPoint) {
				continue
			}
			if len(m.MountPoint) > len(best) {
				best = m.MountPoint
			}
		}
		if best != "" {
			targets[best] = true
		}
	}
	return targets
}

// underMount reports whether path lies within mountPoint, matching whole path
// components so that /Volumes/data is not treated as being under
// /Volumes/dat.
func underMount(path, mountPoint string) bool {
	if mountPoint == "/" {
		return true
	}
	if path == mountPoint {
		return true
	}
	return strings.HasPrefix(path, mountPoint+"/")
}
