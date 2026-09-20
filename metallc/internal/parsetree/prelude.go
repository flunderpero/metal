package parsetree

import (
	_ "embed"
	"slices"
	"strings"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/token"
)

//go:embed prelude.met
var preludeSrc string

//go:embed prelude_min.met
var minPreludeSrc string

const PreludeFirstID = NodeID(1_000_000_000)

// The two prelude files as diagnostics name them.
const (
	minPreludeFileName = "prelude"
	stdPreludeFileName = "prelude.met"
)

func IsPreludeNode(id NodeID) bool {
	return id >= PreludeFirstID
}

func IsMinPreludeNode(a *Tree, id NodeID) bool {
	if !IsPreludeNode(id) {
		return false
	}
	src := a.Node(id).Span.Source
	return src != nil && src.Prelude == base.MinPrelude
}

// PreludeTree parses the minimal prelude (prelude_min.met) with built-in types
// and extern function stubs) and, when minimal is false, also the
// stdlib prelude (prelude.met).
//
// Both files contribute to one module, so `Str.trim` in prelude.met and
// `Str` in prelude_min.met share a single global scope, and every consumer
// sees one prelude module. The two stay distinguishable by source file
// (IsMinPreludeNode), which is what the built-in placeholder rules key on.
func PreludeTree(minimal bool) (*Tree, NodeID) {
	source := base.NewPreludeSource(minPreludeFileName, base.MinPrelude, []rune(minPreludeSrc))
	tokens := token.Lex(source)
	a := NewTree(PreludeFirstID)
	parser := NewParser(tokens, a)
	moduleID, ok := parser.ParseModule()
	if !ok || len(parser.Diagnostics) > 0 {
		panic("failed to parse prelude: " + parser.Diagnostics.Error())
	}
	updateMinimalPrelude(a)
	if !minimal {
		stdlibSource := base.NewPreludeSource(stdPreludeFileName, base.StdPrelude, []rune(preludeSrc))
		stdlibTokens := token.Lex(stdlibSource)
		stdlibParser := NewParser(stdlibTokens, a)
		decls, ok := stdlibParser.ParseDecls()
		if !ok || len(stdlibParser.Diagnostics) > 0 {
			panic("failed to parse stdlib prelude: " + stdlibParser.Diagnostics.Error())
		}
		node := a.Node(moduleID)
		mod := base.Cast[Module](node.Kind)
		mod.Decls = append(mod.Decls, decls...)
		node.Kind = mod
	}

	return a, moduleID
}

// MarkPtrBuiltins flags the raw-pointer declarations of the std.ffi module
// (identified by the driver at load) as builtin placeholders, the same
// mapping updateMinimalPrelude applies to the prelude's placeholder types:
// the checker binds a flagged placeholder struct to the semantic type it
// stands for.
func MarkPtrBuiltins(a *Tree, moduleID NodeID) {
	mod := base.Cast[Module](a.Node(moduleID).Kind)
	for _, declID := range mod.Decls {
		node := a.Node(declID)
		if s, ok := node.Kind.(Struct); ok && (s.Name.Name == "Ptr" || s.Name.Name == "PtrMut") {
			s.Builtin = true
			node.Kind = s
		}
	}
}

func updateMinimalPrelude(a *Tree) {
	a.Iter(func(id NodeID) bool {
		node := a.Node(id)
		switch kind := node.Kind.(type) {
		case Struct:
			if kind.Name.Name == "Void_" {
				kind.Name.Name = "void"
				node.Kind = kind
			} else if kind.Name.Name == "Never_" {
				kind.Name.Name = "never"
				node.Kind = kind
			} else if s, ok := strings.CutSuffix(kind.Name.Name, "_"); ok {
				kind.Name.Name = s
				node.Kind = kind
			}
			if slices.Contains([]string{"None", "Err", "Range", "StrWriter"}, kind.Name.Name) {
				return true
			}
			kind.Builtin = true
			node.Kind = kind
		case Union:
			if s, ok := strings.CutSuffix(kind.Name.Name, "_"); ok {
				kind.Name.Name = s
				node.Kind = kind
			}
		case Enum:
			if s, ok := strings.CutSuffix(kind.Name.Name, "_"); ok {
				kind.Name.Name = s
				node.Kind = kind
			}
		case Fun:
			if s, ok := strings.CutSuffix(kind.Name.Name, "_"); ok {
				kind.Name.Name = s
			}
			// Empty-bodied funs are compiler intrinsics; a real body is ordinary
			// code that must be type-checked and emitted.
			if block, ok := a.Node(kind.Block).Kind.(Block); ok && len(block.Exprs) == 0 {
				kind.Builtin = true
			}
			node.Kind = kind
		case SimpleType:
			if s, ok := strings.CutSuffix(kind.Name.Name, "_"); ok {
				kind.Name.Name = s
				node.Kind = kind
			}
		}
		return true
	})
}
