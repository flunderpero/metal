package check

import (
	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// This file checks `export <c_name> = <fun>`, which gives one Metall function
// a second, unmangled symbol so a C or JavaScript host can call it. The
// export crosses the C ABI, so only the types C has a primitive for may
// appear in the signature, and the name must be one the host can bind.

// Export is one checked `export` declaration: the symbol the host sees and
// the function behind it.
type Export struct {
	Name string
	// NameSpan is where the exported symbol is written in the source.
	NameSpan base.Span
	Fun      *hir.Fun
	Type     *types.Type
}

// checkExport verifies one export declaration and records it.
//
// Only the main module may export: the symbol is global to the linked
// program, so a library module claiming one would make two programs that
// both use it unlinkable. The target must be an ordinary, non-generic Metall
// function declared right here, because there has to be exactly one body to
// point the symbol at.
func (c *Checker) checkExport(d *hir.Export) { //nolint:funlen // one linear rule per line
	// The target names a declaration rather than producing a value, so it is
	// resolved here instead of going through the expression rules. It is read
	// before the rules about the export's NAME, so what is written in it is
	// reported however those turn out.
	ident, isIdent := d.Target.(*hir.Ident)
	var target *Binding
	if !isIdent {
		// Anything but a name is an ordinary expression and reports for
		// itself, whatever the export makes of it below.
		_, _ = c.check(d.Target, nil)
	} else if b, bound := c.scope.lookup(ident.Name); bound {
		target = b
		c.info.Bindings[ident] = b
		c.info.Types[ident] = b.Type
	} else {
		c.errorf(d.Target, "symbol not defined: %s", ident.Name)
		c.info.Types[ident] = c.reg.Error
	}
	if !c.mainModule {
		c.errorAt(d.Name.Span, "export is only allowed in the main module")
		return
	}
	// The wasm linker emits `main` and `memory` exports of its own, so a
	// user export of either name produces a module that cannot instantiate.
	// Reserved on every target, so an export stays portable.
	if d.Name.Name == "main" || d.Name.Name == "memory" {
		c.errorAt(d.Name.Span,
			"export name %q is reserved because it collides with the wasm module's built-in exports", d.Name)
		return
	}
	for i, prev := range c.info.Exports {
		if prev.Name != d.Name.Name {
			continue
		}
		// Both spellings are equally to blame, so both are reported, the
		// first one only once however many times it is repeated.
		if !c.reportedExports[i] {
			c.reportedExports[i] = true
			c.errorAt(prev.NameSpan, "export name already used: %s", d.Name)
		}
		c.errorAt(d.Name.Span, "export name already used: %s", d.Name)
		return
	}
	if !isIdent {
		c.errorf(d.Target, "export target must be a function")
		return
	}
	if target == nil {
		return
	}
	fun, targetIsFun := target.Decl.(*hir.Fun)
	if !targetIsFun {
		c.errorf(d.Target, "export target must be a function")
		return
	}
	if fun.Builtin || fun.Extern {
		c.errorf(d.Target, "cannot export a builtin or extern function")
		return
	}
	if c.declModule[fun] != c.module {
		c.errorf(d.Target, "export target must be declared in the current main module")
		return
	}
	if c.isGenericFun(fun) {
		c.errorf(d.Target, "cannot export a generic function")
		return
	}
	sig := base.Cast[types.FunType](target.Type.Kind)
	// A type that could not be read at all was reported where it was written,
	// and whether C can take it is about that type. Every other position in
	// the signature names a type of its own and is still checked, including
	// one that carries an unknown part: whether `Box<Nope>` is a primitive C
	// type is settled by Box.
	for i, p := range sig.Params {
		if !isError(p) && !isExportableToC(p, false) {
			c.errorf(fun.Params[i], "parameter type '%s' is not exportable to C", types.Display(p))
			return
		}
	}
	if !isError(sig.Return) && !isExportableToC(sig.Return, true) {
		c.errorf(fun.Return, "return type '%s' is not exportable to C", types.Display(sig.Return))
		return
	}
	c.info.Exports = append(
		c.info.Exports,
		Export{Name: d.Name.Name, NameSpan: d.Name.Span, Fun: fun, Type: target.Type},
	)
}

// isExportableToC reports whether a type maps onto a primitive C type.
//
// Aggregates are out because Metall has no portable by-value C ABI for them.
// void stands for "no value" in return position, which C has, but there is
// no C parameter of that type.
func isExportableToC(t *types.Type, asReturn bool) bool {
	switch t.Kind.(type) {
	case types.IntType, types.FloatType, types.BoolType:
		return true
	case types.VoidType:
		return asReturn
	default:
		return false
	}
}
