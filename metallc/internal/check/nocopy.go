package check

import (
	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// A nocopy value has exactly one owner, so every use site that would
// duplicate it is reported here.
//
// Duplication is what the declaration forbids, not movement: a value that
// nothing else still owns may be handed on freely. An expression therefore
// falls into one of two groups. A FRESH value (a construction, a call
// result, an array literal of fresh elements) has no other owner yet and may
// be stored, passed, or captured. A PLACE (a name, a field read, an element
// read) is owned by whatever it was read out of, and reading it out again
// would leave two owners of one resource, which is exactly the mistake
// `nocopy` exists to catch. Borrowing a place with `&` is always fine: a
// reference is not a second owner.

// checkNocopy reports an expression that would copy a value whose type forbids
// it, and returns whether the use is allowed.
func (c *Checker) checkNocopy(e hir.Expr, t *types.Type) bool {
	if c.isCopyable(t) || isFreshValue(e) {
		return true
	}
	c.errorf(e, "cannot copy value of nocopy type %s", c.qualify(t))
	return false
}

// checkNocopyReturn reports a returned nocopy value that is copied instead of
// moved out of the dying frame.
//
// It is more permissive than checkNocopy: the frame is going away, so handing
// out a whole local or a by-value parameter transfers the only ownership
// there was. Reading one out through a reference does not, because whatever
// the reference points at stays alive and keeps owning the value.
func (c *Checker) checkNocopyReturn(e hir.Expr, t *types.Type) {
	if c.isCopyable(t) || c.isNocopyMove(e) {
		return
	}
	c.errorf(e, "cannot copy value of nocopy type %s", c.qualify(t))
}

// isCopyable reports whether a value of the type may be duplicated: false for a
// declaration marked nocopy and for anything that contains one by value.
//
// A reference, a slice, or a raw pointer to a nocopy value is copyable: it
// duplicates the way to the value, never the value.
func (c *Checker) isCopyable(t *types.Type) bool {
	return c.isCopyableIn(t, map[*types.Type]bool{})
}

// isCopyableIn walks a type's value-typed contents, treating a type already on
// the path as copyable so a recursive declaration (reported elsewhere for
// having no finite size) terminates the walk instead of overflowing it.
func (c *Checker) isCopyableIn(t *types.Type, visiting map[*types.Type]bool) bool {
	switch k := t.Kind.(type) {
	case types.StructType:
		if c.isDeclaredNocopy(t) {
			return false
		}
		if visiting[t] {
			return true
		}
		visiting[t] = true
		for _, f := range k.Fields {
			if !c.isCopyableIn(f.Type, visiting) {
				return false
			}
		}
		return true
	case types.UnionType:
		if c.isDeclaredNocopy(t) {
			return false
		}
		if visiting[t] {
			return true
		}
		visiting[t] = true
		for _, v := range k.Variants {
			if !c.isCopyableIn(v, visiting) {
				return false
			}
		}
		return true
	case types.ArrayType:
		return c.isCopyableIn(k.Elem, visiting)
	default:
		return true
	}
}

// isDeclaredNocopy reports whether the declaration a nominal type came from
// carries the nocopy keyword. A generic instance inherits the answer from the
// base type it came from.
func (c *Checker) isDeclaredNocopy(t *types.Type) bool {
	decl, known := c.typeDecls[t]
	if !known {
		baseType, _, isInstance := c.reg.InstanceArgs(t)
		if !isInstance {
			return false
		}
		decl, known = c.typeDecls[baseType]
		if !known {
			return false
		}
	}
	switch d := decl.(type) {
	case *hir.Struct:
		return d.Nocopy
	case *hir.Union:
		return d.Nocopy
	default:
		return false
	}
}

// isFreshValue reports whether an expression produces a value nothing else
// owns yet.
func isFreshValue(e hir.Expr) bool {
	switch e := e.(type) {
	case *hir.Construct, *hir.Call:
		return true
	case *hir.Block:
		if len(e.Exprs) == 0 {
			return true
		}
		return isFreshValue(e.Exprs[len(e.Exprs)-1])
	case *hir.If:
		if !isFreshValue(e.Then) {
			return false
		}
		return e.Else == nil || isFreshValue(e.Else)
	case *hir.ArrayLit:
		// The array itself is built here whatever its elements are. Each
		// element is checked where it is written, so the aggregate never
		// reports a copy its parts did not.
		return true
	default:
		return false
	}
}

// isNocopyMove reports whether returning an expression moves the value out of
// the dying frame rather than copying it. A module-level constant outlives
// every frame, so naming one copies it like any other place.
func (c *Checker) isNocopyMove(e hir.Expr) bool {
	switch e := e.(type) {
	case *hir.Ident:
		b, bound := c.info.Bindings[e]
		if !bound {
			return true
		}
		_, isGlobal := b.Decl.(*hir.GlobalLet)
		return !isGlobal
	case *hir.Block:
		if len(e.Exprs) == 0 {
			return true
		}
		return c.isNocopyMove(e.Exprs[len(e.Exprs)-1])
	case *hir.If:
		if !c.isNocopyMove(e.Then) {
			return false
		}
		return e.Else == nil || c.isNocopyMove(e.Else)
	default:
		return isFreshValue(e)
	}
}
