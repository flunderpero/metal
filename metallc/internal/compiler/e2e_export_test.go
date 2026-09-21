package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/flunderpero/metall/metallc/internal/base"
	"github.com/flunderpero/metall/metallc/internal/gen"
	mdtest "github.com/flunderpero/metall/metallc/internal/test"
)

// TestE2EExportMD runs the copied export suite the way a user consumes an
// export: on the native target each case compiles to an object file plus a C
// header and links against the case's own C driver with the system compiler;
// on wasm it compiles to a module plus TypeScript bindings and runs the
// case's own driver under node. Both then run the result.
//
// METALL_E2E_TEST_TARGET picks the half, so a plain `go test` runs the C
// drivers and `METALL_E2E_TEST_TARGET=wasm32` the TypeScript ones.
func TestE2EExportMD(t *testing.T) {
	t.Parallel()
	mdtest.RunFile(t, mdtest.File("e2e_export.md"), mdtest.RunFunc(runExportTest))
}

func runExportTest(t *testing.T, assert base.Assert, tc mdtest.TestCase) map[string]string {
	t.Helper()
	results := map[string]string{}
	cSource, hasC := tc.Want["c"]
	if hasC {
		results["c"] = cSource
	}
	tsSource, hasTS := tc.Want["ts"]
	if hasTS {
		results["ts"] = tsSource
	}
	if tc.Input == "" {
		return results
	}
	target, _ := e2eMatrix(t, tc.Tags)
	outDir := t.TempDir()
	baseName := "export_" + regexp.MustCompile(`[^a-zA-Z0-9]+`).ReplaceAllString(tc.FullName(), "_")
	if target.IsWasm() {
		runWasmExport(t, assert, tc, tsSource, target, outDir, baseName, results)
		return results
	}
	runNativeExport(t, assert, tc, cSource, hasC, outDir, baseName, results)
	return results
}

func runNativeExport(
	t *testing.T, assert base.Assert, tc mdtest.TestCase, cSource string, hasC bool,
	outDir, baseName string, results map[string]string,
) {
	t.Helper()
	objPath := filepath.Join(outDir, baseName+".o")
	source := base.NewSource(baseName+".met", baseName, true, []rune(tc.Input))
	opts := NewCompileOptsWithDefaults()
	opts.ProjectRoot = outDir
	opts.IncludePaths = []string{"../../../lib"}
	opts.Output = objPath
	opts.OptLevel = OptLevelNone
	opts.LLVMPasses = DefaultLLVMPasses
	opts.EmitObject = true
	opts.EmitHeaderFile = true
	// Only the alignment check, which is emitted code. The address sanitizer
	// needs its runtime linked in, and the link here is the user's own `cc`
	// invocation, which knows nothing about it.
	opts.Sanitizers = []Sanitizer{SanitizerAlignment}

	err := Compile(t.Context(), source, opts)
	if _, wantError := tc.Want["error"]; wantError {
		results["error"] = ""
		if err != nil {
			results["error"] = err.Error()
		}
		return
	}
	assert.NoError(err, "metall compile failed")
	if !hasC {
		t.Skipf("skipped: no c driver")
	}
	headerPath := filepath.Join(outDir, baseName+".h")
	if _, wantHeader := tc.Want["header"]; wantHeader {
		header, readErr := os.ReadFile(headerPath)
		assert.NoError(readErr, "read the generated header")
		results["header"] = string(header)
	}
	cPath := filepath.Join(outDir, baseName+".c")
	assert.NoError(os.WriteFile(cPath, []byte(cSource), 0o600))
	binPath := filepath.Join(outDir, baseName)
	// `export` is the user-side workflow: metallc emits a .o plus a .h and
	// the user links both with their own C compiler, so this uses the system
	// `cc` rather than the bundled backend.
	cmdline := []string{"cc", "-I", outDir, "-include", headerPath, "-o", binPath, cPath, objPath}
	if runtime.GOOS == "darwin" {
		sdk, sdkErr := exec.CommandContext(t.Context(), "xcrun", "--show-sdk-path").Output()
		assert.NoError(sdkErr, "xcrun --show-sdk-path")
		cmdline = append(cmdline, "-isysroot", strings.TrimSpace(string(sdk)))
		// Xcode's clang may ship without an x86_64 slice, and then it targets
		// arm64 even when this test runs under Rosetta.
		arch := "arm64"
		if runtime.GOARCH == "amd64" {
			arch = "x86_64"
		}
		cmdline = append(cmdline, "-arch", arch)
	}
	linkOut, linkErr := exec.CommandContext(t.Context(), cmdline[0], cmdline[1:]...).CombinedOutput() //nolint:gosec
	if linkErr != nil {
		t.Fatalf("linking the C driver failed: %v\n%s", linkErr, string(linkOut))
	}
	recordExportRun(t, tc, results, exec.CommandContext(t.Context(), binPath))
}

// Compile the case to metall.wasm plus metall.ts and run its TypeScript
// driver under node from the same directory, which is what lets the driver
// import both by the relative names the suite writes.
func runWasmExport(
	t *testing.T, assert base.Assert, tc mdtest.TestCase, tsSource string, target gen.Target,
	outDir, baseName string, results map[string]string,
) {
	t.Helper()
	if _, wantError := tc.Want["error"]; wantError {
		t.Skip("skipped: error cases only run on native")
	}
	source := base.NewSource(baseName+".met", baseName, true, []rune(tc.Input))
	opts := NewCompileOptsWithDefaults()
	opts.ProjectRoot = outDir
	opts.IncludePaths = []string{"../../../lib"}
	opts.Output = filepath.Join(outDir, "metall.wasm")
	opts.OptLevel = OptLevelNone
	opts.LLVMPasses = DefaultLLVMPasses
	opts.EmitTypeScript = true
	opts.Target = target
	// The address sanitizer has no wasm runtime; the alignment check is
	// emitted code and rides along.
	opts.Sanitizers = []Sanitizer{SanitizerAlignment}
	assert.NoError(Compile(t.Context(), source, opts), "metall wasm compile failed")
	if tsSource == "" {
		t.Skipf("skipped: no ts driver")
	}
	runnerPath := filepath.Join(outDir, "runner.mts")
	assert.NoError(os.WriteFile(runnerPath, []byte(tsSource), 0o600))
	cmd := exec.CommandContext(t.Context(), "node", runnerPath)
	cmd.Dir = outDir
	recordExportRun(t, tc, results, cmd)
}

// Run a driver and file its output under the expectation the case carries,
// so a case asserting `output` never records a crash and a case asserting
// `panic` never records a clean run.
func recordExportRun(t *testing.T, tc mdtest.TestCase, results map[string]string, cmd *exec.Cmd) {
	t.Helper()
	out, err := cmd.CombinedOutput()
	if _, wantOutput := tc.Want["output"]; wantOutput && err == nil {
		results["output"] = string(out)
	}
	if _, wantPanic := tc.Want["panic"]; wantPanic && err != nil {
		results["panic"] = string(out)
	}
}
