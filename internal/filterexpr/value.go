package filterexpr

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// unitScale mirrors internal/units: k M G T P are powers of 1000,
// Ki Mi Gi Ti Pi powers of 1024.
var unitScale = map[string]uint64{
	"":   1,
	"k":  1e3,
	"M":  1e6,
	"G":  1e9,
	"T":  1e12,
	"P":  1e15,
	"Ki": 1 << 10,
	"Mi": 1 << 20,
	"Gi": 1 << 30,
	"Ti": 1 << 40,
	"Pi": 1 << 50,
}

// splitNumber splits s into a leading decimal number (digits with an optional
// fractional part) and the remainder. ok is false if there is no number.
func splitNumber(s string) (num, rest string, ok bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	intDigits := i
	if i < len(s) && s[i] == '.' {
		j := i + 1
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j == i+1 && intDigits == 0 {
			return "", s, false
		}
		i = j
	}
	if i == 0 {
		return "", s, false
	}
	return s[:i], s[i:], true
}

// parseSize parses a byte count such as 1024, 1k, 1Ki or 1.5T. The arithmetic
// is exact (big.Rat), so 1.5T is 1500000000000 and not a float approximation.
func parseSize(s string) (uint64, error) {
	num, suffix, ok := splitNumber(s)
	if !ok {
		return 0, fmt.Errorf("%q is not a size: expected a number with an optional unit, such as 1024, 500M, 1.5T or 1Ki", s)
	}
	scale, ok := unitScale[suffix]
	if !ok {
		return 0, fmt.Errorf("unknown size unit %q in %q: expected k M G T P (powers of 1000) or Ki Mi Gi Ti Pi (powers of 1024)", suffix, s)
	}
	r, _ := new(big.Rat).SetString(num)
	r.Mul(r, new(big.Rat).SetUint64(scale))
	n := new(big.Int).Quo(r.Num(), r.Denom()) // truncate toward zero
	if !n.IsUint64() {
		return 0, fmt.Errorf("size %q is too large", s)
	}
	return n.Uint64(), nil
}

// parseCount parses an inode count: a plain non-negative integer.
func parseCount(s string) (uint64, error) {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a count: expected a whole number such as 1000000", s)
	}
	return n, nil
}

// parseFraction parses 90% or 0.9 into [0,1]. A bare number above 1 is an
// error rather than a guess, because use > 90 is the natural thing to type.
func parseFraction(s string) (float64, error) {
	body, pct := strings.CutSuffix(s, "%")
	num, rest, ok := splitNumber(body)
	if !ok || rest != "" {
		return 0, fmt.Errorf("%q is not a fraction: expected a percentage such as 90%% or a fraction such as 0.9", s)
	}
	r, _ := new(big.Rat).SetString(num)
	if pct {
		r.Quo(r, big.NewRat(100, 1))
	} else if r.Cmp(big.NewRat(1, 1)) > 0 {
		as := new(big.Rat).Quo(r, big.NewRat(100, 1))
		return 0, fmt.Errorf("%q is a bare number above 1, which is ambiguous: write %s%% or %s", s, num, formatRat(as))
	}
	f, _ := r.Float64() // nearest float64, identical to ParseFloat of the decimal
	return f, nil
}

func formatRat(r *big.Rat) string {
	f, _ := r.Float64()
	return strconv.FormatFloat(f, 'f', -1, 64)
}
