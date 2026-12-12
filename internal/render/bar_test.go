package render

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dewab-org/dfx/internal/mountinfo"
	"github.com/dewab-org/dfx/internal/units"
)

func TestBarWidthIsExact(t *testing.T) {
	// The bar sits in a table column, so every bar of a given width must
	// occupy exactly that many cells whatever the fraction. Every glyph used
	// is single-width, so counting runes is counting cells.
	for _, style := range []BarStyle{BarBlocks, BarSmooth, BarDots, BarAscii} {
		for _, width := range []int{1, 2, 5, 10, 20, 100} {
			for _, frac := range []float64{0, 0.001, 0.049, 0.5, 0.93, 0.999, 1} {
				got := Bar(frac, style, width)
				if n := utf8.RuneCountInString(got); n != width {
					t.Errorf("Bar(%v, %s, %d) = %q: %d cells, want %d",
						frac, style, width, got, n, width)
				}
			}
		}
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
	for _, style := range []BarStyle{BarBlocks, BarSmooth, BarDots, BarAscii} {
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

func TestBarSmoothDistinguishesNearbyValues(t *testing.T) {
	// The reason the smooth style exists: a ten-cell bar of whole blocks
	// cannot tell 91% from 94%.
	a := Bar(0.91, BarSmooth, 10)
	b := Bar(0.94, BarSmooth, 10)
	if a == b {
		t.Errorf("smooth bar renders 91%% and 94%% identically as %q", a)
	}

	coarse := Bar(0.91, BarBlocks, 10) == Bar(0.94, BarBlocks, 10)
	if !coarse {
		t.Error("precondition: whole-block bars were expected to collide here")
	}
}

func TestBarZeroWidthIsEmpty(t *testing.T) {
	if got := Bar(0.5, BarSmooth, 0); got != "" {
		t.Errorf("Bar(width 0) = %q, want empty", got)
	}
	if got := Bar(0.5, BarSmooth, -3); got != "" {
		t.Errorf("Bar(negative width) = %q, want empty", got)
	}
}

func TestBarUnknownStyleFallsBackToDefault(t *testing.T) {
	if got, want := Bar(0.5, BarStyle("nope"), 10), Bar(0.5, DefaultBarStyle, 10); got != want {
		t.Errorf("unknown style = %q, want the default %q", got, want)
	}
}

func TestParseBarStyle(t *testing.T) {
	for _, name := range []string{"blocks", "smooth", "dots", "ascii", "ASCII", " dots "} {
		if _, err := ParseBarStyle(name); err != nil {
			t.Errorf("ParseBarStyle(%q): %v", name, err)
		}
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

func TestDefaultColumnsIncludeTypeAndBar(t *testing.T) {
	var hasType, hasBar bool
	for _, c := range DefaultColumns {
		switch c {
		case ColType:
			hasType = true
		case ColBar:
			hasBar = true
		}
	}
	if !hasType {
		t.Error("default view does not include the filesystem type")
	}
	if !hasBar {
		t.Error("default view does not include the usage graph")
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
	o.BarStyle = BarSmooth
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
