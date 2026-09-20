package hir

import "github.com/flunderpero/metall/metallc/internal/base"

// syn builds synthesized nodes that all share one origin, so a desugar rule
// reads like the code it produces:
//
//	s := syn{lw.buildOrigin(forID)}
//	s.Loop(s.If(cond, body, s.Block(s.Break())))
//
// Only the constructs desugar rules actually synthesize are here; lowered
// user code is built directly in lower.go.
type syn struct {
	at base.Origin
}

func (s syn) Block(exprs ...Expr) *Block {
	return &Block{origin(s), exprs}
}

func (s syn) If(cond Expr, then *Block, els *Block) *If {
	return &If{origin(s), cond, then, els}
}

func (s syn) Loop(body ...Expr) *Loop {
	return &Loop{origin(s), s.Block(body...)}
}

func (s syn) Break(target Expr) *Break {
	return &Break{origin(s), target}
}

func (s syn) Let(name string, value Expr) *Let {
	return &Let{origin(s), Name{name, s.at.Span, false}, false, nil, value}
}

func (s syn) Ident(name string) *Ident {
	return &Ident{origin(s), name, nil, false}
}

func (s syn) Binary(op BinaryOp, lhs Expr, rhs Expr) *Binary {
	return &Binary{origin(s), op, lhs, rhs}
}
