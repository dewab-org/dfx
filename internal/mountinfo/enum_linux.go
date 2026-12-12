//go:build linux

package mountinfo

import (
	"bufio"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// mountinfoPath is the kernel's mount table. It is preferred over /etc/mtab
// and /proc/mounts because it distinguishes bind mounts by root field, which
// is how duplicate rows get suppressed.
const mountinfoPath = "/proc/self/mountinfo"

// List enumerates every mounted filesystem the kernel reports, with no
// filtering applied. Use Filter to apply dfx's visibility rules.
func List() ([]Mount, error) {
	f, err := os.Open(mountinfoPath)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", mountinfoPath, err)
	}
	defer f.Close()

	var mounts []Mount
	seenDevice := map[uint64]bool{}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		m, root, ok := ParseMountinfoLine(sc.Text())
		if !ok {
			continue
		}

		// statfs fills in the figures mountinfo does not carry. A mount that
		// cannot be stat'd (permission, dead NFS server) is skipped rather
		// than reported with zeroes.
		var st unix.Statfs_t
		if err := unix.Statfs(m.MountPoint, &st); err != nil {
			continue
		}
		bsize := uint64(st.Bsize)
		m.Total = st.Blocks * bsize
		m.Free = st.Bavail * bsize
		m.Used = (st.Blocks - st.Bfree) * bsize
		m.InodesTotal = st.Files
		m.InodesFree = st.Ffree
		if st.Files > 0 {
			m.InodesUsed = st.Files - st.Ffree
		}

		// A bind mount has a root field other than "/" and shares its device
		// with the filesystem it was bound from. Dropping the repeats keeps
		// container and chroot-heavy hosts readable.
		if root != "/" && seenDevice[devKey(&st)] {
			m.Bind = true
		}
		seenDevice[devKey(&st)] = true

		mounts = append(mounts, m)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", mountinfoPath, err)
	}
	return mounts, nil
}

func devKey(st *unix.Statfs_t) uint64 {
	// Fsid is a pair of int32 on Linux; pack both halves so distinct
	// filesystems do not collide.
	return uint64(uint32(st.Fsid.Val[0]))<<32 | uint64(uint32(st.Fsid.Val[1]))
}
