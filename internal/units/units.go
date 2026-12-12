// Package units formats byte counts for display.
package units

import (
	"fmt"
	"strconv"
)

// Mode selects how byte counts are rendered.
type Mode int

const (
	// IEC renders powers of 1024 with Ki/Mi/Gi suffixes. The default.
	IEC Mode = iota
	// SI renders powers of 1000 with k/M/G suffixes.
	SI
	// Blocks renders a count of fixed-size blocks with no suffix, for -k, -m,
	// -g and -P.
	Blocks
	// Bytes renders the exact byte count with no suffix.
	Bytes
)

// Formatter renders byte counts in one mode.
type Formatter struct {
	Mode Mode
	// BlockSize is the divisor used in Blocks mode: 512 for -P, 1024 for -k,
	// and so on. Ignored in every other mode.
	BlockSize uint64
}

// Block sizes for the df-compatible flags.
const (
	BlockPOSIX = 512
	BlockK     = 1024
	BlockM     = 1024 * 1024
	BlockG     = 1024 * 1024 * 1024
)

var (
	iecSuffixes = []string{"B", "Ki", "Mi", "Gi", "Ti", "Pi", "Ei"}
	siSuffixes  = []string{"B", "k", "M", "G", "T", "P", "E"}
)

// Format renders n according to the formatter's mode.
func (f Formatter) Format(n uint64) string {
	switch f.Mode {
	case Bytes:
		return strconv.FormatUint(n, 10)
	case Blocks:
		size := f.BlockSize
		if size == 0 {
			size = BlockK
		}
		// Round up, as df does: a partially used block is a used block.
		return strconv.FormatUint((n+size-1)/size, 10)
	case SI:
		return scale(n, 1000, siSuffixes)
	case IEC:
		return scale(n, 1024, iecSuffixes)
	}
	return strconv.FormatUint(n, 10)
}

// scale renders n with a unit suffix, in four or fewer significant digits.
// df(1) documents that behaviour and it is what keeps columns narrow: 460Gi,
// 38Gi, 1.5Ti, 24Ki.
func scale(n uint64, base float64, suffixes []string) string {
	if n == 0 {
		return "0B"
	}

	v := float64(n)
	i := 0
	for v >= base && i < len(suffixes)-1 {
		v /= base
		i++
	}

	// Bytes are always whole.
	if i == 0 {
		return strconv.FormatUint(n, 10) + suffixes[0]
	}

	switch {
	case v < 10:
		// One decimal keeps 1.5Ti from collapsing to 2Ti.
		s := strconv.FormatFloat(v, 'f', 1, 64)
		// Drop a trailing ".0" so 4.0Gi reads as 4Gi.
		if len(s) > 2 && s[len(s)-2:] == ".0" {
			s = s[:len(s)-2]
		}
		return s + suffixes[i]
	default:
		return strconv.FormatFloat(v, 'f', 0, 64) + suffixes[i]
	}
}

// Percent renders a fraction in [0,1] as a whole-number percentage. A
// filesystem that does not report the underlying figures renders as "-",
// matching df, rather than as a misleading 0%.
func Percent(fraction float64, known bool) string {
	if !known {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", fraction*100)
}

// Count renders a plain count, used for inode columns.
func Count(n uint64, known bool) string {
	if !known {
		return "-"
	}
	return strconv.FormatUint(n, 10)
}
