// Package textwidth measures how many terminal cells a string occupies.
//
// A rune count is not a width. Combining marks occupy no cell of their own
// (macOS APFS stores filenames decomposed, so "Café" arrives as 5 runes in 4
// cells), and East-Asian-Width Ambiguous characters such as the block
// elements are one cell in most terminals but two in others, depending on a
// terminal setting or the user's locale. Only the terminal knows which, so the
// caller chooses a Policy.
package textwidth

import (
	"fmt"
	"strings"

	"github.com/mattn/go-runewidth"
)

// Policy decides how East-Asian-Width Ambiguous characters are measured.
type Policy int

// The available policies.
const (
	// Auto follows the locale, as runewidth detects it. It is the zero value.
	Auto Policy = iota
	// Narrow measures Ambiguous characters as one cell.
	Narrow
	// Wide measures Ambiguous characters as two cells.
	Wide
)

// ParsePolicy resolves a policy name. The empty string means Auto.
// PolicyNames lists the ambiguous-width policies, in the order they are
// documented rather than sorted: auto is the default and the other two are
// the overrides.
func PolicyNames() []string {
	return []string{"auto", "narrow", "wide"}
}

func ParsePolicy(s string) (Policy, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		return Auto, nil
	case "narrow":
		return Narrow, nil
	case "wide":
		return Wide, nil
	}
	return Auto, fmt.Errorf("unknown ambiguous-width policy %q (known: %s)",
		s, strings.Join(PolicyNames(), ", "))
}

// String returns the policy's name.
func (p Policy) String() string {
	switch p {
	case Narrow:
		return "narrow"
	case Wide:
		return "wide"
	default:
		return "auto"
	}
}

// Measurer measures strings under a fixed policy. Its zero value is not
// usable; build one with New.
type Measurer struct {
	cond *runewidth.Condition
}

// New builds a Measurer. Auto is resolved here, once, rather than per call.
//
// It uses its own runewidth.Condition rather than the package-level default,
// so that nothing here mutates global state.
func New(p Policy) Measurer {
	c := runewidth.NewCondition()
	switch p {
	case Narrow:
		c.EastAsianWidth = false
	case Wide:
		c.EastAsianWidth = true
	default:
		c.EastAsianWidth = runewidth.IsEastAsian()
	}
	return Measurer{cond: c}
}

// StringWidth returns the number of terminal cells s occupies.
func (m Measurer) StringWidth(s string) int {
	if m.cond == nil {
		return New(Auto).StringWidth(s)
	}
	return m.cond.StringWidth(s)
}

// Wide reports whether this Measurer counts Ambiguous characters as two cells,
// after Auto has been resolved.
func (m Measurer) Wide() bool {
	if m.cond == nil {
		return New(Auto).Wide()
	}
	return m.cond.EastAsianWidth
}
