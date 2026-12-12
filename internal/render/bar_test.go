package render

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/textwidth"
	"github.com/dewab-org/dfx/internal/units"
)

var allBarStyles = []BarStyle{
	BarBlocks, BarAscii,
	BarAsciiDot, BarBraille, BarPips, BarSquares, BarRings,
}

func TestBarWidthIsExact(t *testing.T) {
	// The bar sits in a table column, so every bar of a given width must have
	// exactly that many glyphs whatever the fraction. For styles whose glyphs
	// are all East-Asian Narrow, that is also its display width; the others
	// vary with fill under a wide policy and are padded by Table instead.
	narrowOnly := map[BarStyle]bool{
		BarAscii: true, BarAsciiDot: true, BarBraille: true,
		BarPips: true, BarSquares: true, BarRings: true,
	}
	m := textwidth.New(textwidth.Narrow)
	for _, style := range allBarStyles {
		for _, width := range []int{1, 2, 5, 10, 20, 100} {
			for _, frac := range []float64{0, 0.001, 0.049, 0.5, 0.93, 0.999, 1} {
				got := Bar(frac, style, width)
				if n := utf8.RuneCountInString(got); n != width {
					t.Errorf("Bar(%v, %s, %d) = %q: %d glyphs, want %d",
						frac, style, width, got, n, width)
				}
				if narrowOnly[style] {
					if n := m.StringWidth(got); n != width {
						t.Errorf("Bar(%v, %s, %d) = %q: %d cells, want %d",
							frac, style, width, got, n, width)
					}
					// These styles exist to be immune to the ambiguous-width
					// setting, so a wide terminal must agree too.
					if n := textwidth.New(textwidth.Wide).StringWidth(got); n != width {
						t.Errorf("Bar(%v, %s, %d) = %q: %d cells under wide, want %d",
							frac, style, width, got, n, width)
					}
				}
			}
		}
	}
}

func TestBarBrailleHasTwoSubSteps(t *testing.T) {
	// One partial glyph means two buckets per cell. A hardcoded eight-way
	// split would map almost every remainder to the wrong glyph or none.
	if got := Bar(0.04, BarBraille, 10); got != strings.Repeat("⠤", 10) {
		t.Errorf("0.4 of a cell = %q, want no partial", got)
	}
	want := "⡇" + strings.Repeat("⠤", 9)
	if got := Bar(0.05, BarBraille, 10); got != want {
		t.Errorf("0.5 of a cell = %q, want %q", got, want)
	}
	// Binary-exact fractions, so float rounding cannot move the boundary.
	if got := Bar(0.59375, BarBraille, 4); got != "⣿⣿⠤⠤" {
		t.Errorf("2.375 cells = %q, want two full cells and no partial", got)
	}
	if got := Bar(0.625, BarBraille, 4); got != "⣿⣿⡇⠤" {
		t.Errorf("2.5 cells = %q, want two full cells and a partial", got)
	}
}

func TestBarClampsOutOfRangeFractions(t *testing.T) {
	// A filesystem reporting nonsense must not produce a ragged table.
	empty := Bar(0, BarAscii, 10)
	full := Bar(1, BarAscii, 10)

	if got := Bar(-5, BarAscii, 10); got != empty {
		t.Errorf("Bar(-5) = %q, want %q", got, empty)
	}
	if got := Bar(42, BarAscii, 10); got != full {
		t.Errorf("Bar(42) = %q, want %q", got, full)
	}
}

func TestBarZeroAndFullAreUnambiguous(t *testing.T) {
	for _, style := range allBarStyles {
		g := barStyles[style]

		if got := Bar(0, style, 8); got != strings.Repeat(string(g.empty), 8) {
			t.Errorf("Bar(0, %s) = %q, want all empty", style, got)
		}
		if got := Bar(1, style, 8); got != strings.Repeat(string(g.full), 8) {
			t.Errorf("Bar(1, %s) = %q, want all full", style, got)
		}
	}
}

func TestBarWithoutPartialGlyphsRounds(t *testing.T) {
	// Truncating would make 99% of a ten-cell bar read as 90%, which is the
	// one thing a usage graph must not do.
	if got := Bar(0.99, BarAscii, 10); got != "##########" {
		t.Errorf("Bar(0.99, ascii, 10) = %q, want a full bar", got)
	}
	if got := Bar(0.96, BarBlocks, 10); got != strings.Repeat("█", 10) {
		t.Errorf("Bar(0.96, blocks, 10) = %q, want a full bar", got)
	}
	// Rounding must not invent usage where there is almost none.
	if got := Bar(0.04, BarAscii, 10); got != "----------" {
		t.Errorf("Bar(0.04, ascii, 10) = %q, want an empty bar", got)
	}
}

func TestBarZeroWidthIsEmpty(t *testing.T) {
	if got := Bar(0.5, BarBlocks, 0); got != "" {
		t.Errorf("Bar(width 0) = %q, want empty", got)
	}
	if got := Bar(0.5, BarBlocks, -3); got != "" {
		t.Errorf("Bar(negative width) = %q, want empty", got)
	}
}

func TestBarUnknownStyleFallsBackToDefault(t *testing.T) {
	if got, want := Bar(0.5, BarStyle("nope"), 10), Bar(0.5, DefaultBarStyle, 10); got != want {
		t.Errorf("unknown style = %q, want the default %q", got, want)
	}
}

func TestParseBarStyle(t *testing.T) {
	names := []string{"ASCII", " blocks ", "ASCII-Dot"}
	for _, s := range allBarStyles {
		names = append(names, string(s))
	}
	for _, name := range names {
		if _, err := ParseBarStyle(name); err != nil {
			t.Errorf("ParseBarStyle(%q): %v", name, err)
		}
	}
	if len(allBarStyles) != 7 || len(barStyles) != 7 {
		t.Errorf("have %d styles in the table, want seven", len(barStyles))
	}
	if got, err := ParseBarStyle(""); err != nil || got != DefaultBarStyle {
		t.Errorf("ParseBarStyle(\"\") = %v, %v; want the default", got, err)
	}
	if _, err := ParseBarStyle("sparkline"); err == nil {
		t.Error("unknown bar style accepted")
	}
}

func TestBarAsciiIsPureASCII(t *testing.T) {
	// The ascii style exists for terminals and fonts that mangle box drawing,
	// so it must not smuggle in a multi-byte glyph.
	got := Bar(0.5, BarAscii, 10)
	for _, r := range got {
		if r > 127 {
			t.Errorf("ascii bar contains non-ASCII %q in %q", r, got)
		}
	}
}

func TestBarAsciiDotIsPureASCII(t *testing.T) {
	// Same promise as ascii: no multi-byte glyph smuggled into the track.
	got := Bar(0.5, BarAsciiDot, 10)
	if got != "#####....." {
		t.Errorf("Bar(0.5, ascii-dot, 10) = %q", got)
	}
	for _, r := range got {
		if r > 127 {
			t.Errorf("ascii-dot bar contains non-ASCII %q in %q", r, got)
		}
	}
}

func TestBarCellColoursFilledAndTrackSeparately(t *testing.T) {
	theme, err := LookupTheme("ansi")
	if err != nil {
		t.Fatal(err)
	}

	got := barCell(0.5, true, BarAscii, 10, true, theme)
	// Mid-range capacity, so the filled half takes the mid colour and the
	// remainder the track colour.
	if !strings.Contains(got, "\x1b["+theme.LowColor+"m") {
		t.Errorf("filled portion not coloured by capacity: %q", got)
	}
	if !strings.Contains(got, "\x1b["+theme.TrackColor+"m") {
		t.Errorf("track portion not coloured: %q", got)
	}
	if stripANSI(got) != Bar(0.5, BarAscii, 10) {
		t.Errorf("colouring changed the glyphs: %q", stripANSI(got))
	}
}

func TestBarCellUncolouredIsPlain(t *testing.T) {
	theme, _ := LookupTheme("ansi")
	got := barCell(0.5, true, BarAscii, 10, false, theme)
	if strings.Contains(got, "\x1b[") {
		t.Errorf("uncoloured bar cell emitted escapes: %q", got)
	}
}

func TestBarCellUnknownCapacityIsDim(t *testing.T) {
	theme, _ := LookupTheme("ansi")
	got := barCell(0, false, BarAscii, 10, true, theme)
	if !strings.Contains(got, "\x1b["+theme.DimColor+"m") {
		t.Errorf("a filesystem reporting nothing should render a dim bar: %q", got)
	}
}

func TestDefaultColumnsLeadWithMountAndIncludeBar(t *testing.T) {
	if DefaultColumns[0] != ColMount {
		t.Errorf("default view does not lead with the mount point: %v", DefaultColumns)
	}
	var hasBar bool
	for _, c := range DefaultColumns {
		if c == ColBar {
			hasBar = true
		}
	}
	if !hasBar {
		t.Error("default view does not include the usage graph")
	}
	// The device node and the filesystem type are deliberately not in the
	// default set; they are reachable with --columns +source,+type. Asserted
	// so that putting either back is a decision someone makes on purpose
	// rather than a default that drifts.
	for _, c := range DefaultColumns {
		if c == ColSource || c == ColType {
			t.Errorf("%s is back in the default set: %v", c, DefaultColumns)
		}
	}
}

func TestBarPrecedesCapacityInDefaults(t *testing.T) {
	// The airy layout labels the pair once, as CAPACITY over the bar, and
	// that only reads correctly when the bar comes first.
	bar, cap := -1, -1
	for i, c := range DefaultColumns {
		switch c {
		case ColBar:
			bar = i
		case ColCapacity:
			cap = i
		}
	}
	if bar < 0 || cap < 0 {
		t.Fatalf("default set lacks bar or capacity: %v", DefaultColumns)
	}
	if bar+1 != cap {
		t.Errorf("bar at %d, capacity at %d: want adjacent in that order", bar, cap)
	}
}

func TestPOSIXColumnsHaveNoBarOrType(t *testing.T) {
	// -P is for parsers: a graph is meaningless there and the column set is
	// fixed.
	for _, c := range POSIXColumns {
		if c == ColBar {
			t.Error("-P includes the usage graph")
		}
	}
}

func TestBarColumnIsNotDoubleColoured(t *testing.T) {
	// Table paints the bar via barCell; Theme.Cell must leave it alone or the
	// escapes nest and the width accounting breaks.
	theme, _ := LookupTheme("ansi")
	text := Bar(0.5, BarAscii, 10)
	if got := theme.Cell(ColBar, mountinfo.Mount{Total: 10, Used: 5, Free: 5}, text); got != text {
		t.Errorf("Theme.Cell re-coloured the bar: %q", got)
	}
}

func TestBarHeaderIsBlank(t *testing.T) {
	// A heading above a graph is noise, and the adjacent Capacity column
	// already names the quantity.
	if got := Header(ColBar, units.Formatter{}, false); got != "" {
		t.Errorf("bar header = %q, want empty", got)
	}
}

func TestTableWithBarIsNotRagged(t *testing.T) {
	o := opts()
	o.Columns = DefaultColumns
	o.Color = true
	o.BarStyle = BarBlocks
	o.BarWidth = 10
	theme, _ := LookupTheme("catppuccin-mocha")
	o.Theme = theme

	var buf strings.Builder
	if err := Table(&buf, sample(), o); err != nil {
		t.Fatal(err)
	}

	var width int
	for _, l := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		n := utf8.RuneCountInString(stripANSI(l))
		if width == 0 {
			width = n
			continue
		}
		if n != width {
			t.Fatalf("ragged box with bar: width %d, want %d\n%s", n, width, buf.String())
		}
	}
}

func TestBarBlocksWidthIsUniformUnderWide(t *testing.T) {
	// Regression: the blocks track was ░, which is East-Asian Narrow, against
	// a █ fill that is Ambiguous. Under the Wide policy the bar's own display
	// width then varied with fill (10 cells empty, 15 at half, 20 full). The
	// track is ▒, Ambiguous like █, so every glyph measures the same.
	m := textwidth.New(textwidth.Wide)
	want := m.StringWidth(Bar(0, BarBlocks, 10))
	for _, f := range []float64{0, 0.05, 0.3, 0.5, 0.77, 0.99, 1.0} {
		if got := m.StringWidth(Bar(f, BarBlocks, 10)); got != want {
			t.Errorf("Bar(%v, blocks, 10) is %d cells wide under Wide, want %d at any fill", f, got, want)
		}
	}
}
