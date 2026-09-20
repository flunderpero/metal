// Package macros expands macro calls on the parse tree, before HIR lowering.
//
// A macro is an ordinary Metall function that writes source text into a
// `&mut StrWriter`. Its module's name ends in `_macro`, which is what makes
// a call to it a macro call:
//
//	use local.greet_macro
//
//	greet_macro.apply(3)          -- expands where it stands
//
// Expansion compiles the macro module together with a generated `main` that
// calls the macro function and prints what it wrote, runs that program, and
// parses its output as declarations in place of the call. The compile-and-run
// step is the driver's (Expander), so this package never depends on the
// compiler.
package macros

import (
	"fmt"
	"strings"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/modules"
	"github.com/flunderpero/metall/metallc/internal/parsetree"
	"github.com/flunderpero/metall/metallc/internal/token"
)

// Expander compiles and runs one generated macro program and returns what it
// printed.
type Expander func(source string) (output string, err error)

// IsMacroModule reports whether a canonical module name names a macro module.
func IsMacroModule(moduleName string) bool {
	parts := strings.Split(moduleName, "::")
	return strings.HasSuffix(parts[len(parts)-1], "_macro")
}

// Arg is one rendered macro argument: the expression to pass, plus any let
// bindings the generated main must run first.
type Arg struct {
	Preamble string
	Expr     string
}

// Expand rewrites every macro call in the given modules, in place.
//
// A call at module level must be a macro call (nothing else may stand there);
// inside a block a non-macro call is an ordinary statement and stays. The
// tree is mutated rather than rebuilt because the expansion only ever adds
// nodes and swaps one node's declaration list, and every consumer reads the
// tree through the same node ids.
func Expand(
	tree *parsetree.Tree, resolution *modules.ModuleResolution, moduleIDs []parsetree.NodeID, run Expander,
) base.Diagnostics {
	e := &expander{tree: tree, resolution: resolution, run: run, diags: nil}
	for _, moduleID := range moduleIDs {
		e.expandModule(moduleID)
	}
	return e.diags
}

type expander struct {
	tree       *parsetree.Tree
	resolution *modules.ModuleResolution
	run        Expander
	diags      base.Diagnostics
}

func (e *expander) report(span base.Span, msg string, args ...any) {
	e.diags = append(e.diags, *base.NewDiagnostic(span, msg, args...))
}

// expandModule expands the module's top-level macro calls and then walks every
// function body for macro calls in statement position.
func (e *expander) expandModule(moduleID parsetree.NodeID) {
	node := e.tree.Node(moduleID)
	mod := base.Cast[parsetree.Module](node.Kind)
	if IsMacroModule(mod.Name) && !e.hasMacroFun(mod) {
		e.report(node.Span, "macro modules must contain at least one macro function")
		return
	}
	decls := make([]parsetree.NodeID, 0, len(mod.Decls))
	for _, declID := range mod.Decls {
		declNode := e.tree.Node(declID)
		call, isCall := declNode.Kind.(parsetree.Call)
		if !isCall {
			// A macro invocation is written like a call and reads like any
			// other statement, so the parser takes a statement wherever one
			// could begin a macro name. Anything left standing here that is
			// not a declaration is a statement outside a function.
			if isModuleDecl(declNode.Kind) {
				decls = append(decls, declID)
			} else {
				e.report(declNode.Span, "only macro calls are allowed at the top level")
			}
			continue
		}
		macroModuleID, isMacro := e.resolveMacroCall(moduleID, call)
		if !isMacro {
			e.report(declNode.Span, "only macro calls are allowed at the top level")
			continue
		}
		decls = append(decls, e.expandCall(moduleID, call, declNode.Span, macroModuleID)...)
	}
	mod.Decls = decls
	node.Kind = mod
	for _, declID := range decls {
		e.expandBlocks(moduleID, declID)
	}
}

// isModuleDecl reports whether a node is one of the forms a module is built
// out of. Every other node the parser left among a module's declarations is a
// statement, which only a macro invocation may be.
func isModuleDecl(k parsetree.Kind) bool {
	switch k.(type) {
	case parsetree.Import, parsetree.Export, parsetree.Fun, parsetree.FunDecl,
		parsetree.Struct, parsetree.Union, parsetree.Enum, parsetree.Shape,
		parsetree.Var, parsetree.AllocatorVar:
		return true
	default:
		return false
	}
}

// hasMacroFun reports whether a module declares at least one macro
// function: a public function whose last parameter is `&mut StrWriter`. A
// private writer function is an ordinary helper.
func (e *expander) hasMacroFun(mod parsetree.Module) bool {
	for _, declID := range mod.Decls {
		fun, isFun := e.tree.Node(declID).Kind.(parsetree.Fun)
		if !isFun || !fun.Pub || len(fun.Params) == 0 {
			continue
		}
		param, isParam := e.tree.Node(fun.Params[len(fun.Params)-1]).Kind.(parsetree.FunParam)
		if !isParam {
			continue
		}
		if e.isStrWriterRef(param.Type) {
			return true
		}
	}
	return false
}

// isStrWriterRef reports whether a type expression spells `&mut StrWriter`.
func (e *expander) isStrWriterRef(typeID parsetree.NodeID) bool {
	ref, isRef := e.tree.Node(typeID).Kind.(parsetree.RefType)
	if !isRef || !ref.Mut {
		return false
	}
	named, isNamed := e.tree.Node(ref.Type).Kind.(parsetree.SimpleType)
	return isNamed && named.Name.Name == "StrWriter"
}

// expandBlocks walks a declaration for blocks holding macro calls in statement
// position. Only function bodies can, so the walk starts at each one and
// recurses through the nested blocks the parse tree exposes.
func (e *expander) expandBlocks(moduleID parsetree.NodeID, declID parsetree.NodeID) {
	fun, isFun := e.tree.Node(declID).Kind.(parsetree.Fun)
	if !isFun || fun.Block == 0 {
		return
	}
	e.expandBlock(moduleID, fun.Block)
}

func (e *expander) expandBlock(moduleID parsetree.NodeID, blockID parsetree.NodeID) {
	node := e.tree.Node(blockID)
	block, isBlock := node.Kind.(parsetree.Block)
	if !isBlock {
		return
	}
	exprs := make([]parsetree.NodeID, 0, len(block.Exprs))
	for _, exprID := range block.Exprs {
		exprNode := e.tree.Node(exprID)
		call, isCall := exprNode.Kind.(parsetree.Call)
		if !isCall {
			exprs = append(exprs, exprID)
			e.expandBlocks(moduleID, exprID)
			continue
		}
		macroModuleID, isMacro := e.resolveMacroCall(moduleID, call)
		if !isMacro {
			exprs = append(exprs, exprID)
			continue
		}
		exprs = append(exprs, e.expandCall(moduleID, call, exprNode.Span, macroModuleID)...)
	}
	block.Exprs = exprs
	node.Kind = block
}

// resolveMacroCall reports whether a call names a function of an imported macro
// module (`greet_macro.apply(...)`) and returns that module's node.
func (e *expander) resolveMacroCall(moduleID parsetree.NodeID, call parsetree.Call) (parsetree.NodeID, bool) {
	access, isAccess := e.tree.Node(call.Callee).Kind.(parsetree.FieldAccess)
	if !isAccess {
		return 0, false
	}
	ident, isIdent := e.tree.Node(access.Target).Kind.(parsetree.Ident)
	if !isIdent {
		return 0, false
	}
	imp, imported := e.resolution.ImportFor(moduleID, ident.Name)
	if !imported || !imp.IsModule() {
		return 0, false
	}
	target := base.Cast[parsetree.Module](e.tree.Node(imp.Module).Kind)
	return imp.Module, IsMacroModule(target.Name)
}

// expandCall runs one macro and parses its output into the tree, returning
// the declarations that take the call's place.
func (e *expander) expandCall( //nolint:funlen // one linear step per stage of an expansion
	moduleID parsetree.NodeID, call parsetree.Call, span base.Span, macroModuleID parsetree.NodeID,
) []parsetree.NodeID {
	macroModule := base.Cast[parsetree.Module](e.tree.Node(macroModuleID).Kind)
	funName := base.Cast[parsetree.FieldAccess](e.tree.Node(call.Callee).Kind).Field.Name
	macroSource := e.renderModuleSource(macroModuleID)
	if macroSource == "" {
		e.report(span, "could not read macro module source")
		return nil
	}
	// Ask the macro module what it offers before writing a program that calls
	// it, so a name it does not have is reported here, against the call the
	// author wrote, rather than as a compile failure inside generated source.
	if !e.hasMacroFunTaking(macroModule, funName, len(call.Args), span) {
		return nil
	}
	for _, name := range call.ArgNames {
		if name != nil {
			e.report(span, "named arguments are not supported for macros")
			return nil
		}
	}
	args := make([]Arg, 0, len(call.Args))
	for _, argID := range call.Args {
		// A type is not a value, so `comp.type_of<T>()` renders as the
		// comp.Type value describing T rather than as an expression.
		before := len(e.diags)
		arg, isTypeOf := e.resolveTypeOfArg(moduleID, argID)
		if len(e.diags) > before {
			return nil
		}
		if isTypeOf {
			args = append(args, arg)
			continue
		}
		argNode := e.tree.Node(argID)
		rendered, diag := RenderArg(argNode.Kind, argNode.Span)
		if diag != nil {
			e.diags = append(e.diags, *diag)
			return nil
		}
		args = append(args, Arg{Preamble: "", Expr: rendered})
	}
	output, err := e.run(GenerateWrapper(macroSource, funName, args))
	if err != nil {
		e.report(span, "macro expansion failed: %s", err)
		return nil
	}
	source := base.NewSource(macroModule.FileName+".expanded", "__macro_expansion__", false, []rune(output))
	parser := parsetree.NewParser(token.Lex(source), e.tree)
	decls, ok := parser.ParseDecls()
	if len(parser.Diagnostics) > 0 {
		e.diags = append(e.diags, parser.Diagnostics...)
		return nil
	}
	if !ok {
		e.report(span, "failed to parse macro expansion output")
		return nil
	}
	// Imports were resolved and `#if` was eliminated before expansion ran,
	// and neither pass runs again over what comes out of it, at any depth.
	written := ""
	var find func(id parsetree.NodeID)
	find = func(id parsetree.NodeID) {
		switch e.tree.Node(id).Kind.(type) {
		case parsetree.Import:
			written = "`use`: imports are resolved before it runs"
		case parsetree.CompIf:
			written = "`#if`: conditions are resolved before it runs"
		}
		e.tree.Walk(id, find)
	}
	for _, declID := range decls {
		find(declID)
	}
	if written != "" {
		e.report(span, "a macro cannot write %s", written)
		return nil
	}
	return decls
}

// hasMacroFunTaking reports whether the macro module declares that function as a
// macro of that arity, diagnosing what is wrong when it does not.
//
// A macro is called with the arguments the author wrote plus the StrWriter it
// writes into, so it declares one parameter more than the call passes.
func (e *expander) hasMacroFunTaking(mod parsetree.Module, name string, args int, span base.Span) bool {
	for _, declID := range mod.Decls {
		fun, isFun := e.tree.Node(declID).Kind.(parsetree.Fun)
		if !isFun || fun.Name.Name != name {
			continue
		}
		if !fun.Pub {
			e.report(span, "%s is not public in macro module %s", name, mod.Name)
			return false
		}
		if want := len(fun.Params) - 1; want != args {
			e.report(span, "macro %s takes %d arguments, got %d", name, want, args)
			return false
		}
		return true
	}
	e.report(span, "macro module %s has no macro %s", mod.Name, name)
	return false
}

// renderModuleSource is the whole text of the file a module was parsed from,
// which the generated wrapper program compiles verbatim.
func (e *expander) renderModuleSource(moduleID parsetree.NodeID) string {
	mod := base.Cast[parsetree.Module](e.tree.Node(moduleID).Kind)
	for _, declID := range mod.Decls {
		if src := e.tree.Node(declID).Span.Source; src != nil {
			return string(src.Content)
		}
	}
	return ""
}

// GenerateWrapper builds the program one macro call is expanded by: the macro
// module's own source plus a main that calls the macro function with a fresh
// StrWriter and prints what it wrote.
func GenerateWrapper(macroSource string, funName string, args []Arg) string {
	var sb strings.Builder
	sb.WriteString(macroSource)
	sb.WriteString("\nfun main() void {\n")
	sb.WriteString("    let @a = Arena()\n")
	sb.WriteString("    let sw = StrWriter.new(1024, @a)\n")
	for _, arg := range args {
		sb.WriteString(arg.Preamble)
	}
	sb.WriteString("    ")
	sb.WriteString(funName)
	sb.WriteString("(")
	for i, arg := range args {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(arg.Expr)
	}
	if len(args) > 0 {
		sb.WriteString(", ")
	}
	sb.WriteString("sw)\n")
	sb.WriteString("    DebugIntern.print_str(sw.as_str())\n")
	sb.WriteString("}\n")
	return sb.String()
}

// RenderArg renders a macro argument back into source text. Only literals
// qualify: the argument is evaluated by the generated program, which knows
// nothing of the calling program's bindings.
func RenderArg(kind parsetree.Kind, span base.Span) (string, *base.Diagnostic) {
	switch v := kind.(type) {
	case parsetree.Int:
		return v.Value.String(), nil
	case parsetree.String:
		if v.Bytes {
			return fmt.Sprintf("b%q", v.Value), nil
		}
		return fmt.Sprintf("%q", v.Value), nil
	case parsetree.Bool:
		if v.Value {
			return "true", nil
		}
		return "false", nil
	default:
		return "", base.NewDiagnostic(span, "macro arguments must be compile-time constants")
	}
}
