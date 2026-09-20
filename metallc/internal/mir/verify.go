package mir

import (
	"fmt"
	"slices"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// Panics if a type that is not yet a concrete type survived lowering
// anywhere in the program: the signature, locals, or any
// expression or place of any function. That is a type param, or an
// associated type no concrete type has fixed. This is the MIR stage contract
// for generics; gen maps types 1:1 onto LLVM constructs and must never see
// either.
func assertMonomorphic(reg *types.Registry, p *Program) {
	for _, g := range p.Globals {
		assertConcreteType(reg, g.Type, "global "+g.Name)
	}
	funs := append(slices.Concat(p.Funs, p.Abstract), p.ConstInit)
	for _, f := range funs {
		if f == nil {
			continue
		}
		path := "fun " + f.Name
		for _, l := range f.Locals {
			assertConcreteType(reg, l.Type, fmt.Sprintf("%s/local %s", path, l.Name))
		}
		assertConcreteType(reg, f.Return, path+"/return")
		if f.Body == nil {
			continue
		}
		// A function reached as a value is checked where it is declared, so
		// the walk stays inside this one.
		walk(f.Body, func(n describer) bool {
			if e, hasType := n.(Expr); hasType {
				assertConcreteType(reg, e.Type(), fmt.Sprintf("%s/%T", path, n))
			}
			if pl, isPlace := n.(Place); isPlace {
				assertConcreteType(reg, pl.Type(), fmt.Sprintf("%s/%T", path, n))
			}
			return true
		})
	}
}

func assertConcreteType(reg *types.Registry, t *types.Type, path string) {
	if t != nil && reg.ContainsTypeParam(t) {
		panic(base.Errorf("unresolved type survived mir lowering: %s at %s", t, path))
	}
}
