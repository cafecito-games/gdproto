package gdast

import "strings"

// EmptyLine renders as a literal empty line regardless of indentation.
type EmptyLine struct{}

// ToGDScript always returns the empty string.
func (EmptyLine) ToGDScript(int) string               { return "" }
func (EmptyLine) writeGDScript(*strings.Builder, int) {}
func (EmptyLine) statement()                          {}

// PassStatement renders as `pass` at the requested indentation.
type PassStatement struct{}

// ToGDScript renders the `pass` keyword at the given indent level.
func (PassStatement) ToGDScript(level int) string { return indent(level) + "pass" }
func (PassStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("pass")
}
func (PassStatement) statement() {}

// BreakStatement renders as `break` at the requested indentation.
type BreakStatement struct{}

// ToGDScript renders the `break` keyword at the given indent level.
func (BreakStatement) ToGDScript(level int) string { return indent(level) + "break" }
func (BreakStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("break")
}
func (BreakStatement) statement() {}

// ContinueStatement renders as `continue` at the requested indentation.
type ContinueStatement struct{}

// ToGDScript renders the `continue` keyword at the given indent level.
func (ContinueStatement) ToGDScript(level int) string { return indent(level) + "continue" }
func (ContinueStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("continue")
}
func (ContinueStatement) statement() {}

// RawStatement embeds an opaque snippet of GDScript source. Each non-blank
// line is prefixed with the requested indentation; blank lines remain empty.
type RawStatement struct {
	Code string
}

// ToGDScript prefixes every non-blank line of Code with the requested
// indentation, preserving relative tabs already present in the snippet.
func (r RawStatement) ToGDScript(level int) string {
	if r.Code == "" || level == 0 {
		return r.Code
	}
	var builder strings.Builder
	builder.Grow(len(r.Code) + level*4)
	r.writeGDScript(&builder, level)
	return builder.String()
}

func (r RawStatement) writeGDScript(builder *strings.Builder, level int) {
	if r.Code == "" {
		return
	}
	if level == 0 {
		builder.WriteString(r.Code)
		return
	}
	writeIndentedRaw(builder, r.Code, level)
}

func writeIndentedRaw(builder *strings.Builder, code string, level int) {
	remaining := code
	firstLine := true
	for {
		newlineIndex := strings.IndexByte(remaining, '\n')
		var line string
		if newlineIndex < 0 {
			line = remaining
		} else {
			line = remaining[:newlineIndex]
		}
		if !firstLine {
			builder.WriteByte('\n')
		}
		firstLine = false
		if strings.TrimSpace(line) == "" {
			builder.WriteString(line)
		} else {
			writeIndent(builder, level)
			builder.WriteString(line)
		}
		if newlineIndex < 0 {
			break
		}
		remaining = remaining[newlineIndex+1:]
	}
}

func (RawStatement) statement() {}

// DocString renders a triple-quoted GDScript doc string at the requested
// indentation. The text content is emitted verbatim between the delimiters.
type DocString struct {
	Text string
}

// ToGDScript wraps the text in triple double quotes prefixed by the indent.
func (d DocString) ToGDScript(level int) string {
	return indent(level) + `"""` + d.Text + `"""`
}

func (d DocString) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString(`"""`)
	builder.WriteString(d.Text)
	builder.WriteString(`"""`)
}

func (DocString) statement() {}

// Comment renders a `#` comment block. Single-line text becomes a single
// `# text` line; multi-line text emits one `# line` per line, with empty
// lines collapsed to a bare `#`. Leading and trailing whitespace are stripped
// from the overall block.
type Comment struct {
	Text string
}

// ToGDScript renders the comment using `# ` prefixes at the given indent.
func (c Comment) ToGDScript(level int) string {
	return renderCommentBlock(c.Text, level, "#")
}

func (c Comment) writeGDScript(builder *strings.Builder, level int) {
	writeCommentBlock(builder, c.Text, level, "#")
}

func (Comment) statement() {}

// DocumentationComment renders a `##` documentation comment block following
// the same rules as Comment, but using the `##` prefix.
type DocumentationComment struct {
	Text string
}

// ToGDScript renders the documentation comment using `## ` prefixes.
func (d DocumentationComment) ToGDScript(level int) string {
	return renderCommentBlock(d.Text, level, "##")
}

func (d DocumentationComment) writeGDScript(builder *strings.Builder, level int) {
	writeCommentBlock(builder, d.Text, level, "##")
}

func (DocumentationComment) statement() {}

func renderCommentBlock(text string, level int, marker string) string {
	var builder strings.Builder
	writeCommentBlock(&builder, text, level, marker)
	return builder.String()
}

func writeCommentBlock(builder *strings.Builder, text string, level int, marker string) {
	trimmed := strings.TrimSpace(text)
	if !strings.Contains(trimmed, "\n") {
		writeIndent(builder, level)
		builder.WriteString(marker)
		builder.WriteByte(' ')
		builder.WriteString(trimmed)
		return
	}
	remaining := trimmed
	firstLine := true
	for {
		newlineIndex := strings.IndexByte(remaining, '\n')
		var line string
		if newlineIndex < 0 {
			line = remaining
		} else {
			line = remaining[:newlineIndex]
		}
		if !firstLine {
			builder.WriteByte('\n')
		}
		firstLine = false
		writeIndent(builder, level)
		builder.WriteString(marker)
		if strings.TrimSpace(line) != "" {
			builder.WriteByte(' ')
			builder.WriteString(line)
		}
		if newlineIndex < 0 {
			break
		}
		remaining = remaining[newlineIndex+1:]
	}
}

// ExpressionStatement wraps a bare expression so it can be used where a
// Statement is required (for example, top-level call statements).
type ExpressionStatement struct {
	Expression Expression
}

// ToGDScript emits the wrapped expression at the requested indentation.
func (e ExpressionStatement) ToGDScript(level int) string {
	var builder strings.Builder
	e.writeGDScript(&builder, level)
	return builder.String()
}

func (e ExpressionStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	writeNode(builder, e.Expression, 0)
}

func (e ExpressionStatement) writeCanonicalGDScript(builder *strings.Builder, level int) {
	callExpression, isCall := e.Expression.(CallExpr)
	if !isCall || len(callExpression.Arguments) == 0 {
		e.writeGDScript(builder, level)
		return
	}
	lineStart := builder.Len()
	writeIndent(builder, level)
	callExpression.writeGDScript(builder, 0)
	if (builder.Len()-lineStart)+level*3 <= canonicalMaxLineLength {
		return
	}
	trimmed := builder.String()[:lineStart]
	builder.Reset()
	builder.WriteString(trimmed)
	writeIndent(builder, level)
	callExpression.writeWrappedCall(builder, level)
}

func (ExpressionStatement) statement() {}

// VarDeclaration renders a `var` (or `const` when IsConst is true) declaration.
// When TypeHint is set the assignment uses `=`; when only InitialValue is set
// the declaration uses `:=` to request type inference.
type VarDeclaration struct {
	Annotations  []string
	Name         string
	TypeHint     string
	InitialValue Expression
	Setter       string
	IsConst      bool
}

// ToGDScript emits the declaration with appropriate type hint and operator.
func (v VarDeclaration) ToGDScript(level int) string {
	var builder strings.Builder
	v.writeGDScript(&builder, level)
	return builder.String()
}

func (v VarDeclaration) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	for _, annotation := range v.Annotations {
		builder.WriteByte('@')
		builder.WriteString(annotation)
		builder.WriteByte(' ')
	}
	if v.IsConst {
		builder.WriteString("const ")
	} else {
		builder.WriteString("var ")
	}
	builder.WriteString(v.Name)
	if v.TypeHint != "" {
		builder.WriteString(": ")
		builder.WriteString(v.TypeHint)
	}
	if v.InitialValue != nil {
		if v.TypeHint != "" {
			builder.WriteString(" = ")
		} else {
			builder.WriteString(" := ")
		}
		writeNode(builder, v.InitialValue, 0)
	}
	if v.Setter != "" {
		builder.WriteString(":\n")
		writeIndent(builder, level+1)
		builder.WriteString("set = ")
		builder.WriteString(v.Setter)
	}
}

func (v VarDeclaration) writeCanonicalGDScript(builder *strings.Builder, level int) {
	callExpression, isCall := v.InitialValue.(CallExpr)
	if !isCall || len(callExpression.Arguments) == 0 || v.Setter != "" {
		v.writeGDScript(builder, level)
		return
	}
	lineStart := builder.Len()
	v.writeGDScript(builder, level)
	if (builder.Len()-lineStart)+level*3 <= canonicalMaxLineLength {
		return
	}
	trimmed := builder.String()[:lineStart]
	builder.Reset()
	builder.WriteString(trimmed)
	writeIndent(builder, level)
	for _, annotation := range v.Annotations {
		builder.WriteByte('@')
		builder.WriteString(annotation)
		builder.WriteByte(' ')
	}
	if v.IsConst {
		builder.WriteString("const ")
	} else {
		builder.WriteString("var ")
	}
	builder.WriteString(v.Name)
	if v.TypeHint != "" {
		builder.WriteString(": ")
		builder.WriteString(v.TypeHint)
		builder.WriteString(" = ")
	} else {
		builder.WriteString(" := ")
	}
	callExpression.writeWrappedCall(builder, level)
}

func (VarDeclaration) statement() {}

// Assignment renders an assignment statement. Operator defaults to `=` when
// empty; compound operators such as `+=` may be supplied directly.
type Assignment struct {
	Target   Expression
	Value    Expression
	Operator string
}

// ToGDScript emits `target op value` at the requested indentation.
func (a Assignment) ToGDScript(level int) string {
	var builder strings.Builder
	a.writeGDScript(&builder, level)
	return builder.String()
}

func (a Assignment) writeGDScript(builder *strings.Builder, level int) {
	operator := a.Operator
	if operator == "" {
		operator = "="
	}
	writeIndent(builder, level)
	writeNode(builder, a.Target, 0)
	builder.WriteByte(' ')
	builder.WriteString(operator)
	builder.WriteByte(' ')
	writeNode(builder, a.Value, 0)
}

func (a Assignment) writeCanonicalGDScript(builder *strings.Builder, level int) {
	callExpression, isCall := a.Value.(CallExpr)
	if !isCall || len(callExpression.Arguments) == 0 {
		a.writeGDScript(builder, level)
		return
	}
	lineStart := builder.Len()
	a.writeGDScript(builder, level)
	if (builder.Len()-lineStart)+level*3 <= canonicalMaxLineLength {
		return
	}
	trimmed := builder.String()[:lineStart]
	builder.Reset()
	builder.WriteString(trimmed)
	operator := a.Operator
	if operator == "" {
		operator = "="
	}
	writeIndent(builder, level)
	writeNode(builder, a.Target, 0)
	builder.WriteByte(' ')
	builder.WriteString(operator)
	builder.WriteByte(' ')
	callExpression.writeWrappedCall(builder, level)
}

func (Assignment) statement() {}

// ReturnStatement renders a `return` statement, optionally with a value.
type ReturnStatement struct {
	Value Expression
}

// ToGDScript emits `return` or `return value` at the requested indentation.
func (r ReturnStatement) ToGDScript(level int) string {
	var builder strings.Builder
	r.writeGDScript(&builder, level)
	return builder.String()
}

func (r ReturnStatement) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	if r.Value == nil {
		builder.WriteString("return")
		return
	}
	builder.WriteString("return ")
	writeNode(builder, r.Value, 0)
}

func (ReturnStatement) statement() {}
