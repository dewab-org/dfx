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
	// BarAscii uses only ASCII, for terminals and fonts that mangle the rest.
	BarAscii BarStyle = "ascii"
	// BarAsciiDot is BarAscii with a dotted track.
	BarAsciiDot BarStyle = "ascii-dot"
	// BarBraille fills with full braille cells against a dotted track. Every
	// glyph is East-Asian-Width Narrow.
	BarBraille BarStyle = "braille"
	// BarPips fills with solid against hollow rectangles. Narrow.
	BarPips BarStyle = "pips"
	// BarSquares fills with solid against hollow small squares. Narrow.
	BarSquares BarStyle = "squares"
	// BarRings fills with fisheyes against dotted circles. Narrow.
	BarRings BarStyle = "rings"
)

// DefaultBarStyle is the style used when none is requested.
const DefaultBarStyle = BarBlocks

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
	// The track is ▒ (U+2592), not ░ (U+2591): █ is East-Asian-Width
	// Ambiguous but ░ is Narrow, so the mixed pair made the bar's own display
	// width vary with its fill. Measured on a wide-ambiguous terminal, a
	// ten-glyph bar occupied 10 cells empty, 15 at 50% and 20 full. ▒ is
	// Ambiguous like █, so every glyph is the same width and the bar is
	// uniform at any fill.
	BarBlocks: {full: '█', empty: '▒'},
	BarAscii:  {full: '#', empty: '-'},
	// Braille has one partial glyph, so each cell has two sub-steps.
	BarBraille:  {full: '⣿', empty: '⠤', partial: []rune{'⡇'}},
	BarPips:     {full: '▮', empty: '▯'},
	BarSquares:  {full: '▪', empty: '▫'},
	BarRings:    {full: '◉', empty: '◌'},
	BarAsciiDot: {full: '#', empty: '.'},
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
	return strings.Join(BarStyleNames(), ", ")
}

// BarStyleNames lists the bar styles, sorted. Shell completion and the error
// messages are generated from this one list, so a new style cannot appear in
// one and be missing from the other.
func BarStyleNames() []string {
	names := make([]string, 0, len(barStyles))
	for s := range barStyles {
		names = append(names, string(s))
	}
	sort.Strings(names)
	return names
}

// Bar renders a usage graph of the given width for a fraction in [0,1].
//
// The returned string is always exactly width glyphs long. Glyph count is not
// display width: some styles use East-Asian-Width Ambiguous glyphs, which a
// terminal may draw two cells wide, so the caller pads using a measured width.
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

	// The cell divides into len(partial)+1 sub-steps: braille has one
	// partial glyph and so two steps.
	k := len(g.partial)
	total := fraction * float64(width)
	full := int(total)
	bucket := int((total - float64(full)) * float64(k+1))

	if k == 0 {
		// Without partial glyphs, round to the nearest whole cell rather than
		// truncating, so 99% of a 10-cell bar does not read as 90%.
		full = int(total + 0.5)
		bucket = 0
	}
	if full > width {
		full, bucket = width, 0
	}

	var b strings.Builder
	b.Grow(width * 4)
	for i := 0; i < full; i++ {
		b.WriteRune(g.full)
	}
	cells := full
	if bucket > 0 && cells < width {
		// Bucket 0 is "no partial glyph", so partial[bucket-1].
		if bucket > k {
			bucket = k
		}
		b.WriteRune(g.partial[bucket-1])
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
