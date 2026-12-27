package generator

import (
	"fmt"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

var toBytesEnclosingLocals = []string{
	"entry_offset",
	"item",
	"key",
	"result",
	"value",
}

// generateToBytes builds the `to_bytes` method that serializes a message
// instance to a PackedByteArray using the proto wire format.
func (g *generator) generateToBytes(
	m *ast.Message,
	names accessorNames,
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

	body := []gdast.Statement{
		gdast.DocString{Text: "Serialize message to bytes."},
		gdast.VarDeclaration{
			Name:         "result",
			TypeHint:     "PackedByteArray",
			InitialValue: gdast.Call("PackedByteArray"),
		},
	}

	for _, f := range m.Fields {
		body = append(body, g.fieldSerialization(f)...)
	}
	armLocal := allocateCollisionSafeLocal("arm_value", declarationNamespace, toBytesEnclosingLocals)
	for _, oneof := range m.Oneofs {
		body = append(body, g.oneofSerialization(oneof, names, armLocal)...)
	}
	entryOffsetLocal := allocateCollisionSafeLocal("entry_offset", declarationNamespace, append(append([]string(nil), toBytesEnclosingLocals[:0]...), "arm_value", "item", "key", "result", "value"))
	for _, mf := range m.Maps {
		body = append(body, g.mapSerialization(mf, entryOffsetLocal)...)
	}

	body = append(body, gdast.Ret(gdast.V("result")))

	return gdast.Function{
		Name:       "to_bytes",
		ReturnType: "PackedByteArray",
		Body:       body,
	}
}

// oneofSerialization emits the `match _oneof_<group>` block that serializes
// whichever member of the oneof is currently set; the UNSET case emits no
// bytes by virtue of being absent from the match.
func (g *generator) oneofSerialization(
	oneof *ast.Oneof,
	names accessorNames,
	armLocal string,
) []gdast.Statement {
	cases := make([]gdast.MatchCase, 0, len(oneof.Fields))
	for _, f := range oneof.Fields {
		tag := (f.Number << 3) | g.fieldWireType(f)
		armDeclaration := gdast.Var(
			armLocal,
			g.renderedFieldType(f),
			gdast.Call(names.get("get_"+f.Name)),
		)
		encodeStatement := g.taggedFieldSerialization("result", tag, gdast.V(armLocal), f)

		caseBody := []gdast.Statement{
			gdast.Comment{Text: fmt.Sprintf("Field %s", f.Name)},
			armDeclaration,
		}
		if isMessageType(f) {
			caseBody = append(caseBody, gdast.IfStatement{
				Condition: gdast.Ne(gdast.V(armLocal), gdast.Lit(nil)),
				Body:      []gdast.Statement{encodeStatement},
			})
		} else {
			caseBody = append(caseBody, encodeStatement)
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
// serializes a single regular field.
func (g *generator) fieldSerialization(f *ast.Field) []gdast.Statement {
	tag := (f.Number << 3) | g.fieldWireType(f)
	fieldVar := g.fieldStorageVar(f)

	if f.Repeated {
		return []gdast.Statement{
			gdast.Comment{Text: fmt.Sprintf("Field %s (repeated)", f.Name)},
			gdast.ForStatement{
				Variable: "item",
				TypeHint: g.renderedFieldType(f),
				Iterable: gdast.V(fieldVar),
				Body: []gdast.Statement{
					g.taggedFieldSerialization("result", tag, gdast.V("item"), f),
				},
			},
		}
	}

	return []gdast.Statement{
		gdast.Comment{Text: fmt.Sprintf("Field %s", f.Name)},
		gdast.IfStatement{
			Condition: g.fieldDefaultCondition(fieldVar, f),
			Body: []gdast.Statement{
				g.taggedFieldSerialization("result", tag, gdast.V(fieldVar), f),
			},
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

// taggedFieldSerialization emits the single in-place ProtoCoreUtils append call
// that writes a precomputed field tag and value directly into target.
func (g *generator) taggedFieldSerialization(
	target string,
	tag int,
	valueExpression gdast.Expression,
	f *ast.Field,
) gdast.Statement {
	return taggedValueSerializationForType(target, tag, valueExpression, f.FieldType, g.isEnumField(f))
}

func taggedValueSerializationForType(
	target string,
	tag int,
	valueExpression gdast.Expression,
	protoType string,
	isEnum bool,
) gdast.Statement {
	targetVar := gdast.V(target)
	tagLiteral := gdast.Lit(tag)

	if isEnum {
		return protoCoreUtilsCallStatement("append_varint_field", targetVar, tagLiteral, valueExpression)
	}
	switch protoType {
	case "double":
		return protoCoreUtilsCallStatement("append_double_field", targetVar, tagLiteral, valueExpression)
	case "float":
		return protoCoreUtilsCallStatement("append_float_field", targetVar, tagLiteral, valueExpression)
	case "fixed32":
		return protoCoreUtilsCallStatement("append_fixed32_field", targetVar, tagLiteral, valueExpression)
	case "sfixed32":
		return protoCoreUtilsCallStatement("append_sfixed32_field", targetVar, tagLiteral, valueExpression)
	case "fixed64":
		return protoCoreUtilsCallStatement("append_fixed64_field", targetVar, tagLiteral, valueExpression)
	case "sfixed64":
		return protoCoreUtilsCallStatement("append_sfixed64_field", targetVar, tagLiteral, valueExpression)
	case "sint32":
		return protoCoreUtilsCallStatement("append_sint32_field", targetVar, tagLiteral, valueExpression)
	case "sint64":
		return protoCoreUtilsCallStatement("append_sint64_field", targetVar, tagLiteral, valueExpression)
	case "bool":
		return protoCoreUtilsCallStatement("append_bool_field", targetVar, tagLiteral, valueExpression)
	case "int32", "int64", "uint32", "uint64":
		return protoCoreUtilsCallStatement("append_varint_field", targetVar, tagLiteral, valueExpression)
	case "string":
		return protoCoreUtilsCallStatement("append_string_field", targetVar, tagLiteral, valueExpression)
	case "bytes":
		return protoCoreUtilsCallStatement("append_bytes_field", targetVar, tagLiteral, valueExpression)
	default:
		return protoCoreUtilsCallStatement(
			"append_bytes_field",
			targetVar,
			tagLiteral,
			gdast.Call(gdast.Attr(valueExpression, "to_bytes")),
		)
	}
}

// mapSerialization emits the comment and for-loop block that serializes a map
// field directly into result without allocating a temporary entry buffer per
// key/value pair.
func (g *generator) mapSerialization(mf *ast.MapField, entryOffsetLocal string) []gdast.Statement {
	fieldVar := g.mapStorageVar(mf)
	tag := (mf.Number << 3) | wireTypeLengthDelimited
	keyTag := (1 << 3) | wireType(mf.KeyType)
	valueTag := (2 << 3) | g.mapValueWireType(mf)

	valueWriteStatement := taggedValueSerializationForType("result", valueTag, gdast.V("value"), mf.ValueType, mf.ValueIsEnum)
	if !mf.ValueIsEnum {
		if _, isScalar := scalarTypeMap[mf.ValueType]; !isScalar {
			valueWriteStatement = gdast.IfStatement{
				Condition: gdast.Ne(gdast.V("value"), gdast.Lit(nil)),
				Body:      []gdast.Statement{valueWriteStatement},
			}
		}
	}

	forBody := []gdast.Statement{
		gdast.Var("value", g.renderedMapValueType(mf), gdast.Subscript{Object: gdast.V(fieldVar), Key: gdast.V("key")}),
		gdast.Var(
			entryOffsetLocal,
			"int",
			gdast.Call(
				gdast.Attr(gdast.V(ProtoCoreUtilsClassName), "begin_length_delimited"),
				gdast.V("result"),
				gdast.Lit(tag),
			),
		),
		taggedValueSerializationForType("result", keyTag, gdast.V("key"), mf.KeyType, false),
		valueWriteStatement,
		protoCoreUtilsCallStatement("end_length_delimited", gdast.V("result"), gdast.V(entryOffsetLocal)),
	}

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
