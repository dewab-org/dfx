package render

import (
	"strings"
	"testing"
)

// TestUnknownValueErrorsNameEveryValidValue is a guard against a whole class
// of small cruelty: an error that says a value is wrong without saying what
// would be right. Several of these messages used to carry a hardcoded list,
// which meant the list could silently fall behind the thing it described --
// --box-style said "ascii, unicode" from a literal while the styles came from
// a map. Each now renders from the same Names() helper the completion uses,
// and this asserts the message really does contain every one of them.
func TestUnknownValueErrorsNameEveryValidValue(t *testing.T) {
	for _, tc := range []struct {
		flag  string
		names []string
		parse func(string) error
	}{
		{"--layout", LayoutNames(), func(s string) error {
			_, err := ParseLayout(s)
			return err
		}},
		{"--box-style", BoxStyleNames(), func(s string) error {
			_, err := ParseBoxStyle(s)
			return err
		}},
		{"--bar-style", BarStyleNames(), func(s string) error {
			_, err := ParseBarStyle(s)
			return err
		}},
		{"--theme", ThemeNames(), func(s string) error {
			_, err := LookupTheme(s)
			return err
		}},
		{"--columns", ColumnNames(), func(s string) error {
			_, err := ParseColumns(s, DefaultColumns)
			return err
		}},
	} {
		err := tc.parse("definitely-not-a-valid-value")
		if err == nil {
			t.Errorf("%s: a bogus value was accepted", tc.flag)
			continue
		}
		for _, name := range tc.names {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("%s error does not name %q, so the reader cannot tell what to write instead: %v",
					tc.flag, name, err)
			}
		}
	}
}
