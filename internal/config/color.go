// Package config loads dfx's configuration file and turns it into themes and
// default flag values.
package config

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ColorSpec is a colour as written in the config file: zero or more
// attributes and at most one colour, space separated.
//
//	header = "bold #cba6f7"
//	dim    = "bright-black"
//	high   = "underline 196"
//
// A colour may be a 24-bit hex literal (#rgb or #rrggbb), one of the sixteen
// ANSI names with an optional "bright-" prefix, a 256-colour index 0-255, or
// "default" for the terminal's own foreground.
type ColorSpec string

// ansiNames maps the sixteen terminal colour names to their foreground codes.
// These are deliberately the terminal's own palette rather than fixed RGB, so
// a theme written in these names follows whatever the terminal is themed as.
var ansiNames = map[string]int{
	"black": 30, "red": 31, "green": 32, "yellow": 33,
	"blue": 34, "magenta": 35, "cyan": 36, "white": 37,
}

// ColorNames lists the base colour names, sorted. Each also takes a
// "bright-" prefix, which is the sixteen the table's comment refers to.
func ColorNames() []string {
	names := make([]string, 0, len(ansiNames))
	for n := range ansiNames {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// AttributeNames lists the non-colour SGR names, sorted.
func AttributeNames() []string {
	names := make([]string, 0, len(attributes))
	for n := range attributes {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// attributes are the non-colour SGR codes a spec may carry.
var attributes = map[string]string{
	"bold":      "1",
	"dim":       "2",
	"italic":    "3",
	"underline": "4",
	"blink":     "5",
	"reverse":   "7",
	"strike":    "9",
}

// Parse converts a spec into the body of an ANSI SGR sequence, without the
// leading escape or the trailing "m". An empty spec, or one that selects only
// "default", yields an empty string, which the renderer treats as "emit no
// escape at all" rather than as an escape that sets nothing.
func (c ColorSpec) Parse() (string, error) {
	spec := strings.TrimSpace(string(c))
	if spec == "" {
		return "", nil
	}

	var (
		codes    []string
		colorSet bool
	)

	for _, tok := range strings.Fields(spec) {
		tok = strings.ToLower(tok)

		if code, ok := attributes[tok]; ok {
			codes = append(codes, code)
			continue
		}

		if tok == "default" || tok == "none" {
			// Explicitly asking for the terminal default is a colour choice,
			// so it still counts against the one-colour limit.
			if colorSet {
				return "", fmt.Errorf("more than one colour in %q", spec)
			}
			colorSet = true
			continue
		}

		code, err := parseColorToken(tok)
		if err != nil {
			return "", fmt.Errorf("in %q: %w", spec, err)
		}
		if colorSet {
			return "", fmt.Errorf("more than one colour in %q", spec)
		}
		colorSet = true
		codes = append(codes, code)
	}

	return strings.Join(codes, ";"), nil
}

func parseColorToken(tok string) (string, error) {
	// 24-bit hex.
	if rest, ok := strings.CutPrefix(tok, "#"); ok {
		r, g, b, err := parseHex(rest)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("38;2;%d;%d;%d", r, g, b), nil
	}

	// Named, with an optional bright- prefix.
	name := tok
	bright := false
	if rest, ok := strings.CutPrefix(name, "bright-"); ok {
		name, bright = rest, true
	}
	if base, ok := ansiNames[name]; ok {
		if bright {
			// Bright foregrounds are 90-97.
			return strconv.Itoa(base + 60), nil
		}
		return strconv.Itoa(base), nil
	}
	if bright {
		return "", fmt.Errorf("unknown colour name %q (known: %s, each also with a bright- prefix)",
			tok, strings.Join(ColorNames(), ", "))
	}

	// 256-colour index.
	if n, err := strconv.Atoi(tok); err == nil {
		if n < 0 || n > 255 {
			return "", fmt.Errorf("colour index %d out of range 0-255", n)
		}
		return fmt.Sprintf("38;5;%d", n), nil
	}

	// Attributes are named here too: they are valid tokens in the same spec,
	// so a typo'd "bolld" that reaches this point was never a colour at all,
	// and an error that lists only colours sends the reader the wrong way.
	return "", fmt.Errorf(
		"unrecognised colour %q: want #rrggbb, 0-255, \"default\", "+
			"a colour name (%s, each also with a bright- prefix), "+
			"or an attribute (%s)",
		tok, strings.Join(ColorNames(), ", "), strings.Join(AttributeNames(), ", "))
}

func parseHex(s string) (r, g, b int, err error) {
	switch len(s) {
	case 3:
		// #abc is shorthand for #aabbcc.
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("bad hex colour %q", "#"+s)
		}
		r = int((v>>8)&0xF) * 0x11
		g = int((v>>4)&0xF) * 0x11
		b = int(v&0xF) * 0x11
		return r, g, b, nil
	case 6:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("bad hex colour %q", "#"+s)
		}
		return int(v >> 16 & 0xFF), int(v >> 8 & 0xFF), int(v & 0xFF), nil
	default:
		return 0, 0, 0, fmt.Errorf("hex colour %q must have 3 or 6 digits", "#"+s)
	}
}
