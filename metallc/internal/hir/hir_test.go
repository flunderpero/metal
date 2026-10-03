package hir

import (
	"os"
	"slices"
	"testing"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/parsetree"
	mdtest "github.com/flunderpero/metall/metallc/internal/test"
	"github.com/flunderpero/metall/metallc/internal/token"
)

func TestHIRMD(t *testing.T) {
	mdtest.RunFile(t, mdtest.File("hir_test.md"), mdtest.RunFunc(runHIRMDTest))
}

// TestHIRPreludeRoundTrip locks in the dump contract on the minimal prelude:
// the Metall dump of the lowered HIR re-parses, and dumping the re-parsed
// program is byte-identical (a fixpoint). This guards the printer and the
// lowering at once on a real program.
func TestHIRPreludeRoundTrip(t *testing.T) {
	src, err := os.ReadFile(mdtest.File("../parsetree/prelude_min.met"))
	if err != nil {
		t.Fatal(err)
	}
	parse := func(fileName string, input string) (*parsetree.Tree, parsetree.NodeID) {
		source := base.NewSource(fileName, "prelude", false, []rune(input))
		parser := parsetree.NewParser(token.Lex(source), parsetree.NewTree(1))
		root, ok := parser.ParseModule()
		if !ok {
			t.Fatalf("parsing %s failed: %s", fileName, parser.Diagnostics)
		}
		return parser.Tree, root
	}
	first := PrintMetall(Lower(parse("prelude_min.met", string(src))))
	second := PrintMetall(Lower(parse("roundtrip.met", first)))
	if first != second {
		t.Fatalf("HIR metall dump is not a fixpoint:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

// Lower the input and compare the requested dumps: `hir` is the tree form,
// `desugared` the Metall form.
//
// A `module` tag parses a whole module, the default is a single statement.
// A `desugared` dump must also parse again and print the same once more,
// which is what makes it Metall rather than Metall-looking text.
func runHIRMDTest(_ *testing.T, assert base.Assert, tc mdtest.TestCase) map[string]string {
	newParser := func(input string) *parsetree.Parser {
		source := base.NewSource("test.met", "test", true, []rune(input))
		return parsetree.NewParser(token.Lex(source), parsetree.NewTree(1))
	}
	parser := newParser(tc.Input)

	results := map[string]string{}
	if slices.Contains(tc.Tags, "module") {
		root, ok := parser.ParseModule()
		assert.Equal(true, ok, "parse failed: %s", parser.Diagnostics)
		m := Lower(parser.Tree, root)
		if _, want := tc.Want["hir"]; want {
			results["hir"] = DebugTree(m)
		}
		if _, want := tc.Want["desugared"]; want {
			results["desugared"] = PrintMetall(m)
			reparser := newParser(results["desugared"])
			again, _ := reparser.ParseModule()
			assert.Equal("", reparser.Diagnostics.String(), "the desugared module does not parse")
			assert.Equal(results["desugared"], PrintMetall(Lower(reparser.Tree, again)),
				"the desugared module prints differently once parsed again")
		}
		return results
	}
	root, ok := parser.ParseStmt()
	assert.Equal(true, ok, "parse failed: %s", parser.Diagnostics)
	e := LowerExpr(parser.Tree, root)
	if _, want := tc.Want["hir"]; want {
		results["hir"] = DebugTree(e)
	}
	if _, want := tc.Want["desugared"]; want {
		results["desugared"] = PrintMetallExpr(e)
		reparser := newParser(results["desugared"])
		again, _ := reparser.ParseStmt()
		assert.Equal("", reparser.Diagnostics.String(), "the desugared statement does not parse")
		assert.Equal(results["desugared"], PrintMetallExpr(LowerExpr(reparser.Tree, again)),
			"the desugared statement prints differently once parsed again")
	}
	return results
}
