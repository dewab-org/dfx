package filterexpr

import (
	"strings"
)

// Parse compiles an expression. Every error names the byte offset at which the
// problem was found and what was expected there.
func Parse(expr string) (*Expr, error) {
	toks, err := lex(expr)
	if err != nil {
		return nil, err
	}
	if toks[0].kind == tEOF {
		return nil, errAt(0, "empty expression: expected a predicate such as \"local\" or \"use > 90%%\"")
	}
	p := &parser{toks: toks}
	root, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tEOF {
		if t.kind == tRParen {
			return nil, errAt(t.pos, "unbalanced parenthesis: unexpected %s with no matching \"(\"", t.describe())
		}
		return nil, errAt(t.pos, "unexpected %s: expected \"&\", \",\", \"|\" or end of expression", t.describe())
	}
	return &Expr{root: root}, nil
}

type parser struct {
	toks []token
	i    int
}

func (p *parser) peek() token { return p.toks[p.i] }

func (p *parser) next() token {
	t := p.toks[p.i]
	if t.kind != tEOF {
		p.i++
	}
	return t
}

func (p *parser) parseOr() (node, error) {
	first, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tOr {
		return first, nil
	}
	kids := appendFlat(nil, first, true)
	for p.peek().kind == tOr {
		p.next()
		k, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		kids = appendFlat(kids, k, true)
	}
	return orNode{kids: kids}, nil
}

func (p *parser) parseAnd() (node, error) {
	first, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tAnd {
		return first, nil
	}
	kids := appendFlat(nil, first, false)
	for p.peek().kind == tAnd {
		p.next()
		k, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		kids = appendFlat(kids, k, false)
	}
	return andNode{kids: kids}, nil
}

// appendFlat adds k to kids, splicing in the children of a same-kind node so
// that (a | b) | c and a | b | c are one tree.
func appendFlat(kids []node, k node, or bool) []node {
	if or {
		if o, ok := k.(orNode); ok {
			return append(kids, o.kids...)
		}
	} else if a, ok := k.(andNode); ok {
		return append(kids, a.kids...)
	}
	return append(kids, k)
}

func (p *parser) parseNot() (node, error) {
	if p.peek().kind == tNot {
		p.next()
		k, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return notNode{kid: k}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (node, error) {
	t := p.peek()
	switch t.kind {
	case tLParen:
		p.next()
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if c := p.peek(); c.kind != tRParen {
			return nil, errAt(c.pos, "unbalanced parenthesis: expected \")\" to close the \"(\" at offset %d, found %s", t.pos, c.describe())
		}
		p.next()
		return inner, nil
	case tWord:
		return p.parsePredicate()
	}
	return nil, errAt(t.pos, "expected a field name, \"!\" or \"(\", found %s", t.describe())
}

func (p *parser) parsePredicate() (node, error) {
	nameTok := p.next()
	f := lookupField(nameTok.text)
	if f == nil {
		return nil, errAt(nameTok.pos, "unknown field %q: known fields are %s", nameTok.text, fieldNames())
	}
	opTok := p.peek()

	if f.kind == kBool {
		if opTok.kind == tOp {
			return nil, errAt(opTok.pos, "field %q is a bool and takes no operator, found %s: write %q or \"!%s\"", f.name, opTok.describe(), f.name, f.name)
		}
		return boolPred{f: f}, nil
	}

	if opTok.kind != tOp {
		return nil, errAt(opTok.pos, "field %q is %s and needs an operator and a value, found %s: it accepts %s",
			f.name, f.kind, opTok.describe(), opNames(f.kind.accepts()))
	}
	if !f.kind.acceptsOp(opTok.op) {
		return nil, errAt(opTok.pos, "operator %s does not apply to field %q, which is %s: it accepts %s",
			opTok.describe(), f.name, f.kind, opNames(f.kind.accepts()))
	}
	p.next()

	v := p.peek()
	if v.kind != tWord && v.kind != tString {
		return nil, errAt(v.pos, "expected a value after %s, found %s", opTok.describe(), v.describe())
	}
	p.next()
	return buildPredicate(f, opTok.op, v)
}

func buildPredicate(f *fieldDef, o op, v token) (node, error) {
	switch f.kind {
	case kString:
		if v.kind == tWord && strings.Contains(v.text, "%") {
			return nil, errAt(v.pos, "bare string %s contains \"%%\": quote it, or use only letters, digits and _-./@:", v.describe())
		}
		return strPred{f: f, op: o, val: v.text}, nil
	case kBytes:
		n, err := parseSize(v.text)
		if err != nil {
			return nil, errAt(v.pos, "field %q: %v", f.name, err)
		}
		return numPred{f: f, op: o, val: n, raw: v.text}, nil
	case kCount:
		n, err := parseCount(v.text)
		if err != nil {
			return nil, errAt(v.pos, "field %q: %v", f.name, err)
		}
		return numPred{f: f, op: o, val: n, raw: v.text}, nil
	default: // kFraction
		x, err := parseFraction(v.text)
		if err != nil {
			return nil, errAt(v.pos, "field %q: %v", f.name, err)
		}
		return fracPred{f: f, op: o, val: x, raw: v.text}, nil
	}
}
