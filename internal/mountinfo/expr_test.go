package mountinfo

import (
	"slices"
	"strings"
	"testing"
)

// fakeMatcher stands in for internal/filterexpr, which imports this package
// and so cannot be imported back. These tests are about the suppression-lift
// rule rather than about parsing, so a stub is the right dependency.
type fakeMatcher struct {
	fields []string
	match  func(Mount) bool
}

func (f fakeMatcher) Fields() []string { return f.fields }

func (f fakeMatcher) Match(m Mount) bool {
	if f.match == nil {
		return true
	}
	return f.match(m)
}

// TestExprNamingAFieldLiftsItsSuppression is the core of the filter design:
// an expression that mentions a field the default rules hide on is a request
// to see those mounts, while one that does not mention any such field must
// leave the default view alone.
func TestExprNamingAFieldLiftsItsSuppression(t *testing.T) {
	for _, tc := range []struct {
		name       string
		fields     []string
		wantHidden bool // /System/Volumes/VM carries MNT_DONTBROWSE
		wantPseudo bool // /dev is devfs
	}{
		{
			// The common case. Asking about size must not change which
			// filesystems exist, or every size query would also dump the
			// pseudo mounts.
			name:   "a size predicate lifts nothing",
			fields: []string{"size"},
		},
		{
			// /dev is devfs AND carries MNT_DONTBROWSE, so naming hidden
			// legitimately includes it: it really is a kernel-hidden mount.
			// The over-lift question is the other direction, covered by the
			// pseudo case below and by the snapshot test.
			name:       "naming hidden surfaces kernel-hidden mounts",
			fields:     []string{"hidden"},
			wantHidden: true,
			wantPseudo: true,
		},
		{
			// The reverse: /System/Volumes/VM is hidden but not pseudo, so
			// naming pseudo must leave it hidden.
			name:       "naming pseudo does not lift the hidden suppression",
			fields:     []string{"pseudo"},
			wantHidden: false,
			wantPseudo: true,
		},
		{
			name:       "naming pseudo surfaces pseudo filesystems",
			fields:     []string{"pseudo"},
			wantPseudo: true,
		},
		{
			name:       "an unrelated field alongside a lifting one still lifts",
			fields:     []string{"use", "pseudo"},
			wantPseudo: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Filter(darwinFixture(), Options{
				GOOS:     "darwin",
				Collapse: noCollapse(),
				Expr:     fakeMatcher{fields: tc.fields},
			})
			points := mountPoints(got)

			if slices.Contains(points, "/System/Volumes/VM") != tc.wantHidden {
				t.Errorf("hidden mount present = %v, want %v\n%v",
					!tc.wantHidden, tc.wantHidden, points)
			}
			if slices.Contains(points, "/dev") != tc.wantPseudo {
				t.Errorf("pseudo mount present = %v, want %v\n%v",
					!tc.wantPseudo, tc.wantPseudo, points)
			}
			// The root filesystem is always there regardless; a lift must
			// never remove rows.
			if !slices.Contains(points, "/") {
				t.Errorf("root filesystem missing\n%v", points)
			}
		})
	}
}

// TestExprSnapshotLiftBeatsTheDontbrowseCorrelation guards the bug this design
// exists to avoid. On macOS every snapshot mount also carries MNT_DONTBROWSE,
// so a rule requiring every applicable suppression to be lifted would make
// `-f snapshot` return nothing unless the user also wrote `hidden` — which is
// precisely why duf's -hide-mp does not work.
func TestExprSnapshotLiftBeatsTheDontbrowseCorrelation(t *testing.T) {
	mounts := append(darwinFixture(), Mount{
		Source:     "com.apple.TimeMachine.2026-12-12-000000.local@/dev/disk3s5",
		MountPoint: "/Volumes/.timemachine/snap", FSType: "apfs",
		Total: 494384795648, Free: 40298840064, Used: 400000000000,
		Local: true, ReadOnly: true,
		// Both flags set, as the kernel really reports them.
		Hidden: true, Snapshot: true, Container: "disk3",
	})

	got := Filter(mounts, Options{
		GOOS:     "darwin",
		Collapse: noCollapse(),
		Expr:     fakeMatcher{fields: []string{"snapshot"}},
	})
	points := mountPoints(got)

	if !slices.Contains(points, "/Volumes/.timemachine/snap") {
		t.Fatalf("snapshot hidden despite being named in the expression\n%v", points)
	}
	// Naming snapshot must not also unhide unrelated DONTBROWSE mounts.
	if slices.Contains(points, "/System/Volumes/VM") {
		t.Errorf("naming snapshot wrongly lifted the hidden suppression\n%v", points)
	}
}

// TestExprPredicateIsAndedWithEverythingElse checks the expression filters as
// well as lifts. A lift that did not also filter would make -f a way of
// showing more rows, which is the opposite of what a filter is for.
func TestExprPredicateIsAndedWithEverythingElse(t *testing.T) {
	// Mentions nothing suppressed, so no lift; matches only the root.
	expr := fakeMatcher{
		fields: []string{"mount"},
		match:  func(m Mount) bool { return m.MountPoint == "/" },
	}
	got := Filter(darwinFixture(), Options{
		GOOS: "darwin", Collapse: noCollapse(), Expr: expr,
	})
	if len(got) != 1 || got[0].MountPoint != "/" {
		t.Errorf("expression did not filter: %v", mountPoints(got))
	}
}

// TestExprCannotOverrideAnExplicitPath keeps the existing rule that naming a
// filesystem on the command line is a stronger request than describing one.
func TestExprCannotOverrideAnExplicitPath(t *testing.T) {
	expr := fakeMatcher{match: func(Mount) bool { return false }}
	got := Filter(darwinFixture(), Options{
		GOOS: "darwin", Collapse: noCollapse(), Expr: expr,
		Paths: []string{"/"},
	})
	if len(got) != 1 || got[0].MountPoint != "/" {
		t.Errorf("explicit path lost to a non-matching expression: %v", mountPoints(got))
	}
}

// TestExprWithAllShowsEverything checks --all still wins, so the lift rule is
// an addition to the visibility model rather than a replacement for it.
func TestExprWithAllShowsEverything(t *testing.T) {
	all := Filter(darwinFixture(), Options{
		GOOS: "darwin", All: true, Collapse: noCollapse(),
	})
	withExpr := Filter(darwinFixture(), Options{
		GOOS: "darwin", All: true, Collapse: noCollapse(),
		Expr: fakeMatcher{fields: []string{"size"}},
	})
	if len(all) != len(withExpr) {
		t.Errorf("--all with an expression dropped rows: %d vs %d", len(withExpr), len(all))
	}
}

// TestLinuxZeroSizeSuppressionIsLiftedBySize documents a case that reads oddly
// but is harmless: naming size lifts the Linux zero-size rule, and the
// predicate then discards those mounts anyway, since they report zero.
func TestLinuxZeroSizeSuppressionIsLiftedBySize(t *testing.T) {
	mounts := []Mount{
		{Source: "/dev/sda1", MountPoint: "/", FSType: "ext4",
			Total: 1 << 40, Free: 1 << 39, Used: 1 << 39, Local: true, Root: true},
		{Source: "overlay", MountPoint: "/var/lib/docker/overlay2/x", FSType: "overlay",
			Total: 0, Local: true},
	}

	lifted := Filter(mounts, Options{
		GOOS: "linux",
		Expr: fakeMatcher{fields: []string{"size"}},
	})
	if len(lifted) != 2 {
		t.Errorf("naming size did not lift the zero-size rule: %v", mountPoints(lifted))
	}

	// With a realistic predicate the zero-size mount goes away again.
	realistic := Filter(mounts, Options{
		GOOS: "linux",
		Expr: fakeMatcher{
			fields: []string{"size"},
			match:  func(m Mount) bool { return m.Total > 1<<30 },
		},
	})
	if len(realistic) != 1 || realistic[0].MountPoint != "/" {
		t.Errorf("size > 1G kept a zero-size mount: %v", mountPoints(realistic))
	}
}

// TestSuppressingFieldNamesMatchFilterFields keeps the lift rule honest: the
// names suppressingFields returns are the names a user types, so a typo or a
// rename on either side must fail here rather than silently making a lift
// unreachable.
func TestSuppressingFieldNamesMatchFilterFields(t *testing.T) {
	known := []string{"snapshot", "pseudo", "bind", "hidden", "size", "mount"}

	for _, goos := range []string{"darwin", "linux"} {
		for _, m := range []Mount{
			{Snapshot: true}, {Pseudo: true}, {Bind: true}, {Hidden: true},
			{Total: 0}, {MountPoint: "/snap/foo"},
		} {
			for _, f := range suppressingFields(m, goos) {
				if !slices.Contains(known, f) {
					t.Errorf("%s: suppressingFields returned %q, which is not a filter field (known: %s)",
						goos, f, strings.Join(known, ", "))
				}
			}
		}
	}
}

// TestExprIsAppliedAfterCollapsing is the regression test for a filter whose
// output did not satisfy the filter.
//
// The predicate used to run inside visible(), before container collapsing, so
// a container row surfaced whenever any ONE of its volumes matched and then
// displayed the container's own aggregate. Measured on a real machine,
// `-f 'use < 10%'` reported / at 74% full: the boot volume alone is 10%, it
// matched, and collapsing then replaced it with the container total.
func TestExprIsAppliedAfterCollapsing(t *testing.T) {
	// Two volumes of one container: one nearly empty, one nearly full. The
	// collapsed row is nearly full, so a "use < 20%" filter must reject it
	// even though a member volume would pass.
	mounts := []Mount{
		{
			Source: "/dev/disk3s1s1", MountPoint: "/", FSType: "apfs",
			// Capacity is Used/(Used+Free): 10/110, about 9%.
			Total: 1000, Free: 100, Used: 10,
			Local: true, Root: true, Container: "disk3",
		},
		{
			Source: "/dev/disk3s5", MountPoint: "/System/Volumes/Data", FSType: "apfs",
			// 850/950, about 89%. Collapsed, the container sums the members'
			// used space against the container-wide free space: 860/960.
			Total: 1000, Free: 100, Used: 850,
			Local: true, Hidden: true, Container: "disk3",
		},
	}

	lowUse := fakeMatcher{
		fields: []string{"use"},
		match: func(m Mount) bool {
			return m.Used+m.Free > 0 && m.Capacity() < 0.20
		},
	}

	// Collapsed: the single container row is ~90% used, so nothing matches.
	got := Filter(mounts, Options{GOOS: "darwin", Collapse: doCollapse(), Expr: lowUse})
	for _, m := range got {
		t.Errorf("collapsed row %s kept at %.0f%% use despite a use<20%% filter",
			m.MountPoint, m.Capacity()*100)
	}

	// Uncollapsed, the nearly empty boot volume does match, which is what
	// makes the collapsed case above a real distinction rather than a
	// filter that simply rejects everything.
	got = Filter(mounts, Options{GOOS: "darwin", Collapse: noCollapse(), Expr: lowUse})
	if len(got) != 1 || got[0].MountPoint != "/" {
		t.Errorf("--no-collapse: got %v, want just /", mountPoints(got))
	}
}

// TestExprPartitionsTheDefaultListing checks a predicate and its negation
// between them account for every row the default listing shows, which is the
// property that makes a filter trustworthy.
func TestExprPartitionsTheDefaultListing(t *testing.T) {
	base := Options{GOOS: "darwin", Collapse: doCollapse()}
	all := Filter(darwinFixture(), base)

	half := func(want bool) []Mount {
		opts := base
		opts.Expr = fakeMatcher{
			fields: []string{"local"},
			match:  func(m Mount) bool { return m.Local == want },
		}
		return Filter(darwinFixture(), opts)
	}

	if got := len(half(true)) + len(half(false)); got != len(all) {
		t.Errorf("local and !local cover %d rows, but the default listing has %d",
			got, len(all))
	}
}
