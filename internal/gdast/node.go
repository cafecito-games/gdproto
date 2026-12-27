package gdast

import "strings"

// Node is implemented by every GDScript AST node. ToGDScript renders the node
// at the given indentation level (each level is one tab character).
type Node interface {
	ToGDScript(indentLevel int) string
}

// Expression is a marker interface for nodes that can appear in expression
// position.
type Expression interface {
	Node
	expression()
}

// Statement is a marker interface for nodes that can appear in statement
// position.
type Statement interface {
	Node
	statement()
}

const tabIndentation = "\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t"

type bufferedNode interface {
	writeGDScript(builder *strings.Builder, indentLevel int)
}

type canonicalBufferedNode interface {
	writeCanonicalGDScript(builder *strings.Builder, indentLevel int)
}

func indent(level int) string {
	if level <= 0 {
		return ""
	}
	if level <= len(tabIndentation) {
		return tabIndentation[:level]
	}
	return strings.Repeat("\t", level)
}

func writeIndent(builder *strings.Builder, level int) {
	if level <= 0 {
		return
	}
	if level <= len(tabIndentation) {
		builder.WriteString(tabIndentation[:level])
		return
	}
	for index := 0; index < level; index++ {
		builder.WriteByte('\t')
	}
}

func writeNode(builder *strings.Builder, node Node, indentLevel int) {
	if buffered, ok := node.(bufferedNode); ok {
		buffered.writeGDScript(builder, indentLevel)
		return
	}
	builder.WriteString(node.ToGDScript(indentLevel))
}

func writeCanonicalNode(builder *strings.Builder, node Node, indentLevel int) {
	if canonicalNode, ok := node.(canonicalBufferedNode); ok {
		canonicalNode.writeCanonicalGDScript(builder, indentLevel)
		return
	}
	writeNode(builder, node, indentLevel)
}
