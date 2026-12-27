package gdast

import (
	"fmt"
	"strings"
)

// ElifBranch is a single `elif` clause within an IfStatement.
type ElifBranch struct {
	Condition Expression
	Body      []Statement
}

// IfStatement renders an `if` block, optionally followed by any number of
// `elif` branches and an `else` body. ElseBody is nil when no else clause
// is present.
type IfStatement struct {
	Condition    Expression
	Body         []Statement
	ElifBranches []ElifBranch
	ElseBody     []Statement
}

// ToGDScript renders the if/elif/else chain at the requested indentation.
func (i IfStatement) ToGDScript(level int) string {
	var builder strings.Builder
	i.writeGDScript(&builder, level)
	return builder.String()
}

func (i IfStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("if ")
	writeNode(builder, i.Condition, 0)
	builder.WriteByte(':')
	for _, statement := range i.Body {
		builder.WriteByte('\n')
		writeNode(builder, statement, level+1)
	}
	for _, branch := range i.ElifBranches {
		builder.WriteByte('\n')
		writeIndent(builder, level)
		builder.WriteString("elif ")
		writeNode(builder, branch.Condition, 0)
		builder.WriteByte(':')
		for _, statement := range branch.Body {
			builder.WriteByte('\n')
			writeNode(builder, statement, level+1)
		}
	}
	if i.ElseBody != nil {
		builder.WriteByte('\n')
		writeIndent(builder, level)
		builder.WriteString("else:")
		for _, statement := range i.ElseBody {
			builder.WriteByte('\n')
			writeNode(builder, statement, level+1)
		}
	}
}

func (i IfStatement) writeCanonicalGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("if ")
	writeNode(builder, i.Condition, 0)
	builder.WriteByte(':')
	for _, statement := range i.Body {
		builder.WriteByte('\n')
		writeCanonicalNode(builder, statement, level+1)
	}
	for _, branch := range i.ElifBranches {
		builder.WriteByte('\n')
		writeIndent(builder, level)
		builder.WriteString("elif ")
		writeNode(builder, branch.Condition, 0)
		builder.WriteByte(':')
		for _, statement := range branch.Body {
			builder.WriteByte('\n')
			writeCanonicalNode(builder, statement, level+1)
		}
	}
	if i.ElseBody != nil {
		builder.WriteByte('\n')
		writeIndent(builder, level)
		builder.WriteString("else:")
		for _, statement := range i.ElseBody {
			builder.WriteByte('\n')
			writeCanonicalNode(builder, statement, level+1)
		}
	}
}

func (IfStatement) statement() {}

// WhileStatement renders a `while` loop. An empty Body emits a single
// indented `pass` to keep the block syntactically valid.
type WhileStatement struct {
	Condition Expression
	Body      []Statement
}

// ToGDScript renders the while loop at the requested indentation.
func (w WhileStatement) ToGDScript(level int) string {
	var builder strings.Builder
	w.writeGDScript(&builder, level)
	return builder.String()
}

func (w WhileStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("while ")
	writeNode(builder, w.Condition, 0)
	builder.WriteByte(':')
	if len(w.Body) == 0 {
		builder.WriteByte('\n')
		writeIndent(builder, level+1)
		builder.WriteString("pass")
		return
	}
	for _, statement := range w.Body {
		builder.WriteByte('\n')
		writeNode(builder, statement, level+1)
	}
}

func (w WhileStatement) writeCanonicalGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("while ")
	writeNode(builder, w.Condition, 0)
	builder.WriteByte(':')
	if len(w.Body) == 0 {
		builder.WriteByte('\n')
		writeIndent(builder, level+1)
		builder.WriteString("pass")
		return
	}
	for _, statement := range w.Body {
		builder.WriteByte('\n')
		writeCanonicalNode(builder, statement, level+1)
	}
}

func (WhileStatement) statement() {}

// ForStatement renders a `for ... in ...` loop. When TypeHint is non-empty
// the loop variable is annotated as `name: Type`; otherwise the bare variable
// name is used. An empty Body emits a single indented `pass`.
type ForStatement struct {
	Variable string
	Iterable Expression
	Body     []Statement
	TypeHint string
}

// ToGDScript renders the for loop at the requested indentation.
func (f ForStatement) ToGDScript(level int) string {
	var builder strings.Builder
	f.writeGDScript(&builder, level)
	return builder.String()
}

func (f ForStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("for ")
	builder.WriteString(f.Variable)
	if f.TypeHint != "" {
		builder.WriteString(": ")
		builder.WriteString(f.TypeHint)
	}
	builder.WriteString(" in ")
	writeNode(builder, f.Iterable, 0)
	builder.WriteByte(':')
	if len(f.Body) == 0 {
		builder.WriteByte('\n')
		writeIndent(builder, level+1)
		builder.WriteString("pass")
		return
	}
	for _, statement := range f.Body {
		builder.WriteByte('\n')
		writeNode(builder, statement, level+1)
	}
}

func (f ForStatement) writeCanonicalGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("for ")
	builder.WriteString(f.Variable)
	if f.TypeHint != "" {
		builder.WriteString(": ")
		builder.WriteString(f.TypeHint)
	}
	builder.WriteString(" in ")
	writeNode(builder, f.Iterable, 0)
	builder.WriteByte(':')
	if len(f.Body) == 0 {
		builder.WriteByte('\n')
		writeIndent(builder, level+1)
		builder.WriteString("pass")
		return
	}
	for _, statement := range f.Body {
		builder.WriteByte('\n')
		writeCanonicalNode(builder, statement, level+1)
	}
}

func (ForStatement) statement() {}

// MatchCase is a single case within a MatchStatement. Pattern must be either
// the wildcard string "_" (or any literal pattern string) or an Expression.
// Comment, when non-empty, appears inline after the pattern as `# comment`.
// An empty Body emits a single indented `pass`.
type MatchCase struct {
	Pattern any
	Body    []Statement
	Comment string
}

// ToGDScript renders the case header and its body at the requested indentation.
func (c MatchCase) ToGDScript(level int) string {
	var builder strings.Builder
	c.writeGDScript(&builder, level)
	return builder.String()
}

func (c MatchCase) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	switch pattern := c.Pattern.(type) {
	case string:
		builder.WriteString(pattern)
	case Expression:
		writeNode(builder, pattern, 0)
	default:
		_, _ = fmt.Fprint(builder, pattern)
	}
	if c.Comment != "" {
		builder.WriteString(":  # ")
		builder.WriteString(c.Comment)
	} else {
		builder.WriteByte(':')
	}
	if len(c.Body) == 0 {
		builder.WriteByte('\n')
		writeIndent(builder, level+1)
		builder.WriteString("pass")
		return
	}
	for _, statement := range c.Body {
		builder.WriteByte('\n')
		writeNode(builder, statement, level+1)
	}
}

func (c MatchCase) writeCanonicalGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	switch pattern := c.Pattern.(type) {
	case string:
		builder.WriteString(pattern)
	case Expression:
		writeNode(builder, pattern, 0)
	default:
		_, _ = fmt.Fprint(builder, pattern)
	}
	if c.Comment != "" {
		builder.WriteString(":  # ")
		builder.WriteString(c.Comment)
	} else {
		builder.WriteByte(':')
	}
	if len(c.Body) == 0 {
		builder.WriteByte('\n')
		writeIndent(builder, level+1)
		builder.WriteString("pass")
		return
	}
	for _, statement := range c.Body {
		builder.WriteByte('\n')
		writeCanonicalNode(builder, statement, level+1)
	}
}

// MatchStatement renders a GDScript `match` block with one case per entry.
type MatchStatement struct {
	Expression Expression
	Cases      []MatchCase
}

// ToGDScript renders the match expression and all of its cases.
func (m MatchStatement) ToGDScript(level int) string {
	var builder strings.Builder
	m.writeGDScript(&builder, level)
	return builder.String()
}

func (m MatchStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("match ")
	writeNode(builder, m.Expression, 0)
	builder.WriteByte(':')
	for index := range m.Cases {
		builder.WriteByte('\n')
		m.Cases[index].writeGDScript(builder, level+1)
	}
}

func (m MatchStatement) writeCanonicalGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("match ")
	writeNode(builder, m.Expression, 0)
	builder.WriteByte(':')
	for index := range m.Cases {
		builder.WriteByte('\n')
		m.Cases[index].writeCanonicalGDScript(builder, level+1)
	}
}

func (MatchStatement) statement() {}
