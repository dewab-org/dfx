package filterexpr

import (
	"strings"

	"github.com/dewab-org/dfx/internal/mountinfo"
)

type kind int

const (
	kBytes kind = iota
	kCount
	kFraction
	kString
	kBool
)

func (k kind) String() string {
	return [...]string{"bytes", "count", "fraction", "string", "bool"}[k]
}

// accepts lists the operators a field type takes, in the order errors show.
func (k kind) accepts() []op {
	switch k {
	case kString:
		return []op{opEq, opNe, opMatch}
	case kBool:
		return nil
	}
	return []op{opEq, opNe, opLt, opLe, opGt, opGe}
}

func (k kind) acceptsOp(o op) bool {
	for _, a := range k.accepts() {
		if a == o {
			return true
		}
	}
	return false
}

// fieldDef describes one filterable field. Exactly one accessor is set,
// matching kind.
type fieldDef struct {
	name string
	kind kind
	num  func(mountinfo.Mount) (uint64, bool) // bytes, count
	frac func(mountinfo.Mount) (float64, bool)
	str  func(mountinfo.Mount) string
	flag func(mountinfo.Mount) bool
}

func hasInodes(m mountinfo.Mount) bool { return m.HasInodes() }

// fieldList is in DESIGN.md's table order, which is the order the unknown
// field error lists them in.
var fieldList = []fieldDef{
	{name: "size", kind: kBytes, num: func(m mountinfo.Mount) (uint64, bool) { return m.Total, true }},
	{name: "used", kind: kBytes, num: func(m mountinfo.Mount) (uint64, bool) { return m.Used, true }},
	{name: "avail", kind: kBytes, num: func(m mountinfo.Mount) (uint64, bool) { return m.Free, true }},
	{name: "inodes", kind: kCount, num: func(m mountinfo.Mount) (uint64, bool) { return m.InodesTotal, hasInodes(m) }},
	{name: "iused", kind: kCount, num: func(m mountinfo.Mount) (uint64, bool) { return m.InodesUsed, hasInodes(m) }},
	{name: "ifree", kind: kCount, num: func(m mountinfo.Mount) (uint64, bool) { return m.InodesFree, hasInodes(m) }},
	{name: "use", kind: kFraction, frac: func(m mountinfo.Mount) (float64, bool) {
		// Capacity() returns 0 both for an empty filesystem and for one with
		// no figures, and has no companion predicate. Its denominator is the
		// only signal, so it is checked here; an unknown capacity must not
		// read as "0% used".
		if m.Used+m.Free == 0 {
			return 0, false
		}
		return m.Capacity(), true
	}},
	{name: "iuse", kind: kFraction, frac: func(m mountinfo.Mount) (float64, bool) {
		return m.InodeCapacity(), hasInodes(m)
	}},
	{name: "source", kind: kString, str: func(m mountinfo.Mount) string { return m.Source }},
	{name: "type", kind: kString, str: func(m mountinfo.Mount) string { return m.FSType }},
	{name: "mount", kind: kString, str: func(m mountinfo.Mount) string { return m.MountPoint }},
	{name: "container", kind: kString, str: func(m mountinfo.Mount) string { return m.Container }},
	{name: "local", kind: kBool, flag: func(m mountinfo.Mount) bool { return m.Local }},
	// remote is Remote(), not !Local: autofs has no locality at all.
	{name: "remote", kind: kBool, flag: func(m mountinfo.Mount) bool { return m.Remote() }},
	{name: "snapshot", kind: kBool, flag: func(m mountinfo.Mount) bool { return m.Snapshot }},
	{name: "hidden", kind: kBool, flag: func(m mountinfo.Mount) bool { return m.Hidden }},
	{name: "pseudo", kind: kBool, flag: func(m mountinfo.Mount) bool { return m.Pseudo }},
	{name: "bind", kind: kBool, flag: func(m mountinfo.Mount) bool { return m.Bind }},
	{name: "readonly", kind: kBool, flag: func(m mountinfo.Mount) bool { return m.ReadOnly }},
	{name: "root", kind: kBool, flag: func(m mountinfo.Mount) bool { return m.Root }},
}

func lookupField(name string) *fieldDef {
	for i := range fieldList {
		if fieldList[i].name == name {
			return &fieldList[i]
		}
	}
	return nil
}

func fieldNames() string {
	return strings.Join(FieldNames(), ", ")
}

// FieldNames lists every filter field, in declaration order, for shell
// completion and for the parser's "unknown field" message.
func FieldNames() []string {
	names := make([]string, len(fieldList))
	for i, f := range fieldList {
		names[i] = f.name
	}
	return names
}

func opNames(ops []op) string {
	s := make([]string, len(ops))
	for i, o := range ops {
		s[i] = o.String()
	}
	return strings.Join(s, " ")
}
