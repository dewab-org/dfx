// Package filterexpr parses and evaluates dfx's filter expression language, the
// predicate behind -f/--filter. The grammar, fields and value syntax are
// specified in DESIGN.md, "The filter expression language".
//
// The package imports internal/mountinfo; mountinfo must never import it back.
// mountinfo declares the small Matcher interface it needs instead, which *Expr
// satisfies.
package filterexpr

import (
	"cmp"
	"strings"

	"github.com/dewab-org/dfx/internal/mountinfo"
)

// Expr is a compiled filter expression. The nil *Expr is valid and matches
// every mount.
type Expr struct {
	root node
}

// Match reports whether m satisfies the expression. A nil Expr, or the zero
// Expr, matches everything.
func (e *Expr) Match(m mountinfo.Mount) bool {
	if e == nil || e.root == nil {
		return true
	}
	return e.root.eval(m)
}

// Fields lists the distinct field names the expression references, in
// first-appearance order. Every referenced field is reported, including those
// under a negation or in a branch that can never be reached: no reachability
// analysis is done, because the caller lifts default suppressions for any
// field the user named.
func (e *Expr) Fields() []string {
	if e == nil || e.root == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	e.root.fields(func(name string) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	})
	return out
}

// String renders the expression in canonical form: spaces around binary
// operators, == and <> normalised to = and !=, and parentheses only where
// precedence requires them. The nil Expr renders as "".
func (e *Expr) String() string {
	if e == nil || e.root == nil {
		return ""
	}
	return e.root.render()
}

// Binding strength, loosest first.
const (
	precOr = iota + 1
	precAnd
	precNot
	precPred
)

type node interface {
	eval(mountinfo.Mount) bool
	fields(add func(string))
	render() string
	prec() int
}

// wrap renders n, parenthesised if it binds looser than min.
func wrap(n node, min int) string {
	if n.prec() < min {
		return "(" + n.render() + ")"
	}
	return n.render()
}

type orNode struct{ kids []node }

func (n orNode) prec() int { return precOr }

func (n orNode) eval(m mountinfo.Mount) bool {
	for _, k := range n.kids {
		if k.eval(m) {
			return true
		}
	}
	return false
}

func (n orNode) fields(add func(string)) {
	for _, k := range n.kids {
		k.fields(add)
	}
}

func (n orNode) render() string {
	parts := make([]string, len(n.kids))
	for i, k := range n.kids {
		parts[i] = wrap(k, precAnd)
	}
	return strings.Join(parts, " | ")
}

type andNode struct{ kids []node }

func (n andNode) prec() int { return precAnd }

func (n andNode) eval(m mountinfo.Mount) bool {
	for _, k := range n.kids {
		if !k.eval(m) {
			return false
		}
	}
	return true
}

func (n andNode) fields(add func(string)) {
	for _, k := range n.kids {
		k.fields(add)
	}
}

func (n andNode) render() string {
	parts := make([]string, len(n.kids))
	for i, k := range n.kids {
		parts[i] = wrap(k, precNot)
	}
	return strings.Join(parts, " & ")
}

type notNode struct{ kid node }

func (n notNode) prec() int                   { return precNot }
func (n notNode) eval(m mountinfo.Mount) bool { return !n.kid.eval(m) }
func (n notNode) fields(add func(string))     { n.kid.fields(add) }
func (n notNode) render() string              { return "!" + wrap(n.kid, precNot) }

// boolPred is a bare boolean field.
type boolPred struct{ f *fieldDef }

func (p boolPred) prec() int                   { return precPred }
func (p boolPred) eval(m mountinfo.Mount) bool { return p.f.flag(m) }
func (p boolPred) fields(add func(string))     { add(p.f.name) }
func (p boolPred) render() string              { return p.f.name }

// numPred compares a bytes or count field.
type numPred struct {
	f   *fieldDef
	op  op
	val uint64
	raw string
}

func (p numPred) prec() int               { return precPred }
func (p numPred) fields(add func(string)) { add(p.f.name) }
func (p numPred) render() string          { return p.f.name + " " + p.op.String() + " " + p.raw }

func (p numPred) eval(m mountinfo.Mount) bool {
	got, known := p.f.num(m)
	if !known {
		// No inode data: the figure is not zero, it is absent, so no
		// comparison holds.
		return false
	}
	return compare(p.op, cmp.Compare(got, p.val))
}

// fracPred compares a fraction field. There is deliberately no epsilon:
// use > 0.9 on a capacity of exactly 0.9 is false.
type fracPred struct {
	f   *fieldDef
	op  op
	val float64
	raw string
}

func (p fracPred) prec() int               { return precPred }
func (p fracPred) fields(add func(string)) { add(p.f.name) }
func (p fracPred) render() string          { return p.f.name + " " + p.op.String() + " " + p.raw }

func (p fracPred) eval(m mountinfo.Mount) bool {
	got, known := p.f.frac(m)
	if !known {
		return false
	}
	return compare(p.op, cmp.Compare(got, p.val))
}

// strPred compares a string field: = exact, ~ case-insensitive substring.
type strPred struct {
	f   *fieldDef
	op  op
	val string
}

func (p strPred) prec() int               { return precPred }
func (p strPred) fields(add func(string)) { add(p.f.name) }

func (p strPred) render() string {
	return p.f.name + " " + p.op.String() + " " + quoteIfNeeded(p.val)
}

func (p strPred) eval(m mountinfo.Mount) bool {
	got := p.f.str(m)
	switch p.op {
	case opEq:
		return got == p.val
	case opNe:
		return got != p.val
	default: // opMatch
		return strings.Contains(strings.ToLower(got), strings.ToLower(p.val))
	}
}

// compare applies an ordering operator to a three-way comparison result.
func compare(o op, c int) bool {
	switch o {
	case opEq:
		return c == 0
	case opNe:
		return c != 0
	case opLt:
		return c < 0
	case opLe:
		return c <= 0
	case opGt:
		return c > 0
	case opGe:
		return c >= 0
	}
	return false
}

// quoteIfNeeded leaves a bare word alone and quotes anything else. The lexer
// has no escapes, so the quote character is chosen to not appear in s.
func quoteIfNeeded(s string) string {
	bare := s != ""
	for _, r := range s {
		if !isWordRune(r) || r == '%' {
			bare = false
			break
		}
	}
	switch {
	case bare:
		return s
	case !strings.Contains(s, `"`):
		return `"` + s + `"`
	default:
		return "'" + s + "'"
	}
}
