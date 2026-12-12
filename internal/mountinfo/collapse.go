package mountinfo

import "sort"

// collapseContainers merges the volumes of one APFS container into a single
// row.
//
// Rationale: on macOS the honest single row for the boot disk is the
// container, not any volume in it. With per-volume usage the root volume
// reports around 13 GiB, which is not the answer to "how full is my Mac"; the
// container's 423 GiB is. Listing one row per volume with identical
// container-wide totals, which duf and dysk do, is the worst of both.
//
// The merged row's figures come from statfs rather than getattrlist: size and
// available are already container-wide, and used is recomputed as
// size - free. That is the same container-wide number that is wrong on a
// single volume and right here.
func collapseContainers(mounts []Mount) []Mount {
	// Preserve input order for anything not in a container.
	type group struct {
		members []Mount
		first   int
	}
	groups := map[string]*group{}
	var order []string

	out := make([]Mount, 0, len(mounts))
	for i, m := range mounts {
		if m.Container == "" {
			out = append(out, m)
			continue
		}
		g, ok := groups[m.Container]
		if !ok {
			g = &group{first: i}
			groups[m.Container] = g
			order = append(order, m.Container)
		}
		g.members = append(g.members, m)
	}

	for _, id := range order {
		out = append(out, mergeContainer(id, groups[id].members))
	}
	return out
}

// mergeContainer builds the single row representing one APFS container.
//
// The row's device is always the container (/dev/disk3), never one volume's
// slice (/dev/disk3s1s1), because the figures reported are container-wide.
// Attributing container-wide numbers to a single slice is precisely the
// mislabelling dfx exists to fix.
func mergeContainer(id string, members []Mount) Mount {
	primary := pickPrimary(members)

	merged := primary
	merged.Container = id
	merged.Used = containerUsed(primary)

	// Folded is only set when rows were actually merged, so that a
	// single-volume container does not claim to have folded anything.
	if len(members) > 1 {
		folded := make([]string, 0, len(members))
		for _, m := range members {
			folded = append(folded, m.MountPoint)
		}
		sort.Strings(folded)
		merged.Folded = folded
	}

	// Inodes are per-volume and do not aggregate meaningfully across a
	// container. This applies even when only one volume is visible: the row
	// is labelled with the container device and carries container-wide usage,
	// so reporting one volume's inode counts next to those figures would be
	// mixing two different things. --no-collapse gives per-volume inodes.
	merged.InodesTotal = 0
	merged.InodesFree = 0
	merged.InodesUsed = 0

	// The merged row is read-only only if every volume in it is; the root
	// volume being sealed does not make the container read-only.
	merged.ReadOnly = true
	for _, m := range members {
		if !m.ReadOnly {
			merged.ReadOnly = false
			break
		}
	}

	// The container is the device, not any one volume's slice.
	merged.Source = "/dev/" + id

	return merged
}

// containerUsed derives container-wide usage from the container-wide size and
// available figures that statfs reports, which is what macOS df shows for the
// container and what GNU df shows for every volume.
func containerUsed(m Mount) uint64 {
	if m.Total < m.Free {
		return 0
	}
	return m.Total - m.Free
}

// pickPrimary chooses the volume that names the collapsed row: the root
// filesystem if the container holds it, otherwise the shortest mount path,
// which is the outermost volume.
func pickPrimary(members []Mount) Mount {
	best := members[0]
	for _, m := range members[1:] {
		if m.Root && !best.Root {
			best = m
			continue
		}
		if best.Root {
			continue
		}
		if len(m.MountPoint) < len(best.MountPoint) {
			best = m
		}
	}
	return best
}
