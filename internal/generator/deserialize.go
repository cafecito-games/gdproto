package generator

import (
	"fmt"
	"strconv"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

// typedVar emits a strict-friendly typed local declaration.
func typedVar(name, typeHint, code string) gdast.VarDeclaration {
	return gdast.VarDeclaration{
		Name:         name,
		TypeHint:     typeHint,
		InitialValue: gdast.RawExpression{Code: code},
	}
}

func protobufErrorExpression(code string) gdast.Expression {
	return gdast.Attr(
		gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "ProtobufError"),
		code,
	)
}

func (g *generator) decodeVarintName() string {
	return g.baseClassNames.Resolve(baseClassDecodeVarintName)
}

func (g *generator) varintValueName() string {
	return g.baseClassNames.Resolve(baseClassVarintValueName)
}

func (g *generator) varintSizeName() string {
	return g.baseClassNames.Resolve(baseClassVarintSizeName)
}

func (g *generator) fieldRangeMethodName(field *ast.Field) string {
	if resolution, ok := g.fieldResolution(field); ok && resolution.kind == declarationMessage {
		return g.fromBytesRangeName(resolution.message)
	}
	return preferredFromBytesRangeName
}

func (g *generator) mapValueRangeMethodName(mapField *ast.MapField) string {
	if resolution, ok := g.mapValueResolution(mapField); ok && resolution.kind == declarationMessage {
		return g.fromBytesRangeName(resolution.message)
	}
	return preferredFromBytesRangeName
}

func (g *generator) decodeVarintGuard(bufferName, offsetName, limitName, errorCode string) gdast.IfStatement {
	return gdast.IfStatement{
		Condition: gdast.Not(gdast.Call(
			g.decodeVarintName(),
			gdast.V(bufferName),
			gdast.V(offsetName),
			gdast.V(limitName),
		)),
		Body: []gdast.Statement{
			gdast.Ret(protobufErrorExpression(errorCode)),
		},
	}
}

// generateFromBytes builds the public `from_bytes` method as a thin delegation
// to the private range-decoding entry point over the entire buffer.
func (g *generator) generateFromBytes(rangeMethodName string) gdast.Function {
	return gdast.Function{
		Name:       "from_bytes",
		Parameters: []gdast.Parameter{{Name: "data", TypeHint: "PackedByteArray"}},
		ReturnType: "ProtoCoreUtils.ProtobufError",
		Body: []gdast.Statement{
			gdast.DocString{Text: "Deserialize message from bytes."},
			gdast.Ret(gdast.Call(
				rangeMethodName,
				gdast.V("data"),
				gdast.Lit(0),
				gdast.Call(gdast.Attr(gdast.V("data"), "size")),
			)),
		},
	}
}

// generateFromBytesRange builds the private range-decoding entry point that
// deserializes `data[start, end)` into the message's fields in place without
// copying nested message or map-entry sub-buffers.
func (g *generator) generateFromBytesRange(
	m *ast.Message,
	rangeMethodName string,
	declarationNamespace map[string]bool,
) gdast.Function {
	if isEmptyMessage(m) {
		return gdast.Function{
			Name: rangeMethodName,
			Parameters: []gdast.Parameter{
				{Name: "_data", TypeHint: "PackedByteArray"},
				{Name: "_start", TypeHint: "int"},
				{Name: "_end", TypeHint: "int"},
			},
			ReturnType: "ProtoCoreUtils.ProtobufError",
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("NO_ERRORS")),
			},
		}
	}

	body := []gdast.Statement{
		gdast.Var("offset", "int", gdast.V("start")),
		gdast.EmptyLine{},
	}

	whileBody := g.tagReadingStatements()

	totalCases := len(m.Fields) + len(m.Maps) + 1
	for _, o := range m.Oneofs {
		totalCases += len(o.Fields)
	}
	cases := make([]gdast.MatchCase, 0, totalCases)
	for _, f := range m.Fields {
		cases = append(cases, gdast.MatchCase{
			Pattern: strconv.Itoa(f.Number),
			Body:    g.fieldDeserialization(f, nil),
		})
	}
	for _, mf := range m.Maps {
		caseBody := []gdast.Statement{
			gdast.Comment{Text: fmt.Sprintf("Map field %s", mf.Name)},
		}
		caseBody = append(caseBody, g.mapFieldDeserialization(mf)...)
		cases = append(cases, gdast.MatchCase{
			Pattern: strconv.Itoa(mf.Number),
			Body:    caseBody,
		})
	}
	for _, o := range m.Oneofs {
		for _, f := range o.Fields {
			transition := g.newOneofTransition(o, f, declarationNamespace)
			cases = append(cases, gdast.MatchCase{
				Pattern: strconv.Itoa(f.Number),
				Body:    g.fieldDeserialization(f, transition),
			})
		}
	}
	cases = append(cases, gdast.MatchCase{
		Pattern: "_",
		Body: []gdast.Statement{
			gdast.Comment{Text: "Skip unknown field"},
			g.skipUnknownFieldMatch(),
		},
	})

	whileBody = append(whileBody, gdast.MatchStatement{
		Expression: gdast.V("field_number"),
		Cases:      cases,
	})

	body = append(body,
		gdast.WhileStatement{
			Condition: gdast.Lt(gdast.V("offset"), gdast.V("end")),
			Body:      whileBody,
		},
		gdast.EmptyLine{},
		gdast.Ret(protobufErrorExpression("NO_ERRORS")),
	)

	return gdast.Function{
		Name: rangeMethodName,
		Parameters: []gdast.Parameter{
			{Name: "data", TypeHint: "PackedByteArray"},
			{Name: "start", TypeHint: "int"},
			{Name: "end", TypeHint: "int"},
		},
		ReturnType: "ProtoCoreUtils.ProtobufError",
		Body:       body,
	}
}

// tagReadingStatements emits the prelude inside the while-loop that reads a
// single field tag and decodes it into `field_number` and `wire_type`.
func (g *generator) tagReadingStatements() []gdast.Statement {
	return []gdast.Statement{
		gdast.Comment{Text: "Read field tag"},
		g.decodeVarintGuard("data", "offset", "end", "VARINT_NOT_FOUND"),
		gdast.Var("tag", "int", gdast.V(g.varintValueName())),
		gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
		gdast.EmptyLine{},
		gdast.Var(
			"field_number",
			"int",
			gdast.Call(gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "get_field_number"), gdast.V("tag")),
		),
		gdast.Var(
			"wire_type",
			"int",
			gdast.Call(gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "get_wire_type"), gdast.V("tag")),
		),
		gdast.EmptyLine{},
	}
}

// skipUnknownFieldMatch builds the nested match-on-wire-type block that
// advances `offset` past an unknown field's payload while enforcing the range
// `end` boundary.
func (g *generator) skipUnknownFieldMatch() gdast.MatchStatement {
	return gdast.MatchStatement{
		Expression: gdast.V("wire_type"),
		Cases: []gdast.MatchCase{
			{
				Pattern: "0",
				Comment: "Varint",
				Body: []gdast.Statement{
					g.decodeVarintGuard("data", "offset", "end", "VARINT_NOT_FOUND"),
					gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
				},
			},
			{
				Pattern: "1",
				Comment: "Fixed64",
				Body: []gdast.Statement{
					gdast.IfStatement{
						Condition: gdast.Gt(gdast.Add(gdast.V("offset"), gdast.Lit(8)), gdast.V("end")),
						Body: []gdast.Statement{
							gdast.Ret(protobufErrorExpression("PARSE_INCOMPLETE")),
						},
					},
					gdast.Assign("offset", gdast.Lit(8), "+="),
				},
			},
			{
				Pattern: "2",
				Comment: "Length-delimited",
				Body: []gdast.Statement{
					g.decodeVarintGuard("data", "offset", "end", "LENGTH_DELIMITED_SIZE_NOT_FOUND"),
					gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
					gdast.IfStatement{
						Condition: gdast.Or(
							gdast.Lt(gdast.V(g.varintValueName()), gdast.Lit(0)),
							gdast.Gt(gdast.V(g.varintValueName()), gdast.Sub(gdast.V("end"), gdast.V("offset"))),
						),
						Body: []gdast.Statement{
							gdast.Ret(protobufErrorExpression("LENGTH_DELIMITED_SIZE_MISMATCH")),
						},
					},
					gdast.Assign("offset", gdast.V(g.varintValueName()), "+="),
				},
			},
			{
				Pattern: "5",
				Comment: "Fixed32",
				Body: []gdast.Statement{
					gdast.IfStatement{
						Condition: gdast.Gt(gdast.Add(gdast.V("offset"), gdast.Lit(4)), gdast.V("end")),
						Body: []gdast.Statement{
							gdast.Ret(protobufErrorExpression("PARSE_INCOMPLETE")),
						},
					},
					gdast.Assign("offset", gdast.Lit(4), "+="),
				},
			},
			{
				Pattern: "_",
				Body: []gdast.Statement{
					gdast.Ret(protobufErrorExpression("UNDEFINED_STATE")),
				},
			},
		},
	}
}

// fieldDeserialization emits the body of a single match case, including the
// leading comment, for a regular, oneof, or repeated field.
func (g *generator) fieldDeserialization(f *ast.Field, transition *oneofTransition) []gdast.Statement {
	out := []gdast.Statement{gdast.Comment{Text: fmt.Sprintf("Field %s", f.Name)}}
	if f.Repeated {
		out = append(out, g.repeatedFieldDeserialization(f)...)
	} else {
		out = append(out, g.singleFieldDeserialization(f, transition)...)
		if tracksScalarPresence(f) {
			out = append(out, gdast.Assign(g.presenceVar(f), gdast.Lit(true)))
		}
	}
	return out
}

// singleFieldDeserialization decodes a non-repeated scalar/message/enum field
// inline into its private storage variable, then advances `offset`. When
// transition is non-nil, the group's transition helper runs after validation
// succeeds and before writing the decoded value into the group's storage slot.
func (g *generator) singleFieldDeserialization(f *ast.Field, transition *oneofTransition) []gdast.Statement {
	fieldVar := g.fieldStorageVar(f)
	if transition != nil {
		fieldVar = transition.storageVar
	}
	if g.isEnumField(f) {
		return g.enumVarintAssign(fieldVar, g.renderedFieldType(f), transition)
	}
	switch f.FieldType {
	case "int32", "int64", "uint32", "uint64", "bool":
		return g.varintAssign(fieldVar, f.FieldType == "bool", transition)
	case "sint32":
		return g.zigzagAssign(fieldVar, "decode_zigzag32", transition)
	case "sint64":
		return g.zigzagAssign(fieldVar, "decode_zigzag64", transition)
	case "float":
		return fixedAssign(fieldVar, "decode_float", 4, transition)
	case "double":
		return fixedAssign(fieldVar, "decode_double", 8, transition)
	case "fixed32":
		return fixedAssign(fieldVar, "decode_fixed32", 4, transition)
	case "sfixed32":
		return fixedAssign(fieldVar, "decode_sfixed32", 4, transition)
	case "fixed64":
		return fixedAssign(fieldVar, "decode_fixed64", 8, transition)
	case "sfixed64":
		return fixedAssign(fieldVar, "decode_sfixed64", 8, transition)
	case "string":
		return g.stringAssign(fieldVar, transition)
	case "bytes":
		return g.bytesAssign(fieldVar, transition)
	default:
		typeName := g.renderedFieldType(f)
		return g.messageAssign(fieldVar, typeName, g.fieldRangeMethodName(f), transition)
	}
}

// repeatedFieldDeserialization decodes a repeated field. Numeric (varint /
// fixed) types must accept either packed or unpacked encodings; string,
// bytes, and message types are always length-delimited per element.
func (g *generator) repeatedFieldDeserialization(f *ast.Field) []gdast.Statement {
	fieldVar := g.fieldStorageVar(f)
	switch f.FieldType {
	case "string":
		return g.repeatedStringAppend(fieldVar)
	case "bytes":
		return g.repeatedBytesAppend(fieldVar)
	default:
		if _, ok := scalarTypeMap[f.FieldType]; ok {
			// Numeric scalar - covers varint, zigzag, fixed widths.
			return g.repeatedNumericPackedOrUnpacked(fieldVar, f.FieldType)
		}
		if f.IsEnum {
			// Repeated enum is wire-compatible with repeated int32, so it
			// shares the packed-or-unpacked varint path. Without this, the
			// generator falls through to the message branch and emits
			// EnumName.new() / from_bytes(), which Godot rejects. The append
			// is wrapped with `as <EnumType>` so Array[EnumType] is satisfied
			// without an INT_AS_ENUM_WITHOUT_CAST warning.
			return g.repeatedEnumPackedOrUnpacked(fieldVar, g.renderedFieldType(f))
		}
		typeName := g.renderedFieldType(f)
		return g.repeatedMessageAppend(fieldVar, typeName, g.fieldRangeMethodName(f))
	}
}

// enumVarintAssign decodes a varint into fieldVar, casting the integer value
// to the field's enum type so Godot's INT_AS_ENUM_WITHOUT_CAST warning stays
// silent.
func (g *generator) enumVarintAssign(fieldVar, enumType string, transition *oneofTransition) []gdast.Statement {
	statements := []gdast.Statement{
		g.decodeVarintGuard("data", "offset", "end", "VARINT_NOT_FOUND"),
	}
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	statements = append(statements,
		gdast.Assign(fieldVar, gdast.TypeCast{
			Value:    gdast.V(g.varintValueName()),
			TypeName: enumType,
		}),
		gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
	)
	return statements
}

// varintAssign decodes a varint into fieldVar. When asBool, the assignment
// converts the integer to a bool via `!= 0`.
func (g *generator) varintAssign(fieldVar string, asBool bool, transition *oneofTransition) []gdast.Statement {
	statements := []gdast.Statement{
		g.decodeVarintGuard("data", "offset", "end", "VARINT_NOT_FOUND"),
	}
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	var valueExpression gdast.Expression = gdast.V(g.varintValueName())
	if asBool {
		valueExpression = gdast.Ne(valueExpression, gdast.Lit(0))
	}
	statements = append(statements,
		gdast.Assign(fieldVar, valueExpression),
		gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
	)
	return statements
}

// zigzagAssign decodes a varint then applies a zig-zag transform to recover
// the signed value before assigning into fieldVar.
func (g *generator) zigzagAssign(fieldVar, decodeMethod string, transition *oneofTransition) []gdast.Statement {
	statements := []gdast.Statement{
		g.decodeVarintGuard("data", "offset", "end", "VARINT_NOT_FOUND"),
	}
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	statements = append(statements,
		gdast.Assign(
			fieldVar,
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), decodeMethod),
				gdast.V(g.varintValueName()),
			),
		),
		gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
	)
	return statements
}

// fixedAssign decodes a fixed-width (4 or 8 byte) value into fieldVar after
// bounds-checking against the range end.
func fixedAssign(fieldVar, decodeMethod string, width int, transition *oneofTransition) []gdast.Statement {
	statements := []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Gt(
				gdast.Add(gdast.V("offset"), gdast.Lit(width)),
				gdast.V("end"),
			),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("PARSE_INCOMPLETE")),
			},
		},
	}
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	statements = append(statements,
		gdast.Assign(
			fieldVar,
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), decodeMethod),
				gdast.V("data"),
				gdast.V("offset"),
			),
		),
		gdast.Assign("offset", gdast.Lit(width), "+="),
	)
	return statements
}

// stringAssign decodes a length-prefixed UTF-8 string into fieldVar.
func (g *generator) stringAssign(fieldVar string, transition *oneofTransition) []gdast.Statement {
	statements := g.lengthPrefixDecode()
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	statements = append(statements,
		gdast.Assign(
			fieldVar,
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "decode_string"),
				gdast.V("data"),
				gdast.V("offset"),
				gdast.V("length"),
			),
		),
		gdast.Assign("offset", gdast.V("length"), "+="),
	)
	return statements
}

// bytesAssign decodes a length-prefixed raw byte slice into fieldVar.
func (g *generator) bytesAssign(fieldVar string, transition *oneofTransition) []gdast.Statement {
	statements := g.lengthPrefixDecode()
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	statements = append(statements,
		gdast.Assign(
			fieldVar,
			gdast.Call(
				gdast.Attr(gdast.V("data"), "slice"),
				gdast.V("offset"),
				gdast.Add(gdast.V("offset"), gdast.V("length")),
			),
		),
		gdast.Assign("offset", gdast.V("length"), "+="),
	)
	return statements
}

// messageAssign decodes a length-prefixed embedded message into fieldVar in
// place by constructing a new instance and calling its range-decoding entry
// point over `data[offset, offset + length)`; failures propagate verbatim.
func (g *generator) messageAssign(
	fieldVar, typeName, childRangeMethod string,
	transition *oneofTransition,
) []gdast.Statement {
	statements := g.lengthPrefixDecode()
	endExpression := gdast.Add(gdast.V("offset"), gdast.V("length"))
	if transition != nil {
		localName := transition.fromBytesMessageLocal
		statements = append(statements,
			gdast.Var(localName, typeName, gdast.Call(gdast.Attr(gdast.V(typeName), "new"))),
			gdast.Var(
				"msg_result",
				"ProtoCoreUtils.ProtobufError",
				gdast.Call(
					gdast.Attr(gdast.V(localName), childRangeMethod),
					gdast.V("data"),
					gdast.V("offset"),
					endExpression,
				),
			),
			gdast.IfStatement{
				Condition: gdast.Ne(gdast.V("msg_result"), protobufErrorExpression("NO_ERRORS")),
				Body: []gdast.Statement{
					gdast.Ret(gdast.V("msg_result")),
				},
			},
			transition.statement(),
			gdast.Assign(fieldVar, gdast.V(localName)),
			gdast.Assign("offset", gdast.V("length"), "+="),
		)
		return statements
	}
	statements = append(statements,
		gdast.Assign(fieldVar, gdast.Call(gdast.Attr(gdast.V(typeName), "new"))),
		gdast.Var(
			"msg_result",
			"ProtoCoreUtils.ProtobufError",
			gdast.Call(
				gdast.Attr(gdast.V(fieldVar), childRangeMethod),
				gdast.V("data"),
				gdast.V("offset"),
				endExpression,
			),
		),
		gdast.IfStatement{
			Condition: gdast.Ne(gdast.V("msg_result"), protobufErrorExpression("NO_ERRORS")),
			Body: []gdast.Statement{
				gdast.Ret(gdast.V("msg_result")),
			},
		},
		gdast.Assign("offset", gdast.V("length"), "+="),
	)
	return statements
}

// lengthPrefixDecode emits the standard preamble that decodes a varint length
// prefix and validates it against the remaining range up to `end`.
func (g *generator) lengthPrefixDecode() []gdast.Statement {
	return g.bufferLengthPrefixDecode("data", "offset", "end", "length")
}

func (g *generator) bufferLengthPrefixDecode(bufferName, offsetName, limitName, lengthVariableName string) []gdast.Statement {
	return []gdast.Statement{
		g.decodeVarintGuard(bufferName, offsetName, limitName, "LENGTH_DELIMITED_SIZE_NOT_FOUND"),
		gdast.Assign(offsetName, gdast.V(g.varintSizeName()), "+="),
		gdast.Var(lengthVariableName, "int", gdast.V(g.varintValueName())),
		gdast.IfStatement{
			Condition: gdast.Or(
				gdast.Lt(gdast.V(lengthVariableName), gdast.Lit(0)),
				gdast.Gt(
					gdast.V(lengthVariableName),
					gdast.Sub(gdast.V(limitName), gdast.V(offsetName)),
				),
			),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("LENGTH_DELIMITED_SIZE_MISMATCH")),
			},
		},
	}
}

// repeatedStringAppend appends a single decoded string to a repeated field's
// backing array. Strings are always length-delimited so there is no packed
// form to consider.
func (g *generator) repeatedStringAppend(fieldVar string) []gdast.Statement {
	statements := g.lengthPrefixDecode()
	statements = append(statements,
		gdast.ExpressionStatement{
			Expression: gdast.Call(
				gdast.Attr(gdast.V(fieldVar), "append"),
				gdast.Call(
					gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "decode_string"),
					gdast.V("data"),
					gdast.V("offset"),
					gdast.V("length"),
				),
			),
		},
		gdast.Assign("offset", gdast.V("length"), "+="),
	)
	return statements
}

// repeatedBytesAppend appends a single decoded byte slice to a repeated
// field's backing array.
func (g *generator) repeatedBytesAppend(fieldVar string) []gdast.Statement {
	statements := g.lengthPrefixDecode()
	statements = append(statements,
		gdast.ExpressionStatement{
			Expression: gdast.Call(
				gdast.Attr(gdast.V(fieldVar), "append"),
				gdast.Call(
					gdast.Attr(gdast.V("data"), "slice"),
					gdast.V("offset"),
					gdast.Add(gdast.V("offset"), gdast.V("length")),
				),
			),
		},
		gdast.Assign("offset", gdast.V("length"), "+="),
	)
	return statements
}

// repeatedMessageAppend decodes one embedded message in place over
// `data[offset, offset + length)` and appends it to the repeated field's
// backing array, propagating decode errors from the nested message verbatim.
func (g *generator) repeatedMessageAppend(fieldVar, typeName, childRangeMethod string) []gdast.Statement {
	statements := g.lengthPrefixDecode()
	statements = append(statements,
		gdast.Var("msg_item", typeName, gdast.Call(gdast.Attr(gdast.V(typeName), "new"))),
		gdast.Var(
			"msg_result",
			"ProtoCoreUtils.ProtobufError",
			gdast.Call(
				gdast.Attr(gdast.V("msg_item"), childRangeMethod),
				gdast.V("data"),
				gdast.V("offset"),
				gdast.Add(gdast.V("offset"), gdast.V("length")),
			),
		),
		gdast.IfStatement{
			Condition: gdast.Ne(gdast.V("msg_result"), protobufErrorExpression("NO_ERRORS")),
			Body: []gdast.Statement{
				gdast.Ret(gdast.V("msg_result")),
			},
		},
		gdast.ExpressionStatement{
			Expression: gdast.Call(gdast.Attr(gdast.V(fieldVar), "append"), gdast.V("msg_item")),
		},
		gdast.Assign("offset", gdast.V("length"), "+="),
	)
	return statements
}

func (g *generator) packedOrUnpackedRepeatedDecode(packedElement, unpackedElement []gdast.Statement) []gdast.Statement {
	packedBody := g.lengthPrefixDecode()
	packedBody = append(packedBody,
		gdast.Var("end_offset", "int", gdast.Add(gdast.V("offset"), gdast.V("length"))),
		gdast.WhileStatement{
			Condition: gdast.Lt(gdast.V("offset"), gdast.V("end_offset")),
			Body:      packedElement,
		},
	)
	return []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Eq(gdast.V("wire_type"), gdast.Lit(2)),
			Body:      packedBody,
			ElseBody:  unpackedElement,
		},
	}
}

// repeatedEnumPackedOrUnpacked decodes a repeated enum field using the same
// packed-or-unpacked varint shape as repeated int32, but casts each appended
// value to the field's enum type so Array[EnumType] does not trigger the
// INT_AS_ENUM_WITHOUT_CAST warning.
func (g *generator) repeatedEnumPackedOrUnpacked(fieldVar, enumType string) []gdast.Statement {
	return g.packedOrUnpackedRepeatedDecode(
		g.enumVarintAppend(fieldVar, enumType, "end_offset"),
		g.enumVarintAppend(fieldVar, enumType, "end"),
	)
}

// enumVarintAppend decodes a single varint bounded by limitName and appends it
// to fieldVar cast to the enum type.
func (g *generator) enumVarintAppend(fieldVar, enumType, limitName string) []gdast.Statement {
	return []gdast.Statement{
		g.decodeVarintGuard("data", "offset", limitName, "VARINT_NOT_FOUND"),
		gdast.ExpressionStatement{
			Expression: gdast.Call(
				gdast.Attr(gdast.V(fieldVar), "append"),
				gdast.TypeCast{
					Value:    gdast.V(g.varintValueName()),
					TypeName: enumType,
				},
			),
		},
		gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
	}
}

// repeatedNumericPackedOrUnpacked handles a repeated numeric field by
// branching on the wire type at runtime: a length-delimited tag means a
// packed payload (a nested while-loop drains it bounded by `end_offset`), and
// any other wire type means a single unpacked value bounded by `end`.
func (g *generator) repeatedNumericPackedOrUnpacked(fieldVar, protoType string) []gdast.Statement {
	return g.packedOrUnpackedRepeatedDecode(
		g.packedElementDecode(fieldVar, protoType, "end_offset"),
		g.singleNumericAppend(fieldVar, protoType, "end"),
	)
}

// packedElementDecode emits the body of the inner while-loop that drains a
// packed numeric repeated field bounded by limitName, appending each element
// to fieldVar.
func (g *generator) packedElementDecode(fieldVar, protoType, limitName string) []gdast.Statement {
	switch protoType {
	case "int32", "int64", "uint32", "uint64":
		return g.varintAppend(fieldVar, false, limitName)
	case "bool":
		return g.varintAppend(fieldVar, true, limitName)
	case "sint32":
		return g.zigzagAppend(fieldVar, "decode_zigzag32", limitName)
	case "sint64":
		return g.zigzagAppend(fieldVar, "decode_zigzag64", limitName)
	case "float":
		return fixedAppend(fieldVar, "decode_float", 4, limitName)
	case "double":
		return fixedAppend(fieldVar, "decode_double", 8, limitName)
	case "fixed32":
		return fixedAppend(fieldVar, "decode_fixed32", 4, limitName)
	case "sfixed32":
		return fixedAppend(fieldVar, "decode_sfixed32", 4, limitName)
	case "fixed64":
		return fixedAppend(fieldVar, "decode_fixed64", 8, limitName)
	case "sfixed64":
		return fixedAppend(fieldVar, "decode_sfixed64", 8, limitName)
	}
	return nil
}

// singleNumericAppend decodes one numeric value of the given protoType bounded
// by limitName and appends it to fieldVar; used for the unpacked branch of a
// repeated field.
func (g *generator) singleNumericAppend(fieldVar, protoType, limitName string) []gdast.Statement {
	return g.packedElementDecode(fieldVar, protoType, limitName)
}

// varintAppend decodes a single varint bounded by limitName and appends it to
// fieldVar. When asBool, the value is converted with `!= 0`.
func (g *generator) varintAppend(fieldVar string, asBool bool, limitName string) []gdast.Statement {
	var valueExpression gdast.Expression = gdast.V(g.varintValueName())
	if asBool {
		valueExpression = gdast.Ne(valueExpression, gdast.Lit(0))
	}
	return []gdast.Statement{
		g.decodeVarintGuard("data", "offset", limitName, "VARINT_NOT_FOUND"),
		gdast.ExpressionStatement{
			Expression: gdast.Call(gdast.Attr(gdast.V(fieldVar), "append"), valueExpression),
		},
		gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
	}
}

// zigzagAppend decodes a varint bounded by limitName, applies the zig-zag
// transform, and appends the result to fieldVar.
func (g *generator) zigzagAppend(fieldVar, decodeMethod, limitName string) []gdast.Statement {
	return []gdast.Statement{
		g.decodeVarintGuard("data", "offset", limitName, "VARINT_NOT_FOUND"),
		gdast.ExpressionStatement{
			Expression: gdast.Call(
				gdast.Attr(gdast.V(fieldVar), "append"),
				gdast.Call(
					gdast.Attr(gdast.V(ProtoCoreUtilsClassName), decodeMethod),
					gdast.V(g.varintValueName()),
				),
			),
		},
		gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
	}
}

// fixedAppend decodes a fixed-width numeric value bounded by limitName and
// appends it to fieldVar.
func fixedAppend(fieldVar, decodeMethod string, width int, limitName string) []gdast.Statement {
	return []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Gt(
				gdast.Add(gdast.V("offset"), gdast.Lit(width)),
				gdast.V(limitName),
			),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("PARSE_INCOMPLETE")),
			},
		},
		gdast.ExpressionStatement{
			Expression: gdast.Call(
				gdast.Attr(gdast.V(fieldVar), "append"),
				gdast.Call(
					gdast.Attr(gdast.V(ProtoCoreUtilsClassName), decodeMethod),
					gdast.V("data"),
					gdast.V("offset"),
				),
			),
		},
		gdast.Assign("offset", gdast.Lit(width), "+="),
	}
}

// mapFieldDeserialization decodes a single map<K,V> entry message in place over
// `data[offset, offset + length)`: it validates the entry length against `end`,
// then iterates the entry's tag stream bounded by `entry_end`, decoding each
// `1: key` / `2: value` pair before storing it into the map field.
func (g *generator) mapFieldDeserialization(mf *ast.MapField) []gdast.Statement {
	statements := g.lengthPrefixDecode()
	statements = append(statements,
		gdast.EmptyLine{},
		gdast.Var("entry_offset", "int", gdast.V("offset")),
		gdast.Var("entry_end", "int", gdast.Add(gdast.V("offset"), gdast.V("length"))),
		gdast.EmptyLine{},
		typedVar("map_key", gdscriptScalarType(mf.KeyType), mapDefault(mf.KeyType, false)),
		g.mapValueDecl(mf),
		gdast.EmptyLine{},
		gdast.WhileStatement{
			Condition: gdast.Lt(gdast.V("entry_offset"), gdast.V("entry_end")),
			Body:      g.mapEntryLoopBody(mf),
		},
		gdast.EmptyLine{},
		gdast.Assign(
			gdast.Subscript{Object: gdast.V(g.mapStorageVar(mf)), Key: gdast.V("map_key")},
			gdast.V("map_value"),
		),
		gdast.Assign("offset", gdast.V("length"), "+="),
	)
	return statements
}

// mapEntryLoopBody emits the inner while-loop body that reads one entry tag
// from `data` bounded by `entry_end` and dispatches to either the key or value
// decoder.
func (g *generator) mapEntryLoopBody(mf *ast.MapField) []gdast.Statement {
	return []gdast.Statement{
		g.decodeVarintGuard("data", "entry_offset", "entry_end", "VARINT_NOT_FOUND"),
		gdast.Var("entry_tag", "int", gdast.V(g.varintValueName())),
		gdast.Assign("entry_offset", gdast.V(g.varintSizeName()), "+="),
		gdast.Var(
			"entry_field_number",
			"int",
			gdast.Call(gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "get_field_number"), gdast.V("entry_tag")),
		),
		gdast.EmptyLine{},
		gdast.MatchStatement{
			Expression: gdast.V("entry_field_number"),
			Cases: []gdast.MatchCase{
				{
					Pattern: "1",
					Body: append(
						[]gdast.Statement{gdast.Comment{Text: "Entry key"}},
						g.mapEntryDecode("map_key", mf.KeyType, false, gdscriptScalarType(mf.KeyType), "")...,
					),
				},
				{
					Pattern: "2",
					Body: append(
						[]gdast.Statement{gdast.Comment{Text: "Entry value"}},
						g.mapEntryDecode(
							"map_value",
							mf.ValueType,
							mf.ValueIsEnum,
							g.gRenderedMapType(mf),
							g.mapValueRangeMethodName(mf),
						)...,
					),
				},
			},
		},
	}
}

// mapEntryDecode produces the inline decode for a single map-entry field,
// reading directly from `data`/`entry_offset` bounded by `entry_end` and
// assigning into target.
func (g *generator) mapEntryDecode(
	target, protoType string,
	isEnum bool,
	renderedType, childRangeMethod string,
) []gdast.Statement {
	if isEnum {
		return []gdast.Statement{
			g.decodeVarintGuard("data", "entry_offset", "entry_end", "VARINT_NOT_FOUND"),
			gdast.Assign(target, gdast.TypeCast{
				Value:    gdast.V(g.varintValueName()),
				TypeName: renderedType,
			}),
			gdast.Assign("entry_offset", gdast.V(g.varintSizeName()), "+="),
		}
	}
	switch protoType {
	case "int32", "int64", "uint32", "uint64", "bool":
		return g.mapVarintAssign(target, protoType == "bool")
	case "sint32":
		return g.mapZigzagAssign(target, "decode_zigzag32")
	case "sint64":
		return g.mapZigzagAssign(target, "decode_zigzag64")
	case "float":
		return mapFixedAssign(target, "decode_float", 4)
	case "double":
		return mapFixedAssign(target, "decode_double", 8)
	case "fixed32":
		return mapFixedAssign(target, "decode_fixed32", 4)
	case "sfixed32":
		return mapFixedAssign(target, "decode_sfixed32", 4)
	case "fixed64":
		return mapFixedAssign(target, "decode_fixed64", 8)
	case "sfixed64":
		return mapFixedAssign(target, "decode_sfixed64", 8)
	case "string":
		return g.mapStringAssign(target)
	case "bytes":
		return g.mapBytesAssign(target)
	default:
		return g.mapMessageAssign(target, renderedType, childRangeMethod)
	}
}

// mapVarintAssign decodes a varint from the map-entry range into target.
func (g *generator) mapVarintAssign(target string, asBool bool) []gdast.Statement {
	var valueExpression gdast.Expression = gdast.V(g.varintValueName())
	if asBool {
		valueExpression = gdast.Ne(valueExpression, gdast.Lit(0))
	}
	return []gdast.Statement{
		g.decodeVarintGuard("data", "entry_offset", "entry_end", "VARINT_NOT_FOUND"),
		gdast.Assign(target, valueExpression),
		gdast.Assign("entry_offset", gdast.V(g.varintSizeName()), "+="),
	}
}

// mapZigzagAssign decodes a zig-zag varint from the map-entry range into
// target.
func (g *generator) mapZigzagAssign(target, decodeMethod string) []gdast.Statement {
	return []gdast.Statement{
		g.decodeVarintGuard("data", "entry_offset", "entry_end", "VARINT_NOT_FOUND"),
		gdast.Assign(
			target,
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), decodeMethod),
				gdast.V(g.varintValueName()),
			),
		),
		gdast.Assign("entry_offset", gdast.V(g.varintSizeName()), "+="),
	}
}

// mapFixedAssign decodes a fixed-width numeric from the map-entry range into
// target.
func mapFixedAssign(target, decodeMethod string, width int) []gdast.Statement {
	return []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Gt(
				gdast.Add(gdast.V("entry_offset"), gdast.Lit(width)),
				gdast.V("entry_end"),
			),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("PARSE_INCOMPLETE")),
			},
		},
		gdast.Assign(
			target,
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), decodeMethod),
				gdast.V("data"),
				gdast.V("entry_offset"),
			),
		),
		gdast.Assign("entry_offset", gdast.Lit(width), "+="),
	}
}

// mapStringAssign decodes a length-prefixed string from the map-entry range
// into target.
func (g *generator) mapStringAssign(target string) []gdast.Statement {
	statements := g.bufferLengthPrefixDecode("data", "entry_offset", "entry_end", "str_len")
	statements = append(statements,
		gdast.Assign(
			target,
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "decode_string"),
				gdast.V("data"),
				gdast.V("entry_offset"),
				gdast.V("str_len"),
			),
		),
		gdast.Assign("entry_offset", gdast.V("str_len"), "+="),
	)
	return statements
}

// mapBytesAssign decodes a length-prefixed owned byte slice from the map-entry
// range into target.
func (g *generator) mapBytesAssign(target string) []gdast.Statement {
	statements := g.bufferLengthPrefixDecode("data", "entry_offset", "entry_end", "byte_len")
	statements = append(statements,
		gdast.Assign(
			target,
			gdast.Call(
				gdast.Attr(gdast.V("data"), "slice"),
				gdast.V("entry_offset"),
				gdast.Add(gdast.V("entry_offset"), gdast.V("byte_len")),
			),
		),
		gdast.Assign("entry_offset", gdast.V("byte_len"), "+="),
	)
	return statements
}

// mapMessageAssign decodes a length-prefixed embedded message in place from the
// map-entry range into target by constructing a new instance of the value's
// type and calling its range-decoding entry point; nested errors are
// propagated.
func (g *generator) mapMessageAssign(target, typeName, childRangeMethod string) []gdast.Statement {
	statements := g.bufferLengthPrefixDecode("data", "entry_offset", "entry_end", "msg_len")
	statements = append(statements,
		gdast.Assign(target, gdast.Call(gdast.Attr(gdast.V(typeName), "new"))),
		gdast.Var(
			"entry_msg_result",
			"ProtoCoreUtils.ProtobufError",
			gdast.Call(
				gdast.Attr(gdast.V(target), childRangeMethod),
				gdast.V("data"),
				gdast.V("entry_offset"),
				gdast.Add(gdast.V("entry_offset"), gdast.V("msg_len")),
			),
		),
		gdast.IfStatement{
			Condition: gdast.Ne(gdast.V("entry_msg_result"), protobufErrorExpression("NO_ERRORS")),
			Body: []gdast.Statement{
				gdast.Ret(gdast.V("entry_msg_result")),
			},
		},
		gdast.Assign("entry_offset", gdast.V("msg_len"), "+="),
	)
	return statements
}

// mapValueDecl declares the running `map_value` for the entry-loop. Scalar
// and enum values use type inference because their default literal carries a
// usable type. Message values default to null, which Godot's parser cannot
// infer a type for, so we emit a typed declaration to keep the script
// compiling on Godot 4.6+.
func (g *generator) mapValueDecl(mf *ast.MapField) gdast.Statement {
	if mf.ValueIsEnum {
		return typedVar("map_value", g.gRenderedMapType(mf), "0 as "+g.gRenderedMapType(mf))
	}
	if !mf.ValueIsEnum {
		if _, ok := scalarTypeMap[mf.ValueType]; !ok {
			return gdast.VarDeclaration{
				Name:         "map_value",
				TypeHint:     g.gRenderedMapType(mf),
				InitialValue: gdast.RawExpression{Code: "null"},
			}
		}
	}
	return typedVar("map_value", g.gRenderedMapType(mf), mapDefault(mf.ValueType, mf.ValueIsEnum))
}

// mapDefault returns the literal zero value used to initialize the running
// `map_key` / `map_value` variables before the entry-loop populates them.
func mapDefault(protoType string, isEnum bool) string {
	if isEnum {
		return "0"
	}
	if def, ok := scalarDefaultMap[protoType]; ok {
		return def
	}
	return "null"
}

// gRenderedMapType returns the rendered GDScript type for a map value,
// resolved through the generator's name resolver so that same-file and
// cross-file references both end up as their globally-addressable class
// names.
func (g *generator) gRenderedMapType(mf *ast.MapField) string {
	return g.renderedMapValueType(mf)
}
