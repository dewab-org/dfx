package mountinfo

import (
	"reflect"
	"testing"
)

func TestAPFSContainer(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		// A volume and a snapshot-of-a-volume both belong to disk3.
		{"/dev/disk3s5", "disk3"},
		{"/dev/disk3s1s1", "disk3"},
		{"/dev/disk1s2", "disk1"},
		{"/dev/disk10s2", "disk10"},
		// A whole disk is not a volume in a container.
		{"/dev/disk0", ""},
		{"/dev/disk3", ""},
		// Nothing else has a container.
		{"devfs", ""},
		{"map auto_home", ""},
		{"//user@host/share", ""},
		{"com.apple.TimeMachine.2026-06-20-162031.backup@/dev/disk10s2", ""},
		{"", ""},
		// Malformed device nodes must not be coerced into a container.
		{"/dev/disks1", ""},
		{"/dev/disk3x1", ""},
		{"/dev/disk3s", ""},
		{"/dev/disk3s1s", ""},
	}
	for _, tt := range tests {
		if got := apfsContainer(tt.source); got != tt.want {
			t.Errorf("apfsContainer(%q) = %q, want %q", tt.source, got, tt.want)
		}
	}
}

func TestCollapseBootContainerToOneRow(t *testing.T) {
	// The headline case. Default output must show the boot disk once, with
	// the container's usage, not once per volume with identical container
	// totals (duf and dysk) and not once with the sealed root volume's 13 GiB
	// (which answers the wrong question).
	got := Filter(darwinFixture(), Options{GOOS: "darwin"})

	var root *Mount
	for i := range got {
		if got[i].MountPoint == "/" {
			root = &got[i]
		}
	}
	if root == nil {
		t.Fatalf("/ missing from collapsed output: %q", mountPoints(got))
	}

	// Container-wide: 494384795648 total - 40298840064 free.
	const wantUsed = 494384795648 - 40298840064
	if root.Used != wantUsed {
		t.Errorf("/ used = %d, want container-wide %d (per-volume 13762363392 answers the wrong question)",
			root.Used, wantUsed)
	}
	if root.Source != "/dev/disk3" {
		t.Errorf("/ source = %q, want %q: container-wide figures must not be attributed to one slice",
			root.Source, "/dev/disk3")
	}
	if cap := root.Capacity(); cap < 0.90 || cap > 0.93 {
		t.Errorf("/ capacity = %.3f, want ~0.92 (macOS df's 26%% is the per-volume figure)", cap)
	}

	// Only the one visible disk3 volume survived the noise rules, so no other
	// disk3 row may appear.
	for _, m := range got {
		if m.Container == "disk3" && m.MountPoint != "/" {
			t.Errorf("extra disk3 row not collapsed: %s", m.MountPoint)
		}
	}

	// The row is labelled /dev/disk3 and carries container-wide usage, so it
	// must not also carry the root volume's inode counts.
	if root.HasInodes() {
		t.Errorf("collapsed row reports %d inodes; container-wide figures and "+
			"per-volume inode counts must not share a row", root.InodesTotal)
	}

	// Nothing was merged, so nothing should claim to have been.
	if len(root.Folded) != 0 {
		t.Errorf("single-volume container folded %q", root.Folded)
	}
}

func TestCollapseMergesMultipleVisibleVolumes(t *testing.T) {
	// An external APFS container with two browsable volumes becomes one row,
	// named for the shortest mount path, carrying both mount points.
	mounts := []Mount{
		{
			Source: "/dev/disk7s1", MountPoint: "/Volumes/ext", FSType: "apfs",
			Total: 1000, Free: 400, Used: 300, Local: true, Container: "disk7",
			InodesTotal: 50, InodesFree: 20, InodesUsed: 30,
		},
		{
			Source: "/dev/disk7s2", MountPoint: "/Volumes/ext-scratch", FSType: "apfs",
			Total: 1000, Free: 400, Used: 300, Local: true, Container: "disk7",
		},
	}

	got := Filter(mounts, Options{GOOS: "darwin"})
	if len(got) != 1 {
		t.Fatalf("got %d rows, want 1: %q", len(got), mountPoints(got))
	}
	m := got[0]
	if m.MountPoint != "/Volumes/ext" {
		t.Errorf("primary = %q, want shortest path %q", m.MountPoint, "/Volumes/ext")
	}
	if m.Used != 600 {
		t.Errorf("used = %d, want container-wide 600", m.Used)
	}
	want := []string{"/Volumes/ext", "/Volumes/ext-scratch"}
	if !reflect.DeepEqual(m.Folded, want) {
		t.Errorf("folded = %q, want %q", m.Folded, want)
	}
	// Inodes are per-volume and do not aggregate across a container.
	if m.HasInodes() {
		t.Errorf("merged row reports inodes %d; a container has no meaningful inode total", m.InodesTotal)
	}
}

func TestCollapsePrefersRootVolume(t *testing.T) {
	// The root volume names the row even when another volume in the container
	// has a shorter mount path.
	mounts := []Mount{
		{
			Source: "/dev/disk3s5", MountPoint: "/Data", FSType: "apfs",
			Total: 1000, Free: 100, Local: true, Container: "disk3",
		},
		{
			Source: "/dev/disk3s1s1", MountPoint: "/", FSType: "apfs",
			Total: 1000, Free: 100, Local: true, Root: true, ReadOnly: true,
			Container: "disk3",
		},
	}
	got := Filter(mounts, Options{GOOS: "darwin"})
	if len(got) != 1 || got[0].MountPoint != "/" {
		t.Fatalf("got %q, want single row for /", mountPoints(got))
	}
	// A sealed root volume must not make the whole container look read-only.
	if got[0].ReadOnly {
		t.Error("merged row is read-only; only the sealed root volume is")
	}
}

func TestCollapseLeavesNonAPFSAlone(t *testing.T) {
	// An HFS partition on /dev/disk8s2 must keep its own device node. Deriving
	// a container from the device node alone would relabel it /dev/disk8.
	got := Filter(darwinFixture(), Options{GOOS: "darwin"})
	for _, m := range got {
		if m.MountPoint == "/Volumes/4tb_blue" {
			if m.Source != "/dev/disk8s2" {
				t.Errorf("hfs source = %q, want %q", m.Source, "/dev/disk8s2")
			}
			if m.Container != "" {
				t.Errorf("hfs container = %q, want empty", m.Container)
			}
			return
		}
	}
	t.Error("/Volumes/4tb_blue missing")
}

func TestAllSplitsContainersBackOut(t *testing.T) {
	got := Filter(darwinFixture(), Options{GOOS: "darwin", All: true})
	n := 0
	for _, m := range got {
		if m.Container == "disk3" {
			n++
		}
	}
	// /, VM, Preboot, Update, Data, Recovery.
	if n != 6 {
		t.Errorf("--all: got %d disk3 volumes, want 6 split out", n)
	}
	for _, m := range got {
		if len(m.Folded) != 0 {
			t.Errorf("--all must not fold rows, but %s folded %q", m.MountPoint, m.Folded)
		}
	}
}

func TestCollapseIsIndependentOfAll(t *testing.T) {
	// -P and --json need the real mount list while keeping the noise rules,
	// so collapsing has to be separable from --all.
	got := Filter(darwinFixture(), Options{GOOS: "darwin", Collapse: noCollapse()})
	if len(got) != 6 {
		t.Errorf("no-collapse with default rules: got %d rows, want 6", len(got))
	}

	got = Filter(darwinFixture(), Options{GOOS: "darwin", All: true, Collapse: doCollapse()})
	for _, m := range got {
		if m.MountPoint == "/" && len(m.Folded) == 0 {
			t.Error("--all with explicit collapse should still fold the disk3 volumes")
		}
	}
}
