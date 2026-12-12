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
	r, err := scaledRat(s, "size")
	if err != nil {
		return 0, err
	}
	n := new(big.Int).Quo(r.Num(), r.Denom()) // truncate toward zero
	if !n.IsUint64() {
		return 0, fmt.Errorf("size %q is too large", s)
	}
	return n.Uint64(), nil
}

// scaledRat parses a number with an optional unit suffix into an exact
// rational, so 1.5T is 1500000000000 rather than a float approximation. The
// kind names the quantity for error messages.
func scaledRat(s, kind string) (*big.Rat, error) {
	num, suffix, ok := splitNumber(s)
	if !ok {
		return nil, fmt.Errorf("%q is not a %s: expected a number with an optional unit, such as 1024, 500M, 1.5T or 1Ki", s, kind)
	}
	scale, ok := unitScale[suffix]
	if !ok {
		return nil, fmt.Errorf("unknown unit %q in %q: expected k M G T P (powers of 1000) or Ki Mi Gi Ti Pi (powers of 1024)", suffix, s)
	}
	r, _ := new(big.Rat).SetString(num)
	return r.Mul(r, new(big.Rat).SetUint64(scale)), nil
}

// parseCount parses an inode count, accepting the same unit suffixes a size
// does.
//
// One suffix rule for every numeric field, rather than an exception to look
// up: APFS reports inode totals in the hundreds of millions, so `inodes > 1M`
// is the natural thing to type and rejecting it would be a gratuitous
// surprise. The IEC forms are accepted for consistency even though 1Mi
// inodes is rarely a quantity anyone means.
func parseCount(s string) (uint64, error) {
	r, err := scaledRat(s, "count")
	if err != nil {
		return 0, err
	}
	// A count must come out whole. 1.5M inodes is 1500000 and fine; a bare
	// 1.5 is not a number of inodes at all, and truncating it to 1 would
	// accept nonsense silently. This is the domain rather than an exception
	// to the suffix rule.
	if !r.IsInt() {
		return 0, fmt.Errorf("%q is not a whole number of inodes: %s does not divide into whole inodes", s, s)
	}
	n := new(big.Int).Quo(r.Num(), r.Denom())
	if !n.IsUint64() {
		return 0, fmt.Errorf("count %q is too large", s)
	}
	return n.Uint64(), nil
}

// parseFraction parses 90% or 0.9 into [0,1]. A bare number above 1 is an
// error rather than a guess, because use > 90 is the natural thing to type.
func parseFraction(s string) (float64, error) {
	body, pct := strings.CutSuffix(s, "%")
	num, rest, ok := splitNumber(body)
	if !ok || rest != "" {
		return 0, fmt.Errorf("%q is not a fraction: expected a percentage such as 90%% or a fraction such as 0.9", s)
	}
	one := big.NewRat(1, 1)
	r, _ := new(big.Rat).SetString(num)
	if pct {
		r.Quo(r, big.NewRat(100, 1))
	} else if r.Cmp(one) > 0 {
		as := new(big.Rat).Quo(r, big.NewRat(100, 1))
		return 0, fmt.Errorf("%q is a bare number above 1, which is ambiguous: write %s%% or %s", s, num, formatRat(as))
	}

	// Above 100% is rejected rather than run. Every fraction field is a
	// capacity, which cannot exceed 100%, so `use > 150%` can never match --
	// and silently printing nothing looks exactly like a disk that is simply
	// not that full. The empty table is the wrong answer to give: it reads as
	// a fact about the machine when it is a fact about the expression.
	//
	// 100% itself is kept: a full disk is real, and `use >= 100%` is a
	// reasonable thing to ask. Only the values no capacity can reach go.
	// Only the percentage form reaches here, the bare-number path above
	// having already rejected anything over 1.
	if r.Cmp(one) > 0 {
		return 0, fmt.Errorf("%q is above 100%%: a capacity cannot exceed 100%%, so this matches nothing", s)
	}
	f, _ := r.Float64() // nearest float64, identical to ParseFloat of the decimal
	return f, nil
}

func formatRat(r *big.Rat) string {
	f, _ := r.Float64()
	return strconv.FormatFloat(f, 'f', -1, 64)
}
