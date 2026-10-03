package check

import (
	"slices"
	"strconv"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// CheckedMatch is the checker's verdict on one union or enum match,
// everything MIR lowering needs to build the dispatch: which variants each
// arm covers and what every binding means. Nothing downstream re-derives
// match rules.
type CheckedMatch struct {
	// ByRef is true when the subject is `&U`/`&mut U`: every binding takes
	// the address of the matched storage instead of copying out of it.
	ByRef bool
	// Enum is the matched enum type when the subject is an enum (or a
	// reference to one), nil for a union match.
	Enum *types.Type
	// Arms parallels the match's arms.
	Arms []CheckedMatchArm
	// Else is present exactly when the match has an else arm.
	Else *CheckedMatchElse
}

// CheckedMatchArm is one checked arm. Tags holds one entry per pattern of a
// union match, in pattern order (several entries for an or-pattern).
type CheckedMatchArm struct {
	Tags []CheckedUnionTag
	// Variants holds, for an enum match, every variant the arm's patterns
	// cover, subset patterns expanded to the whole subset (Tags stays empty).
	// Identities instead of discriminants because open-pool tags are assigned
	// after body checking, so MIR lowering reads the final tags off these.
	Variants []EnumVariantRef
	// Binding is the arm's binding, nil if the arm binds nothing. Its Decl
	// is the arm's body block, the key MIR lowering registers the local
	// under. A single-pattern arm binds the variant payload (for an enum:
	// the enum value, narrowed to the pattern's subset). An or-pattern
	// binds the whole subject (BindsSubject).
	Binding      *Binding
	BindsSubject bool
}

// CheckedUnionTag is one pattern of a union match: the union variant it
// dispatches to and, when that variant is an enum, the enum variants the
// pattern accepts inside it.
//
// `case Str s` takes its variant whatever it holds and leaves Variants empty.
// `case Color.red` names a single variant of an enum component and lists it,
// so the arm runs only when the payload's discriminant is red's. `case IOErr`
// on an open enum component lists every variant of the subset. Identities
// instead of discriminants because open-pool tags are assigned after body
// checking, so MIR lowering reads the final tags off these.
type CheckedUnionTag struct {
	// Variant is the union variant by type, not by where it sits in the
	// declaration: an instance can substitute two variants to one type and
	// keep only the first, so the place is a fact about the instance and
	// lowering is the first to have one.
	Variant *types.Type
	// Variants are the enum variants accepted inside Variant, empty unless
	// it is an enum.
	Variants []EnumVariantRef
}

// CheckedMatchElse is the checked else arm. Its binding takes the whole
// subject, or the payload of the single variant the arms left uncovered
// (then BindsSubject is false and the binding's type is that variant).
type CheckedMatchElse struct {
	Binding      *Binding
	BindsSubject bool
}

// checkMatch types a match on a union or enum, or a reference to one.
// Matching through `&U`/`&mut U` dispatches on U and switches bindings to
// references. Arms without a guard build coverage. An exhaustive match
// reports a redundant else, a non-exhaustive one requires it. Arm bodies
// check in a child scope with the binding bound, unify like if branches
// (never-typed arms drop out), and receive the context's type hint.
func (c *Checker) checkMatch(m *hir.Match, hint *types.Type) (*types.Type, bool) { //nolint:funlen,gocognit // linear
	subject, ok := c.check(m.Subject, nil)
	if !ok || !c.checkNocopyTemporary(m.Subject) {
		return c.checkMatchBodiesAlone(m)
	}
	matched := subject
	var refMut *bool
	if ref, isRef := subject.Kind.(types.RefType); isRef {
		matched = ref.Elem
		mut := ref.Mut
		refMut = &mut
	}
	if enum, isEnum := matched.Kind.(types.EnumType); isEnum {
		return c.checkEnumMatch(m, matched, enum, refMut, hint)
	}
	union, isUnion := matched.Kind.(types.UnionType)
	if !isUnion {
		c.errorf(m.Subject, "match expression must be a union or enum type, got %s", subject)
		return c.checkMatchBodiesAlone(m)
	}
	if len(union.Variants) == 0 {
		// A generic union instance is completed at instantiation (M3), so
		// until then its variants are unknown here.
		_, _ = c.unsupported(m, "match on generic unions")
		return c.checkMatchBodiesAlone(m)
	}
	if len(m.Arms) == 0 && m.Else == nil {
		c.errorf(m, "match requires at least one arm")
		return c.reg.Error, false
	}

	// covered[i] is the set of coverage keys seen for union variant i: "" for
	// a whole non-enum variant, one buildVariantKey per covered enum variant
	// for an enum component, and "*" for a whole-variant arm that catches an
	// open enum (see isVariantCovered).
	covered := make([]map[string]bool, len(union.Variants))
	for i := range covered {
		covered[i] = map[string]bool{}
	}
	info := &CheckedMatch{ByRef: refMut != nil, Enum: nil, Arms: make([]CheckedMatchArm, len(m.Arms)), Else: nil}
	var bodies []matchBody
	// An arm whose pattern is in error takes no part in coverage and binds
	// nothing, but it is still written here, so its body is checked like every
	// other. Nothing coverage decides is reported once that has happened,
	// because what a pattern was to cover is unknown.
	rejected := false
	for i, arm := range m.Arms {
		tags := make([]CheckedUnionTag, 0, len(arm.Patterns))
		var firstVariant *types.Type
		armOK := true
		for pi, pat := range arm.Patterns {
			tag, keys, variant, patOK, isVariant := c.resolveUnionArmTag(pat, union)
			if patOK && !isVariant {
				// A variant that could not be read stands for whatever was
				// meant of it, so the pattern is reported only when it is
				// none of the variants even at that: `&Nope` is a reference
				// however `Nope` turns out, and `Str` is not one.
				matches := func(v *types.Type) bool { return c.isSameType(variant, v) }
				if !slices.ContainsFunc(union.Variants, matches) {
					c.errorf(pat, "type %s is not a variant of %s", variant, matched)
				}
			}
			if !patOK || !isVariant {
				armOK = false
				break
			}
			if arm.Guard == nil {
				// A pattern that covers nothing new repeats an earlier arm.
				pos := slices.Index(union.Variants, tag.Variant)
				fresh := false
				for _, k := range keys {
					if !covered[pos][k] {
						covered[pos][k] = true
						fresh = true
					}
				}
				if !fresh {
					c.errorf(pat, "duplicate match arm for variant %s", tag.Variant)
					armOK = false
					break
				}
			}
			tags = append(tags, tag)
			if pi == 0 {
				firstVariant = variant
			}
		}
		info.Arms[i] = CheckedMatchArm{Tags: tags, Variants: nil, Binding: nil, BindsSubject: false}
		if arm.Binding.Name != "" {
			bindType := c.reg.Error
			if armOK {
				// One pattern binds that variant, an or-pattern binds the whole
				// subject.
				bindBase := firstVariant
				if len(arm.Patterns) > 1 {
					bindBase = matched
					info.Arms[i].BindsSubject = true
				}
				var bindOK bool
				bindType, bindOK = c.resolveMatchBindingType(arm.Patterns[0], bindBase, arm.Ref, arm.Mut, refMut)
				if !bindOK {
					bindType, armOK = c.reg.Error, false
				} else {
					c.checkPayloadCopy(arm.Binding.Span, m.Subject, bindType)
				}
			}
			info.Arms[i].Binding = &Binding{
				Name:   arm.Binding.Name,
				Type:   bindType,
				Decl:   arm.Body,
				Mut:    false,
				Module: c.module,
				Shape:  nil,
			}
		}
		rejected = rejected || !armOK
		c.enterScope()
		if info.Arms[i].Binding != nil {
			c.bind(arm.Body, info.Arms[i].Binding)
		}
		c.checkMatchGuard(arm.Guard)
		bodies = append(bodies, c.checkMatchBody(arm.Body, hint))
		c.leaveScope()
	}

	uncovered := make([]int, 0, len(union.Variants))
	for tag, keys := range covered {
		if !isVariantCovered(keys, union.Variants[tag]) {
			uncovered = append(uncovered, tag)
		}
	}
	// A variant that could not be read where the union was declared is
	// uncovered by every match, because no pattern can name it. Reporting it
	// would only repeat the declaration's own message, so what is missing is
	// the first variant that resolved and no arm took.
	missing := -1
	for _, tag := range uncovered {
		if !holdsError(union.Variants[tag]) {
			missing = tag
			break
		}
	}
	if m.Else == nil {
		if missing >= 0 && !rejected {
			c.errorf(m, "non-exhaustive match: missing variant %s", union.Variants[missing])
			rejected = true
		}
	} else {
		// An else over an already-exhaustive match is redundant.
		if len(uncovered) == 0 && !rejected {
			c.errorf(m, "else is not allowed in a match on %s; it is exhaustive", matched)
			rejected = true
		}
		info.Else = &CheckedMatchElse{Binding: nil, BindsSubject: false}
		if m.Else.Binding.Name != "" {
			bindBase := matched
			info.Else.BindsSubject = true
			if len(uncovered) == 1 && !rejected {
				bindBase = union.Variants[uncovered[0]]
				info.Else.BindsSubject = false
			}
			bindType, bindOK := c.resolveMatchBindingType(m, bindBase, m.Else.Ref, m.Else.Mut, refMut)
			switch {
			case !bindOK:
				bindType, rejected = c.reg.Error, true
			case !rejected:
				// Once an arm is in error, which variants are left uncovered
				// is unknown, and so is what the binding takes.
				c.checkPayloadCopy(m.Else.Binding.Span, m.Subject, bindType)
			}
			info.Else.Binding = &Binding{
				Name:   m.Else.Binding.Name,
				Type:   bindType,
				Decl:   m.Else.Body,
				Mut:    false,
				Module: c.module,
				Shape:  nil,
			}
		}
		c.enterScope()
		if info.Else.Binding != nil {
			c.bind(m.Else.Body, info.Else.Binding)
		}
		bodies = append(bodies, c.checkMatchBody(m.Else.Body, hint))
		c.leaveScope()
	}

	if rejected {
		return c.reg.Error, false
	}
	c.info.MatchArms[m] = info
	return c.unifyMatchBodies(bodies)
}

// checkMatchBodiesAlone checks the arms of a match whose subject offers
// nothing to dispatch on, and types the match.
//
// The arms are written beside the subject and every body is an expression of
// its own, so they still report what is wrong inside them, exactly as the
// branches of an `if` with a broken condition do. Each binding takes the error
// type, so a read of one hands that on instead of reporting an unknown name.
func (c *Checker) checkMatchBodiesAlone(m *hir.Match) (*types.Type, bool) {
	for _, arm := range m.Arms {
		c.enterScope()
		if arm.Binding.Name != "" {
			c.bind(arm.Body, &Binding{
				Name: arm.Binding.Name, Type: c.reg.Error, Decl: arm.Body, Mut: false, Module: c.module,
				Shape: nil,
			})
		}
		c.checkMatchGuard(arm.Guard)
		c.checkMatchBody(arm.Body, nil)
		c.leaveScope()
	}
	if m.Else != nil {
		c.enterScope()
		if m.Else.Binding.Name != "" {
			c.bind(m.Else.Body, &Binding{
				Name: m.Else.Binding.Name, Type: c.reg.Error, Decl: m.Else.Body, Mut: false, Module: c.module,
				Shape: nil,
			})
		}
		c.checkMatchBody(m.Else.Body, nil)
		c.leaveScope()
	}
	return c.reg.Error, false
}

// checkMatchGuard types an arm's optional guard condition.
func (c *Checker) checkMatchGuard(guard hir.Expr) {
	if guard == nil {
		return
	}
	got, ok := c.check(guard, c.reg.Bool)
	if ok && !c.isAssignable(c.reg.Bool, got) {
		c.errorf(guard, "guard condition must be Bool, got %s", got)
	}
}

// checkMatchBody types one arm (or else) body and pairs it with its verdict
// for the final unification over all bodies. The caller has opened the scope
// the arm's binding lives in, and the body opens one inside it.
func (c *Checker) checkMatchBody(body *hir.Block, hint *types.Type) matchBody {
	t, ok := c.check(body, hint)
	return matchBody{body: body, typ: t, ok: ok}
}

// resolveUnionArmTag resolves one union match-arm pattern. tag names the union
// variant the pattern dispatches to and the enum variants it accepts inside
// it. keys is what the pattern covers within that variant: [""] for a
// non-enum variant, the qualified enum variant names for an enum, plus "*"
// when a whole-variant pattern catches an open enum. bindBase is the type the
// arm's binding takes, the pattern's own type even when the pattern is not a
// variant, so the caller can name it. ok is false when the pattern itself has
// an error, already reported. isVariant is false, with no diagnostic reported,
// when the pattern is neither a variant of the union nor a variant or subset
// of an enum variant.
func (c *Checker) resolveUnionArmTag(
	pat hir.TypeExpr, union types.UnionType,
) (tag CheckedUnionTag, keys []string, bindBase *types.Type, ok bool, isVariant bool) {
	patType, ok := c.resolveType(pat)
	if !ok {
		return CheckedUnionTag{}, nil, patType, false, false
	}
	if ref, isVariantRef := c.info.EnumVariantRefs[pat]; isVariantRef {
		// `case Color.red` / `case IOErr.not_found`: one variant of an enum
		// component, matched directly or through its open root.
		patEnum := base.Cast[types.EnumType](patType.Kind)
		for _, v := range union.Variants {
			if patType == v || patEnum.Root == v {
				key := buildVariantKey(patType, ref.Variant)
				return CheckedUnionTag{Variant: v, Variants: []EnumVariantRef{ref}}, []string{key}, patType, true, true
			}
		}
		return CheckedUnionTag{}, nil, patType, true, false
	}
	for _, v := range union.Variants {
		if patType == v {
			return CheckedUnionTag{Variant: v, Variants: nil}, buildWholeVariantKeys(patType), patType, true, true
		}
	}
	// A bare subset of an open enum component: `case IOErr io`.
	if patEnum, isEnum := patType.Kind.(types.EnumType); isEnum {
		for _, v := range union.Variants {
			if patEnum.Root == v {
				refs := make([]EnumVariantRef, len(patEnum.Variants))
				keys := make([]string, len(patEnum.Variants))
				for j := range patEnum.Variants {
					refs[j] = EnumVariantRef{Enum: patType, Variant: j}
					keys[j] = buildVariantKey(patType, j)
				}
				return CheckedUnionTag{Variant: v, Variants: refs}, keys, patType, true, true
			}
		}
	}
	return CheckedUnionTag{}, nil, patType, true, false
}

// buildWholeVariantKeys is the coverage-key set a whole-variant arm covers: "" for
// a non-enum variant, every qualified variant name for an enum, plus "*" when
// the enum is open (the catch that makes an open enum exhaustive).
func buildWholeVariantKeys(variant *types.Type) []string {
	enum, isEnum := variant.Kind.(types.EnumType)
	if !isEnum {
		return []string{""}
	}
	keys := make([]string, 0, len(enum.Variants)+1)
	for i := range enum.Variants {
		keys = append(keys, buildVariantKey(variant, i))
	}
	if enum.IsOpen {
		keys = append(keys, "*")
	}
	return keys
}

// isVariantCovered reports whether the keys seen for a union variant exhaust
// it: "" for a non-enum variant, every variant name for a closed enum, or "*"
// (which only a whole-variant arm contributes) for an open enum, whose
// members no match can enumerate.
func isVariantCovered(keys map[string]bool, variant *types.Type) bool {
	enum, isEnum := variant.Kind.(types.EnumType)
	if !isEnum {
		return keys[""]
	}
	if enum.IsOpen {
		return keys["*"]
	}
	for i := range enum.Variants {
		if !keys[buildVariantKey(variant, i)] {
			return false
		}
	}
	return true
}

// buildVariantKey identifies one enum variant for coverage. Two subsets of one
// open root may be declared under the same name in different modules, so it is
// the enum's identity, not its name, that tells their variants apart.
func buildVariantKey(enum *types.Type, variant int) string {
	return strconv.FormatUint(enum.ID, 10) + "." + strconv.Itoa(variant)
}

// matchBody pairs one checked arm (or else) body with its verdict, for the
// final unification over all bodies.
type matchBody struct {
	body hir.Node
	typ  *types.Type
	ok   bool
}

// unifyMatchBodies joins the body types of a match: diverging (never) bodies
// drop out, the rest must agree like if branches, and that shared type is the
// match's type (never when every body diverges).
func (c *Checker) unifyMatchBodies(bodies []matchBody) (*types.Type, bool) {
	var result *types.Type
	rejected := false
	for _, ab := range bodies {
		if !ab.ok {
			rejected = true
			continue
		}
		if isNever(ab.typ) {
			continue
		}
		switch {
		case result == nil:
			result = ab.typ
		case c.isAssignable(result, ab.typ):
		case c.isAssignable(ab.typ, result):
			result = ab.typ
		default:
			c.reportTypeMismatch(ab.body, "match arm type mismatch", result, ab.typ)
			return c.reg.Error, false
		}
	}
	if rejected {
		// One arm in error leaves the match without a type, whatever the
		// others produced.
		return c.reg.Error, false
	}
	if result == nil {
		return c.reg.Never, true
	}
	return result, true
}

// checkEnumMatch types a match on an enum (or a reference to one). Patterns
// are variant references (`Color.red`) and, on an open enum, whole subsets
// (`case IOErr`), which cover every variant of the subset. Coverage is
// tracked per variant across the family, and a guarded arm covers nothing. A
// closed enum must be exhaustive and reports a redundant else, an open enum
// always requires an else. Bindings take the enum value itself: the pattern's
// type for a single pattern (narrowed to a subset), the matched type for an
// or-pattern or else.
func (c *Checker) checkEnumMatch( //nolint:funlen,gocognit,gocyclo // linear rules
	m *hir.Match, matched *types.Type, enum types.EnumType, refMut *bool, hint *types.Type,
) (*types.Type, bool) {
	if len(m.Arms) == 0 && m.Else == nil {
		c.errorf(m, "match requires at least one arm")
		return c.reg.Error, false
	}
	info := &CheckedMatch{ByRef: refMut != nil, Enum: matched, Arms: make([]CheckedMatchArm, len(m.Arms)), Else: nil}
	covered := map[string]bool{}
	var bodies []matchBody
	// An arm whose pattern is in error takes no part in coverage and binds
	// nothing, but it is still written here, so its body is checked like every
	// other. Nothing coverage decides is reported once that has happened,
	// because what a pattern was to cover is unknown.
	rejected := false
	for i, arm := range m.Arms {
		var refs []EnumVariantRef
		var keys []string
		var firstPatType *types.Type
		armOK := true
		for pi, pat := range arm.Patterns {
			patType, patOK := c.resolveType(pat)
			if !patOK {
				armOK = false
				break
			}
			patEnum, isEnum := patType.Kind.(types.EnumType)
			if !isEnum {
				c.errorf(pat, "%s is not an enum variant or subset of %s", patType, matched)
				armOK = false
				break
			}
			if ref, isVariant := c.info.EnumVariantRefs[pat]; isVariant {
				inFamily := patType == matched
				if enum.IsOpen {
					inFamily = patEnum.Root == matched
				}
				if !inFamily {
					c.errorf(pat, "%s.%s is not a variant of %s", patType, patEnum.Variants[ref.Variant].Name, matched)
					armOK = false
					break
				}
				refs = append(refs, ref)
				keys = append(keys, buildVariantKey(patType, ref.Variant))
			} else {
				if !enum.IsOpen || patEnum.Root != matched {
					c.errorf(pat, "%s is not a subset of %s", patType, matched)
					armOK = false
					break
				}
				for vi := range patEnum.Variants {
					refs = append(refs, EnumVariantRef{Enum: patType, Variant: vi})
					keys = append(keys, buildVariantKey(patType, vi))
				}
			}
			if pi == 0 {
				firstPatType = patType
			}
		}
		seen := map[string]bool{}
		for i, k := range keys {
			if seen[k] {
				// keys[i] identifies the variant, refs[i] is how to name it.
				dup := base.Cast[types.EnumType](refs[i].Enum.Kind)
				c.errorf(arm.Patterns[0], "duplicate variant %s.%s in or-pattern",
					dup.Name, dup.Variants[refs[i].Variant].Name)
				armOK = false
				break
			}
			seen[k] = true
		}
		if armOK && arm.Guard == nil {
			// A guarded arm may fall through, so it covers nothing.
			fresh := false
			for _, k := range keys {
				if !covered[k] {
					covered[k] = true
					fresh = true
				}
			}
			if !fresh {
				c.errorf(arm.Patterns[0], "unreachable match arm: all variants already covered")
				armOK = false
			}
		}
		info.Arms[i] = CheckedMatchArm{Tags: nil, Variants: refs, Binding: nil, BindsSubject: false}
		if arm.Binding.Name != "" {
			bindType := c.reg.Error
			if armOK {
				bindBase := firstPatType
				if len(arm.Patterns) > 1 {
					bindBase = matched
					info.Arms[i].BindsSubject = true
				}
				var bindOK bool
				bindType, bindOK = c.resolveMatchBindingType(arm.Patterns[0], bindBase, arm.Ref, arm.Mut, refMut)
				if !bindOK {
					bindType, armOK = c.reg.Error, false
				}
			}
			info.Arms[i].Binding = &Binding{
				Name:   arm.Binding.Name,
				Type:   bindType,
				Decl:   arm.Body,
				Mut:    false,
				Module: c.module,
				Shape:  nil,
			}
		}
		rejected = rejected || !armOK
		c.enterScope()
		if info.Arms[i].Binding != nil {
			c.bind(arm.Body, info.Arms[i].Binding)
		}
		c.checkMatchGuard(arm.Guard)
		bodies = append(bodies, c.checkMatchBody(arm.Body, hint))
		c.leaveScope()
	}

	missing := ""
	if !enum.IsOpen {
		for i, v := range enum.Variants {
			if !covered[buildVariantKey(matched, i)] {
				missing = v.Name
				break
			}
		}
	}
	if m.Else == nil {
		switch {
		case rejected:
		case enum.IsOpen:
			c.errorf(m, "non-exhaustive match on open enum %s: an else arm is required", matched)
			rejected = true
		case missing != "":
			c.errorf(m, "non-exhaustive match: missing variant %s.%s", matched, missing)
			rejected = true
		}
	} else {
		if !enum.IsOpen && missing == "" && !rejected {
			c.errorf(m, "else is not allowed in a match on closed enum %s; it is exhaustive", matched)
			rejected = true
		}
		info.Else = &CheckedMatchElse{Binding: nil, BindsSubject: false}
		if m.Else.Binding.Name != "" {
			bindType, bindOK := c.resolveMatchBindingType(m, matched, m.Else.Ref, m.Else.Mut, refMut)
			if !bindOK {
				bindType, rejected = c.reg.Error, true
			}
			info.Else.BindsSubject = true
			info.Else.Binding = &Binding{
				Name:   m.Else.Binding.Name,
				Type:   bindType,
				Decl:   m.Else.Body,
				Mut:    false,
				Module: c.module,
				Shape:  nil,
			}
		}
		c.enterScope()
		if info.Else.Binding != nil {
			c.bind(m.Else.Body, info.Else.Binding)
		}
		bodies = append(bodies, c.checkMatchBody(m.Else.Body, hint))
		c.leaveScope()
	}

	if rejected {
		return c.reg.Error, false
	}
	c.info.MatchArms[m] = info
	return c.unifyMatchBodies(bodies)
}

// resolveMatchBindingType computes the type a match arm or else binding takes,
// given the variant (or whole-subject) type and the binding's `&`/`&mut`
// markers. A reference subject requires reference bindings, a value subject
// forbids them, and a `&mut` binding requires a `&mut` subject (a `&`
// binding may coerce down from `&mut`). refMut is nil for a value subject,
// else points at the subject reference's mutability. Returns ok=false after
// reporting on a rule violation.
func (c *Checker) resolveMatchBindingType(
	at hir.Node, bindBase *types.Type, bindRef bool, bindMut bool, refMut *bool,
) (*types.Type, bool) {
	if refMut == nil {
		if bindRef {
			c.errorf(at, "cannot bind a reference here: the matched value is not a reference; "+
				"match on `&value` to bind references")
			return nil, false
		}
		return bindBase, true
	}
	if !bindRef {
		c.errorf(at, "the matched value is a reference; bind with `&` or `&mut`, not by value")
		return nil, false
	}
	if bindMut && !*refMut {
		c.errorf(at, "cannot take a `&mut` binding from a `&` value")
		return nil, false
	}
	return c.reg.Ref(bindBase, bindMut, at.Origin()), true
}
