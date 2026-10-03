package macros

import (
	"fmt"
	"strings"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/parsetree"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// Rendering `comp.type_of<T>()` macro arguments.
//
// A macro runs as a program of its own, so every argument has to be source
// text that program can evaluate on its own. A type is not a value, so
// `comp.type_of<Point>()` is rendered as the comp.Type value that DESCRIBES
// Point: its name, and a field for each field Point declares.
//
// It describes a built-in type, or one the calling module declares, and
// nothing else. Describing a type from another module or a generic instance
// means resolving names across modules and substituting type arguments,
// which is the type checker's work; doing it here would be a second copy of
// it, quietly free to disagree. That limit is deliberate and is what the
// rejections below say.

// resolveTypeOfArg renders one `comp.type_of<T>()` argument, reporting false when
// the argument is not such a call so the caller falls back to a literal.
func (e *expander) resolveTypeOfArg(moduleID parsetree.NodeID, argID parsetree.NodeID) (Arg, bool) {
	call, isCall := e.tree.Node(argID).Kind.(parsetree.Call)
	if !isCall {
		return Arg{}, false
	}
	access, isAccess := e.tree.Node(call.Callee).Kind.(parsetree.FieldAccess)
	if !isAccess || access.Field.Name != "type_of" {
		return Arg{}, false
	}
	target, isIdent := e.tree.Node(access.Target).Kind.(parsetree.Ident)
	if !isIdent {
		return Arg{}, false
	}
	imp, imported := e.resolution.ImportFor(moduleID, target.Name)
	if !imported || !imp.IsModule() {
		return Arg{}, false
	}
	if base.Cast[parsetree.Module](e.tree.Node(imp.Module).Kind).Name != "std::comp" {
		return Arg{}, false
	}
	if len(access.TypeArgs) != 1 {
		e.report(e.tree.Node(argID).Span, "comp.type_of takes exactly one type argument")
		return Arg{}, false
	}
	r := &typeRenderer{
		expander: e, moduleID: moduleID, preamble: strings.Builder{}, counter: 0, describing: map[string]bool{},
	}
	expr, ok := r.render(access.TypeArgs[0])
	if !ok {
		return Arg{}, false
	}
	return Arg{Preamble: r.preamble.String(), Expr: expr}, true
}

// typeRenderer builds one comp.Type expression, collecting the let bindings
// its `&Type` fields need somewhere to point at.
type typeRenderer struct {
	*expander
	moduleID parsetree.NodeID
	preamble strings.Builder
	counter  int
	// The declarations being described on the way down to the current type.
	// One that holds itself would be described forever.
	describing map[string]bool
}

// bind names an expression in the generated main so it can be referred to.
func (r *typeRenderer) bind(declared string, expr string) string {
	name := fmt.Sprintf("__t%d", r.counter)
	r.counter++
	fmt.Fprintf(&r.preamble, "    let %s %s = %s\n", name, declared, expr)
	return name
}

// renderRef puts a rendered type in the macro program's arena, since comp.Field
// and comp.UnionType point at their types rather than holding them.
func (r *typeRenderer) renderRef(expr string) string {
	return r.bind("&comp.Type", "@a.new("+r.bind("comp.Type", expr)+")")
}

// render describes one type, reporting at that type's own span so a field
// that cannot be described names itself instead of blaming the type that
// holds it.
func (r *typeRenderer) render(typeID parsetree.NodeID) (string, bool) {
	node := r.tree.Node(typeID)
	simple, isSimple := node.Kind.(parsetree.SimpleType)
	if !isSimple {
		switch node.Kind.(type) {
		case parsetree.QualifiedType:
			qualified := base.Cast[parsetree.QualifiedType](node.Kind)
			r.report(node.Span, "comp.type_of cannot describe %s.%s: it describes built-in types and "+
				"types the calling module declares", qualified.Module.Name, qualified.Name.Name)
		case parsetree.OptionType:
			r.report(node.Span, "comp.type_of cannot describe Option: it is a generic type")
		case parsetree.ResultType:
			r.report(node.Span, "comp.type_of cannot describe Result: it is a generic type")
		default:
			r.report(node.Span, "comp.type_of describes named types only")
		}
		return "", false
	}
	if len(simple.TypeArgs) > 0 {
		r.report(node.Span, "comp.type_of cannot describe %s: it is a generic type", simple.Name.Name)
		return "", false
	}
	if expr, isBuiltin := lookupBuiltinCompType(simple.Name.Name); isBuiltin {
		return expr, true
	}
	if r.describing[simple.Name.Name] {
		r.report(simple.Name.Span, "comp.type_of cannot describe %s: it holds itself", simple.Name.Name)
		return "", false
	}
	r.describing[simple.Name.Name] = true
	defer delete(r.describing, simple.Name.Name)
	switch decl := r.findDeclared(simple.Name.Name).(type) {
	case parsetree.Struct:
		return r.renderStruct(decl)
	case parsetree.Union:
		return r.renderUnion(decl)
	case parsetree.Enum:
		return r.renderEnum(decl)
	}
	r.report(simple.Name.Span, "comp.type_of cannot describe %s: no type of that name is declared here",
		simple.Name.Name)
	return "", false
}

func (r *typeRenderer) renderStruct(decl parsetree.Struct) (string, bool) {
	fields := make([]string, 0, len(decl.Fields))
	for _, fieldID := range decl.Fields {
		field := base.Cast[parsetree.StructField](r.tree.Node(fieldID).Kind)
		typ, ok := r.render(field.Type)
		if !ok {
			return "", false
		}
		fields = append(fields, fmt.Sprintf("comp.Field(%q, %s, false)", field.Name.Name, r.renderRef(typ)))
	}
	return fmt.Sprintf("comp.StructType(%q, [%s][..])", decl.Name.Name, strings.Join(fields, ", ")), true
}

func (r *typeRenderer) renderUnion(decl parsetree.Union) (string, bool) {
	variants := make([]string, 0, len(decl.Variants))
	for _, variantID := range decl.Variants {
		typ, ok := r.render(variantID)
		if !ok {
			return "", false
		}
		variants = append(variants, r.renderRef(typ))
	}
	return fmt.Sprintf("comp.UnionType(%q, [%s][..])", decl.Name.Name, strings.Join(variants, ", ")), true
}

func (r *typeRenderer) renderEnum(decl parsetree.Enum) (string, bool) {
	backing, ok := r.render(decl.Backing)
	if !ok {
		return "", false
	}
	variants := make([]string, 0, len(decl.Variants))
	for _, variantID := range decl.Variants {
		name := base.Cast[parsetree.EnumVariant](r.tree.Node(variantID).Kind).Name.Name
		variants = append(variants, fmt.Sprintf("comp.EnumVariant(%q)", name))
	}
	// An open root declares no variants of its own, and a bare `[]` has no
	// element type to infer, so it is named instead.
	list := fmt.Sprintf("[%s][..]", strings.Join(variants, ", "))
	if len(variants) == 0 {
		list = r.bind("[]comp.EnumVariant", "[]")
	}
	return fmt.Sprintf("comp.EnumType(%q, %s, %s)", decl.Name.Name, r.renderRef(backing), list), true
}

// findDeclared finds the type of that name the calling module declares, nil when
// it declares none.
func (r *typeRenderer) findDeclared(name string) parsetree.Kind {
	mod := base.Cast[parsetree.Module](r.tree.Node(r.moduleID).Kind)
	for _, declID := range mod.Decls {
		switch decl := r.tree.Node(declID).Kind.(type) {
		case parsetree.Struct:
			if decl.Name.Name == name {
				return decl
			}
		case parsetree.Union:
			if decl.Name.Name == name {
				return decl
			}
		case parsetree.Enum:
			if decl.Name.Name == name {
				return decl
			}
		}
	}
	return nil
}

// lookupBuiltinCompType is the comp.Type of a built-in type, taken from the type
// system's own table so the two cannot drift apart.
func lookupBuiltinCompType(name string) (string, bool) {
	switch name {
	case "Bool":
		return "comp.BoolType()", true
	case "Str":
		return "comp.StrType()", true
	case "void":
		return "comp.VoidType()", true
	case "never":
		return "comp.NeverType()", true
	}
	t, isBuiltin := types.NewRegistry().Builtin(name)
	if !isBuiltin {
		return "", false
	}
	switch kind := t.Kind.(type) {
	case types.IntType:
		return fmt.Sprintf("comp.IntType(%q, %t, %d)", kind.Name, kind.Signed, kind.Bits), true
	case types.FloatType:
		return fmt.Sprintf("comp.FloatType(%q, %d)", kind.Name, kind.Bits), true
	}
	return "", false
}
