package generator

import (
	"path/filepath"
	"strconv"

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
	g.allocatePresenceNames(m)
	resource := g.isResourceMessage(m)
	accessorNames := g.allocateAccessorNames(m, resource)
	oneofHelpers := g.allocateOneofHelperNames(m, resource, accessorNames)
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
			statements = append(statements, gdast.VarDeclaration{
				Annotations:  storageAnnotations(resource),
				Name:         oneofTrackingVar(oneof.Name),
				TypeHint:     enumName,
				InitialValue: gdast.RawExpression{Code: enumName + ".UNSET"},
			})
		}
	}

	if accessors := g.generateAccessors(m, resource, accessorNames, oneofHelpers); len(accessors) > 0 {
		statements = append(statements, gdast.Comment{Text: "Accessors"})
		statements = append(statements, accessors...)
	}

	if len(m.Oneofs) > 0 {
		statements = append(statements, gdast.Comment{Text: "Oneof case getters"})
		for _, oneof := range m.Oneofs {
			preferred := "get_" + oneof.Name + "_case"
			statements = append(statements, generateOneofCaseGetter(oneof, accessorNames.get(preferred)))
		}
	}

	if g.options.EmitTextFormat {
		if helpers := g.generateEnumNameAndParserHelpers(m); len(helpers) > 0 {
			statements = append(statements, gdast.Comment{Text: "Enum name lookup helpers"})
			statements = append(statements, helpers...)
		}
	}

	declarationNamespace := g.messageDeclarationNamespace(m, resource, accessorNames, oneofHelpers)
	for _, nativeMethod := range sortedNativeMethods() {
		declarationNamespace[nativeMethod] = true
	}
	serialization := []gdast.Node{
		gdast.Comment{Text: "Serialization"},
		g.generateToBytes(m),
		g.generateFromBytes(m, oneofHelpers, declarationNamespace),
	}
	if g.options.EmitTextFormat {
		bytesLocals := g.allocateFromTextBytesLocals(m, resource, accessorNames, oneofHelpers)
		serialization = append(serialization,
			g.generateToText(m),
			g.generateFromText(m, oneofHelpers, declarationNamespace, bytesLocals),
		)
	}
	serialization = append(serialization, g.generateToString(m))
	statements = append(statements, serialization...)

	baseClass := "RefCounted"
	if resource {
		baseClass = "Resource"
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
// for every regular, oneof, and map field of the message.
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
		for _, f := range oneof.Fields {
			out = append(out, g.fieldDeclaration(f, resource))
		}
	}

	for _, mf := range m.Maps {
		keyType := gdscriptScalarType(mf.KeyType)
		valueType := g.renderedMapValueType(mf)
		out = append(out, gdast.VarDeclaration{
			Annotations:  storageAnnotations(resource),
			Name:         "_" + mf.Name,
			TypeHint:     "Dictionary[" + keyType + ", " + valueType + "]",
			InitialValue: gdast.Dictionary{},
		})
	}

	return out
}

// fieldDeclaration produces a single `var _name: Type = default` declaration
// for a regular or oneof field. Repeated fields use Array[Type] = [].
func (g *generator) fieldDeclaration(f *ast.Field, resource bool) gdast.VarDeclaration {
	if f.Repeated {
		gdType := g.renderedFieldType(f)
		return gdast.VarDeclaration{
			Annotations:  storageAnnotations(resource),
			Name:         "_" + f.Name,
			TypeHint:     "Array[" + gdType + "]",
			InitialValue: gdast.Array{},
		}
	}
	gdType := g.renderedFieldType(f)
	def := g.fieldDefault(f)
	return gdast.VarDeclaration{
		Annotations:  storageAnnotations(resource),
		Name:         "_" + f.Name,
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

// allocatePresenceNames keeps optional tracking separate from user fields such
// as has_count, which already own the private variable _has_count.
func (g *generator) allocatePresenceNames(m *ast.Message) {
	used := map[string]bool{}
	for _, f := range m.Fields {
		used["_"+f.Name] = true
	}
	for _, f := range m.Maps {
		used["_"+f.Name] = true
	}
	for _, e := range m.NestedEnums {
		used[e.Name] = true
	}
	for _, o := range m.Oneofs {
		used[oneofTrackingVar(o.Name)] = true
		used[oneofEnumName(o.Name)] = true
		for _, f := range o.Fields {
			used["_"+f.Name] = true
		}
	}
	for _, f := range m.Fields {
		if !tracksScalarPresence(f) {
			continue
		}
		name := "_has_" + f.Name
		for suffix := 2; used[name]; suffix++ {
			name = "_has_" + f.Name + "_" + strconv.Itoa(suffix)
		}
		used[name] = true
		g.presenceNames[f] = name
	}
}
