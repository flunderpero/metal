package check

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// A by-value use of a name that owns a nocopy value moves the value out of the
// name. The name holds nothing afterwards, so nothing that may run after the
// move can use it:
//
//	mut conn = try listener.accept()
//	try conn.set_no_delay(true)       -- fine, before the move
//	conns.send(conn)                  -- moves the value out of conn
//	try conn.close()                  -- error: conn was moved
//
// What may run after a move is read off the shape of the body. The walk goes
// through a body in the order it runs and carries the names moved so far. The
// branches of an `if` or a `match` each start from what held before them, and
// what holds after them is what any of them left. A branch that leaves through
// `return`, `break` or `continue` leaves nothing behind:
//
//	if peer.port < 1024 {
//	    conns.send(conn)
//	    continue
//	}
//	try conn.close()                  -- fine, the branch above never gets here
//
// A loop body runs again, so it is walked until an iteration adds no moved
// name to what the next one starts with. A name declared outside the loop is
// still moved when the body runs again:
//
//	let conn = try listener.accept()
//	for i in 0..4 {
//	    conns.send(conn)              -- error: the iteration before moved conn
//	}
//
// A `defer` runs when its block is left, so its body is walked at every exit
// that passes it:
//
//	defer { _ = conn.close() }        -- error: runs after the move below
//	conns.send(conn)
//
// Assigning a name gives it a value again. So does declaring it: a name that
// a loop body declares starts every iteration with a value.
//
// A field that a struct holds by value is a place of its own. Taking it by
// value moves the field and leaves the other fields where they are. The
// struct as a whole cannot be used until the field has a value again:
//
//	conns.send(pair.left)             -- moves the value out of pair.left
//	try pair.right.close()            -- fine, pair.right still has its value
//	pairs.send(pair)                  -- error: the value of pair.left was moved
//	pair.left = try listener.accept()
//	pairs.send(pair)                  -- fine, every field has a value again
//
// A value of a type param's type moves the same way. A generic body that uses
// it again copies it, which only an instance with a nocopy type cannot do, so
// that use is registered as a copy and not reported.
//
// A second name may point at the moved one, and using it would reach a value
// that belongs to somebody else by then. Whether it points there is not known
// here, so every use of another name that the move has to answer for is
// recorded as a MoveUse:
//
//	let reader = Reader(&mut conn)
//	conns.send(conn)                  -- moves the value out of conn
//	reader.read()                     -- recorded: a use of reader after the move
//
// A name that got its value after the move cannot point at what was moved, so
// its uses are not recorded:
//
//	mut r = &conn
//	conns.send(conn)
//	r = &other
//	r.close()                         -- not recorded, r was assigned since
//
// An expression holds what it has read so far while it reads the rest. A move
// in the rest is recorded against the names read before it, and refused here
// when the moved name is one of them:
//
//	pair(r, conn)                     -- recorded: r is held while conn moves
//	pair(&conn, conn)                 -- error: `&conn` is held while conn moves
//
// A call, a construction and an array literal hold the values they have read,
// and such a value has no name. What it points at is not known here either, so
// the value is recorded as a use of its own:
//
//	pair(conn.label(), conn)          -- recorded: the label is held while conn moves
//
// The moved value goes on to a new place, and it may hold a pointer at the
// name it leaves. So the move is recorded as a use of the moved name when the
// value holds a pointer:
//
//	reader.rest = reader.buf[..]
//	drain(reader)                     -- recorded: reader may point at reader

// This record holds a use of a name that a move of a value has to answer for.
//
// The use may run once the value is gone, or the expression that moves the
// value still holds what the use read. Either is fine unless the used name
// points at the moved place.
//
// The move is such a use too, because the value goes on with what it points
// at (Self). It is fine unless the moved value points at the place it leaves.
//
// A value that the moving expression has read and still holds is such a use
// too. It has no name, so User is the expression of the value (Held).
type MoveUse struct {
	// The declaration of the moved name, and the fields that lead from it to
	// the moved place, each after a dot. The path is empty when the name
	// itself is moved.
	Moved hir.Node
	Path  string
	// Where the value is moved, and the type of what is taken out.
	MovedAt base.Span
	Taken   *types.Type
	// The declaration of the used name, and where it is used.
	User   hir.Node
	UsedAt base.Span
	// Whether the use is read before the move, by the same expression.
	Earlier bool
	// Whether User is the expression of a value that the moving expression
	// holds, and not the declaration of a name.
	Held bool
	// Whether the use is the move itself.
	Self bool
}

// A place that a value can be moved out of: a name, or a field that structs
// hold by value all the way from a name.
//
//	pair              -- the name pair, no path
//	pair.left         -- the name pair, path ".left"
//	wrap.pair.left    -- the name wrap, path ".pair.left"
type MovePlace struct {
	name *Binding
	// The fields that lead from the name to the place, each after a dot.
	path string
}

func (p MovePlace) String() string {
	return p.name.Name + p.path
}

// Reports whether the place is the other one or has it as a part: `pair` holds
// `pair` and `pair.left`, and `pair.left` holds neither `pair` nor `pair.leftover`.
func (p MovePlace) holds(other MovePlace) bool {
	return p.name == other.name && strings.HasPrefix(other.path+".", p.path+".")
}

// Find the place that an expression names, and where its name is written.
//
// A field behind a reference, a field of an element and a field of a value
// without a name are no such place:
//
//	pair.left         -- the place pair.left
//	p.left            -- none when p is a `&Pair`
//	pairs[0].left     -- none
func (c *Checker) findPlace(e hir.Expr) (MovePlace, *hir.Ident, bool) {
	path := ""
	for {
		switch part := e.(type) {
		case *hir.Ident:
			name, resolved := c.info.Bindings[part]
			return MovePlace{name: name, path: path}, part, resolved
		case *hir.FieldAccess:
			checked, isChecked := c.info.FieldAccesses[part]
			if !isChecked || checked.Kind != FieldAccessField {
				return MovePlace{}, nil, false
			}
			if _, isStruct := c.info.Types[part.Subject].Kind.(types.StructType); !isStruct {
				return MovePlace{}, nil, false
			}
			path = "." + part.Name.Name + path
			e = part.Subject
		default:
			return MovePlace{}, nil, false
		}
	}
}

// A name that got a value after a place was moved.
type MoveFresh struct {
	moved MovePlace
	name  *Binding
}

// What holds on the paths that reach a point.
//
// A nil *MoveState is a point no path reaches.
type MoveState struct {
	// The places moved on some path, each with the use that moved it.
	moved map[MovePlace]hir.Expr
	// The names that got a value after a move, on every path from that move.
	fresh map[MoveFresh]bool
}

func (st *MoveState) clone() *MoveState {
	if st == nil {
		return nil
	}
	return &MoveState{moved: maps.Clone(st.moved), fresh: maps.Clone(st.fresh)}
}

// Find the use that moved a place, a part of it, or a place that holds it.
//
// The first such use in the source is returned.
func (st *MoveState) findMoved(place MovePlace) (hir.Expr, bool) {
	var found hir.Expr
	for moved, mover := range st.moved {
		if !moved.holds(place) && !place.holds(moved) {
			continue
		}
		if found == nil || mover.Span().Start < found.Span().Start {
			found = mover
		}
	}
	return found, found != nil
}

// Take a place out of the moved ones, with everything known about its move.
func (st *MoveState) revive(place MovePlace) {
	delete(st.moved, place)
	for fresh := range st.fresh {
		if fresh.moved == place {
			delete(st.fresh, fresh)
		}
	}
}

// Give a name a new value: nothing of it is moved any more, and it cannot
// point at what was moved before.
//
// A name whose type holds no pointer points nowhere, and none of its uses is
// recorded. So nothing is kept about it.
func (st *MoveState) renew(name *Binding) {
	for moved := range st.moved {
		if moved.name == name {
			st.revive(moved)
		}
	}
	if !holdsPointer(name.Type) {
		return
	}
	for moved := range st.moved {
		st.fresh[MoveFresh{moved: moved, name: name}] = true
	}
}

// Join what holds on two paths that meet, into the first one.
//
// A place is moved when either path moved it. A name has a new value since a
// move when that is so on each path that made the move. A path that is nil
// does not get there.
func joinMoves(a *MoveState, b *MoveState) *MoveState {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	fresh := map[MoveFresh]bool{}
	for pair := range a.fresh {
		if _, moved := b.moved[pair.moved]; !moved || b.fresh[pair] {
			fresh[pair] = true
		}
	}
	for pair := range b.fresh {
		if _, moved := a.moved[pair.moved]; !moved || a.fresh[pair] {
			fresh[pair] = true
		}
	}
	a.fresh = fresh
	for place, at := range b.moved {
		if _, moved := a.moved[place]; !moved {
			a.moved[place] = at
		}
	}
	return a
}

// The walk of one body: a function's, a closure's, or a statement's that
// stands alone.
type MoveFlow struct {
	c    *Checker
	body hir.Expr
	// The blocks around the point being walked, innermost last.
	blocks []MoveBlock
	// The loops around the point, innermost last.
	loops []*MoveLoop
	// What the expressions around the point have read and still hold,
	// outermost first.
	pending []MoveHeld
	// The uses reported, so a loop body that is walked again reports each one
	// once.
	reported map[hir.Node]bool
	// The first use recorded for each move, used name and Earlier.
	recorded map[MoveUseKey]bool
}

// A part that an expression has read and still holds while it reads the rest.
type MoveHeld struct {
	part hir.Expr
	// Whether the expression takes the value of the part: it is an argument of
	// a call or of a construction, an element of an array literal, or a value
	// that a method is called on.
	value bool
}

// What tells one recorded MoveUse from another: the use that moves, the name
// that is used or the value that is held, whether that use is an earlier one,
// and whether it is the move itself.
type MoveUseKey struct {
	mover   hir.Expr
	user    *Binding
	held    hir.Expr
	earlier bool
	self    bool
}

// A block around the point being walked, and the defers it has run into so
// far.
type MoveBlock struct {
	block  *hir.Block
	defers []*hir.Defer
}

// A loop being walked: how many blocks were open around it, how many parts
// the expressions around it held, and what its jumps carry out of it and back
// to its head.
type MoveLoop struct {
	node      hir.Expr
	blocks    int
	pending   int
	breaks    *MoveState
	continues *MoveState
}

// Hold everything that may run after a move in body to that move.
func (c *Checker) settleMoves(body hir.Expr) {
	f := &MoveFlow{
		c: c, body: body, blocks: nil, loops: nil, pending: nil,
		reported: map[hir.Node]bool{}, recorded: map[MoveUseKey]bool{},
	}
	f.Walk(body, &MoveState{moved: map[MovePlace]hir.Expr{}, fresh: map[MoveFresh]bool{}})
}

// Walk one expression from st and return what holds after it.
func (f *MoveFlow) Walk(e hir.Expr, st *MoveState) *MoveState { //nolint:funlen,gocyclo // per node
	if st == nil {
		return nil
	}
	switch e := e.(type) {
	case *hir.Block:
		return f.walkBlock(e, st)
	case *hir.DeclStmt:
		// A declaration runs nothing, and a local fun is a body of its own.
		return st
	case *hir.Ident, *hir.FieldAccess:
		// A field of a name is used as the place it is, and its name is not
		// walked as a use of the whole.
		place, name, isPlace := f.c.findPlace(e)
		if !isPlace {
			break
		}
		if mover, isMoved := st.findMoved(place); isMoved {
			f.reportUse(e, place, mover)
			return st
		}
		f.recordUses(st, place.name, name.Span())
		if f.isMove(e) {
			f.move(st, place, e)
		}
		return st
	case *hir.Let:
		st = f.Walk(e.Value, st)
		// A loop body declares its names again in every iteration. A `let` that
		// was rejected declares none.
		if name, declared := f.c.info.Lets[e]; st != nil && declared {
			st.renew(name)
		}
		return st
	case *hir.Assign:
		st = f.Walk(e.Value, st)
		place, _, isPlace := f.c.findPlace(e.Place)
		if st == nil || !isPlace || e.Op != "" {
			// A target that is more than a place runs partly before the right
			// side and partly after it. The walk reads all of it afterwards, which
			// holds for every use in it. A move in it would be put too late:
			//
			//	slots(h)[0] = peek(&h)    -- `slots(h)` runs first and moves h
			st = f.Walk(e.Place, st)
			if st == nil {
				return nil
			}
			target := e.Place.Span()
			// The moves in the order they are written, so the reports do not
			// depend on the order a map hands them out in.
			movedPlaces := slices.SortedFunc(maps.Keys(st.moved), func(a, b MovePlace) int {
				return cmp.Compare(st.moved[a].Span().Start, st.moved[b].Span().Start)
			})
			for _, moved := range movedPlaces {
				mover := st.moved[moved]
				at := mover.Span()
				if at.Source != target.Source || at.Start < target.Start || at.End > target.End {
					continue
				}
				if p := f.c.moves[mover]; f.c.info.IsCopyable(f.c.reg, p.t) {
					f.c.registerTypeParamCopiesAt(p.fun, p.at, p.t, p.seq)
					continue
				}
				if !f.reported[mover] {
					f.reported[mover] = true
					f.report(at, fmt.Sprintf("`%s` cannot be moved in the target of an assignment: "+
						"this is not supported yet", moved), nil)
				}
			}
			return st
		}
		if place.path == "" {
			st.renew(place.name)
			return st
		}
		// A field that gets a value has one again, with everything in it. The
		// struct around the field is used by that.
		for moved := range st.moved {
			if place.holds(moved) {
				st.revive(moved)
			}
		}
		return f.Walk(e.Place, st)
	case *hir.If:
		st = f.Walk(e.Cond, st)
		then := f.walkBlock(e.Then, st.clone())
		if e.Else != nil {
			st = f.walkBlock(e.Else, st)
		}
		return joinMoves(then, st)
	case *hir.Binary:
		st = f.Walk(e.LHS, st)
		if e.Op != hir.BinaryOpAnd && e.Op != hir.BinaryOpOr {
			return f.Walk(e.RHS, st)
		}
		// The right side runs only when the left side did not decide.
		return joinMoves(st, f.Walk(e.RHS, st.clone()))
	case *hir.Match:
		st = f.Walk(e.Subject, st)
		// A place as the subject is moved by each arm that takes a payload out
		// of it, and not by the `match`. In every other arm it keeps its value.
		subject, _, isPlace := f.c.findPlace(e.Subject)
		checked, isChecked := f.c.info.MatchArms[e]
		armsMove := isPlace && isChecked && st.moved[subject] == e.Subject
		if armsMove {
			st.revive(subject)
		}
		var out *MoveState
		for i, arm := range e.Arms {
			in := st.clone()
			if arm.Guard != nil {
				in = f.walkGuard(arm, in)
				// A guard that fails goes on to the arms after it.
				st = joinMoves(st, in.clone())
			}
			if armsMove && in != nil && checked.Arms[i].Binding != nil {
				f.takePayload(in, e.Subject, checked.Arms[i].Binding.Type)
			}
			out = joinMoves(out, f.walkBlock(arm.Body, in))
		}
		if e.Else == nil {
			return out
		}
		if armsMove && checked.Else.Binding != nil {
			f.takePayload(st, e.Subject, checked.Else.Binding.Type)
		}
		return joinMoves(out, f.walkBlock(e.Else.Body, st))
	case *hir.ValueWhen:
		st = f.Walk(e.Subject, st)
		var out *MoveState
		for _, arm := range e.Arms {
			for _, p := range arm.Patterns {
				st = f.Walk(p.Lo, st)
				if p.Hi != nil {
					st = f.Walk(p.Hi, st)
				}
			}
			in := st.clone()
			if arm.Guard != nil {
				in = f.Walk(arm.Guard, in)
				st = joinMoves(st, in.clone())
			}
			out = joinMoves(out, f.walkBlock(arm.Body, in))
		}
		if e.Else == nil {
			// A `when` without an `else` has an arm for every value.
			return out
		}
		return joinMoves(out, f.walkBlock(e.Else, st))
	case *hir.Try:
		st = f.Walk(e.Subject, st)
		// A place as the subject is moved on each way that takes a payload out of
		// it, and not by the `try`. On the other way it keeps its value.
		subject, _, isPlace := f.c.findPlace(e.Subject)
		checked, isChecked := f.c.info.Tries[e]
		waysMove := isPlace && isChecked && st.moved[subject] == e.Subject
		if waysMove {
			st.revive(subject)
		}
		failed := st.clone()
		if waysMove {
			f.takePayload(st, e.Subject, checked.SuccessType)
		}
		if e.Else == nil {
			// The failure hands what the place holds to the caller and leaves the
			// function from here.
			if waysMove {
				f.takePayload(failed, e.Subject, checked.ErrType)
			}
			f.leaveBlocks(failed, 0, 0)
			return st
		}
		if waysMove && checked.ElseBinding != nil {
			f.takePayload(failed, e.Subject, checked.ElseBinding.Type)
		}
		return joinMoves(st, f.walkBlock(e.Else.Body, failed))
	case *hir.Loop:
		return f.walkLoop(e, e.Body, st, false)
	case *hir.ForIn:
		st = f.Walk(e.Iter, st)
		return f.walkLoop(e, e.Body, st, true)
	case *hir.Break:
		for _, loop := range f.loops {
			if loop.node == e.Target {
				loop.breaks = joinMoves(loop.breaks, f.leaveBlocks(st, loop.blocks, loop.pending))
			}
		}
		return nil
	case *hir.Continue:
		for _, loop := range f.loops {
			if loop.node == e.Target {
				loop.continues = joinMoves(loop.continues, f.leaveBlocks(st, loop.blocks, loop.pending))
			}
		}
		return nil
	case *hir.Return:
		f.leaveBlocks(f.Walk(e.Value, st), 0, 0)
		return nil
	case *hir.Defer:
		if len(f.blocks) > 0 {
			top := &f.blocks[len(f.blocks)-1]
			top.defers = append(top.defers, e)
		}
		return st
	case *hir.Closure:
		// What the closure captures is used where the literal stands. Its body
		// is a body of its own, which runs whenever the closure is called.
		//
		// An f-string takes the value of each interpolation and holds it while
		// the ones after it are read.
		held := len(f.pending)
		for _, capture := range e.Captures {
			if capture.Interpolation != nil {
				st = f.Walk(capture.Interpolation, st)
				f.pending = append(f.pending, MoveHeld{part: capture.Interpolation, value: true})
			}
		}
		f.pending = f.pending[:held]
		if checked, isChecked := f.c.info.Closures[e]; isChecked && st != nil {
			for _, capture := range checked.Captures {
				outer := MovePlace{name: capture.Outer, path: ""}
				if mover, isMoved := st.findMoved(outer); isMoved {
					f.reportUse(capture.Inner.Decl, outer, mover)
				} else if capture.Outer != nil {
					f.recordUses(st, capture.Outer, capture.Inner.Decl.Span())
				}
			}
		}
		return st
	}
	held := len(f.pending)
	visitChildExprs(e, func(child hir.Expr) {
		st = f.Walk(child, st)
		part := MoveHeld{part: child, value: false}
		switch e := e.(type) {
		case *hir.Construct, *hir.ArrayLit:
			part.value = true
		case *hir.Call:
			part.value = child != e.Callee
			// A method holds what it is called on, which is the value before the
			// dot. A method that takes a reference borrows that value where it
			// stands, and the callee as a whole stands for that. A method named
			// through a shape may borrow it in an instance even where the shape
			// takes it by value. A value without a place is never borrowed where
			// it stands: the reference points at a copy that nothing else reaches.
			method, isMethod := child.(*hir.FieldAccess)
			checked, isChecked := f.c.info.Calls[e]
			hasReceiver := isMethod && isChecked && len(checked.Args) > 0 && checked.Args[0] == method.Subject
			if child == e.Callee && hasReceiver {
				sig := base.Cast[types.FunType](f.c.info.Types[child].Kind)
				_, borrows := sig.Params[0].Kind.(types.RefType)
				switch method.Subject.(type) {
				case *hir.Ident, *hir.FieldAccess, *hir.Deref, *hir.Index:
					if !borrows {
						part = MoveHeld{part: method.Subject, value: checked.Form != CallShape}
					}
				default:
					part = MoveHeld{part: method.Subject, value: true}
				}
			}
		}
		f.pending = append(f.pending, part)
	})
	f.pending = f.pending[:held]
	if t, typed := f.c.info.Types[e]; st != nil && typed && isNever(t) {
		return nil
	}
	return st
}

// Walk a block's expressions in order, then leave it.
func (f *MoveFlow) walkBlock(b *hir.Block, st *MoveState) *MoveState {
	if st == nil {
		return nil
	}
	f.blocks = append(f.blocks, MoveBlock{block: b, defers: nil})
	for _, e := range b.Exprs {
		st = f.Walk(e, st)
	}
	st = f.leaveBlocks(st, len(f.blocks)-1, len(f.pending))
	f.blocks = f.blocks[:len(f.blocks)-1]
	return st
}

// Leave every open block from the given one inwards, innermost first: walk
// the defers the block ran into, last one first, then forget the name the
// block was entered with.
//
// While a defer runs, only the defers before it are still to come, so those
// are all that an exit inside its body passes. The name is the binding of a
// match arm or of a try's else, which gets a value each time its block is
// entered.
//
// The expressions around the exit go on only where the exit leads. So a defer
// runs with the first `held` of the parts they hold: all of them at the end
// of a block, the ones from outside the loop at a `break` or a `continue`,
// and none where the function is left:
//
//	defer { conn.close() }
//	conn.write(try encode(1))     -- fine: a failing try gives up on `conn.write`
func (f *MoveFlow) leaveBlocks(st *MoveState, from int, held int) *MoveState {
	open, pending := f.blocks, f.pending
	// A defer appends the parts of its own expressions. The capacity keeps
	// them from overwriting the parts set aside here.
	f.pending = pending[:held:held]
	for i := len(open) - 1; i >= from && st != nil; i-- {
		b := open[i]
		for j := len(b.defers) - 1; j >= 0; j-- {
			f.blocks = slices.Concat(open[:i], []MoveBlock{{block: b.block, defers: b.defers[:j]}})
			st = f.walkBlock(b.defers[j].Body, st)
		}
		if st == nil {
			break
		}
		for place := range st.moved {
			if place.name.Decl == hir.Node(b.block) {
				st.revive(place)
			}
		}
	}
	f.blocks, f.pending = open, pending
	return st
}

// Walk a loop: its body until what an iteration starts with stops growing.
//
// A `for x in xs` also leaves from its head, when the iterator runs out. Any
// other loop leaves only through a `break`.
func (f *MoveFlow) walkLoop(node hir.Expr, body *hir.Block, st *MoveState, leavesAtHead bool) *MoveState {
	if st == nil {
		return nil
	}
	loop := &MoveLoop{node: node, blocks: len(f.blocks), pending: len(f.pending), breaks: nil, continues: nil}
	f.loops = append(f.loops, loop)
	head := st
	for {
		loop.breaks, loop.continues = nil, nil
		end := f.walkBlock(body, head.clone())
		next := joinMoves(joinMoves(head.clone(), end), loop.continues)
		// The join never takes a moved name away. Where it adds none, it adds no
		// new value either and can only take some away. So two counts tell a
		// change.
		if len(next.moved) == len(head.moved) && len(next.fresh) == len(head.fresh) {
			break
		}
		head = next
	}
	f.loops = f.loops[:len(f.loops)-1]
	if leavesAtHead {
		return joinMoves(head, loop.breaks)
	}
	return loop.breaks
}

// Walk the guard of a match arm, which cannot move the arm's own binding.
//
// The binding holds what the arm takes out of the subject. When the guard
// fails, an arm after it takes the same value again:
//
//	match o {
//	    case Handle h if take(h) > 5: 1   -- error: moves h
//	    case Handle h: take(h)            -- would take the same Handle again
//	    case None: 0
//	}
func (f *MoveFlow) walkGuard(arm *hir.MatchArm, st *MoveState) *MoveState {
	st = f.Walk(arm.Guard, st)
	if st == nil {
		return nil
	}
	// The moves in the order they are written, so the reports do not depend
	// on the order a map hands them out in.
	movedPlaces := slices.SortedFunc(maps.Keys(st.moved), func(a, b MovePlace) int {
		return cmp.Compare(st.moved[a].Span().Start, st.moved[b].Span().Start)
	})
	for _, place := range movedPlaces {
		mover := st.moved[place]
		if place.name.Decl != hir.Node(arm.Body) {
			continue
		}
		// The move is refused, so the arm's body still has the value.
		st.revive(place)
		if p := f.c.moves[mover]; f.c.info.IsCopyable(f.c.reg, p.t) {
			// A value of a type param's type is copied by an instance that can
			// copy it, which is registered for the instances to answer for.
			f.c.registerTypeParamCopiesAt(p.fun, p.at, p.t, p.seq)
			continue
		}
		if f.reported[mover] {
			continue
		}
		f.reported[mover] = true
		f.report(mover.Span(), fmt.Sprintf("`%s` cannot be moved in a match guard: "+
			"an arm after it takes the same value when the guard fails", place), nil)
	}
	return st
}

// Move the subject of a `match` or a `try` on a way that takes a payload out
// of it, when that payload cannot be copied.
//
// An arm of a `match` takes what it binds, once its guard has passed. A `try`
// takes what it yields on one way, and what its `else` binds on the other. A
// way that takes nothing leaves the subject its value:
//
//	match o {
//	    case Handle h: take(h)     -- o is moved in this arm
//	    case None: count(&o)       -- fine, nothing was taken out of o
//	}
//
//	let h = try o else {
//	    return count(&o)           -- fine, the else took nothing out of o
//	}
//	count(&o)                      -- error: the try took the Handle out of o
func (f *MoveFlow) takePayload(st *MoveState, subject hir.Expr, taken *types.Type) {
	if !f.c.mayBeNocopy(taken) {
		return
	}
	owner, _, _ := f.c.findPlace(subject)
	if mover, isMoved := st.findMoved(owner); isMoved {
		// A guard on the way to this arm moved the subject.
		f.reportUse(subject, owner, mover)
		return
	}
	f.move(st, owner, subject)
}

// Move the value out of a name at the use that takes it.
//
// The expressions around the use still hold what they read before it. A part
// that names the moved name may point at it, which is reported. A part that
// names another name is recorded, because that name may point at the moved
// one. A part whose type holds no pointer points nowhere:
//
//	pair(&conn, conn)          -- error: `&conn` is held while conn moves
//	conn.send_to(conn)         -- error: the method holds `&conn`
//	pair(conn.fd, conn)        -- fine, an Int
//	pair(r, conn)              -- recorded: r is held while conn moves
//
// A value that the expression takes has no name, and what it points at is
// known once it has a place of its own. So it is recorded as it stands, and
// marked to get that place. A name has a place already, and `&x` points at `x`
// whatever else is known:
//
//	pair(conn.label(), conn)   -- recorded: the label is held while conn moves
//
// A value of a type param's type is copied by the move in an instance that
// can copy it, so what would be reported is registered as a copy instead.
//
// Another field of the moved name stays where it is, so a part that names
// only such a field does not hold the moved one. A pointer in that field may
// still point there, which is recorded as a use of the name:
//
//	both(&pair.right, pair.left)   -- fine, pair.right holds no pointer
//	both(&node.other, node.h)      -- recorded: node.other may point at node.h
//
// The move reads the value, and the value goes on to a new place with every
// pointer it holds. One of them may point at the place the value leaves. So a
// move of a value that holds a pointer is recorded as a use of its own:
//
//	reader.rest = reader.buf[..]
//	drain(reader)              -- recorded: reader goes on and may point at reader
func (f *MoveFlow) move(st *MoveState, place MovePlace, at hir.Expr) { //nolint:funlen // one held part after the other
	st.moved[place] = at
	name := place.name
	p := f.c.moves[at]
	if holdsPointer(p.t) {
		f.record(MoveUse{
			Moved: name.Decl, Path: place.path, MovedAt: at.Span(), Taken: p.t, User: name.Decl, UsedAt: at.Span(),
			Earlier: false, Held: false, Self: true,
		}, MoveUseKey{mover: at, user: name, held: nil, earlier: false, self: true})
	}
	for _, held := range f.pending {
		operand := held.part
		t, typed := f.c.info.Types[operand]
		if !typed || !holdsPointer(t) {
			continue
		}
		_, isName := operand.(*hir.Ident)
		_, isBorrow := operand.(*hir.RefExpr)
		if held.value && !isName && !isBorrow {
			f.c.info.Held[operand] = true
			f.record(MoveUse{
				Moved: name.Decl, Path: place.path, MovedAt: at.Span(), Taken: p.t, User: operand,
				UsedAt: operand.Span(), Earlier: true, Held: true, Self: false,
			}, MoveUseKey{mover: at, user: nil, held: operand, earlier: true, self: false})
			continue
		}
		// The names the operand reads, each with where it is written.
		var users []*Binding
		var spans []base.Span
		var visit func(n hir.Node) bool
		visit = func(n hir.Node) bool {
			switch n := n.(type) {
			case *hir.DeclStmt:
				return false
			case *hir.Closure:
				// A closure holds what it captures, and an f-string holds the value
				// of every interpolation. The body names its own.
				for _, capture := range n.Captures {
					if t, typed := f.c.info.Types[capture.Interpolation]; typed && holdsPointer(t) {
						hir.Walk(capture.Interpolation, visit)
					}
				}
				if checked, isChecked := f.c.info.Closures[n]; isChecked {
					for _, capture := range checked.Captures {
						users, spans = append(users, capture.Outer), append(spans, capture.Inner.Decl.Span())
					}
				}
				return false
			case *hir.FieldAccess:
				// Another field of the moved name stays where it is. Only a
				// pointer that it holds can point at the field that moves.
				other, root, isPlace := f.c.findPlace(n)
				if isPlace && other.name == name && !other.holds(place) && !place.holds(other) {
					if holdsPointer(f.c.info.Types[n]) {
						f.record(MoveUse{
							Moved: name.Decl, Path: place.path, MovedAt: at.Span(), Taken: p.t, User: name.Decl,
							UsedAt: root.Span(), Earlier: true, Held: false, Self: false,
						}, MoveUseKey{mover: at, user: name, held: nil, earlier: true, self: false})
					}
					return false
				}
			case *hir.Ident:
				users, spans = append(users, f.c.info.Bindings[n]), append(spans, n.Span())
			}
			return true
		}
		hir.Walk(operand, visit)
		for i, user := range users {
			switch {
			case user == nil:
			case user != name:
				f.record(MoveUse{
					Moved: name.Decl, Path: place.path, MovedAt: at.Span(), Taken: p.t, User: user.Decl,
					UsedAt: spans[i], Earlier: true, Held: false, Self: false,
				}, MoveUseKey{mover: at, user: user, held: nil, earlier: true, self: false})
			case f.c.info.IsCopyable(f.c.reg, p.t):
				f.c.registerTypeParamCopiesAt(p.fun, p.at, p.t, p.seq)
			case !f.reported[operand]:
				f.reported[operand] = true
				source := strings.Split(strings.TrimRight(operand.Span().StringWithSource(0), "\n"), "\n")
				notes := make([]string, 0, len(source)+1)
				notes = append(notes, operand.Span().String()+": held here")
				for _, line := range source {
					notes = append(notes, "    "+line)
				}
				f.report(at.Span(), fmt.Sprintf("`%s` cannot be moved: "+
					"an earlier part of the same expression may point at it", place), notes)
			}
		}
	}
}

// Reports whether a value of the type holds, by value, something that may
// point at a name.
//
// That is a reference, a slice, a raw pointer, an allocator, a fun with what
// it captured, or a value of a type that is not known yet.
//
//	struct Reader { conn &mut Conn, pos Int }   -- true
//	struct Address { ip U32, port U16 }         -- false
func holdsPointer(t *types.Type) bool {
	switch k := t.Kind.(type) {
	case types.RefType, types.SliceType, types.PtrType, types.AllocatorType, types.FunType,
		types.TypeParamType, types.AssocType, types.ShapeType:
		return true
	case types.StructType:
		return slices.ContainsFunc(k.Fields, func(field types.StructField) bool { return holdsPointer(field.Type) })
	case types.UnionType:
		return slices.ContainsFunc(k.Variants, holdsPointer)
	case types.ArrayType:
		return holdsPointer(k.Elem)
	default:
		return false
	}
}

// Record a use of a name against every place moved before it, unless the used
// name got its value after that move.
//
// A name whose type holds no pointer points nowhere, so its uses are not
// recorded.
func (f *MoveFlow) recordUses(st *MoveState, user *Binding, at base.Span) {
	if !holdsPointer(user.Type) {
		return
	}
	// The moves in the order they are written, so the record does not depend
	// on the order a map hands them out in.
	movedPlaces := slices.SortedFunc(maps.Keys(st.moved), func(a, b MovePlace) int {
		return cmp.Compare(st.moved[a].Span().Start, st.moved[b].Span().Start)
	})
	for _, moved := range movedPlaces {
		if st.fresh[MoveFresh{moved: moved, name: user}] {
			continue
		}
		mover := st.moved[moved]
		f.record(MoveUse{
			Moved: moved.name.Decl, Path: moved.path, MovedAt: mover.Span(), Taken: f.c.moves[mover].t,
			User: user.Decl, UsedAt: at, Earlier: false, Held: false, Self: false,
		}, MoveUseKey{mover: mover, user: user, held: nil, earlier: false, self: false})
	}
}

// Record a use for the body being walked, once.
//
// A loop body is walked several times, and the first use of a name is the one
// a reader meets first.
func (f *MoveFlow) record(use MoveUse, key MoveUseKey) {
	if f.recorded[key] {
		return
	}
	f.recorded[key] = true
	f.c.info.MoveUses[f.body] = append(f.c.info.MoveUses[f.body], use)
}

// Reports whether a use of a place moves the place's value.
//
// That is a by-value use of a value that cannot be copied, or that a type
// param may keep from being copied.
func (f *MoveFlow) isMove(e hir.Expr) bool {
	p, pending := f.c.moves[e]
	return pending && f.c.mayBeNocopy(p.t)
}

// Report a use of a place that an earlier use moved a value out of.
//
// What was moved is the used place, a place that holds it, or a part of it:
//
//	take(pair)
//	pair.left.fd          -- error: `pair` cannot be used
//
//	take(pair.left)
//	keep(pair)            -- error: `pair` cannot be used, `pair.left` was moved
//
// A value of a type param's type is copied by the move instead, which is
// registered for the instances to answer for.
func (f *MoveFlow) reportUse(use hir.Node, used MovePlace, mover hir.Expr) {
	p := f.c.moves[mover]
	if f.c.info.IsCopyable(f.c.reg, p.t) {
		f.c.registerTypeParamCopiesAt(p.fun, p.at, p.t, p.seq)
		return
	}
	if f.reported[use] {
		return
	}
	f.reported[use] = true
	// The use that moved the value names the place it took it out of.
	moved, _, _ := f.c.findPlace(mover)
	if use == hir.Node(mover) {
		// Only a loop gets back to a move from the move itself.
		f.report(use.Span(), fmt.Sprintf("`%s` cannot be moved here: "+
			"an earlier iteration of the loop moved its value", moved), nil)
		return
	}
	notes := []string{mover.Span().String() + ": moved here"}
	for line := range strings.SplitSeq(strings.TrimRight(mover.Span().StringWithSource(0), "\n"), "\n") {
		notes = append(notes, "    "+line)
	}
	if !moved.holds(used) {
		f.report(use.Span(), fmt.Sprintf("`%s` cannot be used: the value of `%s` was moved", used, moved), notes)
		return
	}
	// A use that reaches into the moved place is reported where it names that
	// place, which is `pair.left` in `pair.left.fd`.
	at := use
	for range strings.Count(used.path, ".") - strings.Count(moved.path, ".") {
		at = base.Cast[*hir.FieldAccess](at).Subject
	}
	f.report(at.Span(), fmt.Sprintf("`%s` cannot be used: its value was moved", moved), notes)
}

// Report a diagnostic where it stands among those of the body.
//
// The walk runs once the body is checked, so what it finds would otherwise
// follow everything the checker reported about the lines after it.
func (f *MoveFlow) report(at base.Span, message string, notes []string) {
	d := base.NewDiagnostic(at, "%s", message)
	d.Notes = notes
	diags := f.c.diags
	i := len(diags)
	for i > 0 {
		later := diags[i-1].Span
		if later.Source != at.Source || later.Start <= at.Start || later.Start >= f.body.Span().End {
			break
		}
		i--
	}
	f.c.diags = slices.Insert(diags, i, *d)
}
