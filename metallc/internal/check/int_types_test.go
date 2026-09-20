package check

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/hir"
	"github.com/flunderpero/metall/metallc/internal/parsetree"
	"github.com/flunderpero/metall/metallc/internal/token"
	"github.com/flunderpero/metall/metallc/internal/types"
)

// The same rules hold for all nine integer types, so they are swept in a table
// rather than written out as ninety md cases: every one takes its own
// literals, reports a literal past its range, and works with every arithmetic,
// comparison and bitwise operator. What is specific to one type (Rune's
// literal form, the exact wording of a message) is a case in check_test.md,
// what is uniform is here.

// intTypeNames is every integer type, in the order the type system declares
// them. Rune is one of them and differs only in how a literal is written.
var intTypeNames = []string{"I8", "I16", "I32", "Int", "U8", "U16", "U32", "U64", "Rune"} //nolint:gochecknoglobals

// intLit is an expression of that integer type. Rune has a literal of its own,
// the rest are named.
func intLit(name string) string {
	if name == "Rune" {
		return "'a'"
	}
	return name + "(1)"
}

// checkStmt checks one statement against the minimal prelude and returns
// whatever the checker had to say about it.
func checkStmt(t *testing.T, src string) base.Diagnostics {
	t.Helper()
	preludeTree, preludeModID := parsetree.PreludeTree(true)
	source := base.NewSource("test.met", "test", true, []rune(src))
	parser := parsetree.NewParser(token.Lex(source), parsetree.NewTree(1))
	root, ok := parser.ParseStmt()
	if !ok || len(parser.Diagnostics) > 0 {
		t.Fatalf("parse failed: %s", parser.Diagnostics)
	}
	combined, err := preludeTree.Merge(parser.Tree)
	if err != nil {
		t.Fatalf("merging trees failed: %s", err)
	}
	c := New(types.NewRegistry())
	c.CheckModules(hir.Lower(combined, preludeModID))
	before := len(c.Diagnostics())
	c.CheckExpr(hir.LowerExpr(combined, root))
	return c.Diagnostics()[before:]
}

func TestIntTypes(t *testing.T) {
	assert := base.NewAssert(t)

	t.Run("a literal at either end of the range is accepted", func(t *testing.T) {
		for _, name := range intTypeNames {
			if name == "Rune" {
				continue // Rune has no constructor, see the prelude-only case below
			}
			low, high, ok := intRange(name)
			assert.Equal(true, ok, "no range for %s", name)
			for _, v := range []*big.Int{low, high} {
				src := fmt.Sprintf("%s(%s)", name, v)
				assert.Equal(0, len(checkStmt(t, src)), "%s: %s", src, checkStmt(t, src))
			}
		}
	})

	t.Run("a literal past the range is rejected", func(t *testing.T) {
		for _, name := range intTypeNames {
			if name == "Rune" {
				continue
			}
			_, high, _ := intRange(name)
			src := fmt.Sprintf("%s(%s)", name, new(big.Int).Add(high, big.NewInt(1)))
			diags := checkStmt(t, src)
			assert.Equal(1, len(diags), "%s: %s", src, diags)
			assert.Contains(diags[0].Display(), "out of range", "%s", src)
		}
	})

	t.Run("Rune cannot be constructed", func(t *testing.T) {
		diags := checkStmt(t, `{ let r = 'a' Rune(r) }`)
		assert.Equal(1, len(diags), "%s", diags)
		assert.Contains(diags[0].Display(), "Rune cannot be constructed directly")
	})

	t.Run("every operator takes two of one integer type", func(t *testing.T) {
		for _, op := range []string{"+", "-", "*", "/", "==", "!=", "|", "^", "<<", ">>", "&"} {
			for _, name := range intTypeNames {
				src := fmt.Sprintf("%s %s %s", intLit(name), op, intLit(name))
				assert.Equal(0, len(checkStmt(t, src)), "%s: %s", src, checkStmt(t, src))
			}
		}
	})

	t.Run("bitwise not takes an integer", func(t *testing.T) {
		for _, name := range intTypeNames {
			src := "~" + intLit(name)
			assert.Equal(0, len(checkStmt(t, src)), "%s: %s", src, checkStmt(t, src))
		}
	})

	t.Run("a bitwise operator rejects a Bool", func(t *testing.T) {
		for _, src := range []string{"true | false", "true ^ false", "true << false", "true >> false", "~true"} {
			diags := checkStmt(t, src)
			assert.Equal(1, len(diags), "%s: %s", src, diags)
			assert.Contains(diags[0].Display(), "an integer", "%s", src)
		}
	})

	t.Run("two different integer types do not mix", func(t *testing.T) {
		for _, src := range []string{
			"{ let x = I32(1) let y = U8(1) x + y }",
			"{ let r = 'a' let u = U32(1) r + u }",
		} {
			diags := checkStmt(t, src)
			assert.Equal(1, len(diags), "%s: %s", src, diags)
			assert.Contains(diags[0].Display(), "type mismatch", "%s", src)
		}
	})

	t.Run("naming an integer type does not convert to it", func(t *testing.T) {
		for _, name := range intTypeNames {
			if name == "Rune" {
				continue
			}
			src := fmt.Sprintf("%s(\"hello\")", name)
			diags := checkStmt(t, src)
			assert.Equal(1, len(diags), "%s: %s", src, diags)
			assert.Contains(diags[0].Display(), "use conversion methods instead", "%s", src)
		}
	})

	t.Run("an integer type takes one argument", func(t *testing.T) {
		for _, name := range intTypeNames {
			if name == "Rune" {
				continue
			}
			src := fmt.Sprintf("%s(1, 2)", name)
			diags := checkStmt(t, src)
			assert.Equal(1, len(diags), "%s: %s", src, diags)
			assert.Contains(diags[0].Display(), "1 argument", "%s", src)
		}
	})
}

// intRange is the lowest and highest literal an integer type accepts, read
// off the type system rather than restated here.
func intRange(name string) (low *big.Int, high *big.Int, ok bool) {
	t, isBuiltin := types.NewRegistry().Builtin(name)
	if !isBuiltin {
		return nil, nil, false
	}
	kind, isInt := t.Kind.(types.IntType)
	if !isInt {
		return nil, nil, false
	}
	return kind.Min, kind.Max, true
}
