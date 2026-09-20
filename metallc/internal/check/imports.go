package check

import (
	"strings"
	"unicode"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// bindImports binds a module's `use` declarations into the current scope: a
// whole-module import binds the name to the module (member access resolves
// through the module's exports), a symbol import binds the local name
// straight to the exported binding, so the local name simply IS that symbol
// and nothing downstream sees an import at all.
func (c *Checker) bindImports(m *hir.Module) {
	for _, d := range m.Decls {
		imp, isImport := d.(*hir.Import)
		if !isImport {
			continue
		}
		ref, resolved := c.imports[imp]
		if !resolved {
			// Every `use` a program writes is resolved before checking, and
			// a macro may not write one, so an unresolved import here is the
			// driver handing over a tree it never resolved.
			panic(base.Errorf("import %v was never resolved", imp.Segments))
		}
		name := imp.Alias.Name
		if name == "" {
			name = imp.Segments[len(imp.Segments)-1]
		}
		if ref.Macro {
			// Every call was expanded away. The name stays bound so a
			// leftover reference reports a missing symbol rather than a
			// missing module.
			c.moduleExports[ref.Module] = nil
		}
		if ref.Symbol == "" {
			if ref.Pub {
				c.errorf(imp, "cannot re-export a module; only symbols can be re-exported")
			}
			// A module name is lowercase. A capitalized rename (`use M = a.b`)
			// is unreachable, `M.foo` would parse as a static member access.
			if isCapitalized(name) {
				c.errorf(imp, "a module imported as `%s` must not be capitalized", name)
			}
			c.bind(imp, &Binding{
				Name: name, Type: c.reg.New(imp.Origin(), types.ModuleType{Name: ref.Module}),
				Decl: imp, Mut: false, Module: c.module,
				Shape: nil,
			})
			continue
		}
		c.bindSymbolImport(m, imp, ref, name)
	}
}

// bindSymbolImport binds a `use a.b.Symbol` name straight to the imported
// symbol's own binding. `pub use` re-exports it through this module.
func (c *Checker) bindSymbolImport(m *hir.Module, imp *hir.Import, ref ImportRef, name string) {
	source, exported := c.findModuleExport(ref.Module, ref.Symbol)
	if !exported {
		c.errorf(imp, "symbol not defined in %s: %s", ref.Module, ref.Symbol)
		return
	}
	if !c.isExportVisible(ref.Module, ref.Symbol, source, m.Name) {
		c.errorf(imp, "%s::%s is not public", ref.Module, ref.Symbol)
		return
	}
	// A `pub use` re-export needs the source to be genuinely public, not
	// merely visible from here: a `_test` companion sees its subject's
	// privates and could otherwise launder one into a public re-export.
	if ref.Pub && !isDeclPub(source.Decl) {
		c.errorf(imp, "%s::%s is not public", ref.Module, ref.Symbol)
		return
	}
	if msg := buildSymbolImportMismatch(name, source.Decl); msg != "" {
		c.errorf(imp, "%s", msg)
		return
	}
	c.bind(
		imp,
		&Binding{
			Name:   name,
			Type:   source.Type,
			Decl:   source.Decl,
			Mut:    source.Mut,
			Module: c.module,
			Shape:  source.Shape,
		},
	)
	si := c.symbolImports[m.Name]
	if si == nil {
		si = map[string]bool{}
		c.symbolImports[m.Name] = si
	}
	si[name] = ref.Pub
}

// findModuleExport resolves one top-level name of a checked module. Naming a
// module the driver has not checked yet is a driver bug: modules are handed to
// CheckProgram in dependency order.
func (c *Checker) findModuleExport(module, name string) (*Binding, bool) {
	exports, checked := c.moduleExports[module]
	if !checked {
		panic(base.Errorf("module %s referenced before it was checked", module))
	}
	b, ok := exports[name]
	return b, ok
}

// isExportVisible reports whether module's top-level name is reachable from
// module `from`. A symbol import's binding is the foreign declaration (so
// construction, methods, and generics resolve on the real symbol), hence its
// own pub says nothing here: it is reachable from outside exactly when `pub
// use` re-exported it. Any other member uses its declaration's pub, with two
// carve-outs: the declaring module itself, and its "_test" companion.
func (c *Checker) isExportVisible(module, name string, b *Binding, from string) bool {
	if pub, isSymbolImport := c.symbolImports[module][name]; isSymbolImport {
		return pub
	}
	if isDeclPub(b.Decl) || from == module {
		return true
	}
	return isCompanion(from, module)
}

// checkMemberVisible reports (and diagnoses) whether a namespaced member
// (`Foo.print`, `I8.min_value`) resolved through the member table may be
// used from the module currently being checked. Members of the prelude and
// of the current module always may.
//
// span is what the diagnostic underlines, the member name alone where the
// caller has it. receiver is the type the member was reached through, which
// names the owner with its type arguments (`holder.Holder<Int>.secret`). A
// nil receiver falls back to the owner's declared name.
func (c *Checker) checkMemberVisible(span base.Span, receiver *types.Type, b *Binding) bool {
	module := c.declModule[b.Decl]
	if module == "" || module == c.module || isDeclPub(b.Decl) || isCompanion(c.module, module) {
		return true
	}
	owner := func(declared string) string {
		if receiver == nil {
			return module + "." + declared
		}
		return c.qualify(receiver)
	}
	switch d := b.Decl.(type) {
	case *hir.Fun:
		c.errorAt(span, "method %s.%s is not public", owner(d.Owner.Name), d.Name)
	case *hir.GlobalLet:
		c.errorAt(span, "%s.%s is not public", owner(d.Owner.Name), d.Name)
	default:
		c.errorAt(span, "%s::%s is not public", module, b.Name)
	}
	return false
}

// findStructModule is the module that declared the struct type (its base type
// for an instance), "" for prelude and local declarations, which no visibility
// rule applies to.
func (c *Checker) findStructModule(t *types.Type) string {
	baseType := t
	if s, _, isInstance := c.reg.InstanceArgs(t); isInstance {
		baseType = s
	}
	d, ok := c.typeDecls[baseType]
	if !ok {
		return ""
	}
	return c.declModule[d]
}

// isForeignModule reports whether module declares things the current module
// only reaches across a module boundary (no boundary within a module, from
// the prelude, or into a "_test" companion's subject).
func (c *Checker) isForeignModule(module string) bool {
	return module != "" && module != c.module && !isCompanion(c.module, module)
}

// isCompanion reports whether `from` is the "_test" companion of module
// `of`, which sees its subject's private declarations.
func isCompanion(from, of string) bool {
	subject, isTest := strings.CutSuffix(from, "_test")
	return isTest && subject == of
}

func isDeclPub(decl hir.Node) bool {
	switch d := decl.(type) {
	case *hir.Fun:
		return d.Pub
	case *hir.Struct:
		return d.Pub
	case *hir.Union:
		return d.Pub
	case *hir.Enum:
		return d.Pub
	case *hir.Shape:
		return d.Pub
	case *hir.GlobalLet:
		return d.Pub
	case *hir.EnumVariant:
		// A variant is as public as its enum. Reaching the variant required
		// resolving the enum's name, which is where visibility is enforced.
		return true
	default:
		return false
	}
}

func isCapitalized(name string) bool {
	return name != "" && unicode.IsUpper(rune(name[0]))
}

// buildSymbolImportMismatch reports a capitalization mismatch between the
// local name and the imported symbol's kind: a type must bind to a
// Capitalized name, any other symbol to a lowercase one. Returns "" when
// they match (the non-rename `use a.b.Name` always passes, the name is the
// symbol's own).
func buildSymbolImportMismatch(name string, decl hir.Node) string {
	isType := false
	switch decl.(type) {
	case *hir.Struct, *hir.Union, *hir.Enum, *hir.Shape:
		isType = true
	}
	if isType == isCapitalized(name) {
		return ""
	}
	if isType {
		return "a type imported as `" + name + "` must be capitalized"
	}
	return "a value imported as `" + name + "` must not be capitalized"
}
