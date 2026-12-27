package gdast

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// RawExpression embeds an opaque snippet of GDScript source in expression
// position. Multi-line snippets have non-blank lines prefixed with the
// requested indentation; blank lines remain empty.
type RawExpression struct {
	Code string
}

// ToGDScript prefixes every non-blank line of Code with the requested
// indentation, preserving relative tabs already present in the snippet.
func (r RawExpression) ToGDScript(level int) string {
	if level == 0 {
		return r.Code
	}
	var builder strings.Builder
	builder.Grow(len(r.Code) + level*2)
	r.writeGDScript(&builder, level)
	return builder.String()
}

func (r RawExpression) writeGDScript(builder *strings.Builder, level int) {
	if level == 0 {
		builder.WriteString(r.Code)
		return
	}
	writeIndentedRaw(builder, r.Code, level)
}

func (RawExpression) expression() {}

// Literal is a literal value with automatic GDScript formatting. It handles
// nil -> "null", bool -> "true"/"false", smart-quoted strings, INF/NAN for
// special floats, and standard numeric formatting.
//
// Float formatting note: Go's strconv.FormatFloat(v, 'g', -1, 64) is used for
// regular float64 values. This matches Python's str(f) for typical values
// (e.g. 3.14) but may diverge for large magnitudes (e.g. 1.5e10 produces
// "1.5e+10" in Go vs. "15000000000.0" in Python). The common proto-default
// cases round-trip identically.
type Literal struct {
	Value any
}

// ToGDScript formats the underlying value as GDScript source.
func (l Literal) ToGDScript(_ int) string {
	switch v := l.Value.(type) {
	case nil:
		return "null"
	case bool:
		if v {
			return "true"
		}
		return "false"
	case string:
		hasDouble := strings.ContainsRune(v, '"')
		hasSingle := strings.ContainsRune(v, '\'')
		if hasDouble && !hasSingle {
			return "'" + v + "'"
		}
		if hasDouble && hasSingle {
			escaped := strings.ReplaceAll(v, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			return `"` + escaped + `"`
		}
		return `"` + v + `"`
	case float64:
		return formatFloat(v)
	case float32:
		return formatFloat(float64(v))
	case int:
		return strconv.FormatInt(int64(v), 10)
	case int8:
		return strconv.FormatInt(int64(v), 10)
	case int16:
		return strconv.FormatInt(int64(v), 10)
	case int32:
		return strconv.FormatInt(int64(v), 10)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint:
		return strconv.FormatUint(uint64(v), 10)
	case uint8:
		return strconv.FormatUint(uint64(v), 10)
	case uint16:
		return strconv.FormatUint(uint64(v), 10)
	case uint32:
		return strconv.FormatUint(uint64(v), 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	default:
		return fmt.Sprint(v)
	}
}

func (l Literal) writeGDScript(builder *strings.Builder, _ int) {
	builder.WriteString(l.ToGDScript(0))
}

func (Literal) expression() {}

func formatFloat(v float64) string {
	if math.IsInf(v, 1) {
		return "INF"
	}
	if math.IsInf(v, -1) {
		return "-INF"
	}
	if math.IsNaN(v) {
		return "NAN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// Variable is a variable reference by name.
type Variable struct {
	Name string
}

// ToGDScript returns the variable name unchanged.
func (v Variable) ToGDScript(_ int) string { return v.Name }

func (v Variable) writeGDScript(builder *strings.Builder, _ int) {
	builder.WriteString(v.Name)
}

func (Variable) expression() {}

// BinaryOp is a binary operation joining two expressions with an operator.
type BinaryOp struct {
	Left  Expression
	Op    string
	Right Expression
}

// ToGDScript renders the operands separated by the operator with single spaces.
func (b BinaryOp) ToGDScript(_ int) string {
	var builder strings.Builder
	b.writeGDScript(&builder, 0)
	return builder.String()
}

func (b BinaryOp) writeGDScript(builder *strings.Builder, _ int) {
	writeNode(builder, b.Left, 0)
	builder.WriteByte(' ')
	builder.WriteString(b.Op)
	builder.WriteByte(' ')
	writeNode(builder, b.Right, 0)
}

func (BinaryOp) expression() {}

// UnaryOp is a unary operation. Word operators ("not", "await") are followed
// by a space; symbolic operators are not.
type UnaryOp struct {
	Op      string
	Operand Expression
}

// ToGDScript renders the operator and operand with the appropriate spacing.
func (u UnaryOp) ToGDScript(_ int) string {
	var builder strings.Builder
	u.writeGDScript(&builder, 0)
	return builder.String()
}

func (u UnaryOp) writeGDScript(builder *strings.Builder, _ int) {
	builder.WriteString(u.Op)
	if u.Op == "not" || u.Op == "await" {
		builder.WriteByte(' ')
	}
	writeNode(builder, u.Operand, 0)
}

func (UnaryOp) expression() {}

// CallExpr is a function or method call. Function may be a string (bare name)
// or an Expression (for method chains and computed callees).
type CallExpr struct {
	Function  any
	Arguments []Expression
}

// ToGDScript renders the call as `function(arg1, arg2, ...)`.
func (c CallExpr) ToGDScript(_ int) string {
	var builder strings.Builder
	c.writeGDScript(&builder, 0)
	return builder.String()
}

func (c CallExpr) writeGDScript(builder *strings.Builder, _ int) {
	switch functionValue := c.Function.(type) {
	case string:
		builder.WriteString(functionValue)
	case Expression:
		writeNode(builder, functionValue, 0)
	default:
		_, _ = fmt.Fprint(builder, functionValue)
	}
	builder.WriteByte('(')
	for index, argument := range c.Arguments {
		if index > 0 {
			builder.WriteString(", ")
		}
		writeNode(builder, argument, 0)
	}
	builder.WriteByte(')')
}

func (c CallExpr) writeWrappedCall(builder *strings.Builder, statementLevel int) {
	switch functionValue := c.Function.(type) {
	case string:
		builder.WriteString(functionValue)
	case Expression:
		writeNode(builder, functionValue, 0)
	default:
		_, _ = fmt.Fprint(builder, functionValue)
	}
	builder.WriteString("(\n")
	for index, argument := range c.Arguments {
		if index > 0 {
			builder.WriteString(",\n")
		}
		writeIndent(builder, statementLevel+2)
		writeNode(builder, argument, 0)
	}
	builder.WriteByte('\n')
	writeIndent(builder, statementLevel)
	builder.WriteByte(')')
}

func (CallExpr) expression() {}

// GetAttr is an attribute access via dot notation.
type GetAttr struct {
	Object    Expression
	Attribute string
}

// ToGDScript renders the access as `object.attribute`.
func (g GetAttr) ToGDScript(_ int) string {
	var builder strings.Builder
	g.writeGDScript(&builder, 0)
	return builder.String()
}

func (g GetAttr) writeGDScript(builder *strings.Builder, _ int) {
	writeNode(builder, g.Object, 0)
	builder.WriteByte('.')
	builder.WriteString(g.Attribute)
}

func (GetAttr) expression() {}

// Subscript is a subscript access via brackets.
type Subscript struct {
	Object Expression
	Key    Expression
}

// ToGDScript renders the access as `object[key]`.
func (s Subscript) ToGDScript(_ int) string {
	var builder strings.Builder
	s.writeGDScript(&builder, 0)
	return builder.String()
}

func (s Subscript) writeGDScript(builder *strings.Builder, _ int) {
	writeNode(builder, s.Object, 0)
	builder.WriteByte('[')
	writeNode(builder, s.Key, 0)
	builder.WriteByte(']')
}

func (Subscript) expression() {}

// Array is an array literal rendered inline.
type Array struct {
	Elements []Expression
}

// ToGDScript renders the elements as `[a, b, c]`, or `[]` when empty.
func (a Array) ToGDScript(_ int) string {
	if len(a.Elements) == 0 {
		return "[]"
	}
	var builder strings.Builder
	a.writeGDScript(&builder, 0)
	return builder.String()
}

func (a Array) writeGDScript(builder *strings.Builder, _ int) {
	if len(a.Elements) == 0 {
		builder.WriteString("[]")
		return
	}
	builder.WriteByte('[')
	for index, element := range a.Elements {
		if index > 0 {
			builder.WriteString(", ")
		}
		writeNode(builder, element, 0)
	}
	builder.WriteByte(']')
}

func (Array) expression() {}

// DictPair is a single key/value pair within a Dictionary literal.
type DictPair struct {
	Key   Expression
	Value Expression
}

// Dictionary is a dictionary literal rendered inline.
type Dictionary struct {
	Pairs []DictPair
}

// ToGDScript renders the pairs as `{k: v, ...}`, or `{}` when empty.
func (d Dictionary) ToGDScript(_ int) string {
	if len(d.Pairs) == 0 {
		return "{}"
	}
	var builder strings.Builder
	d.writeGDScript(&builder, 0)
	return builder.String()
}

func (d Dictionary) writeGDScript(builder *strings.Builder, _ int) {
	if len(d.Pairs) == 0 {
		builder.WriteString("{}")
		return
	}
	builder.WriteByte('{')
	for index, pair := range d.Pairs {
		if index > 0 {
			builder.WriteString(", ")
		}
		writeNode(builder, pair.Key, 0)
		builder.WriteString(": ")
		writeNode(builder, pair.Value, 0)
	}
	builder.WriteByte('}')
}

func (Dictionary) expression() {}

// TypeCast is a type cast using the `as` keyword.
type TypeCast struct {
	Value    Expression
	TypeName string
}

// ToGDScript renders the cast as `value as TypeName`.
func (t TypeCast) ToGDScript(_ int) string {
	var builder strings.Builder
	t.writeGDScript(&builder, 0)
	return builder.String()
}

func (t TypeCast) writeGDScript(builder *strings.Builder, _ int) {
	writeNode(builder, t.Value, 0)
	builder.WriteString(" as ")
	builder.WriteString(t.TypeName)
}

func (TypeCast) expression() {}

// TernaryOp is a ternary conditional expression rendered as
// `true_value if condition else false_value`.
type TernaryOp struct {
	Condition  Expression
	TrueValue  Expression
	FalseValue Expression
}

// ToGDScript renders the ternary in GDScript order.
func (t TernaryOp) ToGDScript(_ int) string {
	var builder strings.Builder
	t.writeGDScript(&builder, 0)
	return builder.String()
}

func (t TernaryOp) writeGDScript(builder *strings.Builder, _ int) {
	writeNode(builder, t.TrueValue, 0)
	builder.WriteString(" if ")
	writeNode(builder, t.Condition, 0)
	builder.WriteString(" else ")
	writeNode(builder, t.FalseValue, 0)
}

func (TernaryOp) expression() {}

// Parenthesized wraps an inner expression in parentheses so operator
// precedence is preserved explicitly when rendered.
type Parenthesized struct {
	Expression Expression
}

// ToGDScript renders `(expression)`.
func (p Parenthesized) ToGDScript(_ int) string {
	var builder strings.Builder
	p.writeGDScript(&builder, 0)
	return builder.String()
}

func (p Parenthesized) writeGDScript(builder *strings.Builder, _ int) {
	builder.WriteByte('(')
	writeNode(builder, p.Expression, 0)
	builder.WriteByte(')')
}

func (Parenthesized) expression() {}

// HexLiteral renders an unsigned integer in lowercase hexadecimal form
// (`0x...`).
type HexLiteral struct {
	Value uint64
}

// ToGDScript formats Value as a `0x`-prefixed lowercase hexadecimal literal.
func (h HexLiteral) ToGDScript(_ int) string {
	return "0x" + strconv.FormatUint(h.Value, 16)
}

func (h HexLiteral) writeGDScript(builder *strings.Builder, _ int) {
	builder.WriteString("0x")
	var digits [16]byte
	builder.Write(strconv.AppendUint(digits[:0], h.Value, 16))
}

func (HexLiteral) expression() {}
