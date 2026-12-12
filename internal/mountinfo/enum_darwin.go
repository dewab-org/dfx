//go:build darwin

package mountinfo

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// List enumerates every mounted filesystem the kernel reports, with no
// filtering applied. Use Filter to apply dfx's visibility rules.
//
// MNT_NOWAIT is used so an unresponsive network mount cannot hang the whole
// listing; the figures for such a mount may be slightly stale.
func List() ([]Mount, error) {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("getfsstat: %w", err)
	}

	// Mounts can appear between the sizing call and the filling call, so ask
	// for headroom and trust the second count.
	bufs := make([]unix.Statfs_t, n+8)
	n, err = unix.Getfsstat(bufs, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("getfsstat: %w", err)
	}

	mounts := make([]Mount, 0, n)
	for i := range bufs[:n] {
		mounts = append(mounts, fromStatfs(&bufs[i]))
	}
	return mounts, nil
}

func fromStatfs(s *unix.Statfs_t) Mount {
	source := unix.ByteSliceToString(s.Mntfromname[:])
	mountPoint := unix.ByteSliceToString(s.Mntonname[:])
	fsType := unix.ByteSliceToString(s.Fstypename[:])
	bsize := uint64(s.Bsize)

	m := Mount{
		Source:     source,
		MountPoint: mountPoint,
		FSType:     fsType,

		Total: s.Blocks * bsize,
		Free:  s.Bavail * bsize,
		// statfs' notion of used is container-wide on APFS. Corrected below
		// for volumes that can answer getattrlist.
		Used: (s.Blocks - s.Bfree) * bsize,

		InodesTotal: s.Files,
		InodesFree:  s.Ffree,
		InodesUsed:  s.Files - s.Ffree,

		Local:    s.Flags&unix.MNT_LOCAL != 0,
		ReadOnly: s.Flags&unix.MNT_RDONLY != 0,
		Root:     s.Flags&unix.MNT_ROOTFS != 0,
		Hidden:   s.Flags&unix.MNT_DONTBROWSE != 0,
		Pseudo:   IsPseudoType(fsType),

		// MNT_SNAPSHOT is set on the booted system volume too, because macOS
		// boots from a sealed APFS snapshot. Excluding MNT_ROOTFS keeps the
		// root filesystem visible while still catching Time Machine and
		// manually mounted snapshots. Testing MNT_SNAPSHOT alone would hide /.
		Snapshot: s.Flags&unix.MNT_SNAPSHOT != 0 && s.Flags&unix.MNT_ROOTFS == 0,
	}

	// Container identity is derived syntactically from the device node, so it
	// is only meaningful for APFS. An HFS partition on /dev/disk8s2 would
	// otherwise be relabelled as container "disk8" and have its device
	// rewritten to /dev/disk8, which is simply wrong.
	if fsType == "apfs" {
		m.Container = apfsContainer(source)
	}

	// A volume with no backing device reports no meaningful inode count.
	if s.Files == 0 {
		m.InodesUsed = 0
	}

	// Per-volume usage, the figure duf and dysk get wrong. A failure here is
	// not fatal: the statfs value stays, which is what those tools would have
	// shown anyway.
	if size, avail, used, err := volSpace(mountPoint); err == nil && size > 0 {
		m.Total = size
		m.Free = avail
		m.Used = used
	}

	return m
}
