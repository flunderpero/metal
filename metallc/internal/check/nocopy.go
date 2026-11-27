package check

import (
	"slices"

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
//
// A name that owns its value and is named only once hands the value on where
// it is named, like a fresh value does: nothing reads the name afterwards, so
// the value never has a second owner. A use inside a loop that the name is
// declared outside of runs more than once, so it stays a copy:
//
//	let h = Handle(1)
//	take(h)               -- the only use of h: moves
//	let g = Handle(2)
//	take(g)               -- copies, g is named again below
//	g.peek()
//
// How often a name is named is known once the function declaring it is
// checked, so the verdict on a by-value use of one waits until then.

// checkNocopy reports an expression that would copy a value whose type forbids
// it, and returns whether the use is allowed.
//
// A use whose verdict waits counts as allowed here. A copy it turns out to be
// is reported once the function declaring the name is checked.
func (c *Checker) checkNocopy(e hir.Expr) bool {
	allowed := true
	for _, copied := range c.findNocopyCopies(e, false, nil) {
		if c.deferMove(copied, copied.Span(), c.info.Types[copied]) {
			continue
		}
		allowed = c.checkCopy(copied.Span(), c.info.Types[copied]) && allowed
	}
	return allowed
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
		c.checkCopy(copied.Span(), c.info.Types[copied])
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
//
// A subject that is a name named nowhere else hands its value on to the
// binding, so its verdict waits like any by-value use of a name.
func (c *Checker) checkPayloadCopy(at base.Span, subject hir.Expr, t *types.Type) bool {
	copies := c.findNocopyCopies(subject, false, nil)
	if len(copies) == 0 || (len(copies) == 1 && c.deferMove(copies[0], at, t)) {
		return true
	}
	return c.checkCopy(at, t)
}

// A by-value use of a name, which moves the value if it is the name's only use
// and copies it otherwise. Where the copy would be reported is kept, so a copy
// it turns out to be reads in the order the checker found it.
type pendingMove struct {
	binding *Binding
	// The loops enclosing the use.
	loops int
	fun   *hir.Fun
	at    base.Span
	t     *types.Type
	// The position among the diagnostics a copy is reported at, and its place
	// among the copies a generic body makes.
	diag int
	seq  int
}

// Count a node that names a binding. A node is counted once however often it
// is checked.
func (c *Checker) countUse(at hir.Node, b *Binding) {
	if c.countedUses[at] {
		return
	}
	c.countedUses[at] = true
	c.nameUses[b]++
}

// Defer the verdict on a copy that is a by-value use of a name owning its
// value, and report whether it was deferred.
func (c *Checker) deferMove(copied hir.Expr, at base.Span, t *types.Type) bool {
	ident, isIdent := copied.(*hir.Ident)
	if !isIdent || !isOwnedName(c.info.Bindings[ident]) {
		return false
	}
	c.copySeq++
	c.pendingMoves = append(c.pendingMoves, pendingMove{
		binding: c.info.Bindings[ident],
		loops:   c.loops,
		fun:     c.funDecl,
		at:      at,
		t:       t,
		diag:    len(c.diags),
		seq:     c.copySeq,
	})
	return true
}

// isOwnedName reports whether a binding owns its value: a local, a parameter,
// or a match or try-else binding. A global outlives every use of it, and a
// capture lives in a closure that may run again and read it once more. A
// for-in binding never holds a nocopy value: iterating one by value is
// refused.
func isOwnedName(b *Binding) bool {
	switch b.Decl.(type) {
	case *hir.Let, *hir.Param, *hir.Block:
		return true
	default:
		return false
	}
}

// Settle the uses deferred since from: one that is its name's only use moves
// the value, every other one is the copy it looked like.
func (c *Checker) settleMoves(from int) {
	pending := slices.Clone(c.pendingMoves[from:])
	c.pendingMoves = c.pendingMoves[:from]
	// Backwards, so a diagnostic put in leaves the positions recorded before
	// it where they were.
	for i := len(pending) - 1; i >= 0; i-- {
		p := pending[i]
		if c.nameUses[p.binding] == 1 && p.loops == c.bindingLoops[p.binding] {
			continue
		}
		if !c.isCopyable(p.t) {
			d := *base.NewDiagnostic(p.at, "cannot copy value of nocopy type %s", c.qualify(p.t))
			c.diags = slices.Insert(c.diags, p.diag, d)
			continue
		}
		c.registerTypeParamCopiesAt(p.fun, p.at, p.t, p.seq)
	}
}

// Report a copy of a value whose type forbids it, and return whether the copy
// is allowed.
//
// A copy that a type param allows only by standing for a copyable type is
// registered instead, to be held against what each instance binds it to.
func (c *Checker) checkCopy(at base.Span, t *types.Type) bool {
	if !c.isCopyable(t) {
		c.errorAt(at, "cannot copy value of nocopy type %s", c.qualify(t))
		return false
	}
	c.registerTypeParamCopies(c.funDecl, at, t)
	return true
}

// isCopyable reports whether a value of the type may be duplicated: false for a
// declaration marked nocopy and for anything that contains one by value.
//
// A reference, a slice, or a raw pointer to a nocopy value is copyable: it
// duplicates the way to the value, never the value.
func (c *Checker) isCopyable(t *types.Type) bool {
	switch k := t.Kind.(type) {
	case types.StructType:
		if c.isDeclaredNocopy(t) {
			return false
		}
		for _, f := range k.Fields {
			if !c.isCopyable(f.Type) {
				return false
			}
		}
		return true
	case types.UnionType:
		if c.isDeclaredNocopy(t) {
			return false
		}
		for _, v := range k.Variants {
			if !c.isCopyable(v) {
				return false
			}
		}
		return true
	case types.ArrayType:
		return c.isCopyable(k.Elem)
	default:
		return true
	}
}

// Find the type params and associated types a value of the type holds by
// value, whose arguments decide whether isCopyable holds for an instance.
func findHeldTypeParams(t *types.Type, found []*types.Type) []*types.Type {
	switch k := t.Kind.(type) {
	case types.TypeParamType, types.AssocType:
		return append(found, t)
	case types.StructType:
		for _, f := range k.Fields {
			found = findHeldTypeParams(f.Type, found)
		}
		return found
	case types.UnionType:
		for _, v := range k.Variants {
			found = findHeldTypeParams(v, found)
		}
		return found
	case types.ArrayType:
		return findHeldTypeParams(k.Elem, found)
	default:
		return found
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
// A part counts only when its own type, the type it has before the context
// wraps it into a union, is nocopy or holds a type param that may stand for a
// nocopy type: `OpenErr.denied` returned from a function returning `!Handle`
// is a copyable enum value. A construction, a call result and an array built
// here are fresh, a `try` has checked its own payload, and an expression that
// never produces a value hands nothing on. A block, an `if`, a `match` and a
// `when` hand on what their branches produce, so each branch is a part of
// its own:
//
//	let h = if ok { Handle(1) } else { return Handle(2) }   -- fresh
//	let h = if ok { r.* } else { Handle(2) }                -- copies r.*
//
// A returned name moves out of the frame that dies with it, unless it names a
// module-level constant, which outlives every frame.
func (c *Checker) findNocopyCopies(e hir.Expr, returned bool, found []hir.Expr) []hir.Expr {
	t := c.info.Types[e]
	if isNever(t) || (c.isCopyable(t) && len(findHeldTypeParams(t, nil)) == 0) {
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
		// The try checks taking its payload out of the subject where it is
		// written, so what it hands on is accounted for already.
		return found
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
	case *hir.ValueWhen:
		for _, arm := range e.Arms {
			found = c.findNocopyCopies(arm.Body, returned, found)
		}
		if e.Else == nil {
			return found
		}
		return c.findNocopyCopies(e.Else, returned, found)
	}
	return append(found, e)
}

// A type param, or an associated type reached through one, that a generic
// body copies a value of, and where it first does.
type TypeParamCopy struct {
	Held *types.Type
	At   base.Span
	// When the checker found the copy, which decides which one is first.
	seq int
}

// One generic function instantiated with Args, in FunTypeParams order, where
// At is written inside the body of In (nil outside any).
type GenericUse struct {
	Fun  *hir.Fun
	Args []*types.Type
	At   hir.Node
	In   *hir.Fun
}

// A member named through the shape constraint of Self, a type param or an
// associated type, inside the body of In. Sig is the shape fun's signature
// for Self.
type ShapeUse struct {
	Self *types.Type
	Sig  *types.Type
	Name string
	In   *hir.Fun
}

// Register where fun's body copies a value of type t for each type param or
// associated type t holds by value, keeping the first copy of each, and return
// whether one was new.
func (c *Checker) registerTypeParamCopies(fun *hir.Fun, at base.Span, t *types.Type) bool {
	c.copySeq++
	return c.registerTypeParamCopiesAt(fun, at, t, c.copySeq)
}

// Register a copy like registerTypeParamCopies does, for one found when seq was
// counted. That may be before a copy registered already, which it then
// replaces as the first.
func (c *Checker) registerTypeParamCopiesAt(fun *hir.Fun, at base.Span, t *types.Type, seq int) bool {
	registered := false
	for _, held := range findHeldTypeParams(t, nil) {
		i := slices.IndexFunc(c.typeParamCopies[fun], func(p TypeParamCopy) bool { return p.Held == held })
		switch {
		case i < 0:
			c.typeParamCopies[fun] = append(c.typeParamCopies[fun], TypeParamCopy{Held: held, At: at, seq: seq})
			registered = true
		case seq < c.typeParamCopies[fun][i].seq:
			c.typeParamCopies[fun][i] = TypeParamCopy{Held: held, At: at, seq: seq}
		}
	}
	return registered
}

// Register the copies a generic body makes by handing its type params on to
// another generic.
//
// `f<T>` calling `g<U>` with U := T copies T wherever g copies U, and so does
// U := Box<T>, which holds a T. A member g names through U's constraint is
// one more generic it hands U on to: with U := Box<T> it is Box's own member,
// instantiated with T, and with U := T it is named through T's constraint in
// f. One use can depend on a copy that another use registers, so the uses are
// gone through until none registers anything new.
func (c *Checker) completeTypeParamCopies() {
	resolved := map[[2]int]bool{}
	for registered := true; registered; {
		registered = false
		for i := 0; i < len(c.genericUses); i++ {
			use := c.genericUses[i]
			m := c.buildUseSubst(use)
			for _, copied := range c.typeParamCopies[use.Fun] {
				held := c.reg.Substitute(copied.Held, m)
				registered = c.registerTypeParamCopies(use.In, use.At.Span(), held) || registered
			}
			for j := 0; j < len(c.shapeUses); j++ {
				su := c.shapeUses[j]
				if su.In != use.Fun || resolved[[2]int{i, j}] {
					continue
				}
				resolved[[2]int{i, j}] = true
				registered = true
				self, sig := c.reg.Substitute(su.Self, m), c.reg.Substitute(su.Sig, m)
				if ref, isRef := self.Kind.(types.RefType); isRef {
					self = ref.Elem
				}
				if isOpenType(self) {
					// A recursive generic hands a param on to itself, so a
					// member it already names stays a single entry.
					handed := ShapeUse{Self: self, Sig: sig, Name: su.Name, In: use.In}
					if !slices.Contains(c.shapeUses, handed) {
						c.shapeUses = append(c.shapeUses, handed)
					}
					continue
				}
				b, found := c.info.FindMember(c.reg, self, su.Name)
				if !found {
					// A type argument in error has no members, and it is
					// reported already.
					continue
				}
				// A member of no generic declaration was checked as written.
				member := base.Cast[*hir.Fun](b.Decl)
				args, _ := c.info.BuildShapeMemberTypeArgs(c.reg, member, sig)
				// A body that names one member twice, or on two params bound
				// to one type, reaches one member instance, which is one use.
				known := slices.ContainsFunc(c.genericUses, func(u GenericUse) bool {
					return u.Fun == member && u.At == use.At && u.In == use.In && slices.Equal(u.Args, args)
				})
				if args != nil && !known {
					c.genericUses = append(c.genericUses, GenericUse{Fun: member, Args: args, At: use.At, In: use.In})
				}
			}
		}
	}
}

// Report each nocopy type a generic function copies a value of in one of its
// instances, where the instance is written.
//
// The uses are dropped once reported, so a statement checked after its modules
// reports only its own.
func (c *Checker) reportNocopyTypeArgs() {
	for _, use := range c.genericUses {
		// A method is named with its owner: `List.swap` copies where it calls
		// `Slice.swap`, and two bare `swap`s would read as one.
		name := use.Fun.Name.Name
		if use.Fun.Owner.Name != "" {
			name = use.Fun.Owner.Name + "." + name
		}
		m := c.buildUseSubst(use)
		for _, copied := range c.typeParamCopies[use.Fun] {
			if arg := c.reg.Substitute(copied.Held, m); !c.isCopyable(arg) {
				c.errorf(use.At, "cannot copy value of nocopy type %s: %s copies its %s at %s",
					c.qualify(arg), name, copied.Held, copied.At)
			}
		}
	}
	c.genericUses = nil
}

// Build the substitution that maps a use's function's type params onto the
// arguments the use binds them to.
func (c *Checker) buildUseSubst(use GenericUse) map[*types.Type]*types.Type {
	params := c.info.FunTypeParams[use.Fun]
	m := make(map[*types.Type]*types.Type, len(params))
	for i, p := range params {
		m[p] = use.Args[i]
	}
	return m
}
