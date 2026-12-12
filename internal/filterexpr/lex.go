package filterexpr

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

type tokKind int

const (
	tEOF tokKind = iota
	tWord
	tString
	tOp
	tLParen
	tRParen
	tAnd
	tOr
	tNot
)

// op is a comparison operator. The spellings == and <> are normalised to = and
// != at lex time, so nothing downstream sees two names for one operator.
type op int

const (
	opEq op = iota
	opNe
	opLt
	opLe
	opGt
	opGe
	opMatch
)

func (o op) String() string {
	return [...]string{"=", "!=", "<", "<=", ">", ">=", "~"}[o]
}

type token struct {
	kind tokKind
	pos  int    // byte offset of the first byte
	raw  string // source text, quotes included
	text string // word text, or string contents without quotes
	op   op
}

// describe renders a token for an error message.
func (t token) describe() string {
	if t.kind == tEOF {
		return "end of expression"
	}
	return fmt.Sprintf("%q", t.raw)
}

func isWordRune(r rune) bool {
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return true
	}
	switch r {
	case '_', '-', '.', '/', '@', ':', '%':
		// % is not one of the spec's word characters but a fraction value
		// such as 90% must lex as one token. The parser rejects it in string
		// values so the spec's bare-word set still holds there.
		return true
	}
	return false
}

// lex splits s into tokens. The final token is always tEOF.
func lex(s string) ([]token, error) {
	var toks []token
	i := 0
	for i < len(s) {
		c := s[i]
		switch c {
		case ' ', '\t', '\n', '\r':
			i++
		case '(':
			toks = append(toks, token{kind: tLParen, pos: i, raw: "("})
			i++
		case ')':
			toks = append(toks, token{kind: tRParen, pos: i, raw: ")"})
			i++
		case '&', ',':
			toks = append(toks, token{kind: tAnd, pos: i, raw: s[i : i+1]})
			i++
		case '|':
			toks = append(toks, token{kind: tOr, pos: i, raw: "|"})
			i++
		case '~':
			toks = append(toks, token{kind: tOp, pos: i, raw: "~", op: opMatch})
			i++
		case '=', '!', '<', '>':
			t := lexOp(s, i)
			toks = append(toks, t)
			i += len(t.raw)
		case '"', '\'':
			end := -1
			for j := i + 1; j < len(s); j++ {
				if s[j] == c {
					end = j
					break
				}
			}
			if end < 0 {
				return nil, errAt(i, "unterminated quoted string: expected a closing %c", c)
			}
			toks = append(toks, token{kind: tString, pos: i, raw: s[i : end+1], text: s[i+1 : end]})
			i = end + 1
		default:
			j := i
			for j < len(s) {
				r, n := utf8.DecodeRuneInString(s[j:])
				if !isWordRune(r) {
					break
				}
				j += n
			}
			if j == i {
				r, _ := utf8.DecodeRuneInString(s[i:])
				return nil, errAt(i, "unexpected character %q", r)
			}
			toks = append(toks, token{kind: tWord, pos: i, raw: s[i:j], text: s[i:j]})
			i = j
		}
	}
	toks = append(toks, token{kind: tEOF, pos: len(s)})
	return toks, nil
}

// lexOp lexes the operator or negation starting at s[i], one of = == != <> < <=
// > >= or a lone !.
func lexOp(s string, i int) token {
	two := ""
	if i+1 < len(s) {
		two = s[i : i+2]
	}
	switch two {
	case "==":
		return token{kind: tOp, pos: i, raw: two, op: opEq}
	case "!=":
		return token{kind: tOp, pos: i, raw: two, op: opNe}
	case "<>":
		return token{kind: tOp, pos: i, raw: two, op: opNe}
	case "<=":
		return token{kind: tOp, pos: i, raw: two, op: opLe}
	case ">=":
		return token{kind: tOp, pos: i, raw: two, op: opGe}
	}
	switch s[i] {
	case '=':
		return token{kind: tOp, pos: i, raw: "=", op: opEq}
	case '<':
		return token{kind: tOp, pos: i, raw: "<", op: opLt}
	case '>':
		return token{kind: tOp, pos: i, raw: ">", op: opGt}
	}
	return token{kind: tNot, pos: i, raw: "!"}
}

func errAt(pos int, format string, args ...any) error {
	return fmt.Errorf("filter: offset %d: %s", pos, fmt.Sprintf(format, args...))
}
