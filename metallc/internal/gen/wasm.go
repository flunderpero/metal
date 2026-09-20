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
