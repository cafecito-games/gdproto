package generator

import (
	"fmt"
	"sort"
	"strconv"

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
)

// reservedRuntimeClassNames lists global GDScript class_name identifiers owned
// by gdproto's generated runtime files in deterministic order. Generated
// message and enum wrapper classes must not claim these names.
var reservedRuntimeClassNames = []string{
	ProtoCoreUtilsClassName,
	ProtoMessageClassName,
	ProtoResourceMessageClassName,
}

// reservedGeneratedMethodLocals lists fixed parameter and local variable names
// emitted inside generated message methods. Reserving them prevents base-class
// member variables from triggering GDScript's SHADOWED_VARIABLE_BASE_CLASS
// warning under strict warning configurations.
var reservedGeneratedMethodLocals = []string{
	"_data",
	"_indent_level",
	"_text",
	"all_staged",
	"arm_case",
	"arm_value",
	"data",
	"depth",
	"entry",
	"entry_data",
	"entry_field_number",
	"entry_key",
	"entry_offset",
	"entry_tag",
	"entry_tag_result",
	"entry_wire_type",
	"enum_result",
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
	"len_result",
	"length",
	"length_result",
	"map_key",
	"map_value",
	"msg_data",
	"msg_instance",
	"msg_item",
	"msg_result",
	"msg_start",
	"msg_text",
	"name_result",
	"next_case",
	"num_result",
	"offset",
	"packed_end",
	"parse_result",
	"parts",
	"pos",
	"property",
	"result",
	"skip_len",
	"str_data",
	"str_len",
	"str_result",
	"tag",
	"tag_result",
	"text",
	"text_value",
	"value",
	"value_data",
	"wire_type",
}

// defaultBaseClassMemberSpecs holds the shared instance members and helpers
// emitted on ProtoMessage and ProtoResourceMessage by default.
var defaultBaseClassMemberSpecs []BaseClassMemberSpec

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

// BaseClassNames maps each preferred base-class member or method identifier to
// the collision-free identifier allocated against the complete generated
// message declaration namespace.
type BaseClassNames struct {
	allocated map[string]string
}

// Resolve returns the allocated identifier for preferred, or preferred
// unchanged when no mangling was needed.
func (names BaseClassNames) Resolve(preferred string) string {
	if allocated, ok := names.allocated[preferred]; ok {
		return allocated
	}
	return preferred
}

// allocatedIdentifiers returns all allocated base-class identifiers in sorted
// order so per-message local allocators can avoid shadowing them.
func (names BaseClassNames) allocatedIdentifiers() []string {
	if len(names.allocated) == 0 {
		return nil
	}
	out := make([]string, 0, len(names.allocated))
	for _, identifier := range names.allocated {
		out = append(out, identifier)
	}
	sort.Strings(out)
	return out
}

// BaseClassMemberSpec describes one member variable or method to emit on both
// ProtoMessage and ProtoResourceMessage. Build receives the resolved
// BaseClassNames table so method bodies can reference sibling base-class
// members by their allocated names when mangled.
type BaseClassMemberSpec struct {
	PreferredName string
	Build         func(names BaseClassNames) gdast.Node
}

// AllocateBaseClassNames resolves the default base-class member and method
// identifiers against the complete declaration namespace of entries.
func AllocateBaseClassNames(entries []FileEntry) (BaseClassNames, error) {
	return AllocateBaseClassNamesWithSpecs(entries, defaultBaseClassMemberSpecs)
}

// AllocateBaseClassNamesWithSpecs deterministically allocates each spec's
// identifier against the union of generated message declarations across
// entries. Every preferred base-class name is reserved before any suffix is
// chosen, matching allocateAccessorNames in resources.go so a mangled member
// cannot steal another spec's preferred name.
func AllocateBaseClassNamesWithSpecs(entries []FileEntry, specs []BaseClassMemberSpec) (BaseClassNames, error) {
	reserved := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		if spec.PreferredName == "" {
			return BaseClassNames{}, fmt.Errorf("base class member spec has an empty preferred name")
		}
		if _, duplicate := reserved[spec.PreferredName]; duplicate {
			return BaseClassNames{}, fmt.Errorf("duplicate base class member spec %q", spec.PreferredName)
		}
		reserved[spec.PreferredName] = struct{}{}
	}
	if len(specs) == 0 {
		return BaseClassNames{}, nil
	}

	used := collectSchemaDeclarationNamespace(entries)

	allocatedSet := make(map[string]struct{}, len(specs))
	resolved := make(map[string]string, len(specs))
	for _, spec := range specs {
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

	return BaseClassNames{allocated: resolved}, nil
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
	resolver, _ := NewNameResolver(validEntries)

	for index, entry := range validEntries {
		orderedEntries := make([]FileEntry, 0, len(validEntries))
		orderedEntries = append(orderedEntries, entry)
		for otherIndex, otherEntry := range validEntries {
			if otherIndex == index {
				continue
			}
			orderedEntries = append(orderedEntries, otherEntry)
		}

		inspector := newGenerator(
			entry.File,
			entry.Filename,
			"",
			Options{EmitTextFormat: true},
			BaseClassNames{},
			resolver,
			orderedEntries,
		)
		if inspector.resolver != nil {
			inspector.resolveFieldTypes()
		}

		for _, message := range entry.File.Messages {
			collectMessageDeclarationNamespace(inspector, message, used)
		}
	}

	return used
}

func collectMessageDeclarationNamespace(inspector *generator, message *ast.Message, used map[string]bool) {
	if message == nil {
		return
	}

	resource := inspector.isResourceMessage(message)
	accessors := inspector.allocateAccessorNames(message, resource)
	inspector.allocateMessageNames(message, resource, accessors)

	for identifier := range inspector.messageDeclarationNamespace(message, resource, accessors) {
		used[identifier] = true
	}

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

	for _, nested := range message.NestedMessages {
		collectMessageDeclarationNamespace(inspector, nested, used)
	}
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
