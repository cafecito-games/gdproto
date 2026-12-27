package generator

import (
	"fmt"
	"strconv"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

var fixedFromBytesRangeLocals = []string{
	"byte_len",
	"data",
	"end_offset",
	"entry_msg_result",
	"entry_offset",
	"length",
	"map_key",
	"map_value",
	"msg_item",
	"msg_len",
	"msg_result",
	"offset",
	"str_len",
	"tag",
}

type fromBytesRangeLocals struct {
	startParam    string
	endParam      string
	entryEndLocal string
	entryTagLocal string
	rawByteLocal  string
}

func allocateFromBytesRangeLocals(declarationNamespace map[string]bool) fromBytesRangeLocals {
	enclosing := append([]string(nil), fixedFromBytesRangeLocals...)
	startParam := allocateCollisionSafeLocal("start", declarationNamespace, enclosing)
	enclosing = append(enclosing, startParam)
	endParam := allocateCollisionSafeLocal("end", declarationNamespace, enclosing)
	enclosing = append(enclosing, endParam)
	entryEndLocal := allocateCollisionSafeLocal("entry_end", declarationNamespace, enclosing)
	enclosing = append(enclosing, entryEndLocal)
	entryTagLocal := allocateCollisionSafeLocal("entry_tag", declarationNamespace, enclosing)
	enclosing = append(enclosing, entryTagLocal)
	rawByteLocal := allocateCollisionSafeLocal("raw_byte", declarationNamespace, enclosing)
	return fromBytesRangeLocals{
		startParam:    startParam,
		endParam:      endParam,
		entryEndLocal: entryEndLocal,
		entryTagLocal: entryTagLocal,
		rawByteLocal:  rawByteLocal,
	}
}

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

// decodeInlineVarintInto emits a 1-byte `< 0x80` inline fast path that stores
// the decoded varint in targetLocal and advances offsetName, falling back to
// the shared base-class multi-byte decoder only when the continuation bit is
// set. When boundsAlreadyChecked is false, `offsetName >= limitName` is checked
// before reading `bufferName[offsetName]`.
func (g *generator) decodeInlineVarintInto(
	bufferName, offsetName, limitName, targetLocal, errorCode string,
	boundsAlreadyChecked bool,
) []gdast.Statement {
	statements := make([]gdast.Statement, 0, 3)
	if !boundsAlreadyChecked {
		statements = append(statements, gdast.IfStatement{
			Condition: gdast.Ge(gdast.V(offsetName), gdast.V(limitName)),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression(errorCode)),
			},
		})
	}
	statements = append(statements,
		gdast.Var(
			targetLocal,
			"int",
			gdast.Subscript{Object: gdast.V(bufferName), Key: gdast.V(offsetName)},
		),
		gdast.IfStatement{
			Condition: gdast.Lt(gdast.V(targetLocal), gdast.Hex(0x80)),
			Body: []gdast.Statement{
				gdast.Assign(offsetName, gdast.Lit(1), "+="),
			},
			ElseBody: []gdast.Statement{
				g.decodeVarintGuard(bufferName, offsetName, limitName, errorCode),
				gdast.Assign(targetLocal, gdast.V(g.varintValueName())),
				gdast.Assign(offsetName, gdast.V(g.varintSizeName()), "+="),
			},
		},
	)
	return statements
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
		unusedData := allocateCollisionSafeLocal("_data", declarationNamespace, nil)
		unusedStart := allocateCollisionSafeLocal("_start", declarationNamespace, []string{unusedData})
		unusedEnd := allocateCollisionSafeLocal("_end", declarationNamespace, []string{unusedData, unusedStart})
		return gdast.Function{
			Name: rangeMethodName,
			Parameters: []gdast.Parameter{
				{Name: unusedData, TypeHint: "PackedByteArray"},
				{Name: unusedStart, TypeHint: "int"},
				{Name: unusedEnd, TypeHint: "int"},
			},
			ReturnType: "ProtoCoreUtils.ProtobufError",
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("NO_ERRORS")),
			},
		}
	}

	locals := allocateFromBytesRangeLocals(declarationNamespace)
	rangeNamespace := make(map[string]bool, len(declarationNamespace)+5)
	for identifier, active := range declarationNamespace {
		if active {
			rangeNamespace[identifier] = true
		}
	}
	rangeNamespace[locals.startParam] = true
	rangeNamespace[locals.endParam] = true
	rangeNamespace[locals.entryEndLocal] = true
	rangeNamespace[locals.entryTagLocal] = true
	rangeNamespace[locals.rawByteLocal] = true

	body := []gdast.Statement{
		gdast.Var("offset", "int", gdast.V(locals.startParam)),
		gdast.EmptyLine{},
	}

	whileBody := g.tagReadingStatements(locals.endParam)

	totalCases := len(m.Fields) + len(m.Maps) + 1
	for _, o := range m.Oneofs {
		totalCases += len(o.Fields)
	}
	cases := make([]gdast.MatchCase, 0, totalCases)
	for _, f := range m.Fields {
		cases = append(cases, gdast.MatchCase{
			Pattern: strconv.Itoa(f.Number),
			Body:    g.fieldDeserialization(f, nil, locals),
		})
	}
	for _, mf := range m.Maps {
		caseBody := []gdast.Statement{
			gdast.Comment{Text: fmt.Sprintf("Map field %s", mf.Name)},
		}
		caseBody = append(caseBody, g.mapFieldDeserialization(mf, locals)...)
		cases = append(cases, gdast.MatchCase{
			Pattern: strconv.Itoa(mf.Number),
			Body:    caseBody,
		})
	}
	for _, o := range m.Oneofs {
		for _, f := range o.Fields {
			transition := g.newOneofTransition(o, f, rangeNamespace)
			cases = append(cases, gdast.MatchCase{
				Pattern: strconv.Itoa(f.Number),
				Body:    g.fieldDeserialization(f, transition, locals),
			})
		}
	}
	cases = append(cases, gdast.MatchCase{
		Pattern: "_",
		Body: []gdast.Statement{
			gdast.Comment{Text: "Skip unknown field"},
			g.skipUnknownFieldMatch(locals.endParam),
		},
	})

	whileBody = append(whileBody, gdast.MatchStatement{
		Expression: gdast.BinaryOp{Left: gdast.V("tag"), Op: ">>", Right: gdast.Lit(3)},
		Cases:      cases,
	})

	body = append(body,
		gdast.WhileStatement{
			Condition: gdast.Lt(gdast.V("offset"), gdast.V(locals.endParam)),
			Body:      whileBody,
		},
		gdast.EmptyLine{},
		gdast.Ret(protobufErrorExpression("NO_ERRORS")),
	)

	return gdast.Function{
		Name: rangeMethodName,
		Parameters: []gdast.Parameter{
			{Name: "data", TypeHint: "PackedByteArray"},
			{Name: locals.startParam, TypeHint: "int"},
			{Name: locals.endParam, TypeHint: "int"},
		},
		ReturnType: "ProtoCoreUtils.ProtobufError",
		Body:       body,
	}
}

// tagReadingStatements emits the prelude inside the while-loop that reads a
// single field tag into `tag` and advances `offset`. Because `offset < end`
// holds at the top of the loop, single-byte tags (fields 1..15) decode inline
// without a method call.
func (g *generator) tagReadingStatements(endParam string) []gdast.Statement {
	statements := []gdast.Statement{
		gdast.Comment{Text: "Read field tag"},
	}
	statements = append(statements, g.decodeInlineVarintInto("data", "offset", endParam, "tag", "VARINT_NOT_FOUND", true)...)
	statements = append(statements, gdast.EmptyLine{})
	return statements
}

// skipUnknownFieldMatch builds the nested match-on-wire-type block that
// advances `offset` past an unknown field's payload while enforcing the range
// `end` boundary.
func (g *generator) skipUnknownFieldMatch(endParam string) gdast.MatchStatement {
	lengthDelimitedBody := g.decodeInlineVarintInto("data", "offset", endParam, "length", "LENGTH_DELIMITED_SIZE_NOT_FOUND", false)
	lengthDelimitedBody = append(lengthDelimitedBody,
		gdast.IfStatement{
			Condition: gdast.Or(
				gdast.Lt(gdast.V("length"), gdast.Lit(0)),
				gdast.Gt(gdast.V("length"), gdast.Sub(gdast.V(endParam), gdast.V("offset"))),
			),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("LENGTH_DELIMITED_SIZE_MISMATCH")),
			},
		},
		gdast.Assign("offset", gdast.V("length"), "+="),
	)

	return gdast.MatchStatement{
		Expression: gdast.BinaryOp{Left: gdast.V("tag"), Op: "&", Right: gdast.Hex(0x7)},
		Cases: []gdast.MatchCase{
			{
				Pattern: "0",
				Comment: "Varint",
				Body: []gdast.Statement{
					gdast.IfStatement{
						Condition: gdast.And(
							gdast.Lt(gdast.V("offset"), gdast.V(endParam)),
							gdast.Lt(gdast.Subscript{Object: gdast.V("data"), Key: gdast.V("offset")}, gdast.Hex(0x80)),
						),
						Body: []gdast.Statement{
							gdast.Assign("offset", gdast.Lit(1), "+="),
						},
						ElseBody: []gdast.Statement{
							g.decodeVarintGuard("data", "offset", endParam, "VARINT_NOT_FOUND"),
							gdast.Assign("offset", gdast.V(g.varintSizeName()), "+="),
						},
					},
				},
			},
			{
				Pattern: "1",
				Comment: "Fixed64",
				Body: []gdast.Statement{
					gdast.IfStatement{
						Condition: gdast.Gt(gdast.Add(gdast.V("offset"), gdast.Lit(8)), gdast.V(endParam)),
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
				Body:    lengthDelimitedBody,
			},
			{
				Pattern: "5",
				Comment: "Fixed32",
				Body: []gdast.Statement{
					gdast.IfStatement{
						Condition: gdast.Gt(gdast.Add(gdast.V("offset"), gdast.Lit(4)), gdast.V(endParam)),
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
func (g *generator) fieldDeserialization(
	f *ast.Field,
	transition *oneofTransition,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	out := []gdast.Statement{gdast.Comment{Text: fmt.Sprintf("Field %s", f.Name)}}
	if f.Repeated {
		out = append(out, g.repeatedFieldDeserialization(f, locals)...)
	} else {
		out = append(out, g.singleFieldDeserialization(f, transition, locals)...)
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
func (g *generator) singleFieldDeserialization(
	f *ast.Field,
	transition *oneofTransition,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	fieldVar := g.fieldStorageVar(f)
	if transition != nil {
		fieldVar = transition.storageVar
	}
	if g.isEnumField(f) {
		return g.enumVarintAssign(fieldVar, g.renderedFieldType(f), transition, locals)
	}
	switch f.FieldType {
	case "int32", "int64", "uint32", "uint64", "bool":
		return g.varintAssign(fieldVar, f.FieldType == "bool", transition, locals)
	case "sint32":
		return g.zigzag32Assign(fieldVar, transition, locals)
	case "sint64":
		return g.zigzag64Assign(fieldVar, transition, locals)
	case "float":
		return fixedAssign(fieldVar, "decode_float", 4, transition, locals.endParam)
	case "double":
		return fixedAssign(fieldVar, "decode_double", 8, transition, locals.endParam)
	case "fixed32":
		return fixedAssign(fieldVar, "decode_u32", 4, transition, locals.endParam)
	case "sfixed32":
		return fixedAssign(fieldVar, "decode_s32", 4, transition, locals.endParam)
	case "fixed64":
		return fixedAssign(fieldVar, "decode_u64", 8, transition, locals.endParam)
	case "sfixed64":
		return fixedAssign(fieldVar, "decode_s64", 8, transition, locals.endParam)
	case "string":
		return g.stringAssign(fieldVar, transition, locals.endParam)
	case "bytes":
		return g.bytesAssign(fieldVar, transition, locals.endParam)
	default:
		typeName := g.renderedFieldType(f)
		return g.messageAssign(fieldVar, typeName, g.fieldRangeMethodName(f), transition, locals.endParam)
	}
}

// repeatedFieldDeserialization decodes a repeated field. Numeric (varint /
// fixed) types must accept either packed or unpacked encodings; string,
// bytes, and message types are always length-delimited per element.
func (g *generator) repeatedFieldDeserialization(f *ast.Field, locals fromBytesRangeLocals) []gdast.Statement {
	fieldVar := g.fieldStorageVar(f)
	switch f.FieldType {
	case "string":
		return g.repeatedStringAppend(fieldVar, locals.endParam)
	case "bytes":
		return g.repeatedBytesAppend(fieldVar, locals.endParam)
	default:
		if _, ok := scalarTypeMap[f.FieldType]; ok {
			return g.repeatedNumericPackedOrUnpacked(fieldVar, f.FieldType, locals)
		}
		if f.IsEnum {
			return g.repeatedEnumPackedOrUnpacked(fieldVar, g.renderedFieldType(f), locals)
		}
		typeName := g.renderedFieldType(f)
		return g.repeatedMessageAppend(fieldVar, typeName, g.fieldRangeMethodName(f), locals.endParam)
	}
}

// enumVarintAssign decodes a varint into fieldVar, casting the integer value
// to the field's enum type so Godot's INT_AS_ENUM_WITHOUT_CAST warning stays
// silent.
func (g *generator) enumVarintAssign(
	fieldVar, enumType string,
	transition *oneofTransition,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "offset", locals.endParam, locals.rawByteLocal, "VARINT_NOT_FOUND", false)
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	statements = append(statements,
		gdast.Assign(fieldVar, gdast.TypeCast{
			Value:    gdast.V(locals.rawByteLocal),
			TypeName: enumType,
		}),
	)
	return statements
}

// varintAssign decodes a varint into fieldVar. When asBool, the assignment
// converts the integer to a bool via `!= 0`.
func (g *generator) varintAssign(
	fieldVar string,
	asBool bool,
	transition *oneofTransition,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "offset", locals.endParam, locals.rawByteLocal, "VARINT_NOT_FOUND", false)
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	var valueExpression gdast.Expression = gdast.V(locals.rawByteLocal)
	if asBool {
		valueExpression = gdast.Ne(valueExpression, gdast.Lit(0))
	}
	statements = append(statements, gdast.Assign(fieldVar, valueExpression))
	return statements
}

func zigzag32DecodeExpression(varintVariableName string) gdast.Expression {
	return gdast.BinaryOp{
		Left: gdast.Paren(gdast.BinaryOp{
			Left:  gdast.V(varintVariableName),
			Op:    ">>",
			Right: gdast.Lit(1),
		}),
		Op: "^",
		Right: gdast.UnaryOp{
			Op: "-",
			Operand: gdast.Paren(gdast.BinaryOp{
				Left:  gdast.V(varintVariableName),
				Op:    "&",
				Right: gdast.Hex(0x01),
			}),
		},
	}
}

// zigzag32Assign decodes a varint then applies the inline 32-bit zig-zag
// transform to recover the signed value before assigning into fieldVar.
func (g *generator) zigzag32Assign(
	fieldVar string,
	transition *oneofTransition,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "offset", locals.endParam, locals.rawByteLocal, "VARINT_NOT_FOUND", false)
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	statements = append(statements,
		gdast.Assign(fieldVar, zigzag32DecodeExpression(locals.rawByteLocal)),
	)
	return statements
}

// zigzag64Assign decodes a varint then applies the 64-bit zig-zag transform to
// recover the signed value before assigning into fieldVar.
func (g *generator) zigzag64Assign(
	fieldVar string,
	transition *oneofTransition,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "offset", locals.endParam, locals.rawByteLocal, "VARINT_NOT_FOUND", false)
	if transition != nil {
		statements = append(statements, transition.statement())
	}
	statements = append(statements,
		gdast.Assign(
			fieldVar,
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "decode_zigzag64"),
				gdast.V(locals.rawByteLocal),
			),
		),
	)
	return statements
}

// fixedAssign decodes a fixed-width (4 or 8 byte) value directly from `data`
// into fieldVar after bounds-checking against the range end.
func fixedAssign(
	fieldVar, builtinMethod string,
	width int,
	transition *oneofTransition,
	endParam string,
) []gdast.Statement {
	statements := []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Gt(
				gdast.Add(gdast.V("offset"), gdast.Lit(width)),
				gdast.V(endParam),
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
			gdast.Call(gdast.Attr(gdast.V("data"), builtinMethod), gdast.V("offset")),
		),
		gdast.Assign("offset", gdast.Lit(width), "+="),
	)
	return statements
}

// stringAssign decodes a length-prefixed UTF-8 string into fieldVar.
func (g *generator) stringAssign(fieldVar string, transition *oneofTransition, endParam string) []gdast.Statement {
	statements := g.lengthPrefixDecode(endParam)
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
func (g *generator) bytesAssign(fieldVar string, transition *oneofTransition, endParam string) []gdast.Statement {
	statements := g.lengthPrefixDecode(endParam)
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
	endParam string,
) []gdast.Statement {
	statements := g.lengthPrefixDecode(endParam)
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
// prefix and validates it against the remaining range up to endParam.
func (g *generator) lengthPrefixDecode(endParam string) []gdast.Statement {
	return g.bufferLengthPrefixDecode("data", "offset", endParam, "length")
}

func (g *generator) bufferLengthPrefixDecode(bufferName, offsetName, limitName, lengthVariableName string) []gdast.Statement {
	statements := g.decodeInlineVarintInto(bufferName, offsetName, limitName, lengthVariableName, "LENGTH_DELIMITED_SIZE_NOT_FOUND", false)
	statements = append(statements,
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
	)
	return statements
}

// repeatedStringAppend appends a single decoded string to a repeated field's
// backing array. Strings are always length-delimited so there is no packed
// form to consider.
func (g *generator) repeatedStringAppend(fieldVar, endParam string) []gdast.Statement {
	statements := g.lengthPrefixDecode(endParam)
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
func (g *generator) repeatedBytesAppend(fieldVar, endParam string) []gdast.Statement {
	statements := g.lengthPrefixDecode(endParam)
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
func (g *generator) repeatedMessageAppend(fieldVar, typeName, childRangeMethod, endParam string) []gdast.Statement {
	statements := g.lengthPrefixDecode(endParam)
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

func packedOverrunErrorForType(protoType string) string {
	switch protoType {
	case "float", "double", "fixed32", "sfixed32", "fixed64", "sfixed64":
		return "PARSE_INCOMPLETE"
	default:
		return "VARINT_NOT_FOUND"
	}
}

func (g *generator) packedOrUnpackedRepeatedDecode(
	packedElement, unpackedElement []gdast.Statement,
	endParam, packedOverrunError string,
) []gdast.Statement {
	packedBody := g.decodeInlineVarintInto("data", "offset", endParam, "length", "LENGTH_DELIMITED_SIZE_NOT_FOUND", false)
	packedBody = append(packedBody,
		gdast.IfStatement{
			Condition: gdast.Lt(gdast.V("length"), gdast.Lit(0)),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("LENGTH_DELIMITED_SIZE_MISMATCH")),
			},
		},
		gdast.IfStatement{
			Condition: gdast.Gt(
				gdast.V("length"),
				gdast.Sub(gdast.V(endParam), gdast.V("offset")),
			),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression(packedOverrunError)),
			},
		},
		gdast.Var("end_offset", "int", gdast.Add(gdast.V("offset"), gdast.V("length"))),
		gdast.WhileStatement{
			Condition: gdast.Lt(gdast.V("offset"), gdast.V("end_offset")),
			Body:      packedElement,
		},
	)
	return []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Eq(
				gdast.Paren(gdast.BinaryOp{Left: gdast.V("tag"), Op: "&", Right: gdast.Hex(0x7)}),
				gdast.Lit(2),
			),
			Body:     packedBody,
			ElseBody: unpackedElement,
		},
	}
}

// repeatedEnumPackedOrUnpacked decodes a repeated enum field using the same
// packed-or-unpacked varint shape as repeated int32, but casts each appended
// value to the field's enum type so Array[EnumType] does not trigger the
// INT_AS_ENUM_WITHOUT_CAST warning.
func (g *generator) repeatedEnumPackedOrUnpacked(
	fieldVar, enumType string,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	return g.packedOrUnpackedRepeatedDecode(
		g.enumVarintAppend(fieldVar, enumType, "end_offset", locals.rawByteLocal, true),
		g.enumVarintAppend(fieldVar, enumType, locals.endParam, locals.rawByteLocal, false),
		locals.endParam,
		"VARINT_NOT_FOUND",
	)
}

// enumVarintAppend decodes a single varint bounded by limitName and appends it
// to fieldVar cast to the enum type.
func (g *generator) enumVarintAppend(
	fieldVar, enumType, limitName, rawByteLocal string,
	boundsAlreadyChecked bool,
) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "offset", limitName, rawByteLocal, "VARINT_NOT_FOUND", boundsAlreadyChecked)
	statements = append(statements,
		gdast.ExpressionStatement{
			Expression: gdast.Call(
				gdast.Attr(gdast.V(fieldVar), "append"),
				gdast.TypeCast{
					Value:    gdast.V(rawByteLocal),
					TypeName: enumType,
				},
			),
		},
	)
	return statements
}

// repeatedNumericPackedOrUnpacked handles a repeated numeric field by
// branching on the wire type at runtime: a length-delimited tag means a
// packed payload (a nested while-loop drains it bounded by `end_offset`), and
// any other wire type means a single unpacked value bounded by endParam.
func (g *generator) repeatedNumericPackedOrUnpacked(
	fieldVar, protoType string,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	return g.packedOrUnpackedRepeatedDecode(
		g.numericAppend(fieldVar, protoType, "end_offset", locals.rawByteLocal, true),
		g.numericAppend(fieldVar, protoType, locals.endParam, locals.rawByteLocal, false),
		locals.endParam,
		packedOverrunErrorForType(protoType),
	)
}

// numericAppend emits the decode-and-append statements for one repeated
// numeric element bounded by limitName.
func (g *generator) numericAppend(
	fieldVar, protoType, limitName, rawByteLocal string,
	boundsAlreadyChecked bool,
) []gdast.Statement {
	switch protoType {
	case "int32", "int64", "uint32", "uint64":
		return g.varintAppend(fieldVar, false, limitName, rawByteLocal, boundsAlreadyChecked)
	case "bool":
		return g.varintAppend(fieldVar, true, limitName, rawByteLocal, boundsAlreadyChecked)
	case "sint32":
		return g.zigzag32Append(fieldVar, limitName, rawByteLocal, boundsAlreadyChecked)
	case "sint64":
		return g.zigzag64Append(fieldVar, limitName, rawByteLocal, boundsAlreadyChecked)
	case "float":
		return fixedAppend(fieldVar, "decode_float", 4, limitName)
	case "double":
		return fixedAppend(fieldVar, "decode_double", 8, limitName)
	case "fixed32":
		return fixedAppend(fieldVar, "decode_u32", 4, limitName)
	case "sfixed32":
		return fixedAppend(fieldVar, "decode_s32", 4, limitName)
	case "fixed64":
		return fixedAppend(fieldVar, "decode_u64", 8, limitName)
	case "sfixed64":
		return fixedAppend(fieldVar, "decode_s64", 8, limitName)
	}
	return nil
}

// varintAppend decodes a single varint bounded by limitName and appends it to
// fieldVar. When asBool, the value is converted with `!= 0`.
func (g *generator) varintAppend(
	fieldVar string,
	asBool bool,
	limitName, rawByteLocal string,
	boundsAlreadyChecked bool,
) []gdast.Statement {
	var valueExpression gdast.Expression = gdast.V(rawByteLocal)
	if asBool {
		valueExpression = gdast.Ne(valueExpression, gdast.Lit(0))
	}
	statements := g.decodeInlineVarintInto("data", "offset", limitName, rawByteLocal, "VARINT_NOT_FOUND", boundsAlreadyChecked)
	statements = append(statements,
		gdast.ExpressionStatement{
			Expression: gdast.Call(gdast.Attr(gdast.V(fieldVar), "append"), valueExpression),
		},
	)
	return statements
}

// zigzag32Append decodes a varint bounded by limitName, applies the inline
// 32-bit zig-zag transform, and appends the result to fieldVar.
func (g *generator) zigzag32Append(
	fieldVar, limitName, rawByteLocal string,
	boundsAlreadyChecked bool,
) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "offset", limitName, rawByteLocal, "VARINT_NOT_FOUND", boundsAlreadyChecked)
	statements = append(statements,
		gdast.ExpressionStatement{
			Expression: gdast.Call(
				gdast.Attr(gdast.V(fieldVar), "append"),
				zigzag32DecodeExpression(rawByteLocal),
			),
		},
	)
	return statements
}

// zigzag64Append decodes a varint bounded by limitName, applies the 64-bit
// zig-zag transform, and appends the result to fieldVar.
func (g *generator) zigzag64Append(
	fieldVar, limitName, rawByteLocal string,
	boundsAlreadyChecked bool,
) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "offset", limitName, rawByteLocal, "VARINT_NOT_FOUND", boundsAlreadyChecked)
	statements = append(statements,
		gdast.ExpressionStatement{
			Expression: gdast.Call(
				gdast.Attr(gdast.V(fieldVar), "append"),
				gdast.Call(
					gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "decode_zigzag64"),
					gdast.V(rawByteLocal),
				),
			),
		},
	)
	return statements
}

// fixedAppend decodes a fixed-width numeric value directly from `data` bounded
// by limitName and appends it to fieldVar.
func fixedAppend(fieldVar, builtinMethod string, width int, limitName string) []gdast.Statement {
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
				gdast.Call(gdast.Attr(gdast.V("data"), builtinMethod), gdast.V("offset")),
			),
		},
		gdast.Assign("offset", gdast.Lit(width), "+="),
	}
}

// mapFieldDeserialization decodes a single map<K,V> entry message in place over
// `data[offset, offset + length)`: it validates the entry length against
// locals.endParam, then iterates the entry's tag stream bounded by
// locals.entryEndLocal, decoding each `1: key` / `2: value` pair before storing
// it into the map field.
func (g *generator) mapFieldDeserialization(mf *ast.MapField, locals fromBytesRangeLocals) []gdast.Statement {
	statements := g.lengthPrefixDecode(locals.endParam)
	statements = append(statements,
		gdast.EmptyLine{},
		gdast.Var("entry_offset", "int", gdast.V("offset")),
		gdast.Var(locals.entryEndLocal, "int", gdast.Add(gdast.V("offset"), gdast.V("length"))),
		gdast.EmptyLine{},
		typedVar("map_key", gdscriptScalarType(mf.KeyType), mapDefault(mf.KeyType, false)),
		g.mapValueDecl(mf),
		gdast.EmptyLine{},
		gdast.WhileStatement{
			Condition: gdast.Lt(gdast.V("entry_offset"), gdast.V(locals.entryEndLocal)),
			Body:      g.mapEntryLoopBody(mf, locals),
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
// from `data` bounded by locals.entryEndLocal and dispatches to either the key
// or value decoder.
func (g *generator) mapEntryLoopBody(mf *ast.MapField, locals fromBytesRangeLocals) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "entry_offset", locals.entryEndLocal, locals.entryTagLocal, "VARINT_NOT_FOUND", true)
	statements = append(statements,
		gdast.EmptyLine{},
		gdast.MatchStatement{
			Expression: gdast.BinaryOp{Left: gdast.V(locals.entryTagLocal), Op: ">>", Right: gdast.Lit(3)},
			Cases: []gdast.MatchCase{
				{
					Pattern: "1",
					Body: append(
						[]gdast.Statement{gdast.Comment{Text: "Entry key"}},
						g.mapEntryDecode("map_key", mf.KeyType, false, gdscriptScalarType(mf.KeyType), "", locals)...,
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
							locals,
						)...,
					),
				},
			},
		},
	)
	return statements
}

// mapEntryDecode produces the inline decode for a single map-entry field,
// reading directly from `data`/`entry_offset` bounded by locals.entryEndLocal
// and assigning into target.
func (g *generator) mapEntryDecode(
	target, protoType string,
	isEnum bool,
	renderedType, childRangeMethod string,
	locals fromBytesRangeLocals,
) []gdast.Statement {
	if isEnum {
		statements := g.decodeInlineVarintInto("data", "entry_offset", locals.entryEndLocal, locals.rawByteLocal, "VARINT_NOT_FOUND", false)
		statements = append(statements,
			gdast.Assign(target, gdast.TypeCast{
				Value:    gdast.V(locals.rawByteLocal),
				TypeName: renderedType,
			}),
		)
		return statements
	}
	switch protoType {
	case "int32", "int64", "uint32", "uint64", "bool":
		return g.mapVarintAssign(target, protoType == "bool", locals)
	case "sint32":
		return g.mapZigzag32Assign(target, locals)
	case "sint64":
		return g.mapZigzag64Assign(target, locals)
	case "float":
		return mapFixedAssign(target, "decode_float", 4, locals.entryEndLocal)
	case "double":
		return mapFixedAssign(target, "decode_double", 8, locals.entryEndLocal)
	case "fixed32":
		return mapFixedAssign(target, "decode_u32", 4, locals.entryEndLocal)
	case "sfixed32":
		return mapFixedAssign(target, "decode_s32", 4, locals.entryEndLocal)
	case "fixed64":
		return mapFixedAssign(target, "decode_u64", 8, locals.entryEndLocal)
	case "sfixed64":
		return mapFixedAssign(target, "decode_s64", 8, locals.entryEndLocal)
	case "string":
		return g.mapStringAssign(target, locals.entryEndLocal)
	case "bytes":
		return g.mapBytesAssign(target, locals.entryEndLocal)
	default:
		return g.mapMessageAssign(target, renderedType, childRangeMethod, locals.entryEndLocal)
	}
}

// mapVarintAssign decodes a varint from the map-entry range into target.
func (g *generator) mapVarintAssign(target string, asBool bool, locals fromBytesRangeLocals) []gdast.Statement {
	var valueExpression gdast.Expression = gdast.V(locals.rawByteLocal)
	if asBool {
		valueExpression = gdast.Ne(valueExpression, gdast.Lit(0))
	}
	statements := g.decodeInlineVarintInto("data", "entry_offset", locals.entryEndLocal, locals.rawByteLocal, "VARINT_NOT_FOUND", false)
	statements = append(statements, gdast.Assign(target, valueExpression))
	return statements
}

// mapZigzag32Assign decodes a 32-bit zig-zag varint from the map-entry range
// into target.
func (g *generator) mapZigzag32Assign(target string, locals fromBytesRangeLocals) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "entry_offset", locals.entryEndLocal, locals.rawByteLocal, "VARINT_NOT_FOUND", false)
	statements = append(statements,
		gdast.Assign(target, zigzag32DecodeExpression(locals.rawByteLocal)),
	)
	return statements
}

// mapZigzag64Assign decodes a 64-bit zig-zag varint from the map-entry range
// into target.
func (g *generator) mapZigzag64Assign(target string, locals fromBytesRangeLocals) []gdast.Statement {
	statements := g.decodeInlineVarintInto("data", "entry_offset", locals.entryEndLocal, locals.rawByteLocal, "VARINT_NOT_FOUND", false)
	statements = append(statements,
		gdast.Assign(
			target,
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "decode_zigzag64"),
				gdast.V(locals.rawByteLocal),
			),
		),
	)
	return statements
}

// mapFixedAssign decodes a fixed-width numeric directly from `data` within the
// map-entry range into target.
func mapFixedAssign(target, builtinMethod string, width int, entryEndLocal string) []gdast.Statement {
	return []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Gt(
				gdast.Add(gdast.V("entry_offset"), gdast.Lit(width)),
				gdast.V(entryEndLocal),
			),
			Body: []gdast.Statement{
				gdast.Ret(protobufErrorExpression("PARSE_INCOMPLETE")),
			},
		},
		gdast.Assign(
			target,
			gdast.Call(gdast.Attr(gdast.V("data"), builtinMethod), gdast.V("entry_offset")),
		),
		gdast.Assign("entry_offset", gdast.Lit(width), "+="),
	}
}

// mapStringAssign decodes a length-prefixed string from the map-entry range
// into target.
func (g *generator) mapStringAssign(target, entryEndLocal string) []gdast.Statement {
	statements := g.bufferLengthPrefixDecode("data", "entry_offset", entryEndLocal, "str_len")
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
func (g *generator) mapBytesAssign(target, entryEndLocal string) []gdast.Statement {
	statements := g.bufferLengthPrefixDecode("data", "entry_offset", entryEndLocal, "byte_len")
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
func (g *generator) mapMessageAssign(target, typeName, childRangeMethod, entryEndLocal string) []gdast.Statement {
	statements := g.bufferLengthPrefixDecode("data", "entry_offset", entryEndLocal, "msg_len")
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
