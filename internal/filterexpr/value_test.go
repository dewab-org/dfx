package filterexpr

import (
	"strings"
	"testing"
)

func TestFractionAbove100PercentIsRejected(t *testing.T) {
	// `use > 150%` used to parse and then match nothing, which looks exactly
	// like a disk that is not that full: an empty table reads as a fact about
	// the machine when it is really a fact about the expression.
	for _, expr := range []string{"use > 150%", "iuse > 200%", "use < 101%"} {
		_, err := Parse(expr)
		if err == nil {
			t.Errorf("%q was accepted, but no capacity can exceed 100%%", expr)
			continue
		}
		if !strings.Contains(err.Error(), "100%") {
			t.Errorf("%q: error does not explain the bound: %v", expr, err)
		}
	}

	// 100% itself stays: a full disk is real and `use >= 100%` is a
	// reasonable question. So is every ordinary fraction.
	for _, expr := range []string{"use >= 100%", "use > 99.9%", "use > 0.9", "use > 1.0", "iuse >= 100%"} {
		if _, err := Parse(expr); err != nil {
			t.Errorf("%q should parse: %v", expr, err)
		}
	}
}
