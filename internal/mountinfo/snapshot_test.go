package mountinfo

import "testing"

func TestIsZFSSnapshot(t *testing.T) {
	tests := []struct {
		name             string
		source, mountPnt string
		want             bool
	}{
		{
			name:   "dataset is not a snapshot",
			source: "tank/home", mountPnt: "/tank/home", want: false,
		},
		{
			name:   "dataset@snap is a snapshot wherever it is mounted",
			source: "tank/home@daily-2026-12-01", mountPnt: "/mnt/restore", want: true,
		},
		{
			name:   "automounted snapshot recognised by path",
			source: "tank/home", mountPnt: "/tank/home/.zfs/snapshot/daily-2026-12-01", want: true,
		},
		{
			name:   "the .zfs directory itself is not a snapshot",
			source: "tank/home", mountPnt: "/tank/home/.zfs", want: false,
		},
		{
			name:   "a directory merely named snapshot is not one",
			source: "tank/home", mountPnt: "/tank/home/snapshot/x", want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isZFSSnapshot(tt.source, tt.mountPnt); got != tt.want {
				t.Errorf("isZFSSnapshot(%q, %q) = %v, want %v",
					tt.source, tt.mountPnt, got, tt.want)
			}
		})
	}
}

// linuxFixture covers the shapes that matter on Linux: real filesystems, the
// pseudo filesystems that make `df` unreadable, a squashfs snap mount, a bind
// mount duplicating a filesystem already listed, an NFS export, and ZFS
// datasets with snapshots.
func linuxFixture() []Mount {
	return []Mount{
		{
			Source: "/dev/nvme0n1p2", MountPoint: "/", FSType: "ext4",
			Total: 500 << 30, Free: 200 << 30, Used: 300 << 30,
			Local: true, Root: true,
		},
		{
			Source: "/dev/nvme0n1p1", MountPoint: "/boot/efi", FSType: "vfat",
			Total: 512 << 20, Free: 400 << 20, Used: 112 << 20, Local: true,
		},
		{Source: "proc", MountPoint: "/proc", FSType: "proc", Local: true, Pseudo: true},
		{Source: "sysfs", MountPoint: "/sys", FSType: "sysfs", Local: true, Pseudo: true},
		{Source: "udev", MountPoint: "/dev", FSType: "devtmpfs", Local: true, Pseudo: true},
		{
			Source: "cgroup2", MountPoint: "/sys/fs/cgroup", FSType: "cgroup2",
			Local: true, Pseudo: true,
		},
		{
			// tmpfs has backing storage of a sort and a real size, so it is
			// not in the pseudo list; it stays visible, as in df.
			Source: "tmpfs", MountPoint: "/run", FSType: "tmpfs",
			Total: 8 << 30, Free: 7 << 30, Used: 1 << 30, Local: true,
		},
		{
			Source: "/var/lib/snapd/snaps/core22.snap", MountPoint: "/snap/core22/1122",
			FSType: "squashfs", Total: 80 << 20, Free: 0, Used: 80 << 20,
			Local: true, ReadOnly: true, Pseudo: true,
		},
		{
			Source: "/dev/nvme0n1p2", MountPoint: "/var/lib/docker/overlay2", FSType: "ext4",
			Total: 500 << 30, Free: 200 << 30, Used: 300 << 30,
			Local: true, Bind: true,
		},
		{
			Source: "nas.example.org:/export/media", MountPoint: "/mnt/media", FSType: "nfs4",
			Total: 12 << 40, Free: 4 << 40, Used: 8 << 40, Local: false,
		},
		{
			Source: "tank/home", MountPoint: "/tank/home", FSType: "zfs",
			Total: 2 << 40, Free: 1 << 40, Used: 1 << 40, Local: true,
		},
		{
			Source:     "tank/home@daily-2026-12-01",
			MountPoint: "/tank/home/.zfs/snapshot/daily-2026-12-01", FSType: "zfs",
			Total: 2 << 40, Free: 1 << 40, Used: 1 << 40,
			Local: true, ReadOnly: true, Snapshot: true,
		},
	}
}

func TestFilterLinuxDefaults(t *testing.T) {
	got := mountPoints(Filter(linuxFixture(), Options{GOOS: "linux"}))
	want := []string{"/", "/boot/efi", "/mnt/media", "/run", "/tank/home"}
	if len(got) != len(want) {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("\n got %q\nwant %q", got, want)
		}
	}
}

func TestFilterLinuxHidesNoise(t *testing.T) {
	visible := map[string]bool{}
	for _, m := range Filter(linuxFixture(), Options{GOOS: "linux"}) {
		visible[m.MountPoint] = true
	}
	for _, mp := range []string{
		"/proc", "/sys", "/dev", "/sys/fs/cgroup",
		"/snap/core22/1122",
		"/var/lib/docker/overlay2",
		"/tank/home/.zfs/snapshot/daily-2026-12-01",
	} {
		if visible[mp] {
			t.Errorf("%s should be hidden by default on linux", mp)
		}
	}
}

func TestFilterLinuxNoContainerCollapsing(t *testing.T) {
	// Collapsing is APFS-specific. Asking for it on Linux must be a no-op
	// rather than merging unrelated filesystems.
	got := Filter(linuxFixture(), Options{GOOS: "linux", Collapse: doCollapse()})
	for _, m := range got {
		if len(m.Folded) != 0 {
			t.Errorf("%s folded %q on linux", m.MountPoint, m.Folded)
		}
	}
}

func TestFilterLinuxZFSSnapshots(t *testing.T) {
	got := mountPoints(Filter(linuxFixture(), Options{
		GOOS: "linux", Snapshots: SnapshotsOnly,
	}))
	want := "/tank/home/.zfs/snapshot/daily-2026-12-01"
	if len(got) != 1 || got[0] != want {
		t.Errorf("--only-snapshots on linux: got %q, want [%q]", got, want)
	}
}

func TestIsPseudoType(t *testing.T) {
	for _, ft := range []string{"proc", "sysfs", "devfs", "autofs", "cgroup2", "squashfs", "PROC"} {
		if !IsPseudoType(ft) {
			t.Errorf("IsPseudoType(%q) = false, want true", ft)
		}
	}
	for _, ft := range []string{"apfs", "ext4", "hfs", "zfs", "nfs4", "smbfs", "tmpfs", "vfat", "btrfs"} {
		if IsPseudoType(ft) {
			t.Errorf("IsPseudoType(%q) = true, want false", ft)
		}
	}
}

func TestCapacityUsesUsedPlusFree(t *testing.T) {
	// On APFS, Total is container-wide while Used is per-volume, so
	// Used/Total would be meaningless. Used/(Used+Free) reproduces the figure
	// macOS df prints: 13762363392 / (13762363392 + 40298840064) = 25.5%.
	m := Mount{Total: 494384795648, Free: 40298840064, Used: 13762363392}
	if got := m.Capacity(); got < 0.25 || got > 0.26 {
		t.Errorf("Capacity() = %.4f, want ~0.255 to match macOS df", got)
	}

	// An empty filesystem must not divide by zero.
	if got := (Mount{}).Capacity(); got != 0 {
		t.Errorf("Capacity() on zero Mount = %v, want 0", got)
	}
	if got := (Mount{}).InodeCapacity(); got != 0 {
		t.Errorf("InodeCapacity() on zero Mount = %v, want 0", got)
	}
}

func TestRemoteExcludesPseudo(t *testing.T) {
	// macOS reports MNT_LOCAL clear for the autofs home map. Treating !Local
	// as remote would list it among network filesystems.
	autofs := Mount{FSType: "autofs", Local: false, Pseudo: true}
	if autofs.Remote() {
		t.Error("autofs reported as remote")
	}
	smb := Mount{FSType: "smbfs", Local: false}
	if !smb.Remote() {
		t.Error("smbfs not reported as remote")
	}
}
