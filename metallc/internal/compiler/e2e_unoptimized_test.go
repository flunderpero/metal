package compiler

import (
	"testing"

	mdtest "github.com/flunderpero/metall/metallc/internal/test"
)

// TestE2EUnoptimizedMD runs the suite whose assurances only hold without
// optimization: arena cleanup at every scope exit and the C ABI of extern
// calls, both of which a pass could otherwise fold away.
func TestE2EUnoptimizedMD(t *testing.T) {
	path := mdtest.File("e2e_unoptimized_test.md")
	runner := newE2ERunner(t, path)
	runner.unoptimized = true
	mdtest.RunFile(t, path, runner)
}
