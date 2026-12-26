package generator_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/generator"
)

func TestOneofTransitionHelperLinearGrowth(t *testing.T) {
	buildSchema := func(armCount int) string {
		var builder strings.Builder
		builder.WriteString("syntax = \"proto3\";\nmessage Payload { int32 id = 1; }\n")
		builder.WriteString("enum Kind { KIND_UNSPECIFIED = 0; KIND_ONE = 1; }\n")
		builder.WriteString("message Container {\n  oneof choice {\n")
		types := []string{"int32", "string", "bool", "float", "bytes", "Kind", "Payload"}
		for i := 1; i <= armCount; i++ {
			fieldType := types[(i-1)%len(types)]
			fmt.Fprintf(&builder, "    %s arm_%d = %d;\n", fieldType, i, i)
		}
		builder.WriteString("  }\n}\n")
		return builder.String()
	}

	for _, armCount := range []int{4, 16} {
		t.Run(fmt.Sprintf("%d_arms", armCount), func(t *testing.T) {
			files := generateFromSource(t, buildSchema(armCount), "linear.proto")
			container := findFile(files, "LinearContainer")
			require.NotNil(t, container)
			source := mustSource(t, *container)

			assert.Equal(t, 1, strings.Count(source, "func _select_choice(next_case: ChoiceOneOf) -> void:"))

			helperBody := extractFunctionBody(t, source, "func _select_choice(next_case: ChoiceOneOf) -> void:")
			assert.Contains(t, helperBody, "if _oneof_choice == next_case:\n\t\treturn")
			assert.Contains(t, helperBody, "\t_oneof_choice = next_case")

			helperResets := 0
			for i := 1; i <= armCount; i++ {
				prefix := fmt.Sprintf("\t_arm_%d = ", i)
				assert.Equal(t, 1, strings.Count(helperBody, prefix), "helper must reset _arm_%d once", i)
				helperResets += strings.Count(helperBody, prefix)
			}
			assert.Equal(t, armCount, helperResets, "helper must emit exactly N reset assignments")

			for i := 1; i <= armCount; i++ {
				header := fmt.Sprintf("func set_arm_%d(", i)
				setterBody := extractFunctionBodyByPrefix(t, source, header)
				wantCall := fmt.Sprintf("\t_select_choice(ChoiceOneOf.ARM_%d)", i)
				assert.Contains(t, setterBody, wantCall)
				assert.Contains(t, setterBody, fmt.Sprintf("\t_arm_%d = value", i))
				// Setters must never inline sibling resets.
				for sibling := 1; sibling <= armCount; sibling++ {
					if sibling == i {
						continue
					}
					assert.NotContains(t, setterBody, fmt.Sprintf("_arm_%d =", sibling))
				}
			}
		})
	}
}

func TestOneofTransitionHelperCoversAllDefaultCategories(t *testing.T) {
	const source = `syntax = "proto3";

enum TopMode {
  TOP_MODE_UNSPECIFIED = 0;
  TOP_MODE_ACTIVE = 1;
}

message SubPayload {
  string note = 1;
}

message AllTypes {
  enum LocalState {
    LOCAL_STATE_UNSPECIFIED = 0;
    LOCAL_STATE_ON = 1;
  }

  oneof choice {
    int32 int_arm = 1;
    int64 long_arm = 2;
    float float_arm = 3;
    double double_arm = 4;
    bool bool_arm = 5;
    string string_arm = 6;
    bytes bytes_arm = 7;
    TopMode top_enum_arm = 8;
    LocalState local_enum_arm = 9;
    SubPayload message_arm = 10;
  }
}
`
	files := generateFromSource(t, source, "all_types.proto")
	allTypes := findFile(files, "AllTypesAllTypes")
	require.NotNil(t, allTypes)
	rendered := mustSource(t, *allTypes)

	helperBody := extractFunctionBody(t, rendered, "func _select_choice(next_case: ChoiceOneOf) -> void:")
	for _, want := range []string{
		"\tif _oneof_choice == next_case:\n\t\treturn",
		"\t_int_arm = 0",
		"\t_long_arm = 0",
		"\t_float_arm = 0.0",
		"\t_double_arm = 0.0",
		"\t_bool_arm = false",
		"\t_string_arm = \"\"",
		"\t_bytes_arm = PackedByteArray()",
		"\t_top_enum_arm = 0 as AllTypesTopMode.TopMode",
		"\t_local_enum_arm = 0 as LocalState",
		"\t_message_arm = null",
		"\t_oneof_choice = next_case",
	} {
		assert.Contains(t, helperBody, want)
	}

	expectedGetters := []struct {
		header        string
		caseConstant  string
		backingField  string
		defaultReturn string
	}{
		{"func get_int_arm() -> int:", "ChoiceOneOf.INT_ARM", "_int_arm", "0"},
		{"func get_long_arm() -> int:", "ChoiceOneOf.LONG_ARM", "_long_arm", "0"},
		{"func get_float_arm() -> float:", "ChoiceOneOf.FLOAT_ARM", "_float_arm", "0.0"},
		{"func get_double_arm() -> float:", "ChoiceOneOf.DOUBLE_ARM", "_double_arm", "0.0"},
		{"func get_bool_arm() -> bool:", "ChoiceOneOf.BOOL_ARM", "_bool_arm", "false"},
		{"func get_string_arm() -> String:", "ChoiceOneOf.STRING_ARM", "_string_arm", `""`},
		{"func get_bytes_arm() -> PackedByteArray:", "ChoiceOneOf.BYTES_ARM", "_bytes_arm", "PackedByteArray()"},
		{"func get_top_enum_arm() -> AllTypesTopMode.TopMode:", "ChoiceOneOf.TOP_ENUM_ARM", "_top_enum_arm", "0 as AllTypesTopMode.TopMode"},
		{"func get_local_enum_arm() -> LocalState:", "ChoiceOneOf.LOCAL_ENUM_ARM", "_local_enum_arm", "0 as LocalState"},
		{"func get_message_arm() -> AllTypesSubPayload:", "ChoiceOneOf.MESSAGE_ARM", "_message_arm", "null"},
	}
	for _, expected := range expectedGetters {
		getterBody := extractFunctionBody(t, rendered, expected.header)
		wantBody := fmt.Sprintf(
			"%s\n\tif _oneof_choice == %s:\n\t\treturn %s\n\treturn %s",
			expected.header,
			expected.caseConstant,
			expected.backingField,
			expected.defaultReturn,
		)
		assert.Equal(t, wantBody, strings.TrimSpace(getterBody))
	}
}

func TestOneofDecodeAndToStringMaintainSingleActiveArm(t *testing.T) {
	const source = `syntax = "proto3";

enum TopMode {
  TOP_MODE_UNSPECIFIED = 0;
  TOP_MODE_ACTIVE = 1;
}

message SubPayload {
  string note = 1;
}

message AllDecode {
  string select_choice = 100;

  oneof choice {
    int32 int_arm = 1;
    sint32 sint_arm = 2;
    fixed32 fixed_arm = 3;
    float float_arm = 4;
    bool bool_arm = 5;
    string string_arm = 6;
    bytes bytes_arm = 7;
    TopMode enum_arm = 8;
    SubPayload message_arm = 9;
  }
}
`
	files := generateFromSource(t, source, "all_decode.proto")
	allDecode := findFile(files, "AllDecodeAllDecode")
	require.NotNil(t, allDecode)
	rendered := mustSource(t, *allDecode)

	fromBytesBody := extractFunctionBody(t, rendered, "func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:")
	assert.NotContains(t, fromBytesBody, "_oneof_choice =")
	for _, pair := range []struct {
		transition string
		assignment string
	}{
		{"_select_choice_2(ChoiceOneOf.INT_ARM)", `_int_arm = result["value"]`},
		{"_select_choice_2(ChoiceOneOf.SINT_ARM)", `_sint_arm = ProtoCoreUtils.decode_zigzag32(result["value"])`},
		{"_select_choice_2(ChoiceOneOf.FIXED_ARM)", `_fixed_arm = ProtoCoreUtils.decode_fixed32(data, offset)`},
		{"_select_choice_2(ChoiceOneOf.FLOAT_ARM)", `_float_arm = ProtoCoreUtils.decode_float(data, offset)`},
		{"_select_choice_2(ChoiceOneOf.BOOL_ARM)", `_bool_arm = result["value"] != 0`},
		{"_select_choice_2(ChoiceOneOf.STRING_ARM)", `_string_arm = ProtoCoreUtils.decode_string(data, offset, length)`},
		{"_select_choice_2(ChoiceOneOf.BYTES_ARM)", `_bytes_arm = data.slice(offset, offset + length)`},
		{"_select_choice_2(ChoiceOneOf.ENUM_ARM)", `_enum_arm = result["value"] as AllDecodeTopMode.TopMode`},
		{"_select_choice_2(ChoiceOneOf.MESSAGE_ARM)", `_message_arm = msg_item`},
	} {
		transitionIndex := strings.Index(fromBytesBody, pair.transition)
		assignmentIndex := strings.Index(fromBytesBody, pair.assignment)
		require.NotEqual(t, -1, transitionIndex, "from_bytes missing %q\n%s", pair.transition, fromBytesBody)
		require.NotEqual(t, -1, assignmentIndex, "from_bytes missing %q\n%s", pair.assignment, fromBytesBody)
		assert.Less(t, transitionIndex, assignmentIndex, "transition %q must precede %q", pair.transition, pair.assignment)
	}
	assert.Contains(t, fromBytesBody, "var msg_result: ProtoCoreUtils.ProtobufError = msg_item.from_bytes(msg_data)")

	fromTextBody := extractFunctionBody(t, rendered, "func from_text(text: String) -> ProtoCoreUtils.ProtobufError:")
	assert.NotContains(t, fromTextBody, "_oneof_choice =")
	for _, pair := range []struct {
		transition string
		assignment string
	}{
		{"_select_choice_2(ChoiceOneOf.INT_ARM)", "_int_arm = num_result.int_value"},
		{"_select_choice_2(ChoiceOneOf.SINT_ARM)", "_sint_arm = num_result.int_value"},
		{"_select_choice_2(ChoiceOneOf.FIXED_ARM)", "_fixed_arm = num_result.int_value"},
		{"_select_choice_2(ChoiceOneOf.FLOAT_ARM)", "_float_arm = float_result.float_value"},
		{"_select_choice_2(ChoiceOneOf.BOOL_ARM)", `_bool_arm = id_result["value"] == "true"`},
		{"_select_choice_2(ChoiceOneOf.STRING_ARM)", `_string_arm = str_result["value"]`},
		{"_select_choice_2(ChoiceOneOf.BYTES_ARM)", `_bytes_arm = text_value.to_utf8_buffer()`},
		{"_select_choice_2(ChoiceOneOf.ENUM_ARM)", "_enum_arm = enum_value as AllDecodeTopMode.TopMode"},
		{"_select_choice_2(ChoiceOneOf.ENUM_ARM)", "_enum_arm = enum_result.int_value as AllDecodeTopMode.TopMode"},
		{"_select_choice_2(ChoiceOneOf.MESSAGE_ARM)", "_message_arm = msg_instance"},
	} {
		assert.Contains(t, fromTextBody, pair.transition+"\n")
		assert.Contains(t, fromTextBody, pair.assignment)
	}
	// Verify enum has transition in both symbolic and numeric branches before assignment.
	assert.Equal(t, 2, strings.Count(fromTextBody, "_select_choice_2(ChoiceOneOf.ENUM_ARM)"))

	toStringBody := extractFunctionBody(t, rendered, "func _to_string() -> String:")
	assert.Contains(t, toStringBody, "\tmatch _oneof_choice:\n\t\tChoiceOneOf.INT_ARM:")

	t.Run("oneof message decode temporaries avoid colliding with class declarations", func(t *testing.T) {
		const collidingSource = `syntax = "proto3";
message Payload { string note = 1; }
message CollidingDecode {
  enum msg_item { MSG_ITEM_UNSPECIFIED = 0; }
  enum msg_instance { MSG_INSTANCE_UNSPECIFIED = 0; }
  oneof choice {
    Payload payload = 1;
  }
}
`
		collidingFiles := generateFromSource(t, collidingSource, "colliding_decode.proto")
		colliding := findFile(collidingFiles, "CollidingDecodeCollidingDecode")
		require.NotNil(t, colliding)
		collidingRendered := mustSource(t, *colliding)
		assert.Contains(t, collidingRendered, "var msg_item_2: CollidingDecodePayload = CollidingDecodePayload.new()")
		assert.Contains(t, collidingRendered, "_payload = msg_item_2")
		assert.Contains(t, collidingRendered, "var msg_instance_2: CollidingDecodePayload = CollidingDecodePayload.new()")
		assert.Contains(t, collidingRendered, "_payload = msg_instance_2")
	})
}

func TestOneofMultipleGroupsRemainIndependent(t *testing.T) {
	const source = `syntax = "proto3";

message Dual {
  oneof primary {
    int32 a = 1;
    string b = 2;
  }
  oneof secondary {
    bool flag = 3;
    float ratio = 4;
  }
}
`
	files := generateFromSource(t, source, "dual.proto")
	dual := findFile(files, "DualDual")
	require.NotNil(t, dual)
	rendered := mustSource(t, *dual)

	primaryHelper := extractFunctionBody(t, rendered, "func _select_primary(next_case: PrimaryOneOf) -> void:")
	assert.Contains(t, primaryHelper, "_a = 0")
	assert.Contains(t, primaryHelper, `_b = ""`)
	assert.Contains(t, primaryHelper, "_oneof_primary = next_case")
	assert.NotContains(t, primaryHelper, "_flag")
	assert.NotContains(t, primaryHelper, "_ratio")
	assert.NotContains(t, primaryHelper, "_oneof_secondary")

	secondaryHelper := extractFunctionBody(t, rendered, "func _select_secondary(next_case: SecondaryOneOf) -> void:")
	assert.Contains(t, secondaryHelper, "_flag = false")
	assert.Contains(t, secondaryHelper, "_ratio = 0.0")
	assert.Contains(t, secondaryHelper, "_oneof_secondary = next_case")
	assert.NotContains(t, secondaryHelper, "_a =")
	assert.NotContains(t, secondaryHelper, "_b =")
	assert.NotContains(t, secondaryHelper, "_oneof_primary")
}

func TestOneofTransitionHelperCollisionAvoidance(t *testing.T) {
	t.Run("field backing variable collides with preferred helper name", func(t *testing.T) {
		const source = `syntax = "proto3";
message Collide {
  string select_choice = 1;
  oneof choice {
    int32 number = 2;
    string text = 3;
  }
}
`
		files := generateFromSource(t, source, "collide.proto")
		rendered := mustSource(t, *findFile(files, "CollideCollide"))
		assert.Contains(t, rendered, `var _select_choice: String = ""`)
		assert.Contains(t, rendered, "func _select_choice_2(next_case: ChoiceOneOf) -> void:")
		assert.NotContains(t, rendered, "func _select_choice(")
		assert.Contains(t, rendered, "\t_select_choice_2(ChoiceOneOf.NUMBER)")
		assert.Contains(t, rendered, "\t_select_choice_2(ChoiceOneOf.TEXT)")
	})

	t.Run("avoids stealing another oneof group preferred helper name", func(t *testing.T) {
		const source = `syntax = "proto3";
message CollideSibling {
  string select_choice = 1;
  oneof choice {
    int32 first = 2;
  }
  oneof choice_2 {
    string second = 3;
  }
}
`
		files := generateFromSource(t, source, "collide_sibling.proto")
		rendered := mustSource(t, *findFile(files, "CollideSiblingCollideSibling"))
		assert.Contains(t, rendered, "func _select_choice_3(next_case: ChoiceOneOf) -> void:")
		assert.Contains(t, rendered, "func _select_choice_2(next_case: Choice2OneOf) -> void:")
		assert.Contains(t, rendered, "\t_select_choice_3(ChoiceOneOf.FIRST)")
		assert.Contains(t, rendered, "\t_select_choice_2(Choice2OneOf.SECOND)")
	})

	t.Run("resource message with native accessor collision and helper collision", func(t *testing.T) {
		const source = `syntax = "proto3";
message StoredCollide {
  option (gdproto.resource) = true;
  string select_choice = 1;
  oneof choice {
    string name = 2;
    int32 count = 3;
  }
}
`
		files := generateFromSource(t, source, "stored_collide.proto")
		rendered := mustSource(t, *findFile(files, "StoredCollideStoredCollide"))
		assert.Contains(t, rendered, "extends Resource")
		assert.Contains(t, rendered, `@export_storage var _select_choice: String = ""`)
		assert.Contains(t, rendered, "func _select_choice_2(next_case: ChoiceOneOf) -> void:")
		assert.Contains(t, rendered, "func set_name_pb(value: String) -> void:\n\t_select_choice_2(ChoiceOneOf.NAME)\n\t_name = value")
		assert.Contains(t, rendered, "func set_count(value: int) -> void:\n\t_select_choice_2(ChoiceOneOf.COUNT)\n\t_count = value")
	})
}

func TestOneofTransitionHelperFailClosed(t *testing.T) {
	t.Run("repeated field in oneof fails with message group and field", func(t *testing.T) {
		file := &ast.ProtoFile{
			Syntax: "proto3",
			Messages: []*ast.Message{{
				Name: "Broken",
				Oneofs: []*ast.Oneof{{
					Name: "choice",
					Fields: []*ast.Field{{
						Name:      "items",
						FieldType: "string",
						Number:    1,
						Repeated:  true,
					}},
				}},
			}},
		}
		_, err := generator.Generate(file, "broken.proto", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Broken")
		assert.Contains(t, err.Error(), "choice")
		assert.Contains(t, err.Error(), "items")
	})

	t.Run("empty oneof group name fails closed", func(t *testing.T) {
		file := &ast.ProtoFile{
			Syntax: "proto3",
			Messages: []*ast.Message{{
				Name: "Unnamed",
				Oneofs: []*ast.Oneof{{
					Name: "",
					Fields: []*ast.Field{{
						Name:      "value",
						FieldType: "int32",
						Number:    1,
					}},
				}},
			}},
		}
		_, err := generator.Generate(file, "unnamed.proto", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Unnamed")
	})
}

func extractFunctionBody(t *testing.T, source, header string) string {
	t.Helper()
	index := strings.Index(source, header)
	require.NotEqual(t, -1, index, "missing function header %q in:\n%s", header, source)
	return sliceUntilNextTopLevel(source[index:])
}

func extractFunctionBodyByPrefix(t *testing.T, source, prefix string) string {
	t.Helper()
	index := strings.Index(source, prefix)
	require.NotEqual(t, -1, index, "missing function prefix %q in:\n%s", prefix, source)
	return sliceUntilNextTopLevel(source[index:])
}

func sliceUntilNextTopLevel(rest string) string {
	lines := strings.Split(rest, "\n")
	end := len(lines)
	for i := 1; i < len(lines); i++ {
		line := lines[i]
		if line != "" && !strings.HasPrefix(line, "\t") {
			end = i
			break
		}
	}
	return strings.Join(lines[:end], "\n")
}
