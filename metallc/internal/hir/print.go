package hir

import (
	"fmt"
	"math/big"
	"strings"
)

// Renders a node as an indented tree, the format the hir goldens and
// `metallc dump -format tree` use:
//
//	Fun(name="main")
//	  return=NamedType(name="void")
//	  body=Block()
//	    exprs[0]=Let(name="x")
//	      value=IntLit(value=1)
//
// What a node describes as an attribute prints inline, in the order the node
// reports it, and what it describes as a child prints as a labeled node
// below. Zero values (false, "", nil, 0) are skipped, so a missing attribute
// always means its zero value.
func DebugTree(n Node) string {
	var sb strings.Builder
	writeTree(&sb, n, "", 0)
	return strings.TrimRight(sb.String(), "\n")
}

// Takes what a node describes: its attributes already formatted, and its
// children with the labels the node gave them.
type collector struct {
	attrs    []string
	children []treeChild
}

type treeChild struct {
	label string
	node  describer
}

func (c *collector) attr(label string, value any) {
	if s, isZero := formatAttr(value); !isZero {
		c.attrs = append(c.attrs, fmt.Sprintf("%s=%s", label, s))
	}
}

func (c *collector) child(label string, child describer) {
	c.children = append(c.children, treeChild{label, child})
}

func writeTree(sb *strings.Builder, n describer, label string, indent int) {
	var described collector
	n.describe(&described)
	// The node's own name is its Go type, which is how the parse tree's dump
	// names a kind too.
	name := strings.TrimPrefix(fmt.Sprintf("%T", n), "*hir.")
	fmt.Fprintf(sb, "%s%s%s(%s)\n",
		strings.Repeat("  ", indent), label, name, strings.Join(described.attrs, ","))
	for _, c := range described.children {
		writeTree(sb, c.node, c.label+"=", indent+1)
	}
}

// Formats one scalar a node carries, and reports whether it is the zero
// value, which the dump leaves out. A Name prints as its text alone: the span
// is metadata like every other span, and @-ness already shows in the text.
func formatAttr(value any) (formatted string, isZero bool) {
	switch v := value.(type) {
	case Name:
		return fmt.Sprintf("%q", v.Name), v.Name == ""
	case *big.Int:
		if v == nil {
			return "", true
		}
		return v.String(), false
	case *float64:
		if v == nil {
			return "", true
		}
		return fmt.Sprintf("%g", *v), false
	case *float32:
		if v == nil {
			return "", true
		}
		return fmt.Sprintf("%g", *v), false
	case []bool:
		if !hasAnyTrue(v) {
			return "", true
		}
		return fmt.Sprintf("%v", v), false
	case []string:
		return fmt.Sprintf("%q", v), len(v) == 0
	case SyncMode:
		return v.String(), v == SyncNone
	case CaptureMode:
		return v.String(), v == CaptureByValue
	case BinaryOp:
		return fmt.Sprintf("%q", string(v)), v == ""
	case UnaryOp:
		return fmt.Sprintf("%q", string(v)), v == ""
	case string:
		return fmt.Sprintf("%q", v), v == ""
	case bool:
		return "true", !v
	case *int:
		if v == nil {
			return "", true
		}
		return fmt.Sprintf("%d", *v), false
	case int64:
		return fmt.Sprintf("%d", v), v == 0
	case uint32:
		return fmt.Sprintf("%d", v), v == 0
	default:
		panic(fmt.Sprintf("hir.DebugTree: cannot format a %T", value))
	}
}

func hasAnyTrue(bs []bool) bool {
	for _, b := range bs {
		if b {
			return true
		}
	}
	return false
}
