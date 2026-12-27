package generator

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

// oneofEnumName converts a snake_case oneof group name into the PascalCase
// enum type name with the "OneOf" suffix used by the generated tracking enum.
// For example, "contact" becomes "ContactOneOf" and "oneof_test" becomes
// "OneofTestOneOf".
func oneofEnumName(name string) string {
	parts := strings.Split(name, "_")
	var builder strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		builder.WriteString(strings.ToUpper(part[:1]))
		if len(part) > 1 {
			builder.WriteString(part[1:])
		}
	}
	builder.WriteString("OneOf")
	return builder.String()
}

// oneofEnumValue returns the SCREAMING_SNAKE_CASE enum value name for a oneof
// field. The result is unqualified; callers prepend the enum type as needed.
func oneofEnumValue(fieldName string) string {
	return strings.ToUpper(fieldName)
}

// oneofEnumQualified returns the fully qualified enum value reference, i.e.
// "<Group>OneOf.<FIELD>".
func oneofEnumQualified(oneofName, fieldName string) string {
	return oneofEnumName(oneofName) + "." + oneofEnumValue(fieldName)
}

const legacyOneofStoragePreferredName = "_legacy_oneof"

// oneofTrackingPreferredName returns the preferred private discriminator field
// name associated with a oneof group.
func oneofTrackingPreferredName(oneofName string) string {
	return "_oneof_" + oneofName
}

// oneofStoragePreferredName returns the preferred private Variant storage slot
// name associated with a oneof group.
func oneofStoragePreferredName(oneofName string) string {
	return "_" + oneofName + "_storage"
}

// oneofTransitionHelperPreferredName returns the preferred private helper name
// for transitioning a oneof group to a new active case.
func oneofTransitionHelperPreferredName(oneofName string) string {
	return "_select_" + oneofName
}

// oneofSetterPreferredName returns the preferred private property setter name
// attached to a Resource oneof discriminator for resolving staged legacy arms.
func oneofSetterPreferredName(oneofName string) string {
	return "_set_oneof_" + oneofName
}

// oneofLegacyStorePreferredName returns the preferred private helper name that
// stages or applies a restored legacy per-arm Resource property.
func oneofLegacyStorePreferredName(oneofName string) string {
	return "_store_legacy_" + oneofName
}

// oneofLegacyClearPreferredName returns the preferred private helper name that
// discards any staged legacy Resource properties for a oneof group.
func oneofLegacyClearPreferredName(oneofName string) string {
	return "_clear_legacy_" + oneofName
}

func (g *generator) oneofTrackingVar(oneof *ast.Oneof) string {
	if allocated, ok := g.oneofTrackingNames[oneof]; ok && allocated != "" {
		return allocated
	}
	return oneofTrackingPreferredName(oneof.Name)
}

func (g *generator) oneofStorageVar(oneof *ast.Oneof) string {
	if allocated, ok := g.oneofStorageNames[oneof]; ok && allocated != "" {
		return allocated
	}
	return oneofStoragePreferredName(oneof.Name)
}

func (g *generator) oneofHelperName(oneof *ast.Oneof) string {
	if allocated, ok := g.oneofHelperNames[oneof]; ok && allocated != "" {
		return allocated
	}
	return oneofTransitionHelperPreferredName(oneof.Name)
}

func (g *generator) legacyOneofVar(message *ast.Message) string {
	if allocated, ok := g.legacyOneofNames[message]; ok && allocated != "" {
		return allocated
	}
	return legacyOneofStoragePreferredName
}

func (g *generator) oneofSetterName(oneof *ast.Oneof) string {
	if allocated, ok := g.oneofSetterNames[oneof]; ok && allocated != "" {
		return allocated
	}
	return oneofSetterPreferredName(oneof.Name)
}

func (g *generator) oneofLegacyStoreName(oneof *ast.Oneof) string {
	if allocated, ok := g.oneofLegacyStoreNames[oneof]; ok && allocated != "" {
		return allocated
	}
	return oneofLegacyStorePreferredName(oneof.Name)
}

func (g *generator) oneofLegacyClearName(oneof *ast.Oneof) string {
	if allocated, ok := g.oneofLegacyClearNames[oneof]; ok && allocated != "" {
		return allocated
	}
	return oneofLegacyClearPreferredName(oneof.Name)
}

var fromBytesOneofMessageEnclosingLocals = []string{
	"data",
	"field_number",
	"length",
	"msg_data",
	"msg_result",
	"offset",
	"tag",
	"wire_type",
}

var fromTextOneofMessageEnclosingLocals = []string{
	"depth",
	"field_name",
	"msg_start",
	"msg_text",
	"name_result",
	"parse_result",
	"pos",
	"str_result",
	"text",
}

// oneofTransition carries the allocated private transition helper, shared
// group storage variable, target case constant, and collision-safe temporary
// message variable names used when activating a oneof arm.
type oneofTransition struct {
	helperName            string
	storageVar            string
	enumValue             string
	fromBytesMessageLocal string
	fromTextMessageLocal  string
}

func (g *generator) newOneofTransition(
	oneof *ast.Oneof,
	field *ast.Field,
	declarationNamespace map[string]bool,
) *oneofTransition {
	return &oneofTransition{
		helperName:            g.oneofHelperName(oneof),
		storageVar:            g.oneofStorageVar(oneof),
		enumValue:             oneofEnumQualified(oneof.Name, field.Name),
		fromBytesMessageLocal: allocateCollisionSafeLocal("msg_item", declarationNamespace, fromBytesOneofMessageEnclosingLocals),
		fromTextMessageLocal:  allocateCollisionSafeLocal("msg_instance", declarationNamespace, fromTextOneofMessageEnclosingLocals),
	}
}

func allocateCollisionSafeLocal(preferred string, declarationNamespace map[string]bool, enclosingLocals []string) string {
	enclosing := make(map[string]bool, len(enclosingLocals))
	for _, localName := range enclosingLocals {
		enclosing[localName] = true
	}
	candidate := preferred
	for suffix := 2; declarationNamespace[candidate] || enclosing[candidate]; suffix++ {
		candidate = preferred + "_" + strconv.Itoa(suffix)
	}
	return candidate
}

func (transition *oneofTransition) statement() gdast.Statement {
	return gdast.ExpressionStatement{
		Expression: gdast.Call(
			transition.helperName,
			gdast.RawExpression{Code: transition.enumValue},
		),
	}
}

func (transition *oneofTransition) line(indent string) string {
	if transition == nil {
		return ""
	}
	return indent + transition.helperName + "(" + transition.enumValue + ")\n"
}

// resolveOneofArmDefaults validates and returns the default expression for
// every arm in a oneof group, recording fail-closed errors once per field.
func (g *generator) resolveOneofArmDefaults(messageName string, oneof *ast.Oneof) map[*ast.Field]string {
	if len(oneof.Fields) == 0 {
		g.recordError(fmt.Errorf("message %q oneof %q must contain at least one field", messageName, oneof.Name))
		return nil
	}
	defaults := make(map[*ast.Field]string, len(oneof.Fields))
	for _, field := range oneof.Fields {
		defaultExpression, ok := g.oneofArmResetDefault(messageName, oneof.Name, field)
		if ok {
			defaults[field] = defaultExpression
		}
	}
	return defaults
}

// generateOneofTransitionHelper emits the shared private helper that clears the
// oneof group's Variant storage slot when switching to a different case, while
// leaving state untouched on a same-case transition.
func (g *generator) generateOneofTransitionHelper(oneof *ast.Oneof, resource bool) gdast.Function {
	enumName := oneofEnumName(oneof.Name)
	trackingVar := g.oneofTrackingVar(oneof)
	storageVar := g.oneofStorageVar(oneof)
	helperName := g.oneofHelperName(oneof)

	body := []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Eq(gdast.V(trackingVar), gdast.V("next_case")),
			Body:      []gdast.Statement{gdast.Ret(nil)},
		},
	}
	if resource {
		body = append(body, gdast.ExpressionStatement{
			Expression: gdast.Call(g.oneofLegacyClearName(oneof)),
		})
	}
	body = append(body,
		gdast.Assign(storageVar, gdast.Lit(nil)),
		gdast.Assign(trackingVar, gdast.V("next_case")),
	)

	return gdast.Function{
		Name:       helperName,
		Parameters: []gdast.Parameter{{Name: "next_case", TypeHint: enumName}},
		ReturnType: "void",
		Body:       body,
	}
}

// generateResourceLegacyOneofHelpers emits the Resource-only `_set` hook and
// per-group staging helpers that migrate existing `.tres` and `.res` resources
// saved with legacy per-arm `_<arm>` properties into the group's shared Variant
// storage slot without declaring per-arm member properties.
func (g *generator) generateResourceLegacyOneofHelpers(
	message *ast.Message,
	declarationNamespace map[string]bool,
) []gdast.Node {
	var nodes []gdast.Node
	setMethod := g.generateResourceLegacyOneofSetMethod(message, declarationNamespace)
	if setMethod != nil {
		nodes = append(nodes, *setMethod)
	}
	for _, oneof := range message.Oneofs {
		nodes = append(nodes,
			g.generateOneofDiscriminatorSetter(message, oneof, declarationNamespace),
			g.generateOneofLegacyStoreHelper(message, oneof, declarationNamespace),
			g.generateOneofLegacyClearHelper(message, oneof, declarationNamespace),
		)
	}
	return nodes
}

func (g *generator) generateResourceLegacyOneofSetMethod(
	message *ast.Message,
	declarationNamespace map[string]bool,
) *gdast.Function {
	propertyParam := allocateCollisionSafeLocal("property", declarationNamespace, nil)
	valueParam := allocateCollisionSafeLocal("value", declarationNamespace, []string{propertyParam})

	var cases []gdast.MatchCase
	for _, field := range message.Fields {
		storageName := g.fieldStorageVar(field)
		legacyProperty := "_" + field.Name
		if storageName == legacyProperty || g.baseClassNames.Contains(legacyProperty) {
			continue
		}
		var assignStatements []gdast.Statement
		switch {
		case field.Repeated:
			itemLocal := allocateCollisionSafeLocal("item", declarationNamespace, []string{propertyParam, valueParam})
			assignStatements = []gdast.Statement{
				gdast.IfStatement{
					Condition: gdast.And(
						gdast.RawExpression{Code: valueParam + " is Array"},
						gdast.Not(gdast.Call("is_same", gdast.V(storageName), gdast.V(valueParam))),
					),
					Body: []gdast.Statement{
						gdast.ExpressionStatement{
							Expression: gdast.Call(gdast.Attr(gdast.V(storageName), "clear")),
						},
						gdast.For(
							itemLocal,
							gdast.V(valueParam),
							[]gdast.Statement{
								gdast.ExpressionStatement{
									Expression: gdast.Call(
										gdast.Attr(gdast.V(storageName), "append"),
										gdast.V(itemLocal),
									),
								},
							},
							"Variant",
						),
					},
				},
			}
		case g.isMessageLikeType(field):
			assignStatements = []gdast.Statement{
				gdast.Assign(storageName, gdast.V(valueParam)),
			}
		default:
			assignStatements = []gdast.Statement{
				gdast.IfStatement{
					Condition: gdast.Ne(gdast.V(valueParam), gdast.Lit(nil)),
					Body:      []gdast.Statement{gdast.Assign(storageName, gdast.V(valueParam))},
				},
			}
		}
		assignStatements = append(assignStatements, gdast.Ret(gdast.Lit(true)))
		cases = append(cases, gdast.MatchCase{
			Pattern: fmt.Sprintf("&%q", legacyProperty),
			Body:    assignStatements,
		})
	}
	for _, mapField := range message.Maps {
		storageName := g.mapStorageVar(mapField)
		legacyProperty := "_" + mapField.Name
		if storageName == legacyProperty || g.baseClassNames.Contains(legacyProperty) {
			continue
		}
		entryKeyLocal := allocateCollisionSafeLocal("entry_key", declarationNamespace, []string{propertyParam, valueParam})
		cases = append(cases, gdast.MatchCase{
			Pattern: fmt.Sprintf("&%q", legacyProperty),
			Body: []gdast.Statement{
				gdast.IfStatement{
					Condition: gdast.And(
						gdast.RawExpression{Code: valueParam + " is Dictionary"},
						gdast.Not(gdast.Call("is_same", gdast.V(storageName), gdast.V(valueParam))),
					),
					Body: []gdast.Statement{
						gdast.ExpressionStatement{
							Expression: gdast.Call(gdast.Attr(gdast.V(storageName), "clear")),
						},
						gdast.For(
							entryKeyLocal,
							gdast.V(valueParam),
							[]gdast.Statement{
								gdast.Assign(
									gdast.Subscript{Object: gdast.V(storageName), Key: gdast.V(entryKeyLocal)},
									gdast.Subscript{Object: gdast.V(valueParam), Key: gdast.V(entryKeyLocal)},
								),
							},
							"Variant",
						),
					},
				},
				gdast.Ret(gdast.Lit(true)),
			},
		})
	}
	for _, oneof := range message.Oneofs {
		storeHelper := g.oneofLegacyStoreName(oneof)
		for _, field := range oneof.Fields {
			cases = append(cases, gdast.MatchCase{
				Pattern: fmt.Sprintf("&%q", "_"+field.Name),
				Body: []gdast.Statement{
					gdast.ExpressionStatement{
						Expression: gdast.Call(
							storeHelper,
							gdast.RawExpression{Code: oneofEnumQualified(oneof.Name, field.Name)},
							gdast.V(valueParam),
						),
					},
					gdast.Ret(gdast.Lit(true)),
				},
			})
		}
	}
	if len(cases) == 0 {
		return nil
	}
	cases = append(cases, gdast.MatchCase{
		Pattern: "_",
		Body:    []gdast.Statement{gdast.Ret(gdast.Lit(false))},
	})

	fn := gdast.Function{
		Name: "_set",
		Parameters: []gdast.Parameter{
			{Name: propertyParam, TypeHint: "StringName"},
			{Name: valueParam, TypeHint: "Variant"},
		},
		ReturnType: "bool",
		Body: []gdast.Statement{
			gdast.MatchStatement{
				Expression: gdast.V(propertyParam),
				Cases:      cases,
			},
		},
	}
	return &fn
}

func (g *generator) generateOneofDiscriminatorSetter(
	message *ast.Message,
	oneof *ast.Oneof,
	declarationNamespace map[string]bool,
) gdast.Function {
	enumName := oneofEnumName(oneof.Name)
	unsetValue := gdast.RawExpression{Code: enumName + ".UNSET"}
	trackingVar := g.oneofTrackingVar(oneof)
	storageVar := g.oneofStorageVar(oneof)
	legacyVar := g.legacyOneofVar(message)

	valueParam := allocateCollisionSafeLocal("value", declarationNamespace, nil)
	allStagedLocal := allocateCollisionSafeLocal("all_staged", declarationNamespace, []string{valueParam})
	groupStagedLocal := allocateCollisionSafeLocal("group_staged", declarationNamespace, []string{valueParam, allStagedLocal})

	groupKey := gdast.Lit(oneof.Name)

	body := []gdast.Statement{
		gdast.Assign(trackingVar, gdast.V(valueParam)),
		gdast.IfStatement{
			Condition: gdast.Eq(gdast.V(legacyVar), gdast.Lit(nil)),
			Body:      []gdast.Statement{gdast.Ret(nil)},
		},
		gdast.Var(allStagedLocal, "Dictionary[String, Variant]", gdast.V(legacyVar)),
		gdast.IfStatement{
			Condition: gdast.Not(gdast.Call(gdast.Attr(gdast.V(allStagedLocal), "has"), groupKey)),
			Body:      []gdast.Statement{gdast.Ret(nil)},
		},
		gdast.Var(
			groupStagedLocal,
			"Dictionary[int, Variant]",
			gdast.Subscript{Object: gdast.V(allStagedLocal), Key: groupKey},
		),
		gdast.IfStatement{
			Condition: gdast.And(
				gdast.Call(gdast.Attr(gdast.V(allStagedLocal), "erase"), groupKey),
				gdast.Call(gdast.Attr(gdast.V(allStagedLocal), "is_empty")),
			),
			Body: []gdast.Statement{gdast.Assign(legacyVar, gdast.Lit(nil))},
		},
		gdast.IfStatement{
			Condition: gdast.And(
				gdast.And(
					gdast.Eq(gdast.V(storageVar), gdast.Lit(nil)),
					gdast.Ne(gdast.V(valueParam), unsetValue),
				),
				gdast.Call(gdast.Attr(gdast.V(groupStagedLocal), "has"), gdast.V(valueParam)),
			),
			Body: []gdast.Statement{
				gdast.Assign(
					storageVar,
					gdast.Subscript{Object: gdast.V(groupStagedLocal), Key: gdast.V(valueParam)},
				),
			},
		},
	}

	return gdast.Function{
		Name:       g.oneofSetterName(oneof),
		Parameters: []gdast.Parameter{{Name: valueParam, TypeHint: enumName}},
		ReturnType: "void",
		Body:       body,
	}
}

func (g *generator) generateOneofLegacyStoreHelper(
	message *ast.Message,
	oneof *ast.Oneof,
	declarationNamespace map[string]bool,
) gdast.Function {
	enumName := oneofEnumName(oneof.Name)
	unsetValue := gdast.RawExpression{Code: enumName + ".UNSET"}
	trackingVar := g.oneofTrackingVar(oneof)
	storageVar := g.oneofStorageVar(oneof)
	legacyVar := g.legacyOneofVar(message)

	caseParam := allocateCollisionSafeLocal("arm_case", declarationNamespace, nil)
	valueParam := allocateCollisionSafeLocal("arm_value", declarationNamespace, []string{caseParam})
	allStagedLocal := allocateCollisionSafeLocal("all_staged", declarationNamespace, []string{caseParam, valueParam})
	existingAllLocal := allocateCollisionSafeLocal("existing_all", declarationNamespace, []string{caseParam, valueParam, allStagedLocal})
	groupStagedLocal := allocateCollisionSafeLocal("group_staged", declarationNamespace, []string{caseParam, valueParam, allStagedLocal, existingAllLocal})
	existingGroupLocal := allocateCollisionSafeLocal("existing_group", declarationNamespace, []string{caseParam, valueParam, allStagedLocal, existingAllLocal, groupStagedLocal})

	groupKey := gdast.Lit(oneof.Name)

	body := []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Ne(gdast.V(storageVar), gdast.Lit(nil)),
			Body:      []gdast.Statement{gdast.Ret(nil)},
		},
		gdast.IfStatement{
			Condition: gdast.Ne(gdast.V(trackingVar), unsetValue),
			Body: []gdast.Statement{
				gdast.IfStatement{
					Condition: gdast.Eq(gdast.V(trackingVar), gdast.V(caseParam)),
					Body:      []gdast.Statement{gdast.Assign(storageVar, gdast.V(valueParam))},
				},
				gdast.Ret(nil),
			},
		},
		gdast.Var(allStagedLocal, "Dictionary[String, Variant]", gdast.Dictionary{}),
		gdast.IfStatement{
			Condition: gdast.Ne(gdast.V(legacyVar), gdast.Lit(nil)),
			Body: []gdast.Statement{
				gdast.Var(existingAllLocal, "Dictionary[String, Variant]", gdast.V(legacyVar)),
				gdast.Assign(allStagedLocal, gdast.V(existingAllLocal)),
			},
		},
		gdast.Var(groupStagedLocal, "Dictionary[int, Variant]", gdast.Dictionary{}),
		gdast.IfStatement{
			Condition: gdast.Call(gdast.Attr(gdast.V(allStagedLocal), "has"), groupKey),
			Body: []gdast.Statement{
				gdast.Var(
					existingGroupLocal,
					"Dictionary[int, Variant]",
					gdast.Subscript{Object: gdast.V(allStagedLocal), Key: groupKey},
				),
				gdast.Assign(groupStagedLocal, gdast.V(existingGroupLocal)),
			},
		},
		gdast.Assign(
			gdast.Subscript{Object: gdast.V(groupStagedLocal), Key: gdast.V(caseParam)},
			gdast.V(valueParam),
		),
		gdast.Assign(
			gdast.Subscript{Object: gdast.V(allStagedLocal), Key: groupKey},
			gdast.V(groupStagedLocal),
		),
		gdast.Assign(legacyVar, gdast.V(allStagedLocal)),
	}

	return gdast.Function{
		Name: g.oneofLegacyStoreName(oneof),
		Parameters: []gdast.Parameter{
			{Name: caseParam, TypeHint: enumName},
			{Name: valueParam, TypeHint: "Variant"},
		},
		ReturnType: "void",
		Body:       body,
	}
}

func (g *generator) generateOneofLegacyClearHelper(
	message *ast.Message,
	oneof *ast.Oneof,
	declarationNamespace map[string]bool,
) gdast.Function {
	legacyVar := g.legacyOneofVar(message)
	allStagedLocal := allocateCollisionSafeLocal("all_staged", declarationNamespace, nil)
	groupKey := gdast.Lit(oneof.Name)

	body := []gdast.Statement{
		gdast.IfStatement{
			Condition: gdast.Eq(gdast.V(legacyVar), gdast.Lit(nil)),
			Body:      []gdast.Statement{gdast.Ret(nil)},
		},
		gdast.Var(allStagedLocal, "Dictionary[String, Variant]", gdast.V(legacyVar)),
		gdast.IfStatement{
			Condition: gdast.And(
				gdast.Call(gdast.Attr(gdast.V(allStagedLocal), "erase"), groupKey),
				gdast.Call(gdast.Attr(gdast.V(allStagedLocal), "is_empty")),
			),
			Body: []gdast.Statement{gdast.Assign(legacyVar, gdast.Lit(nil))},
		},
	}

	return gdast.Function{
		Name:       g.oneofLegacyClearName(oneof),
		ReturnType: "void",
		Body:       body,
	}
}

// oneofArmResetDefault validates that a oneof arm has a supported default
// expression derived from fieldDefault and records a fail-closed generator
// error otherwise.
func (g *generator) oneofArmResetDefault(messageName, groupName string, field *ast.Field) (string, bool) {
	if field.Repeated {
		g.recordError(fmt.Errorf(
			"message %q oneof %q field %q: repeated field has no supported oneof reset default",
			messageName, groupName, field.Name,
		))
		return "", false
	}
	_, isScalar := scalarDefaultMap[field.FieldType]
	resolution, resolved := g.fieldResolution(field)
	supported := isScalar || field.IsEnum || (resolved && resolution.kind == declarationMessage)
	if !supported {
		g.recordError(fmt.Errorf(
			"message %q oneof %q field %q: unsupported type %q has no reset default expression",
			messageName, groupName, field.Name, field.FieldType,
		))
		return "", false
	}
	defaultExpression := g.fieldDefault(field)
	if defaultExpression == "" {
		g.recordError(fmt.Errorf(
			"message %q oneof %q field %q: empty reset default expression for type %q",
			messageName, groupName, field.Name, field.FieldType,
		))
		return "", false
	}
	return defaultExpression, true
}

// generateOneofEnum builds the `enum <Group>OneOf { UNSET = 0, F1 = 1, ... }`
// definition that backs a oneof group's type-safe tracking field. The UNSET
// member is always emitted first with value 0; subsequent members follow the
// declaration order of the oneof's fields starting at 1.
func generateOneofEnum(oneof *ast.Oneof) gdast.EnumDefinition {
	zero := 0
	values := []gdast.EnumValue{{Name: "UNSET", Value: &zero}}
	for i, f := range oneof.Fields {
		number := i + 1
		values = append(values, gdast.EnumValue{
			Name:  oneofEnumValue(f.Name),
			Value: &number,
		})
	}
	return gdast.EnumDefinition{
		Name:   oneofEnumName(oneof.Name),
		Values: values,
	}
}

// generateOneofCaseGetter emits `func get_<group>_case() -> <Group>OneOf` that
// exposes the current oneof tracking enum value to callers.
func (g *generator) generateOneofCaseGetter(oneof *ast.Oneof, methodName string) gdast.Function {
	enumName := oneofEnumName(oneof.Name)
	return gdast.Function{
		Name:       methodName,
		ReturnType: enumName,
		Body: []gdast.Statement{
			gdast.Ret(gdast.V(g.oneofTrackingVar(oneof))),
		},
	}
}
