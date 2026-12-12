package textwidth

import (
	"strings"
	"testing"
)

func TestParsePolicy(t *testing.T) {
	for in, want := range map[string]Policy{
		"": Auto, "auto": Auto, "NARROW": Narrow, " wide ": Wide, "Wide": Wide,
	} {
		got, err := ParsePolicy(in)
		if err != nil || got != want {
			t.Errorf("ParsePolicy(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	// A typo must be an error, not a silent fall back to auto.
	for _, in := range []string{"double", "1", "narow"} {
		if _, err := ParsePolicy(in); err == nil {
			t.Errorf("ParsePolicy(%q) accepted", in)
		}
	}
	// String must round-trip through ParsePolicy, since it is used in help.
	for _, p := range []Policy{Auto, Narrow, Wide} {
		if got, err := ParsePolicy(p.String()); err != nil || got != p {
			t.Errorf("round trip of %v = %v, %v", p, got, err)
		}
	}
}

func TestStringWidth(t *testing.T) {
	tests := []struct {
		name         string
		in           string
		narrow, wide int
	}{
		// Ambiguous glyphs are the reason the policy exists: the blocks bar uses them.
		{"ambiguous block", "█", 1, 2},
		{"ambiguous dot", "●", 1, 2},
		// These styles were added because their glyphs are Narrow, so they
		// stay one cell wide under either policy.
		{"narrow braille", "⣿", 1, 1},
		{"narrow pip", "▮", 1, 1},
		{"ascii", "abc", 3, 3},
		// macOS APFS stores filenames in NFD, so this is a live case: 14
		// runes, 13 cells. A rune count misaligns every such volume name.
		{"NFD volume name", "/Volumes/Café", 13, 13},
		// Genuinely wide characters are two cells whatever the policy.
		{"CJK", "漢", 2, 2},
	}
	for _, tt := range tests {
		if got := New(Narrow).StringWidth(tt.in); got != tt.narrow {
			t.Errorf("%s: narrow width %d, want %d", tt.name, got, tt.narrow)
		}
		if got := New(Wide).StringWidth(tt.in); got != tt.wide {
			t.Errorf("%s: wide width %d, want %d", tt.name, got, tt.wide)
		}
	}

	// The NFD case must really be 14 runes, or the test proves nothing.
	if n := len([]rune("/Volumes/Café")); n != 14 {
		t.Errorf("fixture has %d runes, want 14", n)
	}
}

func TestZeroMeasurerWorks(t *testing.T) {
	// A zero-value Measurer must not panic; Options{} zero values rely on it.
	var m Measurer
	if got := m.StringWidth("abc"); got != 3 {
		t.Errorf("zero Measurer width = %d, want 3", got)
	}
}

func TestUnknownPolicyErrorNamesEveryPolicy(t *testing.T) {
	// The message used to carry a hardcoded "auto, narrow, wide" while the
	// names lived in PolicyNames. Both now come from the one list.
	_, err := ParsePolicy("definitely-not-a-policy")
	if err == nil {
		t.Fatal("a bogus policy was accepted")
	}
	for _, name := range PolicyNames() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %q: %v", name, err)
		}
	}
}
