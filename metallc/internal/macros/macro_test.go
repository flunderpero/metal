package macros

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/comptime"
	"github.com/flunderpero/metall/metallc/internal/modules"
	"github.com/flunderpero/metall/metallc/internal/parsetree"
	mdtest "github.com/flunderpero/metall/metallc/internal/test"
	"github.com/flunderpero/metall/metallc/internal/token"
)

// macroModulePath is where a `module.<tag>` fence is served from. A dotted
// tag is a library module (`module.std.comp` serves `use std.comp`), a plain
// one is a module of the project itself.
func macroModulePath(tag string) string {
	if strings.Contains(tag, ".") {
		return "lib/" + strings.ReplaceAll(tag, ".", "/") + ".met"
	}
	return "local/" + tag + ".met"
}

// TestMacroMD runs the macro suite against expansion alone: the `expander`
// fence stands in for compiling and running the macro program, so the suite
// covers expansion and not code generation.
func TestMacroMD(t *testing.T) {
	path := mdtest.File("macro_test.md")
	mdtest.RunFile(t, path, newMacroRunner(t, path))
}

// The suite's macro modules, keyed by the path they are served from.
type macroRunner struct {
	files map[string]string
}

// Collect every `module.<name>` fence of the suite.
//
// The fences are read from the whole file up front, not from the setup case
// that carries them, so a case run alone still finds them.
func newMacroRunner(t *testing.T, path string) *macroRunner {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, tc := range mdtest.Parse(string(content)) {
		for lang, body := range tc.Want {
			if tag, isModule := strings.CutPrefix(lang, "module."); isModule {
				files[macroModulePath(tag)] = body
			}
		}
	}
	return &macroRunner{files: files}
}

func (r *macroRunner) Run(_ *testing.T, assert base.Assert, tc mdtest.TestCase) map[string]string {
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

	source := base.NewSource("test.met", "main", true, []rune(tc.Input))
	tree := parsetree.NewTree(1)
	parser := parsetree.NewParser(token.Lex(source), tree)
	moduleID, _ := parser.ParseModule()
	assert.Equal(0, len(parser.Diagnostics), "parsing failed:\n%s", parser.Diagnostics)

	readFile := func(path string) ([]byte, error) {
		content, found := r.files[path]
		if !found {
			return nil, fmt.Errorf("file not found: %s", path)
		}
		return []byte(content), nil
	}
	resolution, diags := modules.ResolveModules(tree, "local", []string{"lib"}, comptime.Env{}, readFile)
	assert.Equal(0, len(diags), "module resolution failed:\n%s", diags)

	var expander Expander
	if output, wantOutput := tc.Want["expander"]; wantOutput {
		results["expander"] = output
		expander = func(string) (string, error) { return output, nil }
	} else if failure, wantFailure := tc.Want["expander_error"]; wantFailure {
		results["expander_error"] = failure
		expander = func(string) (string, error) { return "", fmt.Errorf("%s", failure) }
	}

	moduleIDs := []parsetree.NodeID{moduleID}
	for _, imp := range resolution.Uses[moduleID] {
		moduleIDs = append(moduleIDs, imp.Module)
	}
	expandDiags := Expand(tree, resolution, moduleIDs, expander)
	if _, wantError := tc.Want["error"]; wantError {
		results["error"] = expandDiags.String()
	} else {
		assert.Equal(0, len(expandDiags), "unexpected errors:\n%s", expandDiags)
	}
	return results
}
