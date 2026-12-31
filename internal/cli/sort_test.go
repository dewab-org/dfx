package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/dewab-org/dfx/internal/mountinfo"
)

func TestSort(t *testing.T) {
	// /b and /c tie on usage. /a has no usage or inode figures.
	mounts := []mountinfo.Mount{
		{MountPoint: "/c", Used: 3, Free: 1, Total: 1<<54 + 1, Local: true},
		{MountPoint: "/a", Total: 1 << 54, Local: true},
		{MountPoint: "/b", Used: 6, Free: 2, InodesTotal: 9, InodesUsed: 6},
		{MountPoint: "/d", Used: 2, Free: 2, InodesTotal: 10, InodesUsed: 5},
	}
	for _, tc := range []struct {
		spec string
		want []string
	}{
		{"use", []string{"/d", "/b", "/c", "/a"}},
		{"-use", []string{"/b", "/c", "/d", "/a"}},
		{"-avail", []string{"/b", "/d", "/c", "/a"}},
		{"-size", []string{"/c", "/a", "/b", "/d"}},
		{"inodes", []string{"/b", "/d", "/a", "/c"}},
		{"iuse", []string{"/d", "/b", "/a", "/c"}},
		{"local", []string{"/b", "/d", "/a", "/c"}},
		{"-mount", []string{"/d", "/c", "/b", "/a"}},
	} {
		t.Run(tc.spec, func(t *testing.T) {
			f := parsedFlags(t, "", "-a", "--sort", tc.spec)
			opts, err := filterOptions(&f, nil)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, m := range mountinfo.Filter(mounts, opts) {
				got = append(got, m.MountPoint)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSortAfterCollapse(t *testing.T) {
	// The boot volume by itself looks emptier than /x. Its container is fuller.
	mounts := []mountinfo.Mount{
		{MountPoint: "/", Container: "disk1", Total: 100, Free: 20, Used: 1, Root: true},
		{MountPoint: "/data", Container: "disk1", Total: 100, Free: 20, Used: 79},
		{MountPoint: "/x", Total: 100, Free: 50, Used: 50},
	}
	const cfg = "[defaults]\nsort = \"use\"\n"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "/x"},
		{[]string{"--sort", "-use"}, "/"},
		{[]string{"--sort", "mount"}, "/"},
	} {
		f := parsedFlags(t, cfg, tc.args...)
		opts, err := filterOptions(&f, nil)
		if err != nil {
			t.Fatal(err)
		}
		opts.GOOS = "darwin"
		got := mountinfo.Filter(mounts, opts)
		if len(got) != 2 || got[0].MountPoint != tc.want {
			t.Errorf("%v: got %+v, want two rows starting with %s", tc.args, got, tc.want)
		}
	}
}

func TestInvalidSortAndPOSIX(t *testing.T) {
	if _, _, err := execute(t, "--sort", "-missing"); err == nil || !strings.Contains(err.Error(), "--sort: unknown field") {
		t.Errorf("bad --sort: %v", err)
	}
	run := withConfig(t, "[defaults]\nsort = \"missing\"\n")
	if _, _, err := run(); err == nil || !strings.Contains(err.Error(), "defaults.sort: unknown field") {
		t.Errorf("bad sort default: %v", err)
	}
	if _, _, err := run("-P", "--sort", "missing"); err != nil {
		t.Errorf("-P should ignore both sorts: %v", err)
	}
}
