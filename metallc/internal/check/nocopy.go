package check

import (
	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// A nocopy value has exactly one owner, so every use site that would
// duplicate it is reported here.
//
// Duplication is what the declaration forbids, not movement: a value that
// nothing else still owns may be handed on freely. An expression therefore
// falls into one of two groups. A FRESH value (a construction, a call
// result, an array built in place, a `try` of a fresh value) has no other
// owner yet and may be stored, passed, or captured. A PLACE (a name, a field
// read, an element read) is owned by whatever it was read out of, and reading
// it out again would leave two owners of one resource, which is exactly the
// mistake `nocopy` exists to catch. Borrowing a place with `&` is always fine:
// a reference is not a second owner.

// checkNocopy reports an expression that would copy a value whose type forbids
// it, and returns whether the use is allowed.
func (c *Checker) checkNocopy(e hir.Expr) bool {
	copies := c.findNocopyCopies(e, false, nil)
	for _, copied := range copies {
		c.errorf(copied, "cannot copy value of nocopy type %s", c.qualify(c.info.Types[copied]))
	}
	return len(copies) == 0
}

// checkNocopyReturn reports a returned nocopy value that is copied instead of
// moved out of the dying frame.
//
// It is more permissive than checkNocopy: the frame is going away, so handing
// out a whole local or a by-value parameter transfers the only ownership
// there was. Reading one out through a reference does not, because whatever
// the reference points at stays alive and keeps owning the value.
func (c *Checker) checkNocopyReturn(e hir.Expr) {
	for _, copied := range c.findNocopyCopies(e, true, nil) {
		c.errorf(copied, "cannot copy value of nocopy type %s", c.qualify(c.info.Types[copied]))
	}
}

// Report a nocopy value that is needed as a place although it is none, and
// return whether the use is allowed.
//
// Anything but a name, a field, an element or what a reference points at is
// stored in a temporary first, and storing it keeps the value the way a `let`
// does:
//
//	{ r.* }.bump()   -- bumps a temporary copy of r.*
//	&{ r.* }         -- points at a temporary copy of r.*
func (c *Checker) checkNocopyTemporary(e hir.Expr) bool {
	switch e.(type) {
	case *hir.Ident, *hir.FieldAccess, *hir.Deref, *hir.Index:
		return true
	}
	return c.checkNocopy(e)
}

// Report a nocopy value that a `match` or `try` takes by value out of a subject
// that goes on owning it, and return whether taking it is allowed.
//
// A fresh subject owns nothing afterwards. A name, a field, an element or what
// a reference points at still holds the value, so what was taken would be a
// second owner:
//
//	match r.* { case Res res: res.id }   -- r is a `&?Res`: res is a copy
func (c *Checker) checkPayloadCopy(at base.Span, subject hir.Expr, t *types.Type) bool {
	if c.isCopyable(t) || len(c.findNocopyCopies(subject, false, nil)) == 0 {
		return true
	}
	c.errorAt(at, "cannot copy value of nocopy type %s", c.qualify(t))
	return false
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

// Find the parts of an expression that would copy a nocopy value out of
// something that goes on owning it, and append them to found.
//
// A part copies only when its own type is nocopy, the type it has before the
// context wraps it into a union: `OpenErr.denied` returned from a function
// returning `!Handle` is a copyable enum value. A construction, a call result
// and an array built here are fresh, so is a `try` of a fresh value, and an
// expression that never produces a value hands nothing on. A block, an `if`
// and a `match` hand on what their branches produce, so each branch is a part
// of its own:
//
//	let h = if ok { Handle(1) } else { return Handle(2) }   -- fresh
//	let h = if ok { r.* } else { Handle(2) }                -- copies r.*
//
// A returned name moves out of the frame that dies with it, unless it names a
// module-level constant, which outlives every frame.
func (c *Checker) findNocopyCopies(e hir.Expr, returned bool, found []hir.Expr) []hir.Expr {
	if t := c.info.Types[e]; c.isCopyable(t) || isNever(t) {
		return found
	}
	switch e := e.(type) {
	case *hir.Construct, *hir.Call, *hir.ArrayConstruct:
		return found
	case *hir.ArrayLit:
		// The array itself is built here whatever its elements are. Each
		// element is checked where it is written, so the aggregate never
		// reports a copy its parts did not.
		return found
	case *hir.Try:
		if len(c.findNocopyCopies(e.Subject, false, nil)) == 0 {
			return found
		}
	case *hir.Ident:
		if _, isGlobal := c.info.Bindings[e].Decl.(*hir.GlobalLet); returned && !isGlobal {
			return found
		}
	case *hir.Block:
		if len(e.Exprs) == 0 {
			return found
		}
		return c.findNocopyCopies(e.Exprs[len(e.Exprs)-1], returned, found)
	case *hir.If:
		found = c.findNocopyCopies(e.Then, returned, found)
		if e.Else == nil {
			return found
		}
		return c.findNocopyCopies(e.Else, returned, found)
	case *hir.Match:
		for _, arm := range e.Arms {
			found = c.findNocopyCopies(arm.Body, returned, found)
		}
		if e.Else == nil {
			return found
		}
		return c.findNocopyCopies(e.Else.Body, returned, found)
	}
	return append(found, e)
}
