package generator

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

// fromTextEnclosingLocals lists identifiers already in scope at a field match
// arm inside `from_text`, so allocated per-site locals never shadow them.
var fromTextEnclosingLocals = []string{
	"depth",
	"field_name",
	"name_result",
	"pos",
	"str_result",
	"text",
}

// allocateFromTextBytesLocals assigns a unique typed local variable name per
// `bytes` field emission site in `from_text`, checked against the generated
// class's declaration namespace and enclosing `from_text` locals.
func (g *generator) allocateFromTextBytesLocals(
	message *ast.Message,
	resource bool,
	accessors accessorNames,
) map[*ast.Field]string {
	used := g.messageDeclarationNamespace(message, resource, accessors)
	for _, nativeMethod := range sortedNativeMethods() {
		used[nativeMethod] = true
	}
	for _, baseMember := range g.baseClassNames.allocatedIdentifiers() {
		used[baseMember] = true
	}
	for _, localName := range fromTextEnclosingLocals {
		used[localName] = true
	}

	result := map[*ast.Field]string{}
	allocateForField := func(field *ast.Field) {
		if field.Repeated || field.FieldType != "bytes" {
			return
		}
		candidate := "text_value"
		for suffix := 2; used[candidate]; suffix++ {
			candidate = "text_value_" + strconv.Itoa(suffix)
		}
		used[candidate] = true
		result[field] = candidate
	}

	for _, field := range message.Fields {
		allocateForField(field)
	}
	for _, oneof := range message.Oneofs {
		for _, field := range oneof.Fields {
			allocateForField(field)
		}
	}
	return result
}

func sortedNativeMethods() []string {
	methods := make([]string, 0, len(resourceNativeMethods))
	for method := range resourceNativeMethods {
		methods = append(methods, method)
	}
	return methods
}

// generateFromText emits the `from_text` method that parses the protobuf text
// format produced by `to_text` and populates the message's fields. Each field
// is dispatched in a `match` block keyed on its declared name; unknown fields
// are skipped (with brace-balanced traversal of nested messages).
//
// The body is assembled as a single gdast.RawStatement because the per-field
// snippets are highly templated and byte-identity to the upstream Python
// generator is the primary correctness criterion for this method.
func (g *generator) generateFromText(
	m *ast.Message,
	declarationNamespace map[string]bool,
	bytesLocals map[*ast.Field]string,
) gdast.Function {
	if isEmptyMessage(m) {
		return gdast.Function{
			Name:       "from_text",
			Parameters: []gdast.Parameter{{Name: "_text", TypeHint: "String"}},
			ReturnType: "ProtoCoreUtils.ProtobufError",
			Body: []gdast.Statement{gdast.RawStatement{Code: `"""Deserialize message from protobuf text format."""` + "\n" +
				"return ProtoCoreUtils.ProtobufError.NO_ERRORS"}},
		}
	}

	var b strings.Builder
	b.WriteString(`"""Deserialize message from protobuf text format."""` + "\n")
	b.WriteString("var pos: int = 0\n")
	b.WriteString("\n")
	b.WriteString("while pos < text.length():\n")
	b.WriteString("\t# Skip whitespace and comments\n")
	b.WriteString("\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\tif pos >= text.length():\n")
	b.WriteString("\t\tbreak\n")
	b.WriteString("\n")
	b.WriteString("\t# Parse field name\n")
	b.WriteString("\tvar name_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_identifier(text, pos)\n")
	b.WriteString("\tif \"error\" in name_result:\n")
	b.WriteString("\t\tpush_error(name_result[\"error\"])\n")
	b.WriteString("\t\treturn ProtoCoreUtils.ProtobufError.UNDEFINED_STATE\n")
	b.WriteString("\tvar field_name: String = name_result[\"value\"]\n")
	b.WriteString("\tpos = name_result[\"pos\"]\n")
	b.WriteString("\n")
	b.WriteString("\t# Skip whitespace before colon\n")
	b.WriteString("\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\n")
	b.WriteString("\t# Match field name and parse value\n")
	b.WriteString("\tmatch field_name:\n")

	// Field cases (declaration order: regular fields, oneof fields, map fields).
	for _, f := range m.Fields {
		b.WriteString(g.fromTextFieldCase(f, nil, bytesLocals))
	}
	for _, oneof := range m.Oneofs {
		for _, f := range oneof.Fields {
			transition := g.newOneofTransition(oneof, f, declarationNamespace)
			b.WriteString(g.fromTextFieldCase(f, transition, bytesLocals))
		}
	}
	for _, mf := range m.Maps {
		b.WriteString(g.fromTextMapCase(mf))
	}

	// Default unknown-field case.
	b.WriteString("\t\t_:\n")
	b.WriteString("\t\t\t# Unknown field - skip it\n")
	b.WriteString("\t\t\tpush_warning(\"Unknown field: \" + field_name)\n")
	b.WriteString("\t\t\t# Try to skip the value\n")
	b.WriteString("\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\t\t\tif pos < text.length() and text[pos] == \":\":\n")
	b.WriteString("\t\t\t\tpos = pos + 1\n")
	b.WriteString("\t\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\t\t\t\tif pos < text.length() and text[pos] == \"{\":\n")
	b.WriteString("\t\t\t\t\t# Skip message body\n")
	b.WriteString("\t\t\t\t\tvar depth: int = 1\n")
	b.WriteString("\t\t\t\t\tpos = pos + 1\n")
	b.WriteString("\t\t\t\t\twhile pos < text.length() and depth > 0:\n")
	b.WriteString("\t\t\t\t\t\tif text[pos] == \"{\":\n")
	b.WriteString("\t\t\t\t\t\t\tdepth = depth + 1\n")
	b.WriteString("\t\t\t\t\t\telif text[pos] == \"}\":\n")
	b.WriteString("\t\t\t\t\t\t\tdepth = depth - 1\n")
	b.WriteString("\t\t\t\t\t\tpos = pos + 1\n")
	b.WriteString("\t\t\t\telse:\n")
	b.WriteString("\t\t\t\t\t# Skip to next field\n")
	b.WriteString("\t\t\t\t\twhile pos < text.length() and text[pos] not in [\"\\n\", \"#\"]:\n")
	b.WriteString("\t\t\t\t\t\tpos = pos + 1\n")
	b.WriteString("\n")
	b.WriteString("return ProtoCoreUtils.ProtobufError.NO_ERRORS")

	return gdast.Function{
		Name:       "from_text",
		Parameters: []gdast.Parameter{{Name: "text", TypeHint: "String"}},
		ReturnType: "ProtoCoreUtils.ProtobufError",
		Body:       []gdast.Statement{gdast.RawStatement{Code: b.String()}},
	}
}

// fromTextFieldCase emits the `match` case for a single field. Indentation is
// relative to the function body root (two tabs lead each line, since the case
// body lives inside `match` inside `while`).
func (g *generator) fromTextFieldCase(
	f *ast.Field,
	transition *oneofTransition,
	bytesLocals map[*ast.Field]string,
) string {
	var b strings.Builder
	b.WriteString("\t\t\"" + f.Name + "\":\n")
	b.WriteString("\t\t\t# Parse colon\n")
	b.WriteString("\t\t\tif pos < text.length() and text[pos] == \":\":\n")
	b.WriteString("\t\t\t\tpos = pos + 1\n")
	b.WriteString("\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\n")

	targetVar := g.fieldStorageVar(f)
	if transition != nil {
		targetVar = transition.storageVar
	}

	switch {
	case f.Repeated && isMessageType(f):
		b.WriteString(g.fromTextRepeatedMessageBody(f))
	case f.Repeated && f.FieldType == "string":
		b.WriteString(fromTextStringBody(targetVar, nil, true))
	case f.Repeated:
		// Generic repeated scalar fallback (numbers).
		b.WriteString(fromTextScalarBody(targetVar, nil, true))
	case f.FieldType == "string":
		b.WriteString(fromTextStringBody(targetVar, transition, false))
	case f.FieldType == "bytes":
		localValueName, ok := bytesLocals[f]
		if !ok || localValueName == "" {
			g.recordError(fmt.Errorf("field %q in %s: missing allocated from_text local name", f.Name, g.sourceName))
			return ""
		}
		b.WriteString(fromTextBytesBody(targetVar, transition, localValueName))
	case f.FieldType == "float" || f.FieldType == "double":
		b.WriteString(fromTextFloatBody(targetVar, transition))
	case f.FieldType == "bool":
		b.WriteString(fromTextBoolBody(targetVar, transition))
	case isEnumType(f):
		b.WriteString(fromTextEnumBody(f, targetVar, transition, g.renderedFieldType(f)))
	case isMessageType(f):
		b.WriteString(g.fromTextMessageBody(f, targetVar, transition))
	default:
		// Integer-like scalars: int32, int64, uint*, sint*, fixed*.
		b.WriteString(fromTextScalarBody(targetVar, transition, false))
	}
	if tracksScalarPresence(f) {
		b.WriteString("\t\t\t" + g.presenceVar(f) + " = true\n")
	}
	return b.String()
}

func isEnumType(f *ast.Field) bool {
	return f.IsEnum
}

func isMessageType(f *ast.Field) bool {
	if _, ok := scalarTypeMap[f.FieldType]; ok {
		return false
	}
	return !f.IsEnum
}

func fromTextStringBody(targetVar string, transition *oneofTransition, repeated bool) string {
	var b strings.Builder
	b.WriteString("\t\t\tvar str_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_string_literal(text, pos)\n")
	b.WriteString("\t\t\tif \"error\" in str_result:\n")
	b.WriteString("\t\t\t\treturn ProtoCoreUtils.ProtobufError.UNDEFINED_STATE\n")
	if repeated {
		b.WriteString("\t\t\t" + targetVar + ".append(str_result[\"value\"])\n")
	} else {
		b.WriteString(transition.line("\t\t\t"))
		b.WriteString("\t\t\t" + targetVar + " = str_result[\"value\"]\n")
	}
	b.WriteString("\t\t\tpos = str_result[\"pos\"]\n")
	return b.String()
}

// fromTextBytesBody parses a quoted string literal and stores it as the field's
// PackedByteArray via to_utf8_buffer(). to_text writes bytes as a quoted string
// (with escape_bytes_text_format), so this is a best-effort round-trip for
// ASCII/UTF-8 payloads; non-UTF-8 byte sequences won't survive intact, but the
// generated script still compiles, which is what kept us from generating it as
// a scalar number assignment.
func fromTextBytesBody(targetVar string, transition *oneofTransition, localValueName string) string {
	var b strings.Builder
	b.WriteString("\t\t\tvar str_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_string_literal(text, pos)\n")
	b.WriteString("\t\t\tif \"error\" in str_result:\n")
	b.WriteString("\t\t\t\treturn ProtoCoreUtils.ProtobufError.UNDEFINED_STATE\n")
	b.WriteString(transition.line("\t\t\t"))
	b.WriteString("\t\t\tvar " + localValueName + ": String = str_result[\"value\"]\n")
	b.WriteString("\t\t\t" + targetVar + " = " + localValueName + ".to_utf8_buffer()\n")
	b.WriteString("\t\t\tpos = str_result[\"pos\"]\n")
	return b.String()
}

func fromTextScalarBody(targetVar string, transition *oneofTransition, repeated bool) string {
	var b strings.Builder
	b.WriteString("\t\t\tvar num_result: ProtoCoreUtils.NumberParseResult = ProtoCoreUtils.parse_number(text, pos)\n")
	b.WriteString("\t\t\tif num_result.has_error():\n")
	b.WriteString("\t\t\t\treturn ProtoCoreUtils.ProtobufError.UNDEFINED_STATE\n")
	if repeated {
		b.WriteString("\t\t\t" + targetVar + ".append(num_result.int_value)\n")
	} else {
		b.WriteString(transition.line("\t\t\t"))
		b.WriteString("\t\t\t" + targetVar + " = num_result.int_value\n")
	}
	b.WriteString("\t\t\tpos = num_result.pos\n")
	return b.String()
}

func fromTextFloatBody(targetVar string, transition *oneofTransition) string {
	var b strings.Builder
	b.WriteString("\t\t\tvar float_result: ProtoCoreUtils.NumberParseResult\n")
	b.WriteString("\t\t\t# Check for special values or identifiers\n")
	b.WriteString("\t\t\tif pos < text.length() and (text[pos] in [\"i\", \"n\", \"-\", \"+\"] or not text[pos].is_valid_int()):\n")
	b.WriteString("\t\t\t\tvar id_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_identifier(text, pos)\n")
	b.WriteString("\t\t\t\tif \"value\" in id_result:\n")
	b.WriteString("\t\t\t\t\tvar id_value: String = id_result[\"value\"]\n")
	b.WriteString("\t\t\t\t\tvar id_pos: int = id_result[\"pos\"]\n")
	b.WriteString("\t\t\t\t\tmatch id_value:\n")
	b.WriteString("\t\t\t\t\t\t\"inf\":\n")
	b.WriteString("\t\t\t\t\t\t\tfloat_result = ProtoCoreUtils.NumberParseResult.from_float(INF, id_pos)\n")
	b.WriteString("\t\t\t\t\t\t\"nan\":\n")
	b.WriteString("\t\t\t\t\t\t\tfloat_result = ProtoCoreUtils.NumberParseResult.from_float(NAN, id_pos)\n")
	b.WriteString("\t\t\t\t\t\t_:\n")
	b.WriteString("\t\t\t\t\t\t\tfloat_result = ProtoCoreUtils.parse_number(text, pos)\n")
	b.WriteString("\t\t\t\telse:\n")
	b.WriteString("\t\t\t\t\tfloat_result = ProtoCoreUtils.parse_number(text, pos)\n")
	b.WriteString("\t\t\telse:\n")
	b.WriteString("\t\t\t\tfloat_result = ProtoCoreUtils.parse_number(text, pos)\n")
	b.WriteString("\t\t\tif float_result.has_error():\n")
	b.WriteString("\t\t\t\treturn ProtoCoreUtils.ProtobufError.UNDEFINED_STATE\n")
	b.WriteString(transition.line("\t\t\t"))
	b.WriteString("\t\t\t" + targetVar + " = float_result.float_value\n")
	b.WriteString("\t\t\tpos = float_result.pos\n")
	return b.String()
}

func fromTextBoolBody(targetVar string, transition *oneofTransition) string {
	var b strings.Builder
	b.WriteString("\t\t\tvar id_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_identifier(text, pos)\n")
	b.WriteString("\t\t\tif \"error\" in id_result:\n")
	b.WriteString("\t\t\t\treturn ProtoCoreUtils.ProtobufError.UNDEFINED_STATE\n")
	b.WriteString(transition.line("\t\t\t"))
	b.WriteString("\t\t\t" + targetVar + " = id_result[\"value\"] == \"true\"\n")
	b.WriteString("\t\t\tpos = id_result[\"pos\"]\n")
	return b.String()
}

func fromTextEnumBody(f *ast.Field, targetVar string, transition *oneofTransition, enumType string) string {
	var b strings.Builder
	b.WriteString("\t\t\t# Parse enum value (name or number)\n")
	b.WriteString("\t\t\tif pos < text.length() and not text[pos].is_valid_int() and text[pos] != \"-\":\n")
	b.WriteString("\t\t\t\t# Parse as identifier (enum name)\n")
	b.WriteString("\t\t\t\tvar enum_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_identifier(text, pos)\n")
	b.WriteString("\t\t\t\tif \"error\" not in enum_result:\n")
	b.WriteString("\t\t\t\t\tvar enum_name: String = enum_result[\"value\"]\n")
	b.WriteString("\t\t\t\t\tvar enum_value: int = _parse_enum_value_" + f.Name + "(enum_name)\n")
	b.WriteString(transition.line("\t\t\t\t\t"))
	b.WriteString("\t\t\t\t\t" + targetVar + " = enum_value as " + enumType + "\n")
	b.WriteString("\t\t\t\t\tpos = enum_result[\"pos\"]\n")
	b.WriteString("\t\t\telse:\n")
	b.WriteString("\t\t\t\t# Parse as number\n")
	b.WriteString("\t\t\t\tvar enum_result: ProtoCoreUtils.NumberParseResult = ProtoCoreUtils.parse_number(text, pos)\n")
	b.WriteString("\t\t\t\tif enum_result.has_error():\n")
	b.WriteString("\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.UNDEFINED_STATE\n")
	b.WriteString(transition.line("\t\t\t\t"))
	b.WriteString("\t\t\t\t" + targetVar + " = enum_result.int_value as " + enumType + "\n")
	b.WriteString("\t\t\t\tpos = enum_result.pos\n")
	return b.String()
}

func (g *generator) fromTextMessageBody(f *ast.Field, targetVar string, transition *oneofTransition) string {
	messageType := g.renderedFieldType(f)
	var b strings.Builder
	b.WriteString("\t\t\t# Parse message\n")
	b.WriteString("\t\t\tif pos < text.length() and text[pos] == \"{\":\n")
	b.WriteString("\t\t\t\tpos = pos + 1  # Skip opening brace\n")
	b.WriteString("\t\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\t# Extract message body\n")
	b.WriteString("\t\t\t\tvar msg_start: int = pos\n")
	b.WriteString("\t\t\t\tvar depth: int = 1\n")
	b.WriteString("\t\t\t\twhile pos < text.length() and depth > 0:\n")
	b.WriteString("\t\t\t\t\tif text[pos] == \"{\":\n")
	b.WriteString("\t\t\t\t\t\tdepth = depth + 1\n")
	b.WriteString("\t\t\t\t\telif text[pos] == \"}\":\n")
	b.WriteString("\t\t\t\t\t\tdepth = depth - 1\n")
	b.WriteString("\t\t\t\t\t\tif depth == 0:\n")
	b.WriteString("\t\t\t\t\t\t\tbreak\n")
	b.WriteString("\t\t\t\t\tpos = pos + 1\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\tvar msg_text: String = text.substr(msg_start, pos - msg_start)\n")
	b.WriteString("\t\t\t\tpos = pos + 1  # Skip closing brace\n")
	b.WriteString("\n")
	if transition != nil {
		localName := transition.fromTextMessageLocal
		b.WriteString("\t\t\t\tvar " + localName + ": " + messageType + " = " + messageType + ".new()\n")
		b.WriteString("\t\t\t\tvar parse_result: ProtoCoreUtils.ProtobufError = " + localName + ".from_text(msg_text)\n")
		b.WriteString("\t\t\t\tif parse_result != ProtoCoreUtils.ProtobufError.NO_ERRORS:\n")
		b.WriteString("\t\t\t\t\treturn parse_result\n")
		b.WriteString(transition.line("\t\t\t\t"))
		b.WriteString("\t\t\t\t" + targetVar + " = " + localName + "\n")
		return b.String()
	}
	b.WriteString("\t\t\t\t" + targetVar + " = " + messageType + ".new()\n")
	b.WriteString("\t\t\t\tvar parse_result: ProtoCoreUtils.ProtobufError = " + targetVar + ".from_text(msg_text)\n")
	b.WriteString("\t\t\t\tif parse_result != ProtoCoreUtils.ProtobufError.NO_ERRORS:\n")
	b.WriteString("\t\t\t\t\treturn parse_result\n")
	return b.String()
}

func (g *generator) fromTextRepeatedMessageBody(f *ast.Field) string {
	messageType := g.renderedFieldType(f)
	var b strings.Builder
	b.WriteString("\t\t\t# Parse message\n")
	b.WriteString("\t\t\tif pos < text.length() and text[pos] == \"{\":\n")
	b.WriteString("\t\t\t\tpos = pos + 1  # Skip opening brace\n")
	b.WriteString("\t\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\t# Extract message body\n")
	b.WriteString("\t\t\t\tvar msg_start: int = pos\n")
	b.WriteString("\t\t\t\tvar depth: int = 1\n")
	b.WriteString("\t\t\t\twhile pos < text.length() and depth > 0:\n")
	b.WriteString("\t\t\t\t\tif text[pos] == \"{\":\n")
	b.WriteString("\t\t\t\t\t\tdepth = depth + 1\n")
	b.WriteString("\t\t\t\t\telif text[pos] == \"}\":\n")
	b.WriteString("\t\t\t\t\t\tdepth = depth - 1\n")
	b.WriteString("\t\t\t\t\t\tif depth == 0:\n")
	b.WriteString("\t\t\t\t\t\t\tbreak\n")
	b.WriteString("\t\t\t\t\tpos = pos + 1\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\tvar msg_text: String = text.substr(msg_start, pos - msg_start)\n")
	b.WriteString("\t\t\t\tpos = pos + 1  # Skip closing brace\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\tvar msg_instance: " + messageType + " = " + messageType + ".new()\n")
	b.WriteString("\t\t\t\tvar parse_result: ProtoCoreUtils.ProtobufError = msg_instance.from_text(msg_text)\n")
	b.WriteString("\t\t\t\tif parse_result != ProtoCoreUtils.ProtobufError.NO_ERRORS:\n")
	b.WriteString("\t\t\t\t\treturn parse_result\n")
	b.WriteString("\t\t\t\t" + g.fieldStorageVar(f) + ".append(msg_instance)\n")
	return b.String()
}

func (g *generator) fromTextMapCase(mf *ast.MapField) string {
	var b strings.Builder
	b.WriteString("\t\t\"" + mf.Name + "\":\n")
	b.WriteString("\t\t\t# Parse map entry\n")
	b.WriteString("\t\t\tif pos < text.length() and text[pos] == \":\":\n")
	b.WriteString("\t\t\t\tpos += 1\n")
	b.WriteString("\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\t\t\tif pos < text.length() and text[pos] == \"{\":\n")
	b.WriteString("\t\t\t\tpos += 1\n")
	b.WriteString("\t\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\tvar map_key: " + gdscriptScalarType(mf.KeyType) + " = " + mapDefault(mf.KeyType, false) + "\n")
	b.WriteString("\t\t\t\tvar map_value: " + g.renderedMapValueType(mf) + " = " + g.mapTextDefault(mf) + "\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\t# Parse key and value\n")
	b.WriteString("\t\t\t\twhile pos < text.length() and text[pos] != \"}\":\n")
	b.WriteString("\t\t\t\t\tvar entry_name_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_identifier(text, pos)\n")
	b.WriteString("\t\t\t\t\tif \"error\" in entry_name_result:\n")
	b.WriteString("\t\t\t\t\t\tbreak\n")
	b.WriteString("\t\t\t\t\tvar entry_field: String = entry_name_result[\"value\"]\n")
	b.WriteString("\t\t\t\t\tpos = entry_name_result[\"pos\"]\n")
	b.WriteString("\t\t\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\t\t\t\t\tif pos < text.length() and text[pos] == \":\":\n")
	b.WriteString("\t\t\t\t\t\tpos += 1\n")
	b.WriteString("\t\t\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\t\tif entry_field == \"key\":\n")
	b.WriteString(fromTextMapEntryParser(mf.KeyType, "map_key", "\t\t\t\t\t\t", false, "", ""))
	b.WriteString("\t\t\t\t\telif entry_field == \"value\":\n")
	b.WriteString(fromTextMapEntryParser(mf.ValueType, "map_value", "\t\t\t\t\t\t", mf.ValueIsEnum, g.renderedMapValueType(mf), g.renderedMapValueType(mf)))
	b.WriteString("\n")
	b.WriteString("\t\t\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\tif map_key != null and map_value != null:\n")
	b.WriteString("\t\t\t\t\t" + g.mapStorageVar(mf) + "[map_key] = map_value\n")
	b.WriteString("\n")
	b.WriteString("\t\t\t\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
	b.WriteString("\t\t\t\tif pos < text.length() and text[pos] == \"}\":\n")
	b.WriteString("\t\t\t\t\tpos += 1\n")
	return b.String()
}

func (g *generator) mapTextDefault(mf *ast.MapField) string {
	if mf.ValueIsEnum {
		return "0 as " + g.renderedMapValueType(mf)
	}
	return mapDefault(mf.ValueType, false)
}

func fromTextMapEntryParser(protoType, target, indent string, isEnum bool, enumType, renderedType string) string {
	var b strings.Builder
	if isEnum {
		b.WriteString(indent + "var num_result: ProtoCoreUtils.NumberParseResult = ProtoCoreUtils.parse_number(text, pos)\n")
		b.WriteString(indent + "if not num_result.has_error():\n")
		b.WriteString(indent + "\t" + target + " = num_result.int_value as " + enumType + "\n")
		b.WriteString(indent + "\tpos = num_result.pos\n")
		return b.String()
	}
	if _, ok := scalarTypeMap[protoType]; !ok {
		b.WriteString(indent + "if pos < text.length() and text[pos] == \"{\":\n")
		b.WriteString(indent + "\tpos = pos + 1\n")
		b.WriteString(indent + "\tpos = ProtoCoreUtils.skip_whitespace(text, pos)\n")
		b.WriteString(indent + "\tvar msg_start: int = pos\n")
		b.WriteString(indent + "\tvar depth: int = 1\n")
		b.WriteString(indent + "\twhile pos < text.length() and depth > 0:\n")
		b.WriteString(indent + "\t\tif text[pos] == \"{\":\n")
		b.WriteString(indent + "\t\t\tdepth = depth + 1\n")
		b.WriteString(indent + "\t\telif text[pos] == \"}\":\n")
		b.WriteString(indent + "\t\t\tdepth = depth - 1\n")
		b.WriteString(indent + "\t\t\tif depth == 0:\n")
		b.WriteString(indent + "\t\t\t\tbreak\n")
		b.WriteString(indent + "\t\tpos = pos + 1\n")
		b.WriteString(indent + "\tvar msg_text: String = text.substr(msg_start, pos - msg_start)\n")
		b.WriteString(indent + "\tpos = pos + 1\n")
		b.WriteString(indent + "\t" + target + " = " + renderedType + ".new()\n")
		b.WriteString(indent + "\tvar parse_result: ProtoCoreUtils.ProtobufError = " + target + ".from_text(msg_text)\n")
		b.WriteString(indent + "\tif parse_result != ProtoCoreUtils.ProtobufError.NO_ERRORS:\n")
		b.WriteString(indent + "\t\treturn ProtoCoreUtils.ProtobufError.UNDEFINED_STATE\n")
		return b.String()
	}
	switch protoType {
	case "string", "bytes":
		b.WriteString(indent + "var str_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_string_literal(text, pos)\n")
		b.WriteString(indent + "if \"value\" in str_result:\n")
		b.WriteString(indent + "\t" + target + " = str_result[\"value\"]\n")
		b.WriteString(indent + "\tpos = str_result[\"pos\"]\n")
	case "float", "double":
		b.WriteString(indent + "var num_result: ProtoCoreUtils.NumberParseResult = ProtoCoreUtils.parse_number(text, pos)\n")
		b.WriteString(indent + "if not num_result.has_error():\n")
		b.WriteString(indent + "\t" + target + " = num_result.float_value\n")
		b.WriteString(indent + "\tpos = num_result.pos\n")
	case "bool":
		b.WriteString(indent + "var id_result: Dictionary[String, Variant] = ProtoCoreUtils.parse_identifier(text, pos)\n")
		b.WriteString(indent + "if \"value\" in id_result:\n")
		b.WriteString(indent + "\t" + target + " = id_result[\"value\"] == \"true\"\n")
		b.WriteString(indent + "\tpos = id_result[\"pos\"]\n")
	default:
		b.WriteString(indent + "var num_result: ProtoCoreUtils.NumberParseResult = ProtoCoreUtils.parse_number(text, pos)\n")
		b.WriteString(indent + "if not num_result.has_error():\n")
		b.WriteString(indent + "\t" + target + " = num_result.int_value\n")
		b.WriteString(indent + "\tpos = num_result.pos\n")
	}
	return b.String()
}

// generateEnumNameAndParserHelpers emits both `_get_enum_name_<field>` and
// `_parse_enum_value_<field>` helpers for every enum-typed field on the
// message. to_text uses the former to render enum values as their declared
// names; from_text uses the latter to parse textual enum names back to their
// integer values.
func (g *generator) generateEnumNameAndParserHelpers(m *ast.Message) []gdast.Node {
	var out []gdast.Node
	enumFields := g.collectEnumFields(m)
	for i, f := range enumFields {
		out = append(out, g.generateGetEnumNameHelper(f), g.generateParseEnumValueHelper(f))
		if i < len(enumFields)-1 {
			out = append(out, gdast.EmptyLine{})
		}
	}
	return out
}

// collectEnumFields returns every enum-typed field on the message, scanning
// regular and oneof fields in declaration order.
func (g *generator) collectEnumFields(m *ast.Message) []*ast.Field {
	var fields []*ast.Field
	for _, f := range m.Fields {
		if isEnumType(f) {
			fields = append(fields, f)
		}
	}
	for _, oneof := range m.Oneofs {
		for _, f := range oneof.Fields {
			if isEnumType(f) {
				fields = append(fields, f)
			}
		}
	}
	return fields
}

// generateGetEnumNameHelper emits the `_get_enum_name_<field>` function that
// maps an enum integer value back to its declared symbolic name. Unknown
// values fall through to `str(value)` so the text output remains stable.
func (g *generator) generateGetEnumNameHelper(f *ast.Field) gdast.Function {
	values := g.enumValuesFor(f)
	cases := make([]gdast.MatchCase, 0, len(values)+1)
	for _, v := range values {
		cases = append(cases, gdast.MatchCase{
			Pattern: g.renderedFieldType(f) + "." + v.Name,
			Body:    []gdast.Statement{gdast.Ret(gdast.Lit(v.Name))},
		})
	}
	cases = append(cases, gdast.MatchCase{
		Pattern: "_",
		Body:    []gdast.Statement{gdast.Ret(gdast.Call("str", gdast.V("value")))},
	})

	return gdast.Function{
		Name:       "_get_enum_name_" + f.Name,
		Parameters: []gdast.Parameter{{Name: "value", TypeHint: "int"}},
		ReturnType: "String",
		Body: []gdast.Statement{
			gdast.DocString{Text: "Get enum name for " + f.Name + " value."},
			gdast.MatchStatement{
				Expression: gdast.V("value"),
				Cases:      cases,
			},
		},
	}
}

func (g *generator) generateParseEnumValueHelper(f *ast.Field) gdast.Function {
	values := g.enumValuesFor(f)
	cases := make([]gdast.MatchCase, 0, len(values)+1)
	for _, v := range values {
		cases = append(cases, gdast.MatchCase{
			Pattern: `"` + v.Name + `"`,
			Body:    []gdast.Statement{gdast.Ret(gdast.RawExpression{Code: g.renderedFieldType(f) + "." + v.Name})},
		})
	}
	cases = append(cases, gdast.MatchCase{
		Pattern: "_",
		Body:    []gdast.Statement{gdast.Ret(gdast.Lit(0))},
	})

	return gdast.Function{
		Name:       "_parse_enum_value_" + f.Name,
		Parameters: []gdast.Parameter{{Name: "name", TypeHint: "String"}},
		ReturnType: "int",
		Body: []gdast.Statement{
			gdast.DocString{Text: "Parse enum value from name for " + f.Name + "."},
			gdast.MatchStatement{
				Expression: gdast.V("name"),
				Cases:      cases,
			},
		},
	}
}

// enumValuesFor returns the values of the enum an enum-typed field is bound
// to, so the text-format helpers emit the symbolic names of the same
// declaration the field's type and codec came from.
//
// The binding recorded by resolveFieldTypes carries the enum's AST node
// whenever the enum is declared in the file being generated or in one of its
// imports. The EnumValues snapshot attached during descriptor or import
// resolution is the fallback for a reference the index could not supply a node
// for.
func (g *generator) enumValuesFor(f *ast.Field) []*ast.EnumValue {
	if resolution, ok := g.fieldResolution(f); ok && resolution.enum != nil {
		return resolution.enum.Values
	}
	return f.EnumValues
}
