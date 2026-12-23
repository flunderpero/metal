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
//	fun[n]() Int { n }       -- the struct holding the closure's captures: dies with the frame
//	extern fun c() Ptr<U8>   -- memory a foreign function handed out: nothing is known about it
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
// Memory a foreign function handed out is outside both rules. Nothing says
// when it dies or who else holds it. So a store into it is neither checked
// nor followed, and a pointer to it may go anywhere. The `unsafe` at the
// foreign call answers for it.
//
//	let page = unsafe malloc(64)    -- may hold a pointer to any local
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
// A chain link stands for everything at its depth, so a store from one link
// into the link before it says nothing new inside the body. It is recorded
// when it happens, because the caller may tell those things apart.
//
//	fun link(o &mut Obj) void { o.pair.long.back = o.pair.short.back }
//
// # Fun values
//
// A closure is a struct holding the captures and a function whose first
// parameter is a reference to that struct. The body is a function like any
// other, and the struct is an argument like any other.
//
//	fun[&mut cell, r]() void { cell.* = r }   -- stores field `r` of the struct into what field `cell` points at
//
// The literal builds the struct and calls the body's effects with it as the
// only argument. What the body does between one capture and another lands
// there, where both are known. Every other argument arrives at a call.
//
// # A body nobody can see
//
// A call through a fun value knows nothing about the body behind it. The fun
// type is the whole contract, and the body may do everything the type permits.
// It reads everything the arguments reach, hands it back, and stores it
// wherever a `&mut`, `[]mut` or allocator lets a body store, each value only
// where its type fits.
//
// The captures of a fun value are one more argument, and the fun type does
// not show it. So a fun value moves references only between the places its
// type shows: nothing of an argument stays in the captures, and no reference
// to the struct holding them comes out. What the captures point at comes out
// only as the result, because the caller holds the fun value and knows what
// it reaches. No call assumes anything else, and a closure body that does
// more is rejected where it is written.
//
//	let keep = fun[&mut cell](s &Int) void { cell.* = s }   -- rejected: `s` stays in `cell`
//	let own = fun[v]() &Int { &v.n }                        -- rejected: a reference to the copy of `v`
//	let give = fun[r](out &mut &Int) void { out.* = r }     -- rejected: `r` goes into an argument
//	let get = fun[r]() &Int { r }
//	get()                         -- points at what `r` points at
//
// The type of a reference or a slice is believed, so a fun value is held to
// it: its body cannot give what a parameter points at another type through a
// raw pointer. A raw pointer argument is not believed. What it points at may
// be read, handed back and written as anything.
//
//	fun(n &U64) &Int { unsafe ffi.ref_ptr(n).cast_ptr.<Int>().cast() }      -- rejected
//	fun(self PtrMut<void>) &Int { &unsafe self.cast_ptr.<Cell>().cast().n } -- fine, and assumed at every call
//
// Both are checked where a body becomes a fun value: a closure where it is
// written, a named function where it becomes a value.
//
// A function with no body is foreign, and nothing is known about what it
// does. A call to it stores nothing, and what it hands back is memory nothing
// is known about. The `unsafe` at the call answers for what the function
// really does with its arguments.
//
//	extern fun keep(dst &mut &Int, src &Int) void
//	unsafe keep(&mut y, &z)       -- reach(slot of y) stays as it was
//
// `noescape` takes flows away. Nothing of a `noescape` argument gets out. A
// call that cannot see the body assumes none of these flows, and a body that
// has one is rejected.
//
//	a `noescape` argument   into the result
//	a `noescape` argument   into another argument
//
// What gets into a `noescape` argument is not restricted. Another argument
// may be stored there as in any other argument, and every call assumes it.
//
//	fun(dst noescape &mut Box, src &Int) void { dst.r = src }    -- fine
//
// What a `noescape` argument holds may be stored anywhere inside that
// argument as well. A call through a fun value assumes every such store that
// the types allow, and it assumes that the body allocated in an arena the
// argument reaches.
//
//	fun(p noescape &mut Pair) void { p.a = p.b }                 -- fine
//	fun(l noescape &mut List) void { l.swap(0, 1) }              -- fine
//	fun(l noescape &mut List) void { l.push(1) }                 -- fine
//	fun(o noescape &mut Obj) void { o.shared.back = o.extra }    -- fine
//
// One store is left out of that. A reference to the storage the argument
// points at goes nowhere, not even back into the argument. What that storage
// points at may live longer than the storage itself, and no call assumes the
// store. A fun value is held to this, a closure where it is written and a
// named function where it becomes a value.
//
//	fun(o noescape &mut Obj) void { o.shared.back = &o.n }       -- rejected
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
// narrates the steps to the escape. A function's effects keep the steps of
// each store as well, so a report at a call narrates what happened inside
// the function, down to the line that stored.
//
// # Beyond escapes
//
// A `noescape` result is a borrowed view of an object. The reference dies
// with the block the call sits in, and what is read through it may be stored
// back into the object it points at and nowhere else.
//
//	let s = names.as_slice()
//	s[0] = s[1]          -- back into the list: fine
//	keep = s[1]          -- out of the list: rejected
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
	"maps"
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
		g.checkFlows()
		g.checkMoves()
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
// how many rounds it takes and never the answer. One thing is taken back: a
// store of the struct holding a closure's captures, when a later walk finds
// that the struct dies earlier (reachClosureMake).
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
	// Whether a capture bounds the lifetime of a closure's captures (kindEnv).
	// They live as long as the frame or the loop iteration otherwise.
	bounded bool
	// Whether the env (kindEnv) belongs to the closure an f-string was lowered
	// to. A report then speaks of the f-string, which is what was written.
	fstring bool
	// What the `noescape` result points at whose content this region stands
	// for (kindConfinedRead).
	object Regions
	// This flag is set once a report says that a pointer at the region
	// outlives it. A check that finds the same pointer later stays silent.
	escaped bool
}

type regionKind uint8

const (
	kindSlot         regionKind = 1  // a local's slot
	kindTemp         regionKind = 2  // an array value only a subslice ever names
	kindArena        regionKind = 3  // an arena, which its handle points at
	kindAlloc        regionKind = 4  // what one expression allocated in an arena
	kindEnv          regionKind = 5  // the struct holding a closure's captures
	kindConfined     regionKind = 6  // a `noescape` call result
	kindConfinedRead regionKind = 7  // what was read through a `noescape` call result
	kindArm          regionKind = 8  // the arm a by-reference match binding lives in
	kindCaller       regionKind = 9  // caller storage behind a parameter
	kindGlobal       regionKind = 10 // a module-level let
	kindUnknown      regionKind = 11 // memory a foreign function handed out
)

func (a *analysis) newRegion(kind regionKind, scope *mir.Block) *Region {
	a.regions++
	return &Region{
		id: a.regions, kind: kind, scope: scope,
		at:   slot{index: -1, part: 0, behind: 0, depth: 0, alloc: nil, allocPart: 0},
		path: nil, whole: nil, reach: Regions{}, anchor: nil, bounded: false, fstring: false,
		object: nil, escaped: false,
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
	// Another history that goes here. A hop that stands for one has no text of
	// its own, and a trace prints the steps of that history in its place. It
	// is the steps a value took inside a called function, up to the store that
	// function made.
	//
	//	set(&mut y, &z)      -- inside: "stored into `a` here", on the line in `set`
	inside *Hop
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
		out[x] = &Hop{prev: hop, span: span, what: what, inside: nil}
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
	// The slot of every local and the struct of captures every closure literal
	// builds on the frame, one region per part of its type.
	slots map[any][]*Region
	// What each allocation made in each arena, one region per part of what it
	// allocates, apart for every site it happened at.
	allocs map[allocKey][]*Region
	// The two regions no block owns: the module-level lets, and memory a
	// foreign function handed out. Every graph has its own pair.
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
		analysis: a, fun: f, regions: map[any]*Region{}, slots: map[any][]*Region{},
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
		// An argument is held in the parameter's slot. The first parameter of
		// a closure body is a reference to the struct holding its captures,
		// and it is a parameter like any other.
		held := g.slot(p)
		for j, pt := range parts(p.Type) {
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

// Return the storage that one allocation made at site, as one set per part of
// what it allocates.
//
// The handle may point at several arenas. Each one gets storage of its own,
// which dies with it. The site is the expression that allocates, or a call
// whose callee did.
//
// An arena the caller handed in is caller storage, so what the body
// allocates there is too, named by the allocation. A call makes storage of
// its own for it, in the arena it passed.
//
//	fun make(@a Arena) &mut Pair { @a.new(Pair(..)) }    -- returns what `@a.new` allocated in {0,0}
//
// A handle read behind a raw pointer may point at anything behind that
// pointer. Nothing is allocated in storage that is known to be no arena: a
// variable, an array value, an allocation, the captures of a closure, a
// module-level let.
//
//	let room = ffi.ref_ptr_mut(&mut view)    -- a body handed `room` allocates nothing in `view`
//
// Memory a foreign function handed out, a `noescape` result and the arm of a
// match stand for storage nobody can look into here. What is allocated there
// lands in it whole.
func (g *graph) allocated(site mir.Expr, alloc *allocation, in Regions) []Regions {
	out := make([]Regions, len(parts(alloc.t)))
	for j := range out {
		out[j] = Regions{}
	}
	for _, r := range in.sorted() {
		kind := kindAlloc
		switch r.kind {
		case kindArena:
		case kindCaller:
			if r.at.alloc != nil {
				continue
			}
			kind = kindCaller
		case kindSlot, kindTemp, kindAlloc, kindEnv, kindGlobal:
			continue
		case kindConfined, kindConfinedRead, kindArm, kindUnknown:
			for j := range out {
				out[j][r] = in[r]
			}
			continue
		}
		key := allocKey{site: site, alloc: alloc, arena: r}
		made, has := g.allocs[key]
		if !has {
			made = g.newParts(kind, parts(alloc.t), r.scope)
			for i, p := range made {
				// The arena reaches what it handed out, which is all a body that
				// only sees the arena, behind a fun value, can hand back.
				r.reach[p] = nil
				if kind == kindCaller {
					p.at = r.at
					p.at.alloc, p.at.allocPart = alloc, i
				}
			}
			g.changed = true
			g.allocs[key] = made
		}
		for j, p := range made {
			out[j][p] = in[r]
		}
	}
	return out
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
		if name := g.rootName(e.Place); name != "" {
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
				if e.Fun.IsNoescape(i) && callee.effects.storesItself(i) {
					g.reportAt(e.Span(), fmt.Sprintf(
						"`%s` stores a reference to the storage its noescape parameter %q points at back into %q, "+
							"so it cannot be a fun value",
						e.Fun.Name, p.Name, p.Name), nil)
				}
			}
			// A call through the value believes the types of the parameters.
			handedBack, stored, retagged := callee.unshownFlows()
			for _, src := range handedBack {
				g.reportAt(e.Span(), fmt.Sprintf(
					"`%s` hands back what its parameter %q points at under another type, "+
						"so it cannot be a fun value",
					e.Fun.Name, e.Fun.Params[src.index].Name), nil)
			}
			for _, flow := range stored {
				g.reportAt(e.Span(), fmt.Sprintf(
					"`%s` stores %s into parameter %q under another type, so it cannot be a fun value",
					e.Fun.Name, storedName(e.Fun, flow[1]), e.Fun.Params[flow[0].index].Name), nil)
			}
			for _, target := range retagged {
				g.reportAt(e.Span(), fmt.Sprintf(
					"`%s` reassigns a union that the type of its parameter %q does not show, "+
						"so it cannot be a fun value",
					e.Fun.Name, e.Fun.Params[target.index].Name), nil)
			}
		}
		// A named fun captures nothing, so its value points at no storage.
		return Regions{}
	case *mir.ArenaCreate:
		r := g.regionAt(e, kindArena, g.cur)
		return Regions{r: &Hop{prev: nil, span: e.Span(), what: "arena created here", inside: nil}}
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
			hop = &Hop{prev: nil, span: span, what: "borrowed here", inside: nil}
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
// Memory a foreign function handed out is outside the rule. Nothing says when
// it dies or who else holds it, so a store into it is neither checked nor
// followed. The `unsafe` at the foreign call answers for it.
//
//	let cell = unsafe get_cell()    -- extern fun get_cell() &mut &Int
//	cell.* = &z                     -- not checked
//	cell.*                          -- points at such memory again, never at z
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
		if d == g.unknown {
			continue
		}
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
			// nothing to report.
			if x.kind == kindConfinedRead {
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
		g.markMixed(d, kept)
	}
}

// Record that the body stored into caller storage a value it read out of that
// same storage.
//
// A link of a caller chain is one region here and may be several to the
// caller: the fields of a struct, the nodes that two references point at. It
// reaches the next link from the start, so such a store grows nothing here.
// The caller has to let all of that storage hold what any of it holds, so
// this is an effect the call replays.
//
//	fun link(o &mut Obj) void { o.pair.long.back = o.pair.short.back }
//	link(&mut local)      -- the node `long` points at may hold what the node `short` points at holds
//
// The same goes for a link that is an arena to the caller and something else
// beside it. It reaches what was allocated in it from the start too.
//
//	fun fill(hs []mut Holder) void { hs[0].slot.r = hs[0].@a.new(7) }
//	fill(hs[..])          -- what `slot` points at may hold what was allocated in `@a`
func (g *graph) markMixed(d *Region, val Regions) {
	if d.kind != kindCaller || d.at.alloc != nil {
		return
	}
	next := d.at
	next.depth = min(next.depth+1, maxDepth)
	for _, x := range val.sorted() {
		in := x.at
		in.alloc, in.allocPart = nil, 0
		if x.kind != kindCaller || (x.at != next && (x.at.alloc == nil || in != d.at)) {
			continue
		}
		if g.effects.Writes[d.at] == nil {
			g.effects.Writes[d.at] = map[slot]*Hop{}
		}
		if _, has := g.effects.Writes[d.at][x.at]; !has {
			g.effects.Writes[d.at][x.at] = val[x]
		}
	}
}

// Panic if any region reaches storage that dies before it.
//
// Checking a value's direct reach is enough only because this holds, and it
// holds only because a rejected store does not happen. A reach that is set
// without going through the store rule keeps to it in one of two ways. A
// parameter's slot and a caller chain reach storage that outlives every
// block. An arena reaching what it handed out and a confined result reaching
// what is read through it reach storage that dies with them. This function
// says so out loud on every program compiled.
func (g *graph) verifyReach() {
	g.everyRegion(func(r *Region) {
		for _, x := range r.reach.sorted() {
			if !g.outlives(x, r) {
				panic(base.Errorf("lifetime: in %s, region %d of kind %d reaches shorter-lived region %d",
					g.fun.Name, r.id, r.kind, x.id))
			}
		}
	})
}

// Call visit once for every region of the function.
func (g *graph) everyRegion(visit func(r *Region)) {
	seen := map[*Region]bool{}
	var walk func(r *Region)
	walk = func(r *Region) {
		if seen[r] {
			return
		}
		seen[r] = true
		visit(r)
		for _, x := range r.reach.sorted() {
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
	made := g.allocated(site, alloc, g.reach(arena))
	out := Regions{}
	for j, dst := range made {
		g.store(dst, val.part(j), escArena, site.Span(), "stored into an arena allocation here")
		out.add(dst)
	}
	return out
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

// One piece of storage a call site can name: what the value in slot `index`
// points at after `depth` dereferences. Slot 0 of a closure body is the
// reference to the struct holding its captures, and the literal is the call
// that binds it.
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
	return g.allocated(site, s.alloc, named)[s.allocPart]
}

// What one function does to the storage its caller can name, which is what a
// call site replays.
//
// Everything here is said in slots, never in regions, because the same record
// has to make sense to every caller.
type FunEffects struct {
	// Per part of the result, the slots it may reach.
	//
	//	fun id(a &Int) &Int { a }                 -- Returns: [{0,0}]
	//	fun first(s []&Int) &Int { s[0] }         -- Returns: [{0,1}]
	//	fun pair(a &Int, b &Int) Pair { Pair(a, b) }   -- Returns: [{0,0}, {1,0}]
	Returns []map[slot]bool
	// Per slot written into, the slots the body stored there, each with the
	// steps the value took in the body up to that store. A report at a call
	// site prints them, so it shows the line that stored.
	//
	//	fun set(a &mut &Int, b &Int) void { a.* = b }  -- Writes: {0,0}: {1,0}, "stored into `a` here"
	Writes map[slot]map[slot]*Hop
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

func newFunEffects(results int) *FunEffects {
	eff := &FunEffects{
		Returns: make([]map[slot]bool, results), Writes: map[slot]map[slot]*Hop{},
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
// Only caller regions are recorded. A scoped region of this function is one
// the caller must never be told about. A module's let is immutable, so a
// caller learns nothing from hearing of it. Nothing is known about memory a
// foreign function handed out, so there is nothing to tell.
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
	//
	// Two regions can stand for one slot: what one expression allocated when
	// it ran for two calls. The steps of the first one are kept, so a report
	// names the same store every time the program is compiled.
	writes := func(r, implied *Region) {
		for _, x := range r.reach.sorted() {
			in := x.at
			in.alloc, in.allocPart = nil, 0
			if x.kind != kindCaller || x == implied || (x.at.alloc != nil && in == r.at) {
				continue
			}
			if eff.Writes[r.at] == nil {
				eff.Writes[r.at] = map[slot]*Hop{}
			}
			if eff.Writes[r.at][x.at] == nil {
				eff.Writes[r.at][x.at] = r.reach[x]
			}
		}
	}
	for _, chain := range g.chains {
		for _, r := range chain {
			writes(r, chain[min(r.at.depth+1, maxDepth)])
		}
	}
	allocs := slices.SortedFunc(maps.Values(g.allocs), func(a, b []*Region) int {
		return a[0].id - b[0].id
	})
	for _, made := range allocs {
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

// Call a named function: replay its effects with the slots bound to the
// arguments.
//
// Slot {i,d} is what argument i points at after d dereferences, so binding it
// is the argument's reach followed that far, from the part the slot names.
//
//	fun first(s []&Int) &Int { s[0] }    -- returns {0,1}
//	first(arr[..])                       -- {0,0} = {slot of arr}, {0,1} = its reach
//	fun name(f &Foo) Str { f.name }      -- returns part `name` of {0,0}, one dereference in
//	name(&foo)                           -- {slot of foo.name}, then its reach
//
// A function with no body is foreign, and nothing is known about what it does.
func (g *graph) call(site mir.Expr, f *mir.Fun, args []Reach, argExprs []mir.Expr) Reach {
	callee := g.graphs[f]
	if callee == nil {
		// A foreign function is not assumed to store one argument into
		// another, and what it hands back has no lifetime. The `unsafe` at
		// the call answers for where that really points.
		if !carries(site.Type()) {
			return Reach{Regions{}}
		}
		return Reach{Regions{g.unknown: nil}}
	}
	eff := callee.effects
	// A slot the body named, narrated by the argument that carried it in.
	passed := fmt.Sprintf("passed to `%s` here", f.Name)
	bound := func(s slot) Regions {
		return g.bindSlot(site, s, args[s.index], f.Params[s.index].Type).step(argExprs[s.index].Span(), passed)
	}
	out := make(Reach, len(eff.Returns))
	returned := fmt.Sprintf("returned from `%s` here", f.Name)
	for j, part := range eff.Returns {
		out[j] = Regions{}
		for _, s := range sortedSlots(part) {
			out[j].add(bound(s).step(site.Span(), returned))
		}
	}
	g.replayWrites(site, eff, bound)
	retags := Regions{}
	for _, target := range sortedSlots(eff.Retags) {
		retags.add(bound(target))
	}
	g.markRetag(site, retags)
	for _, target := range sortedSlots(eff.Lumps) {
		g.lump(bound(target))
	}
	if f.NoescapeReturn && carries(site.Type()) {
		confined := g.confine(site, out.all())
		for j := range out {
			out[j].add(confined)
		}
	}
	return out
}

// Replay every store of a body at the site that can name its slots.
//
// What the body stored into a slot is stored into what the slot is bound to
// here, under the STORE rule. The value takes along the steps it took in the
// body, so a report of it shows the line in the body that stored.
//
//	fun set(a &mut &Int, b &Int) void { a.* = b }    -- {0,0} receives {1,0}
//	set(&mut y, &z)                                  -- reach(slot of y) grows by {slot of z}
func (g *graph) replayWrites(site mir.Expr, eff *FunEffects, bound func(slot) Regions) {
	for _, target := range sortedSlots(eff.Writes) {
		val := Regions{}
		for _, src := range sortedSlots(eff.Writes[target]) {
			for x, hop := range bound(src) {
				if _, has := val[x]; !has {
					val[x] = &Hop{prev: hop, span: base.Span{}, what: "", inside: eff.Writes[target][src]}
				}
			}
		}
		g.store(bound(target), val, escMutation, site.Span(), "")
	}
}

// Make a closure: build the struct holding its captures, replay what the body
// does among them, and return a reference to the struct.
//
// The literal is the one place that knows both the body and what was
// captured. A call through the fun value knows neither, so what the body
// writes from one capture into what another points at is replayed here, with
// the body's first parameter bound to the struct.
//
//	fun[&mut cell, r]() void { cell.* = r }   -- reach(slot of cell) grows by reach(r), under STORE
//
// The struct is built on the frame, or in an arena with `@a.closure()`. On
// the frame it is bounded by the innermost block a capture points into:
// pretending it dies there is what lets a closure that captures a block local
// be used inside the block, while leaving the block with it reports the
// capture.
//
//	fun f() &Int {
//	    mut local = 99
//	    let g = fun[&local]() &Int { local }
//	    g()             -- may point at what the captures point at, the slot of local: rejected
//	}
func (g *graph) reachClosureMake(e *mir.ClosureMake) Regions { //nolint:funlen // one literal, built in one linear pass
	if len(e.Env.Fields) == 0 {
		// A closure that captured nothing has no struct: nothing can be read
		// out of it and nothing written into it.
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
	var env Regions
	if e.Arena != nil {
		env = g.allocate(e, e.Arena, e.Env.Type(), each)
	} else {
		// One literal has one struct of captures on the frame, so it outlives
		// every block the frame contains. A second iteration writes over it,
		// so it dies with the innermost one.
		held := g.fun.Body
		if g.loop != nil {
			held = g.loop
		}
		bounded := false
		storage, made := g.slots[e]
		if made {
			held, bounded = storage[0].scope, storage[0].bounded
		}
		for _, c := range each.all().sorted() {
			if c.scope != nil && g.encloses(c.scope, g.cur) && g.encloses(held, c.scope) && c.scope != held {
				held, bounded = c.scope, true
			}
		}
		if !made {
			storage = g.newParts(kindEnv, parts(e.Env.Type()), held)
			g.slots[e] = storage
		}
		moved := storage[0].scope != held
		env = Regions{}
		for j, r := range storage {
			r.scope, r.bounded, r.fstring = held, bounded, e.FString
			g.store(Regions{r: nil}, each.part(j), escMutation, e.Span(), "")
			env[r] = &Hop{prev: nil, span: e.Span(), what: captured, inside: nil}
		}
		// What a capture points at is only known once every walk is done, so
		// an earlier walk may have taken the struct to live longer than it
		// does. It only ever moves to a block further in. A store of the
		// struct that passed before the move is taken back here, and the walk
		// that reports rejects it where it is written.
		//
		//	mut keep = fun() Int { 0 }
		//	{
		//	    let c = 5
		//	    let r = later(&c)       -- nothing is known about `later` on the first walk
		//	    keep = fun[r]() Int { r.* }
		//	}
		if moved {
			g.everyRegion(func(q *Region) {
				for _, r := range storage {
					if !g.outlives(r, q) {
						delete(q.reach, r)
					}
				}
			})
		}
	}
	// The other arguments are not at hand here, so a slot of one is bound to
	// nothing. Nothing is lost by that. A body that stores a capture into one
	// of them is rejected, and so is a body that stores one of them into a
	// capture (checkFlows).
	bound := func(s slot) Regions {
		if s.index != 0 {
			return Regions{}
		}
		return g.bindSlot(e, s, Reach{env}, e.Fun.Params[0].Type)
	}
	eff := g.graphs[e.Fun].effects
	g.replayWrites(e, eff, bound)
	for _, target := range sortedSlots(eff.Lumps) {
		g.lump(bound(target))
	}
	return env
}

// Call a fun value.
//
// The value's type is the whole contract, and the value points at the struct
// holding its captures. Nothing here asks which literal is behind the value.
//
//	let upper = fun[@outer](s Str) Str { s.repeat(1, @outer) }
//	upper("ab".repeat(2, @inner))   -- nothing of `s` stays in `@outer`, so `@inner` may be shorter
func (g *graph) reachCallIndirect(e *mir.CallIndirect) Regions {
	callee := g.reach(e.Callee)
	args := make([]Regions, len(e.Args))
	for i, arg := range e.Args {
		args[i] = g.reach(arg)
	}
	ft := base.Cast[types.FunType](e.Callee.Type().Kind)
	out := g.unknownCall(e, ft, callee, args, e.Args)
	if ft.NoescapeReturn && carries(e.Type()) {
		out.add(g.confine(e, out))
	}
	return out
}

// Call a fun value, whose body nobody can see, and return what it may hand
// back: the worst it could do with these arguments, given only its type. It
// reads everything they reach, hands all of it back, and stores all of it
// wherever a type lets a body store, each value only where its type fits.
//
//	fun run(keep fun(&mut &Int, &Int) void) void { .. }
//	keep(&mut y, &z)      -- reach(slot of y) grows by {slot of z}: STORE
//	                      -- and not by {slot of y}: a `&mut &Int` is no `&Int`
//
// callee is the fun value called. It points at the struct holding the
// captures, which is one more argument. The fun type does not show it, so
// what the captures point at comes out only as the result. Nothing of it is
// stored into an argument, nothing of an argument stays in the captures, and
// no reference to the struct itself comes out.
//
//	let get = fun[r]() &Int { r }
//	get()                 -- points at what `get` reaches
//
// A body can also make a raw pointer out of every pointer it is handed, so
// the storage each one points into is one piece from here on.
//
//	fun run(f fun(&&Int) &Int) &Int { f(&pair.a) }   -- may hand back what `pair.b` holds
func (g *graph) unknownCall( //nolint:funlen // one linear rule, split by comments
	site mir.Expr, ft types.FunType, callee Regions, args []Regions, argExprs []mir.Expr,
) Regions {
	const stored = "written through a called fun value here"
	all := g.newAccess(false)
	// Every body can reach memory a foreign function handed out: it calls one,
	// or reads a pointer that one returned. So such memory may be handed back,
	// and it may end up wherever the body can write.
	//
	//	fun fill(init fun(&mut Stack) void, s &mut Stack) void { init(s) }
	//	                      -- `s.top` may point at such memory afterwards
	all.note(g.unknown, nil, nil)
	// Nothing of a `noescape` argument gets out, so none of it is read here.
	for i, a := range args {
		if ft.IsNoescape(i) {
			continue
		}
		a = a.step(argExprs[i].Span(), "passed to a called fun value here")
		for _, leaf := range pointerLeaves(ft.Params[i]) {
			for _, r := range a.sorted() {
				all.walk(leaf, r, a[r], true, true)
			}
		}
	}
	// The body reads its captures as well, and what they point at comes out
	// only as the result. The struct holding them is read one dereference in:
	// no reference to the struct itself comes out. Nothing is stored into the
	// captures here, and nothing of them into an argument. A closure body that
	// does one of these is rejected where it is written (checkFlows), and what
	// it does among its own captures was replayed there too.
	captures := callee.deref().reachable()
	// An unknown body can re-tag any union it can write to, which is every
	// argument whose type leads to one, and everything a fun value carries.
	retags := Regions{}
	for i, a := range args {
		if reachesUnion(ft.Params[i]) {
			retags.add(a.reachable())
		}
	}
	retags.add(captures)
	g.markRetag(site, retags)
	for _, w := range all.writable.sorted() {
		for _, t := range all.holds[w] {
			g.store(Regions{w: nil}, all.fitting(t), escMutation, site.Span(), stored)
		}
	}
	everything := all.fitting(nil)
	for _, w := range all.arenas.sorted() {
		g.store(Regions{w: nil}, everything, escMutation, site.Span(), stored)
	}
	// A `noescape` argument is read on its own, and what is read there is
	// stored nowhere but in the argument itself. The storage the argument
	// points at is not read: a reference to it goes nowhere, and a body that
	// stores one is rejected where it is written (storesItself).
	for i, a := range args {
		if !ft.IsNoescape(i) {
			continue
		}
		object := g.newAccess(true)
		for _, leaf := range pointerLeaves(ft.Params[i]) {
			for _, r := range a.sorted() {
				object.walk(leaf, r, a[r], false, true)
			}
		}
		// What the other arguments reach may be stored in the object, and so
		// may what the object itself holds, each value only where its type
		// fits.
		//
		//	fun fill(f fun(noescape &mut Box, &Int) void, b &mut Box, x &Int) void { f(b, x) }
		//	-- `b.r` may point at what `x` points at afterwards
		//	fun apply(f fun(noescape &mut Obj) void, o &mut Obj) void { f(o) }
		//	-- `o.shared.back` may point at what `o.extra` points at afterwards
		for _, w := range object.writable.sorted() {
			for _, t := range object.holds[w] {
				g.store(Regions{w: nil}, all.fitting(t), escMutation, site.Span(), stored)
				g.store(Regions{w: nil}, object.fitting(t), escMutation, site.Span(), stored)
			}
		}
		// What the object reaches may come to point at something allocated in
		// an arena the object reaches, and what is allocated there may hold
		// what the object holds and what the other arguments reach.
		//
		//	fun fill(f fun(noescape &mut StrWriter) void, sw &mut StrWriter) void { f(sw) }
		//	-- the writer's buffer may be a new one in the writer's arena afterwards
		//
		// What the body allocated is storage this call made, in every arena
		// the object reaches.
		grown := g.allocated(site, g.unseen, object.arenas)[0]
		held := object.fitting(nil)
		held.add(grown)
		held.add(everything)
		g.store(grown, held, escMutation, site.Span(), stored)
		for _, w := range object.writable.sorted() {
			g.store(Regions{w: nil}, grown, escMutation, site.Span(), stored)
		}
	}
	if !carries(site.Type()) {
		return Regions{}
	}
	handed := all.fitting(site.Type()).union(captures)
	return handed.step(site.Span(), "returned by a called fun value here")
}

// This is what a body nobody can see can do with the storage it is handed.
//
// It is worked out from the types alone. It says what the body can read, what
// it can write into, and where it can allocate.
type access struct {
	g *graph
	// These two hold the storage the body can read and every type it reached
	// that storage through. The type says where a value pointing there may be
	// stored. A nil type fits anywhere.
	read   Regions
	readAs map[*Region][]*types.Type
	// These two hold the storage the body may write into through a `&mut` or
	// a `[]mut`, and every type it was reached as holding. Two arguments of
	// different types may point at the same storage.
	writable Regions
	holds    map[*Region][]*types.Type
	// This is the storage reached through an allocator. A body can allocate
	// there, so it takes anything.
	arenas Regions
	// Reaching one storage through one type twice adds nothing. Reaching it
	// readably after reaching it unreadably does, so the two are different
	// visits.
	seen map[visit]bool
	// This says whether the walk stays inside one object. Memory a foreign
	// function handed out and the module's lets are no part of an object.
	inObject bool
}

type visit struct {
	t                *types.Type
	r                *Region
	readable, inside bool
}

func (g *graph) newAccess(inObject bool) *access {
	return &access{
		g: g, read: Regions{}, readAs: map[*Region][]*types.Type{},
		writable: Regions{}, holds: map[*Region][]*types.Type{}, arenas: Regions{},
		seen: map[visit]bool{}, inObject: inObject,
	}
}

// Record storage the body can read and the type it reached it through.
//
// A region noted without its type would silently fit nowhere, so both are
// written here and nowhere else.
func (acc *access) note(r *Region, hop *Hop, as *types.Type) {
	if _, has := acc.read[r]; !has {
		acc.read[r] = hop
	}
	acc.readAs[r] = append(acc.readAs[r], as)
}

// Follow one pointer-shaped component of a value into the storage r it
// points at, and on into everything reached from there.
//
// readable says whether the pointer itself is read, inside whether what it
// points at is. t is the type of the pointer. It is nil in storage a fun
// value captured, where all of it is followed.
func (acc *access) walk(t *types.Type, r *Region, hop *Hop, readable, inside bool) {
	key := visit{t, r, readable, inside}
	if acc.seen[key] || (acc.inObject && (r == acc.g.unknown || r == acc.g.global)) {
		return
	}
	acc.seen[key] = true
	if readable {
		acc.note(r, hop, t)
	}
	if t == nil {
		for _, x := range r.reach.sorted() {
			acc.walk(nil, x, spliceHops(r.reach[x], hop), readable, inside)
		}
		return
	}
	elem, mut, pointer := pointee(t)
	_, allocator := t.Kind.(types.AllocatorType)
	_, raw := t.Kind.(types.PtrType)
	switch {
	case raw:
		// A raw pointer may hold anything: the body can cast it to a pointer
		// of any type. So everything behind it is storage of no type, and each
		// struct in it is one piece. All of it may be written with anything,
		// and an arena in it may be allocated in. Storage of the caller may be
		// an arena as well. A `Ptr` is no exception: a `&mut` may sit behind
		// it.
		//
		//	fun(self PtrMut<void>) &Int { &unsafe self.cast_ptr.<Cell>().cast().n }
		//
		// Reading follows the same rule as behind a reference. A reference to
		// the storage the pointer points at is read only where the pointer is
		// read. That storage may point back at itself, and then such a
		// reference is part of what it holds.
		behind := Regions{r: hop}.reachable()
		acc.g.lump(behind)
		held := Regions{}
		if inside {
			held = Regions{r: hop}.deref().reachable()
		}
		for _, x := range behind.sorted() {
			if acc.inObject && (x == acc.g.unknown || x == acc.g.global) {
				continue
			}
			_, deeper := held[x]
			if deeper || (readable && x == r) {
				acc.note(x, behind[x], nil)
			}
			acc.writable[x] = behind[x]
			acc.holds[x] = append(acc.holds[x], nil)
			if x.kind == kindArena || x.kind == kindCaller {
				acc.arenas[x] = behind[x]
			}
		}
	case pointer:
		acc.g.lump(Regions{r: hop})
		if mut && carries(elem) {
			acc.writable[r] = hop
			acc.holds[r] = append(acc.holds[r], elem)
		}
		for _, leaf := range pointerLeaves(elem) {
			for _, x := range r.reach.sorted() {
				acc.walk(leaf, x, r.reach[x], inside, inside)
			}
		}
	case allocator:
		acc.arenas[r] = hop
	case isFunType(t):
		// A fun value the body received can be handed back whole, so its
		// captures travel with it. It can also be called there, and what its
		// captures point at may come out of that call. No type describes
		// that, so it is walked without one. It is only read: a fun value
		// keeps nothing it is called with. The struct holding the captures
		// is noted as the fun value alone, because no call hands out a
		// reference to it.
		for _, x := range r.reach.sorted() {
			acc.walk(nil, x, spliceHops(r.reach[x], hop), readable, readable)
		}
	}
}

// Return the regions a value of type t may point at.
//
// Those are the regions the body reached through a type that fits one of t's
// pointer leaves. A nil t is storage that takes everything.
func (acc *access) fitting(t *types.Type) Regions {
	out := Regions{}
	for _, r := range acc.read.sorted() {
		for _, as := range acc.readAs[r] {
			if as == nil || t == nil || fits(as, t) {
				out[r] = acc.read[r]
				break
			}
		}
	}
	return out
}

// Report every flow of the body that its signature forbids.
//
// The effects are the whole evidence. A `noescape` parameter reaching the
// return value or another parameter's storage is one the caller still holds
// after the call returns.
//
//	fun leak(x noescape &Int) &Int { x }
//	fun keep(dst &mut Box, src noescape &Int) void { dst.* = Box(src) }
//
// A closure moves references only between the places its fun type shows, and
// the captures are none of them. So it keeps no parameter in what it
// captured, and it stores nothing it captured into a parameter, `noescape` or
// not. A caller of the fun value could account for neither. The report is
// made at the step of the body that stored, and it narrates a store a called
// function made.
//
//	fun[&mut cell](s &Int) void { cell.* = s }
//	fun[&mut cell](s &Int) void { set(cell, s) }
//	fun[r](out &mut &Int) void { out.* = r }
//
// A closure hands out no reference to the struct holding its captures either,
// as its result or into a parameter: a caller of the fun value does not know
// where that struct lives. The report is made at the `&` that made the
// reference.
//
//	fun[v]() &Int { &v.n }
//	fun[v](out &mut &Int) void { out.* = &v.n }
//
// A closure is also held to the types of its parameters (unshownFlows), and
// it stores no reference to the storage a `noescape` parameter points at back
// into that parameter (storesItself).
//
//	fun(n &U64) &Int { unsafe ffi.ref_ptr(n).cast_ptr.<Int>().cast() }
//	fun(o noescape &mut Obj) void { o.shared.back = &o.n }
//
// Every call assumes the flows that are left: between the arguments, from
// the arguments into the result, from what the captures point at into the
// result, and from what a `noescape` argument holds back into it.
func (g *graph) checkFlows() { //nolint:funlen // one linear list of checks, split by comments
	f := g.fun
	for _, slots := range g.effects.Returns {
		for _, src := range sortedSlots(slots) {
			if f.IsNoescape(src.index) {
				from := f.Params[src.index]
				g.reportAt(from.Origin.Span,
					fmt.Sprintf("noescape parameter %q must not escape through the return value", from.Name), nil)
			}
		}
	}
	for _, chain := range g.chains {
		own := chain[0]
		if !f.Closure || own.at.index != 0 {
			continue
		}
		span := f.Params[0].Origin.Span
		if own.anchor != nil {
			span = *own.anchor
		}
		for _, slots := range g.effects.Returns {
			if slots[own.at] {
				g.reportAt(span, fmt.Sprintf("a closure cannot hand back a reference to its capture %q",
					captureName(f, own.at)), nil)
			}
		}
		for _, target := range sortedSlots(g.effects.Writes) {
			steps, stored := g.effects.Writes[target][own.at]
			if stored && target.index > 0 {
				g.reportAt(span, fmt.Sprintf("a closure cannot store a reference to its capture %q into parameter %q",
					captureName(f, own.at), f.Params[target.index].Name), traceLines(steps, span))
			}
		}
	}
	if f.Closure {
		handedBack, stored, retagged := g.unshownFlows()
		for _, src := range handedBack {
			p := f.Params[src.index]
			g.reportAt(p.Origin.Span, fmt.Sprintf(
				"a closure cannot hand back what parameter %q points at under another type", p.Name), nil)
		}
		for _, flow := range stored {
			g.reportAt(f.Params[flow[1].index].Origin.Span, fmt.Sprintf(
				"a closure cannot store %s into parameter %q under another type",
				storedName(f, flow[1]), f.Params[flow[0].index].Name), nil)
		}
		for _, target := range retagged {
			p := f.Params[target.index]
			g.reportAt(p.Origin.Span, fmt.Sprintf(
				"a closure cannot reassign a union that the type of parameter %q does not show", p.Name), nil)
		}
	}
	for i, p := range f.Params {
		// A store into what the parameter itself reaches is no escape: the
		// caller replays it like any other effect. A closure is called by
		// callers that cannot, and they assume no store of a reference to
		// the storage the parameter points at.
		if f.Closure && f.IsNoescape(i) && g.effects.storesItself(i) {
			g.reportAt(p.Origin.Span, fmt.Sprintf(
				"a closure cannot store a reference to the storage noescape parameter %q points at back into %q",
				p.Name, p.Name), nil)
		}
	}
	for _, target := range sortedSlots(g.effects.Writes) {
		for _, src := range sortedSlots(g.effects.Writes[target]) {
			if src.index == target.index {
				continue
			}
			steps := g.effects.Writes[target][src]
			if f.Closure && target.index == 0 {
				span := storeSpan(steps, f.Params[src.index].Origin.Span)
				g.reportAt(span, fmt.Sprintf("a closure cannot keep parameter %q in capture %q",
					f.Params[src.index].Name, captureName(f, target)), traceLines(steps, span))
				continue
			}
			// A reference to the struct holding the captures was reported
			// above. This is what the captures point at.
			if f.Closure && src.index == 0 && src.depth > 0 {
				into := f.Params[target.index]
				span := storeSpan(steps, into.Origin.Span)
				g.reportAt(span, fmt.Sprintf("a closure cannot store %s into parameter %q",
					storedName(f, src), into.Name), traceLines(steps, span))
				continue
			}
			if f.IsNoescape(src.index) {
				from := f.Params[src.index]
				g.reportAt(from.Origin.Span,
					fmt.Sprintf("noescape parameter %q must not escape through other parameters", from.Name), nil)
			}
		}
	}
}

// Return the place a report of a store points at.
//
// That is the last step of the stored value that has a text, which is the
// store itself. A store a called function made has no text of its own. The
// step before it is the argument handed to that function. A store into a
// place without a name adds no step at all, so it can only be reported at the
// parameter.
func storeSpan(steps *Hop, parameter base.Span) base.Span {
	last := steps
	for last != nil && last.what == "" {
		last = last.prev
	}
	if last == nil {
		return parameter
	}
	return last.span
}

// The effects of the body that the types of its parameters do not show: every
// slot handed back, every pair of a slot stored into and the slot stored
// there, and every slot that receives a whole-union write.
//
// A call through a fun value believes the type of a reference or a slice, and
// it assumes an effect only where the types fit. A body that re-types what a
// parameter points at through a raw pointer can do more, and no caller of the
// fun value would hear of it.
//
//	fun(n &U64) &Int { unsafe ffi.ref_ptr(n).cast_ptr.<Int>().cast() }
//	fun(n &mut Int, r &Int) void { unsafe ffi.ref_ptr_mut(n).offset(1).cast_ptr.<&Int>().write(r) }
//
// The parameters are read here the way such a call reads its arguments, on
// storage no body has touched, and every effect is held against that reading.
// Nothing of a `noescape` parameter gets out, so it is written and not read.
// What the body allocated is read as the arena it is in.
//
// A reference that a `noescape` parameter holds may go back into that
// parameter. For that store the parameter is read a second time, the way a
// call reads the object it hands over.
//
//	fun(p noescape &mut Pair) void {
//	    let n = unsafe ffi.ref_ptr_mut(&mut p.a.n).cast_ptr.<&Int>()
//	    unsafe n.write(p.b.y)       -- `p.a.n` is a `U64`, so no call assumes an `&Int` stored there
//	}
//
// The captures have rules of their own. A store into what the body allocated
// is one every call assumes.
//
//nolint:funlen // two readings and three linear lists
func (g *graph) unshownFlows() (handedBack []slot, stored [][2]slot, retagged []slot) {
	f := g.fun
	fresh := g.newGraph(f)
	acc := fresh.newAccess(false)
	object := fresh.newAccess(true)
	at := map[slot]*Region{}
	for _, chain := range fresh.chains {
		for _, r := range chain {
			at[r.at] = r
		}
		i := chain[0].at.index
		if f.Closure && i == 0 {
			continue
		}
		read := !f.IsNoescape(i)
		for _, leaf := range pointerLeaves(f.Params[i].Type) {
			acc.walk(leaf, chain[0], nil, read, read)
			if !read {
				object.walk(leaf, chain[0], nil, false, true)
			}
		}
	}
	readable := func(src slot) bool {
		captures := f.Closure && src.index == 0
		return !captures && !f.IsNoescape(src.index)
	}
	shown := func(reading *access, src slot, into *types.Type) bool {
		src.alloc, src.allocPart = nil, 0
		return slices.ContainsFunc(reading.readAs[at[src]], func(as *types.Type) bool {
			return as == nil || into == nil || fits(as, into)
		})
	}
	for _, slots := range g.effects.Returns {
		for _, src := range sortedSlots(slots) {
			if readable(src) && !shown(acc, src, f.Return) {
				handedBack = append(handedBack, src)
			}
		}
	}
	for _, target := range sortedSlots(g.effects.Writes) {
		capture := f.Closure && target.index == 0
		if target.alloc != nil || capture {
			continue
		}
		for _, src := range sortedSlots(g.effects.Writes[target]) {
			reading := acc
			if !readable(src) {
				// A reference that a `noescape` parameter holds may go back
				// into that parameter, and a call assumes it only where the
				// types fit. What the body allocated in the parameter goes
				// anywhere in it. A reference to the storage the parameter
				// points at goes nowhere.
				if src.index != target.index || src.alloc != nil || src.depth == 0 {
					continue
				}
				reading = object
			}
			fitsOne := slices.ContainsFunc(acc.holds[at[target]], func(into *types.Type) bool {
				return shown(reading, src, into)
			})
			if !fitsOne {
				stored = append(stored, [2]slot{target, src})
			}
		}
	}
	for _, target := range sortedSlots(g.effects.Retags) {
		capture := f.Closure && target.index == 0
		if !capture && !reachesUnion(f.Params[target.index].Type) {
			retagged = append(retagged, target)
		}
	}
	return handedBack, stored, retagged
}

// What a body stored, said for a report of the store.
//
//	what parameter "s" points at
//	what capture "r" points at
//	what it allocated in parameter "@a"
func storedName(f *mir.Fun, src slot) string {
	in := fmt.Sprintf("parameter %q", f.Params[src.index].Name)
	if f.Closure && src.index == 0 {
		in = fmt.Sprintf("capture %q", captureName(f, src))
	}
	if src.alloc != nil {
		return "what it allocated in " + in
	}
	return "what " + in + " points at"
}

// The name of the capture that a slot of a closure body's first parameter is
// in.
//
// MIR builds the struct with one field per capture, and a part's first field
// is the capture it is in.
func captureName(f *mir.Fun, s slot) string {
	env := base.Cast[types.RefType](f.Params[0].Type.Kind).Elem
	return base.Cast[types.StructType](env.Kind).Fields[parts(env)[s.behind].path[0].field].Name
}

// Reports whether the body stores a reference to the storage parameter i
// points at into storage it reached through parameter i.
//
//	struct Obj { n Int, shared &mut Shared }
//	fun(o noescape &mut Obj) void { o.shared.back = &o.n }
//
// Whether the `Shared` dies before the `Obj` does, only a caller knows. A
// function called by name leaves that to the call, which replays the store
// against its own lifetimes. A call through a fun value has no body to
// replay, and it does not assume this store: the storage a `noescape`
// argument points at is the one thing of the argument that such a call does
// not read. So a fun value must not hold the store, not even into what it
// allocates.
//
//	fun(o noescape &mut Obj) void { o.shared.keep = o.@a.new(Box(&o.n)) }
//
// Every other reference found behind the parameter may go back into it. A
// call assumes that wherever the types fit (unshownFlows).
//
//	fun(o noescape &mut Obj) void { o.shared.back = o.extra }
func (eff *FunEffects) storesItself(i int) bool {
	for target, srcs := range eff.Writes {
		if target.index != i {
			continue
		}
		for src := range srcs {
			if src.index == i && src.alloc == nil && src.depth == 0 {
				return true
			}
		}
	}
	return false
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
// signature describes. A raw pointer counts as well, because it may hold
// anything.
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
	case types.UnionType, types.TypeParamType, types.FunType, types.PtrType:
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
// A leaf that cannot be written through may also show that field or element
// as less than it is. The type checker converts a reference that way.
//
// Memory reached through an allocator fits every pointer: anything may have
// been allocated in it. That includes a closure the body boxed there, which
// is the one way a fun value it hands back can hold a value it was given.
//
// A fun value fits every place of a fun type. The type checker lets one stand
// where a fun type with fewer promises is asked for, and telling those apart
// here would only repeat its rule.
//
// Every value fits a raw pointer. The type of a raw pointer says nothing about
// what it points at, because it can be cast to a raw pointer of any other
// type.
//
//	fits(&mut Cell, PtrMut<void>)   true   `ffi.ref_ptr_mut(c).cast_ptr.<void>()` points at the cell
//	fits(&mut &Int, &Int)     false   a `&mut &Int` is not an `&Int`, and points at no Int
//	fits(&&mut Int, &&Int)    true    the checker accepts `let r &&Int = a` for an `a &&mut Int`
//	fits(&&Int, &&mut Int)    false   an `&Int` is never read as a `&mut Int`
//	fits(&Int, fun() Int)     false   an `&Int` does not point at the captures of a fun value
//	fits(fun(noescape &Int) Int, fun(&Int) Int)   true   the checker accepts `keep = g`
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
		if leaf == as || (isFunType(as) && isFunType(leaf)) {
			return true
		}
		if _, raw := leaf.Kind.(types.PtrType); raw {
			return true
		}
		if !asPointer {
			continue
		}
		leafElem, leafMut, _ := pointee(leaf)
		if leafElem == nil || (leafMut && !asMut) {
			continue
		}
		held := byValue(asElem)
		if _, isSlice := leaf.Kind.(types.SliceType); isSlice {
			held = arrayElems(as)
		}
		for _, h := range held {
			if h == leafElem || (!leafMut && readsAs(h, leafElem)) {
				return true
			}
		}
	}
	return false
}

// Reports whether a value of type held can be read as a value of type shown.
//
// Nothing can be written through a `&` or a `[]`. So the type checker lets
// one show what it points at as less than it is: a `&mut` as a `&`, a `[]mut`
// as a `[]`, a subset of an enum as its root, and a fun value as one that
// promises less. A body can take several such steps in a row, so they count
// as one here.
//
//	readsAs(&mut Int, &Int)           true    `&&mut Int` converts to `&&Int`
//	readsAs([]mut &mut Int, []&Int)   true    `&[]mut &mut Int` converts to `&[]&mut Int`, and that to `&[]&Int`
//	readsAs(Sub, Root)                true    `&Sub` converts to `&Root`
//	readsAs(&Int, &mut Int)           false   an `&Int` cannot be written through
func readsAs(held, shown *types.Type) bool {
	if held == shown || (isFunType(held) && isFunType(shown)) {
		return true
	}
	switch h := held.Kind.(type) {
	case types.EnumType:
		return h.Root == shown
	case types.RefType:
		s, isRef := shown.Kind.(types.RefType)
		return isRef && !s.Mut && readsAs(h.Elem, s.Elem)
	case types.SliceType:
		s, isSlice := shown.Kind.(types.SliceType)
		return isSlice && !s.Mut && readsAs(h.Elem, s.Elem)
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
func (g *graph) rootName(p mir.Place) string {
	switch p := p.(type) {
	case *mir.LocalPlace:
		if strings.HasPrefix(p.Local.Name, "__") {
			return ""
		}
		return p.Local.Name
	case *mir.FieldPlace:
		// A closure body gets its captures in a struct behind its first
		// parameter. Each field has the name of the variable it captured.
		//
		//	fun[&mut bag, r]() void { bag.item = r }     -- "stored into `bag` here"
		if g.fun.Closure && p.Base.Type() == base.Cast[types.RefType](g.fun.Params[0].Type.Kind).Elem {
			return base.Cast[types.StructType](p.Base.Type().Kind).Fields[p.Field].Name
		}
		return g.rootName(p.Base)
	case *mir.IndexPlace:
		return g.rootName(p.Base)
	case *mir.DerefPlace:
		return g.valueName(p.Ptr)
	}
	return ""
}

// The variable a value came out of, for the same narration. A value computed
// by a call has no name the reader wrote.
func (g *graph) valueName(e mir.Expr) string {
	switch e := e.(type) {
	case *mir.Load:
		return g.rootName(e.Place)
	case *mir.Block:
		// Lowering evaluates a materialized value in a wrapper block, which
		// is not something the reader wrote.
		if len(e.Exprs) > 0 {
			return g.valueName(e.Exprs[len(e.Exprs)-1])
		}
	}
	return ""
}

// One diagnostic prints at most this many trace lines.
//
// A longer flow elides the middle. It keeps the borrow and the first hops,
// and it keeps the last three steps. The store that a report is about is
// among those, also when a called function made it. The rendered lines call
// themselves steps, which is why the elision marker reads `... N more steps`.
const (
	traceMaxSteps = 8
	traceEndSteps = 3
)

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
// there is none for the reader to find. An env bounded by a capture has
// nothing to say of its own. Both report each capture dying with them.
func (g *graph) escapeSeen(r *Region, hop *Hop, channel string, site base.Span, seen map[*Region]bool) {
	if seen[r] {
		return
	}
	seen[r] = true
	if r.kind != kindEnv || !r.bounded {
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
		case r.anchor != nil:
			span = *r.anchor
		}
		escaped := &Hop{prev: hop, span: site, what: "escapes here", inside: nil}
		g.reportAt(span, message, traceLines(escaped, span))
		r.escaped = true
	}
	if r.kind != kindEnv {
		return
	}
	for _, capture := range r.whole {
		for _, c := range capture.reach.sorted() {
			if c.scope != nil && g.encloses(r.scope, c.scope) {
				g.escapeSeen(c, spliceHops(capture.reach[c], hop), channel, site, seen)
			}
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
		out = &Hop{prev: out, span: after[i].span, what: after[i].what, inside: after[i].inside}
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

// Render the steps of a history as a trace, oldest first.
//
// A trace that never leaves the primary line would only restate the
// diagnostic and yields nil.
func traceLines(hop *Hop, primary base.Span) []string {
	steps := unfold(hop)
	interesting := false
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
	frames := make([]frame, 0, len(steps))
	seen := map[string]bool{}
	for _, s := range steps {
		head := fmt.Sprintf("%s: %s", s.span.String(), s.what)
		if seen[head] {
			continue
		}
		seen[head] = true
		frames = append(frames, frame{head, s.span})
	}
	if len(frames) > traceMaxSteps {
		elided := len(frames) - traceMaxSteps + 1
		end := slices.Clone(frames[len(frames)-traceEndSteps:])
		marker := frame{fmt.Sprintf("... %d more steps", elided), base.Span{}}
		frames = append(frames[:traceMaxSteps-traceEndSteps-1], marker)
		frames = append(frames, end...)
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

// The steps of a history, oldest first. A hop that stands for another history
// has that history's steps in its place.
//
//	borrowed here
//	passed to `set` here
//	stored into `a` here       -- inside `set`
//	escapes here
func unfold(hop *Hop) []*Hop {
	var out []*Hop
	for h := hop; h != nil; h = h.prev {
		if h.what != "" {
			out = append(out, h)
			continue
		}
		inner := unfold(h.inside)
		slices.Reverse(inner)
		out = append(out, inner...)
	}
	slices.Reverse(out)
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
