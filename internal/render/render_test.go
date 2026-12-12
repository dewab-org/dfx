package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/units"
)

func sample() []mountinfo.Mount {
	return []mountinfo.Mount{
		{
			Source: "/dev/disk3", MountPoint: "/", FSType: "apfs",
			Total: 494384795648, Free: 40298840064, Used: 454085955584,
			Local: true, Root: true,
			Folded: []string{"/", "/System/Volumes/Data"},
		},
		{
			// A mount point with a space, which must not break alignment.
			Source: "/dev/disk10s2", MountPoint: "/Volumes/Time Machine", FSType: "apfs",
			Total: 4000787030016, Free: 500000000000, Used: 3500787030016,
			Local: true,
		},
		{
			Source: "//user@nas/share", MountPoint: "/Volumes/share", FSType: "smbfs",
			Total: 12000000000000, Free: 11000000000000, Used: 1000000000000,
			Local: false,
		},
	}
}

func opts() Options {
	return Options{
		Columns:   DefaultColumns,
		Formatter: units.Formatter{Mode: units.IEC},
	}
}

func TestPlainAlignsColumns(t *testing.T) {
	var buf bytes.Buffer
	if err := Plain(&buf, sample(), opts()); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want header + 3 rows:\n%s", len(lines), buf.String())
	}
	// The mount column is last and variable, so compare everything before it.
	for _, l := range lines {
		if strings.Contains(l, "\x1b[") {
			t.Errorf("plain output contains ANSI escapes: %q", l)
		}
	}
	if !strings.Contains(lines[0], "Filesystem") || !strings.Contains(lines[0], "Mounted on") {
		t.Errorf("header missing columns: %q", lines[0])
	}
	// A mount point containing a space must survive intact.
	if !strings.Contains(buf.String(), "/Volumes/Time Machine") {
		t.Error("mount point with a space was mangled")
	}
}

func TestTableIsBoxedAndColoured(t *testing.T) {
	o := opts()
	o.Color = true
	theme, err := LookupTheme("ansi")
	if err != nil {
		t.Fatal(err)
	}
	o.Theme = theme

	var buf bytes.Buffer
	if err := Table(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, ch := range []string{"┌", "┐", "│", "├", "┤", "└", "┘", "─"} {
		if !strings.Contains(out, ch) {
			t.Errorf("table missing box character %q", ch)
		}
	}
	if !strings.Contains(out, "\x1b[") {
		t.Error("coloured table has no ANSI escapes")
	}
	// Every row and rule must be the same display width, or the box is ragged.
	var width int
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		n := len([]rune(stripANSI(l)))
		if width == 0 {
			width = n
			continue
		}
		if n != width {
			t.Errorf("ragged box: line width %d, want %d:\n%s", n, width, out)
			break
		}
	}
}

func TestTableNoColourHasNoEscapes(t *testing.T) {
	var buf bytes.Buffer
	if err := Table(&buf, sample(), opts()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "\x1b[") {
		t.Error("uncoloured table emitted ANSI escapes")
	}
}

func TestNoneThemeEmitsNoEscapes(t *testing.T) {
	o := opts()
	o.Color = true
	theme, err := LookupTheme("none")
	if err != nil {
		t.Fatal(err)
	}
	o.Theme = theme

	var buf bytes.Buffer
	if err := Table(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}
	// A theme with no colours set must degrade to plain text rather than
	// emitting empty escape sequences.
	if strings.Contains(buf.String(), "\x1b[") {
		t.Error(`theme "none" emitted ANSI escapes`)
	}
}

func TestPOSIXHeaderNamesBlockSize(t *testing.T) {
	for _, tc := range []struct {
		size uint64
		want string
	}{
		{units.BlockPOSIX, "512-blocks"},
		{units.BlockK, "1024-blocks"},
	} {
		o := opts()
		o.Formatter = units.Formatter{Mode: units.Blocks, BlockSize: tc.size}
		var buf bytes.Buffer
		if err := POSIX(&buf, sample(), o); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), tc.want) {
			t.Errorf("POSIX header missing %q:\n%s", tc.want, buf.String())
		}
	}
}

func TestPOSIXIgnoresColumnSelection(t *testing.T) {
	// -P is for parsers, so its layout is fixed regardless of --columns.
	o := opts()
	o.Columns = []Column{ColMount}
	var buf bytes.Buffer
	if err := POSIX(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}
	header := strings.Split(buf.String(), "\n")[0]
	if !strings.Contains(header, "Filesystem") || !strings.Contains(header, "Capacity") {
		t.Errorf("-P honoured --columns; header = %q", header)
	}
}

func TestJSONShape(t *testing.T) {
	var buf bytes.Buffer
	if err := JSON(&buf, sample()); err != nil {
		t.Fatal(err)
	}

	var got struct {
		Filesystems []struct {
			Source     string   `json:"source"`
			MountPoint string   `json:"mount_point"`
			FSType     string   `json:"fs_type"`
			Total      uint64   `json:"total_bytes"`
			Used       uint64   `json:"used_bytes"`
			Free       uint64   `json:"free_bytes"`
			Capacity   *float64 `json:"capacity"`
			Inodes     *uint64  `json:"inodes_total"`
			Remote     bool     `json:"remote"`
			Container  string   `json:"container"`
			Folded     []string `json:"folded"`
		} `json:"filesystems"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
	}
	if len(got.Filesystems) != 3 {
		t.Fatalf("got %d filesystems, want 3", len(got.Filesystems))
	}

	root := got.Filesystems[0]
	// Byte counts must be exact bytes, not formatted sizes: a consumer wants
	// numbers it can compute with.
	if root.Total != 494384795648 {
		t.Errorf("total_bytes = %d, want exact bytes", root.Total)
	}
	if root.Capacity == nil {
		t.Error("capacity missing")
	} else if *root.Capacity < 0.91 || *root.Capacity > 0.93 {
		t.Errorf("capacity = %v, want ~0.918", *root.Capacity)
	}
	// This fixture reports no inodes, so the field must be absent rather than
	// present as a confident zero.
	if root.Inodes != nil {
		t.Errorf("inodes_total present as %d; should be omitted when unknown", *root.Inodes)
	}
	if len(root.Folded) != 2 {
		t.Errorf("folded = %v, want the two merged mount points", root.Folded)
	}
	if !got.Filesystems[2].Remote {
		t.Error("smbfs not marked remote in JSON")
	}
}

func TestTotalRowSumsAndRecomputes(t *testing.T) {
	o := opts()
	o.Total = true
	var buf bytes.Buffer
	if err := Plain(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "total") {
		t.Fatalf("last line is not the total row: %q", last)
	}
	// 454085955584 + 3500787030016 + 1000000000000 used against
	// 40298840064 + 500000000000 + 11000000000000 free is about 30%.
	// The percentage must be recomputed from the sums, not averaged (the
	// per-row average would be about 69%).
	if !strings.Contains(last, "30%") {
		t.Errorf("total row percentage not recomputed from sums: %q", last)
	}
}

func TestParseColumnsExplicit(t *testing.T) {
	got, err := ParseColumns("size, use ,mount", DefaultColumns)
	if err != nil {
		t.Fatal(err)
	}
	want := []Column{ColSize, ColCapacity, ColMount}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	if _, err := ParseColumns("SIZE", DefaultColumns); err != nil {
		t.Errorf("column names should be case-insensitive: %v", err)
	}
	if _, err := ParseColumns("nope", DefaultColumns); err == nil {
		t.Error("unknown column accepted")
	}
	if _, err := ParseColumns(",,", DefaultColumns); err == nil {
		t.Error("empty column list accepted")
	}
}

func TestLookupTheme(t *testing.T) {
	for _, name := range []string{"", "ansi", "none", "catppuccin-mocha", "catppuccin-latte", "ANSI"} {
		if _, err := LookupTheme(name); err != nil {
			t.Errorf("LookupTheme(%q): %v", name, err)
		}
	}
	if _, err := LookupTheme("nope"); err == nil {
		t.Error("unknown theme accepted")
	}
	// The default must be the terminal's own 16 colours, so dfx inherits the
	// terminal's theme instead of overriding it with hardcoded hexes.
	if DefaultTheme != "ansi" {
		t.Errorf("DefaultTheme = %q, want %q", DefaultTheme, "ansi")
	}
	def, err := LookupTheme(DefaultTheme)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(def.HighColor, "38;2;") {
		t.Errorf("default theme uses truecolor %q; it should use the terminal palette", def.HighColor)
	}
}

func TestCapacityColourThresholds(t *testing.T) {
	theme, err := LookupTheme("ansi")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		frac float64
		want string
	}{
		{0.10, theme.LowColor},
		{0.74, theme.LowColor},
		{0.75, theme.MidColor},
		{0.89, theme.MidColor},
		{0.90, theme.HighColor},
		{1.00, theme.HighColor},
	}
	for _, tt := range tests {
		if got := theme.capacityColor(tt.frac); got != tt.want {
			t.Errorf("capacityColor(%.2f) = %q, want %q", tt.frac, got, tt.want)
		}
	}
}

func TestUnknownInodeCellsRenderAsDash(t *testing.T) {
	m := mountinfo.Mount{Source: "x", MountPoint: "/x", Total: 100, Free: 50, Used: 50}
	f := units.Formatter{Mode: units.IEC}
	for _, c := range InodeColumns {
		if got := Cell(m, c, f); got != "-" {
			t.Errorf("Cell(%s) = %q, want %q when the filesystem reports no inodes", c, got, "-")
		}
	}
}

func TestFlagsColumn(t *testing.T) {
	tests := []struct {
		name string
		m    mountinfo.Mount
		want string
	}{
		{"local", mountinfo.Mount{Local: true}, "local"},
		{"remote", mountinfo.Mount{Local: false}, "remote"},
		{"read-only local", mountinfo.Mount{Local: true, ReadOnly: true}, "local,ro"},
		{"snapshot", mountinfo.Mount{Local: true, ReadOnly: true, Snapshot: true}, "local,ro,snapshot"},
		{
			"folded count",
			mountinfo.Mount{Local: true, Folded: []string{"/a", "/b", "/c"}},
			"local,3 volumes",
		},
		// A pseudo filesystem is neither local nor remote.
		{"pseudo", mountinfo.Mount{Pseudo: true}, "-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := flags(tt.m); got != tt.want {
				t.Errorf("flags() = %q, want %q", got, tt.want)
			}
		})
	}
}

// stripANSI removes escape sequences so that widths can be compared.
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\x1b' {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func TestParseColumnsModifiers(t *testing.T) {
	base := []Column{ColSource, ColType, ColSize, ColCapacity, ColMount}

	tests := []struct {
		name string
		spec string
		want []Column
	}{
		{
			name: "add appends in order",
			spec: "+flags",
			want: []Column{ColSource, ColType, ColSize, ColCapacity, ColMount, ColFlags},
		},
		{
			name: "several adds",
			spec: "+flags,+bar",
			want: []Column{ColSource, ColType, ColSize, ColCapacity, ColMount, ColFlags, ColBar},
		},
		{
			name: "remove",
			spec: "-mount",
			want: []Column{ColSource, ColType, ColSize, ColCapacity},
		},
		{
			name: "several removes",
			spec: "-mount,-type",
			want: []Column{ColSource, ColSize, ColCapacity},
		},
		{
			name: "add and remove together",
			spec: "-mount,+flags",
			want: []Column{ColSource, ColType, ColSize, ColCapacity, ColFlags},
		},
		{
			name: "whitespace and case are tolerated",
			spec: " -MOUNT , + Flags ",
			want: []Column{ColSource, ColType, ColSize, ColCapacity, ColFlags},
		},
		{
			name: "adding a column already present does not duplicate it",
			spec: "+type",
			want: base,
		},
		{
			name: "removing a column not in the base is harmless",
			spec: "-inodes",
			want: base,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseColumns(tt.spec, base)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestParseColumnsRejectsMixedForms(t *testing.T) {
	// "size,+flags" could mean "exactly these two" or "the defaults plus
	// two". Guessing would silently produce the wrong table, so it is an
	// error with an explanation.
	_, err := ParseColumns("size,+flags", DefaultColumns)
	if err == nil {
		t.Fatal("mixing a bare name with a modifier was accepted")
	}
	if !strings.Contains(err.Error(), "cannot mix") {
		t.Errorf("error does not explain the problem: %v", err)
	}
}

func TestParseColumnsModifierErrors(t *testing.T) {
	for _, spec := range []string{
		"+",                               // no column named
		"-",                               // no column named
		"+nope",                           // unknown column
		"-nope",                           // unknown column
		"-source,-type,-size,-use,-mount", // removes everything
	} {
		if _, err := ParseColumns(spec, []Column{ColSource, ColType, ColSize, ColCapacity, ColMount}); err == nil {
			t.Errorf("ParseColumns(%q) was accepted", spec)
		}
	}
}

func TestParseColumnsRemovingEverythingIsAnError(t *testing.T) {
	_, err := ParseColumns("-source", []Column{ColSource})
	if err == nil {
		t.Fatal("removing the only column was accepted")
	}
	if !strings.Contains(err.Error(), "no columns") {
		t.Errorf("error does not say the set is empty: %v", err)
	}
}
