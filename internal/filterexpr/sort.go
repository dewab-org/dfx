package filterexpr

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/dewab-org/dfx/internal/mountinfo"
)

// ParseSort compiles a filter field name, optionally prefixed with "-" for
// descending order. An unavailable figure sorts last in either direction.
func ParseSort(spec string) (func(a, b mountinfo.Mount) int, error) {
	name, desc := strings.CutPrefix(spec, "-")
	f := lookupField(name)
	if f == nil {
		return nil, fmt.Errorf("unknown field %q: known fields are %s", name, fieldNames())
	}
	direction := 1
	if desc {
		direction = -1
	}
	return func(a, b mountinfo.Mount) int {
		switch f.kind {
		case kBytes, kCount:
			return compareFigures(f.num, a, b, direction)
		case kFraction:
			return compareFigures(f.frac, a, b, direction)
		case kString:
			return direction * cmp.Compare(f.str(a), f.str(b))
		case kBool:
			return direction * compareBool(f.flag(a), f.flag(b))
		}
		return 0
	}, nil
}

func compareBool(x, y bool) int {
	if x == y {
		return 0
	}
	if x {
		return 1
	}
	return -1
}

func compareFigures[T cmp.Ordered](get func(mountinfo.Mount) (T, bool), a, b mountinfo.Mount, direction int) int {
	x, xok := get(a)
	y, yok := get(b)
	if xok != yok {
		return compareBool(yok, xok) // known before unknown
	}
	if !xok {
		return 0
	}
	return direction * cmp.Compare(x, y)
}
