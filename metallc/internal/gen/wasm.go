package gen

import (
	_ "embed"
)

//go:embed wasm_harness.ts
var wasmHarnessTS string

// Return the embedded TypeScript harness, the JavaScript side of a wasm
// build: it wires the `env` imports the module needs (write, clock, the math
// externs a -nostdlib build cannot resolve) and calls `main`.
//
// The same source is both the run-time harness behind `run --target wasm32`
// and the file `--emit-typescript` inlines into its bindings. Node 23 and
// later strip the type annotations on import, so it needs no build step.
func BuildWasmHarnessTS() string {
	return wasmHarnessTS
}

//go:embed wasm_panics.ts
var wasmPanicsTS string

// Return the embedded TypeScript behind `std.test.panics`.
//
// It wraps `runMetall` of the harness, which it imports as
// `./wasm_harness.ts`. `run` loads it instead of the harness if
// METALL_WASM_RUN_TEST_PANICS is set, and nothing else uses it.
func BuildWasmPanicsTS() string {
	return wasmPanicsTS
}
