package gdast

import (
	"strconv"
	"strings"
)

const canonicalMaxLineLength = 100

// GDScript is the root container for a GDScript file. Items are joined with
// newlines when rendered.
type GDScript struct {
	Items []Node
}

// ToGDScript renders each item on its own line at the given indent level.
func (s GDScript) ToGDScript(indentLevel int) string {
	var builder strings.Builder
	s.writeGDScript(&builder, indentLevel)
	return builder.String()
}

func (s GDScript) writeGDScript(builder *strings.Builder, indentLevel int) {
	for index, item := range s.Items {
		if index > 0 {
			builder.WriteByte('\n')
		}
		writeNode(builder, item, indentLevel)
	}
}

// Parameter represents a function or signal parameter. It is rendered inline
// by the containing Function or SignalDefinition rather than as a Node.
type Parameter struct {
	Name     string
	TypeHint string
	Default  Expression
}

// Render returns the textual form of the parameter (no indentation): name,
// optionally followed by a type hint and/or default value.
func (p Parameter) Render() string {
	var builder strings.Builder
	p.writeParameter(&builder)
	return builder.String()
}

func (p Parameter) writeParameter(builder *strings.Builder) {
	builder.WriteString(p.Name)
	if p.TypeHint != "" {
		builder.WriteString(": ")
		builder.WriteString(p.TypeHint)
	}
	if p.Default != nil {
		builder.WriteString(" = ")
		writeNode(builder, p.Default, 0)
	}
}

func writeParameters(builder *strings.Builder, parameters []Parameter) {
	for index := range parameters {
		if index > 0 {
			builder.WriteString(", ")
		}
		parameters[index].writeParameter(builder)
	}
}

// Function defines a GDScript function with optional parameters, return type,
// and static modifier. An empty Body emits a `pass` statement.
type Function struct {
	Name       string
	Parameters []Parameter
	Body       []Statement
	ReturnType string
	IsStatic   bool
}

// ToGDScript renders the function signature and indented body.
func (f Function) ToGDScript(level int) string {
	var builder strings.Builder
	f.writeGDScript(&builder, level)
	return builder.String()
}

func (f Function) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	if f.IsStatic {
		builder.WriteString("static ")
	}
	builder.WriteString("func ")
	builder.WriteString(f.Name)
	builder.WriteByte('(')
	writeParameters(builder, f.Parameters)
	builder.WriteByte(')')
	if f.ReturnType != "" {
		builder.WriteString(" -> ")
		builder.WriteString(f.ReturnType)
	}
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

func (f Function) writeCanonicalGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	if f.IsStatic {
		builder.WriteString("static ")
	}
	builder.WriteString("func ")
	builder.WriteString(f.Name)
	builder.WriteByte('(')
	writeParameters(builder, f.Parameters)
	builder.WriteByte(')')
	if f.ReturnType != "" {
		builder.WriteString(" -> ")
		builder.WriteString(f.ReturnType)
	}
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

func (Function) statement() {}

// EnumValue is a single entry within an EnumDefinition. A nil Value means the
// member uses GDScript auto-incrementation.
type EnumValue struct {
	Name  string
	Value *int
}

// EnumDefinition renders a GDScript `enum` block. An empty Name produces an
// anonymous enum.
type EnumDefinition struct {
	Name   string
	Values []EnumValue
}

// ToGDScript renders the enum across multiple lines with comma separators.
func (e EnumDefinition) ToGDScript(level int) string {
	var builder strings.Builder
	e.writeGDScript(&builder, level)
	return builder.String()
}

func (e EnumDefinition) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("enum")
	if e.Name != "" {
		builder.WriteByte(' ')
		builder.WriteString(e.Name)
	}
	builder.WriteString(" {")
	for index, value := range e.Values {
		builder.WriteByte('\n')
		writeIndent(builder, level+1)
		builder.WriteString(value.Name)
		if value.Value != nil {
			builder.WriteString(" = ")
			builder.WriteString(strconv.Itoa(*value.Value))
		}
		if index < len(e.Values)-1 {
			builder.WriteByte(',')
		}
	}
	builder.WriteByte('\n')
	writeIndent(builder, level)
	builder.WriteByte('}')
}

func (e EnumDefinition) writeCanonicalGDScript(builder *strings.Builder, level int) {
	if len(e.Values) == 0 {
		writeIndent(builder, level)
		builder.WriteString("enum")
		if e.Name != "" {
			builder.WriteByte(' ')
			builder.WriteString(e.Name)
		}
		builder.WriteString(" {}")
		return
	}

	singleLineLength := level*4 + len("enum")
	if e.Name != "" {
		singleLineLength += 1 + len(e.Name)
	}
	singleLineLength += len(" { ") + len(" }")
	var numberScratch [20]byte
	for index, value := range e.Values {
		if index > 0 {
			singleLineLength += len(", ")
		}
		singleLineLength += len(value.Name)
		if value.Value != nil {
			digits := strconv.AppendInt(numberScratch[:0], int64(*value.Value), 10)
			singleLineLength += len(" = ") + len(digits)
		}
	}

	writeIndent(builder, level)
	builder.WriteString("enum")
	if e.Name != "" {
		builder.WriteByte(' ')
		builder.WriteString(e.Name)
	}
	if singleLineLength <= canonicalMaxLineLength {
		builder.WriteString(" { ")
		for index, value := range e.Values {
			if index > 0 {
				builder.WriteString(", ")
			}
			builder.WriteString(value.Name)
			if value.Value != nil {
				builder.WriteString(" = ")
				builder.Write(strconv.AppendInt(numberScratch[:0], int64(*value.Value), 10))
			}
		}
		builder.WriteString(" }")
		return
	}

	builder.WriteString(" {")
	for _, value := range e.Values {
		builder.WriteByte('\n')
		writeIndent(builder, level+1)
		builder.WriteString(value.Name)
		if value.Value != nil {
			builder.WriteString(" = ")
			builder.Write(strconv.AppendInt(numberScratch[:0], int64(*value.Value), 10))
		}
		builder.WriteByte(',')
	}
	builder.WriteByte('\n')
	writeIndent(builder, level)
	builder.WriteByte('}')
}

func (EnumDefinition) statement() {}

// SignalDefinition renders a GDScript `signal` declaration with optional
// parameters.
type SignalDefinition struct {
	Name       string
	Parameters []Parameter
}

// ToGDScript renders `signal name` or `signal name(params)`.
func (s SignalDefinition) ToGDScript(level int) string {
	var builder strings.Builder
	s.writeGDScript(&builder, level)
	return builder.String()
}

func (s SignalDefinition) writeGDScript(builder *strings.Builder, level int) {
	writeIndent(builder, level)
	builder.WriteString("signal ")
	builder.WriteString(s.Name)
	if len(s.Parameters) > 0 {
		builder.WriteByte('(')
		writeParameters(builder, s.Parameters)
		builder.WriteByte(')')
	}
}

func (SignalDefinition) statement() {}

// ClassDefinition models either a top-level GDScript file (when Name is empty)
// or a nested `class` block. Top-level definitions emit `class_name` and
// `extends` directives at the file scope, followed by an optional header
// comment block.
type ClassDefinition struct {
	Name               string
	Extends            string
	ClassNameDirective string
	// LeadingComment is a comment block emitted above the class_name
	// directive, with no blank line between it and class_name. It exists for
	// directives that must be the file's first line to take effect, such as a
	// gdkit lint suppression covering a diagnostic reported at line 1.
	// Ignored for nested classes.
	LeadingComment string
	HeaderComment  string
	Statements     []Node
	// TightStatements disables the automatic blank line that would otherwise
	// be inserted between adjacent statements. When true, the caller controls
	// spacing entirely via EmptyLine entries in Statements.
	TightStatements bool
}

// suppressAutoBlank reports whether the automatic blank line between two
// adjacent statements should be omitted. Field declarations group tightly with
// each other and with their immediately preceding section comment.
func suppressAutoBlank(prev, next Node) bool {
	_, nextIsVar := next.(VarDeclaration)
	if !nextIsVar {
		return false
	}
	switch prev.(type) {
	case VarDeclaration, Comment:
		return true
	}
	return false
}

// ToGDScript renders the class header (if any) followed by the body.
func (c ClassDefinition) ToGDScript(level int) string {
	var builder strings.Builder
	builder.Grow(len(c.Statements) * 96)
	c.writeGDScript(&builder, level)
	return builder.String()
}

// RenderCanonical renders a top-level class directly using GodotStyle top-level
// spacing, single-line short enums, and a trailing newline so already-wrapped
// files match gdparser's canonical formatter output on the first pass.
func (c ClassDefinition) RenderCanonical() string {
	var builder strings.Builder
	builder.Grow(len(c.Statements)*128 + 128)
	c.writeClass(&builder, 0, true)
	builder.WriteByte('\n')
	return builder.String()
}

func (c ClassDefinition) writeGDScript(builder *strings.Builder, level int) {
	c.writeClass(builder, level, false)
}

func isFunctionNode(node Node) bool {
	_, ok := node.(Function)
	return ok
}

func (c ClassDefinition) writeClass(builder *strings.Builder, level int, canonicalStyle bool) {
	bodyIndent := level
	wroteHeaderItem := false

	if c.Name == "" {
		if c.LeadingComment != "" {
			writeCommentBlock(builder, c.LeadingComment, 0, "#")
			wroteHeaderItem = true
		}
		if c.ClassNameDirective != "" {
			if wroteHeaderItem {
				builder.WriteByte('\n')
			}
			builder.WriteString("class_name ")
			builder.WriteString(c.ClassNameDirective)
			builder.WriteByte('\n')
			wroteHeaderItem = true
		}
		if c.Extends != "" {
			if wroteHeaderItem {
				builder.WriteByte('\n')
			}
			builder.WriteString("extends ")
			builder.WriteString(c.Extends)
			builder.WriteByte('\n')
			wroteHeaderItem = true
		}
		if c.HeaderComment != "" {
			if wroteHeaderItem {
				builder.WriteByte('\n')
			}
			writeCommentBlock(builder, c.HeaderComment, 0, "#")
			builder.WriteByte('\n')
			wroteHeaderItem = true
		}
	} else {
		writeIndent(builder, level)
		builder.WriteString("class ")
		builder.WriteString(c.Name)
		if c.Extends != "" {
			builder.WriteString(" extends ")
			builder.WriteString(c.Extends)
		}
		builder.WriteByte(':')
		wroteHeaderItem = true
		bodyIndent = level + 1
	}

	if len(c.Statements) == 0 {
		if c.Name == "" && wroteHeaderItem {
			text := builder.String()
			if strings.HasSuffix(text, "\n") {
				builder.Reset()
				builder.WriteString(strings.TrimSuffix(text, "\n"))
			}
		}
		return
	}

	if wroteHeaderItem {
		if canonicalStyle && c.Name == "" && isFunctionNode(c.Statements[0]) {
			builder.WriteString("\n\n")
		} else {
			builder.WriteByte('\n')
		}
	}

	for index, statement := range c.Statements {
		if canonicalStyle {
			writeCanonicalNode(builder, statement, bodyIndent)
		} else {
			writeNode(builder, statement, bodyIndent)
		}
		if index < len(c.Statements)-1 {
			nextStatement := c.Statements[index+1]
			builder.WriteByte('\n')
			if !c.TightStatements && !suppressAutoBlank(statement, nextStatement) {
				if canonicalStyle && (isFunctionNode(statement) || isFunctionNode(nextStatement)) {
					builder.WriteString("\n\n")
				} else {
					builder.WriteByte('\n')
				}
			}
		}
	}
}
