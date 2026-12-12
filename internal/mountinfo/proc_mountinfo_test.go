package mountinfo

import "testing"

func TestParseMountinfoLine(t *testing.T) {
	tests := []struct {
		name string
		line string

		wantOK         bool
		wantRoot       string
		wantSource     string
		wantMountPoint string
		wantFSType     string
		wantReadOnly   bool
		wantPseudo     bool
		wantLocal      bool
		wantSnapshot   bool
	}{
		{
			name:     "root ext4",
			line:     "25 1 259:2 / / rw,relatime shared:1 - ext4 /dev/nvme0n1p2 rw",
			wantOK:   true,
			wantRoot: "/", wantSource: "/dev/nvme0n1p2", wantMountPoint: "/",
			wantFSType: "ext4", wantLocal: true,
		},
		{
			name:     "several optional fields before the separator",
			line:     "26 25 0:22 / /proc rw,nosuid,nodev,noexec,relatime shared:5 master:2 propagate_from:1 - proc proc rw",
			wantOK:   true,
			wantRoot: "/", wantSource: "proc", wantMountPoint: "/proc",
			wantFSType: "proc", wantPseudo: true, wantLocal: true,
		},
		{
			name:     "no optional fields at all",
			line:     "27 25 0:23 / /sys ro,relatime - sysfs sysfs ro",
			wantOK:   true,
			wantRoot: "/", wantSource: "sysfs", wantMountPoint: "/sys",
			wantFSType: "sysfs", wantReadOnly: true, wantPseudo: true, wantLocal: true,
		},
		{
			name:     "bind mount is reported by its root field",
			line:     "90 25 259:2 /var/lib/docker /mnt/docker rw,relatime shared:1 - ext4 /dev/nvme0n1p2 rw",
			wantOK:   true,
			wantRoot: "/var/lib/docker", wantSource: "/dev/nvme0n1p2",
			wantMountPoint: "/mnt/docker", wantFSType: "ext4", wantLocal: true,
		},
		{
			name:     "nfs is remote",
			line:     "95 25 0:55 / /mnt/media rw,relatime shared:60 - nfs4 nas.example.org:/export/media rw",
			wantOK:   true,
			wantRoot: "/", wantSource: "nas.example.org:/export/media",
			wantMountPoint: "/mnt/media", wantFSType: "nfs4", wantLocal: false,
		},
		{
			name:     "zfs dataset is not a snapshot",
			line:     "99 25 0:60 / /tank/home rw,relatime - zfs tank/home rw",
			wantOK:   true,
			wantRoot: "/", wantSource: "tank/home", wantMountPoint: "/tank/home",
			wantFSType: "zfs", wantLocal: true, wantSnapshot: false,
		},
		{
			name:     "zfs snapshot is detected from the dataset name",
			line:     "100 99 0:61 / /tank/home/.zfs/snapshot/daily ro,relatime - zfs tank/home@daily ro",
			wantOK:   true,
			wantRoot: "/", wantSource: "tank/home@daily",
			wantMountPoint: "/tank/home/.zfs/snapshot/daily", wantFSType: "zfs",
			wantReadOnly: true, wantLocal: true, wantSnapshot: true,
		},
		{
			name:     "octal escapes in the mount point survive field splitting",
			line:     `110 25 8:17 / /mnt/Time\040Machine rw,relatime - ext4 /dev/sdb1 rw`,
			wantOK:   true,
			wantRoot: "/", wantSource: "/dev/sdb1",
			wantMountPoint: "/mnt/Time Machine", wantFSType: "ext4", wantLocal: true,
		},
		{
			name:     "a fuse type with a dot is matched for remoteness",
			line:     "120 25 0:70 / /mnt/remote rw,relatime - fuse.sshfs user@host:/srv rw",
			wantOK:   true,
			wantRoot: "/", wantSource: "user@host:/srv", wantMountPoint: "/mnt/remote",
			wantFSType: "fuse.sshfs", wantLocal: false,
		},
		{
			name:   "too few fields",
			line:   "25 1 259:2 / / rw,relatime",
			wantOK: false,
		},
		{
			name:   "no separator",
			line:   "25 1 259:2 / / rw,relatime shared:1 ext4 /dev/nvme0n1p2 rw extra",
			wantOK: false,
		},
		{
			name:   "separator too early to be real",
			line:   "25 1 - / / rw,relatime shared:1 x ext4 /dev/sda1 rw",
			wantOK: false,
		},
		{
			name:   "blank",
			line:   "",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, root, ok := ParseMountinfoLine(tt.line)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if root != tt.wantRoot {
				t.Errorf("root = %q, want %q", root, tt.wantRoot)
			}
			if m.Source != tt.wantSource {
				t.Errorf("source = %q, want %q", m.Source, tt.wantSource)
			}
			if m.MountPoint != tt.wantMountPoint {
				t.Errorf("mount point = %q, want %q", m.MountPoint, tt.wantMountPoint)
			}
			if m.FSType != tt.wantFSType {
				t.Errorf("fstype = %q, want %q", m.FSType, tt.wantFSType)
			}
			if m.ReadOnly != tt.wantReadOnly {
				t.Errorf("read-only = %v, want %v", m.ReadOnly, tt.wantReadOnly)
			}
			if m.Pseudo != tt.wantPseudo {
				t.Errorf("pseudo = %v, want %v", m.Pseudo, tt.wantPseudo)
			}
			if m.Local != tt.wantLocal {
				t.Errorf("local = %v, want %v", m.Local, tt.wantLocal)
			}
			if m.Snapshot != tt.wantSnapshot {
				t.Errorf("snapshot = %v, want %v", m.Snapshot, tt.wantSnapshot)
			}
			// Linux never sets Hidden; there is no MNT_DONTBROWSE.
			if m.Hidden {
				t.Error("Hidden set on a Linux mount")
			}
		})
	}
}

func TestUnescapeOctal(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"/mnt/plain", "/mnt/plain"},
		{`/mnt/Time\040Machine`, "/mnt/Time Machine"},
		{`/mnt/a\011b`, "/mnt/a\tb"},
		{`/mnt/a\012b`, "/mnt/a\nb"},
		{`/mnt/a\134b`, `/mnt/a\b`},
		{`/mnt/two\040spaced\040words`, "/mnt/two spaced words"},
		// A backslash that is not a valid three-digit octal escape is kept
		// verbatim rather than silently eaten.
		{`/mnt/a\b`, `/mnt/a\b`},
		{`/mnt/a\99x`, `/mnt/a\99x`},
		{`/mnt/trailing\`, `/mnt/trailing\`},
		{`/mnt/\04`, `/mnt/\04`},
	}
	for _, tt := range tests {
		if got := unescapeOctal(tt.in); got != tt.want {
			t.Errorf("unescapeOctal(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestOctal3(t *testing.T) {
	tests := []struct {
		in   string
		want byte
		ok   bool
	}{
		{"040", 0x20, true},
		{"011", 0x09, true},
		{"134", 0x5c, true},
		{"000", 0x00, true},
		{"377", 0xFF, true},
		// Out of byte range.
		{"400", 0, false},
		{"777", 0, false},
		// Not octal digits.
		{"08x", 0, false},
		{"abc", 0, false},
		{"8", 0, false},
	}
	for _, tt := range tests {
		got, ok := octal3(tt.in)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("octal3(%q) = %#x, %v; want %#x, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestHasOption(t *testing.T) {
	const opts = "rw,nosuid,nodev,noexec,relatime"
	for _, want := range []string{"rw", "nosuid", "relatime"} {
		if !hasOption(opts, want) {
			t.Errorf("hasOption(%q) = false", want)
		}
	}
	// Substring matches must not count: "ro" is not in "rw,...".
	for _, want := range []string{"ro", "suid", "atime", ""} {
		if hasOption(opts, want) {
			t.Errorf("hasOption(%q) = true", want)
		}
	}
	if !hasOption("ro,relatime", "ro") {
		t.Error(`hasOption("ro,relatime", "ro") = false`)
	}
}

func TestIsRemoteType(t *testing.T) {
	for _, ft := range []string{"nfs", "nfs4", "cifs", "smbfs", "sshfs", "ceph", "NFS4"} {
		if !isRemoteType(ft) {
			t.Errorf("isRemoteType(%q) = false", ft)
		}
	}
	for _, ft := range []string{"ext4", "btrfs", "zfs", "xfs", "apfs", "tmpfs", "vfat"} {
		if isRemoteType(ft) {
			t.Errorf("isRemoteType(%q) = true", ft)
		}
	}
}
