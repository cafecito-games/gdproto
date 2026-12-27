package generator

import (
	"fmt"
	"strconv"

	"github.com/cafecito-games/gdproto/internal/ast"
)

const (
	resourceOptionKey           = "(gdproto.resource)"
	preferredToBytesIntoName    = "_to_bytes_into"
	preferredFromBytesRangeName = "_from_bytes_range"
)

// resourceNativeMethods contains inherited Object, RefCounted, and Resource
// method names that can collide with gdproto's field accessor convention.
// Godot dispatches the native method instead of a same-named GDScript method,
// so an opted-in Resource message must not emit these names verbatim.
var resourceNativeMethods = map[string]struct{}{
	"add_user_signal":            {},
	"get_class":                  {},
	"get_id_for_path":            {},
	"get_incoming_connections":   {},
	"get_indexed":                {},
	"get_instance_id":            {},
	"get_local_scene":            {},
	"get_meta":                   {},
	"get_meta_list":              {},
	"get_method_argument_count":  {},
	"get_method_list":            {},
	"get_name":                   {},
	"get_path":                   {},
	"get_property_list":          {},
	"get_reference_count":        {},
	"get_rid":                    {},
	"get_scene_unique_id":        {},
	"get_script":                 {},
	"get_signal_connection_list": {},
	"get_signal_list":            {},
	"get_translation_domain":     {},
	"has_connections":            {},
	"has_meta":                   {},
	"has_method":                 {},
	"has_signal":                 {},
	"has_user_signal":            {},
	"set_block_signals":          {},
	"set_deferred":               {},
	"set_id_for_path":            {},
	"set_indexed":                {},
	"set_local_to_scene":         {},
	"set_message_translation":    {},
	"set_meta":                   {},
	"set_name":                   {},
	"set_path":                   {},
	"set_path_cache":             {},
	"set_scene_unique_id":        {},
	"set_script":                 {},
	"set_translation_domain":     {},
}

func (g *generator) isResourceMessage(m *ast.Message) bool {
	raw, ok := m.Options[resourceOptionKey]
	if !ok {
		return false
	}
	resource, ok := raw.(bool)
	if !ok {
		g.recordError(fmt.Errorf(
			"message %q: option %s must be a bool, got %T",
			m.Name, resourceOptionKey, raw,
		))
		return false
	}
	return resource
}

// accessorNames records only methods whose preferred name must be changed.
// Names absent from the map retain their existing spelling.
type accessorNames map[string]string

func (names accessorNames) get(preferred string) string {
	if allocated, ok := names[preferred]; ok {
		return allocated
	}
	return preferred
}

// allocateAccessorNames deterministically moves methods that collide with the
// native Resource API. Every preferred generated name is reserved before a
// suffix is chosen, so a mangled accessor cannot steal another field's normal
// method name.
func (g *generator) allocateAccessorNames(m *ast.Message, resource bool) accessorNames {
	if !resource {
		return nil
	}

	preferred := g.preferredAccessorNames(m)
	reserved := make(map[string]struct{}, len(preferred))
	for _, name := range preferred {
		reserved[name] = struct{}{}
	}

	allocated := map[string]struct{}{}
	result := accessorNames{}
	for _, name := range preferred {
		if _, seen := result[name]; seen {
			continue
		}
		if _, native := resourceNativeMethods[name]; !native {
			allocated[name] = struct{}{}
			continue
		}

		candidate := name + "_pb"
		for suffix := 2; ; suffix++ {
			_, preferredCollision := reserved[candidate]
			_, allocatedCollision := allocated[candidate]
			_, nativeCollision := resourceNativeMethods[candidate]
			if !preferredCollision && !allocatedCollision && !nativeCollision {
				break
			}
			candidate = name + "_pb" + strconv.Itoa(suffix)
		}
		result[name] = candidate
		allocated[candidate] = struct{}{}
	}
	return result
}

func (g *generator) preferredAccessorNames(m *ast.Message) []string {
	var names []string
	for _, field := range m.Fields {
		switch {
		case field.Repeated:
			names = append(names, "add_"+field.Name, "get_"+field.Name)
		case g.isMessageLikeType(field):
			names = append(names, "new_"+field.Name, "get_"+field.Name)
		default:
			names = append(names, "set_"+field.Name, "get_"+field.Name)
			if tracksScalarPresence(field) {
				names = append(names, "has_"+field.Name, "clear_"+field.Name)
			}
		}
	}
	for _, oneof := range m.Oneofs {
		for _, field := range oneof.Fields {
			names = append(names, "set_"+field.Name, "get_"+field.Name, "has_"+field.Name)
		}
		names = append(names, "get_"+oneof.Name+"_case")
	}
	for _, field := range m.Maps {
		names = append(names, "add_"+field.Name, "get_"+field.Name)
	}
	return names
}

func storageAnnotations(resource bool) []string {
	if !resource {
		return nil
	}
	return []string{"export_storage"}
}

func (g *generator) fieldStorageVar(field *ast.Field) string {
	if allocated, ok := g.fieldStorageNames[field]; ok && allocated != "" {
		return allocated
	}
	return "_" + field.Name
}

func (g *generator) mapStorageVar(mapField *ast.MapField) string {
	if allocated, ok := g.mapStorageNames[mapField]; ok && allocated != "" {
		return allocated
	}
	return "_" + mapField.Name
}

func requiresRelocatedSetBackingVar(message *ast.Message, resource bool, fieldName string) bool {
	return resource && len(message.Oneofs) > 0 && fieldName == "set"
}

// reservedMessageMembers lists generated serialization methods and Godot
// Object/Resource virtual methods that private oneof helpers must never reuse.
var reservedMessageMembers = []string{
	"to_bytes",
	"from_bytes",
	"to_text",
	"from_text",
	"_to_string",
	"_init",
	"_notification",
	"_get",
	"_set",
	"_get_property_list",
	"_property_can_revert",
	"_property_get_revert",
	"_validate_property",
	"_setup_local_to_scene",
}

// reservedBaseProperties lists inherited Object and Resource property names so
// generated locals do not trigger GDScript's base-class variable-shadowing
// warning under strict warning configurations.
var reservedBaseProperties = []string{
	"resource_local_to_scene",
	"resource_name",
	"resource_path",
	"resource_scene_unique_id",
	"script",
}

// fixedMessageDeclarationNamespace collects every fixed class-level identifier
// declared or inherited on a generated message class prior to allocating
// collision-safe synthesized private members (optional presence flags, oneof
// tracking/storage/transition helpers, and range-decode entry points).
func (g *generator) fixedMessageDeclarationNamespace(
	message *ast.Message,
	resource bool,
	accessors accessorNames,
) map[string]bool {
	return g.fixedMessageDeclarationNamespaceWithOptions(
		message,
		resource,
		accessors,
		g.options.EmitTextFormat,
	)
}

func (g *generator) fixedMessageDeclarationNamespaceWithOptions(
	message *ast.Message,
	resource bool,
	accessors accessorNames,
	includeEnumTextHelpers bool,
) map[string]bool {
	used := map[string]bool{}
	for _, member := range reservedMessageMembers {
		used[member] = true
	}
	for _, property := range reservedBaseProperties {
		used[property] = true
	}
	for _, baseMember := range g.baseClassNames.allocatedIdentifiers() {
		used[baseMember] = true
	}
	if resource {
		for nativeMethod := range resourceNativeMethods {
			used[nativeMethod] = true
		}
	}
	for _, nestedEnum := range message.NestedEnums {
		used[nestedEnum.Name] = true
	}
	for _, field := range message.Fields {
		if !requiresRelocatedSetBackingVar(message, resource, field.Name) {
			used["_"+field.Name] = true
		}
	}
	for _, mapField := range message.Maps {
		if !requiresRelocatedSetBackingVar(message, resource, mapField.Name) {
			used["_"+mapField.Name] = true
		}
	}
	for _, oneof := range message.Oneofs {
		if oneof.Name != "" {
			used[oneofEnumName(oneof.Name)] = true
		}
	}
	for _, preferred := range g.preferredAccessorNames(message) {
		used[accessors.get(preferred)] = true
	}
	if includeEnumTextHelpers {
		for _, field := range g.collectEnumFields(message) {
			used["_get_enum_name_"+field.Name] = true
			used["_parse_enum_value_"+field.Name] = true
		}
	}
	return used
}

// messageDeclarationNamespace collects every class-level identifier declared or
// inherited on a generated message class, including regular and map backing
// fields, optional presence flags, oneof enums/trackers/storage slots/helpers,
// range-decoding entry points, nested enums, public accessors, enum text
// helpers, and reserved Object/Resource members.
func (g *generator) messageDeclarationNamespace(
	message *ast.Message,
	resource bool,
	accessors accessorNames,
) map[string]bool {
	used := g.fixedMessageDeclarationNamespace(message, resource, accessors)
	for _, field := range message.Fields {
		used[g.fieldStorageVar(field)] = true
		if tracksScalarPresence(field) {
			if presenceName := g.presenceVar(field); presenceName != "" {
				used[presenceName] = true
			}
		}
	}
	for _, mapField := range message.Maps {
		used[g.mapStorageVar(mapField)] = true
	}
	for _, oneof := range message.Oneofs {
		if oneof.Name == "" {
			continue
		}
		used[g.oneofTrackingVar(oneof)] = true
		used[g.oneofStorageVar(oneof)] = true
		used[g.oneofHelperName(oneof)] = true
		if resource {
			used[g.oneofSetterName(oneof)] = true
			used[g.oneofLegacyStoreName(oneof)] = true
			used[g.oneofLegacyClearName(oneof)] = true
		}
	}
	if resource && len(message.Oneofs) > 0 {
		used[g.legacyOneofVar(message)] = true
	}
	used[g.toBytesIntoName(message)] = true
	used[g.fromBytesRangeName(message)] = true
	return used
}

type synthesizedMessageNames struct {
	fieldStorageNames     map[*ast.Field]string
	mapStorageNames       map[*ast.MapField]string
	presenceNames         map[*ast.Field]string
	oneofTrackingNames    map[*ast.Oneof]string
	oneofStorageNames     map[*ast.Oneof]string
	oneofHelperNames      map[*ast.Oneof]string
	legacyOneofName       string
	oneofSetterNames      map[*ast.Oneof]string
	oneofLegacyStoreNames map[*ast.Oneof]string
	oneofLegacyClearNames map[*ast.Oneof]string
	toBytesIntoName       string
	fromBytesRangeName    string
	declarationNamespace  map[string]bool
}

func (g *generator) computeSynthesizedMessageNames(
	message *ast.Message,
	resource bool,
	accessors accessorNames,
) synthesizedMessageNames {
	used := g.fixedMessageDeclarationNamespaceWithOptions(message, resource, accessors, true)

	// On Resource messages, legacy `.tres`/`.res` files written before single-slot
	// storage persisted per-arm properties named `_<arm>`. Keep those property
	// names unallocated on the class so Godot routes them to `_set` during load.
	if resource {
		for _, oneof := range message.Oneofs {
			for _, field := range oneof.Fields {
				used["_"+field.Name] = true
			}
		}
	}

	preferredSynthesized := map[string]bool{
		preferredToBytesIntoName:    true,
		preferredFromBytesRangeName: true,
	}
	for _, field := range message.Fields {
		if tracksScalarPresence(field) {
			preferredSynthesized["_has_"+field.Name] = true
		}
	}
	if resource && len(message.Oneofs) > 0 {
		preferredSynthesized[legacyOneofStoragePreferredName] = true
	}
	for _, oneof := range message.Oneofs {
		if oneof.Name == "" {
			continue
		}
		preferredSynthesized[oneofTrackingPreferredName(oneof.Name)] = true
		preferredSynthesized[oneofStoragePreferredName(oneof.Name)] = true
		preferredSynthesized[oneofTransitionHelperPreferredName(oneof.Name)] = true
		if resource {
			preferredSynthesized[oneofSetterPreferredName(oneof.Name)] = true
			preferredSynthesized[oneofLegacyStorePreferredName(oneof.Name)] = true
			preferredSynthesized[oneofLegacyClearPreferredName(oneof.Name)] = true
		}
	}

	claimSynthesizedName := func(preferred string) string {
		candidate := preferred
		if used[candidate] {
			for suffix := 2; ; suffix++ {
				candidate = preferred + "_" + strconv.Itoa(suffix)
				if !used[candidate] && !preferredSynthesized[candidate] {
					break
				}
			}
		}
		used[candidate] = true
		return candidate
	}

	var result synthesizedMessageNames

	for _, field := range message.Fields {
		if requiresRelocatedSetBackingVar(message, resource, field.Name) {
			if result.fieldStorageNames == nil {
				result.fieldStorageNames = make(map[*ast.Field]string)
			}
			result.fieldStorageNames[field] = claimSynthesizedName("_set")
		}
	}
	for _, mapField := range message.Maps {
		if requiresRelocatedSetBackingVar(message, resource, mapField.Name) {
			if result.mapStorageNames == nil {
				result.mapStorageNames = make(map[*ast.MapField]string)
			}
			result.mapStorageNames[mapField] = claimSynthesizedName("_set")
		}
	}
	for _, field := range message.Fields {
		if !tracksScalarPresence(field) {
			continue
		}
		if result.presenceNames == nil {
			result.presenceNames = make(map[*ast.Field]string)
		}
		result.presenceNames[field] = claimSynthesizedName("_has_" + field.Name)
	}
	if len(message.Oneofs) > 0 {
		result.oneofTrackingNames = make(map[*ast.Oneof]string, len(message.Oneofs))
		result.oneofStorageNames = make(map[*ast.Oneof]string, len(message.Oneofs))
		result.oneofHelperNames = make(map[*ast.Oneof]string, len(message.Oneofs))
	}
	for _, oneof := range message.Oneofs {
		if oneof.Name == "" {
			continue
		}
		result.oneofTrackingNames[oneof] = claimSynthesizedName(oneofTrackingPreferredName(oneof.Name))
	}
	for _, oneof := range message.Oneofs {
		if oneof.Name == "" {
			continue
		}
		result.oneofStorageNames[oneof] = claimSynthesizedName(oneofStoragePreferredName(oneof.Name))
	}
	for _, oneof := range message.Oneofs {
		if oneof.Name == "" {
			continue
		}
		result.oneofHelperNames[oneof] = claimSynthesizedName(oneofTransitionHelperPreferredName(oneof.Name))
	}
	if resource && len(message.Oneofs) > 0 {
		result.legacyOneofName = claimSynthesizedName(legacyOneofStoragePreferredName)
		result.oneofSetterNames = make(map[*ast.Oneof]string, len(message.Oneofs))
		result.oneofLegacyStoreNames = make(map[*ast.Oneof]string, len(message.Oneofs))
		result.oneofLegacyClearNames = make(map[*ast.Oneof]string, len(message.Oneofs))
		for _, oneof := range message.Oneofs {
			if oneof.Name == "" {
				continue
			}
			result.oneofSetterNames[oneof] = claimSynthesizedName(oneofSetterPreferredName(oneof.Name))
			result.oneofLegacyStoreNames[oneof] = claimSynthesizedName(oneofLegacyStorePreferredName(oneof.Name))
			result.oneofLegacyClearNames[oneof] = claimSynthesizedName(oneofLegacyClearPreferredName(oneof.Name))
		}
	}

	declarationNamespace := make(map[string]bool, len(used)+8)
	for identifier, active := range used {
		if active {
			declarationNamespace[identifier] = true
		}
	}
	if !g.options.EmitTextFormat {
		for _, field := range g.collectEnumFields(message) {
			delete(declarationNamespace, "_get_enum_name_"+field.Name)
			delete(declarationNamespace, "_parse_enum_value_"+field.Name)
		}
	}
	if resource {
		// Unreserve non-declared legacy `_<arm>` names in declarationNamespace when
		// `!g.options.EmitTextFormat` or for method local allocation parity with
		// messageDeclarationNamespace, which only includes actual class declarations.
		for _, oneof := range message.Oneofs {
			for _, field := range oneof.Fields {
				if "_"+field.Name != result.oneofTrackingNames[oneof] &&
					"_"+field.Name != result.oneofStorageNames[oneof] {
					delete(declarationNamespace, "_"+field.Name)
				}
			}
		}
		for _, field := range message.Fields {
			declarationNamespace[result.fieldStorageNames[field]] = true
			if result.fieldStorageNames[field] == "" {
				declarationNamespace["_"+field.Name] = true
			}
		}
		for _, mapField := range message.Maps {
			declarationNamespace[result.mapStorageNames[mapField]] = true
			if result.mapStorageNames[mapField] == "" {
				declarationNamespace["_"+mapField.Name] = true
			}
		}
		delete(declarationNamespace, "")
	}

	for nativeMethod := range resourceNativeMethods {
		used[nativeMethod] = true
	}
	for _, oneof := range message.Oneofs {
		for _, field := range oneof.Fields {
			used["_"+field.Name] = true
			if _, isScalar := scalarTypeMap[field.FieldType]; !isScalar {
				if _, resolved := g.fieldResolution(field); !resolved {
					reserveUnresolvedFieldNames(field, used)
				}
			}
		}
	}
	for _, field := range message.Fields {
		if _, isScalar := scalarTypeMap[field.FieldType]; !isScalar {
			if _, resolved := g.fieldResolution(field); !resolved {
				reserveUnresolvedFieldNames(field, used)
			}
		}
	}
	result.toBytesIntoName = claimSynthesizedName(preferredToBytesIntoName)
	result.fromBytesRangeName = claimSynthesizedName(preferredFromBytesRangeName)
	declarationNamespace[result.toBytesIntoName] = true
	declarationNamespace[result.fromBytesRangeName] = true
	result.declarationNamespace = declarationNamespace
	return result
}

// allocateMessageNames assigns deterministic, collision-safe private names for
// optional presence flags, each oneof group's discriminator, Variant storage
// slot, transition helper, Resource legacy per-arm restore helpers, and the
// range-decoding entry point against the message's complete declaration
// namespace.
func (g *generator) allocateMessageNames(
	message *ast.Message,
	resource bool,
	accessors accessorNames,
) map[string]bool {
	for _, nestedEnum := range message.NestedEnums {
		if g.baseClassNames.Contains(nestedEnum.Name) {
			g.recordError(fmt.Errorf(
				"nested enum %q in message %q conflicts with reserved runtime base-class member; rename the enum",
				nestedEnum.Name, message.Name,
			))
		}
	}
	for _, field := range message.Fields {
		if !requiresRelocatedSetBackingVar(message, resource, field.Name) && g.baseClassNames.Contains("_"+field.Name) {
			g.recordError(fmt.Errorf(
				"field %q in message %q generates backing member _%s, which conflicts with reserved runtime base-class member; rename the field",
				field.Name, message.Name, field.Name,
			))
		}
	}
	for _, mapField := range message.Maps {
		if !requiresRelocatedSetBackingVar(message, resource, mapField.Name) && g.baseClassNames.Contains("_"+mapField.Name) {
			g.recordError(fmt.Errorf(
				"map field %q in message %q generates backing member _%s, which conflicts with reserved runtime base-class member; rename the field",
				mapField.Name, message.Name, mapField.Name,
			))
		}
	}
	if resource {
		for _, oneof := range message.Oneofs {
			for _, field := range oneof.Fields {
				if g.baseClassNames.Contains("_" + field.Name) {
					g.recordError(fmt.Errorf(
						"oneof field %q in Resource message %q requires legacy property _%s, which conflicts with reserved runtime base-class member; rename the field",
						field.Name, message.Name, field.Name,
					))
				}
			}
		}
	}
	for _, oneof := range message.Oneofs {
		if oneof.Name != "" && g.baseClassNames.Contains(oneofEnumName(oneof.Name)) {
			g.recordError(fmt.Errorf(
				"oneof %q in message %q generates enum %s, which conflicts with reserved runtime base-class member; rename the oneof",
				oneof.Name, message.Name, oneofEnumName(oneof.Name),
			))
		}
	}
	for _, preferred := range g.preferredAccessorNames(message) {
		accessor := accessors.get(preferred)
		if g.baseClassNames.Contains(accessor) {
			g.recordError(fmt.Errorf(
				"accessor %s() in message %q conflicts with reserved runtime base-class member; rename the field",
				accessor, message.Name,
			))
		}
	}
	for _, field := range g.collectEnumFields(message) {
		for _, helper := range []string{"_get_enum_name_" + field.Name, "_parse_enum_value_" + field.Name} {
			if g.baseClassNames.Contains(helper) {
				g.recordError(fmt.Errorf(
					"enum helper %s() in message %q conflicts with reserved runtime base-class member; rename the field",
					helper, message.Name,
				))
			}
		}
	}
	for _, oneof := range message.Oneofs {
		if oneof.Name == "" {
			g.recordError(fmt.Errorf("message %q contains a oneof group with an empty name", message.Name))
			continue
		}
		if len(oneof.Fields) == 0 {
			g.recordError(fmt.Errorf("message %q oneof %q must contain at least one field", message.Name, oneof.Name))
		}
	}

	computed := g.computeSynthesizedMessageNames(message, resource, accessors)
	if len(computed.fieldStorageNames) > 0 {
		if g.fieldStorageNames == nil {
			g.fieldStorageNames = make(map[*ast.Field]string, len(computed.fieldStorageNames))
		}
		for field, name := range computed.fieldStorageNames {
			g.fieldStorageNames[field] = name
		}
	}
	if len(computed.mapStorageNames) > 0 {
		if g.mapStorageNames == nil {
			g.mapStorageNames = make(map[*ast.MapField]string, len(computed.mapStorageNames))
		}
		for mapField, name := range computed.mapStorageNames {
			g.mapStorageNames[mapField] = name
		}
	}
	if len(computed.presenceNames) > 0 {
		if g.presenceNames == nil {
			g.presenceNames = make(map[*ast.Field]string, len(computed.presenceNames))
		}
		for field, name := range computed.presenceNames {
			g.presenceNames[field] = name
		}
	}
	if len(computed.oneofTrackingNames) > 0 {
		if g.oneofTrackingNames == nil {
			g.oneofTrackingNames = make(map[*ast.Oneof]string, len(computed.oneofTrackingNames))
		}
		for oneof, name := range computed.oneofTrackingNames {
			g.oneofTrackingNames[oneof] = name
		}
	}
	if len(computed.oneofStorageNames) > 0 {
		if g.oneofStorageNames == nil {
			g.oneofStorageNames = make(map[*ast.Oneof]string, len(computed.oneofStorageNames))
		}
		for oneof, name := range computed.oneofStorageNames {
			g.oneofStorageNames[oneof] = name
		}
	}
	if len(computed.oneofHelperNames) > 0 {
		if g.oneofHelperNames == nil {
			g.oneofHelperNames = make(map[*ast.Oneof]string, len(computed.oneofHelperNames))
		}
		for oneof, name := range computed.oneofHelperNames {
			g.oneofHelperNames[oneof] = name
		}
	}
	if computed.legacyOneofName != "" {
		if g.legacyOneofNames == nil {
			g.legacyOneofNames = make(map[*ast.Message]string)
		}
		g.legacyOneofNames[message] = computed.legacyOneofName
	}
	if len(computed.oneofSetterNames) > 0 {
		if g.oneofSetterNames == nil {
			g.oneofSetterNames = make(map[*ast.Oneof]string, len(computed.oneofSetterNames))
		}
		for oneof, name := range computed.oneofSetterNames {
			g.oneofSetterNames[oneof] = name
		}
	}
	if len(computed.oneofLegacyStoreNames) > 0 {
		if g.oneofLegacyStoreNames == nil {
			g.oneofLegacyStoreNames = make(map[*ast.Oneof]string, len(computed.oneofLegacyStoreNames))
		}
		for oneof, name := range computed.oneofLegacyStoreNames {
			g.oneofLegacyStoreNames[oneof] = name
		}
	}
	if len(computed.oneofLegacyClearNames) > 0 {
		if g.oneofLegacyClearNames == nil {
			g.oneofLegacyClearNames = make(map[*ast.Oneof]string, len(computed.oneofLegacyClearNames))
		}
		for oneof, name := range computed.oneofLegacyClearNames {
			g.oneofLegacyClearNames[oneof] = name
		}
	}
	if g.toBytesIntoNames == nil {
		g.toBytesIntoNames = make(map[*ast.Message]string)
	}
	g.toBytesIntoNames[message] = computed.toBytesIntoName
	if g.fromBytesRangeNames == nil {
		g.fromBytesRangeNames = make(map[*ast.Message]string)
	}
	g.fromBytesRangeNames[message] = computed.fromBytesRangeName
	return computed.declarationNamespace
}

// toBytesIntoName returns the deterministic private in-place serialization entry
// point identifier for message. Because it derives solely from message's own
// declaration namespace and allocated base-class members, parent and child
// encoders always agree on the child's entry point across forward references,
// imported files, and separate generation passes.
func (g *generator) toBytesIntoName(message *ast.Message) string {
	if message == nil {
		return preferredToBytesIntoName
	}
	if allocated, ok := g.toBytesIntoNames[message]; ok && allocated != "" {
		return allocated
	}
	resource, _ := message.Options[resourceOptionKey].(bool)
	accessors := g.allocateAccessorNames(message, resource)
	computed := g.computeSynthesizedMessageNames(message, resource, accessors)
	if g.toBytesIntoNames == nil {
		g.toBytesIntoNames = make(map[*ast.Message]string)
	}
	g.toBytesIntoNames[message] = computed.toBytesIntoName
	if g.fromBytesRangeNames == nil {
		g.fromBytesRangeNames = make(map[*ast.Message]string)
	}
	g.fromBytesRangeNames[message] = computed.fromBytesRangeName
	return computed.toBytesIntoName
}

// fromBytesRangeName returns the deterministic private range-decoding entry
// point identifier for message. Because it derives solely from message's own
// declaration namespace and allocated base-class members, parent and child
// decoders always agree on the child's range entry point across forward
// references, imported files, and separate generation passes.
func (g *generator) fromBytesRangeName(message *ast.Message) string {
	if message == nil {
		return preferredFromBytesRangeName
	}
	if allocated, ok := g.fromBytesRangeNames[message]; ok && allocated != "" {
		return allocated
	}
	resource, _ := message.Options[resourceOptionKey].(bool)
	accessors := g.allocateAccessorNames(message, resource)
	computed := g.computeSynthesizedMessageNames(message, resource, accessors)
	if g.fromBytesRangeNames == nil {
		g.fromBytesRangeNames = make(map[*ast.Message]string)
	}
	g.fromBytesRangeNames[message] = computed.fromBytesRangeName
	return computed.fromBytesRangeName
}
