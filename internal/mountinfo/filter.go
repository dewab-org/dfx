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

	// Paths names filesystems requested explicitly on the command line, as
	// df(1) operands. When set, ONLY the mounts containing these paths are
	// listed, one row per filesystem however many paths share it, and each is
	// shown whatever the visibility rules say, because the user asked for it
	// by name. Resolve command-line arguments with ResolvePath first.
	Paths []string

	// Expr is an optional filter predicate, ANDed with everything else. It is
	// an interface rather than a concrete type because the parser lives in
	// internal/filterexpr, which imports this package; the reverse would be
	// circular.
	Expr Matcher

	// Compare orders the displayed rows. Ties (and nil) use mount point.
	Compare func(a, b Mount) int

	// Collapse merges the volumes of one APFS container into a single row.
	// Nil means the default, which is to collapse unless All is set. A
	// non-nil value overrides that.
	Collapse *bool
}

// Filter applies the visibility rules to an enumerated mount list and returns
// the rows to display, sorted by mount point unless Compare is set.
//
// It is pure: no syscalls, no reference to the running system. That is what
// makes the rules testable, and the rules are the reason dfx exists.
func Filter(mounts []Mount, opts Options) []Mount {
	goos := opts.GOOS
	if goos == "" {
		goos = runtimeGOOS
	}

	collapse := shouldCollapse(opts) && goos == "darwin"
	explicit := len(opts.Paths) > 0

	var kept []Mount
	if explicit {
		kept = selectExplicit(mounts, opts, goos, collapse)
	} else {
		kept = make([]Mount, 0, len(mounts))
		for _, m := range mounts {
			if visible(m, opts, goos) {
				kept = append(kept, m)
			}
		}
	}

	if collapse {
		kept = collapseContainers(kept)
	}

	// The predicate is applied AFTER collapsing, so that every row shown
	// satisfies it.
	//
	// Applied before, a container row surfaced whenever any one of its
	// volumes matched and then displayed the container's own aggregate:
	// `-f 'use < 10%'` reported / at 74% full, because the boot volume alone
	// is 10% and collapsing then replaced it with the container total. A
	// filter whose output does not satisfy the filter is worse than no
	// filter.
	//
	// The suppression-lift rule still runs before collapsing, in visible():
	// it decides which filesystems exist, which is a separate question from
	// which rows match.
	//
	// Explicit path operands are exempt, keeping the rule that naming a
	// filesystem outranks describing one.
	if opts.Expr != nil && !explicit {
		matched := kept[:0]
		for _, m := range kept {
			if opts.Expr.Match(m) {
				matched = append(matched, m)
			}
		}
		kept = matched
	}

	sort.SliceStable(kept, func(i, j int) bool {
		if opts.Compare != nil {
			if order := opts.Compare(kept[i], kept[j]); order != 0 {
				return order < 0
			}
		}
		return kept[i].MountPoint < kept[j].MountPoint
	})
	return kept
}

// selectExplicit keeps only the mounts named by opts.Paths.
//
// This used to add the named mounts to the default listing instead of
// replacing it, so `dfx .` printed every filesystem: path operands were
// accepted and then had no visible effect.
//
// When containers are collapsed, naming an APFS volume selects its container,
// and the container is drawn from the same volumes the default listing uses,
// so `dfx ~` prints exactly the / row that `dfx` does. Otherwise the hidden
// Data volume the path actually lives on would be folded in and the row would
// differ (or, on its own, be labelled /System/Volumes/Data). Only a container
// with no visible volume at all falls back to the volumes named. --no-collapse
// shows the volume itself, as df does.
func selectExplicit(mounts []Mount, opts Options, goos string, collapse bool) []Mount {
	explicit := explicitTargets(mounts, opts.Paths)

	containers := map[string]bool{}
	hasVisible := map[string]bool{}
	if collapse {
		for _, m := range mounts {
			if explicit[m.MountPoint] && m.Container != "" {
				containers[m.Container] = true
			}
		}
		for _, m := range mounts {
			if containers[m.Container] && visible(m, opts, goos) {
				hasVisible[m.Container] = true
			}
		}
	}

	kept := make([]Mount, 0, len(explicit))
	for _, m := range mounts {
		switch {
		case containers[m.Container] && hasVisible[m.Container]:
			if visible(m, opts, goos) {
				kept = append(kept, m)
			}
		case explicit[m.MountPoint]:
			kept = append(kept, m)
		}
	}
	return kept
}

func shouldCollapse(opts Options) bool {
	if opts.Collapse != nil {
		return *opts.Collapse
	}
	return !opts.All
}

// visible decides one mount, ignoring explicit path requests.
// Matcher is a filter predicate over a mount. internal/filterexpr implements
// it; Fields reports the field names the predicate mentions, which is what
// drives the suppression-lift rule in visible.
type Matcher interface {
	Match(Mount) bool
	Fields() []string
}

func visible(m Mount, opts Options, goos string) bool {
	lifted := liftedFields(opts)

	// --only-snapshots is a predicate rather than a visibility override, so it
	// is applied on its own. Its matching suppression lift comes from
	// liftedFields, which is what makes the request actually produce rows.
	if opts.Snapshots == SnapshotsOnly && !m.Snapshot {
		return false
	}

	// Default visibility. A mount that one or more rules would hide is shown
	// if the user lifted ANY of them, not all of them.
	//
	// Any rather than all, because the rules correlate: on macOS every
	// snapshot mount also carries MNT_DONTBROWSE, so requiring every
	// applicable lift would make `--snapshots` and `-f snapshot` return
	// nothing unless the user also named `hidden`. That is exactly the bug
	// that makes duf's -hide-mp useless. Naming a property that is itself a
	// reason the mount is hidden is a request to see it; the other reasons
	// are incidental correlates of the same mount.
	if !opts.All {
		if sups := suppressingFields(m, goos); len(sups) > 0 && !anyLifted(sups, lifted) {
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

// liftedFields is the set of field names whose default suppression the user
// has asked to lift, from the filter expression and from the snapshot flags.
//
// --snapshots and --only-snapshots are modelled as a lift of the "snapshot"
// field rather than as a separate mechanism, because that is exactly what they
// are: neither adds a predicate to the normal rules, they remove one.
func liftedFields(opts Options) map[string]bool {
	lifted := make(map[string]bool, 4)
	if opts.Snapshots == SnapshotsShow || opts.Snapshots == SnapshotsOnly {
		lifted["snapshot"] = true
	}
	if opts.Expr != nil {
		for _, f := range opts.Expr.Fields() {
			lifted[f] = true
		}
	}
	return lifted
}

func anyLifted(fields []string, lifted map[string]bool) bool {
	for _, f := range fields {
		if lifted[f] {
			return true
		}
	}
	return false
}

// suppressingFields names the default-visibility rules that would hide m, by
// the filter field that lifts each one. An empty result means m is an ordinary
// filesystem that is shown by default.
//
// The returned names are field names on purpose: the lift rule is "naming a
// field lifts its suppression", so the two must be spelled the same or they
// will drift apart.
func suppressingFields(m Mount, goos string) []string {
	var sups []string

	if m.Snapshot {
		sups = append(sups, "snapshot")
	}
	if m.Pseudo {
		sups = append(sups, "pseudo")
	}
	if m.Bind {
		sups = append(sups, "bind")
	}

	if goos == "darwin" {
		// The root filesystem is never hidden even though it is a sealed APFS
		// snapshot, because it is the filesystem the user is standing on.
		if m.Root {
			return nil
		}
		if m.Hidden {
			sups = append(sups, "hidden")
		}
		return sups
	}

	// Linux: a filesystem with no backing device and no size is noise
	// regardless of type, which catches overlay and fuse mounts that are not
	// in the pseudo-type list. "size" lifts it, which is harmless for the
	// usual `size > N` since those mounts report zero and fail the comparison
	// anyway.
	if m.Total == 0 {
		sups = append(sups, "size")
	}
	if strings.HasPrefix(m.MountPoint, "/snap/") {
		sups = append(sups, "mount")
	}
	return sups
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
// them, by longest-prefix match. Several paths on one filesystem name it once. A mount named this way is shown even when the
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
