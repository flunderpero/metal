package compiler

import (
	"testing"

	mdtest "github.com/flunderpero/metall/metallc/internal/test"
)

// TestBookMD runs doc/book.md, the reader-facing introduction to Metall.
// Every program the book prints is compiled and run, and every output it
// promises is the expectation, so a book that disagrees with the language
// fails here instead of misleading a reader.
func TestBookMD(t *testing.T) {
	path := mdtest.File("../../../doc/book.md")
	mdtest.RunFile(t, path, newStdRunner(t, path))
}
