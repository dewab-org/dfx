package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dewab-org/dfx/internal/textwidth"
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
