// Lifetime analysis prevents dangling references. A reference must not
// outlive the storage of its referent: stack refs must stay in their block,
// heap refs must stay in the allocator's scope.
//
// The model is a STORAGE DEREF CHAIN. Every value carries a Chain: chain[d] is
// the set of scope taints whose STORAGE the value reaches after d derefs.
// chain[0] is the value's own immediate borrow (for a ref, the slot it points
// at). A scope taint identifies one lexical scope; inner scopes are shorter
// lived. Heap is not special: `let @a = Arena()` in scope S makes allocations
// from @a borrow S, so a heap value carries the arena's scope taint at depth 0.
//
//   - Each scope gets a unique TaintID (its ScopeTaint).
//   - `&x` PREPENDS {scope where x lives} to x's chain. For `mut z = &mut y`
//     then `&z`, the chain is [{scope(z)}, {scope(y)}].
//   - `x.*` DROPS the head (a sticky TAIL taint survives, see dropHeadByShift).
//     The depth-d slot is chain[d].
//   - A read of `x.f` carries the container's chain only if the result type
//     contains a ref/alloc; a scalar read carries {}. A read THROUGH a ref
//     (or out of a slice) also drops the head: the value lives one deref in.
//   - Writing `p.* = rhs` checks rhs against storageScopes(p.*), which is
//     chain(p)[0] (where p points). `w.*.*` consults chain(w)[1], the depth-2
//     slot, so the dangling write is caught at the exact depth.
//   - Moving a value out of a scope (return, block result, capture) escapes
//     if CarriedTaints (the union of all chain levels) contains a taint born
//     in (local to) an exited scope.
//
// Key types:
//
//   - TaintSet: scopes reached at one deref depth.
//   - Chain: per-depth TaintSets; chain[d] is the depth-d storage.
//   - VarTaint: per-variable state (its StorageTaint + its value Chain).
//   - FunEffects: how a function's params flow into return / other params.
package types

import (
	"fmt"
	"slices"

	"github.com/flunderpero/metall/metallc/internal/ast"
	"github.com/flunderpero/metall/metallc/internal/base"
)

// A TaintID labels one source of borrowable STORAGE. A value "carries" a taint
// when it might hold a reference into that storage; the whole analysis is just
// bookkeeping of which taints flow where. Two kinds (both opaque integers):
//
//   - SCOPE taint: one per lexical scope (a block, function body, loop body),
//     standing for storage that lives exactly as long as that scope. `mut a = 1`
//     tags a slot with the enclosing scope's taint and `&a` borrows it. Inner
//     scopes are shorter-lived, so a value carrying an inner scope's taint must
//     not leave that scope, that leaving is the dangling-reference ESCAPE.
//   - PARAM taint: per reference-carrying function parameter, standing for
//     caller-provided storage of UNKNOWN lifetime. It belongs to no scope, so it
//     never escapes inside the body; whether it escapes is decided at call sites.
//     A param gets two: its own backing at depth 0 and a sticky TAIL taint for
//     everything deeper (see analyzeFunParam).
type TaintID int

func (t TaintID) String() string { return fmt.Sprintf("a%d", t) }

// A TaintSet is the storage a value reaches at ONE deref depth (one level of a
// Chain): `&a` reaches {scope(a)}; a value that could point at either of two
// locals reaches {scope(x), scope(y)}.
type TaintSet []TaintID

func (t TaintSet) Merge(other TaintSet) TaintSet {
	for _, id := range other {
		if !slices.Contains(t, id) {
			t = append(t, id)
		}
	}
	return t
}

func (t TaintSet) ContainsAny(other TaintSet) bool {
	for _, id := range t {
		if slices.Contains(other, id) {
			return true
		}
	}
	return false
}

func (t TaintSet) Intersect(other TaintSet) TaintSet {
	var result TaintSet
	for _, id := range t {
		if slices.Contains(other, id) {
			result = append(result, id)
		}
	}
	return result
}

func (t TaintSet) Without(exclude TaintSet) TaintSet {
	var result TaintSet
	for _, id := range t {
		if !slices.Contains(exclude, id) {
			result = append(result, id)
		}
	}
	return result
}

// Chain is a value's storage by deref depth. chain[d] is the set of scopes
// reached after dereferencing the value d times. chain[0] is the immediate
// borrow (for a ref, the slot it points at).
//
//	mut a = 1; &a       --> [{scope(a)}]
//	mut z = &mut y; &z  --> [{scope(z)}, {scope(y)}]
type Chain []TaintSet

// Prepend builds `&x` from x's chain: the new head is the scope x lives in.
//
//	z.chain = [{scope(y)}]; (&z).chain = z.chain.Prepend({scope(z)})
func (c Chain) Prepend(head TaintSet) Chain {
	out := make(Chain, 0, len(c)+1)
	out = append(out, head)
	out = append(out, c...)
	return out
}

// HeadTaintSet returns chain[0], the immediate storage a ref points at. An empty
// chain (a scalar, borrowing nothing) yields {}.
//
//	storageScopes(Deref(p)) = chain(p).HeadTaintSet()
func (c Chain) HeadTaintSet() TaintSet {
	if len(c) == 0 {
		return nil
	}
	return c[0]
}

// Merge unions two chains per depth, padding the shorter with {}. Used to
// accumulate a write into a variable and to join if/match arms.
//
//	[{a}].Merge([{b},{c}]) = [{a,b}, {c}]
func (c Chain) Merge(other Chain) Chain {
	n := max(len(c), len(other))
	out := make(Chain, n)
	for i := range out {
		var level TaintSet
		if i < len(c) {
			level = level.Merge(c[i])
		}
		if i < len(other) {
			level = level.Merge(other[i])
		}
		out[i] = level
	}
	return out
}

// CarriedTaints flattens a chain into the union of every depth's scopes: the
// conservative total reach of the value. Used for escape membership (block
// result, return, capture) and as the rhs side of the write rule.
//
//	[{scope(z)}, {scope(y)}].CarriedTaints() = {scope(z), scope(y)}
func (c Chain) CarriedTaints() TaintSet {
	var out TaintSet
	for _, level := range c {
		out = out.Merge(level)
	}
	return out
}

// Without removes the given taints from every depth of a chain. Used to strip a
// block's local scope taints from the value that leaves the block.
func (c Chain) Without(exclude TaintSet) Chain {
	out := make(Chain, len(c))
	for i, level := range c {
		out[i] = level.Without(exclude)
	}
	return out
}

// ShiftDown deepens a chain by n levels, padding the front with empty sets, so
// what was at depth d sits at depth d+n. The inverse of dropping n heads: it
// places an element's reach back at the depth the element lives at when it is
// accumulated into a container (`copy[i] = src[i]` deposits src's reach one level
// down, at copy's element depth).
func (c Chain) ShiftDown(n int) Chain {
	if n <= 0 {
		return c
	}
	out := make(Chain, n+len(c))
	copy(out[n:], c)
	return out
}

// VarTaint is the abstract state of a single named variable during analysis.
//
//	mut a = 123          --> VarTaint{StorageTaint: scope(a), Chain: []}
//	let b = &a           --> VarTaint{StorageTaint: scope(b), Chain: [{scope(a)}]}
//	let c = &mut b       --> VarTaint{StorageTaint: scope(c), Chain: [{scope(b)},{scope(a)}]}
//	let d = @arena Foo() --> VarTaint{StorageTaint: scope(d), Chain: [{arena}]}
type VarTaint struct {
	DiagNode     ast.NodeID // Node to blame in escape diagnostics.
	StorageTaint TaintID    // Taint of the scope that owns this variable's slot.
	Chain        Chain      // Per-depth storage the variable's value reaches.
}

// ScopeState is the analysis state for one lexical scope: the taint state of the
// variables declared in it plus the scope's own taint. The core escape rule
// reads off LocalTaints: a value leaving the scope (as a block result, return,
// or capture) escapes if it carries a taint in LocalTaints, i.e. a borrow of
// storage that dies when this scope ends.
type ScopeState struct {
	Scope       *ast.Scope
	Vars        map[string]*VarTaint // variable name --> its taint state here
	LocalTaints TaintSet             // taints whose storage dies when this scope ends
	ScopeTaint  TaintID              // this scope's own taint (its storage lifetime)
}

func (s *ScopeState) ID() ast.ScopeID { return s.Scope.ID }

func newScopeState(scope *ast.Scope, scopeTaint TaintID) *ScopeState {
	return &ScopeState{
		Scope:       scope,
		Vars:        map[string]*VarTaint{},
		LocalTaints: TaintSet{scopeTaint},
		ScopeTaint:  scopeTaint,
	}
}

// FunEffects describes how a function's parameters flow into its return value
// and into each other (side effects through &mut params). Each flow carries a
// DEREF SHIFT: shift 0 moves the whole value, shift 1 moves a value read OUT of a
// slice/ref (an element), whose storage is one deref past the param's own backing.
// Applying a shift-d flow at a call site drops the argument's first d storage
// levels, so copying an element out of a stack-backed slice does not drag the
// stack backing along (a tail taint in those levels survives, see dropHeadByShift).
//
//	fun foo(a &Int) &Int { a }
//	  --> ReturnTaints: {0: 0}            (param 0 reaches the return whole)
//
//	fun first(s []&Int) &Int { s[0] }
//	  --> ReturnTaints: {0: 1}            (param 0 reaches the return one deref in)
//
//	fun bar(a &mut Int, b &Int) void { a.* = b.* }
//	  --> SideEffects: {0: {1: 0}}        (param 1 flows into param 0 whole)
type FunEffects struct {
	ReturnTaints   map[int]int         // param idx --> min deref shift into the return value
	SideEffects    map[int]map[int]int // target param --> (source param --> min shift in)
	UnionReassigns map[int]int         // param idx --> min deref shift of a whole-union write through it
	// Storage the function reassigns a whole union into without any param
	// involved. A capture write records the captured variable's REAL storage
	// taint, so a call to the closure (or to a wrapper that calls it) re-tags
	// that exact storage no matter how the value arrived at the call. Body-local
	// taints in here are dead outside their own analysis and never match.
	UnionWrites TaintSet
}

// recordReturnShift keeps the SHALLOWEST shift a param reaches the return at: a
// param returned both whole and as one of its elements escapes its whole backing.
func recordReturnShift(effects *FunEffects, paramIdx, shift int) {
	if cur, ok := effects.ReturnTaints[paramIdx]; !ok || shift < cur {
		effects.ReturnTaints[paramIdx] = shift
	}
}

// recordSideEffectEdge keeps the shallowest shift a source param flows into a
// target param at.
func recordSideEffectEdge(effects *FunEffects, target, src, shift int) {
	m := effects.SideEffects[target]
	if m == nil {
		m = map[int]int{}
		effects.SideEffects[target] = m
	}
	if cur, ok := m[src]; !ok || shift < cur {
		m[src] = shift
	}
}

// analysisStatus is the per-node visitation state for the on-demand walk. Done
// results are cached; InProgress means the node is currently on the call stack,
// so a call that resolves back to it is a recursion cycle (handled pessimistically
// rather than looping forever).
type analysisStatus int

const (
	statusNotVisited analysisStatus = iota
	statusInProgress
	statusDone
)

type LifetimeCheck struct {
	Diagnostics    base.Diagnostics
	Debug          base.Debug
	ast            *ast.AST
	env            *TypeEnv
	scopeGraph     *ast.ScopeGraph
	nextTaintID    TaintID                       // next fresh param taint to hand out
	scopes         map[ast.ScopeID]*ScopeState   // analysis state per lexical scope
	scopeByTaint   map[TaintID]*ast.Scope        // scope taint --> its scope, for nesting checks
	chains         map[ast.NodeID]Chain          // each analyzed node's result: the storage its value reaches
	funEffects     map[ast.NodeID]*FunEffects    // each analyzed function's param-flow summary
	closureResults map[ast.NodeID]Chain          // closure Fun node --> chain its BODY returns
	returnChains   map[ast.NodeID]Chain          // Fun node --> merged chains of its early returns
	tailTaintDepth map[TaintID]int               // param TAIL taints: sticky under drops, and their deref depth
	taintOrigin    map[TaintID]ast.NodeID        // which &x created this taint (for blaming in diagnostics)
	status         map[ast.NodeID]analysisStatus // visitation state per node (cache + cycle guard)
	shapeContracts *shapeContractsCheck
	emittedEscape  map[escapeDiagKey]bool // spans already reported, to dedupe diagnostics

	// Per-instance effects for generic calls. The generic body analyzed with an
	// abstract type parameter loses borrows the parameter carries; re-analyzing
	// each concrete instantiation (its FunWork.Env binds T to e.g. &Int) fixes it.
	funWorkByType       map[TypeID]FunWork     // concrete instance type --> its monomorphization
	instanceEffectCache map[TypeID]*FunEffects // concrete instance type --> its effects
	instanceInProgress  map[TypeID]bool        // instances mid-analysis (cycle guard)
	analyzingFun        []ast.NodeID           // decls whose body is on the current analysis stack
	analyzingInstance   bool                   // true while re-analyzing a generic instance, not the decl

	// Source borrows a write deposited into each storage taint, per function.
	// Keyed by storage taint so a write through any alias of a param reaches it;
	// the inner map keeps each source taint's min deref shift (see FunEffects).
	sideEffectByParamTaint map[TaintID]map[TaintID]int

	// Storage taints that received a whole-union write, per function. A hit on a
	// param taint means the callee may switch the caller's active variant, so
	// the effect summary carries it (see FunEffects.UnionReassigns).
	unionWriteByTaint map[TaintID]bool

	// Taints of the current function's union-reaching reference params. Metall
	// `&mut` is non-exclusive, so two such params may be two routes to one
	// caller storage: a freeze through one and a write through another must be
	// treated as touching the same union even though their taints differ.
	unionParamTaints TaintSet

	// Stack of storages frozen for whole-union writes by enclosing by-reference
	// match arms. Reassigning frozen storage would switch the active variant
	// under a live binding, which checkUnionReassign rejects.
	frozenUnions []frozenUnion
}

// frozenUnion records a union storage frozen by a by-reference match arm, with
// the binding name for the diagnostic.
type frozenUnion struct {
	storage TaintSet
	binding string
}

type escapeDiagKey struct {
	span   base.Span
	detail string
}

func NewLifetimeAnalyzer(a *ast.AST, g *ast.ScopeGraph, env *TypeEnv, funs []FunWork) *LifetimeCheck {
	funWorks := map[ast.NodeID][]FunWork{}
	funWorkByType := map[TypeID]FunWork{}
	for _, fw := range funs {
		funWorks[fw.NodeID] = append(funWorks[fw.NodeID], fw)
		funWorkByType[fw.TypeID] = fw
	}
	lc := &LifetimeCheck{
		Diagnostics:    nil,
		Debug:          base.NilDebug{},
		ast:            a,
		scopeGraph:     g,
		env:            env,
		nextTaintID:    1,
		scopes:         map[ast.ScopeID]*ScopeState{},
		scopeByTaint:   map[TaintID]*ast.Scope{},
		chains:         map[ast.NodeID]Chain{},
		funEffects:     map[ast.NodeID]*FunEffects{},
		closureResults: map[ast.NodeID]Chain{},
		returnChains:   map[ast.NodeID]Chain{},
		tailTaintDepth: map[TaintID]int{},
		taintOrigin:    map[TaintID]ast.NodeID{},
		status:         map[ast.NodeID]analysisStatus{},
		shapeContracts: nil,
		emittedEscape:  map[escapeDiagKey]bool{},

		funWorkByType:          funWorkByType,
		instanceEffectCache:    map[TypeID]*FunEffects{},
		instanceInProgress:     map[TypeID]bool{},
		analyzingFun:           nil,
		analyzingInstance:      false,
		sideEffectByParamTaint: map[TaintID]map[TaintID]int{},
		unionWriteByTaint:      map[TaintID]bool{},
		unionParamTaints:       nil,
		frozenUnions:           nil,
	}
	lc.shapeContracts = &shapeContractsCheck{LifetimeCheck: lc, funWorks: funWorks}
	return lc
}

// VerifyShapeContracts checks that concrete implementations of shape methods
// don't violate the shape's effect contract. Must be called after Check().
func (a *LifetimeCheck) VerifyShapeContracts() {
	a.shapeContracts.verify()
}

// Check is the recursive entry point. It analyzes the subtree at nodeID,
// dispatching on node kind to the analyzeX helper that computes and stores the
// node's Chain (in a.chains). The status guard caches finished nodes and detects
// recursion cycles (see analysisStatus).
func (a *LifetimeCheck) Check(nodeID ast.NodeID) {
	if a.status[nodeID] == statusDone {
		return
	}
	a.status[nodeID] = statusInProgress
	defer func() { a.status[nodeID] = statusDone }()

	if a.Debug.Enabled() {
		a.debug(2, nodeID, "analyze: %s", a.ast.Debug(nodeID, false, 0))
	}
	defer a.Debug.Indent()()
	node := a.ast.Node(nodeID)
	switch kind := node.Kind.(type) {
	case ast.Ref:
		a.analyzeRef(nodeID, kind)
	case ast.Ident:
		a.analyzeIdent(nodeID, kind)
	case ast.Deref:
		a.analyzeDeref(nodeID, kind)
	case ast.FieldAccess:
		a.analyzeFieldAccess(nodeID, kind)
	case ast.AllocatorVar:
		a.analyzeAllocatorVar(nodeID, kind)
	case ast.TypeConstruction:
		a.analyzeTypeConstruction(nodeID, kind)
	case ast.ArrayLiteral:
		a.analyzeArrayLiteral(nodeID, kind)
	case ast.ArrayConstruction:
		a.analyzeArrayConstruction(nodeID, kind)
	case ast.EmptySlice:
		// No children to analyze.
	case ast.Index:
		a.analyzeIndex(nodeID, kind)
	case ast.SubSlice:
		a.analyzeSubSlice(nodeID, kind)
	case ast.Call:
		a.analyzeCall(nodeID, kind)
	case ast.For:
		a.analyzeFor(nodeID, kind)
	case ast.If:
		a.analyzeIf(nodeID, kind)
	case ast.When:
		a.analyzeWhen(nodeID, kind)
	case ast.Match:
		a.analyzeMatch(nodeID, kind)
	case ast.Var:
		a.analyzeVar(nodeID, kind)
	case ast.FunParam:
		a.analyzeFunParam(nodeID, kind)
	case ast.Assign:
		a.analyzeAssign(nodeID, kind)
	case ast.Return:
		a.analyzeReturn(nodeID, kind)
	case ast.Block:
		a.analyzeBlock(nodeID, kind)
	case ast.Fun:
		a.analyzeFun(nodeID, kind)
	default:
		a.ast.Walk(nodeID, a.Check)
	}
}

// analyzeRef: `&<target>` or `&mut <target>`. The result is placeChain(target):
//
//	mut a = 1; &a        --> [{scope(a)}]
//	mut z = &mut y; &z   --> [{scope(z)}, {scope(y)}]  (z.chain = [{scope(y)}])
func (a *LifetimeCheck) analyzeRef(nodeID ast.NodeID, ref ast.Ref) {
	a.ast.Walk(nodeID, a.Check)
	chain := a.refChain(ref.Target, nodeID)
	a.chains[nodeID] = chain
	a.debug(1, nodeID, "analyzeRef: %s", chain)
}

// refChain is the chain carried by `&target`/`&mut target` taken at refNode:
// chain[0] is the slot the new reference points at, chain[1:] is whatever that
// slot's value reaches onward. `&temp` materializes the temporary into a fresh
// slot in refNode's scope.
func (a *LifetimeCheck) refChain(target, refNode ast.NodeID) Chain {
	chain := a.placeChain(target)
	if isTemporaryExpr(a.ast.Node(target).Kind) {
		chain = Chain{TaintSet{a.scopeState(refNode).ScopeTaint}}
	}
	for _, t := range chain.HeadTaintSet() {
		if _, ok := a.taintOrigin[t]; !ok {
			a.taintOrigin[t] = refNode
		}
	}
	return chain
}

// projection classifies `x.f` / `x[i]`: it returns the container, whether the
// container is reached through a ref (so the projection already points into the
// referent), and ok=false for non-projections and for module member accesses
// (which have no lifetime). placeChain and storageScopes share this so the
// ref-vs-value branch is written once.
func (a *LifetimeCheck) projection(nodeID ast.NodeID) (target ast.NodeID, throughRef, ok bool) {
	switch kind := a.ast.Node(nodeID).Kind.(type) {
	case ast.FieldAccess:
		if a.isModuleFieldAccess(nodeID, kind) {
			return 0, false, false
		}
		target = kind.Target
	case ast.Index:
		target = kind.Target
		// A slice value is itself a pointer to its data, so `s[i]` projects into
		// the referent (like indexing through a ref), not into the slice's own
		// storage. An array stores its elements inline, so `a[i]` stays in the
		// array's storage and is not through-ref.
		if _, isSlice := a.env.TypeOfNode(target).Kind.(SliceType); isSlice {
			return target, true, true
		}
	default:
		return 0, false, false
	}
	_, throughRef = a.env.TypeOfNode(target).Kind.(RefType)
	return target, throughRef, true
}

// placeChain returns the chain that `&place` carries: chain[0] is the slot the
// new ref points at, chain[1:] is whatever that slot's value reaches onward.
//
//	x          (var)      --> x.chain.Prepend({scope(x)})
//	x.f / x[i] (x value)  --> root.chain.Prepend({storageScope(root)})
//	x.f / x[i] (x a ref)  --> x.chain (the ref already points into the referent)
//	x.*                   --> x.chain (aliases x: same referent, same reach)
func (a *LifetimeCheck) placeChain(nodeID ast.NodeID) Chain {
	if target, throughRef, ok := a.projection(nodeID); ok {
		// `&p.f` through a ref points at storage in the referent, same depth-0
		// as p points at, and reaches whatever the referent reaches: p.chain.
		if throughRef {
			return a.flow(target)
		}
		return a.placeChain(target)
	}
	switch kind := a.ast.Node(nodeID).Kind.(type) {
	case ast.Ident:
		vt := a.lookupVar(nodeID, kind.Name)
		if vt == nil {
			return nil
		}
		return vt.Chain.Prepend(TaintSet{vt.StorageTaint})
	case ast.Deref:
		// `&x.*` aliases x: it points at x's referent (chain[0]) and reaches
		// onward exactly what x reaches.
		return a.flow(kind.Expr)
	default:
		return nil
	}
}

// storageScopes returns the TaintSet of the slot a write to `place` targets.
//
//	x          (var)      --> {scope(x)}
//	x.f / x[i] (x value)  --> storageScopes(container) (same slot as container)
//	x.f / x[i] (x a ref)  --> chain(ref)[0] (the slot the ref points at)
//	x.*  (Deref(p))       --> chain(p)[0]. So w.*.* = Deref(Deref(w)) targets
//	                          chain(Deref(w))[0] = chain(w)[1], the depth-2 slot.
func (a *LifetimeCheck) storageScopes(nodeID ast.NodeID) TaintSet {
	if target, throughRef, ok := a.projection(nodeID); ok {
		if throughRef {
			return a.flow(target).HeadTaintSet()
		}
		return a.storageScopes(target)
	}
	switch kind := a.ast.Node(nodeID).Kind.(type) {
	case ast.Ident:
		vt := a.lookupVar(nodeID, kind.Name)
		if vt == nil {
			return nil
		}
		return TaintSet{vt.StorageTaint}
	case ast.Deref:
		return a.flow(kind.Expr).HeadTaintSet()
	case ast.ArrayConstruction:
		// A `[N of v]`/`[N uninit T]` temporary is a fresh stack array owned by
		// this scope, so a slice into it cannot outlive the scope.
		return TaintSet{a.scopeState(nodeID).ScopeTaint}
	case ast.ArrayLiteral:
		// A const literal is promoted to a global, so a slice into it is unscoped.
		// A non-const (runtime-valued) literal is a fresh stack array like the
		// `[N of v]` case above, so a slice into it cannot outlive the scope.
		if a.env.IsConstArray(nodeID) {
			return nil
		}
		return TaintSet{a.scopeState(nodeID).ScopeTaint}
	default:
		return nil
	}
}

// projectionSource follows a VALUE expression to the root it is a projection of,
// counting how many derefs separate them: a slice index, a deref, or a field read
// THROUGH a ref each peel one referent (+1); an array index or a value-struct
// field stay inline (+0). The depth is the deref SHIFT of the read: `s[i]` reads
// one level past `s`, so the element it yields reaches what the elements point at,
// not `s`'s own backing. A `&place`, a call, or a construction is not a projection
// (depth 0): a reference reaches the place's storage, and a call/build makes a
// fresh value whose shift is decided elsewhere.
func (a *LifetimeCheck) projectionSource(nodeID ast.NodeID) (ast.NodeID, int) {
	switch kind := a.ast.Node(nodeID).Kind.(type) {
	case ast.Index:
		root, depth := a.projectionSource(kind.Target)
		if _, isSlice := a.env.TypeOfNode(kind.Target).Kind.(SliceType); isSlice {
			return root, depth + 1
		}
		return root, depth
	case ast.Deref:
		root, depth := a.projectionSource(kind.Expr)
		return root, depth + 1
	case ast.FieldAccess:
		root, depth := a.projectionSource(kind.Target)
		if _, throughRef := a.env.TypeOfNode(kind.Target).Kind.(RefType); throughRef {
			return root, depth + 1
		}
		return root, depth
	case ast.SubSlice:
		// A subslice points at the same data as its target (+0), so peel through
		// it for a slice target. A value-array subslice borrows the array's own
		// storage and is not a projection past it.
		if _, isSlice := a.env.TypeOfNode(kind.Target).Kind.(SliceType); isSlice {
			return a.projectionSource(kind.Target)
		}
		return nodeID, 0
	default:
		return nodeID, 0
	}
}

// dropHeadByShift consumes a chain at deref depth `shift`: it drops the first
// `shift` levels but keeps any TAIL taints found there, merged into the new head.
// A tail taint stands for caller storage at every depth from its own on, so it
// survives the drop (without this, dropping a slice param's backing to model an
// element copy would lose the borrow entirely and miss real escapes). Any other
// taint in the dropped prefix is storage of an exactly-known depth, which the
// projected value no longer reaches, so it is correctly dropped. This is both
// how a read consumes a container (`it.data` sheds the receiver's own slot) and
// how a function effect's shift is applied to a concrete argument.
func (a *LifetimeCheck) dropHeadByShift(chain Chain, shift int) Chain {
	if shift <= 0 {
		return chain
	}
	cut := min(shift, len(chain))
	var retained TaintSet
	for _, level := range chain[:cut] {
		for _, t := range level {
			if _, tail := a.tailTaintDepth[t]; tail {
				retained = retained.Merge(TaintSet{t})
			}
		}
	}
	tail := slices.Clone(chain[cut:])
	if len(retained) == 0 {
		return tail
	}
	if len(tail) == 0 {
		return Chain{retained}
	}
	tail[0] = tail[0].Merge(retained)
	return tail
}

// analyzeIdent: reading a variable yields its value chain.
func (a *LifetimeCheck) analyzeIdent(nodeID ast.NodeID, ident ast.Ident) {
	a.ast.Walk(nodeID, a.Check)
	vt := a.lookupVar(nodeID, ident.Name)
	if vt == nil {
		return
	}
	a.chains[nodeID] = vt.Chain
	a.debug(1, nodeID, "analyzeIdent: %s %s", ident.Name, vt.Chain)
}

// analyzeDeref: `x.*` drops x's head so chain[d] becomes x's depth-(d+1)
// storage, gated by the result type so a scalar deref carries nothing:
//
//	sum + r.*   (r &Int)         --> [] : reading the Int does not poison sum
//	w.* (w &mut &Int)            --> w.chain dropped by one : still a ref chain
func (a *LifetimeCheck) analyzeDeref(nodeID ast.NodeID, deref ast.Deref) {
	a.ast.Walk(nodeID, a.Check)
	if !a.nodeCanEscape(nodeID) {
		a.chains[nodeID] = nil
		a.debug(1, nodeID, "analyzeDeref: [] (gated)")
		return
	}
	chain := a.dropHeadByShift(a.flow(deref.Expr), 1)
	a.chains[nodeID] = chain
	a.debug(1, nodeID, "analyzeDeref: %s", chain)
}

// nodeCanEscape reports whether the value at nodeID has a type that can carry a
// borrow out of scope (a ref/allocator, slice, ffi pointer, or closure), so a
// scalar read (`sum + x.f`, `r.*` of an Int) carries nothing.
//
//	struct Holder { f fun() &Int }; let fn = h.f
//	  --> h.f carries Holder's chain, which holds the captured borrow.
func (a *LifetimeCheck) nodeCanEscape(nodeID ast.NodeID) bool {
	resultType := a.env.TypeOfNode(nodeID)
	if resultType == nil {
		return false
	}
	return a.typeContains(resultType.ID, borrowAny)
}

// typeContainsTypeParam reports whether typeID is, or transitively contains, a
// type parameter (an abstract `T`). It gates the "meaningless noescape" check:
// `noescape T` or `noescape ?T` is left alone because it MIGHT carry a reference
// once T is bound (T = &Int), even though some instantiations (T = Int) make it
// carry nothing. Only fully concrete types are judged.
func (a *LifetimeCheck) typeContainsTypeParam(typeID TypeID) bool {
	if typeID == InvalidTypeID {
		return false
	}
	switch kind := a.env.Type(typeID).Kind.(type) {
	case TypeParamType:
		return true
	case RefType:
		return a.typeContainsTypeParam(kind.Type)
	case StructType:
		return slices.ContainsFunc(kind.TypeArgs, a.typeContainsTypeParam) ||
			slices.ContainsFunc(kind.Fields, func(f StructField) bool {
				return a.typeContainsTypeParam(f.Type)
			})
	case UnionType:
		return slices.ContainsFunc(kind.TypeArgs, a.typeContainsTypeParam) ||
			slices.ContainsFunc(kind.Variants, a.typeContainsTypeParam)
	case ArrayType:
		return a.typeContainsTypeParam(kind.Elem)
	case SliceType:
		return a.typeContainsTypeParam(kind.Elem)
	case FunType:
		return slices.ContainsFunc(kind.Params, a.typeContainsTypeParam) ||
			a.typeContainsTypeParam(kind.Return)
	}
	return false
}

// analyzeFieldAccess: `x.f`. Type-gated like deref: a scalar field read carries
// nothing, a ref/alloc-typed field read carries the container's taints. Module
// member accesses have no lifetime.
func (a *LifetimeCheck) analyzeFieldAccess(nodeID ast.NodeID, fa ast.FieldAccess) {
	a.ast.Walk(nodeID, a.Check)
	if a.isModuleFieldAccess(nodeID, fa) {
		return
	}
	chain := a.gatedRead(nodeID, fa.Target)
	a.chains[nodeID] = chain
	a.debug(1, nodeID, "analyzeFieldAccess: .%s %s", fa.Field.Name, chain)
}

// gatedRead implements the TYPE-GATED read for `x.f`, `x[i]`. If the result
// type can escape (ref/alloc/slice/ffi ptr), the read yields the container's
// chain; a scalar read yields []. This keeps scalar reads (`sum + x.f`) from
// poisoning accumulators while still tracking borrowed storage that leaves
// through a slice or ref field.
//
// A read THROUGH a ref (or out of a slice) yields a value one deref past the
// container, so it drops the container's own backing: `it.data` for a `&mut It`
// receiver borrows what `data` points at, not the receiver's slot (a param tail
// taint survives the drop, see dropHeadByShift). A value-container read stays at
// the same depth: `localIt.data` reaches exactly what `localIt` reaches.
func (a *LifetimeCheck) gatedRead(resultNodeID, containerNodeID ast.NodeID) Chain {
	if !a.nodeCanEscape(resultNodeID) {
		return nil
	}
	chain := a.flow(containerNodeID)
	if _, throughRef, ok := a.projection(resultNodeID); ok && throughRef {
		chain = a.dropHeadByShift(chain, 1)
	}
	return chain
}

// isModuleFieldAccess returns true if the FieldAccess targets a module.
// Uses scope lookup rather than TypeOfNode because module ident nodes
// may not have a cached type (e.g. inside struct field types resolved
// in a child environment).
func (a *LifetimeCheck) isModuleFieldAccess(_ ast.NodeID, fa ast.FieldAccess) bool {
	switch target := a.ast.Node(fa.Target).Kind.(type) {
	case ast.Ident:
		if binding, ok := a.env.Lookup(fa.Target, target.Name, -1); ok {
			if _, isMod := a.env.Type(binding.TypeID).Kind.(ModuleType); isMod {
				return true
			}
		}
		return false
	case ast.FieldAccess:
		return a.isModuleFieldAccess(fa.Target, target)
	default:
		return false
	}
}

func (a *LifetimeCheck) analyzeAllocatorVar(nodeID ast.NodeID, alloc ast.AllocatorVar) {
	a.ast.Walk(nodeID, a.Check)
	ss := a.scopeState(nodeID)
	// A freshly constructed arena (`let @a = Arena()`) is owned by this scope.
	// An aliased allocator (`let @b = h.@a`) borrows storage that lives
	// elsewhere, so it inherits the source's chain.
	ss.Vars[alloc.Name.Name] = &VarTaint{nodeID, ss.ScopeTaint, a.flow(alloc.Expr)}
}

// isArenaConstruction reports whether the expression freshly constructs an
// allocator (e.g. `Arena()`) rather than aliasing an existing one.
func (a *LifetimeCheck) isArenaConstruction(nodeID ast.NodeID) bool {
	if _, ok := a.ast.Node(nodeID).Kind.(ast.TypeConstruction); !ok {
		return false
	}
	typ := a.env.TypeOfNode(nodeID)
	if typ == nil {
		return false
	}
	_, ok := typ.Kind.(AllocatorType)
	return ok
}

// analyzeTypeConstruction: `Foo(a, b)` unions all argument chains per depth.
func (a *LifetimeCheck) analyzeTypeConstruction(nodeID ast.NodeID, lit ast.TypeConstruction) {
	a.ast.Walk(nodeID, a.Check)
	// A fresh arena lives in the scope where it is constructed.
	if a.isArenaConstruction(nodeID) {
		ss := a.scopeState(nodeID)
		a.chains[nodeID] = Chain{TaintSet{ss.ScopeTaint}}
		a.debug(1, nodeID, "analyzeTypeConstruction (arena): %s", a.chains[nodeID])
		return
	}
	// A named construction's arguments are reordered into field order.
	args := lit.Args
	if order, ok := a.env.ArgOrder(nodeID); ok {
		args = order
	}
	merged := a.mergeFlows(args)
	// Check noescape for struct fields that are function types.
	resultType := a.env.TypeOfNode(nodeID)
	if resultType != nil {
		if st, ok := resultType.Kind.(StructType); ok {
			for i, argNodeID := range args {
				if i < len(st.Fields) {
					a.checkNoescapeValueAssignment(argNodeID, st.Fields[i].Type)
				}
			}
		}
	}
	a.chains[nodeID] = merged
	a.debug(1, nodeID, "analyzeTypeConstruction: %s", merged)
}

func (a *LifetimeCheck) isArenaAllocCall(nodeID ast.NodeID) bool {
	call, ok := a.ast.Node(nodeID).Kind.(ast.Call)
	if !ok {
		return false
	}
	fa, ok := a.ast.Node(call.Callee).Kind.(ast.FieldAccess)
	if !ok {
		return false
	}
	targetType := a.env.TypeOfNode(fa.Target)
	_, ok = targetType.Kind.(AllocatorType)
	return ok
}

// analyzeArenaAllocCall: `@a.new<T>(v)` / `@a.slice(...)` borrows @a's storage
// plus the storage of any arg that itself carries refs/allocs. Scalar args
// (e.g. a size) do not contribute.
func (a *LifetimeCheck) analyzeArenaAllocCall(nodeID ast.NodeID, call ast.Call) {
	fa := base.Cast[ast.FieldAccess](a.ast.Node(call.Callee).Kind)
	if fa.Field.Name == "closure" {
		a.analyzeArenaClosure(nodeID, call, fa)
		return
	}
	// The allocation lives IN the arena, so it borrows the arena's storage at depth
	// 0, and its contents (copies of the ref/alloc-carrying args) sit one deref in.
	// Keeping that depth lets an element read out of the result drop the arena
	// backing. A scalar arg (e.g. a size) contributes nothing.
	var contents Chain
	for _, argNodeID := range call.Args {
		argTypeID := a.env.TypeOfNode(argNodeID).ID
		if a.typeContains(argTypeID, borrowAny|borrowShape) {
			contents = contents.Merge(a.flow(argNodeID))
		}
	}
	result := a.flow(fa.Target).Merge(contents.ShiftDown(1))
	a.chains[nodeID] = result
	a.debug(1, nodeID, "analyzeArenaAllocCall: %s", result)
}

// analyzeArenaClosure: `@a.closure(fun[...]...)` boxes the closure's capture
// context into @a, so its storage is the arena, not the enclosing frame. The
// value carries {arena} plus any borrowed referents its captures hold, so a
// by-value capture (including a captured reference into @a) returns freely while
// a `fun[&local]` stays bound to that local: boxing cannot extend a borrow.
func (a *LifetimeCheck) analyzeArenaClosure(nodeID ast.NodeID, call ast.Call, fa ast.FieldAccess) {
	// A closure literal parses as Block{ Fun, Ident }; the Fun holds the captures.
	block := base.Cast[ast.Block](a.ast.Node(call.Args[0]).Kind)
	funNodeID := block.Exprs[0]
	fun := base.Cast[ast.Fun](a.ast.Node(funNodeID).Kind)
	a.chains[nodeID] = a.closureCaptureChain(funNodeID, fun, a.flow(fa.Target).HeadTaintSet())
	a.debug(1, nodeID, "analyzeArenaClosure: %s", a.chains[nodeID])
}

func (a *LifetimeCheck) analyzeArrayLiteral(nodeID ast.NodeID, lit ast.ArrayLiteral) {
	a.ast.Walk(nodeID, a.Check)
	merged := a.mergeFlows(lit.Elems)
	a.chains[nodeID] = merged
	a.debug(1, nodeID, "analyzeArrayLiteral: %s", merged)
}

// analyzeArrayConstruction: `[N of v]` carries v's chain (every element is a
// copy of v); `[N uninit T]` has no value and so no chain. The fresh array's
// own stack storage is scoped where it is built (see storageScopes), so only a
// slice into it is scope-bound; the array used by value is freely copyable.
func (a *LifetimeCheck) analyzeArrayConstruction(nodeID ast.NodeID, ac ast.ArrayConstruction) {
	a.ast.Walk(nodeID, a.Check)
	if ac.Fill != nil {
		a.chains[nodeID] = a.mergeFlows([]ast.NodeID{*ac.Fill})
	}
	a.debug(1, nodeID, "analyzeArrayConstruction: %s", a.chains[nodeID])
}

// analyzeIndex: `arr[i]` reads an element. Type-gated like a field read.
func (a *LifetimeCheck) analyzeIndex(nodeID ast.NodeID, index ast.Index) {
	a.ast.Walk(nodeID, a.Check)
	chain := a.gatedRead(nodeID, index.Target)
	a.chains[nodeID] = chain
	a.debug(1, nodeID, "analyzeIndex: %s", chain)
}

func (a *LifetimeCheck) isReferenceType(typeID TypeID) bool {
	if typeID == InvalidTypeID {
		return false
	}
	typ := a.env.Type(typeID)
	switch typ.Kind.(type) {
	case RefType, SliceType:
		return true
	}
	return false
}

// analyzeSubSlice: `arr[lo..hi]` produces a fat pointer into the target's
// storage. Subslicing a slice/ref does NOT add the local storage scope (the
// result points at the same data); subslicing a value array does.
func (a *LifetimeCheck) analyzeSubSlice(nodeID ast.NodeID, sub ast.SubSlice) {
	a.ast.Walk(nodeID, a.Check)
	chain := a.flow(sub.Target)

	// Only a value array contributes its own storage scope at depth 0.
	//   let s = arr[1..3]   (arr a value array) --> [{scope(arr)}] ++ arr.chain
	//   slice[1..3]         (slice a ref)        --> what slice borrowed
	if !a.isReferenceType(a.env.TypeOfNode(sub.Target).ID) {
		chain = chain.Prepend(a.storageScopes(sub.Target))
	}
	for _, t := range chain.CarriedTaints() {
		if _, ok := a.taintOrigin[t]; !ok {
			a.taintOrigin[t] = nodeID
		}
	}
	a.chains[nodeID] = chain
	if a.Debug.Enabled() {
		a.debug(1, nodeID, "analyzeSubSlice: %s target=%s", chain, a.ast.Debug(sub.Target, false, 0))
	}
}

// instanceEffects returns the effects of a generic call's CONCRETE instantiation.
// The generic body analyzed with an abstract type parameter drops borrows the
// parameter carries (e.g. `Option.or_err` returns its T, but for abstract T
// typeContains(T, ...) is false so the borrow is lost). Re-analyzing the
// instance with its concrete env (which binds T to e.g. &Int) restores them.
// Returns nil for a non-generic call (use the generic path) or on a cycle.
//
//	or_err<&Int>(opt, err)  --> analyzed with T = &Int, so ReturnTaints = [0]
func (a *LifetimeCheck) instanceEffects(typeID TypeID) *FunEffects {
	if _, isInstance := a.env.GenericOrigin(typeID); !isInstance {
		return nil
	}
	if eff, cached := a.instanceEffectCache[typeID]; cached {
		return eff
	}
	fw, ok := a.funWorkByType[typeID]
	if !ok {
		return nil
	}
	fun, isFun := a.ast.Node(fw.NodeID).Kind.(ast.Fun)
	if !isFun || fun.Builtin || fun.Extern {
		return nil
	}
	if a.instanceInProgress[typeID] {
		return nil // cycle: the caller falls back to pessimistic effects
	}
	a.instanceInProgress[typeID] = true
	prevEnv := a.env
	prevInstance := a.analyzingInstance
	a.env = fw.Env
	a.analyzingInstance = true
	a.resetAnalysisStatus(fw.NodeID)
	a.analyzeFun(fw.NodeID, fun)
	a.analyzingInstance = prevInstance
	a.env = prevEnv
	delete(a.instanceInProgress, typeID)

	eff := a.funEffects[fw.NodeID]
	a.instanceEffectCache[typeID] = eff
	return eff
}

// analyzeCall applies the callee's FunEffects to map argument taints into the
// call result and into side-effected arguments.
//
// If the function hasn't been analyzed yet, we analyze it on demand.
// If we detect a cycle (mutual recursion), we apply pessimistic effects.
func (a *LifetimeCheck) analyzeCall(nodeID ast.NodeID, call ast.Call) { //nolint:funlen
	a.ast.Walk(nodeID, a.Check)
	// A method receiver passed by value to a `&`/`&mut` parameter is implicitly
	// borrowed: analyze it as `&receiver` so the call's effects see the borrow at
	// the right depth (a returned `&self.field` stays bounded by the receiver's
	// scope, and a write through `&mut self` accumulates into the receiver).
	if receiver, ok := a.env.MethodCallReceiver(nodeID); ok {
		if _, autoRef := a.env.MethodReceiverAutoRef(nodeID); autoRef {
			a.chains[receiver] = a.refChain(receiver, receiver)
		}
	}
	if a.isArenaAllocCall(nodeID) {
		a.analyzeArenaAllocCall(nodeID, call)
		return
	}
	calleeType := a.env.TypeOfNode(call.Callee)
	if _, ok := calleeType.Kind.(FunType); !ok {
		return
	}
	if ref, ok := a.env.NamedFunRef(call.Callee); ok {
		if effects := BuiltinFunEffects(BuiltinName(ref)); effects != nil {
			a.applyBuiltinEffects(nodeID, *effects)
			return
		}
	}

	effectsTypeID := calleeType.ID
	if origin, ok := a.env.GenericOrigin(effectsTypeID); ok {
		effectsTypeID = origin
	}
	declID, _ := a.env.FunDeclNode(call.Callee)
	// A named binding resolves the exact declaration (handles shape method
	// calls like S.do and let-bound closures).
	if declID == 0 {
		if ref, ok := a.env.NamedFunRef(call.Callee); ok {
			if binding, ok := a.env.Lookup(call.Callee, ref, -1); ok {
				declID = binding.Decl
			}
		}
	}
	if declID == 0 {
		declID = a.closureDeclOf(call.Callee)
	}
	// The fun-type cache is structural (one NodeID per signature, first minter
	// wins), so a declID recovered from it may name an UNRELATED same-signature
	// fun. Its summary is then unusable as proof that no union is reassigned.
	structuralDecl := false
	if declID == 0 {
		declID = a.env.DeclNode(effectsTypeID)
		structuralDecl = declID != 0
	}
	// A call resolving to a decl whose body is on the analysis stack is recursion
	// (direct or mutual): its effects aren't computed yet, so fall back to
	// pessimistic effects rather than recursing forever.
	recursive := slices.Contains(a.analyzingFun, declID)
	// For a generic call, use the CONCRETE instantiation's effects: the generic
	// body analyzed with an abstract type parameter drops borrows the parameter
	// carries. Falls back to the generic path for non-generic calls.
	effects := a.instanceEffects(calleeType.ID)
	ok := effects != nil
	trustedInstance := ok
	if !ok {
		effects, ok = a.funEffects[declID]
	}
	if !ok && declID != 0 {
		// Shape method declarations (FunDecl) have no body to analyze.
		// Use the shape's expected effects contract instead.
		if funDecl, isFunDecl := a.ast.Node(declID).Kind.(ast.FunDecl); isFunDecl {
			effects = a.shapeContracts.expectedEffects(declID, funDecl, base.Cast[FunType](calleeType.Kind))
			ok = true
		} else if recursive {
			a.debug(1, nodeID, "analyzeCall: cycle detected, pessimistic fallback")
			a.applyPessimisticEffects(nodeID, call)
			return
		} else {
			a.Check(declID)
			effects, ok = a.funEffects[declID]
		}
	}
	if !ok {
		a.applyPessimisticEffects(nodeID, call)
		return
	}

	args := a.env.CallArgNodes(nodeID)

	// Check noescape compatibility for function-typed arguments.
	calleeFun := base.Cast[FunType](calleeType.Kind)
	for i, argNodeID := range args {
		if i < len(calleeFun.Params) {
			a.checkNoescapeValueAssignment(argNodeID, calleeFun.Params[i])
		}
	}

	// Map param chains into the return value, dropping each param's backing by
	// the shift the callee consumed it at. An argument that is itself a
	// projection (`f(s[0])`) already carries the element's chain, so no extra
	// depth is added here.
	var result Chain
	for paramIdx, shift := range effects.ReturnTaints {
		result = result.Merge(a.dropHeadByShift(a.flow(args[paramIdx]), shift))
	}
	// Apply side effects: write each source arg through its target arg.
	//   fun foo(a &mut Foo, b &Int) { a.one = b }
	//   --> foo(&mut y, &z) checks &z against y's storage and merges it in.
	for targetIdx, srcShifts := range effects.SideEffects {
		for srcIdx, shift := range srcShifts {
			a.writeThroughArg(nodeID, args[targetIdx], a.flow(args[srcIdx]), shift)
		}
	}
	// A callee that reassigns a whole union through a param re-tags whatever
	// storage the argument reaches past the recorded shift, just like a direct
	// write here. Its UnionWrites (capture re-tags) hit their storage with no
	// argument involved at all.
	for paramIdx, shift := range effects.UnionReassigns {
		a.checkUnionReassign(nodeID, a.dropHeadByShift(a.flow(args[paramIdx]), shift).CarriedTaints())
	}
	a.checkUnionReassign(nodeID, effects.UnionWrites)
	// A structurally-recovered summary may describe the wrong fun, so it cannot
	// prove the absence of a reassignment: fall back to assuming one.
	if structuralDecl && !trustedInstance {
		a.pessimisticUnionReassigns(nodeID, call, args)
	}
	// If the callee returns noescape, the result must not escape the scope where
	// the call was made: tag it with that scope's taint (a LocalTaint), so it is
	// caught the moment it reaches a longer-lived place (an outer binding, a
	// store, a return). Flowing DOWN into child scopes or callees is fine. Only
	// meaningful when the return can carry a reference; on a value return
	// (`noescape Int`) nothing is reachable to dangle.
	if calleeFun.NoescapeReturn && a.typeContains(calleeFun.Return, borrowAny) {
		result = result.Merge(Chain{TaintSet{a.noescapeTaint(nodeID)}})
	}
	// Carry whatever the callee contributes through its OWN chain (not via any
	// argument): the captures a closure returns, or a fun-typed param's
	// caller-taint. See closureCallContribution for the precise-vs-fallback split.
	//   fun bar() &Int { mut local = 99  let g = fun[&local]() &Int { local }  g() }
	// g()'s result carries g's returned capture of `local`, so the dangle is caught.
	result = result.Merge(a.closureCallContribution(nodeID, call.Callee, declID, calleeFun.Return))
	a.chains[nodeID] = result
	a.debug(1, nodeID, "analyzeCall: %s", result)
}

// closureDeclOf resolves a direct call of a let-bound closure to its Fun node.
// `let f = fun[...](...) ...` parses as a Var whose expression is a block
// declaring the fun and yielding its name, and analyzeVar rebinds the name to
// that Var, so the Fun sits at the block's first expression. Anything else
// (a reassigned fun variable, an alias, a param) returns 0 and stays on the
// conservative path.
func (a *LifetimeCheck) closureDeclOf(calleeID ast.NodeID) ast.NodeID {
	ident, ok := a.ast.Node(calleeID).Kind.(ast.Ident)
	if !ok {
		return 0
	}
	vt := a.lookupVar(calleeID, ident.Name)
	if vt == nil {
		return 0
	}
	if _, isFun := a.ast.Node(vt.DiagNode).Kind.(ast.Fun); isFun {
		return vt.DiagNode
	}
	varNode, ok := a.ast.Node(vt.DiagNode).Kind.(ast.Var)
	if !ok {
		return 0
	}
	block, ok := a.ast.Node(varNode.Expr).Kind.(ast.Block)
	if !ok || len(block.Exprs) == 0 {
		return 0
	}
	if _, isFun := a.ast.Node(block.Exprs[0]).Kind.(ast.Fun); isFun {
		return block.Exprs[0]
	}
	return 0
}

// closureCallContribution returns what a call carries through its CALLEE chain,
// separate from any argument. Two cases:
//
//   - The callee resolves to a known closure Fun node (declID has a
//     closureResults entry): carry the PRECISE chain its body returns, so an
//     unreturned capture is not falsely flagged.
//     fun bar(p &Int) &Int { mut local = 99  let g = fun[&local, p]() &Int { p }  g() }
//     g returns p, not local, so g() carries only p's reach: no escape.
//   - The callee is hidden behind a projection (`h.f`, `arr[i]`) or is a
//     fun-typed param, so declID is not a known closure: conservatively carry
//     flow(callee) when the return type can escape. For a projection that is the
//     container's reach (which holds the captures, since nodeCanEscape lets a
//     closure read carry them); for a fun-typed param it is the caller-taint that
//     makes higher-order functions propagate.
//
// The fallback is skipped for METHOD calls: there the receiver is an explicit
// argument already routed through effects.ReturnTaints, and the method-binding
// callee (`r.read`) is a FieldAccess that nodeCanEscape now lets carry the
// receiver's chain, so merging flow(callee) would double-count the receiver and
// wrongly drag its taint into the result.
//
//	let read = try r.read(buf[0..n])   -- r.read is a method binding, not a closure read.
func (a *LifetimeCheck) closureCallContribution(callID, callee, declID ast.NodeID, calleeReturn TypeID) Chain {
	if chain, ok := a.closureResults[declID]; ok {
		return chain
	}
	if _, isMethod := a.env.MethodCallReceiver(callID); isMethod {
		return nil
	}
	if a.typeContains(calleeReturn, borrowAny) {
		return a.flow(callee)
	}
	return nil
}

// noescapeTaint mints the taint that confines a noescape call result to the
// scope the call was made in. It acts as that scope's own taint (local to it, so
// leaving is an escape) but is sticky under drops, so a projection out of the
// noescape value (`a(&h).value`) stays confined. A fresh taint per call keeps
// the stickiness from bleeding into the scope's ordinary taint.
func (a *LifetimeCheck) noescapeTaint(nodeID ast.NodeID) TaintID {
	ss := a.scopeState(nodeID)
	t := a.newTaintID()
	a.scopeByTaint[t] = ss.Scope
	a.tailTaintDepth[t] = 0
	ss.LocalTaints = ss.LocalTaints.Merge(TaintSet{t})
	return t
}

// applyBuiltinEffects applies pre-defined lifetime effects for a builtin function call.
func (a *LifetimeCheck) applyBuiltinEffects(nodeID ast.NodeID, effects FunEffects) {
	args := a.env.CallArgNodes(nodeID)
	var result Chain
	for paramIdx, shift := range effects.ReturnTaints {
		result = result.Merge(a.dropHeadByShift(a.flow(args[paramIdx]), shift))
	}
	a.chains[nodeID] = result
}

// applyPessimisticEffects: assume every arg flows into the return value and
// into every &mut arg. Used when we can't determine the actual effects. The
// same assumption covers unions: a callee handed anything that reaches a
// union (a `&mut` arg by type, or the callee value itself by chain, e.g. a
// closure that captured the union) is assumed to reassign it whole. This
// over-rejects recursive forwards of a matched union, which is the accepted
// direction: a summary we don't have must never hide a re-tag.
func (a *LifetimeCheck) applyPessimisticEffects(nodeID ast.NodeID, call ast.Call) {
	args := a.env.CallArgNodes(nodeID)
	allArgs := a.mergeFlows(args)
	funType := base.Cast[FunType](a.env.TypeOfNode(call.Callee).Kind)
	if a.typeContains(funType.Return, borrowRefOrAllocator|borrowShape|borrowClosure) {
		result := allArgs
		if funType.NoescapeReturn && a.typeContains(funType.Return, borrowAny) {
			result = result.Merge(Chain{TaintSet{a.noescapeTaint(nodeID)}})
		}
		// Carry closure captures / fun-typed-param caller-taints through the
		// call (see closureCallContribution). Empty for ordinary named/method calls.
		declID, _ := a.env.FunDeclNode(call.Callee)
		result = result.Merge(a.closureCallContribution(nodeID, call.Callee, declID, funType.Return))
		a.chains[nodeID] = result
	}
	for _, arg := range args {
		if ref, ok := a.env.TypeOfNode(arg).Kind.(RefType); ok && ref.Mut {
			a.writeThroughArg(nodeID, arg, allArgs, 0)
		}
	}
	a.pessimisticUnionReassigns(nodeID, call, args)
}

// pessimisticUnionReassigns assumes a callee without a trustworthy summary
// reassigns every union it can reach: through any argument whose type reaches
// a union, through a closure argument's captures, and through the callee
// value's own captures.
func (a *LifetimeCheck) pessimisticUnionReassigns(nodeID ast.NodeID, call ast.Call, args []ast.NodeID) {
	for _, arg := range args {
		argType := a.env.TypeOfNode(arg)
		if argType == nil {
			continue
		}
		_, isFun := argType.Kind.(FunType)
		if isFun || a.typeReachesUnion(argType.ID) {
			a.checkUnionReassign(nodeID, a.flow(arg).CarriedTaints())
		}
	}
	a.checkUnionReassign(nodeID, a.flow(call.Callee).CarriedTaints())
}

// writeThroughArg applies the WRITE RULE for a function side effect: the source
// chain is written through a pointer argument (a `&mut` arg). The storage
// written into is what the arg points at (chain(arg)[0]); the accumulation
// goes into the variable the arg references.
//
//	fun foo(a &mut Foo, b &Int) { a.one = b }
//	foo(&mut y, &z)   --> &z checked against scope(y), then merged into y
//
// `shift` is the deref depth the callee consumed the source at (see FunEffects):
// an element copied out of a slice (shift 1) writes only what the elements point
// at, not the source slice's own backing, so the raw argument chain is dropped
// by that much first.
func (a *LifetimeCheck) writeThroughArg(nodeID, arg ast.NodeID, src Chain, shift int) {
	src = a.dropHeadByShift(src, shift)
	// Applying a callee's side effect is itself a write through the arg's storage,
	// so a caller that forwards a &mut param inherits the effect.
	a.checkWrite(nodeID, src, a.flow(arg).HeadTaintSet(), shift, "via mutation of outer variable")
	// Peel a leading `&`/`&mut` to find the referenced variable to accumulate
	// into. A computed pointer (e.g. `identity(&mut y)`) has no root ident, so
	// the escape check above is the only effect. The deposit lands one deref
	// past a ref/slice-valued argument (the callee writes into its referent),
	// but directly into the contents of a `&`-taken place.
	target := arg
	var depth int
	if ref, ok := a.ast.Node(arg).Kind.(ast.Ref); ok {
		target = ref.Target
		_, depth = a.projectionSource(target)
	} else {
		_, depth = a.projectionSource(arg)
		if a.isReferenceType(a.env.TypeOfNode(arg).ID) {
			depth++
		}
	}
	a.accumulateIntoRoot(nodeID, a.placeRoot(target), src, depth)
}

// analyzeMatch: the result is the union of the arm bodies (like analyzeIf). A
// `case T v:` binding makes v carry the matched value's reach, so unwrapping a ref
// out of an optional/union keeps the borrow (and a later escape of v is caught).
func (a *LifetimeCheck) analyzeMatch(nodeID ast.NodeID, match ast.Match) {
	a.Check(match.Expr)
	exprChain := a.flow(match.Expr)
	for _, arm := range match.Arms {
		for _, p := range arm.Patterns {
			a.Check(p)
		}
		if arm.Binding != nil {
			ss := a.scopeFor(a.scopeGraph.IntroducedScope(arm.Body))
			// A reference binding (`case Foo &x`) aliases the matched value's storage,
			// so it always carries the matched value's reach. A value binding only
			// propagates taint when a matched variant type can itself carry a borrow
			// (a bare slice included: it is a borrow of its backing): `case Err e:`
			// on a union that also holds `&mut File` must not taint `e`.
			bindingChain := exprChain
			if arm.Ref {
				// The binding aliases the payload of the matched variant, which
				// only holds that variant while the arm runs. Adding the arm's
				// taint bounds the borrow there, so storing it anywhere
				// longer-lived escapes: a later reassignment would re-tag the
				// union under a reference still claiming the old variant's type.
				bindingChain = exprChain.Merge(Chain{TaintSet{ss.ScopeTaint}})
			} else {
				carries := false
				for _, p := range arm.Patterns {
					if pt := a.env.TypeOfNode(p); pt != nil &&
						a.typeContains(pt.ID, borrowAny) {
						carries = true
						break
					}
				}
				if !carries {
					bindingChain = nil
				}
			}
			ss.Vars[arm.Binding.Name] = &VarTaint{arm.Body, ss.ScopeTaint, bindingChain}
		}
		a.analyzeMatchArmBody(arm.Guard, arm.Body, arm.Ref, arm.Binding, exprChain)
	}
	if match.Else != nil {
		if match.Else.Binding != nil {
			ss := a.scopeFor(a.scopeGraph.IntroducedScope(match.Else.Body))
			// A reference else binding aliases the matched value; otherwise only
			// propagate taint if an uncovered variant can carry references.
			bindingChain := a.elseBindingChain(match, exprChain)
			if match.Else.Ref {
				// Bounded to the else body like an arm binding above.
				bindingChain = exprChain.Merge(Chain{TaintSet{ss.ScopeTaint}})
			}
			ss.Vars[match.Else.Binding.Name] = &VarTaint{match.Else.Body, ss.ScopeTaint, bindingChain}
		}
		a.analyzeMatchArmBody(nil, match.Else.Body, match.Else.Ref, match.Else.Binding, exprChain)
	}
	// A diverging arm (`return`/`break`/`panic`) never yields a value through the
	// match, so its borrows do not flow to the match result. Dropping it mirrors
	// the type checker, which excludes `never` arms from the result type, and
	// avoids a redundant "via block result" escape alongside the real "via return".
	var merged Chain
	for _, arm := range match.Arms {
		if a.bodyDiverges(arm.Body) {
			continue
		}
		merged = merged.Merge(a.flow(arm.Body))
	}
	if match.Else != nil && !a.bodyDiverges(match.Else.Body) {
		merged = merged.Merge(a.flow(match.Else.Body))
	}
	a.chains[nodeID] = merged
	a.debug(1, nodeID, "analyzeMatch: %s", merged)
}

// analyzeMatchArmBody analyzes a match-arm (or else) guard and body. For a
// by-reference binding it freezes the matched union's storage first, so
// checkUnionReassign can reject reassigning the union while the binding still
// aliases it. The guard is inside the freeze: the binding is already live
// there, so a re-tag in the guard confuses the body's reads just the same.
func (a *LifetimeCheck) analyzeMatchArmBody(
	guard *ast.NodeID,
	body ast.NodeID,
	ref bool,
	binding *ast.Name,
	exprChain Chain,
) {
	if ref && binding != nil {
		a.frozenUnions = append(a.frozenUnions, frozenUnion{exprChain.HeadTaintSet(), binding.Name})
		defer func() { a.frozenUnions = a.frozenUnions[:len(a.frozenUnions)-1] }()
	}
	if guard != nil {
		a.Check(*guard)
	}
	a.Check(body)
}

// checkUnionReassign handles a whole-union write into `storage`: it rejects the
// write if that storage is frozen by a by-reference match arm, and records it
// so a forwarding caller inherits the effect. Both halves belong to every
// union reassignment, direct or through a callee:
//
//	mut u = U(A(1))
//	match &mut u {
//	case A &mut x: {
//	    u = U(B(2))   -- rejected here
//	    x.v           -- else would read B's bytes through A's type
//	}
//	...
//	}
//
// `u = U(B(2))` overwrites the storage `x` aliases and switches the union to its B
// variant, so a later read through `x` reinterprets B's bytes as an A: a type
// confusion / out-of-bounds read reachable with no `unsafe`. Aliasing is caught
// for free: every write target (`u = ...`, `p.* = ...` through a copied `&mut`,
// a `&mut u` argument to a reassigning callee, or a captured `&mut u`) resolves
// to the same storage taint the arm froze.
func (a *LifetimeCheck) checkUnionReassign(nodeID ast.NodeID, storage TaintSet) {
	for _, st := range storage {
		a.unionWriteByTaint[st] = true
	}
	for _, f := range a.frozenUnions {
		if a.unionStorageHit(storage, f.storage) {
			// One site can hit through several routes (a trusted summary plus a
			// pessimistic re-check); report it once.
			span := a.ast.Node(nodeID).Span
			key := escapeDiagKey{span, "union reassign " + f.binding}
			if !a.emittedEscape[key] {
				a.emittedEscape[key] = true
				a.diag(span,
					"cannot reassign a union whose variant is borrowed by `%s` in a by-reference match arm", f.binding)
			}
			return
		}
	}
}

// unionStorageHit reports whether a whole-union write into `storage` can touch
// `frozen`. Beyond raw taint identity, two cases denote one storage: a sticky
// alias shares its original's scope (stickyChain mints same-scope aliases, and
// scope taints are per-scope anyway), and two union-reaching reference params
// may both point at the same caller storage since `&mut` is non-exclusive.
func (a *LifetimeCheck) unionStorageHit(storage, frozen TaintSet) bool {
	for _, st := range storage {
		for _, ft := range frozen {
			if st == ft {
				return true
			}
			if s := a.scopeByTaint[st]; s != nil && s == a.scopeByTaint[ft] {
				return true
			}
		}
	}
	return storage.ContainsAny(a.unionParamTaints) && frozen.ContainsAny(a.unionParamTaints)
}

// bodyDiverges reports whether a branch body is `never`-typed, i.e. it returns,
// breaks, or panics and so contributes no value (and no borrow) to its
// enclosing expression's result.
func (a *LifetimeCheck) bodyDiverges(nodeID ast.NodeID) bool {
	t := a.env.TypeOfNode(nodeID)
	if t == nil {
		return false
	}
	_, ok := t.Kind.(NeverType)
	return ok
}

func (a *LifetimeCheck) elseBindingChain(match ast.Match, exprChain Chain) Chain {
	exprType := a.env.TypeOfNode(match.Expr)
	if exprType == nil {
		return exprChain
	}
	union, ok := exprType.Kind.(UnionType)
	if !ok {
		return exprChain
	}
	covered := make([]bool, len(union.Variants))
	for _, arm := range match.Arms {
		for _, p := range arm.Patterns {
			if pt := a.env.TypeOfNode(p); pt != nil {
				for i, v := range union.Variants {
					if v == pt.ID {
						covered[i] = true
					}
				}
			}
		}
	}
	if slices.ContainsFunc(uncoveredVariants(covered, union), func(t TypeID) bool {
		return a.typeContains(t, borrowAny)
	}) {
		return exprChain
	}
	return nil
}

// analyzeIf: an `if` used as an expression yields a value from one branch or the
// other, so conservatively its chain is the union (Merge) of the branch chains.
// A diverging branch yields no value, so it does not contribute (see analyzeMatch).
func (a *LifetimeCheck) analyzeIf(nodeID ast.NodeID, ifNode ast.If) {
	a.ast.Walk(nodeID, a.Check)
	var merged Chain
	if !a.bodyDiverges(ifNode.Then) {
		merged = a.flow(ifNode.Then)
	}
	if ifNode.Else != nil && !a.bodyDiverges(*ifNode.Else) {
		merged = merged.Merge(a.flow(*ifNode.Else))
	}
	a.chains[nodeID] = merged
	a.debug(1, nodeID, "analyzeIf: %s", merged)
}

// analyzeWhen: like analyzeIf, the result can come from any case (or the else),
// so its chain is the union of all the non-diverging branch chains.
func (a *LifetimeCheck) analyzeWhen(nodeID ast.NodeID, when ast.When) {
	a.ast.Walk(nodeID, a.Check)
	var merged Chain
	for _, case_ := range when.Cases {
		if a.bodyDiverges(case_.Body) {
			continue
		}
		merged = merged.Merge(a.flow(case_.Body))
	}
	if when.Else != nil && !a.bodyDiverges(*when.Else) {
		merged = merged.Merge(a.flow(*when.Else))
	}
	a.chains[nodeID] = merged
	a.debug(1, nodeID, "analyzeWhen: %s", merged)
}

// analyzeFor: `for cond { body }`. The for-binding (and optional element ref
// for `for &x in ...`) lives in the body scope. Writes to outer variables are
// caught by the write rule at the assignment site; moving the binding out of
// the loop is caught by the block-result / return checks.
func (a *LifetimeCheck) analyzeFor(nodeID ast.NodeID, forNode ast.For) {
	if forNode.Binding != nil {
		forScope := a.scopeState(forNode.Body)
		var bindChain Chain
		if forNode.Ref {
			// `for &x in xs` binds x to `&elem`: it borrows where elem lives,
			// a fresh body-local slot. Reading x stays local; moving it out
			// of the loop is an escape.
			bindChain = Chain{TaintSet{forScope.ScopeTaint}}
		}
		forScope.Vars[forNode.Binding.Name] = &VarTaint{nodeID, forScope.ScopeTaint, bindChain}
		if forNode.Index != nil {
			forScope.Vars[forNode.Index.Name] = &VarTaint{nodeID, forScope.ScopeTaint, nil}
		}
	}
	a.ast.Walk(nodeID, a.Check)
}

// analyzeVar: `let x = expr` or `mut x = expr`. The variable's slot lives in
// this scope; its value carries whatever expr borrows. Heap allocs are not
// special: the value carries the arena's scope taint, the slot carries this
// scope's taint.
func (a *LifetimeCheck) analyzeVar(nodeID ast.NodeID, varNode ast.Var) {
	a.ast.Walk(nodeID, a.Check)
	ss := a.scopeState(nodeID)
	chain := a.flow(varNode.Expr)
	// Check noescape when the binding has an explicit function type with noescape.
	if varNode.Type != nil {
		if declType := a.env.TypeOfNode(*varNode.Type); declType != nil {
			a.checkNoescapeValueAssignment(varNode.Expr, declType.ID)
		}
	}
	ss.Vars[varNode.Name.Name] = &VarTaint{nodeID, ss.ScopeTaint, chain}
	a.debug(1, nodeID, "analyzeVar: %s scope=%s %s", varNode.Name.Name, ss.ID(), chain)
}

// analyzeFunParam: a param whose type can escape (ref, alloc, slice, ffi ptr)
// gets unique caller PARAM-TAINTS (distinct from the function body's scope
// taint). A param-taint is not any scope's LocalTaint, so a value carrying it
// never escapes inside the body; escapes are only decided at call sites.
//
// The chain has TWO levels: chain[0] is the param's own backing (what a ref or
// slice immediately points at), chain[1] is everything reachable further in,
// which is opaque, so its taint is a TAIL taint: sticky under drops (a deeper
// projection still reaches caller storage) and carrying depth 1, the shallowest
// deref shift it can stand for (see recordReturnShift). This is what lets
// `it.data` (a slice field read through a &mut receiver) keep the caller borrow
// while shedding the receiver's own slot.
func (a *LifetimeCheck) analyzeFunParam(nodeID ast.NodeID, param ast.FunParam) {
	a.ast.Walk(nodeID, a.Check)
	ss := a.scopeState(nodeID)
	var callerChain Chain
	paramTypeID := a.env.TypeOfNode(nodeID).ID
	if a.typeContains(paramTypeID, borrowAny|borrowShape) || a.funTypeReturnCanEscape(paramTypeID) {
		tail := a.newTaintID()
		a.tailTaintDepth[tail] = 1
		callerChain = Chain{TaintSet{a.newTaintID()}, TaintSet{tail}}
	}
	ss.Vars[param.Name.Name] = &VarTaint{nodeID, ss.ScopeTaint, callerChain}
	a.debug(1, nodeID, "analyzeFunParam: %s scope=%s callerChain=%s", param.Name.Name, ss.ID(), callerChain)
}

// funTypeReturnCanEscape reports whether typeID is a function type whose return
// value can escape (e.g. `fun() &Int`). Such a param carries an identity so its
// call result flows into ReturnTaints (the higher-order-function escape path).
func (a *LifetimeCheck) funTypeReturnCanEscape(typeID TypeID) bool {
	if typeID == InvalidTypeID {
		return false
	}
	funType, ok := a.env.Type(typeID).Kind.(FunType)
	return ok && a.typeContains(funType.Return, borrowAny)
}

// borrowKind names a category of type that can carry a borrow out of its scope.
// The lifetime walks share one recursive fold (typeContains) and differ only in
// which kinds they look for, so a new type case lands in one place and no walk
// can silently omit it.
type borrowKind uint8

const (
	borrowRefOrAllocator borrowKind = 1  // a `&`/`&mut` reference or an allocator
	borrowFFIPtr         borrowKind = 2  // a raw ffi pointer (the empty builtin-ptr struct)
	borrowSlice          borrowKind = 4  // a by-value slice (its data is borrowed)
	borrowClosure        borrowKind = 8  // a closure (it may capture references)
	borrowShape          borrowKind = 16 // a type param whose constraining shape carries refs
	borrowAny                       = borrowRefOrAllocator | borrowFFIPtr | borrowSlice | borrowClosure
)

// typeContains reports whether typeID is, or transitively contains by value, a
// value of any kind in `want`.
func (a *LifetimeCheck) typeContains(typeID TypeID, want borrowKind) bool {
	if typeID == InvalidTypeID {
		return false
	}
	switch kind := a.env.Type(typeID).Kind.(type) {
	case RefType, AllocatorType:
		return want&borrowRefOrAllocator != 0
	case FunType:
		return want&borrowClosure != 0
	case SliceType:
		// A bare slice is itself a carrier when wanted; otherwise look for a
		// carrier in its element (e.g. `[]&Int` carries a ref).
		return want&borrowSlice != 0 || a.typeContains(kind.Elem, want)
	case StructType:
		if want&borrowFFIPtr != 0 && IsBuiltinPtrStruct(kind) {
			return true
		}
		for _, field := range kind.Fields {
			if a.typeContains(field.Type, want) {
				return true
			}
		}
	case UnionType:
		return slices.ContainsFunc(kind.Variants, func(v TypeID) bool {
			return a.typeContains(v, want)
		})
	case ArrayType:
		return a.typeContains(kind.Elem, want)
	case TypeParamType:
		return want&borrowShape != 0 && kind.Shape != nil && a.shapeCarriesRefs(*kind.Shape)
	}
	return false
}

// typeEmbedsUnion reports whether writing a value of this type overwrites a
// union tag held inline in the written storage: the union itself, or a
// struct/array carrying one by value. Indirections do not count: overwriting a
// ref or slice replaces the pointer, not the union it points at. A type param
// counts: it may be instantiated with an embedding type.
func (a *LifetimeCheck) typeEmbedsUnion(typeID TypeID) bool {
	return a.typeEmbedsUnionRec(typeID, map[TypeID]bool{})
}

func (a *LifetimeCheck) typeEmbedsUnionRec(typeID TypeID, seen map[TypeID]bool) bool {
	if typeID == InvalidTypeID || seen[typeID] {
		return false
	}
	seen[typeID] = true
	switch kind := a.env.Type(typeID).Kind.(type) {
	case UnionType, TypeParamType:
		return true
	case ArrayType:
		return a.typeEmbedsUnionRec(kind.Elem, seen)
	case StructType:
		for _, field := range kind.Fields {
			if a.typeEmbedsUnionRec(field.Type, seen) {
				return true
			}
		}
	}
	return false
}

// typeReachesUnion reports whether a value of this type gives access, through
// any number of derefs or projections, to storage holding a whole union. A
// callee handed such a value could reassign that union, so paths without a
// real summary (pessimistic calls, shape contracts) must assume it does. A
// type param counts: it may be instantiated with a union.
func (a *LifetimeCheck) typeReachesUnion(typeID TypeID) bool {
	return a.typeReachesUnionRec(typeID, map[TypeID]bool{})
}

func (a *LifetimeCheck) typeReachesUnionRec(typeID TypeID, seen map[TypeID]bool) bool {
	if typeID == InvalidTypeID || seen[typeID] {
		return false
	}
	seen[typeID] = true
	switch kind := a.env.Type(typeID).Kind.(type) {
	case UnionType, TypeParamType:
		return true
	case RefType:
		return a.typeReachesUnionRec(kind.Type, seen)
	case SliceType:
		return a.typeReachesUnionRec(kind.Elem, seen)
	case ArrayType:
		return a.typeReachesUnionRec(kind.Elem, seen)
	case StructType:
		for _, field := range kind.Fields {
			if a.typeReachesUnionRec(field.Type, seen) {
				return true
			}
		}
	}
	return false
}

// shapeCarriesRefs reports whether a shape's fields or method signatures carry a
// ref or allocator, which makes a type param constrained by it effectively
// ref-carrying: passing/storing such a T may move refs around, so the param
// needs a caller taint for side-effect tracking.
func (a *LifetimeCheck) shapeCarriesRefs(shapeTypeID TypeID) bool {
	shape := base.Cast[ShapeType](a.env.Type(shapeTypeID).Kind)
	for _, field := range shape.Fields {
		if a.typeContains(field.Type, borrowRefOrAllocator|borrowShape) {
			return true
		}
	}
	shapeDeclID := a.env.DeclNode(shapeTypeID)
	if shapeDeclID == 0 {
		return false
	}
	shapeNode, ok := a.ast.Node(shapeDeclID).Kind.(ast.Shape)
	if !ok {
		return false
	}
	for _, funDeclNodeID := range shapeNode.Funs {
		if funDecl, ok := a.ast.Node(funDeclNodeID).Kind.(ast.FunDecl); ok &&
			a.funDeclTypeContainsRefOrAlloc(funDecl) {
			return true
		}
	}
	return false
}

// funDeclTypeContainsRefOrAlloc reports whether any parameter or return type
// in the given FunDecl is, or contains, a reference or allocator. Used to
// decide whether a TypeParam constrained by a shape is potentially ref-bearing.
func (a *LifetimeCheck) funDeclTypeContainsRefOrAlloc(funDecl ast.FunDecl) bool {
	check := func(nodeID ast.NodeID) bool {
		if nodeID == 0 {
			return false
		}
		switch kind := a.ast.Node(nodeID).Kind.(type) {
		case ast.RefType:
			return true
		case ast.SimpleType:
			if kind.Name.Name == "Arena" {
				return true
			}
		}
		return false
	}
	for _, paramNodeID := range funDecl.Params {
		paramNode, ok := a.ast.Node(paramNodeID).Kind.(ast.FunParam)
		if !ok {
			continue
		}
		if check(paramNode.Type) {
			return true
		}
	}
	return check(funDecl.ReturnType)
}

func (a *LifetimeCheck) analyzeAssign(nodeID ast.NodeID, assign ast.Assign) {
	a.ast.Walk(nodeID, a.Check)
	lhsNode := a.ast.Node(assign.LHS)
	if ident, ok := lhsNode.Kind.(ast.Ident); ok && ident.Name == "_" {
		return // a discard names no storage (and `_` has no recorded type)
	}
	rhs := a.flow(assign.RHS)
	// The deref depth the rhs sits at: `dst[i] = src[i]` stores an element, so it
	// deposits what the elements point at, not the source slice's own backing.
	_, shift := a.projectionSource(assign.RHS)
	if a.Debug.Enabled() {
		a.debug(1, nodeID, "analyzeAssign: lhs=%s rhs=%s", a.ast.Debug(assign.LHS, false, 0), rhs)
	}
	// A write whose LHS embeds a union by value rewrites that union's tag: the
	// union itself, or an enclosing struct/array that carries it inline. A
	// field write through a match binding (`x.v = 5`) embeds no union and is
	// fine.
	if lhsType := a.env.TypeOfNode(assign.LHS); lhsType != nil && a.typeEmbedsUnion(lhsType.ID) {
		a.checkUnionReassign(nodeID, a.storageScopes(assign.LHS))
	}
	switch lhsKind := lhsNode.Kind.(type) {
	case ast.Ident:
		// `x = expr` REPLACES x's chain, preserving its storage taint. The escape
		// check is the write rule applied to the variable place {scope(x)}.
		ss := a.scopeState(nodeID)
		storageTaint := ss.ScopeTaint
		if vt := a.lookupVar(nodeID, lhsKind.Name); vt != nil {
			storageTaint = vt.StorageTaint
		}
		a.checkEscape(nodeID, rhs.CarriedTaints(), TaintSet{storageTaint}, "via mutation of outer variable")
		ss.Vars[lhsKind.Name] = &VarTaint{nodeID, storageTaint, rhs}
	case ast.FieldAccess:
		a.writeInto(nodeID, assign.LHS, rhs, shift, "via mutation of outer variable")
	case ast.Index:
		a.writeInto(nodeID, assign.LHS, rhs, shift, "via mutation of outer variable")
	case ast.Deref:
		// `p.* = expr` is check-only for the pointee: escape if rhs borrows a
		// scope strictly nested inside the slot p points at (chain(p)[0]). For
		// `w.*.*` that slot is chain(w)[1], so the deep write is caught at its
		// exact depth. We accumulate rhs into the root pointer's chain but do not
		// write back into the specific pointee (unobservable without aliases).
		a.checkWrite(nodeID, rhs, a.storageScopes(assign.LHS), shift, "via deref assignment")
		_, placeDepth := a.projectionSource(assign.LHS)
		a.accumulateIntoRoot(nodeID, a.placeRoot(assign.LHS), rhs, placeDepth)
	default:
		panic(base.Errorf("unknown LHS kind: %T", lhsKind))
	}
	// Check noescape when assigning to a function-typed target.
	if lhsType := a.env.TypeOfNode(assign.LHS); lhsType != nil {
		a.checkNoescapeValueAssignment(assign.RHS, lhsType.ID)
	}
}

// writeInto implements the WRITE RULE for `place = rhs` where place is a
// field/index projection. It checks rhs against the storage the place writes
// into, then accumulates rhs into the root variable so the mutation is visible
// everywhere (this replaces the block-end propagation pass). The accumulation
// seats rhs at the PLACE's deref depth from the root: `r.data = arr[..]` for a
// ref r deposits into the referent's contents, one deref past r, so a later
// through-ref read of `r.data` (which drops one level) still sees the borrow.
//
//	struct Foo { one &Int }
//	mut y = Foo(&x); { mut z = 99; y.one = &z }  --> &z escapes y's scope
func (a *LifetimeCheck) writeInto(nodeID ast.NodeID, place ast.NodeID, rhs Chain, shift int, detail string) {
	a.checkWrite(nodeID, rhs, a.storageScopes(place), shift, detail)
	_, placeDepth := a.projectionSource(place)
	a.accumulateIntoRoot(nodeID, a.placeRoot(place), rhs, placeDepth)
}

// placeRoot peels field/index/deref projections to the root expression.
//
//	foo.bar.baz  --> foo
//	arr[0].field --> arr
//	p.*.f        --> p
func (a *LifetimeCheck) placeRoot(place ast.NodeID) ast.NodeID {
	root := place
	for {
		switch inner := a.ast.Node(root).Kind.(type) {
		case ast.FieldAccess:
			root = inner.Target
		case ast.Index:
			root = inner.Target
		case ast.Deref:
			root = inner.Expr
		default:
			return root
		}
	}
}

// accumulateIntoRoot merges rhs into the root variable's chain (per depth),
// writing into the variable's DECLARING scope so the mutation is visible
// everywhere. This powers function SideEffects and closure capture writes, and
// replaces the block-end propagation. `depth` is the written place's deref
// depth from the root, so `copy[i] = src[i]` records that copy reaches the
// deposited borrow at its element level, not at its own backing.
func (a *LifetimeCheck) accumulateIntoRoot(nodeID ast.NodeID, root ast.NodeID, rhs Chain, depth int) {
	ident, ok := a.ast.Node(root).Kind.(ast.Ident)
	if !ok {
		return
	}
	vt := a.lookupVar(root, ident.Name)
	if vt == nil {
		return
	}
	vt.Chain = vt.Chain.Merge(rhs.ShiftDown(depth))
	a.debug(1, nodeID, "accumulateIntoRoot: %s += %s --> %s", ident.Name, rhs, vt.Chain)
}

// checkWrite handles a write of rhs into `storage`: it reports an in-function
// escape and records the cross-function side effect a forwarding caller inherits.
// Both halves belong to every write through a referenced place. rhs must already
// sit at the depth it is written at (a projection's chain is dropped at the
// read); `shift` is only recorded, so a forwarding caller re-applies the same
// drop to its own raw argument.
func (a *LifetimeCheck) checkWrite(nodeID ast.NodeID, rhs Chain, storage TaintSet, shift int, detail string) {
	src := rhs.CarriedTaints()
	a.checkEscape(nodeID, src, storage, detail)
	if len(src) == 0 {
		return
	}
	for _, st := range storage {
		dst := a.sideEffectByParamTaint[st]
		if dst == nil {
			dst = map[TaintID]int{}
			a.sideEffectByParamTaint[st] = dst
		}
		for _, t := range src {
			if cur, ok := dst[t]; !ok || shift < cur {
				dst[t] = shift
			}
		}
	}
}

// checkEscape reports an escape when rhs borrows storage that outlives the
// place being written. An rhs taint escapes when its scope is strictly nested
// inside a storage scope, or when the storage is a param-pointer (which outlives
// the whole body) and rhs borrows a body-local scope.
//
//	{ mut a; { mut z; y.one = &z } }   --> scope(z) nests inside scope(a): escape
//	fun caller(t &mut T) { let a; t.do(&a) }  --> &a written through param t: escape
func (a *LifetimeCheck) checkEscape(nodeID ast.NodeID, rhs, storage TaintSet, detail string) {
	for _, rt := range rhs {
		if a.scopeByTaint[rt] == nil {
			continue // param-taint or non-scope rhs: never the shorter-lived side
		}
		for _, st := range storage {
			if rt == st {
				continue
			}
			// A param-taint storage outlives every body scope, so a body-local
			// rhs always escapes through it. Otherwise require strict nesting.
			if a.scopeByTaint[st] == nil || a.strictlyNested(rt, st) {
				a.diagEscape(nodeID, TaintSet{rt}, detail)
				return
			}
		}
	}
}

// strictlyNested reports whether scope(inner) is a strict descendant of
// scope(outer): inner is shorter-lived than outer. Callers pass scope taints
// (both map to a scope).
func (a *LifetimeCheck) strictlyNested(inner, outer TaintID) bool {
	scope := a.scopeByTaint[inner]
	outerScope := a.scopeByTaint[outer]
	for scope = scope.Parent; scope != nil; scope = scope.Parent {
		if scope.ID == outerScope.ID {
			return true
		}
	}
	return false
}

// analyzeBlock checks the block result for escaping local taints, then strips
// them. The block result escapes if it carries a taint born in this block (a
// LocalTaint), which means a borrow of block-local storage is leaving.
//
//	let x = { let y = 123; &y }   --> &y borrows {scope(y)}, a block local: escape
func (a *LifetimeCheck) analyzeBlock(nodeID ast.NodeID, block ast.Block) {
	a.ast.Walk(nodeID, a.Check)
	if len(block.Exprs) == 0 {
		return
	}
	lastExpr := block.Exprs[len(block.Exprs)-1]
	lastChain := a.flow(lastExpr)
	lastTaints := lastChain.CarriedTaints()
	ss := a.scopeState(lastExpr)

	// Skip if the last expression is a return: analyzeReturn already checked it.
	_, lastIsReturn := a.ast.Node(lastExpr).Kind.(ast.Return)
	escaping := lastTaints.Intersect(ss.LocalTaints)
	if !lastIsReturn && len(escaping) > 0 {
		a.diagEscape(lastExpr, escaping, "via block result")
	}
	resultChain := lastChain.Without(ss.LocalTaints)
	a.chains[nodeID] = resultChain
	a.debug(1, nodeID, "analyzeBlock: scope=%s result=%s", ss.ID(), resultChain)
}

func (a *LifetimeCheck) analyzeReturn(nodeID ast.NodeID, ret ast.Return) {
	a.ast.Walk(nodeID, a.Check)
	chain := a.flow(ret.Expr)
	a.chains[nodeID] = chain
	taints := chain.CarriedTaints()
	// Walk up scopes from the return to the enclosing function. At each scope,
	// the return escapes if it carries a taint local to that scope; the value
	// then exits the scope, so its local taints are stripped from what flows on.
	scope := a.scopeGraph.NodeScope(nodeID)
	var escaping TaintSet
	for scope != nil {
		if _, isFun := a.ast.Node(scope.Node).Kind.(ast.Fun); isFun {
			break
		}
		ss := a.scopeFor(scope)
		escaping = escaping.Merge(taints.Intersect(ss.LocalTaints))
		chain = chain.Without(ss.LocalTaints)
		scope = scope.Parent
	}
	if len(escaping) > 0 {
		a.diagEscape(ret.Expr, escaping, "via return")
	}
	// A mid-block return never reaches the block-result chain, so record it on
	// the enclosing function: the summary must see EVERY path a param takes to
	// the return value, or a caller drops too much (recordReturnShift keeps the
	// shallowest shift across paths).
	if len(a.analyzingFun) > 0 {
		funID := a.analyzingFun[len(a.analyzingFun)-1]
		a.returnChains[funID] = a.returnChains[funID].Merge(chain)
	}
}

// analyzeFun builds a FunEffects that describes how parameter taints map to the
// return value and to each other (side effects).
//
//nolint:funlen
func (a *LifetimeCheck) analyzeFun(nodeID ast.NodeID, fun ast.Fun) {
	if fun.Builtin {
		return
	}
	// Track the body on the analysis stack so a call inside it that resolves to
	// this same decl is recognised as recursion (status timing is unreliable
	// across the generic-body vs per-instance re-analysis).
	a.analyzingFun = append(a.analyzingFun, nodeID)
	defer func() { a.analyzingFun = a.analyzingFun[:len(a.analyzingFun)-1] }()
	prevSideEffects := a.sideEffectByParamTaint
	a.sideEffectByParamTaint = map[TaintID]map[TaintID]int{}
	defer func() { a.sideEffectByParamTaint = prevSideEffects }()
	prevUnionWrites := a.unionWriteByTaint
	a.unionWriteByTaint = map[TaintID]bool{}
	defer func() { a.unionWriteByTaint = prevUnionWrites }()
	prevUnionParams := a.unionParamTaints
	a.unionParamTaints = nil
	defer func() { a.unionParamTaints = prevUnionParams }()
	// Walk type params and return type (no special handling needed).
	for _, tp := range fun.TypeParams {
		a.Check(tp)
	}
	if fun.ReturnType != ast.InferredType {
		a.Check(fun.ReturnType)
	}

	// Analyze params first and capture their initial caller (param) taints.
	// sideEffectSrc marks taints of params that borrow storage (ref/alloc OR a
	// by-value slice/Str), the valid side-effect SOURCES: storing one into a &mut
	// param leaks the borrow. A slice borrows its backing just like a ref, so
	// `fun store(dst &mut Buf, src []Int) { dst.* = Buf(src) }` is a side effect.
	paramTaintToIdx := map[TaintID]int{}
	sideEffectSrc := map[TaintID]bool{}
	paramIdentityTaint := make([]TaintSet, len(fun.Params))
	for i, paramNodeID := range fun.Params {
		a.Check(paramNodeID)
		name := base.Cast[ast.FunParam](a.ast.Node(paramNodeID).Kind).Name.Name
		paramTypeID := a.env.TypeOfNode(paramNodeID).ID
		isSrc := a.typeContains(paramTypeID, borrowRefOrAllocator|borrowShape|borrowSlice|borrowClosure)
		if vt := a.lookupVar(paramNodeID, name); vt != nil {
			paramIdentityTaint[i] = vt.Chain.CarriedTaints()
			for _, t := range paramIdentityTaint[i] {
				paramTaintToIdx[t] = i
				sideEffectSrc[t] = isSrc
			}
			if a.typeReachesUnion(paramTypeID) {
				a.unionParamTaints = a.unionParamTaints.Merge(paramIdentityTaint[i])
			}
		}
	}

	// Rebind captures in the BODY scope so the body sees the captured borrow,
	// mirroring engine.go bindCapture (by-ref capture of x has type &x inside the
	// body; by-value has x's type). Without this, a by-ref-captured `local` would
	// resolve to the OUTER var with an empty chain, so the body's RETURN of it
	// would carry nothing and a real dangle would be missed.
	//   fun bar() &Int { mut local = 99  let g = fun[&local]() &Int { local }  g() }
	// Inside the body `local` is &local with chain [{scope(local)}], so the body
	// result carries scope(local) and g() escapes.
	if len(fun.Captures) > 0 {
		bodyScope := a.scopeState(fun.Block)
		for _, capNodeID := range fun.Captures {
			capture := base.Cast[ast.Capture](a.ast.Node(capNodeID).Kind)
			outer := a.lookupVar(nodeID, capture.Name.Name)
			if outer == nil {
				continue
			}
			var chain Chain
			switch capture.Mode {
			case ast.CaptureByValue:
				chain = outer.Chain
			case ast.CaptureByRef, ast.CaptureByMutRef:
				chain = outer.Chain.Prepend(TaintSet{outer.StorageTaint})
			}
			bodyScope.Vars[capture.Name.Name] = &VarTaint{capNodeID, bodyScope.ScopeTaint, chain}
		}
	}

	// Now analyze the body. The result chain is the block's fall-through chain
	// plus every early return's (reset first: instance re-analysis reruns the
	// body with fresh taints).
	a.returnChains[nodeID] = nil
	a.Check(fun.Block)
	blockChain := a.flow(fun.Block).Merge(a.returnChains[nodeID])
	blockTaints := blockChain.CarriedTaints()

	effects := &FunEffects{
		SideEffects:    map[int]map[int]int{},
		ReturnTaints:   map[int]int{},
		UnionReassigns: map[int]int{},
		UnionWrites:    nil,
	}
	paramScope := a.scopeGraph.NodeScope(fun.Block)

	// A result taint local to the body (e.g. a by-value param's stack slot) must
	// not escape. Param taints belong to no scope, so they are never LocalTaints
	// and drop out here on their own.
	if escaping := blockTaints.Intersect(a.scopeFor(paramScope).LocalTaints); len(escaping) > 0 {
		a.diagEscape(fun.Block, escaping, "via block result")
	}
	// Which param taints reach the return value, and at what deref depth? The
	// shift is the TAINT's own depth, not its chain position: an exact taint
	// (depth 0) means the caller keeps the whole argument, a tail taint stands
	// for its opaque depth. Positions are deliberately not consulted: an
	// EMBEDDED argument (`@a.new(p)` seats p one level down) sits deep in the
	// result, yet the caller must still keep the whole argument chain.
	for _, t := range blockChain.CarriedTaints() {
		if idx, ok := paramTaintToIdx[t]; ok {
			recordReturnShift(effects, idx, a.tailTaintDepth[t])
		}
	}
	// A param receives a side effect when a write deposited a foreign source borrow
	// into its storage taint (storageScopes already resolved aliases to that taint).
	//   fun foo(a &mut Int, b &Int) { a.* = b.* }  --> param 0 received param 1.
	for i := range fun.Params {
		for _, pt := range paramIdentityTaint[i] {
			for t, shift := range a.sideEffectByParamTaint[pt] {
				if srcIdx, ok := paramTaintToIdx[t]; ok && srcIdx != i && sideEffectSrc[t] {
					// A tail taint deposited here stands for the source param's
					// storage at its own depth even if the write site saw it at
					// a shallower syntactic shift.
					recordSideEffectEdge(effects, i, srcIdx, max(shift, a.tailTaintDepth[t]))
				}
			}
			// A whole-union write into a param's storage lets this function
			// switch the caller's active variant. The taint's own depth is the
			// shift: a write behind the param (`s.slot.* = ...`) cannot touch
			// the argument's head storage, only what it points at.
			if a.unionWriteByTaint[pt] {
				if cur, ok := effects.UnionReassigns[i]; !ok || a.tailTaintDepth[pt] < cur {
					effects.UnionReassigns[i] = a.tailTaintDepth[pt]
				}
			}
		}
	}

	for t := range a.unionWriteByTaint {
		effects.UnionWrites = append(effects.UnionWrites, t)
	}
	a.funEffects[nodeID] = effects
	a.debug(1, nodeID, "analyzeFun: effects for %s (nodeID=%d): taints=%v sideEffects=%v",
		fun.Name.Name, nodeID, effects.ReturnTaints, effects.SideEffects)

	// Check noescape constraints on the function's own parameters.
	funType := base.Cast[FunType](a.env.TypeOfNode(nodeID).Kind)
	for i, paramNodeID := range fun.Params {
		if !funType.IsNoescape(i) {
			continue
		}
		paramName := base.Cast[ast.FunParam](a.ast.Node(paramNodeID).Kind).Name.Name
		a.checkNoescapeEffects(a.ast.Node(paramNodeID).Span, paramName, i, funType, effects)
	}
	a.checkMeaninglessNoescape(fun, funType)

	// For closures with captures, the closure value carries the chains of its
	// captures. A by-ref capture contributes `&capturedVar` (prepends its storage
	// scope); a by-value capture contributes the captured var's chain. Register a
	// VarTaint for the closure name so the ident reference picks it up; the escape
	// is caught by the normal block-result / return check. Writes the body makes
	// THROUGH a captured &mut are handled at the assignment site (the captured var
	// resolves in its outer declaring scope, so the normal write rule applies).
	if len(fun.Captures) > 0 {
		// A closure CALL yields what its BODY returns, not all its captures. The
		// block result chain already has the closure's own locals stripped by
		// analyzeBlock; captures (which live in outer scopes) survive. Recording
		// this precise chain lets a direct call carry ONLY the returned captures.
		//   fun bar(p &Int) &Int { mut local = 99  let g = fun[&local, p]() &Int { p }  g() }
		// g's body returns p (the param), not local, so g() must not be rejected.
		a.closureResults[nodeID] = blockChain

		// A capturing closure borrows the frame its context is alloca'd on, so seed
		// the capture chain with the enclosing FUNCTION body, not the closure's
		// desugared wrapper scope, so moving it to an outer block in the same
		// function is not a false escape. `@a.closure(...)` reseeds with an arena.
		bindScope := a.scopeFor(a.scopeGraph.NodeScope(nodeID))
		frame := TaintSet{a.enclosingFunScope(nodeID).ScopeTaint}
		closureChain := a.closureCaptureChain(nodeID, fun, frame)
		bindScope.Vars[fun.Name.Name] = &VarTaint{nodeID, bindScope.ScopeTaint, closureChain}
	}
}

// closureCaptureChain builds a capturing closure value's chain: `seed` (where the
// capture context lives, the enclosing frame for a bare closure or the arena for
// `@a.closure`) plus each capture's reach. A by-ref capture adds its referent's
// storage; a by-value capture adds the captured var's own chain (nothing for a
// plain value, the referent for a captured reference). The result is made
// sticky: a capture can resurface at ANY deref depth of a value the closure
// flows into (boxed, stored in a struct, called through a field), so no drop
// may shed it.
func (a *LifetimeCheck) closureCaptureChain(funNodeID ast.NodeID, fun ast.Fun, seed TaintSet) Chain {
	chain := Chain{seed}
	for _, capNodeID := range fun.Captures {
		capture := base.Cast[ast.Capture](a.ast.Node(capNodeID).Kind)
		vt := a.lookupVar(funNodeID, capture.Name.Name)
		if vt == nil {
			continue
		}
		switch capture.Mode {
		case ast.CaptureByRef, ast.CaptureByMutRef:
			chain = chain.Merge(vt.Chain.Prepend(TaintSet{vt.StorageTaint}))
		case ast.CaptureByValue:
			chain = chain.Merge(vt.Chain)
		}
	}
	return a.stickyChain(chain)
}

// stickyChain replaces every plain scope taint with a sticky alias: a fresh
// taint in the same scope (same escape boundary, added to its LocalTaints) that
// dropHeadByShift retains. Param taints and already-sticky taints pass through.
// The alias inherits the original's blame origin (or none, so diagnostics fall
// back to the escape site).
func (a *LifetimeCheck) stickyChain(chain Chain) Chain {
	out := make(Chain, len(chain))
	for i, level := range chain {
		var ts TaintSet
		for _, t := range level {
			scope := a.scopeByTaint[t]
			if _, sticky := a.tailTaintDepth[t]; sticky || scope == nil {
				ts = ts.Merge(TaintSet{t})
				continue
			}
			alias := a.newTaintID()
			a.scopeByTaint[alias] = scope
			a.tailTaintDepth[alias] = 0
			if ss, ok := a.scopes[scope.ID]; ok {
				ss.LocalTaints = ss.LocalTaints.Merge(TaintSet{alias})
			}
			if origin, ok := a.taintOrigin[t]; ok {
				a.taintOrigin[alias] = origin
			}
			ts = ts.Merge(TaintSet{alias})
		}
		out[i] = ts
	}
	return out
}

// flow returns the chain a node's value carries.
func (a *LifetimeCheck) flow(nodeID ast.NodeID) Chain {
	return a.chains[nodeID]
}

// mergeFlows unions the chains of every node per depth: the storage an aggregate
// (struct literal, array literal, pessimistic call) reaches is whatever any of
// its parts reaches.
func (a *LifetimeCheck) mergeFlows(nodeIDs []ast.NodeID) Chain {
	var merged Chain
	for _, nodeID := range nodeIDs {
		merged = merged.Merge(a.flow(nodeID))
	}
	return merged
}

// scopeState returns the state of the lexical scope that contains nodeID.
func (a *LifetimeCheck) scopeState(nodeID ast.NodeID) *ScopeState {
	return a.scopeFor(a.scopeGraph.NodeScope(nodeID))
}

// enclosingFunScope returns the body scope of the function that lexically
// encloses nodeID: the outermost scope still inside that function (the one whose
// parent is the ast.Fun). A value tagged with this scope's taint escapes only
// when it leaves the function, not when it moves to an outer block within it.
func (a *LifetimeCheck) enclosingFunScope(nodeID ast.NodeID) *ScopeState {
	scope := a.scopeGraph.NodeScope(nodeID)
	for scope.Parent != nil {
		if _, isFun := a.ast.Node(scope.Parent.Node).Kind.(ast.Fun); isFun {
			break
		}
		scope = scope.Parent
	}
	return a.scopeFor(scope)
}

// scopeFor returns a scope's state, lazily creating it (and minting its scope
// taint) the first time the scope is touched.
func (a *LifetimeCheck) scopeFor(scope *ast.Scope) *ScopeState {
	if ss, ok := a.scopes[scope.ID]; ok {
		return ss
	}
	ss := newScopeState(scope, a.newTaintID())
	a.scopes[scope.ID] = ss
	a.scopeByTaint[ss.ScopeTaint] = scope
	return ss
}

// lookupVar finds a variable's taint state by name, walking scopes OUTWARD from
// nodeID (innermost first), so an inner declaration shadows an outer one.
func (a *LifetimeCheck) lookupVar(nodeID ast.NodeID, name string) *VarTaint {
	vt, _ := a.lookupVarWithScope(nodeID, name)
	return vt
}

func (a *LifetimeCheck) lookupVarWithScope(nodeID ast.NodeID, name string) (*VarTaint, *ScopeState) {
	scope := a.scopeGraph.NodeScope(nodeID)
	for scope != nil {
		if ss, ok := a.scopes[scope.ID]; ok {
			if vt, ok := ss.Vars[name]; ok {
				return vt, ss
			}
		}
		scope = scope.Parent
	}
	return nil, nil
}

// newTaintID hands out the next fresh taint (used for a new scope's taint or a
// reference-carrying parameter's param taint).
func (a *LifetimeCheck) newTaintID() TaintID {
	id := a.nextTaintID
	a.nextTaintID++
	return id
}

func (a *LifetimeCheck) debug(level int, nodeID ast.NodeID, msg string, args ...any) {
	if !a.Debug.Enabled() {
		return
	}
	d := a.Debug.Print(level, "%s", fmt.Sprintf(msg, args...))
	indent := d.Indent()
	d.Print(2, "at %s", a.ast.Node(nodeID).Span.DebugLine())
	indent()
}

// diagEscape reports the escape of `escaping`, the taints a value carries whose
// storage dies before the place the value reached. Callers pass them already
// selected and non-empty, because each knows its own escaping side: a
// LocalTaints membership for a value leaving a scope, the one offending taint
// for the write rule.
//
// One value leaving one place is ONE diagnostic however many taints it carries
// out. Blame the borrow's origin when a taint records one (`&x` locates the
// borrow better than the store it flowed into), else the site it leaves from.
func (a *LifetimeCheck) diagEscape(fallbackNodeID ast.NodeID, escaping TaintSet, detail string) {
	if len(escaping) == 0 {
		panic(base.Errorf("diagEscape without an escaping taint at %s",
			a.ast.Node(fallbackNodeID).Span.DebugLine()))
	}
	diagNode := fallbackNodeID
	for _, t := range escaping {
		if origin, ok := a.taintOrigin[t]; ok {
			diagNode = origin
			break
		}
	}
	span := a.ast.Node(diagNode).Span
	key := escapeDiagKey{span, detail}
	if a.emittedEscape[key] {
		return
	}
	a.emittedEscape[key] = true
	a.diag(span, "reference escaping its allocation scope (%s)", detail)
}

// checkMeaninglessNoescape rejects `noescape` on a CONCRETE type that cannot
// carry a reference: the annotation can never confine anything, so it is almost
// certainly a mistake. A type that mentions a type parameter is exempt, it may
// carry a reference once instantiated. The declaration is judged once, on its
// declared (possibly generic) type, hence the per-instance re-analysis is skipped.
//
//	fun a() noescape Int { ... }    --> error: Int cannot carry a reference
//	fun a() noescape &Int { ... }   --> ok
//	fun a<T>() noescape T { ... }   --> ok (T might be a reference)
func (a *LifetimeCheck) checkMeaninglessNoescape(fun ast.Fun, funType FunType) {
	if a.analyzingInstance {
		return
	}
	meaningless := func(typeID TypeID) bool {
		return !a.typeContainsTypeParam(typeID) && !a.typeContains(typeID, borrowAny)
	}
	if funType.NoescapeReturn && fun.ReturnType != 0 && meaningless(funType.Return) {
		a.diag(a.ast.Node(fun.ReturnType).Span,
			"noescape is meaningless on a return type that cannot carry a reference")
	}
	for i, paramNodeID := range fun.Params {
		if i < len(funType.Params) && funType.IsNoescape(i) && meaningless(funType.Params[i]) {
			a.diag(a.ast.Node(paramNodeID).Span,
				"noescape is meaningless on a parameter that cannot carry a reference")
		}
	}
}

// checkNoescapeEffects verifies that a noescape param doesn't escape through
// the return value or other parameters, given computed effects.
func (a *LifetimeCheck) checkNoescapeEffects(
	span base.Span, paramName string, paramIdx int, funType FunType, effects *FunEffects,
) {
	if _, reaches := effects.ReturnTaints[paramIdx]; a.typeContains(funType.Return, borrowAny) && reaches {
		a.diag(span, "noescape parameter %q must not escape through the return value", paramName)
	}
	for targetIdx, srcShifts := range effects.SideEffects {
		if targetIdx == paramIdx {
			continue
		}
		targetTypeID := funType.Params[targetIdx]
		if ref, ok := a.env.Type(targetTypeID).Kind.(RefType); ok {
			targetTypeID = ref.Type
		}
		if !a.typeContains(targetTypeID, borrowAny) {
			continue
		}
		if _, flows := srcShifts[paramIdx]; flows {
			a.diag(span, "noescape parameter %q must not escape through other parameters", paramName)
		}
	}
}

// checkNoescapeValueAssignment checks if targetTypeID is a function type with
// noescape params or noescape return, and if so verifies the function value at
// valueNodeID respects the noescape contract. Called from call args, struct
// construction, var bindings, and assignments.
func (a *LifetimeCheck) checkNoescapeValueAssignment(valueNodeID ast.NodeID, targetTypeID TypeID) {
	targetType := a.env.Type(targetTypeID)
	targetFun, ok := targetType.Kind.(FunType)
	if !ok {
		return
	}
	if slices.Contains(targetFun.NoescapeParams, true) {
		a.checkNoescapeAssignment(valueNodeID, targetFun)
	}
	if targetFun.NoescapeReturn {
		a.checkNoescapeReturnAssignment(valueNodeID)
	}
}

// checkNoescapeAssignment verifies that a concrete function assigned to a
// function type with noescape params respects the noescape contract.
func (a *LifetimeCheck) checkNoescapeAssignment(argNodeID ast.NodeID, targetFun FunType) {
	var declID ast.NodeID
	if d, ok := a.env.FunDeclNode(argNodeID); ok {
		declID = d
	}
	if declID == 0 {
		argType := a.env.TypeOfNode(argNodeID)
		if argType != nil {
			effectsTypeID := argType.ID
			if origin, ok := a.env.GenericOrigin(effectsTypeID); ok {
				effectsTypeID = origin
			}
			declID = a.env.DeclNode(effectsTypeID)
		}
	}
	if declID == 0 {
		if _, ok := a.ast.Node(argNodeID).Kind.(ast.Fun); ok {
			declID = argNodeID
		}
	}
	if declID == 0 {
		return
	}
	effects, ok := a.funEffects[declID]
	if !ok {
		return
	}
	span := a.ast.Node(argNodeID).Span
	for i := range targetFun.Params {
		if !targetFun.IsNoescape(i) {
			continue
		}
		a.checkNoescapeEffects(span, fmt.Sprintf("param %d", i), i, targetFun, effects)
	}
}

// checkNoescapeReturnAssignment verifies that a concrete function assigned to a
// function type with noescape return also has noescape return.
func (a *LifetimeCheck) checkNoescapeReturnAssignment(argNodeID ast.NodeID) {
	argType := a.env.TypeOfNode(argNodeID)
	if argType == nil {
		return
	}
	argFun, ok := argType.Kind.(FunType)
	if !ok {
		return
	}
	if !argFun.NoescapeReturn {
		a.diag(a.ast.Node(argNodeID).Span, "function does not return noescape")
	}
}

func (a *LifetimeCheck) diag(span base.Span, msg string, msgArgs ...any) {
	a.Diagnostics = append(a.Diagnostics, *base.NewDiagnostic(span, msg, msgArgs...))
}

// shapeContractsCheck verifies that shape method contracts are consistent
// with their concrete implementations. The shape contract specifies that
// parameters do not flow into each other (no side effects), but all
// parameters may flow to the return value.
type shapeContractsCheck struct {
	*LifetimeCheck
	funWorks map[ast.NodeID][]FunWork
}

// expectedEffects computes the FunEffects implied by a shape method declaration.
func (s *shapeContractsCheck) expectedEffects(declID ast.NodeID, funDecl ast.FunDecl, calleeType FunType) *FunEffects {
	effects := &FunEffects{
		SideEffects:    map[int]map[int]int{},
		ReturnTaints:   map[int]int{},
		UnionReassigns: map[int]int{},
		UnionWrites:    nil,
	}
	// All parameters may flow to the return value, but only if the return type
	// can carry references. The contract makes no depth promise, so a param may
	// reach the return whole (shift 0). No parameters flow into each other.
	if s.typeContains(calleeType.Return, borrowRefOrAllocator|borrowShape) {
		for i := range funDecl.Params {
			effects.ReturnTaints[i] = 0
		}
	}
	// The contract says nothing about union reassignment, so an implementation
	// may re-tag any union a parameter reaches, at any depth (shift 0).
	for i, paramType := range calleeType.Params {
		if s.typeReachesUnion(paramType) {
			effects.UnionReassigns[i] = 0
		}
	}
	s.funEffects[declID] = effects
	s.debug(1, declID, "shapeContractsCheck.expectedEffects: taints=%v", effects.ReturnTaints)
	return effects
}

// verify checks that concrete implementations of shape methods don't violate
// the shape's effect contract. Must be called after Check() so that all
// FunEffects are computed.
func (s *shapeContractsCheck) verify() {
	for _, works := range s.funWorks {
		for _, fw := range works {
			s.verifyFunWork(fw)
		}
	}
}

func (s *shapeContractsCheck) verifyFunWork(fw FunWork) {
	fun, ok := s.ast.Node(fw.NodeID).Kind.(ast.Fun)
	if !ok || fun.Builtin || fun.Extern {
		return
	}
	if len(fun.TypeParams) == 0 {
		return
	}
	prevEnv := s.env
	prevInstance := s.analyzingInstance
	s.env = fw.Env
	s.analyzingInstance = true
	defer func() { s.env = prevEnv; s.analyzingInstance = prevInstance }()
	s.resetAnalysisStatus(fw.NodeID)
	s.analyzeFun(fw.NodeID, fun)
}

// resetAnalysisStatus marks the given fun's body subtree as "not visited" so
// a follow-up Check pass will re-run the analyzers on it (with a different
// env or context).
func (a *LifetimeCheck) resetAnalysisStatus(nodeID ast.NodeID) {
	fun, ok := a.ast.Node(nodeID).Kind.(ast.Fun)
	if !ok {
		return
	}
	var visit func(id ast.NodeID)
	visit = func(id ast.NodeID) {
		if id == 0 {
			return
		}
		delete(a.status, id)
		a.ast.Walk(id, visit)
	}
	visit(fun.Block)
	for _, p := range fun.Params {
		visit(p)
	}
}
