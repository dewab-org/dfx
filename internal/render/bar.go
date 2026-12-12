package render

import (
	"fmt"
	"sort"
	"strings"
)

// BarStyle names a usage-graph glyph set.
type BarStyle string

// The available bar styles.
const (
	// BarBlocks fills with solid blocks against a light shade.
	BarBlocks BarStyle = "blocks"
	// BarSmooth is BarBlocks with partial eighth-width blocks, so a bar of
	// modest width still distinguishes 91% from 94%.
	BarSmooth BarStyle = "smooth"
	// BarDots fills with round dots against interpuncts.
	BarDots BarStyle = "dots"
	// BarAscii uses only ASCII, for terminals and fonts that mangle the rest.
	BarAscii BarStyle = "ascii"
)

// DefaultBarStyle is the style used when none is requested.
const DefaultBarStyle = BarSmooth

// DefaultBarWidth is the bar's width in cells when none is requested.
const DefaultBarWidth = 10

// MaxBarWidth bounds the configured width. A bar is a glance-value graph, not
// a chart; past this it just pushes the useful columns off the screen.
const MaxBarWidth = 100

type barGlyphs struct {
	full    rune
	empty   rune
	partial []rune // optional, in increasing fill order
}

var barStyles = map[BarStyle]barGlyphs{
	BarBlocks: {full: '█', empty: '░'},
	BarSmooth: {
		full:    '█',
		empty:   '░',
		partial: []rune{'▏', '▎', '▍', '▌', '▋', '▊', '▉'},
	},
	BarDots:  {full: '●', empty: '·'},
	BarAscii: {full: '#', empty: '-'},
}

// ParseBarStyle resolves a style name.
func ParseBarStyle(name string) (BarStyle, error) {
	if name == "" {
		return DefaultBarStyle, nil
	}
	s := BarStyle(strings.ToLower(strings.TrimSpace(name)))
	if _, ok := barStyles[s]; !ok {
		return "", fmt.Errorf("unknown bar style %q (known: %s)", name, KnownBarStyles())
	}
	return s, nil
}

// KnownBarStyles lists the style names for help and error messages.
func KnownBarStyles() string {
	names := make([]string, 0, len(barStyles))
	for s := range barStyles {
		names = append(names, string(s))
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// Bar renders a usage graph of the given width for a fraction in [0,1].
//
// The returned string is always exactly width cells wide, so it does not
// disturb column alignment. Every glyph used is single-width.
func Bar(fraction float64, style BarStyle, width int) string {
	if width <= 0 {
		return ""
	}
	g, ok := barStyles[style]
	if !ok {
		g = barStyles[DefaultBarStyle]
	}

	switch {
	case fraction < 0:
		fraction = 0
	case fraction > 1:
		fraction = 1
	}

	// Work in eighths so partial glyphs are available when the style has them.
	const subCells = 8
	total := fraction * float64(width)
	full := int(total)
	remainder := int((total - float64(full)) * subCells)

	if len(g.partial) == 0 {
		// Without partial glyphs, round to the nearest whole cell rather than
		// truncating, so 99% of a 10-cell bar does not read as 90%.
		full = int(total + 0.5)
		remainder = 0
	}
	if full > width {
		full, remainder = width, 0
	}

	var b strings.Builder
	b.Grow(width * 4)
	for i := 0; i < full; i++ {
		b.WriteRune(g.full)
	}
	cells := full
	if remainder > 0 && cells < width {
		// partial has 7 entries for eighths 1..7.
		idx := remainder - 1
		if idx >= len(g.partial) {
			idx = len(g.partial) - 1
		}
		b.WriteRune(g.partial[idx])
		cells++
	}
	for ; cells < width; cells++ {
		b.WriteRune(g.empty)
	}
	return b.String()
}

// barCell renders the bar for one mount, colouring the filled portion by
// capacity and the remainder with the theme's track colour.
//
// The two halves are coloured separately rather than the whole string at once
// so that an unfilled bar reads as background rather than as data.
func barCell(fraction float64, known bool, style BarStyle, width int, color bool, t Theme) string {
	text := Bar(fraction, style, width)
	if !color || width <= 0 {
		return text
	}
	if !known {
		return ansi(t.DimColor, text)
	}

	runes := []rune(text)
	g, ok := barStyles[style]
	if !ok {
		g = barStyles[DefaultBarStyle]
	}

	// The filled run is every leading glyph that is not the empty glyph.
	split := len(runes)
	for i, r := range runes {
		if r == g.empty {
			split = i
			break
		}
	}

	filled := string(runes[:split])
	rest := string(runes[split:])

	var b strings.Builder
	if filled != "" {
		b.WriteString(ansi(t.capacityColor(fraction), filled))
	}
	if rest != "" {
		b.WriteString(ansi(t.TrackColor, rest))
	}
	return b.String()
}
