package check

import (
	"math/big"

	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// The integers a pattern of a `when` arm takes, both ends included.
//
// A Bool counts as 0 or 1, and Lo and Hi are equal for a single value:
//
//	case 7:           -- Lo 7, Hi 7
//	case 'a'..'d':    -- Lo 97, Hi 99
//	case true:        -- Lo 1, Hi 1
type IntRange struct {
	Lo *big.Int
	Hi *big.Int
}

// Type a `when` with a subject.
//
// The subject is anything `==` compares except an enum, whose variants a
// match covers. Every pattern is a constant of the subject's type, and an
// integer subject also takes a range of them. An arm without a guard that
// repeats a pattern an earlier one took is reported. Ranges that merely
// overlap are not: the first arm that takes a value wins. `true` and `false`
// exhaust a Bool, which then takes no else. Every other type has more values
// than arms can list, so it requires one.
//
//	when c {
//	    case 'a'..='z' or '_': 1
//	    case '0'..='9': 2
//	    else: 3
//	}
//
//nolint:funlen,gocognit,gocyclo // linear rules
func (c *Checker) checkValueWhen(w *hir.ValueWhen, hint *types.Type) (*types.Type, bool) {
	subject, ok := c.check(w.Subject, nil)
	if _, isEnum := subject.Kind.(types.EnumType); ok && isEnum {
		c.errorf(w.Subject, "when expression must not be an enum, got %s: match covers its variants", subject)
		ok = false
	}
	if ok && !c.isEqComparable(subject) {
		c.errorf(w.Subject, "when expression must be a type `==` compares, got %s", subject)
		ok = false
	}
	if !ok {
		// The arms are written beside the subject and each part of one is an
		// expression of its own, so they still report what is wrong inside
		// them, with nothing to hold a pattern to.
		for _, arm := range w.Arms {
			for _, pat := range arm.Patterns {
				_, _ = c.check(pat.Lo, nil)
				if pat.Hi != nil {
					_, _ = c.check(pat.Hi, nil)
				}
			}
			c.checkMatchGuard(arm.Guard)
			_, _ = c.check(arm.Body, nil)
		}
		if w.Else != nil {
			_, _ = c.check(w.Else, nil)
		}
		return c.reg.Error, false
	}
	// seen holds what the arms without a guard took so far: the integer where
	// a pattern is one, the pattern as written for everything else.
	seen := map[string]bool{}
	var bodies []matchBody
	// A pattern in error takes no part in coverage, but every other pattern
	// and every body is still read. Nothing coverage decides is reported once
	// that has happened, because what the pattern was to cover is unknown.
	rejected := false
	for _, arm := range w.Arms {
		for _, pat := range arm.Patterns {
			// Every bound is a constant of the subject's type: the one value
			// of a plain pattern, both ends of a range. Each is read whatever
			// the other turned out to be.
			bounds := []hir.Expr{pat.Lo}
			if pat.Hi != nil {
				bounds = append(bounds, pat.Hi)
			}
			ints := make([]*big.Int, 0, len(bounds))
			for _, bound := range bounds {
				got, ok := c.check(bound, subject)
				if !ok {
					continue
				}
				if !c.isAssignable(subject, got) && !c.isAssignable(got, subject) {
					c.reportTypeMismatch(bound, "when pattern type mismatch", subject, got)
					continue
				}
				if c.resolveConstness(bound) == constNo {
					c.errorf(bound, "when pattern must be a constant")
					continue
				}
				n, out := c.foldPatternInt(bound)
				if out == foldRejected {
					continue
				}
				ints = append(ints, n)
			}
			if len(ints) < len(bounds) {
				rejected = true
				continue
			}
			lo, hi := ints[0], ints[len(ints)-1]
			key := hir.PrintMetallPattern(pat)
			_, isInt := subject.Kind.(types.IntType)
			switch {
			case pat.Hi == nil:
				// The same integer is the same pattern however it is written.
				if lo != nil {
					key = lo.String()
				}
			case !isInt:
				c.errorf(pat, "a range pattern needs an integer type, got %s", subject)
				rejected = true
				continue
			case lo == nil || hi == nil:
				// A bound this stage does not compute leaves what the range
				// holds to run time.
				lo, hi = nil, nil
			default:
				if !pat.Inclusive {
					hi = new(big.Int).Sub(hi, big.NewInt(1))
				}
				if lo.Cmp(hi) > 0 {
					c.errorf(pat, "range pattern %s holds no value", key)
					rejected = true
					continue
				}
			}
			if arm.Guard == nil {
				// A guarded arm may fall through, so it takes nothing.
				if seen[key] {
					c.errorf(pat, "duplicate when arm for %s", hir.PrintMetallPattern(pat))
					rejected = true
					continue
				}
				seen[key] = true
			}
			if lo != nil {
				c.info.PatternInts[pat] = IntRange{Lo: lo, Hi: hi}
			}
		}
		c.checkMatchGuard(arm.Guard)
		bodies = append(bodies, c.checkMatchBody(arm.Body, hint))
	}

	// A Bool pattern is keyed by the 0 or 1 it counts as, so both keys seen
	// means both values taken.
	isBool := subject == c.reg.Bool
	exhaustive := isBool && seen["0"] && seen["1"]
	switch {
	case rejected:
	case w.Else != nil && exhaustive:
		c.errorf(w, "else is not allowed in a when on Bool: true and false cover it")
		rejected = true
	case w.Else != nil, exhaustive:
		// Every value has an arm to go to.
	case isBool:
		missing := "true"
		if !seen["0"] {
			missing = "false"
		}
		c.errorf(w, "non-exhaustive when: missing %s", missing)
		rejected = true
	default:
		c.errorf(w, "non-exhaustive when on %s: an else arm is required", subject)
		rejected = true
	}
	if w.Else != nil {
		bodies = append(bodies, c.checkMatchBody(w.Else, hint))
	}

	for _, b := range bodies {
		rejected = rejected || !b.ok
	}
	if rejected {
		return c.reg.Error, false
	}
	// The arms join the way the branches of an `if` do.
	result := c.reg.Never
	for _, b := range bodies {
		joined, ok := c.unifyBranches(b.body, result, b.typ)
		if !ok {
			return c.reg.Error, false
		}
		result = joined
	}
	return result, true
}

// Work out the integer a constant pattern is, where it is one.
//
// A literal is its own value: checking it already held it to its type, a rune
// literal is its code point, and a Bool literal counts as 0 or 1. foldNum
// covers arithmetic on numbers. The integer is nil for a constant that is
// none, and for one whose value this stage does not compute, like a read of a
// module-level `let`.
func (c *Checker) foldPatternInt(e hir.Expr) (*big.Int, foldOutcome) {
	switch e := e.(type) {
	case *hir.IntLit:
		return e.Value, foldOK
	case *hir.RuneLit:
		return big.NewInt(int64(e.Value)), foldOK
	case *hir.BoolLit:
		if e.Value {
			return big.NewInt(1), foldOK
		}
		return big.NewInt(0), foldOK
	}
	n, out := c.foldNum(e)
	return n.Int, out
}
