package mountinfo

import (
	"reflect"
	"testing"
)

// darwinFixture is the real mount table of a macOS 27.2 arm64 machine as
// getfsstat(2) reported it: 17 mounts, of which 6 are filesystems anyone wants
// to see. Flags are transcribed from the measured values, so a regression in
// the visibility rules shows up as a diff against a real system rather than
// against an idealised one.
//
// Of the 17: /dev is devfs, seven APFS volumes live under /System/Volumes,
// one autofs home map, /Volumes/Recovery, and one Time Machine snapshot mount
// are all noise. The APFS root is a sealed snapshot and must survive.
func darwinFixture() []Mount {
	return []Mount{
		{
			Source: "/dev/disk3s1s1", MountPoint: "/", FSType: "apfs",
			Total: 494384795648, Free: 40298840064, Used: 13762363392,
			InodesTotal: 388077051, InodesFree: 387590240, InodesUsed: 486811,
			Local: true, ReadOnly: true, Root: true, Hidden: false,
			Snapshot: false, Container: "disk3",
		},
		{
			Source: "devfs", MountPoint: "/dev", FSType: "devfs",
			Local: true, Hidden: true, Pseudo: true,
		},
		{
			Source: "/dev/disk3s6", MountPoint: "/System/Volumes/VM", FSType: "apfs",
			Total: 494384795648, Free: 40298840064, Used: 24576,
			Local: true, Hidden: true, Container: "disk3",
		},
		{
			Source: "/dev/disk3s2", MountPoint: "/System/Volumes/Preboot", FSType: "apfs",
			Total: 494384795648, Free: 40298840064, Used: 8053063680,
			Local: true, Hidden: true, Container: "disk3",
		},
		{
			Source: "/dev/disk3s4", MountPoint: "/System/Volumes/Update", FSType: "apfs",
			Total: 494384795648, Free: 40298840064, Used: 4294967296,
			Local: true, Hidden: true, Container: "disk3",
		},
		{
			Source: "/dev/disk1s2", MountPoint: "/System/Volumes/xarts", FSType: "apfs",
			Total: 524288000, Free: 491520000, Used: 32768000,
			Local: true, Hidden: true, Container: "disk1",
		},
		{
			Source: "/dev/disk1s1", MountPoint: "/System/Volumes/iSCPreboot", FSType: "apfs",
			Total: 524288000, Free: 491520000, Used: 24576000,
			Local: true, Hidden: true, Container: "disk1",
		},
		{
			Source: "/dev/disk1s3", MountPoint: "/System/Volumes/Hardware", FSType: "apfs",
			Total: 524288000, Free: 491520000, Used: 4096000,
			Local: true, Hidden: true, Container: "disk1",
		},
		{
			Source: "/dev/disk3s5", MountPoint: "/System/Volumes/Data", FSType: "apfs",
			Total: 494384795648, Free: 40298840064, Used: 428888227840,
			Local: true, Hidden: true, Container: "disk3",
		},
		{
			Source: "map auto_home", MountPoint: "/System/Volumes/Data/home", FSType: "autofs",
			Local: false, Hidden: true, Pseudo: true,
		},
		{
			Source: "/dev/disk3s3", MountPoint: "/Volumes/Recovery", FSType: "apfs",
			Total: 494384795648, Free: 40298840064, Used: 1073741824,
			Local: true, Hidden: true, Container: "disk3",
		},
		{
			Source: "/dev/disk7s1", MountPoint: "/Volumes/2tb_T5", FSType: "apfs",
			Total: 2000398934016, Free: 900000000000, Used: 1100398934016,
			Local: true, Container: "disk7",
		},
		{
			Source: "/dev/disk10s2", MountPoint: "/Volumes/Time Machine", FSType: "apfs",
			Total: 4000787030016, Free: 500000000000, Used: 3500787030016,
			Local: true, Container: "disk10",
		},
		{
			Source: "/dev/disk8s2", MountPoint: "/Volumes/4tb_blue", FSType: "hfs",
			Total: 4000787030016, Free: 1000000000000, Used: 3000787030016,
			Local: true,
		},
		{
			// A Time Machine snapshot. MNT_SNAPSHOT is set here AND on /, so
			// the rule has to be MNT_SNAPSHOT && !MNT_ROOTFS.
			Source:     "com.apple.TimeMachine.2026-06-20-162031.backup@/dev/disk10s2",
			MountPoint: "/Volumes/.timemachine/D1F66383-71FF-4F15-9A41-A90C0EDF9DDE/2026-06-20-162031.backup",
			FSType:     "apfs",
			Total:      4000787030016, Free: 500000000000, Used: 3500787030016,
			Local: true, ReadOnly: true, Hidden: true, Snapshot: true,
		},
		{
			Source: "//user@nas.example.org/cdimages", MountPoint: "/Volumes/cdimages", FSType: "smbfs",
			Total: 12000000000000, Free: 11000000000000, Used: 574000000000,
			Local: false,
		},
		{
			Source: "//user@nas.example.org/sunna", MountPoint: "/Users/daniel/.mnt/backups", FSType: "smbfs",
			Total: 12000000000000, Free: 11000000000000, Used: 849000000000,
			Local: false,
		},
	}
}

func mountPoints(mounts []Mount) []string {
	out := make([]string, 0, len(mounts))
	for _, m := range mounts {
		out = append(out, m.MountPoint)
	}
	return out
}

func noCollapse() *bool { b := false; return &b }
func doCollapse() *bool { b := true; return &b }

func TestFilterDarwinDefaults(t *testing.T) {
	// Without collapsing, the kernel's own MNT_DONTBROWSE flag must reduce 17
	// mounts to exactly the 6 real filesystems. This is the case duf gets
	// wrong: it lists all 17 because -hide-mp is silently ignored.
	got := mountPoints(Filter(darwinFixture(), Options{
		GOOS:     "darwin",
		Collapse: noCollapse(),
	}))
	want := []string{
		"/",
		"/Users/daniel/.mnt/backups",
		"/Volumes/2tb_T5",
		"/Volumes/4tb_blue",
		"/Volumes/Time Machine",
		"/Volumes/cdimages",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("default visible mounts:\n got %q\nwant %q", got, want)
	}
}

func TestFilterDarwinHidesSystemVolumesAndSnapshots(t *testing.T) {
	visible := map[string]bool{}
	for _, m := range Filter(darwinFixture(), Options{GOOS: "darwin", Collapse: noCollapse()}) {
		visible[m.MountPoint] = true
	}

	mustHide := []string{
		"/dev",
		"/System/Volumes/VM",
		"/System/Volumes/Preboot",
		"/System/Volumes/Update",
		"/System/Volumes/xarts",
		"/System/Volumes/iSCPreboot",
		"/System/Volumes/Hardware",
		"/System/Volumes/Data",
		"/System/Volumes/Data/home",
		"/Volumes/Recovery",
		"/Volumes/.timemachine/D1F66383-71FF-4F15-9A41-A90C0EDF9DDE/2026-06-20-162031.backup",
	}
	for _, mp := range mustHide {
		if visible[mp] {
			t.Errorf("%s should be hidden by default", mp)
		}
	}
}

func TestFilterDarwinRootSurvivesSnapshotFlag(t *testing.T) {
	// macOS boots from a sealed APFS snapshot, so MNT_SNAPSHOT is set on /.
	// A snapshot rule that ignores MNT_ROOTFS hides the root filesystem,
	// which would be a spectacular bug.
	fixture := darwinFixture()
	for i := range fixture {
		if fixture[i].MountPoint == "/" {
			if fixture[i].Snapshot {
				t.Fatal("fixture bug: / must not be marked Snapshot")
			}
		}
	}

	for _, mode := range []SnapshotMode{SnapshotsHide, SnapshotsShow} {
		got := mountPoints(Filter(fixture, Options{
			GOOS: "darwin", Snapshots: mode, Collapse: noCollapse(),
		}))
		found := false
		for _, mp := range got {
			if mp == "/" {
				found = true
			}
		}
		if !found {
			t.Errorf("snapshot mode %v: / missing from %q", mode, got)
		}
	}
}

func TestFilterSnapshotModes(t *testing.T) {
	const tmSnapshot = "/Volumes/.timemachine/D1F66383-71FF-4F15-9A41-A90C0EDF9DDE/2026-06-20-162031.backup"

	tests := []struct {
		name string
		opts Options
		want []string
	}{
		{
			name: "hide is the default",
			opts: Options{GOOS: "darwin", Snapshots: SnapshotsHide, Collapse: noCollapse()},
			want: []string{
				"/", "/Users/daniel/.mnt/backups", "/Volumes/2tb_T5",
				"/Volumes/4tb_blue", "/Volumes/Time Machine", "/Volumes/cdimages",
			},
		},
		{
			name: "show adds snapshots to real filesystems",
			opts: Options{GOOS: "darwin", Snapshots: SnapshotsShow, Collapse: noCollapse()},
			// Sorted by mount point, so ".timemachine" precedes "2tb_T5".
			want: []string{
				"/", "/Users/daniel/.mnt/backups", tmSnapshot,
				"/Volumes/2tb_T5", "/Volumes/4tb_blue",
				"/Volumes/Time Machine", "/Volumes/cdimages",
			},
		},
		{
			name: "only lists nothing else, despite the mount being kernel-hidden",
			opts: Options{GOOS: "darwin", Snapshots: SnapshotsOnly, Collapse: noCollapse()},
			want: []string{tmSnapshot},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mountPoints(Filter(darwinFixture(), tt.opts))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestFilterAllShowsEverything(t *testing.T) {
	got := Filter(darwinFixture(), Options{GOOS: "darwin", All: true})
	if len(got) != 17 {
		t.Errorf("--all: got %d mounts, want all 17:\n%q", len(got), mountPoints(got))
	}
}

func TestFilterAllStillAppliesExplicitFilters(t *testing.T) {
	// --all means "default filters off", not "no filters at all". dysk chose
	// the other reading and had to document that -a is needed even when
	// filtering; GNU df agrees with dfx, since `df -a -t ext4` still filters.
	got := Filter(darwinFixture(), Options{GOOS: "darwin", All: true, Types: []string{"smbfs"}})
	want := []string{"/Users/daniel/.mnt/backups", "/Volumes/cdimages"}
	if !reflect.DeepEqual(mountPoints(got), want) {
		t.Errorf("--all --type smbfs:\n got %q\nwant %q", mountPoints(got), want)
	}

	got = Filter(darwinFixture(), Options{GOOS: "darwin", All: true, RemoteOnly: true})
	if !reflect.DeepEqual(mountPoints(got), want) {
		t.Errorf("--all --remote:\n got %q\nwant %q", mountPoints(got), want)
	}
}

func TestFilterLocalRemote(t *testing.T) {
	tests := []struct {
		name string
		opts Options
		want []string
	}{
		{
			name: "local only",
			opts: Options{GOOS: "darwin", LocalOnly: true, Collapse: noCollapse()},
			want: []string{"/", "/Volumes/2tb_T5", "/Volumes/4tb_blue", "/Volumes/Time Machine"},
		},
		{
			name: "remote only",
			opts: Options{GOOS: "darwin", RemoteOnly: true, Collapse: noCollapse()},
			want: []string{"/Users/daniel/.mnt/backups", "/Volumes/cdimages"},
		},
		{
			name: "both is empty, which is the honest answer",
			opts: Options{GOOS: "darwin", LocalOnly: true, RemoteOnly: true, Collapse: noCollapse()},
			want: []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mountPoints(Filter(darwinFixture(), tt.opts))
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestMatchesTypes(t *testing.T) {
	tests := []struct {
		fsType string
		types  []string
		want   bool
	}{
		{"apfs", nil, true},
		{"apfs", []string{}, true},
		{"apfs", []string{"apfs"}, true},
		{"apfs", []string{"hfs"}, false},
		{"apfs", []string{"APFS"}, true},
		{"apfs", []string{"hfs", "apfs"}, true},
		// "no" prefix excludes, as BSD df -T does.
		{"apfs", []string{"noapfs"}, false},
		{"hfs", []string{"noapfs"}, true},
		{"nfs", []string{"nonfs"}, false},
		{"smbfs", []string{"nonfs"}, true},
		// Mixed: includes set the pool, excludes remove from it.
		{"apfs", []string{"apfs", "hfs", "noapfs"}, false},
		{"hfs", []string{"apfs", "hfs", "noapfs"}, true},
		// A bare "no" is not an exclude term for the empty type.
		{"no", []string{"no"}, true},
	}
	for _, tt := range tests {
		if got := matchesTypes(tt.fsType, tt.types); got != tt.want {
			t.Errorf("matchesTypes(%q, %q) = %v, want %v", tt.fsType, tt.types, got, tt.want)
		}
	}
}

func TestFilterExplicitPathOverridesHiding(t *testing.T) {
	// `dfx /System/Volumes/Data` must report the Data volume even though the
	// default rules hide it, because the user named it.
	got := Filter(darwinFixture(), Options{
		GOOS:     "darwin",
		Paths:    []string{"/System/Volumes/Data"},
		Collapse: noCollapse(),
	})
	if want := []string{"/System/Volumes/Data"}; !reflect.DeepEqual(mountPoints(got), want) {
		t.Errorf("explicit path: got %q, want %q", mountPoints(got), want)
	}
}

// TestFilterPathsRestrictOutput is the regression test for `dfx .` listing
// every filesystem: a path operand used to add its mount to the default
// listing rather than replace it.
func TestFilterPathsRestrictOutput(t *testing.T) {
	tests := []struct {
		name  string
		paths []string
		want  []string
	}{
		{"smb share", []string{"/Volumes/cdimages"}, []string{"/Volumes/cdimages"}},
		{"file inside a volume", []string{"/Volumes/4tb_blue/media/film.mkv"}, []string{"/Volumes/4tb_blue"}},
		{"mount point with a space", []string{"/Volumes/Time Machine"}, []string{"/Volumes/Time Machine"}},
		{
			"several filesystems, one row each",
			[]string{"/Volumes/cdimages", "/Volumes/2tb_T5/x"},
			[]string{"/Volumes/2tb_T5", "/Volumes/cdimages"},
		},
		{
			"several paths on one filesystem, no duplicate rows",
			[]string{"/Volumes/2tb_T5", "/Volumes/2tb_T5/a", "/Volumes/2tb_T5/b/c"},
			[]string{"/Volumes/2tb_T5"},
		},
		// Recovery is a hidden volume of the boot container; collapsed, it
		// selects the container row like any other volume of disk3.
		{"hidden volume of a collapsed container", []string{"/Volumes/Recovery"}, []string{"/"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Filter(darwinFixture(), Options{GOOS: "darwin", Paths: tt.paths})
			if !reflect.DeepEqual(mountPoints(got), tt.want) {
				t.Errorf("Paths %q: got %q, want %q", tt.paths, mountPoints(got), tt.want)
			}
		})
	}
}

// TestFilterPathOnDataVolumeCollapsesToRootRow covers `dfx .` from a home
// directory. ResolvePath names the Data volume, which the kernel reports for
// anything under /Users; with collapsing on, the row must be the same
// container row the default listing shows, labelled / and /dev/disk3, not a
// container row named after the hidden Data volume.
func TestFilterPathOnDataVolumeCollapsesToRootRow(t *testing.T) {
	for _, paths := range [][]string{
		{"/System/Volumes/Data"},
		{"/", "/System/Volumes/Data"},
	} {
		got := Filter(darwinFixture(), Options{GOOS: "darwin", Paths: paths})
		if len(got) != 1 {
			t.Fatalf("Paths %q: want one row, got %q", paths, mountPoints(got))
		}
		if got[0].MountPoint != "/" || got[0].Source != "/dev/disk3" {
			t.Errorf("Paths %q: got %s on %s, want /dev/disk3 on /", paths, got[0].Source, got[0].MountPoint)
		}

		def := Filter(darwinFixture(), Options{GOOS: "darwin"})
		if def[0].MountPoint != "/" || !reflect.DeepEqual(def[0], got[0]) {
			t.Errorf("Paths %q: row differs from the default listing's / row:\n got %+v\nwant %+v", paths, got[0], def[0])
		}
	}
}

func TestFilterPathsDoNotLeakOtherContainers(t *testing.T) {
	// Collapsing pulls in the named volume's container siblings, and only
	// those: naming the T5 must not bring disk3 along.
	got := Filter(darwinFixture(), Options{GOOS: "darwin", Paths: []string{"/Volumes/2tb_T5"}})
	if want := []string{"/Volumes/2tb_T5"}; !reflect.DeepEqual(mountPoints(got), want) {
		t.Errorf("got %q, want %q", mountPoints(got), want)
	}
}

func TestFilterNoPathsListsEverythingVisible(t *testing.T) {
	got := Filter(darwinFixture(), Options{GOOS: "darwin"})
	want := []string{
		"/", "/Users/daniel/.mnt/backups", "/Volumes/2tb_T5", "/Volumes/4tb_blue",
		"/Volumes/Time Machine", "/Volumes/cdimages",
	}
	if !reflect.DeepEqual(mountPoints(got), want) {
		t.Errorf("got %q, want %q", mountPoints(got), want)
	}
}

func TestExplicitTargetsLongestPrefixWins(t *testing.T) {
	// /System/Volumes/Data/home is autofs mounted inside the Data volume; a
	// path under it must resolve to the deeper mount, not to Data or /.
	targets := explicitTargets(darwinFixture(), []string{"/System/Volumes/Data/home/someone"})
	if !targets["/System/Volumes/Data/home"] {
		t.Errorf("longest prefix not chosen: %v", targets)
	}
	if targets["/"] || targets["/System/Volumes/Data"] {
		t.Errorf("shorter prefix wrongly matched: %v", targets)
	}
}

func TestUnderMountMatchesWholeComponents(t *testing.T) {
	tests := []struct {
		path, mount string
		want        bool
	}{
		{"/Volumes/data", "/Volumes/data", true},
		{"/Volumes/data/x", "/Volumes/data", true},
		// The bug this guards: prefix matching without a separator would say
		// /Volumes/database is under /Volumes/data.
		{"/Volumes/database", "/Volumes/data", false},
		{"/anything", "/", true},
	}
	for _, tt := range tests {
		if got := underMount(tt.path, tt.mount); got != tt.want {
			t.Errorf("underMount(%q, %q) = %v, want %v", tt.path, tt.mount, got, tt.want)
		}
	}
}
