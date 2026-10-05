package parsetree

import (
	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/token"
)

// One piece of an f-string while it is being parsed: either raw literal text
// (not yet escape decoded) or a parsed interpolation expression.
//
// An interpolation may carry a `:` format specifier, whose arguments are
// fmtArgs with parallel fmtNames.
type fstrSeg struct {
	lit      []rune
	expr     NodeID
	isLit    bool
	fmtArgs  []NodeID
	fmtNames []*Name
}

// Parse the structured f-string tokens the lexer produced (FStringStart,
// fragments, interpolations, FStringEnd) into an FString node.
//
// The interpolations were lexed inline, so each `{expr}` is parsed by the real
// parser with accurate spans.
func (p *Parser) parseFString(start *token.Token) (NodeID, bool) {
	_, bytes, multiline, ok := p.stringModifiers(start)
	if !ok {
		return ParseFailed, false
	}
	segs, ok := p.collectFStringSegs(start)
	if !ok {
		return ParseFailed, false
	}
	span := start.Span.Combine(p.span())
	if multiline {
		segs, ok = p.dedentFStringSegs(segs, start.Span)
		if !ok {
			return ParseFailed, false
		}
	}
	var parts []NodeID
	for _, s := range segs {
		if !s.isLit {
			parts = append(parts, p.NewFStringExpr(s.expr, s.fmtArgs, s.fmtNames, p.Node(s.expr).Span))
			continue
		}
		value, ok := p.unescapeSegment(s.lit, bytes, multiline, start.Span)
		if !ok {
			return ParseFailed, false
		}
		if value == "" {
			continue
		}
		parts = append(parts, p.NewString(value, false, span))
	}
	return p.NewFString(parts, bytes, span), true
}

// collectFStringSegs walks the lexer's f-string tokens into literal/interpolation
// segments, parsing each interpolation as an ordinary expression.
func (p *Parser) collectFStringSegs(start *token.Token) ([]fstrSeg, bool) {
	var segs []fstrSeg
	for {
		t, ok := p.mayPeek()
		if !ok {
			p.diagnostic(start.Span, "unterminated format string")
			return nil, false
		}
		switch t.Kind { //nolint:exhaustive
		case token.FStringText:
			p.next()
			segs = append(segs, fstrSeg{
				lit: []rune(t.Value), expr: ParseFailed, isLit: true, fmtArgs: nil, fmtNames: nil,
			})
		case token.FExprStart:
			p.next()
			if end, ok := p.mayPeek(); ok && end.Kind == token.FExprEnd {
				p.diagnostic(t.Span, "empty interpolation in format string")
				return nil, false
			}
			expr, ok := p.ParseExpr(0)
			if !ok {
				return nil, false
			}
			// A `:` after the expression begins a format specifier whose args are
			// parsed like call args and dispatched to `.fmt_ext`. A top-level `:` is
			// unambiguous: the grammar's only other `:` (when/match cases) is always
			// nested inside its own braces.
			var fmtArgs []NodeID
			var fmtNames []*Name
			if c, ok := p.mayPeek(); ok && c.Kind == token.Colon {
				p.next()
				if end, ok := p.mayPeek(); ok && end.Kind == token.FExprEnd {
					p.diagnostic(c.Span, "empty format specifier")
					return nil, false
				}
				fmtArgs, fmtNames, ok = p.parseArgEntries(token.FExprEnd)
				if !ok {
					return nil, false
				}
			} else if _, ok := p.expect(token.FExprEnd); !ok {
				return nil, false
			}
			segs = append(segs, fstrSeg{lit: nil, expr: expr, isLit: false, fmtArgs: fmtArgs, fmtNames: fmtNames})
		case token.FStringEnd:
			p.next()
			return segs, true
		case token.Error:
			p.next()
			p.diagnostic(t.Span, "%s", t.Value)
			return nil, false
		default:
			p.diagnostic(t.Span, "unexpected token in format string: %s", t.Kind)
			return nil, false
		}
	}
}

// fstrInterpSentinel marks an interpolation's position while reusing the plain
// multi-line dedent on the literal text. A raw NUL never appears in source (a `\0`
// escape is the two runes `\` and `0`), so it cannot collide with literal text.
const fstrInterpSentinel = '\x00'

// dedentFStringSegs applies the m"..." dedent to an f-string's literal text without
// touching the interpolated expressions. It reuses dedentMultiline by building a
// template in which each interpolation is one sentinel rune, dedenting that, then
// splitting the result back into literal/interpolation segments.
func (p *Parser) dedentFStringSegs(segs []fstrSeg, span base.Span) ([]fstrSeg, bool) {
	var template []rune
	var interps []fstrSeg
	for _, s := range segs {
		if s.isLit {
			template = append(template, s.lit...)
		} else {
			template = append(template, fstrInterpSentinel)
			interps = append(interps, s)
		}
	}
	dedented, ok := p.dedentMultiline(template, span)
	if !ok {
		return nil, false
	}
	var out []fstrSeg
	var lit []rune
	i := 0
	flush := func() {
		if len(lit) > 0 {
			out = append(out, fstrSeg{
				lit: lit, expr: ParseFailed, isLit: true, fmtArgs: nil, fmtNames: nil,
			})
			lit = nil
		}
	}
	for _, r := range dedented {
		if r == fstrInterpSentinel {
			flush()
			out = append(out, interps[i])
			i++
			continue
		}
		lit = append(lit, r)
	}
	flush()
	return out, true
}
