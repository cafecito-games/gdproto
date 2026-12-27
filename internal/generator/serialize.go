package generator

import (
	"fmt"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

var toBytesIntoFixedLocals = []string{
	"item",
	"key",
	"value",
}

type toBytesIntoLocals struct {
	resultParam        string
	armLocal           string
	entryOffsetLocal   string
	messageOffsetLocal string
}

func allocateToBytesIntoLocals(declarationNamespace map[string]bool) toBytesIntoLocals {
	enclosing := append([]string(nil), toBytesIntoFixedLocals...)
	resultParam := allocateCollisionSafeLocal("result", declarationNamespace, enclosing)
	enclosing = append(enclosing, resultParam)
	armLocal := allocateCollisionSafeLocal("arm_value", declarationNamespace, enclosing)
	enclosing = append(enclosing, armLocal)
	entryOffsetLocal := allocateCollisionSafeLocal("entry_offset", declarationNamespace, enclosing)
	enclosing = append(enclosing, entryOffsetLocal)
	messageOffsetLocal := allocateCollisionSafeLocal("msg_offset", declarationNamespace, enclosing)
	return toBytesIntoLocals{
		resultParam:        resultParam,
		armLocal:           armLocal,
		entryOffsetLocal:   entryOffsetLocal,
		messageOffsetLocal: messageOffsetLocal,
	}
}

func (g *generator) fieldToBytesIntoMethodName(field *ast.Field) string {
	if resolution, ok := g.fieldResolution(field); ok && resolution.kind == declarationMessage {
		return g.toBytesIntoName(resolution.message)
	}
	return preferredToBytesIntoName
}

func (g *generator) mapValueToBytesIntoMethodName(mapField *ast.MapField) string {
	if resolution, ok := g.mapValueResolution(mapField); ok && resolution.kind == declarationMessage {
		return g.toBytesIntoName(resolution.message)
	}
	return preferredToBytesIntoName
}

// generateToBytes builds the public `to_bytes` method that allocates a single
// root PackedByteArray and delegates wire encoding to the private in-place
// `_to_bytes_into` helper.
func (g *generator) generateToBytes(
	m *ast.Message,
	intoMethodName string,
	declarationNamespace map[string]bool,
) gdast.Function {
	if isEmptyMessage(m) {
		return gdast.Function{
			Name:       "to_bytes",
			ReturnType: "PackedByteArray",
			Body: []gdast.Statement{
				gdast.DocString{Text: "Serialize message to bytes."},
				gdast.Ret(gdast.Call("PackedByteArray")),
			},
		}
	}

	resultLocal := allocateCollisionSafeLocal("result", declarationNamespace, nil)
	return gdast.Function{
		Name:       "to_bytes",
		ReturnType: "PackedByteArray",
		Body: []gdast.Statement{
			gdast.DocString{Text: "Serialize message to bytes."},
			gdast.VarDeclaration{
				Name:         resultLocal,
				TypeHint:     "PackedByteArray",
				InitialValue: gdast.Call("PackedByteArray"),
			},
			gdast.ExpressionStatement{
				Expression: gdast.Call(intoMethodName, gdast.V(resultLocal)),
			},
			gdast.Ret(gdast.V(resultLocal)),
		},
	}
}

// generateToBytesInto builds the private in-place serialization entry point
// that appends the message's wire representation directly into an existing
// PackedByteArray, avoiding temporary child buffer allocations for nested
// messages.
func (g *generator) generateToBytesInto(
	m *ast.Message,
	intoMethodName string,
	names accessorNames,
	declarationNamespace map[string]bool,
) gdast.Function {
	if isEmptyMessage(m) {
		unusedResult := allocateCollisionSafeLocal("_result", declarationNamespace, nil)
		return gdast.Function{
			Name: intoMethodName,
			Parameters: []gdast.Parameter{
				{Name: unusedResult, TypeHint: "PackedByteArray"},
			},
			ReturnType: "void",
			Body:       []gdast.Statement{gdast.PassStatement{}},
		}
	}

	locals := allocateToBytesIntoLocals(declarationNamespace)
	var body []gdast.Statement

	for _, f := range m.Fields {
		body = append(body, g.fieldSerialization(f, locals)...)
	}
	for _, oneof := range m.Oneofs {
		body = append(body, g.oneofSerialization(oneof, names, locals)...)
	}
	for _, mf := range m.Maps {
		body = append(body, g.mapSerialization(mf, locals)...)
	}

	return gdast.Function{
		Name: intoMethodName,
		Parameters: []gdast.Parameter{
			{Name: locals.resultParam, TypeHint: "PackedByteArray"},
		},
		ReturnType: "void",
		Body:       body,
	}
}

// oneofSerialization emits the `match _oneof_<group>` block that serializes
// whichever member of the oneof is currently set; the UNSET case emits no
// bytes by virtue of being absent from the match.
func (g *generator) oneofSerialization(
	oneof *ast.Oneof,
	names accessorNames,
	locals toBytesIntoLocals,
) []gdast.Statement {
	cases := make([]gdast.MatchCase, 0, len(oneof.Fields))
	for _, f := range oneof.Fields {
		tag := (f.Number << 3) | g.fieldWireType(f)
		armDeclaration := gdast.Var(
			locals.armLocal,
			g.renderedFieldType(f),
			gdast.Call(names.get("get_"+f.Name)),
		)
		encodeStatements := g.taggedFieldSerialization(locals.resultParam, tag, gdast.V(locals.armLocal), f, locals.messageOffsetLocal)

		caseBody := []gdast.Statement{
			gdast.Comment{Text: fmt.Sprintf("Field %s", f.Name)},
			armDeclaration,
		}
		if isMessageType(f) {
			caseBody = append(caseBody, gdast.IfStatement{
				Condition: gdast.Ne(gdast.V(locals.armLocal), gdast.Lit(nil)),
				Body:      encodeStatements,
			})
		} else {
			caseBody = append(caseBody, encodeStatements...)
		}
		cases = append(cases, gdast.MatchCase{
			Pattern: oneofEnumQualified(oneof.Name, f.Name),
			Body:    caseBody,
		})
	}
	return []gdast.Statement{
		gdast.Comment{Text: fmt.Sprintf("Oneof group %s", oneof.Name)},
		gdast.MatchStatement{
			Expression: gdast.V(g.oneofTrackingVar(oneof)),
			Cases:      cases,
		},
	}
}

// fieldSerialization produces the comment and conditional/loop block that
// serializes a single regular field directly into locals.resultParam.
func (g *generator) fieldSerialization(f *ast.Field, locals toBytesIntoLocals) []gdast.Statement {
	tag := (f.Number << 3) | g.fieldWireType(f)
	fieldVar := g.fieldStorageVar(f)

	if f.Repeated {
		return []gdast.Statement{
			gdast.Comment{Text: fmt.Sprintf("Field %s (repeated)", f.Name)},
			gdast.ForStatement{
				Variable: "item",
				TypeHint: g.renderedFieldType(f),
				Iterable: gdast.V(fieldVar),
				Body:     g.taggedFieldSerialization(locals.resultParam, tag, gdast.V("item"), f, locals.messageOffsetLocal),
			},
		}
	}

	return []gdast.Statement{
		gdast.Comment{Text: fmt.Sprintf("Field %s", f.Name)},
		gdast.IfStatement{
			Condition: g.fieldDefaultCondition(fieldVar, f),
			Body:      g.taggedFieldSerialization(locals.resultParam, tag, gdast.V(fieldVar), f, locals.messageOffsetLocal),
		},
	}
}

// isEnumField reports whether f's declared type resolves to an enum.
func (g *generator) isEnumField(f *ast.Field) bool {
	return f.IsEnum
}

// fieldWireType returns the wire-type code for a field, treating enum-typed
// fields as varint per the proto3 spec.
func (g *generator) fieldWireType(f *ast.Field) int {
	if g.isEnumField(f) {
		return wireTypeVarint
	}
	return wireType(f.FieldType)
}

// mapValueWireType returns the wire-type code for a map value, treating
// enum-typed values as varint (same fix as fieldWireType).
func (g *generator) mapValueWireType(mf *ast.MapField) int {
	if mf.ValueIsEnum {
		return wireTypeVarint
	}
	return wireType(mf.ValueType)
}

// fieldDefaultCondition returns the GDScript expression that guards the
// serialization of a non-repeated field. Scalar types compare against their
// proto3 zero value; enum-typed fields compare against 0 (the proto3 enum
// zero value); message types compare against null.
func (g *generator) fieldDefaultCondition(fieldVar string, f *ast.Field) gdast.Expression {
	if tracksScalarPresence(f) {
		return gdast.V(g.presenceVar(f))
	}
	if defaultLiteral, ok := scalarDefaultMap[f.FieldType]; ok {
		return gdast.Ne(gdast.V(fieldVar), gdast.RawExpression{Code: defaultLiteral})
	}
	if g.isEnumField(f) {
		return gdast.Ne(gdast.V(fieldVar), gdast.RawExpression{Code: "0"})
	}
	return gdast.Ne(gdast.V(fieldVar), gdast.Lit(nil))
}

func protoCoreUtilsCallStatement(methodName string, arguments ...gdast.Expression) gdast.Statement {
	return gdast.ExpressionStatement{
		Expression: gdast.Call(
			gdast.Attr(gdast.V(ProtoCoreUtilsClassName), methodName),
			arguments...,
		),
	}
}

func inPlaceMessageSerializationStatements(
	target string,
	tag int,
	valueExpression gdast.Expression,
	childIntoMethod string,
	offsetLocal string,
) []gdast.Statement {
	targetVar := gdast.V(target)
	return []gdast.Statement{
		gdast.Var(
			offsetLocal,
			"int",
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "begin_length_delimited"),
				targetVar,
				gdast.Lit(tag),
			),
		),
		gdast.ExpressionStatement{
			Expression: gdast.Call(gdast.Attr(valueExpression, childIntoMethod), targetVar),
		},
		protoCoreUtilsCallStatement("end_length_delimited", targetVar, gdast.V(offsetLocal)),
	}
}

// taggedFieldSerialization emits the in-place write statements that encode a
// precomputed field tag and value directly into target.
func (g *generator) taggedFieldSerialization(
	target string,
	tag int,
	valueExpression gdast.Expression,
	f *ast.Field,
	messageOffsetLocal string,
) []gdast.Statement {
	return taggedValueSerializationForType(
		target,
		tag,
		valueExpression,
		f.FieldType,
		g.isEnumField(f),
		g.fieldToBytesIntoMethodName(f),
		messageOffsetLocal,
	)
}

func taggedValueSerializationForType(
	target string,
	tag int,
	valueExpression gdast.Expression,
	protoType string,
	isEnum bool,
	childIntoMethod string,
	messageOffsetLocal string,
) []gdast.Statement {
	targetVar := gdast.V(target)
	tagLiteral := gdast.Lit(tag)

	if isEnum {
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_varint_field", targetVar, tagLiteral, valueExpression),
		}
	}
	switch protoType {
	case "double":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_double_field", targetVar, tagLiteral, valueExpression),
		}
	case "float":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_float_field", targetVar, tagLiteral, valueExpression),
		}
	case "fixed32":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_fixed32_field", targetVar, tagLiteral, valueExpression),
		}
	case "sfixed32":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_sfixed32_field", targetVar, tagLiteral, valueExpression),
		}
	case "fixed64":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_fixed64_field", targetVar, tagLiteral, valueExpression),
		}
	case "sfixed64":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_sfixed64_field", targetVar, tagLiteral, valueExpression),
		}
	case "sint32":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_sint32_field", targetVar, tagLiteral, valueExpression),
		}
	case "sint64":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_sint64_field", targetVar, tagLiteral, valueExpression),
		}
	case "bool":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_bool_field", targetVar, tagLiteral, valueExpression),
		}
	case "int32", "int64", "uint32", "uint64":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_varint_field", targetVar, tagLiteral, valueExpression),
		}
	case "string":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_string_field", targetVar, tagLiteral, valueExpression),
		}
	case "bytes":
		return []gdast.Statement{
			protoCoreUtilsCallStatement("append_bytes_field", targetVar, tagLiteral, valueExpression),
		}
	default:
		return inPlaceMessageSerializationStatements(
			target,
			tag,
			valueExpression,
			childIntoMethod,
			messageOffsetLocal,
		)
	}
}

// mapSerialization emits the comment and for-loop block that serializes a map
// field directly into locals.resultParam without allocating temporary entry or
// nested-message buffers.
func (g *generator) mapSerialization(mf *ast.MapField, locals toBytesIntoLocals) []gdast.Statement {
	fieldVar := g.mapStorageVar(mf)
	tag := (mf.Number << 3) | wireTypeLengthDelimited
	keyTag := (1 << 3) | wireType(mf.KeyType)
	valueTag := (2 << 3) | g.mapValueWireType(mf)

	valueWriteStatements := taggedValueSerializationForType(
		locals.resultParam,
		valueTag,
		gdast.V("value"),
		mf.ValueType,
		mf.ValueIsEnum,
		g.mapValueToBytesIntoMethodName(mf),
		locals.messageOffsetLocal,
	)
	if !mf.ValueIsEnum {
		if _, isScalar := scalarTypeMap[mf.ValueType]; !isScalar {
			valueWriteStatements = []gdast.Statement{
				gdast.IfStatement{
					Condition: gdast.Ne(gdast.V("value"), gdast.Lit(nil)),
					Body:      valueWriteStatements,
				},
			}
		}
	}

	keyWriteStatements := taggedValueSerializationForType(
		locals.resultParam,
		keyTag,
		gdast.V("key"),
		mf.KeyType,
		false,
		"",
		locals.messageOffsetLocal,
	)

	forBody := make([]gdast.Statement, 0, 4+len(keyWriteStatements)+len(valueWriteStatements))
	forBody = append(forBody,
		gdast.Var("value", g.renderedMapValueType(mf), gdast.Subscript{Object: gdast.V(fieldVar), Key: gdast.V("key")}),
		gdast.Var(
			locals.entryOffsetLocal,
			"int",
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "begin_length_delimited"),
				gdast.V(locals.resultParam),
				gdast.Lit(tag),
			),
		),
	)
	forBody = append(forBody, keyWriteStatements...)
	forBody = append(forBody, valueWriteStatements...)
	forBody = append(forBody,
		protoCoreUtilsCallStatement("end_length_delimited", gdast.V(locals.resultParam), gdast.V(locals.entryOffsetLocal)),
	)

	return []gdast.Statement{
		gdast.Comment{Text: fmt.Sprintf("Map field %s", mf.Name)},
		gdast.ForStatement{
			Variable: "key",
			TypeHint: gdscriptScalarType(mf.KeyType),
			Iterable: gdast.V(fieldVar),
			Body:     forBody,
		},
	}
}
