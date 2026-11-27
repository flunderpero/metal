// Package lifetime rejects programs in which a reference can outlive the
// storage it points into.
//
// The analysis runs on MIR, after monomorphization: every callee is a
// concrete function, every implicit operation is an explicit node, and every
// storage access is a Place.
//
// # Storage is a region
//
// A region is one piece of memory with one lifetime:
//
//	let x = 1                -- the slot of x: dies when the block declaring x exits
//	let @a = Arena()         -- the arena's memory: dies when the block creating it exits
//	let g = 42  (module)     -- a global: never dies
//	fun f(p &Int) ...        -- caller storage behind p: outlives the whole body
//	fun f() noescape &T      -- a confined result: dies with the block the call sits in
//	case A &x: ...           -- the arm: a by-reference binding dies with it
//	fun[n]() Int { n }       -- the closure's captures, as its maker sees them: die with the frame
//	  (inside its body)      -- the same captures, behind the body's first parameter: die with the body
//	extern fun c() Ptr<U8>   -- unknown memory: never dies
//
// A struct is told apart by field. Its PARTS are its fields, through the
// structs it holds by value, and each part of a local is a region of its own.
// The parts die together and differ only in what they reach.
//
//	let p = Pair(&x, &y)     -- two regions: `p.a` and `p.b`
//	let w = Wrap(p, &z)      -- three: `w.p.a`, `w.p.b` and `w.s`
//
// An arena hands out storage like a block declares locals: what one
// expression allocates is storage of its own, told apart by field, and it
// dies with the arena. An expression in a loop allocates the same storage
// every iteration, as a local declared there is the same slot.
//
//	let p = @a.new(Pair(&x, &y))    -- two regions: `p.a` and `p.b`
//	let q = @a.new(Pair(&x, &y))    -- two more, apart from p's
//
// A union and an array are one region each, whatever they hold.
//
// # Reach
//
// The REACH of a value is the set of regions it may point at directly. The
// reach of a REGION is where a value read out of it may point, which is the
// same question asked of storage instead of a value. A value's is computed
// from the expression and thrown away. A region's is kept and only grows, and
// it is what the two rules below read and write.
//
//	&x                     {slot of x}                (every part of x)
//	&x.f                   {slot of x.f}              (the parts of x that f holds)
//	&arr[i]                {slot of arr}              (an array is one region)
//	x.f                    reach(slot of x.f)
//	p.*, p.f, s[i]         reach(reach(p))            (a slice is a pointer to its backing)
//	arr[lo..hi]            {slot of arr}              (slicing an array borrows the array)
//	Foo(a, b)              reach(a) and reach(b)      (a struct value keeps one set per part)
//	U(v), [a, b]           reach(v), reach(a) | reach(b)
//	@a.new(v)              {what it allocated}        and its reach grows by reach(v)
//	fun[c]() { .. }        {env}                      and reach(env) grows by reach(c)
//	42, x.len, an Int      {}                         (a value whose type cannot hold a pointer reaches nothing)
//
// # Two rules decide everything
//
// STORE: `dst = v` requires every region in reach(v) to outlive every region
// the destination lives in. Then the destination's reach grows by reach(v).
// A struct is stored part by part.
//
//	mut y = &x
//	{
//	    let z = 1
//	    y = &z             -- the slot of z dies before the slot of y: rejected
//	}
//
// LEAVE: a block's value must not reach a region that dies with the block,
// and a returned value must reach only regions that outlive the body.
//
//	fun f() &Int {
//	    let x = 1
//	    &x                 -- the slot of x dies with the body: rejected
//	}
//
// Checking the direct reach is enough because every store was checked: what
// a region reaches outlives the region.
//
// # Order does not matter
//
// Reach only grows, so a body is walked until nothing changes. There are no
// forks at `if`, no joins, no loop states. A slot that held a long-lived
// value and later a short-lived one counts as holding both.
//
// # Calls
//
// A function's effects are read off its solved graph and said in SLOTS: slot
// i at depth d is what argument i points at after d dereferences. A call site
// binds the slots to the arguments' reach and replays them.
//
//	fun set(a &mut &Int, b &Int) void { a.* = b }    -- slot {0,0} receives slot {1,0}
//	set(&mut y, &z)                                  -- so reach(slot of y) grows by {slot of z}
//
// Slots are why effects need no vocabulary of their own: {i,d} is a piece of
// storage the caller can name, and everything the caller then does with it is
// the ordinary store rule. All functions are solved together until their
// effects stop growing.
//
// A slot names a struct one part at a time as well, on either side of the
// first reference: a part of the argument itself, and a part of the struct
// that one points at. Any deeper, a struct is one piece.
//
//	fun first(p Pair) &Int { p.a }           -- returns part `a` of argument 0
//	fun name(f &Foo) Str { f.name }          -- returns what `name` of the Foo behind argument 0 holds
//	fun pair(a &Int, b &Int) Pair { .. }     -- part `a` of the result is {0,0}, part `b` is {1,0}
//
// In an arena a slot names, a slot can also name what one expression of the
// body allocated there. The call site makes storage of its own for it, as it
// would for its own allocation, and it dies with the arena passed in.
//
//	fun make(@a Arena) &mut Pair { @a.new(..) }   -- returns what `@a.new` allocated in {0,0}
//	let p = make(@a)                              -- storage this call allocated in @a
//
// A function handing on what its callee allocated names it by the same
// expression. However deep or recursive the calls, the names are the
// program's allocating expressions, so the effects settle.
//
// # Fun values
//
// A closure is a struct holding the captures and a function taking that
// struct as its first parameter. Inside the body the captures are storage
// that dies with the body, so handing back a reference into it is rejected
// there, and the effects say which capture a write went through.
//
//	fun[v]() &Int { &v.n }        -- the address of a capture: rejected at the closure
//	fun[outer]() &Int { outer }   -- what a capture points at: an ordinary effect
//
// The literal is a call of the body with the captures as arguments, and it
// replays the effects like any call: what the body writes through one
// capture into what another points at lands where both are known. A call
// through a fun value knows nothing about the body behind it and gets the
// worst the type allows: it reads every capture one dereference in, for the
// result alone, and writes into none.
//
// One rule is left over, and it is the one thing a fun type does not say: a
// closure body must not pass a REFERENCE between its captures and its
// arguments. It may neither store an argument into a capture nor store what a
// capture points at into an argument. A value is copied and harms nothing.
// So a call deposits nothing into the captures and nothing captured into the
// arguments, whoever the callee is. checkContextRules reports a body that
// breaks it, at the parameter involved.
//
//	fun[&mut cell](s &Int) void { cell.* = s }          -- rejected at `s`
//	fun[&local](out &mut &Int) void { out.* = local }   -- rejected at `out`
//	let upper = fun[@outer](s Str) Str { s.repeat(1, @outer) }
//	upper("ab".repeat(2, @inner))                -- `s` cannot be kept: `@inner` may be shorter
//
// The worst case a signature allows is: read everything the arguments reach,
// hand it back, and store it wherever a `&mut`, `[]mut`, allocator or fun
// value lets a body store, each value only where its type fits. A function
// with no body is foreign and gets exactly that.
//
// # Raw pointers
//
// A reference says which field it points at. A raw pointer does not: it can
// be moved to the field beside it, and cast to a struct with other fields. So
// storage a raw pointer was made into is one piece from then on, whichever
// part the pointer was made from.
//
//	let raw = ffi.ref_ptr(&pair.a)     -- {pair.a, pair.b}, and `pair.a` reads both from now on
//
// A function that makes one into caller storage says so in its effects, and
// the call makes that storage one piece for the caller. A call that cannot
// see the body assumes it of every pointer it hands over.
//
//	fun beside(q &&Int) &Int { ffi.ref_ptr(q).offset(1).read() }
//	beside(&pair.a)                    -- `pair` is one piece from here on
//
// # Diagnostics
//
// A region remembers the first `&` that borrowed it, and every entry of a
// reach remembers the step that put it there. A report blames the borrow and
// narrates the steps to the escape.
//
// # Beyond escapes
//
// A `noescape` parameter is checked on the solved effects.
//
// A `noescape` result is a borrowed view of an object. The reference dies
// with the block the call sits in, and what is read through it may be stored
// back into the object it points at and nowhere else.
//
//	let s = names.as_slice()
//	s[0] = s[1]          -- back into the list: fine
//	keep = s[1]          -- out of the list: rejected
//
// A call through a fun value cannot see the body. Of a `noescape` argument it
// assumes two things and no more: the storage the argument points at may hold
// its references in other places than before, and the body may have allocated
// in an arena the argument reaches. A fun value's body that stores a reference
// it got through a `noescape` parameter back into that parameter in any other
// way is rejected.
//
//	fun(p noescape &mut Pair) void { p.a = p.b }                 -- fine
//	fun(l noescape &mut List) void { l.push(1) }                 -- fine
//	fun(o noescape &mut Obj) void { o.shared.back = o.extra }    -- rejected
//
// Union tag stability is the one rule here that is not about storage
// outliving a reference. A `case A &mut x` binding reads the matched storage
// AS the variant the arm selected, so the tag has to stay put while the
// binding is live. Mutating the payload through the binding keeps the tag and
// is legal. A write that changes which type lives at that address is not:
//
//	match &mut u {
//	    case A &mut x: {
//	        u = U(B(2))   -- rejected here
//	        x.v           -- would read B's bytes as an A
//	    }
//	}
//
// The walk keeps the by-reference bindings live at each point, and every
// whole-union write, from a store or a call, is checked against them where it
// happens. That the binding must not outlive its arm is the other half, and it
// is an ordinary lifetime fact: the binding borrows the arm, so the leave and
// store rules report it.
package lifetime

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/mir"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// The five escape channels, spelled as the diagnostic prints them.
const (
	escBlockResult = "via block result"
	escReturn      = "via return"
	escMutation    = "via mutation of outer variable"
	escDeref       = "via deref assignment"
	escArena       = "via arena allocation"
)

// How many dereference steps of caller storage a chain names one by one.
//
// The last region points at itself, so it stands for its own depth and every
// depth beyond. That is what makes a recursive body settle: one walking a
// link deeper each round would otherwise name a new slot forever. Binding
// that last slot reads everything beyond it (follow), so no value is unsound
// and a larger one only names more depths apart.
const maxDepth = 8

// Check every function of the program and return the diagnostics.
func Analyze(prog *mir.Program) base.Diagnostics {
	a := &analysis{
		graphs:      map[*mir.Fun]*graph{},
		regions:     0,
		reported:    map[reportKey]bool{},
		diags:       nil,
		allocations: map[mir.Expr]*allocation{},
		unseen:      &allocation{id: -1, t: nil},
	}
	var funs []*mir.Fun
	if prog.ConstInit != nil {
		funs = append(funs, prog.ConstInit)
	}
	funs = append(funs, prog.Funs...)
	// A generic function nothing instantiated has only its pseudo-instance,
	// which is analyzed exactly like a real one.
	funs = append(funs, prog.Abstract...)
	for _, f := range funs {
		a.graphs[f] = a.newGraph(f)
	}
	a.solve(funs)
	for _, f := range funs {
		g := a.graphs[f]
		g.report = true
		g.walkBody()
		g.verifyReach()
		g.checkNoescapeParams()
		g.checkContextRules()
	}
	return a.diags
}

// The program-wide state: one graph per function and the diagnostics.
//
// No region is shared between graphs. What one function knows about another
// is that function's effects and nothing else.
type analysis struct {
	graphs  map[*mir.Fun]*graph
	regions int
	// Dropping a repeat of one message at one span is what turns one escape
	// in a generic body into one diagnostic across its instances.
	reported map[reportKey]bool
	diags    base.Diagnostics
	// Every expression met so far that allocates in an arena.
	allocations map[mir.Expr]*allocation
	// What a body nobody can see allocated in an arena it was handed. One
	// name for all of them keeps what callers replay small.
	unseen *allocation
}

// An expression that allocates in an arena. What it allocated keeps this name
// through every call that hands it on, which is how a caller tells it apart
// from everything else in the arena.
type allocation struct {
	// The order the allocations were met in, which is what slots sort by.
	id int
	// What it allocates.
	t *types.Type
}

type reportKey struct {
	span    base.Span
	message string
}

// Solve every function together: walk each until its reach is stable, then
// repeat the round while any effects grew. A callee contributes its effects
// so far, empty at first, which is the optimistic fixpoint recursion needs.
// Reach and effects only grow, so the order functions are walked in changes
// how many rounds it takes and never the answer.
//
//	fun pick(s []Int, t []Int, n Int) []Int { if n <= 0 { t } else { pick(t, s, n - 1) } }
//	-- round 1: returns t's storage. round 2: the self call swaps, returns both. stable
func (a *analysis) solve(funs []*mir.Fun) {
	for {
		grew := false
		for _, f := range funs {
			g := a.graphs[f]
			for {
				g.changed = false
				g.walkBody()
				if !g.changed {
					break
				}
			}
			if g.extractEffects() {
				grew = true
			}
		}
		if !grew {
			return
		}
	}
}

// One piece of storage with one lifetime.
type Region struct {
	id   int
	kind regionKind
	// The Scope block the region dies with. Nil means it outlives every block
	// of the function: caller storage, globals, unknown memory.
	scope *mir.Block
	// The slot a call site names caller storage by (kindCaller).
	at slot
	// The fields that lead to this region from the storage it is one part of,
	// outermost first. Empty for storage a field read does not pick apart,
	// which a struct becomes once a raw pointer is made into it.
	path []fieldStep
	// Every part of that storage, this one included. Nil for a region that is
	// not a part of anything.
	whole []*Region
	// Where a value read out of this storage may point.
	reach Regions
	// The first `&` that borrowed the region. Reports blame it.
	anchor *base.Span
	// The capture that bounds a closure env's lifetime (kindEnv), nil when
	// the env lives as long as the frame.
	boundBy *Region
	// Whether the env (kindEnv) belongs to the closure an f-string was lowered
	// to. A report then speaks of the f-string, which is what was written.
	fstring bool
	// What the `noescape` result points at whose content this region stands
	// for (kindConfinedRead).
	object Regions
}

type regionKind uint8

const (
	kindSlot         regionKind = iota // a local's slot
	kindTemp                           // an array value only a subslice ever names
	kindArena                          // an arena, which its handle points at
	kindAlloc                          // what one expression allocated in an arena
	kindEnv                            // a closure's captures, as its maker sees them
	kindContext                        // a closure's captures, as its own body sees them
	kindConfined                       // a `noescape` call result
	kindConfinedRead                   // what was read through a `noescape` call result
	kindArm                            // the arm a by-reference match binding lives in
	kindCaller                         // caller storage behind a parameter
	kindGlobal                         // a module-level let
	kindUnknown                        // memory nobody can see
)

func (a *analysis) newRegion(kind regionKind, scope *mir.Block) *Region {
	a.regions++
	return &Region{
		id: a.regions, kind: kind, scope: scope,
		at:   slot{index: -1, part: 0, behind: 0, depth: 0, alloc: nil, allocPart: 0},
		path: nil, whole: nil, reach: Regions{}, anchor: nil, boundBy: nil, fstring: false,
		object: nil,
	}
}

// Make the storage of one value: a region per part, each knowing the fields
// that lead to it and the parts beside it.
//
//	let p = Pair(&x, &y)     -- two regions, one for `p.a` and one for `p.b`
//	let n = 1                -- one region
func (a *analysis) newParts(kind regionKind, of []part, scope *mir.Block) []*Region {
	out := make([]*Region, len(of))
	for j, p := range of {
		out[j] = a.newRegion(kind, scope)
		out[j].path, out[j].whole = p.path, out
	}
	return out
}

// Reports whether region x lives at least as long as region r.
//
// An unscoped region outlives everything. Among scoped ones the block tree
// decides: an enclosing block dies later.
func (g *graph) outlives(x, r *Region) bool {
	if x.scope == nil {
		return true
	}
	if r.scope == nil {
		return false
	}
	return g.encloses(x.scope, r.scope)
}

// Reports whether outer is inner or one of its enclosing Scope blocks.
//
// The function body encloses every block and has no parent, which is what
// ends the walk.
func (g *graph) encloses(outer, inner *mir.Block) bool {
	for b := inner; b != nil; b = g.parent[b] {
		if b == outer {
			return true
		}
	}
	return false
}

// One step of a value's journey, linked to the steps before it. The list is
// persistent and shared, so a step IS the whole history up to that point.
type Hop struct {
	prev *Hop
	span base.Span
	what string
}

// A set of regions, each tagged with the step that brought it here.
//
// Merging keeps the receiver's tag for a region already present, so the
// first step recorded wins and merges are deterministic.
type Regions map[*Region]*Hop

// Add every region of other that is missing. Reports whether any was.
func (r Regions) add(other Regions) bool {
	grew := false
	for x, hop := range other {
		if _, has := r[x]; !has {
			r[x] = hop
			grew = true
		}
	}
	return grew
}

func (r Regions) union(other Regions) Regions {
	out := Regions{}
	out.add(r)
	out.add(other)
	return out
}

// Extend every tag by one step, in a copy.
func (r Regions) step(span base.Span, what string) Regions {
	out := make(Regions, len(r))
	for x, hop := range r {
		out[x] = &Hop{prev: hop, span: span, what: what}
	}
	return out
}

// The regions in a fixed order, which every report and every walk over a set
// uses so that output does not depend on map iteration.
func (r Regions) sorted() []*Region {
	out := make([]*Region, 0, len(r))
	for x := range r {
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b *Region) int { return a.id - b.id })
	return out
}

// Dereference: where a value read out of this storage may point.
//
// A value read through a pointer got here the way the pointer did, after the
// way it got into that storage, so the two histories are spliced.
func (r Regions) deref() Regions {
	out := Regions{}
	for _, x := range r.sorted() {
		for y, hop := range x.reach {
			if _, has := out[y]; !has {
				out[y] = spliceHops(hop, r[x])
			}
		}
	}
	return out
}

// Keep what one part of a value can name, given the fields that lead to it.
//
// A region is dropped only when it stands for a different field of one of
// those structs. Everything else is storage a field read does not pick apart,
// and a field is part of its struct's storage, so it stays.
//
//	p.a      of {p.a, p.b}       {p.a}
//	r.a      of {the arena}      {the arena}
func (r Regions) selectPart(path []fieldStep) Regions {
	for _, want := range path {
		kept := Regions{}
		for x, hop := range r {
			other := slices.ContainsFunc(x.path, func(have fieldStep) bool {
				return have.of == want.of && have.field != want.field
			})
			if !other {
				kept[x] = hop
			}
		}
		r = kept
	}
	return r
}

// What a slot of this depth names: the set after that many dereferences.
//
// The last link of a caller chain points at itself and so stands for its
// depth and every depth beyond, which is what a body writing deeper than
// maxDepth records. Binding it takes everything reachable from there, so a
// shorter chain only ever names more storage than the body meant.
func (r Regions) follow(depth int) Regions {
	out := r
	for range depth {
		out = out.deref()
	}
	if depth == maxDepth {
		out = out.reachable()
	}
	return out
}

// Everything reachable from the set through any number of dereferences, the
// set itself included.
//
// Each step continues the history of the step before it, the same way one
// dereference does, so a trace through it reads in flow order.
func (r Regions) reachable() Regions {
	out := Regions{}
	out.add(r)
	todo := r.sorted()
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, y := range x.reach.sorted() {
			if _, seen := out[y]; !seen {
				out[y] = spliceHops(x.reach[y], out[x])
				todo = append(todo, y)
			}
		}
	}
	return out
}

func (r Regions) hasKind(kind regionKind) bool {
	for x := range r {
		if x.kind == kind {
			return true
		}
	}
	return false
}

func (r Regions) hasAny(other Regions) bool {
	for x := range r {
		if _, has := other[x]; has {
			return true
		}
	}
	return false
}

// What a value may point at, one set per part of its type.
//
// A single set is a value nobody told apart: it stands for every part. No set
// at all is a value that points at nothing.
//
//	Pair(&x, &y)       [{slot of x}, {slot of y}]
//	&x                 [{slot of x}]
//	make_pair()        [what an unknown body may hand back]   every part may point there
type Reach []Regions

// Everything the value may point at, whichever part holds it.
func (v Reach) all() Regions {
	if len(v) == 1 {
		return v[0]
	}
	out := Regions{}
	for _, part := range v {
		out.add(part)
	}
	return out
}

// What part j of the value may point at.
func (v Reach) part(j int) Regions {
	if len(v) > 1 {
		return v[j]
	}
	return v.all()
}

func (v Reach) union(other Reach) Reach {
	out := make(Reach, max(len(v), len(other)))
	for j := range out {
		out[j] = v.part(j).union(other.part(j))
	}
	return out
}

// One function's graph: its regions and, while walking, the innermost open
// Scope block.
type graph struct {
	*analysis
	fun *mir.Fun
	// The regions of this function, each keyed by what it stands for: a MIR
	// node (the arena, env, confined result or temporary that node creates),
	// or a switch candidate (its arm).
	regions map[any]*Region
	// The slot of every local, one region per part of its type.
	slots map[*mir.Local][]*Region
	// What each allocation made in each arena, one region per part of what it
	// allocates, apart for every site it happened at.
	allocs map[allocKey][]*Region
	// The two regions no block owns: the module-level lets, and memory nobody
	// can see.
	//
	// What lands in them is caller storage, which only this function's
	// parameters name, so every graph has its own pair.
	//
	//	fun run(sw &mut StrWriter, f fun(noescape &mut StrWriter) void) void { f(sw) }
	//	-- what f captured, {1,1}, may end up in memory nobody can see
	global  *Region
	unknown *Region
	// Every region of kindCaller, one chain per slot the body can name, each
	// indexed by depth.
	chains [][]*Region
	// The innermost enclosing Scope block of every Scope block met so far.
	parent map[*mir.Block]*mir.Block
	cur    *mir.Block
	// The block that is one iteration of the innermost loop being walked, and
	// whether the walk is still looking for it. Storage a second iteration
	// writes over dies with that block.
	loop     *mir.Block
	claiming bool
	// The union of every `return` value's reach, for the effects.
	returns Reach
	// Whether the last walk grew some region's reach, the fixpoint flag.
	changed bool
	// Whether this walk reports. Only the last walk over a stable graph does.
	report bool
	// The storage by-reference matches read as one variant at the point being
	// walked, which a whole-union write is checked against.
	open    []openBind
	effects *FunEffects
}

func (a *analysis) newGraph(f *mir.Fun) *graph {
	g := &graph{
		analysis: a, fun: f, regions: map[any]*Region{}, slots: map[*mir.Local][]*Region{},
		allocs: map[allocKey][]*Region{},
		global: a.newRegion(kindGlobal, nil), unknown: a.newRegion(kindUnknown, nil),
		chains: nil,
		parent: map[*mir.Block]*mir.Block{}, cur: nil, loop: nil, claiming: false,
		returns: nil, changed: false, report: false,
		open: nil, effects: newFunEffects(len(parts(f.Return))),
	}
	g.global.reach = Regions{g.global: nil}
	g.unknown.reach = Regions{g.unknown: nil}
	for i, p := range f.Params {
		if !carries(p.Type) {
			continue
		}
		// An argument is held in the parameter's slot. The captures of a
		// closure are held in storage of the body's own, which its context
		// parameter points at: they behave like ordinary arguments, a by-value
		// capture being a copy here and a by-reference capture pointing where
		// the maker's did.
		//
		//	fun[v]() &Int { &v.n }      -- the address of a local: rejected here
		//	fun[outer]() &Int { outer } -- an argument handed back: fine
		held, of := g.slot(p), p.Type
		if f.Closure && i == 0 {
			of = base.Cast[types.RefType](p.Type.Kind).Elem
			held = g.newParts(kindContext, parts(of), f.Body)
			for _, here := range held {
				g.slot(p)[0].reach[here] = nil
			}
		}
		for j, pt := range parts(of) {
			if carries(pt.t) {
				held[j].reach = g.callerStorage(i, j, pt.t)
			}
		}
	}
	return g
}

// The caller storage one part of an argument points at: a chain the body
// cannot see the end of, holding what the part points at, what that holds,
// and so on. The last link points at itself, which is what makes it stand
// for every depth beyond.
//
//	fun f(s []&Int) ...     -- {0,0} the backing, {0,1} the referents, {0,2} ...
//
// A struct behind a reference is told apart like one in a local, so it has
// one chain per part.
//
//	fun f(p &Pair) ...      -- `p.a`, what `p.a` holds, ... and the same for `p.b`
func (g *graph) callerStorage(index, part int, t *types.Type) Regions {
	out := Regions{}
	for behind, head := range g.newParts(kindCaller, partsBehind(t), nil) {
		chain := make([]*Region, maxDepth+1)
		chain[0] = head
		for d := 1; d <= maxDepth; d++ {
			chain[d] = g.newRegion(kindCaller, nil)
		}
		for d, r := range chain {
			r.at = slot{index, part, behind, d, nil, 0}
			r.reach[chain[min(d+1, maxDepth)]] = nil
		}
		g.chains = append(g.chains, chain)
		out[head] = nil
	}
	return out
}

// Compute reach for the body once, from the top.
func (g *graph) walkBody() {
	g.returns = g.returns.union(g.reachBlock(g.fun.Body))
}

// The regions a local's slot is, one per part of its type.
//
// MIR records the block a local is declared in. A parameter has none: it
// lives for the whole function.
func (g *graph) slot(l *mir.Local) []*Region {
	if made, has := g.slots[l]; has {
		return made
	}
	scope := g.fun.Body
	if l.DeclaredIn != nil {
		scope = l.DeclaredIn
	}
	g.slots[l] = g.newParts(kindSlot, parts(l.Type), scope)
	return g.slots[l]
}

// The region one MIR node creates, made on first demand.
//
// Memoizing by node is what makes the region an identity rather than a fresh
// value per walk: an `Arena()` in a loop body is walked once per fixpoint
// pass, and a fresh region each pass would grow the reach forever.
func (g *graph) regionAt(key any, kind regionKind, scope *mir.Block) *Region {
	if r, made := g.regions[key]; made {
		return r
	}
	r := g.newRegion(kind, scope)
	g.regions[key] = r
	return r
}

// The storage one allocation made in arena r at site, one region per part of
// what it allocates, which dies with the arena. The site is the expression
// that allocates, or a call whose callee did.
//
// An arena the caller handed in is caller storage, so what the body
// allocates there is too, named by the allocation. A call makes storage of
// its own for it, in the arena it passed.
//
//	fun make(@a Arena) &mut Pair { @a.new(Pair(..)) }    -- returns what `@a.new` allocated in {0,0}
//
// Anything else a handle may point at is storage that could not be told
// apart from an arena, and what is allocated there lands in it whole.
func (g *graph) allocated(site mir.Expr, alloc *allocation, r *Region) []*Region {
	if r.kind != kindArena && (r.kind != kindCaller || r.at.alloc != nil) {
		return slices.Repeat([]*Region{r}, len(parts(alloc.t)))
	}
	key := allocKey{site: site, alloc: alloc, arena: r}
	if made, has := g.allocs[key]; has {
		return made
	}
	kind := kindAlloc
	if r.kind == kindCaller {
		kind = kindCaller
	}
	made := g.newParts(kind, parts(alloc.t), r.scope)
	for i, p := range made {
		// The arena reaches what it handed out, which is all a body that only
		// sees the arena, behind a fun value or foreign, can hand back.
		r.reach[p] = nil
		if kind == kindCaller {
			p.at = r.at
			p.at.alloc, p.at.allocPart = alloc, i
		}
	}
	g.changed = true
	g.allocs[key] = made
	return made
}

type allocKey struct {
	site  mir.Expr
	alloc *allocation
	arena *Region
}

// Compute the reach of one expression, walking children for their effects.
//
// One case per MIR node. Statement-like nodes and nodes of a type that
// cannot hold a pointer yield nothing. The nodes that can tell the parts of a
// struct value apart are reachByPart's, and are read whole here.
func (g *graph) reach(e mir.Expr) Regions { //nolint:gocyclo,funlen // one case per MIR node
	switch e := e.(type) {
	case *mir.Block, *mir.Load, *mir.StructMake, *mir.If, *mir.Switch, *mir.Call:
		return g.reachByPart(e).all()
	case *mir.Store:
		dst := g.storage(e.Place)
		val := g.reachByPart(e.Value)
		if embedsUnion(e.Place.Type()) {
			g.markRetag(e, dst)
		}
		// A store into a compiler temporary is invisible in the source and
		// adds no step. A named one narrates the flow.
		step := ""
		if name := rootName(e.Place); name != "" {
			step = fmt.Sprintf("stored into `%s` here", name)
		}
		// Each part of the value goes into the regions that can hold it.
		for j, p := range parts(e.Place.Type()) {
			g.store(dst.selectPart(p.path), val.part(j), storeChannel(e.Place), e.Span(), step)
		}
		return Regions{}
	case *mir.AddrOf:
		return g.borrow(g.storage(e.Place), e.Span(), true)
	case *mir.UnionMake:
		if e.Value == nil {
			return Regions{}
		}
		return g.reach(e.Value).step(e.Span(), "wrapped into a union here")
	case *mir.ArrayMake:
		out := Regions{}
		for _, el := range e.Elems {
			out.add(g.reach(el))
		}
		return out
	case *mir.ArrayFill:
		if e.Value == nil {
			return Regions{}
		}
		return g.reach(e.Value)
	case *mir.SliceMake:
		return g.reachSliceMake(e)
	case *mir.Loop:
		// One iteration is the first scope the loop opens. `loop` opens it
		// directly, while a `for` is lowered into a wrapper holding the step
		// and the test, and the scope is the branch that runs the body.
		prevLoop, prevClaiming := g.loop, g.claiming
		g.loop, g.claiming = nil, true
		g.reach(e.Body)
		g.loop, g.claiming = prevLoop, prevClaiming
		return Regions{}
	case *mir.Return:
		// The LEAVE rule for a return: every region scoped to the function
		// dies with it, so the value may only reach unscoped ones.
		val := g.reachByPart(e.Value)
		val = g.leave(val, func(r *Region) bool { return r.scope != nil }, escReturn, e.Value.Span())
		g.returns = g.returns.union(val)
		return Regions{}
	case *mir.CallIndirect:
		return g.reachCallIndirect(e)
	case *mir.ClosureMake:
		return g.reachClosureMake(e)
	case *mir.FunValue:
		// A call through the value cannot see the body, so the body is held
		// to what such a call assumes of a `noescape` argument. The value
		// has its function's type wherever it ends up, so it is held to that
		// even where the fun type asked for does not say `noescape`. A
		// function with no body is foreign and has none to hold to it.
		if callee := g.graphs[e.Fun]; g.report && callee != nil {
			for i, p := range e.Fun.Params {
				if e.Fun.IsNoescape(i) && callee.effects.storesBackInto(i) {
					g.reportAt(e.Span(), fmt.Sprintf(
						"`%s` stores a reference it got through its noescape parameter %q back into %q, "+
							"so it cannot be a fun value",
						e.Fun.Name, p.Name, p.Name), nil)
				}
			}
		}
		// A named fun captures nothing, so its value points at no storage.
		return Regions{}
	case *mir.ArenaCreate:
		r := g.regionAt(e, kindArena, g.cur)
		return Regions{r: &Hop{prev: nil, span: e.Span(), what: "arena created here"}}
	case *mir.ArenaAlloc:
		t := base.Cast[types.RefType](e.Type().Kind).Elem
		return g.allocate(e, e.Arena, t, g.reachByPart(e.Value))
	case *mir.ArenaSliceNew:
		g.reach(e.Len)
		var val Reach
		if e.Default != nil {
			val = g.reachByPart(e.Default)
		}
		t := base.Cast[types.SliceType](e.Type().Kind).Elem
		return g.allocate(e, e.Arena, t, val)
	case *mir.ArenaGrow:
		// Growing copies the old elements into the new allocation, so what
		// each part of the old ones holds is what that part receives. When
		// the old slice is the last thing the arena handed out, it is
		// extended where it lies instead, so the result is either.
		t := base.Cast[types.SliceType](e.Type().Kind).Elem
		old := g.reach(e.Slice)
		var val Reach
		for _, p := range parts(t) {
			val = append(val, old.selectPart(p.path).deref())
		}
		g.reach(e.NewLen)
		if e.Default != nil {
			val = val.union(g.reachByPart(e.Default))
		}
		return g.allocate(e, e.Arena, t, val).union(old)
	case *mir.ArenaDestroy:
		g.reach(e.Arena)
		return Regions{}
	case *mir.PtrCast:
		return g.lump(g.reach(e.Value))
	case *mir.PtrOffset:
		out := g.lump(g.reach(e.Ptr))
		g.reach(e.Offset)
		return out
	case *mir.PtrAsSlice:
		out := g.lump(g.reach(e.Ptr))
		g.reach(e.Len)
		return out
	case *mir.SlicePtr:
		return g.lump(g.reach(e.Slice))
	case *mir.Len:
		g.reach(e.Value)
		return Regions{}
	case *mir.PtrToInt:
		g.reach(e.Value)
		return Regions{}
	case *mir.EnumFromTag:
		g.reach(e.Value)
		return Regions{}
	case *mir.EnumData:
		// The table it lives in is a constant global, which nothing outlives.
		g.reach(e.Value)
		return Regions{}
	case *mir.Binary:
		g.reach(e.LHS)
		g.reach(e.RHS)
		return Regions{}
	case *mir.Unary:
		g.reach(e.Operand)
		return Regions{}
	case *mir.Panic:
		g.reach(e.Message)
		return Regions{}
	case *mir.Break, *mir.Continue, *mir.EmptySliceMake, *mir.IntConst, *mir.FloatConst,
		*mir.BoolConst, *mir.StrConst, *mir.PtrNull, *mir.TypeLayout:
		return Regions{}
	default:
		panic(base.Errorf("lifetime: unhandled MIR node %T", e))
	}
}

// Compute the reach of one expression part by part.
//
// A struct value keeps its fields apart on the way from where it is made to
// where it is stored, and these are the nodes it can travel through: a read,
// a literal, a block, the two joins and a call. Any other node yields one set
// for the whole value.
//
//	let p = Pair(&x, &y)       -- p.a receives {slot of x} and p.b {slot of y}
//	let q = if c { p } else { Pair(&y, &y) }
//	                           -- q.a receives {slot of x, slot of y} and q.b {slot of y}
func (g *graph) reachByPart(e mir.Expr) Reach {
	switch e := e.(type) {
	case *mir.Block:
		return g.reachBlock(e)
	case *mir.Load:
		storage := g.storage(e.Place)
		of := parts(e.Type())
		out := make(Reach, len(of))
		for j, p := range of {
			if carries(p.t) {
				out[j] = storage.selectPart(p.path).deref()
			} else {
				out[j] = Regions{}
			}
		}
		return out
	case *mir.StructMake:
		var out Reach
		fields := base.Cast[types.StructType](e.Type().Kind).Fields
		for i, f := range e.Fields {
			val := g.reachByPart(f)
			for j := range parts(fields[i].Type) {
				out = append(out, val.part(j))
			}
		}
		return out
	case *mir.If:
		g.reach(e.Cond)
		out := g.reachByPart(e.Then)
		if e.Else != nil {
			out = out.union(g.reachByPart(e.Else))
		}
		return out
	case *mir.Switch:
		return g.reachSwitch(e)
	case *mir.Call:
		args := make([]Reach, len(e.Args))
		for i, arg := range e.Args {
			args[i] = g.reachByPart(arg)
		}
		return g.call(e, e.Fun, args, e.Args)
	}
	return Reach{g.reach(e)}
}

// Name all of the storage a raw pointer may walk: every part of what the
// regions are parts of, which from here on no field read picks apart either.
//
// A reference says which field it points at. A raw pointer can be moved to
// the field beside it and cast to a type with other fields, so it says
// nothing of the kind, and neither does anything made from it.
//
//	let p = ffi.ref_ptr(&pair.a)     -- {pair.a, pair.b}
//	p.offset(1).read()               -- reads `pair.b`
//
// Caller storage is the caller's to make one piece, so that is an effect the
// call replays.
//
//	fun beside(q &&Int) &Int { ffi.ref_ptr(q).offset(1).read() }
//	beside(&pair.a)                  -- `pair` is one piece from here on
func (g *graph) lump(val Regions) Regions {
	out := Regions{}
	for _, x := range val.sorted() {
		out[x] = val[x]
		if x.kind == kindCaller {
			g.effects.Lumps[x.at] = true
		}
		for _, part := range x.whole {
			if part.path != nil {
				part.path = nil
				g.changed = true
			}
			if _, has := out[part]; !has {
				out[part] = val[x]
			}
		}
	}
	return out
}

// The regions a place lives in.
//
//	&x         {slot of x}            one region per part of a struct
//	&x.f       {slot of x.f}          a field is the parts of its struct it holds
//	p.*        reach(p)               the referent is wherever p points
//	s[i]       reach(slot of s)       a slice element is in the backing the header points at
//	arr[i]     {slot of arr}          an array element is inline
func (g *graph) storage(p mir.Place) Regions {
	switch p := p.(type) {
	case *mir.LocalPlace:
		out := Regions{}
		for _, r := range g.slot(p.Local) {
			out[r] = nil
		}
		return out
	case *mir.GlobalPlace:
		return Regions{g.global: nil}
	case *mir.FieldPlace:
		return g.storage(p.Base).selectPart([]fieldStep{{of: p.Base.Type(), field: p.Field}})
	case *mir.DerefPlace:
		return g.reach(p.Ptr)
	case *mir.IndexPlace:
		base_ := g.storage(p.Base)
		g.reach(p.Index)
		if isSliceType(p.Base.Type()) {
			return base_.deref()
		}
		return base_
	default:
		panic(base.Errorf("lifetime: unhandled place %T", p))
	}
}

// Borrow storage: `&place`, or an array being sliced.
//
// The borrow anchors its regions: a report blames the first borrow that
// could have created the escaping reference.
//
// A place that names its storage directly (a local, a field of one) starts
// the trace here. A place reached through a pointer (`&s[i]`, `&r.f`)
// continues the trace of how that pointer got here.
//
// narrate is false where the borrow is not written as one: cutting a slice
// out of an array is where the array's storage starts travelling, and the
// primary line already points at it.
func (g *graph) borrow(storage Regions, span base.Span, narrate bool) Regions {
	out := Regions{}
	for _, r := range storage.sorted() {
		if r.anchor == nil {
			r.anchor = &span
		}
		hop := storage[r]
		if hop == nil && narrate {
			hop = &Hop{prev: nil, span: span, what: "borrowed here"}
		}
		out[r] = hop
	}
	return out
}

// The STORE rule: every region the value reaches must outlive every region
// the destination lives in, then the destination's reach grows.
//
//	mut keep = &0
//	{
//	    mut z = 123
//	    keep = &z     -- the slot of z dies before the slot of keep: rejected
//	}
//
// A global and memory behind an ffi pointer are storage no Metall declaration
// describes, and they outlive every block, so the rule already lets every
// long-lived value land there and no short-lived one.
//
// The rule has one exception. What was read through a `noescape` result may
// be stored into the object the result points at, however long that lives,
// because there it has not left the object.
//
//	let s = names.as_slice()    -- a `noescape` slice of a list of Str
//	s[0] = s[1]                 -- an element goes back into the list: fine
//	out.* = s[1]                -- an element leaves the list: rejected
//
// A store that is rejected does not happen: only what passes the check joins
// the destination's reach. That is what keeps one bad store from being
// reported again through everything that later reads the destination.
//
// step names the store for a later read's trace. The report of this store
// does not carry it: the escape site is the store itself, and a step saying
// so would only restate it.
func (g *graph) store(dst, val Regions, channel string, site base.Span, step string) {
	reported := false
	for _, d := range dst.sorted() {
		kept := Regions{}
		for _, x := range val.sorted() {
			if g.outlives(x, d) {
				kept[x] = val[x]
				continue
			}
			if !g.report || reported {
				continue
			}
			// What was read through a `noescape` result goes back into the
			// object it was read from. It is the object's own again there, so
			// the destination keeps only where it really points, and there is
			// nothing to report. Memory nobody can see and the module's lets
			// are no part of any object, though an object may point there:
			// each is one region standing for everything of its kind.
			if x.kind == kindConfinedRead && d != g.unknown && d != g.global {
				if _, own := x.object.reachable()[d]; own {
					continue
				}
			}
			g.escape(x, val[x], channel, site)
			reported = true
		}
		if step != "" {
			kept = kept.step(site, step)
		}
		if d.reach.add(kept) {
			g.changed = true
		}
	}
}

// Panic if any region reaches storage that dies before it.
//
// Checking a value's direct reach is enough only because this holds, and it
// holds only because a rejected store does not happen. Every place that sets
// a reach without going through the store rule (a parameter's slot, a caller
// chain, a context, a confined result) sets it to storage that outlives
// every block, and this is what says so out loud on every program compiled.
func (g *graph) verifyReach() {
	seen := map[*Region]bool{}
	var walk func(r *Region)
	walk = func(r *Region) {
		if seen[r] {
			return
		}
		seen[r] = true
		for _, x := range r.reach.sorted() {
			if !g.outlives(x, r) {
				panic(base.Errorf("lifetime: in %s, region %d of kind %d reaches shorter-lived region %d",
					g.fun.Name, r.id, r.kind, x.id))
			}
			walk(x)
		}
	}
	for _, r := range g.regions {
		walk(r)
	}
	for _, slot := range g.slots {
		for _, r := range slot {
			walk(r)
		}
	}
	for _, made := range g.allocs {
		for _, r := range made {
			walk(r)
		}
	}
}

// The LEAVE rule for a block: its value must not reach a region that dies
// with it.
//
// Regions of the block are reported and stripped, so one escape reports
// exactly once. Regions of blocks inside it were reported when they left
// those blocks, so they are only stripped.
func (g *graph) reachBlock(b *mir.Block) Reach {
	prev := g.cur
	if b.Scope {
		g.parent[b] = g.cur
		g.cur = b
		if g.claiming {
			g.loop, g.claiming = b, false
		}
	}
	var out Reach
	for _, e := range b.Exprs {
		out = g.reachByPart(e)
	}
	g.cur = prev
	if b.Scope {
		site := b.Span()
		if len(b.Exprs) > 0 {
			site = b.Exprs[len(b.Exprs)-1].Span()
		}
		out = g.leave(out, func(r *Region) bool { return r.scope == b }, escBlockResult, site)
	}
	if !carries(b.Type()) {
		return nil
	}
	return out
}

// Report the regions of a value that `dies` accepts, then return the value
// without them.
//
// A region of a block the value already left is not in it any more: it was
// reported and removed when the value left that block.
func (g *graph) leave(val Reach, dies func(*Region) bool, channel string, site base.Span) Reach {
	if g.report {
		g.escapes(val.all(), dies, channel, site)
	}
	out := make(Reach, len(val))
	for j, part := range val {
		out[j] = Regions{}
		for x, hop := range part {
			if !dies(x) {
				out[j][x] = hop
			}
		}
	}
	return out
}

// `xs[lo..hi]`.
//
// Slicing a slice is a copy of the header. Slicing an array borrows the
// array's storage, which is the array's place, or, for an array value that
// no place holds, a temporary of the current block.
//
//	mut arr = [1, 2, 3]
//	arr[0..2]          -- {slot of arr}: dies with arr's block
func (g *graph) reachSliceMake(e *mir.SliceMake) Regions {
	g.reach(e.Lo)
	g.reach(e.Hi)
	if isSliceType(e.Base.Type()) {
		return g.reach(e.Base)
	}
	switch b := e.Base.(type) {
	case *mir.Load:
		return g.borrow(g.storage(b.Place), e.Span(), false)
	case *mir.ArrayMake:
		if b.Const {
			return Regions{}
		}
	}
	tmp := g.regionAt(e, kindTemp, g.cur)
	g.store(Regions{tmp: nil}, g.reach(e.Base), escMutation, e.Span(), "")
	return g.borrow(Regions{tmp: nil}, e.Span(), false)
}

// `match`. The subject's storage is bound to each binding, the guard and body
// are walked, and the arms' values join.
func (g *graph) reachSwitch(e *mir.Switch) Reach {
	subject := g.reach(e.Subject)
	_, byRef := e.Subject.Type().Kind.(types.RefType)
	var out Reach
	arm := func(binding *mir.Local, bindRef bool, key any, guard mir.Expr, body *mir.Block) {
		g.bind(binding, bindRef, byRef, subject, key, body)
		// A by-reference binding reads the matched storage as this arm's
		// variant while the guard and body run.
		live := len(g.open)
		if bindRef && binding != nil {
			g.open = append(g.open, openBind{storage: subject, message: fmt.Sprintf(
				"cannot reassign a union whose variant is borrowed by `%s` in a by-reference match arm", binding.Name)})
		}
		if guard != nil {
			// A false guard hands the storage on to the next arm for the
			// same variant, which reads it as that variant, so an arm with
			// no binding holds it open while its guard runs as well.
			guarding := len(g.open)
			if byRef && binding == nil {
				g.open = append(g.open, openBind{
					storage: subject,
					message: "cannot reassign a union in a guard of a by-reference match on it",
				})
			}
			g.reach(guard)
			g.open = g.open[:guarding]
		}
		out = out.union(g.reachBlock(body))
		g.open = g.open[:live]
	}
	for _, sc := range e.Cases {
		for _, cand := range sc.Candidates {
			arm(cand.Binding, cand.BindRef, cand, cand.Guard, cand.Body)
		}
	}
	if e.Else != nil {
		arm(e.Else.Binding, e.Else.BindRef, e.Else, nil, e.Else.Body)
	}
	return out
}

// Initialize a match binding.
//
// A value binding copies the payload: through the reference when the subject
// is one. A `&`/`&mut` binding aliases the matched storage and reads it AS
// the arm's variant, which only holds while the arm runs, so it also borrows
// the arm itself. Letting the binding outlive the arm then reports like any
// other reference, and that is what makes a later re-tag harmless.
//
//	match &u {
//	    case Int &i: k = i    -- the arm dies before the slot of k: rejected
//	}
//	u = "gotcha"              -- k would read a Str pointer as an Int
func (g *graph) bind(binding *mir.Local, bindRef, subjectIsRef bool, subject Regions, arm any, body *mir.Block) {
	if binding == nil {
		return
	}
	g.parent[body] = g.cur
	var val Regions
	switch {
	case bindRef:
		val = subject.union(Regions{g.regionAt(arm, kindArm, body): nil})
	case !carries(binding.Type):
		return
	case subjectIsRef:
		val = subject.deref()
	default:
		val = subject
	}
	dst := Regions{}
	for _, r := range g.slot(binding) {
		dst[r] = nil
	}
	g.store(dst, val, escMutation, binding.Origin.Span, fmt.Sprintf("bound to `%s` here", binding.Name))
}

// `@a.new(v)`, `@a.slice(n, v)`, `@a.grow(s, n, v)` for a v of type t: each
// part of the value goes into that part of the storage the expression
// allocates, under the STORE rule, and the result points at that storage.
//
//	let @a = Arena()
//	{
//	    mut z = 1
//	    @a.new(&z)     -- the slot of z dies before the arena: rejected
//	}
func (g *graph) allocate(site mir.Expr, arena mir.Expr, t *types.Type, val Reach) Regions {
	alloc := g.allocations[site]
	if alloc == nil {
		alloc = &allocation{id: len(g.allocations) + 1, t: t}
		g.allocations[site] = alloc
	}
	into := g.reach(arena)
	out := Regions{}
	for j := range parts(t) {
		dst := Regions{}
		for _, r := range into.sorted() {
			x := g.allocated(site, alloc, r)[j]
			dst[x] = nil
			if _, has := out[x]; !has {
				out[x] = into[r]
			}
		}
		g.store(dst, val.part(j), escArena, site.Span(), "stored into an arena allocation here")
	}
	return out
}

// A closure literal: a call of the body with the captures as arguments, whose
// value reaches the env holding them.
//
// The body's effects are said in the slots of its context, whose parts are
// the captures, and a slot of it is bound to what was captured exactly as a
// call binds an argument. Replaying the writes here is what lets a body write through
// one capture into what another points at, since no call site can see the
// captures. A reference argument stored into a capture is checkContextRules'
// finding and binds to nothing here.
//
//	fun[&mut cell, r]() void { cell.* = r }   -- reach(slot of cell) grows by reach(r), under STORE
//
// The env is built on the frame, but it is bounded by the innermost block a
// capture points into: pretending it dies there is what lets a closure that
// captures a block local be used inside the block, while leaving the block
// with it reports the capture.
//
//	fun f() &Int {
//	    mut local = 99
//	    let g = fun[&local]() &Int { local }
//	    g()             -- the body returns what the env holds, the slot of local: rejected
//	}
func (g *graph) reachClosureMake(e *mir.ClosureMake) Regions {
	if len(e.Env.Fields) == 0 {
		// A closure that captured nothing has an empty context: nothing can
		// be read out of it and nothing written into it, so it is not
		// storage at all.
		return Regions{}
	}
	captured := "captured by a closure here"
	if e.FString {
		captured = "interpolated into an f-string here"
	}
	each := g.reachByPart(e.Env)
	for j := range each {
		each[j] = each[j].step(e.Span(), captured)
	}
	caps := each.all()
	eff := g.graphs[e.Fun].effects
	for _, target := range sortedSlots(eff.Writes) {
		if target.index != 0 {
			continue
		}
		val := Regions{}
		for _, src := range sortedSlots(eff.Writes[target]) {
			if src.index == 0 {
				val.add(g.bindSlot(e, src, each, e.Env.Type()))
			}
		}
		g.store(g.bindSlot(e, target, each, e.Env.Type()), val, escMutation, e.Span(), "written through a capture here")
	}
	for _, target := range sortedSlots(eff.Lumps) {
		if target.index == 0 {
			g.lump(g.bindSlot(e, target, each, e.Env.Type()))
		}
	}
	if e.Arena != nil {
		return g.allocate(e, e.Arena, e.Env.Type(), each)
	}
	// One literal has one struct of captures on the frame, so it outlives
	// every block the frame contains. A second iteration writes over it, so
	// it dies with the innermost one.
	held := g.fun.Body
	if g.loop != nil {
		held = g.loop
	}
	env := g.regionAt(e, kindEnv, held)
	env.scope, env.boundBy, env.fstring = held, nil, e.FString
	for _, c := range caps.sorted() {
		if c.scope != nil && g.encloses(c.scope, g.cur) &&
			g.encloses(env.scope, c.scope) && c.scope != env.scope {
			env.scope, env.boundBy = c.scope, c
		}
	}
	g.store(Regions{env: nil}, caps, escMutation, e.Span(), "")
	return Regions{env: &Hop{prev: nil, span: e.Span(), what: captured}}
}

// Call a fun value.
//
// The value's type is the whole contract. A closure may not keep what it is
// given and may not hand back its own context, so the call needs to know
// nothing about which literal is behind the value or where its captures live.
//
//	let upper = fun[@outer](s Str) Str { s.repeat(1, @outer) }
//	upper("ab".repeat(2, @inner))   -- `s` cannot be kept, so `@inner` is free to be shorter
func (g *graph) reachCallIndirect(e *mir.CallIndirect) Regions {
	callee := g.reach(e.Callee)
	args := make([]Regions, len(e.Args))
	for i, arg := range e.Args {
		args[i] = g.reach(arg)
	}
	ft := base.Cast[types.FunType](e.Callee.Type().Kind)
	steps := narration{
		passed:   "passed to a called fun value here",
		returned: "returned by a called fun value here",
		stored:   "written through a called fun value here",
	}
	return g.unknownCall(e, ft, callee, args, e.Args, steps, false)
}

// Apply a callee's effects at a call site.
//
// Slot {i,d} is what argument i points at after d dereferences, so binding it
// is the argument's reach followed that far, from the part the slot names.
//
//	fun first(s []&Int) &Int { s[0] }    -- returns {0,1}
//	first(arr[..])                       -- {0,0} = {slot of arr}, {0,1} = its reach
//	fun name(f &Foo) Str { f.name }      -- returns part `name` of {0,0}, one dereference in
//	name(&foo)                           -- {slot of foo.name}, then its reach
func (g *graph) apply(site mir.Expr, f *mir.Fun, args []Reach, spans []base.Span, steps narration) Reach {
	eff := g.graphs[f].effects
	named := func(s slot) Regions {
		return g.bindSlot(site, s, args[s.index], f.Params[s.index].Type)
	}
	// A slot the body read, narrated by the argument that carried it in.
	pass := func(s slot) Regions {
		return named(s).step(spans[s.index], steps.passed)
	}
	out := make(Reach, len(eff.Returns))
	for j, part := range eff.Returns {
		out[j] = Regions{}
		for _, s := range sortedSlots(part) {
			out[j].add(pass(s).step(site.Span(), steps.returned))
		}
	}
	for _, target := range sortedSlots(eff.Writes) {
		val := Regions{}
		for _, src := range sortedSlots(eff.Writes[target]) {
			val.add(pass(src))
		}
		g.store(named(target), val, escMutation, site.Span(), steps.stored)
	}
	retags := Regions{}
	for _, target := range sortedSlots(eff.Retags) {
		retags.add(named(target))
	}
	g.markRetag(site, retags)
	for _, target := range sortedSlots(eff.Lumps) {
		g.lump(named(target))
	}
	if f.NoescapeReturn && carries(site.Type()) {
		confined := g.confine(site, out.all())
		for j := range out {
			out[j].add(confined)
		}
	}
	return out
}

// Call a named function.
//
// A function with no body is foreign and gets the worst its signature allows.
func (g *graph) call(site mir.Expr, f *mir.Fun, args []Reach, argExprs []mir.Expr) Reach {
	spans := make([]base.Span, len(argExprs))
	for i, a := range argExprs {
		spans[i] = a.Span()
	}
	if g.graphs[f] == nil {
		ft := types.FunType{
			Params: nil, Return: f.Return, Sync: false, Unsafe: false,
			NoescapeParams: f.Noescape, NoescapeReturn: f.NoescapeReturn,
		}
		for _, p := range f.Params {
			ft.Params = append(ft.Params, p.Type)
		}
		// A body nobody can read is not held to which part it read.
		whole := make([]Regions, len(args))
		for i, arg := range args {
			whole[i] = arg.all()
		}
		steps := narration{
			passed:   "passed to a called fun value here",
			returned: "returned by a called fun value here",
			stored:   "written through a called fun value here",
		}
		return Reach{g.unknownCall(site, ft, nil, whole, argExprs, steps, true)}
	}
	steps := narration{
		passed:   fmt.Sprintf("passed to `%s` here", f.Name),
		returned: fmt.Sprintf("returned from `%s` here", f.Name),
		stored:   fmt.Sprintf("stored through a parameter of `%s` here", f.Name),
	}
	return g.apply(site, f, args, spans, steps)
}

// How one call narrates itself in a trace.
type narration struct {
	passed, returned, stored string
}

// The worst a body could do with these arguments, given only its signature:
// read everything they reach, hand all of it back, and store all of it
// wherever a type lets a body store, each value only where its type fits.
//
//	extern fun keep(dst &mut &Int, src &Int) void
//	keep(&mut y, &z)      -- reach(slot of y) grows by {slot of z}: STORE
//	                      -- and not by {slot of y}: a `&mut &Int` is no `&Int`
//
// The context rules are what keep a called fun value out of this: it cannot
// keep an argument, cannot hand back its own context and cannot store what it
// captured into an argument. So what its captures point at is in play for the
// result alone, and only the arguments' own types say where a write can land.
//
// A `noescape` parameter is written through and read for one thing: the body
// may grow the object, in an arena the object reaches. The result also
// reaches unknown memory: an extern function returns memory the language
// declares eternal, and a fun value may return a closure of its own.
//
// A body can also make a raw pointer out of every pointer it is handed, so
// the storage each one points into is one piece from here on.
//
//	fun run(f fun(&&Int) &Int) &Int { f(&pair.a) }   -- may hand back what `pair.b` holds
func (g *graph) unknownCall( //nolint:funlen // one linear rule, split by comments
	site mir.Expr, ft types.FunType, callee Regions, args []Regions, argExprs []mir.Expr, steps narration,
	foreign bool,
) Regions {
	read := Regions{}
	readAs := map[*Region][]*types.Type{}
	// Record storage the body can read and the type it reached it through,
	// which is what says where a value pointing there may be stored. A region
	// noted without its type would silently fit nowhere, so both are written
	// here and nowhere else. A nil type fits anywhere.
	note := func(r *Region, hop *Hop, as *types.Type) {
		if _, has := read[r]; !has {
			read[r] = hop
		}
		readAs[r] = append(readAs[r], as)
	}
	note(g.unknown, nil, nil)
	// The storage a body may write into, and the type it holds. A missing
	// entry reads as nil, which takes anything, so this pair only errs the
	// safe way. nil is also an allocator's, which really does take anything.
	writable := Regions{}
	holds := map[*Region]*types.Type{}
	// The storage reached through an allocator, which is what a body can
	// allocate in.
	arenas := Regions{}
	readAny := func(rs Regions) {
		for x, h := range rs {
			note(x, h, nil)
		}
	}
	// Reaching one storage through one type twice adds nothing, but reaching
	// it readably after a `noescape` parameter reached it unreadably does, so
	// the two are different visits.
	type visitKey struct {
		t                *types.Type
		r                *Region
		readable, inside bool
	}
	seen := map[visitKey]bool{}
	// Whether the walk stays inside one object: memory nobody can see and the
	// module's lets are no part of it.
	inObject := false
	// readable says whether the pointer itself is read, inside whether what
	// it points at is.
	var visit func(t *types.Type, r *Region, hop *Hop, readable, inside bool)
	visit = func(t *types.Type, r *Region, hop *Hop, readable, inside bool) {
		if seen[visitKey{t, r, readable, inside}] || (inObject && (r == g.unknown || r == g.global)) {
			return
		}
		seen[visitKey{t, r, readable, inside}] = true
		if readable {
			note(r, hop, t)
		}
		elem, mut, pointer := pointee(t)
		_, allocator := t.Kind.(types.AllocatorType)
		switch {
		case pointer:
			g.lump(Regions{r: hop})
			if mut && carries(elem) {
				writable[r] = hop
				holds[r] = elem
			}
			for _, leaf := range pointerLeaves(elem) {
				for _, x := range r.reach.sorted() {
					visit(leaf, x, r.reach[x], inside, inside)
				}
			}
		case allocator:
			writable[r] = hop
			holds[r] = nil
			arenas[r] = hop
		case isFunType(t):
			// A fun value the body received is a value like any other: it can
			// be handed back whole, so the context travels with it. What the
			// body cannot do is write into those captures, because a closure
			// may not keep what it is given.
			if readable {
				readAny((Regions{r: hop}).reachable())
			}
		}
	}
	for i, a := range args {
		a = a.step(argExprs[i].Span(), steps.passed)
		for _, leaf := range pointerLeaves(ft.Params[i]) {
			for _, r := range a.sorted() {
				visit(leaf, r, a[r], !ft.IsNoescape(i), !ft.IsNoescape(i))
			}
		}
	}
	// An unknown body can re-tag any union it can write to, which is every
	// argument whose type leads to one, and everything a fun value carries.
	retags := Regions{}
	for i, a := range args {
		if reachesUnion(ft.Params[i]) {
			retags.add(a.reachable())
		}
	}
	retags.add(callee.reachable())
	g.markRetag(site, retags)
	// The regions a value of type t may point at: those reached through a
	// type that fits one of t's pointer leaves. nil is an allocator's pointee
	// and takes everything.
	fitting := func(t *types.Type) Regions {
		out := Regions{}
		for _, r := range read.sorted() {
			for _, as := range readAs[r] {
				if as == nil || t == nil || fits(as, t) {
					out[r] = read[r]
					break
				}
			}
		}
		return out
	}
	for _, w := range writable.sorted() {
		g.store(Regions{w: nil}, fitting(holds[w]), escMutation, site.Span(), steps.stored)
	}
	// A `noescape` argument is read for one thing, each argument on its own:
	// the body may grow the object. What the object reaches may come to point
	// at something allocated in an arena the object reaches, and what is
	// allocated there may hold what the object holds. A body storing a
	// reference from the object back into it in any other way is rejected
	// where it is written (storesBackInto), so no call has to assume that.
	//
	//	fun fill(f fun(noescape &mut StrWriter) void, sw &mut StrWriter) void { f(sw) }
	//	-- the writer's buffer may be a new one in the writer's arena afterwards
	all, allAs := read, readAs
	inObject = true
	for i, a := range args {
		if !ft.IsNoescape(i) {
			continue
		}
		read, readAs = Regions{}, map[*Region][]*types.Type{}
		writable, holds, arenas = Regions{}, map[*Region]*types.Type{}, Regions{}
		seen = map[visitKey]bool{}
		for _, leaf := range pointerLeaves(ft.Params[i]) {
			for _, r := range a.sorted() {
				visit(leaf, r, a[r], false, true)
			}
		}
		// What the body allocated is storage this call made, in every arena
		// the object reaches.
		grown := Regions{}
		for _, in := range arenas.sorted() {
			grown[g.allocated(site, g.unseen, in)[0]] = arenas[in]
		}
		held := fitting(nil)
		held.add(grown)
		g.store(grown, held, escMutation, site.Span(), steps.stored)
		for _, w := range writable.sorted() {
			if _, arena := arenas[w]; !arena {
				g.store(Regions{w: nil}, grown, escMutation, site.Span(), steps.stored)
			}
		}
	}
	read, readAs = all, allAs
	// The called value itself. A fun value points at the storage holding its
	// captures, and a call can hand back what they point at but never that
	// storage, so the value is read one dereference in. It is read after the
	// stores, for the result alone: a closure may not keep what it is given,
	// and may not store what it captured into what it is given.
	//
	//	fun apply(f fun() &Int) &Int { f() }    -- f's captures: the result is {0,1}
	//
	// A fun value another call handed back is read the same way. A closure
	// that captured an argument has to live somewhere that call was handed,
	// an arena or a `&mut`, and the call's own writes put the argument there.
	//
	//	fun run(p &Int, mk fun(&Int, Arena) fun() &Int, @a Arena) &Int {
	//	    mk(p, @a)()      -- the closure is in @a, and @a reaches what p points at
	//	}
	readAny(callee.deref().reachable())
	if !carries(site.Type()) {
		return Regions{}
	}
	if foreign {
		// A function with no body is foreign, and every one of them hands
		// back a raw pointer, which the language gives no lifetime. Where it
		// really points is what `unsafe` makes the caller answer for.
		return Regions{g.unknown: nil}
	}
	out := fitting(site.Type()).step(site.Span(), steps.returned)
	if ft.NoescapeReturn {
		out.add(g.confine(site, out))
	}
	return out
}

// A `noescape` result is confined to the block the call sits in. It reaches
// two regions of that block beside the storage it really points at: one for
// the reference itself, and one for everything read through it, which points
// at itself so that no number of reads sheds it. The second remembers the
// object, which is the one place the store rule lets it go.
//
//	fun a(h &Holder) noescape &Holder { h }
//	sink = a(&h).value         -- the field read is confined too: rejected
//	a(&h).other = a(&h).value  -- it goes back into the same Holder: fine
func (g *graph) confine(site mir.Expr, result Regions) Regions {
	r := g.regionAt(site, kindConfined, g.cur)
	read := g.regionAt(confinedRead{site}, kindConfinedRead, g.cur)
	if read.object == nil {
		read.object = Regions{}
	}
	read.object.add(result)
	r.reach[read] = nil
	read.reach[read] = nil
	return Regions{r: nil}
}

// Names the content of the `noescape` result one call site makes.
type confinedRead struct {
	site mir.Expr
}

// Storage a by-reference match reads as one variant, open for as long as the
// reading may still happen, and what a whole-union write into it reports.
type openBind struct {
	storage Regions
	message string
}

// Record that a store or call writes a whole union into storage, and report
// it when a live by-reference binding may read that storage.
//
// Caller storage so written is an effect the caller replays, recorded on
// every walk. The check only reports, so it waits for the last one.
func (g *graph) markRetag(site mir.Expr, storage Regions) {
	for r := range storage {
		if r.kind == kindCaller {
			g.effects.Retags[r.at] = true
		}
	}
	if !g.report {
		return
	}
	for _, b := range g.open {
		if !mayRetag(storage, b.storage) {
			continue
		}
		g.reportAt(site.Span(), b.message, nil)
		return
	}
}

// Reports whether a whole-union write into one set of storage can land in
// the storage a by-reference binding reads.
//
// Beyond region identity, two pieces of caller storage may be one: Metall's
// `&mut` is non-exclusive on purpose, so two parameters that both lead to a
// union are two routes to the caller's one union.
//
//	fun f(u &mut U, other &mut U) Int {
//	    match u {
//	        case Int &mut i: { other.* = U("gotcha")   i.* }   -- other may be u
//	    }
//	}
func mayRetag(written, borrowed Regions) bool {
	if written.hasAny(borrowed) {
		return true
	}
	return written.hasKind(kindCaller) && borrowed.hasKind(kindCaller)
}

// One piece of storage a call site can name: what the value in slot `index`
// points at after `depth` dereferences. Slot 0 of a closure body is its
// context, the captures being its parts, and the literal is the call that
// binds it.
//
//	fun set(a &mut &Int, b &Int) void { a.* = b }   -- {0,0} receives {1,0}
//
// A struct is named one part at a time, on either side of the first
// reference: `part` picks a part of the argument itself, and `behind` a part
// of the struct that one points at. Both are 0 where there is no struct.
//
//	fun first(p Pair) &Int { p.a }      -- returns part `a` of argument 0
//	fun name(f &Foo) Str { f.name }     -- returns what `name` of the Foo behind argument 0 holds
//
// In storage that is an arena, a slot can name what one allocation made
// there instead: `alloc` is the allocation and `allocPart` the part of what it
// allocates. alloc is nil where the slot names the storage itself.
//
//	fun make(@a Arena) &mut Pair { @a.new(..) }   -- returns parts `a` and `b` of what `@a.new` allocated in {0,0}
type slot struct {
	index, part, behind, depth int
	alloc                      *allocation
	allocPart                  int
}

// The storage the slot names in one argument at a call site, given what the
// argument may point at and its type. What the callee allocated is storage
// of the site.
func (g *graph) bindSlot(site mir.Expr, s slot, arg Reach, t *types.Type) Regions {
	behind := partsBehind(parts(t)[s.part].t)[s.behind]
	named := arg.part(s.part).selectPart(behind.path).follow(s.depth)
	if s.alloc == nil {
		return named
	}
	out := Regions{}
	for _, r := range named.sorted() {
		x := g.allocated(site, s.alloc, r)[s.allocPart]
		if _, has := out[x]; !has {
			out[x] = named[r]
		}
	}
	return out
}

// What one function does to the storage its caller can name, which is what a
// call site replays.
//
// Everything here is said in slots, never in regions, because the same record
// has to make sense to every caller. That is also what lets the effects of
// every fun value a type can hold be joined into one contract for the type.
type FunEffects struct {
	// Per part of the result, the slots it may reach.
	//
	//	fun id(a &Int) &Int { a }                 -- Returns: [{0,0}]
	//	fun first(s []&Int) &Int { s[0] }         -- Returns: [{0,1}]
	//	fun pair(a &Int, b &Int) Pair { Pair(a, b) }   -- Returns: [{0,0}, {1,0}]
	Returns []map[slot]bool
	// Per slot written into, the slots the body stored there.
	//
	//	fun set(a &mut &Int, b &Int) void { a.* = b }  -- Writes: {0,0}: {1,0}
	Writes map[slot]map[slot]bool
	// The slots that receive a whole-union write.
	//
	//	fun retag(u &mut U) void { u.* = U(B(2)) }     -- Retags: {0,0}
	Retags map[slot]bool
	// The slots a raw pointer is made into. What each one names is one piece
	// to the caller from then on.
	//
	//	fun addr(p &Pair) Ptr<&Int> { ffi.ref_ptr(&p.a) }   -- Lumps: part `a` of {0,0}
	Lumps map[slot]bool
	size  int
}

// Reports whether the body stores a reference it got through parameter i back
// into storage it reached through parameter i.
//
//	struct Obj { extra &Int, shared &mut Shared }
//	fun(o noescape &mut Obj) void { o.shared.back = o.extra }
//
// Whether the `Shared` dies before the `Int` does, only a caller knows. A
// function called by name leaves that to the call, which replays the store
// against its own lifetimes. A call through a fun value has no body to
// replay, so a fun value must not hold such a store.
//
// Two stores are left out, because every call through a fun value assumes
// them of a `noescape` argument. The storage the parameter points at may hold
// a reference it held before in another place:
//
//	fun(p noescape &mut Pair) void { p.a = p.b }
//
// And what the body allocates in an arena the parameter reaches may hold any
// reference found behind the parameter, and be pointed at from anywhere
// behind it:
//
//	fun(l noescape &mut List) void { l.push(1) }
//
// A reference to the storage the parameter points at is never left out. It
// dies with the call, so it may not even go into what the body allocates:
//
//	fun(o noescape &mut Obj) void { o.shared.keep = o.@a.new(Box(&o.n)) }
func (eff *FunEffects) storesBackInto(i int) bool {
	for target, srcs := range eff.Writes {
		if target.index != i {
			continue
		}
		for src := range srcs {
			if src.index != i || src.alloc != nil {
				continue
			}
			if src.depth == 0 {
				return true
			}
			if target.alloc != nil {
				continue
			}
			heldBefore := target.depth == 0 && src.depth == 1 && src.part == target.part
			if !heldBefore {
				return true
			}
		}
	}
	return false
}

func newFunEffects(results int) *FunEffects {
	eff := &FunEffects{
		Returns: make([]map[slot]bool, results), Writes: map[slot]map[slot]bool{},
		Retags: map[slot]bool{}, Lumps: map[slot]bool{}, size: 0,
	}
	for j := range eff.Returns {
		eff.Returns[j] = map[slot]bool{}
	}
	return eff
}

func sortedSlots[V any](m map[slot]V) []slot {
	out := make([]slot, 0, len(m))
	for s := range m {
		out = append(out, s)
	}
	id := func(a *allocation) int {
		if a == nil {
			return 0
		}
		return a.id
	}
	slices.SortFunc(out, func(a, b slot) int {
		return cmp.Or(a.index-b.index, a.part-b.part, a.behind-b.behind, a.depth-b.depth,
			id(a.alloc)-id(b.alloc), a.allocPart-b.allocPart)
	})
	return out
}

// Read the effects off the solved graph. Reports whether they grew.
//
// Only caller storage is recorded. A global, unknown memory and a scoped
// region of this function are all things the caller either already outlives
// or must never be told about.
func (g *graph) extractEffects() bool {
	eff := g.effects
	size := len(eff.Retags) + len(eff.Lumps)
	for j, slots := range eff.Returns {
		for x := range g.returns.part(j) {
			if x.kind == kindCaller {
				slots[x.at] = true
			}
		}
		size += len(slots)
	}
	// A link of a chain reaches the next link, and arena memory what it handed
	// out, without any store.
	writes := func(r, implied *Region) {
		for x := range r.reach {
			in := x.at
			in.alloc, in.allocPart = nil, 0
			if x.kind != kindCaller || x == implied || (x.at.alloc != nil && in == r.at) {
				continue
			}
			if eff.Writes[r.at] == nil {
				eff.Writes[r.at] = map[slot]bool{}
			}
			eff.Writes[r.at][x.at] = true
		}
	}
	for _, chain := range g.chains {
		for _, r := range chain {
			writes(r, chain[min(r.at.depth+1, maxDepth)])
		}
	}
	for _, made := range g.allocs {
		for _, r := range made {
			if r.kind == kindCaller {
				writes(r, nil)
			}
		}
	}
	for _, w := range eff.Writes {
		size += len(w)
	}
	grew := size > eff.size
	eff.size = size
	return grew
}

// Report a `noescape` parameter the function lets outlive a call.
//
// The effects are the whole evidence: a parameter reaching the return value
// or another parameter's storage is one the caller still holds after the
// call returns. A closure's context is its leading parameter, so stashing
// the argument in a capture is the same finding under another name.
//
//	fun leak(x noescape &Int) &Int { x }
//	fun keep(dst &mut Box, src noescape &Int) void { dst.* = Box(src) }
//	fun[&mut sink](v noescape &Int) void { sink.* = v }
//
// A store into what the parameter itself reaches is no escape: the caller
// replays it like any other effect. A closure is called by callers that
// cannot, so it must not hold such a store (storesBackInto).
func (g *graph) checkNoescapeParams() {
	f := g.fun
	for i := range f.Params {
		if !f.IsNoescape(i) {
			continue
		}
		name := f.Params[i].Name
		span := f.Params[i].Origin.Span
		reaches := false
		for _, slots := range g.effects.Returns {
			for s := range slots {
				if s.index == i {
					reaches = true
				}
			}
		}
		if reaches && carries(f.Return) {
			g.reportAt(span, fmt.Sprintf("noescape parameter %q must not escape through the return value", name), nil)
		}
		if f.Closure && g.effects.storesBackInto(i) {
			g.reportAt(span, fmt.Sprintf(
				"a closure must not store a reference it got through noescape parameter %q back into %q",
				name, name), nil)
		}
		for _, target := range sortedSlots(g.effects.Writes) {
			// Slot 0 of a closure is its context, and no parameter of any
			// closure may reach it, `noescape` or not. checkContextRules says
			// so once for every closure.
			if target.index == i || (f.Closure && target.index == 0) {
				continue
			}
			from := false
			for src := range g.effects.Writes[target] {
				if src.index == i {
					from = true
				}
			}
			if !from {
				continue
			}
			g.reportAt(span,
				fmt.Sprintf("noescape parameter %q must not escape through other parameters", name), nil)
		}
	}
}

// Report a closure body that passes a reference between its captures and its
// arguments, in either direction.
//
// A closure is the one value in Metall carrying storage its type does not
// name, so the caller of `fun(&Int) void` cannot see where the captures live,
// how long they last or what they point at. Keeping the two apart is what
// lets a call know nothing about the closure behind the value.
//
//	fun[&mut cell](s &Int) void { cell.* = s }          -- an argument lands in a capture: rejected here
//	fun[&local](out &mut &Int) void { out.* = local }   -- a capture lands in an argument: rejected here
//	fun[&mut slot](v Int) void { slot.* = v }           -- a copy lands there: fine
//	fun[@a](s Str) Str { s.repeat(1, @a) }              -- reads and allocates: fine
//	fun[outer]() &Int { outer }                         -- hands back what it captured: fine
//
// Handing something back is not restricted, because a fun value carries its
// captures wherever it goes and the ordinary rules already follow them.
func (g *graph) checkContextRules() {
	f := g.fun
	if !f.Closure {
		return
	}
	for _, target := range sortedSlots(g.effects.Writes) {
		for _, src := range sortedSlots(g.effects.Writes[target]) {
			switch {
			case target.index == 0 && src.index != 0:
				g.reportAt(f.Params[src.index].Origin.Span, fmt.Sprintf(
					"parameter %q must not escape through a capture", f.Params[src.index].Name), nil)
			case target.index != 0 && src.index == 0:
				// MIR builds the context as a struct with one field per
				// capture, and a part's first field is the capture it is in.
				env := base.Cast[types.RefType](f.Params[0].Type.Kind).Elem
				capture := base.Cast[types.StructType](env.Kind).Fields[parts(env)[src.part].path[0].field]
				g.reportAt(f.Params[target.index].Origin.Span, fmt.Sprintf(
					"capture %q must not escape through parameter %q",
					capture.Name, f.Params[target.index].Name), nil)
			}
		}
	}
}

// Reports whether a value of the type can hold a pointer: a reference, an
// allocator, a raw pointer, a slice, a fun value, or an aggregate holding
// one. A scalar read points at nothing, so `sum + r.*` carries none of r's
// borrow into `sum`.
func carries(t *types.Type) bool {
	return len(pointerLeaves(t)) > 0
}

// The pointer-shaped components a value of the type holds by value: the
// type itself when it is one, else the leaves of its fields, variants or
// elements. Nothing for a scalar.
//
//	struct Env { a &Int, n Int, bs []U8 }    -- [&Int, []U8]
func pointerLeaves(t *types.Type) []*types.Type {
	if t == nil {
		return nil
	}
	if leaves, done := leavesMemo[t]; done {
		return leaves
	}
	var out []*types.Type
	switch k := t.Kind.(type) {
	case types.RefType, types.AllocatorType, types.PtrType, types.SliceType, types.FunType, types.TypeParamType:
		out = []*types.Type{t}
	case types.StructType:
		for _, f := range k.Fields {
			out = append(out, pointerLeaves(f.Type)...)
		}
	case types.UnionType:
		for _, v := range k.Variants {
			out = append(out, pointerLeaves(v)...)
		}
	case types.ArrayType:
		out = pointerLeaves(k.Elem)
	}
	leavesMemo[t] = out
	return out
}

// A struct only contains itself through a reference or a slice, which are
// leaves, so the fold terminates and memoizing it is only for speed.
var leavesMemo = map[*types.Type][]*types.Type{} //nolint:gochecknoglobals

// One field of one struct type.
type fieldStep struct {
	of    *types.Type
	field int
}

// One part of a value: the fields that lead to it, outermost first, and its
// type.
type part struct {
	path []fieldStep
	t    *types.Type
}

// The parts a value of the type is told apart by: every field of a struct,
// through the structs it holds by value. Anything else is one part, itself.
//
//	struct Pair { a &Int, n Int }      -- [a, n]
//	struct Wrap { p Pair, s Str }      -- [p.a, p.n, s]
//	&Pair, ?Pair, [2]Pair, Int         -- [itself]
func parts(t *types.Type) []part {
	if made, done := partsMemo[t]; done {
		return made
	}
	out := []part{{path: nil, t: t}}
	if t != nil {
		if st, isStruct := t.Kind.(types.StructType); isStruct && len(st.Fields) > 0 {
			out = nil
			for i, f := range st.Fields {
				for _, inner := range parts(f.Type) {
					path := append([]fieldStep{{of: t, field: i}}, inner.path...)
					out = append(out, part{path: path, t: inner.t})
				}
			}
		}
	}
	partsMemo[t] = out
	return out
}

// A struct cannot hold itself by value, so the fold terminates and memoizing
// it is only for speed.
var partsMemo = map[*types.Type][]part{} //nolint:gochecknoglobals

// The parts the storage behind a value of the type is told apart by: those of
// the struct a reference points at. Storage behind anything else is one part.
//
//	&Pair            -- [a, n]
//	[]Pair, &Int     -- [all of it]
func partsBehind(t *types.Type) []part {
	if ref, isRef := t.Kind.(types.RefType); isRef {
		return parts(ref.Elem)
	}
	return parts(nil)
}

// What a pointer-shaped type points at and whether it may write there.
// pointer is false for every other type.
func pointee(t *types.Type) (elem *types.Type, mut, pointer bool) {
	switch k := t.Kind.(type) {
	case types.RefType:
		return k.Elem, k.Mut, true
	case types.SliceType:
		return k.Elem, k.Mut, true
	case types.PtrType:
		return k.Elem, k.Mut, true
	}
	return nil, false, false
}

// Reports whether writing a value of the type overwrites a union tag held
// inline in the destination: the union itself, or an aggregate carrying one
// by value. Overwriting a reference replaces the pointer, not the union it
// points at.
func embedsUnion(t *types.Type) bool {
	switch k := t.Kind.(type) {
	case types.UnionType, types.TypeParamType:
		return true
	case types.ArrayType:
		return embedsUnion(k.Elem)
	case types.StructType:
		for _, f := range k.Fields {
			if embedsUnion(f.Type) {
				return true
			}
		}
	}
	return false
}

// Reports whether a value of the type gives access, through any number of
// dereferences or projections, to storage holding a whole union. A callee
// handed such a value can re-tag that union, which a body nobody can read
// has to be assumed to do. A fun value counts: its captures are storage no
// signature describes.
func reachesUnion(t *types.Type) bool {
	return reachesUnionSeen(t, map[*types.Type]bool{})
}

// A type already on the walk adds nothing the rest of it will not find, so
// seen ends the fold on a self-referential one.
func reachesUnionSeen(t *types.Type, seen map[*types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	switch k := t.Kind.(type) {
	case types.UnionType, types.TypeParamType, types.FunType:
		return true
	case types.RefType:
		return reachesUnionSeen(k.Elem, seen)
	case types.SliceType:
		return reachesUnionSeen(k.Elem, seen)
	case types.ArrayType:
		return reachesUnionSeen(k.Elem, seen)
	case types.StructType:
		for _, f := range k.Fields {
			if reachesUnionSeen(f.Type, seen) {
				return true
			}
		}
	}
	return false
}

// Reports whether a value reached through a value of type `as` can be stored
// in a value of type `into`: one of into's pointer leaves is `as` itself, or a
// pointer to something `as` points at by value, a field or an element, and
// no more mutable than `as`.
//
// Memory reached through an allocator fits every pointer: anything may have
// been allocated in it.
//
//	fits(&mut &Int, &Int)     false   a `&mut &Int` is not an `&Int`, and points at no Int
//	fits(&Int, fun() Int)     true    the fun may have captured it
//	fits(&mut Node, &Int)     true    `&n.v` is an `&Int` into the node
//	fits(&mut [4]Int, []Int)  true    `arr[..]` is a slice of the array
//	fits(Arena, &Int)         true    `@a.new(1)` is an `&Int` into the arena
func fits(as, into *types.Type) bool {
	// An extern keeps its owner's type parameters abstract, so a value
	// reached through one is whatever the instance made it and could be
	// anything.
	if _, abstract := as.Kind.(types.TypeParamType); abstract {
		return true
	}
	if _, allocator := as.Kind.(types.AllocatorType); allocator {
		return true
	}
	asElem, asMut, asPointer := pointee(as)
	for _, leaf := range pointerLeaves(into) {
		// A fun value carries its captures wherever it goes, and they can
		// hold anything.
		if leaf == as || isFunType(leaf) {
			return true
		}
		if !asPointer {
			continue
		}
		leafElem, leafMut, _ := pointee(leaf)
		if leafElem == nil || (leafMut && !asMut) {
			continue
		}
		if _, isSlice := leaf.Kind.(types.SliceType); isSlice {
			if slices.Contains(arrayElems(as), leafElem) {
				return true
			}
			continue
		}
		if slices.Contains(byValue(asElem), leafElem) {
			return true
		}
	}
	return false
}

// The types a value of type t holds by value: t itself, then its fields,
// elements and variants at any depth, never through a pointer.
func byValue(t *types.Type) []*types.Type {
	out := []*types.Type{t}
	switch k := t.Kind.(type) {
	case types.StructType:
		for _, f := range k.Fields {
			out = append(out, byValue(f.Type)...)
		}
	case types.ArrayType:
		out = append(out, byValue(k.Elem)...)
	case types.UnionType:
		for _, v := range k.Variants {
			out = append(out, byValue(v)...)
		}
	}
	return out
}

// The element types a slice can be cut from storage of pointer type t: its
// own elements when t is a slice, and those of every array it holds by value.
func arrayElems(t *types.Type) []*types.Type {
	var out []*types.Type
	if k, isSlice := t.Kind.(types.SliceType); isSlice {
		out = append(out, k.Elem)
	}
	elem, _, pointer := pointee(t)
	if !pointer {
		return out
	}
	for _, v := range byValue(elem) {
		if k, isArray := v.Kind.(types.ArrayType); isArray {
			out = append(out, k.Elem)
		}
	}
	return out
}

func isSliceType(t *types.Type) bool {
	_, ok := t.Kind.(types.SliceType)
	return ok
}

func isFunType(t *types.Type) bool {
	switch t.Kind.(type) {
	case types.FunType, types.TypeParamType:
		return true
	}
	return false
}

// The channel a store reports through: a write through a dereference says
// so, and everything else, an element or a field included, is a mutation of
// the variable it hangs off.
func storeChannel(p mir.Place) string {
	switch p := p.(type) {
	case *mir.DerefPlace:
		return escDeref
	case *mir.IndexPlace:
		return storeChannel(p.Base)
	case *mir.FieldPlace:
		if _, viaDeref := p.Base.(*mir.DerefPlace); viaDeref {
			return escMutation
		}
		return storeChannel(p.Base)
	}
	return escMutation
}

// The variable a store narrates as its destination: the local the place
// hangs off, through fields, indexes and dereferences of loaded locals.
// Empty for a compiler temporary, whose store is invisible in the source.
func rootName(p mir.Place) string {
	switch p := p.(type) {
	case *mir.LocalPlace:
		if strings.HasPrefix(p.Local.Name, "__") {
			return ""
		}
		return p.Local.Name
	case *mir.FieldPlace:
		return rootName(p.Base)
	case *mir.IndexPlace:
		return rootName(p.Base)
	case *mir.DerefPlace:
		return valueName(p.Ptr)
	}
	return ""
}

// The variable a value came out of, for the same narration. A value computed
// by a call has no name the reader wrote.
func valueName(e mir.Expr) string {
	switch e := e.(type) {
	case *mir.Load:
		return rootName(e.Place)
	case *mir.Block:
		// Lowering evaluates a materialized value in a wrapper block, which
		// is not something the reader wrote.
		if len(e.Exprs) > 0 {
			return valueName(e.Exprs[len(e.Exprs)-1])
		}
	}
	return ""
}

// One diagnostic prints at most this many trace lines.
//
// A longer flow elides the middle, keeping the borrow, the first hops, and
// the escape. The rendered lines call themselves steps, which is why the
// elision marker reads `... N more steps`.
const traceMaxSteps = 8

// Report every region of a value that `dies` accepts.
//
// An anchored region reports at its borrow. An unanchored one (an arena, a
// closure env, an arm) reports at the site, and only when no anchored region
// dies there too: that borrow already says where the storage lives.
func (g *graph) escapes(val Regions, dies func(*Region) bool, channel string, site base.Span) {
	anchored := false
	for _, x := range val.sorted() {
		if dies(x) && x.anchor != nil {
			anchored = true
			g.escape(x, val[x], channel, site)
		}
	}
	if anchored {
		return
	}
	for _, x := range val.sorted() {
		if dies(x) {
			g.escape(x, val[x], channel, site)
			return
		}
	}
}

// Report one region, once. Reach forms a graph a program can make cyclic (a
// closure stored into the variable it captured by value reaches its own
// captures), so the walk through a closure's captures below remembers where
// it has been.
func (g *graph) escape(r *Region, hop *Hop, channel string, site base.Span) {
	g.escapeSeen(r, hop, channel, site, map[*Region]bool{})
}

// Emit one escape diagnostic for region r, which the value reached through
// hop.
//
// The primary line blames the borrow that created the escaping region and
// falls back to the escape site for a region no borrow anchored. A closure
// env that dies with its frame says so instead of naming a reference, since
// there is none for the reader to find, and also reports each capture dying
// with it. An env bounded by a capture reports as that capture. A closure
// body's own captures say what they are, at the reference into them.
func (g *graph) escapeSeen(r *Region, hop *Hop, channel string, site base.Span, seen map[*Region]bool) {
	if seen[r] {
		return
	}
	seen[r] = true
	if r.kind == kindEnv && r.boundBy != nil {
		g.escapeSeen(r.boundBy, spliceHops(r.reach[r.boundBy], hop), channel, site, seen)
		return
	}
	message := fmt.Sprintf("reference escaping its allocation scope (%s)", channel)
	span := site
	switch {
	case r.kind == kindEnv:
		// Whatever the captures die with is what the closure cannot outlive.
		inLoop := r.scope != g.fun.Body
		switch {
		case r.fstring && inLoop:
			message = "an f-string cannot outlive the loop iteration it is written in (%s): " +
				"build a Str from it with .build(@a)"
		case r.fstring:
			message = "an f-string cannot outlive the function it is written in (%s): " +
				"build a Str from it with .build(@a)"
		case inLoop:
			message = "a closure cannot outlive the iteration its captures live in (%s): box it with Arena.closure()"
		default:
			message = "a closure cannot outlive the frame its captures live on (%s): box it with Arena.closure()"
		}
		message = fmt.Sprintf(message, channel)
	case r.kind == kindContext:
		message = "a closure must not hand back a reference into its own captures"
	case r.anchor != nil:
		span = *r.anchor
	}
	g.reportAt(span, message, traceLines(hop, span, site))
	if r.kind != kindEnv {
		return
	}
	for _, c := range r.reach.sorted() {
		if c.scope != nil && g.encloses(r.scope, c.scope) {
			g.escapeSeen(c, spliceHops(r.reach[c], hop), channel, site, seen)
		}
	}
}

// Continue a capture's steps with the steps its closure took after the
// literal: the capture's history ends at "captured by a closure here", and
// the closure's begins there.
func spliceHops(capture, closure *Hop) *Hop {
	var after []*Hop
	for h := closure; h != nil && h.prev != nil; h = h.prev {
		after = append(after, h)
	}
	out := capture
	for i := len(after) - 1; i >= 0; i-- {
		out = &Hop{prev: out, span: after[i].span, what: after[i].what}
	}
	return out
}

// Append one diagnostic, dropping a repeat of the same message at the same
// span.
func (g *graph) reportAt(span base.Span, message string, notes []string) {
	key := reportKey{span: span, message: message}
	if g.reported[key] {
		return
	}
	g.reported[key] = true
	d := base.NewDiagnostic(span, "%s", message)
	d.Notes = notes
	g.diags = append(g.diags, *d)
}

// Render a trace oldest first, appending the escape site as the final step.
//
// A trace that never leaves the primary line would only restate the
// diagnostic and yields nil.
func traceLines(hop *Hop, primary, site base.Span) []string {
	var steps []*Hop
	for h := hop; h != nil; h = h.prev {
		steps = append(steps, h)
	}
	slices.Reverse(steps)
	interesting := !isSameLine(site, primary)
	for _, s := range steps {
		if !isSameLine(s.span, primary) {
			interesting = true
		}
	}
	if !interesting {
		return nil
	}
	// Frames on one line differ only by column, so each keeps its span and is
	// rendered with the caret that tells them apart. A step the trace already
	// took is dropped: a value that went around a loop, or through a call and
	// back into the storage it came from, retells the same steps, and the
	// reader needs each of them once.
	type frame struct {
		head string
		span base.Span
	}
	frames := make([]frame, 0, len(steps)+1)
	seen := map[string]bool{}
	for _, s := range steps {
		head := fmt.Sprintf("%s: %s", s.span.String(), s.what)
		if seen[head] {
			continue
		}
		seen[head] = true
		frames = append(frames, frame{head, s.span})
	}
	frames = append(frames, frame{fmt.Sprintf("%s: escapes here", site.String()), site})
	if len(frames) > traceMaxSteps {
		elided := len(frames) - traceMaxSteps + 1
		last := frames[len(frames)-1]
		frames = append(frames[:traceMaxSteps-2], frame{fmt.Sprintf("... %d more steps", elided), base.Span{}}, last)
	}
	out := make([]string, 0, len(frames)*3+1)
	out = append(out, "trace:")
	for _, f := range frames {
		out = append(out, "  "+f.head)
		if f.span.Source == nil {
			continue
		}
		for l := range strings.SplitSeq(strings.TrimRight(f.span.StringWithSource(0), "\n"), "\n") {
			out = append(out, "    "+l)
		}
	}
	return out
}

func isSameLine(a, b base.Span) bool {
	if a.Source != b.Source {
		return false
	}
	ra, _ := a.StartPos()
	rb, _ := b.StartPos()
	return ra == rb
}
