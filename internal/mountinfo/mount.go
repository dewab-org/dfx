// Package mountinfo enumerates mounted filesystems and applies dfx's
// default-visibility rules.
//
// Enumeration is platform-specific; everything that decides what to *show* is
// pure and lives in filter.go and collapse.go so it can be tested without
// touching the running system. That split is deliberate: the visibility rules
// are the whole point of dfx and the part duf got wrong.
package mountinfo

import (
	"path/filepath"
	"strings"
)

// Mount is one mounted filesystem. Byte counts are bytes, not blocks.
type Mount struct {
	// Source is the backing device or remote share: a device node such as
	// /dev/disk3s5 on macOS, a //user@host/share URL for SMB, a ZFS dataset
	// name, or a pseudo-filesystem name such as "devfs".
	Source string
	// MountPoint is the directory the filesystem is mounted on.
	MountPoint string
	// FSType is the filesystem type as the kernel reports it ("apfs", "ext4").
	FSType string

	// Total is the filesystem's size. Free is the space available to an
	// unprivileged user. Used is space in use.
	//
	// On APFS these three do not sum, and that is correct rather than a bug:
	// Total and Free are container-wide while Used is per-volume. See
	// DESIGN.md.
	Total uint64
	Free  uint64
	Used  uint64

	InodesTotal uint64
	InodesFree  uint64
	InodesUsed  uint64

	// Local is false for network filesystems (SMB, NFS, AFP).
	Local bool
	// ReadOnly reports a read-only mount.
	ReadOnly bool
	// Root marks the root filesystem (MNT_ROOTFS on darwin, "/" on Linux).
	Root bool
	// Hidden is set when the kernel itself marks the mount as not for
	// browsing: MNT_DONTBROWSE on macOS. Always false on Linux, which has no
	// equivalent.
	Hidden bool
	// Snapshot marks a mounted filesystem snapshot: an APFS snapshot on macOS
	// or a ZFS snapshot. The booted macOS system volume is a sealed APFS
	// snapshot and is deliberately NOT marked, because it is the root
	// filesystem rather than a snapshot someone mounted to look at.
	Snapshot bool
	// Pseudo marks a filesystem with no backing storage (procfs, sysfs,
	// devfs, cgroups, autofs).
	Pseudo bool
	// Bind marks a Linux bind mount that duplicates a filesystem already
	// listed. Always false on darwin.
	Bind bool

	// Container is the APFS container the volume belongs to, as a bare disk
	// name such as "disk3". Empty when the mount is not in a container.
	Container string
	// Folded lists the mount points merged into this row by container
	// collapsing, including this row's own. Empty when nothing was merged.
	Folded []string
}

// Capacity returns the fraction of the filesystem in use, in [0,1].
//
// It is computed as Used/(Used+Free) rather than Used/Total so that an APFS
// volume, whose Used is per-volume while Total is container-wide, reports the
// same figure macOS df does.
func (m Mount) Capacity() float64 {
	denom := m.Used + m.Free
	if denom == 0 {
		return 0
	}
	return float64(m.Used) / float64(denom)
}

// InodeCapacity returns the fraction of inodes in use, in [0,1]. Filesystems
// that do not report inodes return 0; use HasInodes to tell that apart from an
// empty filesystem.
func (m Mount) InodeCapacity() float64 {
	if m.InodesTotal == 0 {
		return 0
	}
	return float64(m.InodesUsed) / float64(m.InodesTotal)
}

// HasInodes reports whether the filesystem accounts for inodes at all. APFS
// and network filesystems frequently do not.
func (m Mount) HasInodes() bool { return m.InodesTotal > 0 }

// Remote reports whether the filesystem is served over a network.
//
// This is not simply !Local. A pseudo filesystem such as autofs has no
// locality at all — macOS reports MNT_LOCAL clear for the auto_home map — and
// calling it remote would put it in the output of a request for network
// filesystems, where it plainly does not belong.
func (m Mount) Remote() bool { return !m.Local && !m.Pseudo }

// pseudoTypes are filesystem types with no backing storage. Hidden unless
// --all. Kept as a set rather than a prefix match so that adding a type is a
// deliberate act.
var pseudoTypes = map[string]bool{
	"autofs":      true,
	"bpf":         true,
	"binfmt_misc": true,
	"cgroup":      true,
	"cgroup2":     true,
	"configfs":    true,
	"debugfs":     true,
	"devfs":       true,
	"devpts":      true,
	"devtmpfs":    true,
	"efivarfs":    true,
	"fdescfs":     true,
	"fusectl":     true,
	"hugetlbfs":   true,
	"mqueue":      true,
	"nsfs":        true,
	"proc":        true,
	"procfs":      true,
	"pstore":      true,
	"ramfs":       true,
	"securityfs":  true,
	"selinuxfs":   true,
	"squashfs":    true,
	"sysfs":       true,
	"tracefs":     true,
}

// IsPseudoType reports whether a filesystem type has no backing storage.
func IsPseudoType(fsType string) bool { return pseudoTypes[strings.ToLower(fsType)] }

// apfsContainer extracts the APFS container from a device node: both
// /dev/disk3s5 (a volume) and /dev/disk3s1s1 (a snapshot of a volume) belong
// to container "disk3". It returns "" for anything that is not a
// /dev/disk<N>s<N>... node, which includes whole disks such as /dev/disk0 and
// every remote or pseudo source.
//
// This is how dfx avoids shelling out to diskutil to learn container identity.
func apfsContainer(source string) string {
	const prefix = "/dev/disk"
	if !strings.HasPrefix(source, prefix) {
		return ""
	}
	rest := source[len(prefix):]
	// Leading digits are the container's disk number.
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if i == 0 || i == len(rest) {
		// No digits, or a whole disk with no slice suffix: not a volume.
		return ""
	}
	// What follows must be at least one sN slice suffix.
	suffix := rest[i:]
	for len(suffix) > 0 {
		if suffix[0] != 's' {
			return ""
		}
		suffix = suffix[1:]
		j := 0
		for j < len(suffix) && suffix[j] >= '0' && suffix[j] <= '9' {
			j++
		}
		if j == 0 {
			return ""
		}
		suffix = suffix[j:]
	}
	return "disk" + rest[:i]
}

// isZFSSnapshot reports whether a ZFS mount is a snapshot rather than a
// dataset. ZFS names a snapshot dataset@snapname, and the automounted form
// appears under <dataset>/.zfs/snapshot/<name>.
//
// The dataset name is checked rather than just the path because a snapshot can
// be mounted anywhere with `mount -t zfs pool/ds@snap /mnt`.
func isZFSSnapshot(source, mountPoint string) bool {
	if strings.Contains(source, "@") {
		return true
	}
	return strings.Contains(filepath.ToSlash(mountPoint), "/.zfs/snapshot/")
}
