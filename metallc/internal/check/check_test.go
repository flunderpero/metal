package check

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/comptime"
	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/modules"
	"github.com/flunderpero/metall/metallc/internal/parsetree"
	mdtest "github.com/flunderpero/metall/metallc/internal/test"
	"github.com/flunderpero/metall/metallc/internal/token"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// The directory an imported fixture module is served from, and the directory
// a `use local.<name>` import resolves against.
const (
	fixtureIncludeDir = "lib"
	fixtureProjectDir = "local"
)

func TestCheckMD(t *testing.T) {
	path := mdtest.File("check_test.md")
	mdtest.RunFile(t, path, newCheckRunner(t, path))
}

// checkRunner holds the suite's fixture modules, which every case may import.
type checkRunner struct {
	fixtures map[string]string
}

// Collect every fixture module the suite declares.
//
// A `module.<name>` fence is a module in the include path, a
// `module.local.<name>` fence one in the project directory, so a case can
// import either the way a program imports a library or a local file. The name
// is spelled the way the import is written, so `module.std.ffi` is what
// `use std.ffi` finds. The fences are read from the whole file, not from the
// case, so the modules are written down once and every case below them may
// use them.
func newCheckRunner(t *testing.T, path string) *checkRunner {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fixtures := map[string]string{}
	for _, tc := range mdtest.Parse(string(content)) {
		for lang, body := range tc.Want {
			name, isModule := strings.CutPrefix(lang, "module.")
			if !isModule {
				continue
			}
			dir := fixtureIncludeDir
			if local, isLocal := strings.CutPrefix(name, "local."); isLocal {
				dir, name = fixtureProjectDir, local
			}
			fixtures[dir+"/"+strings.ReplaceAll(name, ".", "/")+".met"] = body
		}
	}
	return &checkRunner{fixtures: fixtures}
}

// Check one case against the prelude and report what its fences ask for.
//
// The `types` dump is `<HIRNode>: <type>` of the checked statement, `error`
// holds the diagnostics. A `module` tag parses a whole module instead of one
// statement, and a `fullprelude` tag checks against the standard prelude
// instead of the minimal one.
func (r *checkRunner) Run(_ *testing.T, assert base.Assert, tc mdtest.TestCase) map[string]string {
	results := map[string]string{}
	// Module fences are inputs, not expectations: pass them through.
	for lang, content := range tc.Want {
		if strings.HasPrefix(lang, "module.") {
			results[lang] = content
		}
	}
	if tc.Input == "" {
		return results
	}
	preludeTree, preludeModID := parsetree.PreludeTree(!slices.Contains(tc.Tags, "fullprelude"))
	source := base.NewSource("test.met", "test", true, []rune(tc.Input))
	parser := parsetree.NewParser(token.Lex(source), parsetree.NewTree(1))

	isModule := slices.Contains(tc.Tags, "module")
	var root parsetree.NodeID
	var ok bool
	if isModule {
		root, ok = parser.ParseModule()
	} else {
		root, ok = parser.ParseStmt()
	}
	assert.Equal(true, ok, "parse failed: %s", parser.Diagnostics)

	c := New(types.NewRegistry())
	if isModule {
		r.checkModule(assert, c, parser, preludeTree, preludeModID, root)
	} else {
		combined, err := preludeTree.Merge(parser.Tree)
		assert.Equal(true, err == nil, "merging trees failed: %s", err)
		c.CheckModules(hir.Lower(combined, preludeModID))
		e := hir.LowerExpr(combined, root)
		got := c.CheckExpr(e)
		if _, want := tc.Want["types"]; want {
			results["types"] = fmt.Sprintf("%s: %s", nodeName(e), got)
		}
	}
	assert.Equal(0, countPreludeDiags(c), "prelude produced diagnostics: %s", c.Diagnostics())
	if _, want := tc.Want["error"]; want {
		results["error"] = c.Diagnostics().String()
	} else {
		assert.Equal(0, len(c.Diagnostics()), "unexpected diagnostics: %s", c.Diagnostics())
	}
	return results
}

// Resolve the case's imports against the suite's fixtures and check the
// whole program, the way the driver checks a real one.
//
// Resolution runs for every module case, not only for a case that imports
// something: a case without a `use` simply resolves to no modules, and one
// code path for both keeps the harness from asserting anything the driver
// would not.
func (r *checkRunner) checkModule(
	assert base.Assert, c *Checker, parser *parsetree.Parser,
	preludeTree *parsetree.Tree, preludeModID, root parsetree.NodeID,
) {
	readFile := func(path string) ([]byte, error) {
		content, found := r.fixtures[path]
		if !found {
			return nil, base.Errorf("file not found: %s", path)
		}
		return []byte(content), nil
	}
	resolution, diags := modules.ResolveModules(
		parser.Tree, fixtureProjectDir, []string{fixtureIncludeDir}, comptime.Env{}, readFile,
	)
	assert.Equal(0, len(diags), "module resolution failed: %s", diags)

	combined, err := preludeTree.Merge(parser.Tree)
	assert.Equal(true, err == nil, "merging trees failed: %s", err)
	prelude := hir.Lower(combined, preludeModID)
	program := hir.Lower(combined, root)
	order := fixtureOrder(resolution, parser.Roots, root)
	imported := make([]*hir.Module, 0, len(order))
	for _, modID := range order {
		// std.ffi's raw-pointer placeholders are flagged before lowering, as
		// the driver flags them, so `ffi.Ptr<T>` is the built-in pointer type
		// here too and not a struct of the fixture's own.
		if mod := base.Cast[parsetree.Module](combined.Node(modID).Kind); mod.Name == "std::ffi" {
			parsetree.MarkPtrBuiltins(combined, modID)
		}
		imported = append(imported, hir.Lower(combined, modID))
	}
	c.CheckProgram(prelude, imported, program, fixtureImports(combined, resolution, append(imported, program)))
}

// fixtureOrder lists every resolved module in dependency order, imports
// before importers, which is the order CheckProgram demands.
func fixtureOrder(
	resolution *modules.ModuleResolution, roots []parsetree.NodeID, program parsetree.NodeID,
) []parsetree.NodeID {
	var order []parsetree.NodeID
	seen := map[parsetree.NodeID]bool{program: true}
	var visit func(parsetree.NodeID)
	visit = func(id parsetree.NodeID) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, imp := range resolution.Uses[id] {
			visit(imp.Module)
		}
		order = append(order, id)
	}
	for i := len(roots) - 1; i >= 0; i-- {
		visit(roots[i])
	}
	for _, imp := range resolution.Uses[program] {
		visit(imp.Module)
	}
	return order
}

// fixtureImports translates the resolver's verdict on every `use` into the
// checker's input. An unresolved import stays absent and the checker reports
// it. No fixture is a macro module, so none is marked as one.
func fixtureImports(
	tree *parsetree.Tree, resolution *modules.ModuleResolution, mods []*hir.Module,
) Imports {
	out := Imports{}
	for _, m := range mods {
		for _, d := range m.Decls {
			imp, isImport := d.(*hir.Import)
			if !isImport {
				continue
			}
			name := imp.Alias.Name
			if name == "" {
				name = imp.Segments[len(imp.Segments)-1]
			}
			ref, resolved := resolution.ImportFor(m.Origin().Node, name)
			if !resolved {
				continue
			}
			symbol := ref.Symbol
			if ref.IsModule() {
				symbol = ""
			}
			target := base.Cast[parsetree.Module](tree.Node(ref.Module).Kind)
			out[imp] = ImportRef{Module: target.Name, Symbol: symbol, Pub: ref.Pub, Macro: false}
		}
	}
	return out
}

func nodeName(e hir.Expr) string {
	return strings.TrimPrefix(fmt.Sprintf("%T", e), "*hir.")
}

// countPreludeDiags keeps the prelude itself diagnostic-free: a checker
// regression that mis-types the prelude must fail every case loudly, not leak
// prelude spans into unrelated error expectations.
func countPreludeDiags(c *Checker) int {
	count := 0
	for _, d := range c.Diagnostics() {
		if d.Span.Source != nil && d.Span.Source.Prelude != base.NotPrelude {
			count++
		}
	}
	return count
}
