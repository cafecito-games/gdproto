package generator

import (
	"path/filepath"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

// generateEnum converts a proto Enum into a gdast EnumDefinition.
func generateEnum(e *ast.Enum) gdast.EnumDefinition {
	values := make([]gdast.EnumValue, 0, len(e.Values))
	for _, v := range e.Values {
		number := v.Number
		values = append(values, gdast.EnumValue{Name: v.Name, Value: &number})
	}
	return gdast.EnumDefinition{Name: e.Name, Values: values}
}

// generateMessageFiles returns one GeneratedFile for the given message and one
// for each of its nested messages (recursively, flattened). classChain is the
// concatenated PascalCase parent chain (without separators) used to derive
// each generated class name; protoChain is the dotted proto-FQN-style scope
// without the package prefix, used to resolve same-file type references.
func (g *generator) generateMessageFiles(m *ast.Message, classChain, protoChain string) []GeneratedFile {
	className := g.prefix + classChain + m.Name
	scope := m.Name
	if protoChain != "" {
		scope = protoChain + "." + m.Name
	}
	class := g.generateMessageClass(m, className)
	out := []GeneratedFile{{
		Filename:  className + ".pb.gd",
		ClassName: className,
		Class:     class,
		protoFQN:  scope,
	}}
	childClassChain := classChain + m.Name
	for _, nested := range m.NestedMessages {
		out = append(out, g.generateMessageFiles(nested, childClassChain, scope)...)
	}
	return out
}

// generateMessageClass produces the file-level ClassDefinition for a single
// proto message. Nested enums remain inline inside the class body; nested
// messages are emitted as sibling files by generateMessageFiles and are
// intentionally NOT included here.
func (g *generator) generateMessageClass(m *ast.Message, className string) *gdast.ClassDefinition {
	resource := g.isResourceMessage(m)
	accessorNames := g.allocateAccessorNames(m, resource)
	declarationNamespace := g.allocateMessageNames(m, resource, accessorNames)
	for nativeMethod := range resourceNativeMethods {
		declarationNamespace[nativeMethod] = true
	}
	for _, baseMember := range g.baseClassNames.allocatedIdentifiers() {
		declarationNamespace[baseMember] = true
	}
	var statements []gdast.Node

	for _, e := range m.NestedEnums {
		statements = append(statements,
			gdast.Comment{Text: "Nested enum"},
			generateEnum(e),
		)
	}

	// Enums precede vars: gdkit's class-definitions-order puts the enums
	// slot ahead of the pubvars/prvvars slots, so the oneof enums cannot
	// be emitted alongside the oneof tracking var further down.
	if len(m.Oneofs) > 0 {
		statements = append(statements, gdast.Comment{Text: "Oneof enums"})
		for _, oneof := range m.Oneofs {
			statements = append(statements, generateOneofEnum(oneof))
		}
	}

	if declarations := g.generateFieldDeclarations(m, resource); len(declarations) > 0 {
		statements = append(statements, gdast.Comment{Text: "Fields"})
		statements = append(statements, declarations...)
	}

	if len(m.Oneofs) > 0 {
		statements = append(statements, gdast.Comment{Text: "Oneof tracking"})
		for _, oneof := range m.Oneofs {
			enumName := oneofEnumName(oneof.Name)
			setter := ""
			if resource {
				setter = g.oneofSetterName(oneof)
			}
			statements = append(statements, gdast.VarDeclaration{
				Annotations:  storageAnnotations(resource),
				Name:         g.oneofTrackingVar(oneof),
				TypeHint:     enumName,
				InitialValue: gdast.RawExpression{Code: enumName + ".UNSET"},
				Setter:       setter,
			})
		}
		if resource {
			statements = append(statements, gdast.Var(g.legacyOneofVar(m), "Variant", gdast.Lit(nil)))
		}
	}

	if resource && len(m.Oneofs) > 0 {
		if legacyHelpers := g.generateResourceLegacyOneofHelpers(m, declarationNamespace); len(legacyHelpers) > 0 {
			statements = append(statements, gdast.Comment{Text: "Legacy Resource oneof restore"})
			statements = append(statements, legacyHelpers...)
		}
	}

	if accessors := g.generateAccessors(m, resource, accessorNames); len(accessors) > 0 {
		statements = append(statements, gdast.Comment{Text: "Accessors"})
		statements = append(statements, accessors...)
	}

	if len(m.Oneofs) > 0 {
		statements = append(statements, gdast.Comment{Text: "Oneof case getters"})
		for _, oneof := range m.Oneofs {
			preferred := "get_" + oneof.Name + "_case"
			statements = append(statements, g.generateOneofCaseGetter(oneof, accessorNames.get(preferred)))
		}
	}

	if g.options.EmitTextFormat {
		if helpers := g.generateEnumNameAndParserHelpers(m); len(helpers) > 0 {
			statements = append(statements, gdast.Comment{Text: "Enum name lookup helpers"})
			statements = append(statements, helpers...)
		}
	}

	intoMethodName := g.toBytesIntoName(m)
	rangeMethodName := g.fromBytesRangeName(m)
	serialization := []gdast.Node{
		gdast.Comment{Text: "Serialization"},
		g.generateToBytes(m, intoMethodName, declarationNamespace),
		g.generateToBytesInto(m, intoMethodName, accessorNames, declarationNamespace),
		g.generateFromBytes(rangeMethodName),
		g.generateFromBytesRange(m, rangeMethodName, declarationNamespace),
	}
	if g.options.EmitTextFormat {
		bytesLocals := g.allocateFromTextBytesLocals(m, declarationNamespace)
		serialization = append(serialization,
			g.generateToText(m, accessorNames, declarationNamespace),
			g.generateFromText(m, declarationNamespace, bytesLocals),
		)
	}
	serialization = append(serialization, g.generateToString(m, accessorNames, declarationNamespace))
	statements = append(statements, serialization...)

	baseClass := ProtoMessageClassName
	if resource {
		baseClass = ProtoResourceMessageClassName
	}
	return &gdast.ClassDefinition{
		ClassNameDirective: className,
		Extends:            baseClass,
		LeadingComment:     gdkitSuppressions,
		HeaderComment:      headerCommentText(filepath.Base(g.sourceName)),
		Statements:         statements,
	}
}

// isEmptyMessage reports whether a message declares no serializable members
// (no regular fields, oneofs, or maps). Such messages generate collapsed,
// single-line serialization method bodies.
func isEmptyMessage(m *ast.Message) bool {
	return len(m.Fields) == 0 && len(m.Oneofs) == 0 && len(m.Maps) == 0
}

// generateFieldDeclarations emits the `var _name: Type = default` declarations
// for every regular field, oneof storage slot, and map field of the message.
func (g *generator) generateFieldDeclarations(m *ast.Message, resource bool) []gdast.Node {
	var out []gdast.Node

	for _, f := range m.Fields {
		out = append(out, g.fieldDeclaration(f, resource))
		if tracksScalarPresence(f) {
			out = append(out, gdast.VarDeclaration{
				Annotations:  storageAnnotations(resource),
				Name:         g.presenceVar(f),
				TypeHint:     "bool",
				InitialValue: gdast.Lit(false),
			})
		}
	}

	for _, oneof := range m.Oneofs {
		out = append(out, gdast.VarDeclaration{
			Annotations:  storageAnnotations(resource),
			Name:         g.oneofStorageVar(oneof),
			TypeHint:     "Variant",
			InitialValue: gdast.Lit(nil),
		})
	}

	for _, mf := range m.Maps {
		keyType := gdscriptScalarType(mf.KeyType)
		valueType := g.renderedMapValueType(mf)
		out = append(out, gdast.VarDeclaration{
			Annotations:  storageAnnotations(resource),
			Name:         g.mapStorageVar(mf),
			TypeHint:     "Dictionary[" + keyType + ", " + valueType + "]",
			InitialValue: gdast.Dictionary{},
		})
	}

	return out
}

// fieldDeclaration produces a single `var _name: Type = default` declaration
// for a regular field. Repeated fields use Array[Type] = [].
func (g *generator) fieldDeclaration(f *ast.Field, resource bool) gdast.VarDeclaration {
	storageName := g.fieldStorageVar(f)
	if f.Repeated {
		gdType := g.renderedFieldType(f)
		return gdast.VarDeclaration{
			Annotations:  storageAnnotations(resource),
			Name:         storageName,
			TypeHint:     "Array[" + gdType + "]",
			InitialValue: gdast.Array{},
		}
	}
	gdType := g.renderedFieldType(f)
	def := g.fieldDefault(f)
	return gdast.VarDeclaration{
		Annotations:  storageAnnotations(resource),
		Name:         storageName,
		TypeHint:     gdType,
		InitialValue: gdast.RawExpression{Code: def},
	}
}

// fieldDefault returns the default-value expression for a field's declaration.
// Scalar fields use their proto3 zero value; enum-typed fields use the integer
// literal 0 (the proto3 enum zero value); message fields default to null.
func (g *generator) fieldDefault(f *ast.Field) string {
	if def, ok := scalarDefaultMap[f.FieldType]; ok {
		return def
	}
	if f.IsEnum {
		return "0 as " + g.renderedFieldType(f)
	}
	return "null"
}

// gdscriptScalarType returns the GDScript type for a scalar proto type, or the
// proto type unchanged when not a scalar.
func gdscriptScalarType(protoType string) string {
	if t, ok := scalarTypeMap[protoType]; ok {
		return t
	}
	return protoType
}

// scalarTypeMap maps proto3 scalar type names to GDScript type names.
var scalarTypeMap = map[string]string{
	"double":   "float",
	"float":    "float",
	"int32":    "int",
	"int64":    "int",
	"uint32":   "int",
	"uint64":   "int",
	"sint32":   "int",
	"sint64":   "int",
	"fixed32":  "int",
	"fixed64":  "int",
	"sfixed32": "int",
	"sfixed64": "int",
	"bool":     "bool",
	"string":   "String",
	"bytes":    "PackedByteArray",
}

// scalarDefaultMap maps proto3 scalar type names to their GDScript default
// value expressions for proto3 zero semantics.
var scalarDefaultMap = map[string]string{
	"double":   "0.0",
	"float":    "0.0",
	"int32":    "0",
	"int64":    "0",
	"uint32":   "0",
	"uint64":   "0",
	"sint32":   "0",
	"sint64":   "0",
	"fixed32":  "0",
	"fixed64":  "0",
	"sfixed32": "0",
	"sfixed64": "0",
	"bool":     "false",
	"string":   `""`,
	"bytes":    "PackedByteArray()",
}
