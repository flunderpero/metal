package comptime

import (
	"slices"
	"strings"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/parsetree"
)

// Env maps category names (e.g. "os", "arch", "endian") to their fully
// specified key sets. Every key must be present with a true/false value.
// The special category "tag" is user-provided and not validated for unknown keys.
type Env map[string]map[string]bool

type resolver struct {
	tree   *parsetree.Tree
	env    Env
	diags  base.Diagnostics
	active map[parsetree.NodeID]bool
}

// ResolveModule deletes every `#if` inside a module that is not active.
func ResolveModule(a *parsetree.Tree, moduleID parsetree.NodeID, env Env) base.Diagnostics {
	r := &resolver{a, env, nil, make(map[parsetree.NodeID]bool)}
	r.resolveNode(moduleID)
	if len(r.diags) > 0 {
		return r.diags
	}
	r.eliminate(moduleID)
	return r.diags
}

// resolveNode evaluates CompIf conditions recursively (including nested ones).
func (r *resolver) resolveNode(id parsetree.NodeID) {
	node := r.tree.Node(id)
	if compIf, ok := node.Kind.(parsetree.CompIf); ok {
		value, valid := r.evalCond(compIf.Cond)
		if valid {
			r.active[id] = value
		}
	}
	r.tree.Walk(id, func(childID parsetree.NodeID) {
		r.resolveNode(childID)
	})
}

// eliminate removes CompIf nodes from the parse tree. For each Module/Block it
// rewrites the child list, then deletes the now-orphaned CompIf nodes.
func (r *resolver) eliminate(id parsetree.NodeID) {
	r.tree.Walk(id, r.eliminate)
	node := r.tree.Node(id)
	switch kind := node.Kind.(type) {
	case parsetree.Module:
		newDecls, toDelete := r.rewriteList(kind.Decls)
		kind.Decls = newDecls
		node.Kind = kind
		for _, did := range toDelete {
			r.tree.DeleteNode(did)
		}
	case parsetree.Block:
		newExprs, toDelete := r.rewriteList(kind.Exprs)
		kind.Exprs = newExprs
		node.Kind = kind
		for _, did := range toDelete {
			r.tree.DeleteNode(did)
		}
	}
}

// rewriteList returns (newList, toDelete). Active CompIfs have their body
// inlined into newList; the node is detached (Body set to nil) so that
// DeleteNode only removes the node + condition, not the relocated body.
// Inactive CompIfs go into toDelete as-is so DeleteNode removes the whole
// subtree.
func (r *resolver) rewriteList(ids []parsetree.NodeID) (result, toDelete []parsetree.NodeID) {
	for _, id := range ids {
		ci, ok := r.tree.Node(id).Kind.(parsetree.CompIf)
		if !ok {
			result = append(result, id)
			continue
		}
		if r.active[id] {
			inlined, moreToDelete := r.rewriteList(ci.Body)
			result = append(result, inlined...)
			toDelete = append(toDelete, moreToDelete...)
			ci.Body = nil
			r.tree.Node(id).Kind = ci
			toDelete = append(toDelete, id)
		} else {
			toDelete = append(toDelete, id)
		}
	}
	return result, toDelete
}

func (r *resolver) evalCond(id parsetree.NodeID) (value bool, valid bool) {
	node := r.tree.Node(id)
	switch kind := node.Kind.(type) {
	case parsetree.FieldAccess:
		return r.evalFieldAccess(kind, node.Span)
	case parsetree.Binary:
		return r.evalBinary(kind)
	case parsetree.Unary:
		return r.evalUnary(kind)
	default:
		r.report(node.Span, "invalid compile-time condition: expected <category>.<key>, got %T", kind)
		return false, false
	}
}

func (r *resolver) evalFieldAccess(fa parsetree.FieldAccess, span base.Span) (value bool, valid bool) {
	targetNode := r.tree.Node(fa.Target)
	ident, ok := targetNode.Kind.(parsetree.Ident)
	if !ok {
		r.report(targetNode.Span, "invalid compile-time condition: expected identifier, got %T", targetNode.Kind)
		return false, false
	}
	category := ident.Name
	key := fa.Field.Name
	catMap, catOK := r.env[category]
	if !catOK {
		r.report(span, "unknown compile-time category: %q (available: %s)", category, listAvailableCategories(r.env))
		return false, false
	}
	val, keyOK := catMap[key]
	if !keyOK {
		if category == "tag" {
			return false, true
		}
		r.report(
			fa.Field.Span,
			"unknown key %q in category %q (available: %s)",
			key,
			category,
			listAvailableKeys(catMap),
		)
		return false, false
	}
	return val, true
}

func (r *resolver) evalBinary(bin parsetree.Binary) (value bool, valid bool) {
	if bin.Op != parsetree.BinaryOpAnd && bin.Op != parsetree.BinaryOpOr {
		node := r.tree.Node(bin.LHS)
		r.report(node.Span, "invalid operator in compile-time condition: %q (only 'and' and 'or' are allowed)", bin.Op)
		return false, false
	}
	lhs, ok := r.evalCond(bin.LHS)
	if !ok {
		return false, false
	}
	rhs, ok := r.evalCond(bin.RHS)
	if !ok {
		return false, false
	}
	if bin.Op == parsetree.BinaryOpAnd {
		return lhs && rhs, true
	}
	return lhs || rhs, true
}

func (r *resolver) evalUnary(un parsetree.Unary) (value bool, valid bool) {
	if un.Op != parsetree.UnaryOpNot {
		node := r.tree.Node(un.Expr)
		r.report(node.Span, "invalid operator in compile-time condition: %q (only 'not' is allowed)", un.Op)
		return false, false
	}
	val, ok := r.evalCond(un.Expr)
	if !ok {
		return false, false
	}
	return !val, true
}

func (r *resolver) report(span base.Span, msg string, args ...any) {
	r.diags = append(r.diags, *base.NewDiagnostic(span, msg, args...))
}

func listAvailableCategories(env Env) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return strings.Join(keys, ", ")
}

func listAvailableKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return strings.Join(keys, ", ")
}
