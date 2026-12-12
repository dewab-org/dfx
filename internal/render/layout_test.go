package render

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/textwidth"
	"github.com/dewab-org/dfx/internal/units"
)

func TestParseLayout(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    Layout
		wantErr bool
	}{
		{"", "", false}, // not chosen, so a caller can tell it from a choice
		{"airy", LayoutAiry, false},
		{"box", LayoutBox, false},
		{"  BOX  ", LayoutBox, false},
		{"nope", "", true},
		{"plain", "", true}, // --plain is a flag, not a layout name
	} {
		got, err := ParseLayout(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseLayout(%q) succeeded, want error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseLayout(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseLayout(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestUnknownLayoutErrorListsTheKnownOnes(t *testing.T) {
	_, err := ParseLayout("nope")
	if err == nil {
		t.Fatal("want an error")
	}
	for _, name := range []string{"airy", "box"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %q: %v", name, err)
		}
	}
}

func TestRenderDefaultsToAiryAndHasNoFrame(t *testing.T) {
	var buf bytes.Buffer
	o := opts()
	o.Color = false
	if err := Render(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}
	for _, g := range []string{"┌", "│", "└", "+-", "|"} {
		if strings.Contains(buf.String(), g) {
			t.Errorf("airy output contains frame glyph %q:\n%s", g, buf.String())
		}
	}
}

func TestRenderBoxLayoutDrawsTheFrame(t *testing.T) {
	var buf bytes.Buffer
	o := opts()
	o.Color = false
	o.Layout = LayoutBox
	if err := Render(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "┌") {
		t.Errorf("box layout drew no frame:\n%s", buf.String())
	}
}

func TestAiryUppercasesHeadersAndBoxDoesNot(t *testing.T) {
	// Scanning rather than indexing: the box layout's first line is the top
	// rule, not the header.
	render := func(l Layout) string {
		var buf bytes.Buffer
		o := opts()
		o.Color = false
		o.Layout = l
		if err := Render(&buf, sample(), o); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if out := render(LayoutAiry); !strings.Contains(out, "SIZE") || strings.Contains(out, "Size") {
		t.Errorf("airy header not uppercase:\n%s", out)
	}
	// The frame already separates header from data, so box does not shout.
	if out := render(LayoutBox); !strings.Contains(out, "Size") || strings.Contains(out, "SIZE") {
		t.Errorf("box header should stay title case:\n%s", out)
	}
}

func TestAiryLabelsTheBarAsCapacity(t *testing.T) {
	var buf bytes.Buffer
	o := opts()
	o.Color = false
	o.Columns = []Column{ColMount, ColBar, ColCapacity}
	if err := Render(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}
	hdr := strings.Split(buf.String(), "\n")[0]
	if strings.Count(hdr, "CAPACITY") != 1 {
		t.Errorf("want exactly one CAPACITY label over the bar: %q", hdr)
	}
}

func TestReorderingBarAndCapacityRestoresOrdinaryLabels(t *testing.T) {
	// The combined label is only correct when the bar is immediately
	// followed by the percentage. Reordered, it would sit over the wrong
	// column, so each gets its own name back.
	var buf bytes.Buffer
	o := opts()
	o.Color = false
	o.Columns = []Column{ColMount, ColCapacity, ColBar}
	if err := Render(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}
	hdr := strings.Split(buf.String(), "\n")[0]
	if !strings.Contains(hdr, "CAPACITY") {
		t.Errorf("capacity column lost its label when reordered: %q", hdr)
	}
	if strings.Count(hdr, "CAPACITY") != 1 {
		t.Errorf("want one CAPACITY label, got %q", hdr)
	}
}

// TestAiryColumnsLineUp is the test that matters for the layout-aware width
// measurement. columnWidths measures headers; a layout rewrites them. If the
// two ever disagree, every column after the rewritten one is short by the
// difference and nothing lines up. Checking the rendered rows rather than the
// widths catches that whichever side is wrong.
func TestAiryColumnsLineUp(t *testing.T) {
	for _, pol := range []textwidth.Policy{textwidth.Narrow, textwidth.Wide} {
		var buf bytes.Buffer
		o := opts()
		o.Color = false
		o.AmbiguousWidth = pol
		if err := Render(&buf, sample(), o); err != nil {
			t.Fatal(err)
		}
		m := textwidth.New(pol)
		lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
		var want int
		for i, l := range lines {
			// Every row ends with the capacity percentage, so the display
			// width of each line must be identical once trailing space is
			// gone -- except the header, whose last label may be shorter.
			if i == 0 {
				continue
			}
			got := m.StringWidth(l)
			if want == 0 {
				want = got
				continue
			}
			if got != want {
				t.Errorf("policy %v: row %d width %d, want %d:\n%s", pol, i, got, want, buf.String())
			}
		}
	}
}

func TestAiryLeavesNoTrailingWhitespace(t *testing.T) {
	for _, color := range []bool{false, true} {
		var buf bytes.Buffer
		o := opts()
		o.Color = color
		if err := Render(&buf, sample(), o); err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
			if strings.HasSuffix(l, " ") {
				t.Errorf("color=%v: trailing whitespace on %q", color, l)
			}
		}
	}
}

func lines(s string) []string { return strings.Split(strings.TrimRight(s, "\n"), "\n") }

func renderWith(t *testing.T, mounts []mountinfo.Mount, o Options) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(&buf, mounts, o); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// fixed builds a mount with a chosen fill, so tests do not depend on sample().
func fixed(source, mount string, total, used uint64) mountinfo.Mount {
	return mountinfo.Mount{Source: source, MountPoint: mount, FSType: "apfs",
		Total: total, Used: used, Free: total - used, Local: true}
}

const gi = 1 << 30

func TestParseLayoutKnowsCompactAndGroup(t *testing.T) {
	for _, name := range []string{"compact", "group", " Group "} {
		if _, err := ParseLayout(name); err != nil {
			t.Errorf("ParseLayout(%q): %v", name, err)
		}
	}
	if k := KnownLayouts(); k != "airy, box, compact, group" {
		t.Errorf("KnownLayouts() = %q", k)
	}
}

func TestCompactShape(t *testing.T) {
	o := opts()
	o.Layout = LayoutCompact
	o.BarStyle = BarBlocks
	out := renderWith(t, []mountinfo.Mount{
		fixed("/dev/disk3", "/", 460*gi, 46*gi),
		fixed("/dev/disk7", "/Volumes/2tb_T5", 1000*gi, 750*gi),
		fixed("/dev/disk9", "/Volumes/Time Machine", 1000*gi, 975*gi),
	}, o)
	want := " 10% █▒▒▒▒▒▒▒▒▒  414Gi free  /\n" +
		" 75% ████████▒▒  250Gi free  /Volumes/2tb_T5\n" +
		" 98% ██████████   25Gi free  /Volumes/Time Machine\n"
	if out != want {
		t.Errorf("compact output:\n%s\nwant:\n%s", out, want)
	}
}

func TestCompactHasNoHeaderAndFullFitsInThePercentColumn(t *testing.T) {
	o := opts()
	o.Layout = LayoutCompact
	out := renderWith(t, []mountinfo.Mount{fixed("/dev/a", "/a", 10*gi, 10*gi)}, o)
	if len(lines(out)) != 1 {
		t.Errorf("want exactly one line, no header:\n%s", out)
	}
	if !strings.HasPrefix(out, "100% ") {
		t.Errorf("100%% did not fit the percentage column: %q", out)
	}
}

func TestCompactAlignsFreeWords(t *testing.T) {
	o := opts()
	o.Layout = LayoutCompact
	for _, pol := range []textwidth.Policy{textwidth.Narrow, textwidth.Wide} {
		o.AmbiguousWidth = pol
		m := textwidth.New(pol)
		var col []int
		for _, l := range lines(renderWith(t, sample(), o)) {
			i := strings.Index(l, " free ")
			if i < 0 {
				t.Fatalf("no free word in %q", l)
			}
			col = append(col, m.StringWidth(l[:i]))
		}
		for _, c := range col {
			if c != col[0] {
				t.Errorf("policy %v: free words misaligned: %v", pol, col)
			}
		}
	}
}

func TestCompactUsesTheRealMountPoint(t *testing.T) {
	o := opts()
	o.Layout = LayoutCompact
	if out := renderWith(t, sample(), o); !strings.Contains(out, "/Volumes/Time Machine") {
		t.Errorf("mount point was shortened:\n%s", out)
	}
}

func TestCompactTotalIsTheLastLine(t *testing.T) {
	o := opts()
	o.Layout = LayoutCompact
	o.Total = true
	ls := lines(renderWith(t, sample(), o))
	if len(ls) != 4 || !strings.HasSuffix(ls[3], "  total") {
		t.Errorf("want a trailing total line:\n%s", strings.Join(ls, "\n"))
	}
}

func TestGroupShape(t *testing.T) {
	o := opts()
	o.Layout = LayoutGroup
	o.BarStyle = BarBlocks
	out := renderWith(t, []mountinfo.Mount{
		fixed("/dev/disk3", "/", 460*gi, 46*gi),
		fixed("/dev/disk7", "/Volumes/2tb_T5", 1000*gi, 750*gi),
	}, o)
	ls := lines(out)
	if len(ls) != 4 {
		t.Fatalf("want 2 rules and 2 rows:\n%s", out)
	}
	if ls[0] != "── disk3 "+strings.Repeat("─", 51) || ls[2] != "── disk7 "+strings.Repeat("─", 51) {
		t.Errorf("rule lines wrong:\n%s", out)
	}
	for _, l := range []string{ls[1], ls[3]} {
		if !strings.HasPrefix(l, "   /") {
			t.Errorf("row not indented three spaces: %q", l)
		}
	}
	if !strings.HasSuffix(ls[1], "10%  414Gi free of 460Gi") {
		t.Errorf("row tail wrong: %q", ls[1])
	}
}

func TestDeviceName(t *testing.T) {
	for in, want := range map[string]string{
		"/dev/disk3":          "disk3",
		"/dev/mapper/vg-root": "vg-root",
		"/dev/sda1":           "sda1",
		"//user@host/share":   "//user@host/share", // a basename would drop the host
		"nas:/export/home":    "nas:/export/home",
		"tmpfs":               "tmpfs",
		"map auto_home":       "map auto_home",
		"":                    "unknown",
		"/dev/":               "/dev/",
	} {
		if got := deviceName(in); got != want {
			t.Errorf("deviceName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGroupKeepsInputOrderAndIsDeterministic(t *testing.T) {
	// First appearance decides group order, and rows keep their order inside
	// a group. Interleaved devices and enough of them that a map-ranging
	// implementation would almost surely reorder across runs.
	var mounts []mountinfo.Mount
	for i := 0; i < 12; i++ {
		dev := fmt.Sprintf("/dev/disk%d", (i*5)%7)
		mounts = append(mounts, fixed(dev, fmt.Sprintf("/m%02d", i), 100*gi, uint64(i)*gi))
	}
	o := opts()
	o.Layout = LayoutGroup
	first := renderWith(t, mounts, o)
	for i := 0; i < 50; i++ {
		if got := renderWith(t, mounts, o); got != first {
			t.Fatalf("run %d differs:\n%s\nvs\n%s", i, got, first)
		}
	}
	var heads []string
	for _, l := range lines(first) {
		if strings.HasPrefix(l, "── ") {
			heads = append(heads, strings.Fields(l)[1])
		}
	}
	if got, want := strings.Join(heads, ","), "disk0,disk5,disk3,disk1,disk6,disk4,disk2"; got != want {
		t.Errorf("group order = %s, want %s", got, want)
	}
	// Within disk0 (i = 0, 7), /m00 comes before /m07.
	if strings.Index(first, "/m00") > strings.Index(first, "/m07") {
		t.Errorf("rows reordered inside a group:\n%s", first)
	}
}

func TestGroupNetworkSourceKeepsTheWholeString(t *testing.T) {
	o := opts()
	o.Layout = LayoutGroup
	out := renderWith(t, sample(), o)
	if !strings.Contains(out, "── //user@nas/share ") {
		t.Errorf("network source was shortened:\n%s", out)
	}
}

func TestGroupFallsBackToAsciiRuleUnderWide(t *testing.T) {
	o := opts()
	o.Layout = LayoutGroup
	o.AmbiguousWidth = textwidth.Wide
	out := renderWith(t, sample(), o)
	if strings.Contains(out, "─") {
		t.Errorf("wide policy still drew box-drawing glyphs:\n%s", out)
	}
	if !strings.Contains(out, "-- disk3 ----") {
		t.Errorf("want an ascii rule:\n%s", out)
	}
	// An explicit style still wins, as it does for the box layout.
	o.BoxStyle = BoxUnicode
	if out := renderWith(t, sample(), o); !strings.Contains(out, "─") {
		t.Errorf("explicit unicode style ignored:\n%s", out)
	}
}

func TestNewLayoutsIgnoreColumnSelection(t *testing.T) {
	for _, l := range []Layout{LayoutCompact, LayoutGroup} {
		base := opts()
		base.Layout = l
		narrowed := base
		narrowed.Columns = []Column{ColSource}
		if a, b := renderWith(t, sample(), base), renderWith(t, sample(), narrowed); a != b {
			t.Errorf("%s honoured --columns:\n%s\nvs\n%s", l, a, b)
		}
	}
}

func TestNewLayoutsRespectTheFormatter(t *testing.T) {
	for _, l := range []Layout{LayoutCompact, LayoutGroup} {
		o := opts()
		o.Layout = l
		o.Formatter = units.Formatter{Mode: units.SI}
		out := renderWith(t, []mountinfo.Mount{fixed("/dev/a", "/a", 1000, 0)}, o)
		if !strings.Contains(out, "1k free") {
			t.Errorf("%s ignored --si:\n%s", l, out)
		}
	}
}

func TestNewLayoutsStayDistinguishableWithoutColour(t *testing.T) {
	// Colour reinforces, never carries (DESIGN.md): a 5% and a 97% row must
	// differ in the bytes themselves.
	mounts := []mountinfo.Mount{
		fixed("/dev/a", "/a", 100*gi, 5*gi),
		fixed("/dev/a", "/b", 100*gi, 97*gi),
	}
	for _, l := range []Layout{LayoutCompact, LayoutGroup} {
		o := opts()
		o.Layout = l
		o.Color = false
		ls := lines(renderWith(t, mounts, o))
		rows := ls[len(ls)-2:]
		a, b := rows[0], rows[1]
		if strings.Contains(a, "\x1b") || strings.Contains(b, "\x1b") {
			t.Errorf("%s emitted escapes with Color off", l)
		}
		// Compare with the mount points blanked, so the difference has to
		// come from the bar or the figures and not from the labels.
		if strings.ReplaceAll(a, "/a", "") == strings.ReplaceAll(b, "/b", "") {
			t.Errorf("%s: 5%% and 97%% rows render identically:\n%s", l, strings.Join(ls, "\n"))
		}
		if !strings.Contains(a, "█") || !strings.Contains(a, "▒") {
			t.Errorf("%s: bar lost a glyph class: %q", l, a)
		}
	}
}

func TestNewLayoutsLeaveNoTrailingWhitespace(t *testing.T) {
	for _, l := range []Layout{LayoutCompact, LayoutGroup} {
		for _, color := range []bool{false, true} {
			o := opts()
			o.Layout = l
			o.Color = color
			o.Theme, _ = LookupTheme("ansi")
			o.Total = true
			out := renderWith(t, sample(), o)
			for _, ln := range lines(out) {
				if strings.HasSuffix(stripANSI(ln), " ") || strings.HasSuffix(ln, " ") {
					t.Errorf("%s color=%v: trailing whitespace on %q", l, color, ln)
				}
			}
			if color && !strings.Contains(out, "\x1b[") {
				t.Errorf("%s: colour on but nothing coloured", l)
			}
		}
	}
}

func TestNewLayoutsAlignDecomposedMountPoints(t *testing.T) {
	// APFS stores names in NFD: "Cafe" + U+0301 is 5 runes and 4 cells.
	// Group pads the mount column, so a rune count would skew the bars.
	nfd := "/Volumes/Café"
	mounts := []mountinfo.Mount{
		fixed("/dev/a", nfd, 100*gi, 50*gi),
		fixed("/dev/a", "/Volumes/Cafex", 100*gi, 50*gi),
	}
	o := opts()
	o.Layout = LayoutGroup
	m := textwidth.New(o.AmbiguousWidth)
	ls := lines(renderWith(t, mounts, o))
	col := func(l string) int { return m.StringWidth(l[:strings.Index(l, "█")]) }
	if col(ls[1]) != col(ls[2]) {
		t.Errorf("decomposed mount point skewed the bar:\n%s", strings.Join(ls, "\n"))
	}
}

func TestGroupIgnoresTotal(t *testing.T) {
	o := opts()
	o.Layout = LayoutGroup
	plain := renderWith(t, sample(), o)
	o.Total = true
	if got := renderWith(t, sample(), o); got != plain || strings.Contains(got, "total") {
		t.Errorf("group layout grew a total:\n%s", got)
	}
}

func TestGroupKeyPrefersTheContainer(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    mountinfo.Mount
		want string
	}{
		{
			"container wins over the slice's device node",
			mountinfo.Mount{Source: "/dev/disk3s1s1", Container: "disk3"},
			"disk3",
		},
		{
			"no container falls back to the device node",
			mountinfo.Mount{Source: "/dev/disk8s2"},
			"disk8s2",
		},
		{
			"no container and a network source keeps the whole string",
			mountinfo.Mount{Source: "//user@nas/share"},
			"//user@nas/share",
		},
	} {
		if got := groupKey(tc.m); got != tc.want {
			t.Errorf("%s: groupKey = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestGroupPutsOneContainersVolumesInOneSection(t *testing.T) {
	// The case the layout exists for: --no-collapse shows each slice of a
	// container separately, and they belong under one heading. Keying on the
	// device node would scatter them into a section each.
	mounts := []mountinfo.Mount{
		{Source: "/dev/disk3s1s1", MountPoint: "/", FSType: "apfs", Container: "disk3",
			Total: 100, Used: 40, Free: 60},
		{Source: "/dev/disk3s5", MountPoint: "/System/Volumes/Data", FSType: "apfs", Container: "disk3",
			Total: 100, Used: 40, Free: 60},
		{Source: "/dev/disk8s2", MountPoint: "/Volumes/blue", FSType: "hfs",
			Total: 100, Used: 10, Free: 90},
	}
	var buf bytes.Buffer
	o := opts()
	o.Color = false
	if err := Group(&buf, mounts, o); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	var rules []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "──") || strings.HasPrefix(l, "--") {
			rules = append(rules, l)
		}
	}
	if len(rules) != 2 {
		t.Fatalf("want 2 sections (disk3, disk8s2), got %d:\n%s", len(rules), out)
	}
	if !strings.Contains(rules[0], "disk3 ") || strings.Contains(rules[0], "disk3s") {
		t.Errorf("first section is not the container: %q", rules[0])
	}
	if !strings.Contains(rules[1], "disk8s2") {
		t.Errorf("second section is not the uncontained device: %q", rules[1])
	}
}

func TestGroupCapsTheMountColumn(t *testing.T) {
	// One very long mount point must not pad every other row. `dfx -a
	// --layout group` turns up a 90-character .timemachine path, and an
	// uncapped global width indents everything else by eighty columns.
	long := "/Volumes/.timemachine/D1F66383-71FF-4F15-9A41-A90C0EDF9DDE/2026-06-20-162031.backup"
	mounts := []mountinfo.Mount{
		{Source: "/dev/disk1", MountPoint: "/a", FSType: "apfs", Total: 100, Used: 50, Free: 50},
		{Source: "/dev/disk2", MountPoint: long, FSType: "apfs", Total: 100, Used: 50, Free: 50},
	}
	var buf bytes.Buffer
	o := opts()
	o.Color = false
	if err := Group(&buf, mounts, o); err != nil {
		t.Fatal(err)
	}
	var short string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, " /a ") {
			short = l
		}
	}
	if short == "" {
		t.Fatalf("did not find the /a row:\n%s", buf.String())
	}
	// The bar must start within the cap, not out at the outlier's width.
	i := strings.IndexAny(short, "█▒")
	if i < 0 {
		t.Fatalf("no bar on the /a row: %q", short)
	}
	if col, want := len([]rune(short[:i])), groupIndent+groupMountCap+2; col > want {
		t.Errorf("bar starts at column %d, cap allows %d: %q", col, want, short)
	}
}

func TestGroupAlignsMountPointsUnderTheCap(t *testing.T) {
	// Below the cap the column is still measured across every section, so
	// bars start in the same place on a machine whose sections hold one row
	// each -- which is what APFS collapsing produces.
	mounts := []mountinfo.Mount{
		{Source: "/dev/disk1", MountPoint: "/a", FSType: "apfs", Total: 100, Used: 50, Free: 50},
		{Source: "/dev/disk2", MountPoint: "/Volumes/much_longer", FSType: "apfs", Total: 100, Used: 50, Free: 50},
	}
	var buf bytes.Buffer
	o := opts()
	o.Color = false
	if err := Group(&buf, mounts, o); err != nil {
		t.Fatal(err)
	}
	var cols []int
	for _, l := range strings.Split(buf.String(), "\n") {
		if i := strings.IndexAny(l, "█▒"); i >= 0 {
			cols = append(cols, len([]rune(l[:i])))
		}
	}
	if len(cols) != 2 {
		t.Fatalf("want 2 bar rows, got %d:\n%s", len(cols), buf.String())
	}
	if cols[0] != cols[1] {
		t.Errorf("bars start at columns %d and %d, want equal:\n%s", cols[0], cols[1], buf.String())
	}
}

func TestNoBarHidesTheBarInTheFixedShapeLayouts(t *testing.T) {
	// --no-bar works by dropping the bar column, which these layouts do not
	// read, so they honour Options.NoBar instead. Ignoring a flag someone
	// typed is a bug, not a documented property.
	for name, fn := range map[string]func(io.Writer, []mountinfo.Mount, Options) error{
		"compact": Compact,
		"group":   Group,
	} {
		var buf bytes.Buffer
		o := opts()
		o.Color = false
		o.NoBar = true
		if err := fn(&buf, sample(), o); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, glyph := range []string{"█", "▒", "#"} {
			if strings.Contains(out, glyph) {
				t.Errorf("%s: --no-bar left bar glyph %q:\n%s", name, glyph, out)
			}
		}
		if !strings.Contains(out, "%") {
			t.Errorf("%s: --no-bar also removed the percentage:\n%s", name, out)
		}
		for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if strings.HasSuffix(l, " ") {
				t.Errorf("%s: trailing whitespace with --no-bar: %q", name, l)
			}
		}
	}
}
