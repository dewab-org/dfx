package config

import (
	"strings"
	"testing"
)

func TestColorSpecParse(t *testing.T) {
	tests := []struct {
		spec string
		want string
	}{
		// Empty and explicit defaults emit nothing, so the renderer can skip
		// the escape entirely rather than emitting one that sets nothing.
		{"", ""},
		{"   ", ""},
		{"default", ""},
		{"none", ""},

		// Named terminal colours, which follow the terminal's own theme.
		{"red", "31"},
		{"green", "32"},
		{"white", "37"},
		{"black", "30"},
		{"bright-black", "90"},
		{"bright-red", "91"},
		{"bright-white", "97"},

		// Case is irrelevant.
		{"RED", "31"},
		{"Bright-Blue", "94"},

		// 256-colour indices.
		{"0", "38;5;0"},
		{"141", "38;5;141"},
		{"255", "38;5;255"},

		// 24-bit hex, long and short form.
		{"#cba6f7", "38;2;203;166;247"},
		{"#000000", "38;2;0;0;0"},
		{"#ffffff", "38;2;255;255;255"},
		{"#abc", "38;2;170;187;204"},
		{"#FFF", "38;2;255;255;255"},

		// Attributes, alone and combined with a colour.
		{"bold", "1"},
		{"dim", "2"},
		{"underline", "4"},
		{"bold #cba6f7", "1;38;2;203;166;247"},
		{"bold red", "1;31"},
		{"bold underline 196", "1;4;38;5;196"},
		// An attribute with an explicit default keeps the attribute.
		{"bold default", "1"},
	}
	for _, tt := range tests {
		got, err := ColorSpec(tt.spec).Parse()
		if err != nil {
			t.Errorf("Parse(%q): %v", tt.spec, err)
			continue
		}
		if got != tt.want {
			t.Errorf("Parse(%q) = %q, want %q", tt.spec, got, tt.want)
		}
	}
}

func TestColorSpecParseErrors(t *testing.T) {
	tests := []struct {
		name string
		spec string
	}{
		{"unknown name", "mauve"},
		{"unknown bright name", "bright-mauve"},
		{"index above range", "256"},
		{"negative index", "-1"},
		{"hex wrong length", "#abcd"},
		{"hex one digit", "#a"},
		{"hex not hex", "#gggggg"},
		{"two colours", "red blue"},
		{"two colours hex", "#cba6f7 #a6e3a1"},
		{"colour then default", "red default"},
		{"garbage", "!!"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := ColorSpec(tt.spec).Parse(); err == nil {
				t.Errorf("Parse(%q) = %q, want an error", tt.spec, got)
			}
		})
	}
}

func TestParseHexShorthandMatchesLongForm(t *testing.T) {
	// #abc must expand to #aabbcc exactly, not to #a0b0c0.
	short, err := ColorSpec("#abc").Parse()
	if err != nil {
		t.Fatal(err)
	}
	long, err := ColorSpec("#aabbcc").Parse()
	if err != nil {
		t.Fatal(err)
	}
	if short != long {
		t.Errorf("#abc = %q but #aabbcc = %q", short, long)
	}
}

func TestUnrecognisedTokenErrorNamesColoursAndAttributes(t *testing.T) {
	// A typo'd attribute reaches the same error as a typo'd colour, so the
	// message has to name both. It used to say "a colour name" without
	// listing any, and never mentioned attributes at all -- which sent
	// anyone who had mistyped "bold" looking in the wrong place.
	_, err := ColorSpec("bolld").Parse()
	if err == nil {
		t.Fatal("a bogus token was accepted")
	}
	for _, name := range append(ColorNames(), AttributeNames()...) {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %q: %v", name, err)
		}
	}

	// The bright- path has its own error, which must still name the colours.
	_, err = ColorSpec("bright-purple").Parse()
	if err == nil {
		t.Fatal("bright-purple was accepted")
	}
	for _, name := range ColorNames() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("bright- error does not name %q: %v", name, err)
		}
	}
}
