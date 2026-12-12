package render

import (
	"fmt"
	"sort"
	"strings"

	"github.com/dewab-org/dfx/internal/mountinfo"
)

// Theme supplies the colours for table output.
//
// Colours are addressed by semantic role rather than by cell, so that a
// palette can be swapped without touching the renderer and so that a config
// file has stable names to bind to. v0.2 adds the config file; the roles are
// fixed now so that it does not change them.
type Theme struct {
	Name string

	// Role colours, as ANSI escape bodies ("1;34", "38;2;203;166;247").
	// Empty leaves the terminal's default.
	HeaderColor string
	DimColor    string
	// TrackColor paints the unfilled part of the usage bar, so an empty bar
	// reads as background rather than as data.
	TrackColor string
	// Capacity thresholds, low to high. A filesystem at or above HighAt is
	// rendered in HighColor, and so on.
	LowColor  string
	MidColor  string
	HighColor string
	MidAt     float64
	HighAt    float64
}

// ansi wraps text in an escape sequence. An empty colour is a no-op, so a
// partially specified theme degrades rather than emitting broken escapes.
func ansi(color, text string) string {
	if color == "" {
		return text
	}
	return "\x1b[" + color + "m" + text + "\x1b[0m"
}

// Header colours a heading cell.
func (t Theme) Header(text string) string { return ansi(t.HeaderColor, text) }

// Cell colours a body cell according to its column and the filesystem's
// state. Only the capacity column is colour-coded by value; colouring every
// number makes a table harder to read, not easier.
func (t Theme) Cell(c Column, m mountinfo.Mount, text string) string {
	switch c {
	case ColCapacity:
		if m.Used+m.Free == 0 {
			return ansi(t.DimColor, text)
		}
		return ansi(t.capacityColor(m.Capacity()), text)
	case ColICap:
		if !m.HasInodes() {
			return ansi(t.DimColor, text)
		}
		return ansi(t.capacityColor(m.InodeCapacity()), text)
	case ColBar:
		// Coloured by barCell, which paints the filled and unfilled parts
		// separately; wrapping it again here would nest escapes.
		return text
	case ColFlags, ColType:
		return ansi(t.DimColor, text)
	case ColSource:
		if m.ReadOnly || m.Snapshot {
			return ansi(t.DimColor, text)
		}
	}
	return text
}

func (t Theme) capacityColor(frac float64) string {
	switch {
	case t.HighAt > 0 && frac >= t.HighAt:
		return t.HighColor
	case t.MidAt > 0 && frac >= t.MidAt:
		return t.MidColor
	default:
		return t.LowColor
	}
}

// themes are the palettes shipped in-tree.
//
// The default is "ansi": the terminal's own 16 colours, so dfx inherits
// whatever the terminal is already themed as. Shipping a truecolor palette as
// the default would be wrong on every machine but the author's — it would
// override a carefully themed terminal with hardcoded hexes, which is exactly
// dysk's problem.
var themes = map[string]Theme{
	"ansi": {
		Name:        "ansi",
		HeaderColor: "1",
		DimColor:    "2",
		TrackColor:  "2",
		LowColor:    "32",
		MidColor:    "33",
		HighColor:   "31",
		MidAt:       0.75,
		HighAt:      0.90,
	},
	"none": {Name: "none"},
	"catppuccin-mocha": {
		Name:        "catppuccin-mocha",
		HeaderColor: "38;2;203;166;247", // mauve
		DimColor:    "38;2;108;112;134", // overlay0
		TrackColor:  "38;2;69;71;90",    // surface1
		LowColor:    "38;2;166;227;161", // green
		MidColor:    "38;2;249;226;175", // yellow
		HighColor:   "38;2;243;139;168", // red
		MidAt:       0.75,
		HighAt:      0.90,
	},
	"catppuccin-latte": {
		Name:        "catppuccin-latte",
		HeaderColor: "38;2;136;57;239",
		DimColor:    "38;2;156;160;176",
		TrackColor:  "38;2;204;208;218",
		LowColor:    "38;2;64;160;43",
		MidColor:    "38;2;223;142;29",
		HighColor:   "38;2;210;15;57",
		MidAt:       0.75,
		HighAt:      0.90,
	},
}

// DefaultTheme is the palette used when none is requested.
const DefaultTheme = "ansi"

// LookupTheme resolves a theme by name.
func LookupTheme(name string) (Theme, error) {
	if name == "" {
		name = DefaultTheme
	}
	t, ok := themes[strings.ToLower(name)]
	if !ok {
		return Theme{}, fmt.Errorf("unknown theme %q (known: %s)", name, KnownThemes())
	}
	return t, nil
}

// KnownThemes lists the shipped palettes for help and error messages.
func KnownThemes() string {
	return strings.Join(ThemeNames(), ", ")
}

// ThemeNames lists the built-in themes, sorted. Themes defined in the config
// file are not here; completion adds those from the loaded config.
func ThemeNames() []string {
	names := make([]string, 0, len(themes))
	for n := range themes {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Registry resolves theme names, consulting user-defined themes before the
// shipped ones so a config file can override a built-in palette by name.
//
// It is a type rather than a package-level map so that loading a config never
// mutates global state: two Registries can coexist, which is what makes the
// precedence tests straightforward.
type Registry struct {
	custom map[string]Theme
}

// NewRegistry builds a registry from user-defined themes. A nil or empty map
// yields a registry serving only the shipped palettes.
func NewRegistry(custom map[string]Theme) Registry {
	return Registry{custom: custom}
}

// Lookup resolves a theme by name, preferring user-defined themes.
func (r Registry) Lookup(name string) (Theme, error) {
	if name == "" {
		name = DefaultTheme
	}
	key := strings.ToLower(name)
	if t, ok := r.custom[key]; ok {
		return t, nil
	}
	if t, ok := themes[key]; ok {
		return t, nil
	}
	return Theme{}, fmt.Errorf("unknown theme %q (known: %s)", name, r.Known())
}

// Known lists every available theme name, user-defined and shipped.
func (r Registry) Known() string {
	seen := map[string]bool{}
	names := make([]string, 0, len(themes)+len(r.custom))
	for n := range themes {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for n := range r.custom {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}
