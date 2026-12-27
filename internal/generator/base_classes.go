package generator

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/cafecito-games/gdparser"
	gdparserast "github.com/cafecito-games/gdparser/ast"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

// Generated runtime filenames and global GDScript class_name identifiers.
const (
	ProtoCoreUtilsFilename        = "proto_core_utils.gd"
	ProtoCoreUtilsClassName       = "ProtoCoreUtils"
	ProtoMessageFilename          = "proto_message.gd"
	ProtoMessageClassName         = "ProtoMessage"
	ProtoResourceMessageFilename  = "proto_resource_message.gd"
	ProtoResourceMessageClassName = "ProtoResourceMessage"

	baseClassVarintValueName  = "gdproto_varint_value"
	baseClassVarintSizeName   = "gdproto_varint_size"
	baseClassDecodeVarintName = "gdproto_decode_varint"
)

// reservedCoreRuntimeClassNames lists global GDScript class_name identifiers
// emitted whenever any declaration (enum or message) is generated.
var reservedCoreRuntimeClassNames = []string{
	ProtoCoreUtilsClassName,
}

// reservedMessageRuntimeClassNames lists global GDScript class_name identifiers
// emitted only when at least one message is generated.
var reservedMessageRuntimeClassNames = []string{
	ProtoMessageClassName,
	ProtoResourceMessageClassName,
}

// reservedGeneratedMethodLocals lists fixed parameter, local variable, and
// loop iterator names emitted inside generated message methods across all
// field, map, oneof, binary, text-format, and Resource restore shapes.
// Reserving them prevents base-class member variables from triggering
// GDScript's SHADOWED_VARIABLE_BASE_CLASS warning under strict warning
// configurations, even for schemas that do not exercise every field shape.
var reservedGeneratedMethodLocals = []string{
	"_data",
	"_end",
	"_indent_level",
	"_result",
	"_start",
	"_text",
	"all_staged",
	"arm_case",
	"arm_value",
	"brace_code",
	"byte_len",
	"current_byte",
	"data",
	"depth",
	"end",
	"end_offset",
	"entry",
	"entry_data",
	"entry_end",
	"entry_field",
	"entry_field_number",
	"entry_key",
	"entry_msg_data",
	"entry_msg_result",
	"entry_name_result",
	"entry_offset",
	"entry_tag",
	"enum_name",
	"enum_result",
	"enum_value",
	"existing_all",
	"existing_group",
	"field_name",
	"field_number",
	"float_result",
	"group_staged",
	"id_pos",
	"id_result",
	"id_value",
	"indent",
	"indent_level",
	"inner_indent",
	"item",
	"key",
	"key_data",
	"key_msg_data",
	"length",
	"limit",
	"map_key",
	"map_value",
	"msg_data",
	"msg_end",
	"msg_instance",
	"msg_item",
	"msg_len",
	"msg_offset",
	"msg_result",
	"msg_start",
	"msg_text",
	"name",
	"name_result",
	"next_case",
	"num_result",
	"offset",
	"parse_result",
	"parts",
	"pos",
	"property",
	"raw_byte",
	"result",
	"shift",
	"size",
	"start",
	"str_data",
	"str_len",
	"str_result",
	"tag",
	"text",
	"text_value",
	"value",
	"value_data",
	"value_msg_data",
	"wire_type",
}

// defaultBaseClassMemberSpecs holds the shared instance members and helpers
// emitted on ProtoMessage and ProtoResourceMessage by default. Their spellings
// are pinned (Fixed: true) outside the leading-underscore `_*` generated field
// storage namespace so separate protoc / buf / gdproto invocations targeting
// the same output directory always emit byte-identical runtime base classes
// without relocating any generated `_<field>` Resource property or blocking
// legacy oneof `_<arm>` restoration through `_set`. The varint scratch fields
// intentionally omit @export and @export_storage annotations so ResourceSaver
// never serializes transient decode state into .tres/.res files.
var defaultBaseClassMemberSpecs = []BaseClassMemberSpec{
	{
		PreferredName: baseClassVarintValueName,
		Fixed:         true,
		Build: func(names BaseClassNames) gdast.Node {
			return gdast.VarDeclaration{
				Name:         names.Resolve(baseClassVarintValueName),
				TypeHint:     "int",
				InitialValue: gdast.Lit(0),
			}
		},
	},
	{
		PreferredName: baseClassVarintSizeName,
		Fixed:         true,
		Build: func(names BaseClassNames) gdast.Node {
			return gdast.VarDeclaration{
				Name:         names.Resolve(baseClassVarintSizeName),
				TypeHint:     "int",
				InitialValue: gdast.Lit(0),
			}
		},
	},
	{
		PreferredName: baseClassDecodeVarintName,
		Fixed:         true,
		Build:         buildBaseClassDecodeVarint,
	},
}

func buildBaseClassDecodeVarint(names BaseClassNames) gdast.Node {
	varintValue := names.Resolve(baseClassVarintValueName)
	varintSize := names.Resolve(baseClassVarintSizeName)
	decodeVarint := names.Resolve(baseClassDecodeVarintName)

	return gdast.Function{
		Name: decodeVarint,
		Parameters: []gdast.Parameter{
			{Name: "data", TypeHint: "PackedByteArray"},
			{Name: "offset", TypeHint: "int"},
			{Name: "limit", TypeHint: "int"},
		},
		ReturnType: "bool",
		Body: []gdast.Statement{
			gdast.IfStatement{
				Condition: gdast.Ge(gdast.V("offset"), gdast.V("limit")),
				Body: []gdast.Statement{
					gdast.Assign(varintValue, gdast.Lit(0)),
					gdast.Assign(varintSize, gdast.Lit(-1)),
					gdast.Ret(gdast.Lit(false)),
				},
			},
			gdast.Var(
				"first_byte",
				"int",
				gdast.Subscript{Object: gdast.V("data"), Key: gdast.V("offset")},
			),
			gdast.IfStatement{
				Condition: gdast.Lt(gdast.V("first_byte"), gdast.Hex(0x80)),
				Body: []gdast.Statement{
					gdast.Assign(varintValue, gdast.V("first_byte")),
					gdast.Assign(varintSize, gdast.Lit(1)),
					gdast.Ret(gdast.Lit(true)),
				},
			},
			gdast.Var(
				"result",
				"int",
				gdast.BinaryOp{Left: gdast.V("first_byte"), Op: "&", Right: gdast.Hex(0x7f)},
			),
			gdast.Var("cursor", "int", gdast.Add(gdast.V("offset"), gdast.Lit(1))),
			gdast.IfStatement{
				Condition: gdast.Lt(gdast.V("cursor"), gdast.V("limit")),
				Body: []gdast.Statement{
					gdast.Var(
						"second_byte",
						"int",
						gdast.Subscript{Object: gdast.V("data"), Key: gdast.V("cursor")},
					),
					gdast.IfStatement{
						Condition: gdast.Lt(gdast.V("second_byte"), gdast.Hex(0x80)),
						Body: []gdast.Statement{
							gdast.Assign(
								varintValue,
								gdast.BinaryOp{
									Left:  gdast.V("result"),
									Op:    "|",
									Right: gdast.Paren(gdast.BinaryOp{Left: gdast.V("second_byte"), Op: "<<", Right: gdast.Lit(7)}),
								},
							),
							gdast.Assign(varintSize, gdast.Lit(2)),
							gdast.Ret(gdast.Lit(true)),
						},
					},
					gdast.Assign(
						"result",
						gdast.BinaryOp{
							Left:  gdast.Paren(gdast.BinaryOp{Left: gdast.V("second_byte"), Op: "&", Right: gdast.Hex(0x7f)}),
							Op:    "<<",
							Right: gdast.Lit(7),
						},
						"|=",
					),
					gdast.Assign("cursor", gdast.Lit(1), "+="),
					gdast.Var("shift", "int", gdast.Lit(14)),
					gdast.WhileStatement{
						Condition: gdast.Lt(gdast.V("cursor"), gdast.V("limit")),
						Body: []gdast.Statement{
							gdast.Var(
								"current_byte",
								"int",
								gdast.Subscript{Object: gdast.V("data"), Key: gdast.V("cursor")},
							),
							gdast.Assign(
								"result",
								gdast.BinaryOp{
									Left:  gdast.Paren(gdast.BinaryOp{Left: gdast.V("current_byte"), Op: "&", Right: gdast.Hex(0x7f)}),
									Op:    "<<",
									Right: gdast.V("shift"),
								},
								"|=",
							),
							gdast.Assign("cursor", gdast.Lit(1), "+="),
							gdast.IfStatement{
								Condition: gdast.Lt(gdast.V("current_byte"), gdast.Hex(0x80)),
								Body: []gdast.Statement{
									gdast.Assign(varintValue, gdast.V("result")),
									gdast.Assign(varintSize, gdast.Sub(gdast.V("cursor"), gdast.V("offset"))),
									gdast.Ret(gdast.Lit(true)),
								},
							},
							gdast.Assign("shift", gdast.Lit(7), "+="),
							gdast.IfStatement{
								Condition: gdast.Gt(gdast.V("shift"), gdast.Lit(63)),
								Body:      []gdast.Statement{gdast.BreakStatement{}},
							},
						},
					},
				},
			},
			gdast.EmptyLine{},
			gdast.Assign(varintValue, gdast.Lit(0)),
			gdast.Assign(varintSize, gdast.Lit(-1)),
			gdast.Ret(gdast.Lit(false)),
		},
	}
}

// HasMessages reports whether at least one proto file declares a message.
// Runtime base classes are emitted if and only if at least one message is
// generated.
func HasMessages(files ...*ast.ProtoFile) bool {
	for _, file := range files {
		if file != nil && len(file.Messages) > 0 {
			return true
		}
	}
	return false
}

func hasMessagesInEntries(entries []FileEntry) bool {
	for _, entry := range entries {
		if HasMessages(entry.File) {
			return true
		}
	}
	return false
}

// BaseClassNames maps each preferred base-class member or method identifier to
// the identifier allocated for ProtoMessage and ProtoResourceMessage.
type BaseClassNames struct {
	allocated     map[string]string
	allocatedSet  map[string]struct{}
	allocatedList []string
}

// Resolve returns the allocated identifier for preferred, or preferred
// unchanged when no mangling was needed.
func (names BaseClassNames) Resolve(preferred string) string {
	if allocated, ok := names.allocated[preferred]; ok {
		return allocated
	}
	return preferred
}

// Contains reports whether identifier is claimed by an allocated base-class
// member or method.
func (names BaseClassNames) Contains(identifier string) bool {
	_, ok := names.allocatedSet[identifier]
	return ok
}

// allocatedIdentifiers returns all allocated base-class identifiers in sorted
// order so per-message member and local allocators can avoid colliding with or
// shadowing them.
func (names BaseClassNames) allocatedIdentifiers() []string {
	return names.allocatedList
}

// BaseClassMemberSpec describes one member variable or method to emit on both
// ProtoMessage and ProtoResourceMessage. When Fixed is true, PreferredName is
// emitted verbatim across every generation request so multi-pass builds sharing
// an output directory never overwrite runtime base classes with incompatible
// identifiers. When Fixed is false, Build receives the schema-resolved
// BaseClassNames table so method bodies can reference mangled sibling members.
type BaseClassMemberSpec struct {
	PreferredName string
	Fixed         bool
	Build         func(names BaseClassNames) gdast.Node
}

// AllocateBaseClassNames resolves the default base-class member and method
// identifiers.
func AllocateBaseClassNames(entries []FileEntry) (BaseClassNames, error) {
	return AllocateBaseClassNamesWithSpecs(entries, defaultBaseClassMemberSpecs)
}

// AllocateBaseClassNamesWithSpecs deterministically allocates each spec's
// identifier. Fixed specs claim their PreferredName verbatim across all
// requests; non-fixed specs resolve against the union of generated message
// declarations across entries, reserving every preferred base-class name before
// choosing any suffix.
func AllocateBaseClassNamesWithSpecs(entries []FileEntry, specs []BaseClassMemberSpec) (BaseClassNames, error) {
	reserved := make(map[string]struct{}, len(specs))
	hasDynamicSpec := false
	for _, spec := range specs {
		if spec.PreferredName == "" {
			return BaseClassNames{}, fmt.Errorf("base class member spec has an empty preferred name")
		}
		if _, duplicate := reserved[spec.PreferredName]; duplicate {
			return BaseClassNames{}, fmt.Errorf("duplicate base class member spec %q", spec.PreferredName)
		}
		reserved[spec.PreferredName] = struct{}{}
		if !spec.Fixed {
			hasDynamicSpec = true
		}
	}
	if len(specs) == 0 {
		return BaseClassNames{}, nil
	}

	allocatedSet := make(map[string]struct{}, len(specs))
	resolved := make(map[string]string, len(specs))
	for _, spec := range specs {
		if !spec.Fixed {
			continue
		}
		allocatedSet[spec.PreferredName] = struct{}{}
		resolved[spec.PreferredName] = spec.PreferredName
	}

	if hasDynamicSpec {
		used := collectSchemaDeclarationNamespace(entries)
		for _, spec := range specs {
			if spec.Fixed {
				continue
			}
			preferred := spec.PreferredName
			candidate := preferred
			if used[candidate] {
				for suffix := 2; ; suffix++ {
					candidate = preferred + "_" + strconv.Itoa(suffix)
					_, reservedCollision := reserved[candidate]
					_, allocatedCollision := allocatedSet[candidate]
					if !used[candidate] && !reservedCollision && !allocatedCollision {
						break
					}
				}
			}
			allocatedSet[candidate] = struct{}{}
			resolved[preferred] = candidate
		}
	}

	allocatedList := make([]string, 0, len(resolved))
	for _, identifier := range resolved {
		allocatedList = append(allocatedList, identifier)
	}
	sort.Strings(allocatedList)

	return BaseClassNames{
		allocated:     resolved,
		allocatedSet:  allocatedSet,
		allocatedList: allocatedList,
	}, nil
}

// GenerateRuntimeBaseClasses builds the shared ProtoMessage and
// ProtoResourceMessage runtime base class files for entries using the default
// base-class member specifications.
func GenerateRuntimeBaseClasses(entries []FileEntry) ([]GeneratedFile, error) {
	return GenerateRuntimeBaseClassesWithSpecs(entries, defaultBaseClassMemberSpecs)
}

// GenerateRuntimeBaseClassesWithSpecs builds the shared ProtoMessage and
// ProtoResourceMessage runtime base class files for entries using specs.
func GenerateRuntimeBaseClassesWithSpecs(
	entries []FileEntry,
	specs []BaseClassMemberSpec,
) ([]GeneratedFile, error) {
	names, err := AllocateBaseClassNamesWithSpecs(entries, specs)
	if err != nil {
		return nil, err
	}
	return []GeneratedFile{
		buildRuntimeBaseClassFile(
			ProtoMessageFilename,
			ProtoMessageClassName,
			"RefCounted",
			"Shared base class for generated RefCounted protobuf messages",
			specs,
			names,
		),
		buildRuntimeBaseClassFile(
			ProtoResourceMessageFilename,
			ProtoResourceMessageClassName,
			"Resource",
			"Shared base class for generated Resource protobuf messages",
			specs,
			names,
		),
	}, nil
}

func buildRuntimeBaseClassFile(
	filename string,
	className string,
	extendsClass string,
	description string,
	specs []BaseClassMemberSpec,
	names BaseClassNames,
) GeneratedFile {
	statements := make([]gdast.Node, 0, len(specs))
	for _, spec := range specs {
		if spec.Build == nil {
			continue
		}
		if statement := spec.Build(names); statement != nil {
			statements = append(statements, statement)
		}
	}
	class := &gdast.ClassDefinition{
		ClassNameDirective: className,
		Extends:            extendsClass,
		HeaderComment:      "Generated by gdproto\n" + description + "\nDO NOT EDIT",
		Statements:         statements,
	}
	return GeneratedFile{
		Filename:  filename,
		ClassName: className,
		Class:     class,
	}
}

// collectSchemaDeclarationNamespace computes the complete union of class-level
// identifiers and reserved members across all messages (including nested
// messages at any depth) declared in entries.
func collectSchemaDeclarationNamespace(entries []FileEntry) map[string]bool {
	used := map[string]bool{}
	for _, member := range reservedMessageMembers {
		used[member] = true
	}
	for _, property := range reservedBaseProperties {
		used[property] = true
	}
	for nativeMethod := range resourceNativeMethods {
		used[nativeMethod] = true
	}
	for _, localName := range reservedGeneratedMethodLocals {
		used[localName] = true
	}

	validEntries := make([]FileEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.File != nil {
			validEntries = append(validEntries, entry)
		}
	}
	if len(validEntries) == 0 {
		return used
	}

	// Ignore resolver errors here: GenerateWithOptions surfaces schema errors on
	// its normal path, while partial synthetic ASTs in unit tests may omit unused
	// transitive imports.
	resolver, _ := newNameResolver(validEntries, false)

	for index, entry := range validEntries {
		orderedEntries := make([]FileEntry, 0, len(validEntries))
		orderedEntries = append(orderedEntries, entry)
		for otherIndex, otherEntry := range validEntries {
			if otherIndex == index {
				continue
			}
			orderedEntries = append(orderedEntries, otherEntry)
		}

		prefix, prefixErr := ResolvePrefix(entry.File, entry.Filename)
		if prefixErr != nil {
			prefix = "Inspection"
		}

		inspector := newGenerator(
			entry.File,
			entry.Filename,
			prefix,
			Options{EmitTextFormat: true},
			BaseClassNames{},
			resolver,
			orderedEntries,
		)
		if inspector.resolver != nil {
			inspector.resolveFieldTypes()
		}

		for _, message := range entry.File.Messages {
			collectMessageDeclarationNamespace(inspector, message, "", used)
		}
	}

	return used
}

func collectMessageDeclarationNamespace(
	inspector *generator,
	message *ast.Message,
	classChain string,
	used map[string]bool,
) {
	if message == nil {
		return
	}

	resource := inspector.isResourceMessage(message)
	accessors := inspector.allocateAccessorNames(message, resource)

	if inspector.firstErr == nil && inspector.resolver != nil {
		className := inspector.prefix + classChain + message.Name
		class := inspector.generateMessageClass(message, className)
		collectParsedGDScriptDeclarations(class.ToGDScript(0), used)
	} else {
		inspector.allocateMessageNames(message, resource, accessors)
	}

	for identifier := range inspector.messageDeclarationNamespace(message, resource, accessors) {
		used[identifier] = true
	}
	used[inspector.toBytesIntoName(message)] = true
	used[inspector.fromBytesRangeName(message)] = true

	// Reserve `_<field>` for oneof arms as well: Resource messages rely on
	// legacy `.tres`/`.res` per-arm `_<arm>` property names remaining
	// undeclared across the entire class hierarchy so Godot routes them to
	// `_set`, and base-class state must never collide with any proto field name.
	for _, oneof := range message.Oneofs {
		for _, field := range oneof.Fields {
			used["_"+field.Name] = true
		}
	}

	// Reserve fallback accessor and enum-helper spellings for any non-scalar
	// field whose target declaration was omitted in a synthetic test AST.
	for _, field := range message.Fields {
		if _, isScalar := scalarTypeMap[field.FieldType]; isScalar {
			continue
		}
		if _, resolved := inspector.fieldResolution(field); !resolved {
			reserveUnresolvedFieldNames(field, used)
		}
	}
	for _, oneof := range message.Oneofs {
		for _, field := range oneof.Fields {
			if _, isScalar := scalarTypeMap[field.FieldType]; isScalar {
				continue
			}
			if _, resolved := inspector.fieldResolution(field); !resolved {
				reserveUnresolvedFieldNames(field, used)
			}
		}
	}

	childClassChain := classChain + message.Name
	for _, nested := range message.NestedMessages {
		collectMessageDeclarationNamespace(inspector, nested, childClassChain, used)
	}
}

// collectParsedGDScriptDeclarations walks the parsed GDScript syntax tree of a
// rendered message class and records every class-level and method-local
// declaration (variables, constants, functions, parameters, loop iterators,
// enums, match bindings, signals, and inner classes) so no base-class member
// can collide with or be shadowed by any generated identifier.
func collectParsedGDScriptDeclarations(source string, used map[string]bool) {
	parsed, err := gdparser.ParseString(source)
	if err != nil || parsed == nil {
		return
	}
	gdparserast.Inspect(parsed, func(node gdparserast.Node) bool {
		switch declaration := node.(type) {
		case *gdparserast.VariableDeclaration:
			if declaration.Name != "" {
				used[declaration.Name] = true
			}
			if declaration.GetterName != "" {
				used[declaration.GetterName] = true
			}
			if declaration.SetterName != "" {
				used[declaration.SetterName] = true
			}
			if declaration.Setter != nil && declaration.Setter.Parameter != "" {
				used[declaration.Setter.Parameter] = true
			}
		case *gdparserast.FunctionDeclaration:
			if declaration.Name != "" {
				used[declaration.Name] = true
			}
			for index := range declaration.Parameters {
				if name := declaration.Parameters[index].Name; name != "" {
					used[name] = true
				}
			}
		case *gdparserast.LambdaExpression:
			if declaration.Name != "" {
				used[declaration.Name] = true
			}
			for index := range declaration.Parameters {
				if name := declaration.Parameters[index].Name; name != "" {
					used[name] = true
				}
			}
		case *gdparserast.ForStatement:
			if declaration.Variable != "" {
				used[declaration.Variable] = true
			}
		case *gdparserast.EnumDeclaration:
			if declaration.Name != "" {
				used[declaration.Name] = true
			} else {
				for index := range declaration.Members {
					if name := declaration.Members[index].Name; name != "" {
						used[name] = true
					}
				}
			}
		case *gdparserast.BindingPattern:
			if declaration.Name != "" {
				used[declaration.Name] = true
			}
		case *gdparserast.SignalDeclaration:
			if declaration.Name != "" {
				used[declaration.Name] = true
			}
			for index := range declaration.Parameters {
				if name := declaration.Parameters[index].Name; name != "" {
					used[name] = true
				}
			}
		case *gdparserast.ClassDeclaration:
			if declaration.Name != "" {
				used[declaration.Name] = true
			}
		}
		return true
	})
}

func reserveUnresolvedFieldNames(field *ast.Field, used map[string]bool) {
	used["set_"+field.Name] = true
	used["new_"+field.Name] = true
	used["add_"+field.Name] = true
	used["get_"+field.Name] = true
	used["has_"+field.Name] = true
	used["clear_"+field.Name] = true
	used["_get_enum_name_"+field.Name] = true
	used["_parse_enum_value_"+field.Name] = true
}
