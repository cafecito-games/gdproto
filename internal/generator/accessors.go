package generator

import (
	"fmt"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
)

// generateAccessors produces setter, getter, and oneof presence-check methods
// for every field of a message. The bodies emitted here are minimal but
// functional; later tasks may extend them with validation or change-tracking.
func (g *generator) generateAccessors(
	m *ast.Message,
	resource bool,
	names accessorNames,
) []gdast.Node {
	var groups [][]gdast.Node

	for _, f := range m.Fields {
		groups = append(groups, g.fieldAccessors(f, resource, names))
	}
	for _, oneof := range m.Oneofs {
		armDefaults := g.resolveOneofArmDefaults(m.Name, oneof)
		groups = append(groups, []gdast.Node{g.generateOneofTransitionHelper(oneof, resource)})
		for _, f := range oneof.Fields {
			groups = append(groups, g.oneofFieldAccessors(f, oneof, names, armDefaults[f]))
		}
	}
	for _, mf := range m.Maps {
		groups = append(groups, g.mapAccessors(mf, names))
	}

	var out []gdast.Node
	for _, group := range groups {
		out = append(out, group...)
	}
	return out
}

// fieldAccessors emits the accessor functions for a regular (non-oneof) field.
func (g *generator) fieldAccessors(f *ast.Field, resource bool, names accessorNames) []gdast.Node {
	gdType := g.renderedFieldType(f)
	fieldVar := g.fieldStorageVar(f)

	if f.Repeated {
		var add gdast.Function
		if g.isMessageLikeType(f) {
			add = gdast.Function{
				Name:       names.get("add_" + f.Name),
				ReturnType: gdType,
				Body: []gdast.Statement{
					gdast.VarDeclaration{
						Name:         "item",
						TypeHint:     gdType,
						InitialValue: gdast.Call(gdast.V(gdType + ".new")),
					},
					gdast.ExpressionStatement{Expression: gdast.Call(
						gdast.Attr(gdast.V(fieldVar), "append"),
						gdast.V("item"),
					)},
					gdast.Ret(gdast.V("item")),
				},
			}
		} else {
			add = gdast.Function{
				Name:       names.get("add_" + f.Name),
				Parameters: []gdast.Parameter{{Name: "value", TypeHint: gdType}},
				ReturnType: "void",
				Body: []gdast.Statement{
					gdast.ExpressionStatement{Expression: gdast.Call(
						gdast.Attr(gdast.V(fieldVar), "append"),
						gdast.V("value"),
					)},
				},
			}
		}
		get := gdast.Function{
			Name:       names.get("get_" + f.Name),
			ReturnType: "Array[" + gdType + "]",
			Body:       []gdast.Statement{gdast.Ret(gdast.V(fieldVar))},
		}
		return []gdast.Node{add, get}
	}

	if g.isMessageLikeType(f) {
		newer := gdast.Function{
			Name:       names.get("new_" + f.Name),
			ReturnType: gdType,
			Body: []gdast.Statement{
				gdast.Assign(fieldVar, gdast.Call(gdType+".new")),
				gdast.Ret(gdast.V(fieldVar)),
			},
		}
		get := gdast.Function{
			Name:       names.get("get_" + f.Name),
			ReturnType: gdType,
			Body:       []gdast.Statement{gdast.Ret(gdast.V(fieldVar))},
		}
		return []gdast.Node{newer, get}
	}

	set := gdast.Function{
		Name:       names.get("set_" + f.Name),
		Parameters: []gdast.Parameter{{Name: "value", TypeHint: gdType}},
		ReturnType: "void",
		Body:       []gdast.Statement{gdast.Assign(fieldVar, gdast.V("value"))},
	}
	get := gdast.Function{
		Name:       names.get("get_" + f.Name),
		ReturnType: gdType,
		Body:       []gdast.Statement{gdast.Ret(gdast.V(fieldVar))},
	}
	if tracksScalarPresence(f) {
		// RefCounted inherits these has_* methods from Object. GDScript cannot
		// overload their signatures with the zero-argument presence accessor.
		if !resource {
			switch f.Name {
			case "method", "signal", "user_signal", "meta", "connections":
				g.recordError(fmt.Errorf("optional field %q in %s generates has_%s(), which conflicts with an inherited Godot method; rename the field", f.Name, g.sourceName, f.Name))
			}
		}
		set.Body = append(set.Body, gdast.Assign(g.presenceVar(f), gdast.Lit(true)))
		return []gdast.Node{set, get,
			gdast.Function{Name: names.get("has_" + f.Name), ReturnType: "bool", Body: []gdast.Statement{gdast.Ret(gdast.V(g.presenceVar(f)))}},
			gdast.Function{Name: names.get("clear_" + f.Name), ReturnType: "void", Body: []gdast.Statement{
				gdast.Assign(fieldVar, gdast.RawExpression{Code: g.fieldDefault(f)}),
				gdast.Assign(g.presenceVar(f), gdast.Lit(false)),
			}},
		}
	}
	return []gdast.Node{set, get}
}

// Message fields already represent absence as null; only optional scalars and
// enums need separate presence storage. Real oneofs have their own tracking.
func tracksScalarPresence(f *ast.Field) bool {
	return f.Optional && !f.Repeated && f.OneofParent == "" && !isMessageType(f)
}

func (g *generator) presenceVar(f *ast.Field) string { return g.presenceNames[f] }

// oneofFieldAccessors emits the setter, getter, and `has_<field>` for a field
// that participates in a oneof group. The setter delegates case transitions
// and storage resets to the group's shared transition helper before writing the
// new value into the group's Variant storage slot. The getter consults the
// group's discriminator and returns the arm's concrete generated default when
// inactive (or when a non-message arm's restored Variant storage slot is null).
func (g *generator) oneofFieldAccessors(
	f *ast.Field,
	oneof *ast.Oneof,
	names accessorNames,
	defaultExpression string,
) []gdast.Node {
	gdType := g.renderedFieldType(f)
	storageVar := g.oneofStorageVar(oneof)
	trackingVar := g.oneofTrackingVar(oneof)
	transitionHelper := g.oneofHelperName(oneof)
	enumValue := oneofEnumQualified(oneof.Name, f.Name)
	if defaultExpression == "" {
		defaultExpression = "null"
	}

	setBody := []gdast.Statement{
		gdast.ExpressionStatement{
			Expression: gdast.Call(transitionHelper, gdast.RawExpression{Code: enumValue}),
		},
		gdast.Assign(storageVar, gdast.V("value")),
	}

	activeCondition := gdast.Expression(
		gdast.Eq(gdast.V(trackingVar), gdast.RawExpression{Code: enumValue}),
	)
	if !g.isMessageLikeType(f) {
		activeCondition = gdast.And(
			activeCondition,
			gdast.Ne(gdast.V(storageVar), gdast.Lit(nil)),
		)
	}

	set := gdast.Function{
		Name:       names.get("set_" + f.Name),
		Parameters: []gdast.Parameter{{Name: "value", TypeHint: gdType}},
		ReturnType: "void",
		Body:       setBody,
	}
	get := gdast.Function{
		Name:       names.get("get_" + f.Name),
		ReturnType: gdType,
		Body: []gdast.Statement{
			gdast.IfStatement{
				Condition: activeCondition,
				Body:      []gdast.Statement{gdast.Ret(gdast.V(storageVar))},
			},
			gdast.Ret(gdast.RawExpression{Code: defaultExpression}),
		},
	}
	has := gdast.Function{
		Name:       names.get("has_" + f.Name),
		ReturnType: "bool",
		Body: []gdast.Statement{
			gdast.Ret(gdast.Eq(gdast.V(trackingVar), gdast.RawExpression{Code: enumValue})),
		},
	}
	return []gdast.Node{set, get, has}
}

// mapAccessors emits the add/get functions for a map field. The add helper
// inserts a single key/value pair; the getter returns the underlying
// dictionary.
func (g *generator) mapAccessors(mf *ast.MapField, names accessorNames) []gdast.Node {
	keyType := gdscriptScalarType(mf.KeyType)
	valueType := g.renderedMapValueType(mf)
	fieldVar := g.mapStorageVar(mf)

	add := gdast.Function{
		Name: names.get("add_" + mf.Name),
		Parameters: []gdast.Parameter{
			{Name: "key", TypeHint: keyType},
			{Name: "value", TypeHint: valueType},
		},
		ReturnType: "void",
		Body: []gdast.Statement{
			gdast.Assign(
				gdast.Subscript{Object: gdast.V(fieldVar), Key: gdast.V("key")},
				gdast.V("value"),
			),
		},
	}
	get := gdast.Function{
		Name:       names.get("get_" + mf.Name),
		ReturnType: "Dictionary[" + keyType + ", " + valueType + "]",
		Body:       []gdast.Statement{gdast.Ret(gdast.V(fieldVar))},
	}
	return []gdast.Node{add, get}
}

// isMessageLikeType reports whether the field's type renders with a `new_`
// constructor accessor. Scalars and enum-typed fields use scalar-style
// accessors (set/get with the proto3 zero default); message-typed fields use
// the message-like accessor pair (new/get).
func (g *generator) isMessageLikeType(f *ast.Field) bool {
	if _, ok := scalarTypeMap[f.FieldType]; ok {
		return false
	}
	if f.IsEnum {
		return false
	}
	return true
}
