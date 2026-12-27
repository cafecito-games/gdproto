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

func countClassLevelVars(source string) int {
	count := 0
	for _, line := range strings.Split(source, "\n") {
		if strings.HasPrefix(line, "var ") || strings.HasPrefix(line, "@export_storage var ") {
			count++
		}
	}
	return count
}

func countExportStorageVars(source string) int {
	count := 0
	for _, line := range strings.Split(source, "\n") {
		if strings.HasPrefix(line, "@export_storage var ") {
			count++
		}
	}
	return count
}

func TestOneofStorageScalesWithGroupCountNotArmCount(t *testing.T) {
	buildSchema := func(regularFieldCount, groupCount, armsPerGroup int, resource bool) string {
		var builder strings.Builder
		builder.WriteString("syntax = \"proto3\";\n")
		builder.WriteString("message Payload { int32 id = 1; }\n")
		builder.WriteString("enum Kind { KIND_UNSPECIFIED = 0; KIND_ONE = 1; }\n")
		builder.WriteString("message WorldEvent {\n")
		if resource {
			builder.WriteString("  option (gdproto.resource) = true;\n")
		}
		fieldNumber := 1
		for regularIndex := 1; regularIndex <= regularFieldCount; regularIndex++ {
			fmt.Fprintf(&builder, "  int64 header_%d = %d;\n", regularIndex, fieldNumber)
			fieldNumber++
		}
		types := []string{"int32", "string", "bool", "float", "bytes", "Kind", "Payload"}
		for groupIndex := 1; groupIndex <= groupCount; groupIndex++ {
			fmt.Fprintf(&builder, "  oneof group_%d {\n", groupIndex)
			for armIndex := 1; armIndex <= armsPerGroup; armIndex++ {
				fieldType := types[(armIndex-1)%len(types)]
				fmt.Fprintf(&builder, "    %s group_%d_arm_%d = %d;\n", fieldType, groupIndex, armIndex, fieldNumber)
				fieldNumber++
			}
			builder.WriteString("  }\n")
		}
		builder.WriteString("}\n")
		return builder.String()
	}

	t.Run("arm count from 1 to WorldEvent-scale 183 keeps declared property count constant", func(t *testing.T) {
		const regularFields = 2
		const groups = 1
		for _, armCount := range []int{1, 4, 16, 141, 183} {
			t.Run(fmt.Sprintf("%d_arms", armCount), func(t *testing.T) {
				files := generateFromSource(t, buildSchema(regularFields, groups, armCount, false), "scale.proto")
				eventFile := findFile(files, "ScaleWorldEvent")
				require.NotNil(t, eventFile)
				source := mustSource(t, *eventFile)

				// Exactly 2 regular fields + 1 Variant storage slot + 1 discriminator = 4 class-level vars.
				assert.Equal(t, regularFields+2*groups, countClassLevelVars(source),
					"class-level var count must remain constant as arm count grows")
				assert.Contains(t, source, "var _group_1_storage: Variant = null")
				assert.Contains(t, source, "var _oneof_group_1: Group1OneOf = Group1OneOf.UNSET")

				for armIndex := 1; armIndex <= armCount; armIndex++ {
					assert.NotContains(t, source, fmt.Sprintf("var _group_1_arm_%d:", armIndex),
						"must not emit per-arm backing field for arm %d", armIndex)
				}

				helperHeader := "func _select_group_1(next_case: Group1OneOf) -> void:"
				assert.Equal(t, 1, strings.Count(source, helperHeader))
				helperBody := extractFunctionBody(t, source, helperHeader)
				expectedHelper := strings.Join([]string{
					helperHeader,
					"\tif _oneof_group_1 == next_case:",
					"\t\treturn",
					"\t_group_1_storage = null",
					"\t_oneof_group_1 = next_case",
				}, "\n")
				assert.Equal(t, expectedHelper, strings.TrimSpace(helperBody))

				for armIndex := 1; armIndex <= armCount; armIndex++ {
					setterHeader := fmt.Sprintf("func set_group_1_arm_%d(", armIndex)
					setterBody := extractFunctionBodyByPrefix(t, source, setterHeader)
					assert.Contains(t, setterBody, fmt.Sprintf("\t_select_group_1(Group1OneOf.GROUP_1_ARM_%d)", armIndex))
					assert.Contains(t, setterBody, "\t_group_1_storage = value")
				}
			})
		}
	})

	t.Run("declared property count grows linearly with group count", func(t *testing.T) {
		const regularFields = 1
		const armsPerGroup = 12
		for _, groupCount := range []int{1, 2, 3, 4} {
			t.Run(fmt.Sprintf("%d_groups", groupCount), func(t *testing.T) {
				files := generateFromSource(t, buildSchema(regularFields, groupCount, armsPerGroup, true), "groups.proto")
				eventFile := findFile(files, "GroupsWorldEvent")
				require.NotNil(t, eventFile)
				source := mustSource(t, *eventFile)

				// Persisted Resource properties: regularFields + 2 per oneof group.
				// Total class-level vars add at most 1 shared non-exported `_legacy_oneof`
				// staging slot per Resource class (independent of both arm count and group count).
				assert.Equal(t, regularFields+2*groupCount, countExportStorageVars(source))
				assert.Equal(t, regularFields+2*groupCount+1, countClassLevelVars(source))
				for groupIndex := 1; groupIndex <= groupCount; groupIndex++ {
					assert.Contains(t, source, fmt.Sprintf("@export_storage var _group_%d_storage: Variant = null", groupIndex))
					assert.Contains(t, source, fmt.Sprintf("@export_storage var _oneof_group_%d: Group%dOneOf = Group%dOneOf.UNSET:\n\tset = _set_oneof_group_%d", groupIndex, groupIndex, groupIndex, groupIndex))
				}
			})
		}
	})
}

func TestOneofAccessorsAndSerializationCoverAllArmCategories(t *testing.T) {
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
    uint32 uint_arm = 3;
    uint64 ulong_arm = 4;
    sint32 sint_arm = 5;
    sint64 slong_arm = 6;
    fixed32 fixed32_arm = 7;
    fixed64 fixed64_arm = 8;
    sfixed32 sfixed32_arm = 9;
    sfixed64 sfixed64_arm = 10;
    float float_arm = 11;
    double double_arm = 12;
    bool bool_arm = 13;
    string string_arm = 14;
    bytes bytes_arm = 15;
    TopMode top_enum_arm = 16;
    LocalState local_enum_arm = 17;
    SubPayload message_arm = 18;
  }
}
`
	files := generateFromSource(t, source, "all_types.proto")
	allTypes := findFile(files, "AllTypesAllTypes")
	require.NotNil(t, allTypes)
	rendered := mustSource(t, *allTypes)

	assert.Equal(t, 2, countClassLevelVars(rendered))
	assert.Contains(t, rendered, "var _choice_storage: Variant = null")
	assert.Contains(t, rendered, "var _oneof_choice: ChoiceOneOf = ChoiceOneOf.UNSET")

	helperHeader := "func _select_choice(next_case: ChoiceOneOf) -> void:"
	helperBody := extractFunctionBody(t, rendered, helperHeader)
	assert.Equal(t, strings.Join([]string{
		helperHeader,
		"\tif _oneof_choice == next_case:",
		"\t\treturn",
		"\t_choice_storage = null",
		"\t_oneof_choice = next_case",
	}, "\n"), strings.TrimSpace(helperBody))

	expectedGetters := []struct {
		header        string
		caseConstant  string
		isMessage     bool
		defaultReturn string
	}{
		{"func get_int_arm() -> int:", "ChoiceOneOf.INT_ARM", false, "0"},
		{"func get_long_arm() -> int:", "ChoiceOneOf.LONG_ARM", false, "0"},
		{"func get_uint_arm() -> int:", "ChoiceOneOf.UINT_ARM", false, "0"},
		{"func get_ulong_arm() -> int:", "ChoiceOneOf.ULONG_ARM", false, "0"},
		{"func get_sint_arm() -> int:", "ChoiceOneOf.SINT_ARM", false, "0"},
		{"func get_slong_arm() -> int:", "ChoiceOneOf.SLONG_ARM", false, "0"},
		{"func get_fixed32_arm() -> int:", "ChoiceOneOf.FIXED32_ARM", false, "0"},
		{"func get_fixed64_arm() -> int:", "ChoiceOneOf.FIXED64_ARM", false, "0"},
		{"func get_sfixed32_arm() -> int:", "ChoiceOneOf.SFIXED32_ARM", false, "0"},
		{"func get_sfixed64_arm() -> int:", "ChoiceOneOf.SFIXED64_ARM", false, "0"},
		{"func get_float_arm() -> float:", "ChoiceOneOf.FLOAT_ARM", false, "0.0"},
		{"func get_double_arm() -> float:", "ChoiceOneOf.DOUBLE_ARM", false, "0.0"},
		{"func get_bool_arm() -> bool:", "ChoiceOneOf.BOOL_ARM", false, "false"},
		{"func get_string_arm() -> String:", "ChoiceOneOf.STRING_ARM", false, `""`},
		{"func get_bytes_arm() -> PackedByteArray:", "ChoiceOneOf.BYTES_ARM", false, "PackedByteArray()"},
		{"func get_top_enum_arm() -> AllTypesTopMode.TopMode:", "ChoiceOneOf.TOP_ENUM_ARM", false, "0 as AllTypesTopMode.TopMode"},
		{"func get_local_enum_arm() -> LocalState:", "ChoiceOneOf.LOCAL_ENUM_ARM", false, "0 as LocalState"},
		{"func get_message_arm() -> AllTypesSubPayload:", "ChoiceOneOf.MESSAGE_ARM", true, "null"},
	}
	for _, expected := range expectedGetters {
		getterBody := extractFunctionBody(t, rendered, expected.header)
		condition := fmt.Sprintf("_oneof_choice == %s and _choice_storage != null", expected.caseConstant)
		if expected.isMessage {
			condition = fmt.Sprintf("_oneof_choice == %s", expected.caseConstant)
		}
		wantBody := fmt.Sprintf(
			"%s\n\tif %s:\n\t\treturn _choice_storage\n\treturn %s",
			expected.header,
			condition,
			expected.defaultReturn,
		)
		assert.Equal(t, wantBody, strings.TrimSpace(getterBody))
	}

	// Ensure serialization and debug string paths never invoke methods directly on Variant storage.
	for _, forbidden := range []string{
		"_choice_storage.size()",
		"_choice_storage.to_bytes()",
		"_choice_storage.to_text(",
	} {
		assert.NotContains(t, rendered, forbidden)
	}

	toBytesDelegation := extractFunctionBody(t, rendered, "func to_bytes() -> PackedByteArray:")
	assert.Contains(t, toBytesDelegation, "\t_to_bytes_into(result)\n\treturn result")

	toBytesIntoBody := extractFunctionBody(t, rendered, "func _to_bytes_into(result: PackedByteArray) -> void:")
	assert.Contains(t, toBytesIntoBody, "var arm_value: PackedByteArray = get_bytes_arm()")
	assert.Contains(t, toBytesIntoBody, "var arm_value: AllTypesSubPayload = get_message_arm()\n\t\t\tif arm_value != null:\n\t\t\t\tvar msg_offset: int = ProtoCoreUtils.begin_length_delimited(result, 146)\n\t\t\t\tarm_value._to_bytes_into(result)\n\t\t\t\tProtoCoreUtils.end_length_delimited(result, msg_offset)")

	toTextBody := extractFunctionBody(t, rendered, "func to_text(indent_level: int = 0) -> String:")
	assert.Contains(t, toTextBody, "var arm_value: AllTypesTopMode.TopMode = get_top_enum_arm()")
	assert.Contains(t, toTextBody, "var arm_value: AllTypesSubPayload = get_message_arm()\n\t\t\tif arm_value != null:")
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

	fromBytesDelegation := extractFunctionBody(t, rendered, "func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:")
	assert.Contains(t, fromBytesDelegation, "\treturn _from_bytes_range(data, 0, data.size())")

	fromBytesBody := extractFunctionBody(t, rendered, "func _from_bytes_range(data: PackedByteArray, start: int, end: int) -> ProtoCoreUtils.ProtobufError:")
	assert.NotContains(t, fromBytesBody, "_oneof_choice =")
	for _, pair := range []struct {
		transition string
		assignment string
	}{
		{"_select_choice_2(ChoiceOneOf.INT_ARM)", "_choice_storage = raw_byte"},
		{"_select_choice_2(ChoiceOneOf.SINT_ARM)", "_choice_storage = raw_byte >> 1 ^ -(raw_byte & 0x1)"},
		{"_select_choice_2(ChoiceOneOf.FIXED_ARM)", "_choice_storage = data.decode_u32(offset)"},
		{"_select_choice_2(ChoiceOneOf.FLOAT_ARM)", "_choice_storage = data.decode_float(offset)"},
		{"_select_choice_2(ChoiceOneOf.BOOL_ARM)", "_choice_storage = raw_byte != 0"},
		{"_select_choice_2(ChoiceOneOf.STRING_ARM)", "_choice_storage = ProtoCoreUtils.decode_string(data, offset, length)"},
		{"_select_choice_2(ChoiceOneOf.BYTES_ARM)", "_choice_storage = data.slice(offset, offset + length)"},
		{"_select_choice_2(ChoiceOneOf.ENUM_ARM)", "_choice_storage = raw_byte as AllDecodeTopMode.TopMode"},
		{"_select_choice_2(ChoiceOneOf.MESSAGE_ARM)", "_choice_storage = msg_item"},
	} {
		wantSequence := pair.transition + "\n\t\t\t\t" + pair.assignment
		assert.Contains(t, fromBytesBody, wantSequence)
	}
	assert.Contains(t, fromBytesBody, "msg_item._from_bytes_range(\n\t\t\t\t\t\tdata,\n\t\t\t\t\t\toffset,\n\t\t\t\t\t\toffset + length\n\t\t\t\t)")

	fromTextBody := extractFunctionBody(t, rendered, "func from_text(text: String) -> ProtoCoreUtils.ProtobufError:")
	assert.NotContains(t, fromTextBody, "_oneof_choice =")
	for _, sequence := range []string{
		"_select_choice_2(ChoiceOneOf.INT_ARM)\n\t\t\t\t_choice_storage = num_result.int_value",
		"_select_choice_2(ChoiceOneOf.SINT_ARM)\n\t\t\t\t_choice_storage = num_result.int_value",
		"_select_choice_2(ChoiceOneOf.FIXED_ARM)\n\t\t\t\t_choice_storage = num_result.int_value",
		"_select_choice_2(ChoiceOneOf.FLOAT_ARM)\n\t\t\t\t_choice_storage = float_result.float_value",
		"_select_choice_2(ChoiceOneOf.BOOL_ARM)\n\t\t\t\t_choice_storage = id_result[\"value\"] == \"true\"",
		"_select_choice_2(ChoiceOneOf.STRING_ARM)\n\t\t\t\t_choice_storage = str_result[\"value\"]",
		"_select_choice_2(ChoiceOneOf.BYTES_ARM)\n\t\t\t\tvar text_value: String = str_result[\"value\"]\n\t\t\t\t_choice_storage = text_value.to_utf8_buffer()",
		"_select_choice_2(ChoiceOneOf.ENUM_ARM)\n\t\t\t\t\t\t_choice_storage = enum_value as AllDecodeTopMode.TopMode",
		"_select_choice_2(ChoiceOneOf.ENUM_ARM)\n\t\t\t\t\t_choice_storage = enum_result.int_value as AllDecodeTopMode.TopMode",
		"_select_choice_2(ChoiceOneOf.MESSAGE_ARM)\n\t\t\t\t\t_choice_storage = msg_instance",
	} {
		assert.Contains(t, fromTextBody, sequence)
	}
	assert.Equal(t, 2, strings.Count(fromTextBody, "_select_choice_2(ChoiceOneOf.ENUM_ARM)"))

	toStringBody := extractFunctionBody(t, rendered, "func _to_string() -> String:")
	assert.Contains(t, toStringBody, "\tmatch _oneof_choice:\n\t\tChoiceOneOf.INT_ARM:\n\t\t\tvar arm_value: int = get_int_arm()")

	t.Run("oneof temporaries avoid colliding with class declarations", func(t *testing.T) {
		const collidingSource = `syntax = "proto3";
message Payload { string note = 1; }
message CollidingDecode {
  enum msg_item { MSG_ITEM_UNSPECIFIED = 0; }
  enum msg_instance { MSG_INSTANCE_UNSPECIFIED = 0; }
  enum arm_value { ARM_VALUE_UNSPECIFIED = 0; }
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
		assert.Contains(t, collidingRendered, "_choice_storage = msg_item_2")
		assert.Contains(t, collidingRendered, "var msg_instance_2: CollidingDecodePayload = CollidingDecodePayload.new()")
		assert.Contains(t, collidingRendered, "_choice_storage = msg_instance_2")
		assert.Contains(t, collidingRendered, "var arm_value_2: CollidingDecodePayload = get_payload()")
		assert.NotContains(t, collidingRendered, "var arm_value:")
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

	assert.Equal(t, 4, countClassLevelVars(rendered))
	assert.Contains(t, rendered, "var _primary_storage: Variant = null")
	assert.Contains(t, rendered, "var _secondary_storage: Variant = null")
	assert.Contains(t, rendered, "var _oneof_primary: PrimaryOneOf = PrimaryOneOf.UNSET")
	assert.Contains(t, rendered, "var _oneof_secondary: SecondaryOneOf = SecondaryOneOf.UNSET")

	primaryHelper := extractFunctionBody(t, rendered, "func _select_primary(next_case: PrimaryOneOf) -> void:")
	assert.Contains(t, primaryHelper, "_primary_storage = null")
	assert.Contains(t, primaryHelper, "_oneof_primary = next_case")
	assert.NotContains(t, primaryHelper, "_secondary_storage")
	assert.NotContains(t, primaryHelper, "_oneof_secondary")

	secondaryHelper := extractFunctionBody(t, rendered, "func _select_secondary(next_case: SecondaryOneOf) -> void:")
	assert.Contains(t, secondaryHelper, "_secondary_storage = null")
	assert.Contains(t, secondaryHelper, "_oneof_secondary = next_case")
	assert.NotContains(t, secondaryHelper, "_primary_storage")
	assert.NotContains(t, secondaryHelper, "_oneof_primary")
}

func TestOneofCollisionAvoidance(t *testing.T) {
	t.Run("field backing variable collides with preferred storage, discriminator, and helper names", func(t *testing.T) {
		const source = `syntax = "proto3";
message Collide {
  string choice_storage = 1;
  string oneof_choice = 2;
  string select_choice = 3;
  oneof choice {
    int32 number = 4;
    string text = 5;
  }
}
`
		files := generateFromSource(t, source, "collide.proto")
		rendered := mustSource(t, *findFile(files, "CollideCollide"))
		assert.Contains(t, rendered, `var _choice_storage: String = ""`)
		assert.Contains(t, rendered, `var _oneof_choice: String = ""`)
		assert.Contains(t, rendered, `var _select_choice: String = ""`)
		assert.Contains(t, rendered, "var _choice_storage_2: Variant = null")
		assert.Contains(t, rendered, "var _oneof_choice_2: ChoiceOneOf = ChoiceOneOf.UNSET")
		assert.Contains(t, rendered, "func _select_choice_2(next_case: ChoiceOneOf) -> void:")
		assert.NotContains(t, rendered, "func _select_choice(")
		assert.Contains(t, rendered, "\t_select_choice_2(ChoiceOneOf.NUMBER)\n\t_choice_storage_2 = value")
		assert.Contains(t, rendered, "if _oneof_choice_2 == ChoiceOneOf.NUMBER and _choice_storage_2 != null:\n\t\treturn _choice_storage_2")
	})

	t.Run("avoids stealing another oneof group preferred discriminator or helper name", func(t *testing.T) {
		const source = `syntax = "proto3";
message CollideSibling {
  string select_choice = 1;
  string oneof_choice = 2;
  string choice_storage = 3;
  string choice_storage_2 = 4;
  oneof choice {
    int32 first = 5;
  }
  oneof choice_2 {
    string second = 6;
  }
}
`
		files := generateFromSource(t, source, "collide_sibling.proto")
		rendered := mustSource(t, *findFile(files, "CollideSiblingCollideSibling"))
		assert.Contains(t, rendered, "var _choice_storage_3: Variant = null")
		assert.Contains(t, rendered, "var _choice_2_storage: Variant = null")
		assert.Contains(t, rendered, "var _oneof_choice_3: ChoiceOneOf = ChoiceOneOf.UNSET")
		assert.Contains(t, rendered, "var _oneof_choice_2: Choice2OneOf = Choice2OneOf.UNSET")
		assert.Contains(t, rendered, "func _select_choice_3(next_case: ChoiceOneOf) -> void:")
		assert.Contains(t, rendered, "func _select_choice_2(next_case: Choice2OneOf) -> void:")
		assert.Contains(t, rendered, "\t_select_choice_3(ChoiceOneOf.FIRST)")
		assert.Contains(t, rendered, "\t_select_choice_2(Choice2OneOf.SECOND)")
	})

	t.Run("arm named after group storage and optional presence do not collide", func(t *testing.T) {
		const source = `syntax = "proto3";
message ArmNamedStorage {
  optional int32 count = 1;
  optional int32 item_storage = 2;
  oneof choice {
    int32 choice_storage = 3;
    string has_count = 4;
  }
  oneof has_item {
    bool flag = 5;
  }
}
`
		files := generateFromSource(t, source, "arm_storage.proto")
		rendered := mustSource(t, *findFile(files, "ArmStorageArmNamedStorage"))
		// Dead per-arm `_has_count` is no longer declared, so optional `count` gets `_has_count`.
		assert.Contains(t, rendered, "var _has_count: bool = false")
		// Arm `choice_storage` only declares `set_/get_/has_choice_storage`, so `_choice_storage` is free.
		assert.Contains(t, rendered, "var _choice_storage: Variant = null")
		assert.Contains(t, rendered, "func set_choice_storage(value: int) -> void:\n\t_select_choice(ChoiceOneOf.CHOICE_STORAGE)\n\t_choice_storage = value")
		// Optional `item_storage` claims `_has_item_storage`, so `oneof has_item` shifts to `_has_item_storage_2`.
		assert.Contains(t, rendered, "var _has_item_storage: bool = false")
		assert.Contains(t, rendered, "var _has_item_storage_2: Variant = null")
	})

	t.Run("resource message with native accessor collision and storage/helper collision", func(t *testing.T) {
		const source = `syntax = "proto3";
message StoredCollide {
  option (gdproto.resource) = true;
  string select_choice = 1;
  string choice_storage = 2;
  oneof choice {
    string name = 3;
    int32 count = 4;
  }
}
`
		files := generateFromSource(t, source, "stored_collide.proto")
		rendered := mustSource(t, *findFile(files, "StoredCollideStoredCollide"))
		assert.Contains(t, rendered, "extends ProtoResourceMessage")
		assert.Contains(t, rendered, `@export_storage var _select_choice: String = ""`)
		assert.Contains(t, rendered, `@export_storage var _choice_storage: String = ""`)
		assert.Contains(t, rendered, "@export_storage var _choice_storage_2: Variant = null")
		assert.Contains(t, rendered, "func _select_choice_2(next_case: ChoiceOneOf) -> void:")
		assert.Contains(t, rendered, "func set_name_pb(value: String) -> void:\n\t_select_choice_2(ChoiceOneOf.NAME)\n\t_choice_storage_2 = value")
		assert.Contains(t, rendered, "func set_count(value: int) -> void:\n\t_select_choice_2(ChoiceOneOf.COUNT)\n\t_choice_storage_2 = value")
		// Serialization and _to_string must invoke mangled getter `get_name_pb()`, never `Resource.get_name()`.
		assert.Contains(t, rendered, "var arm_value: String = get_name_pb()")
		assert.NotContains(t, rendered, "get_name()")
	})

	t.Run("resource legacy property restore reserves legacy arm names and avoids collisions", func(t *testing.T) {
		const source = `syntax = "proto3";
message LegacyResourceCollide {
  option (gdproto.resource) = true;
  string legacy_oneof = 1;
  optional int32 count = 2;
  oneof choice {
    int32 choice_storage = 3;
    string has_count = 4;
  }
}
`
		files := generateFromSource(t, source, "legacy_collide.proto")
		rendered := mustSource(t, *findFile(files, "LegacyCollideLegacyResourceCollide"))
		assert.Contains(t, rendered, `@export_storage var _legacy_oneof: String = ""`)
		// Legacy `_has_count` and `_choice_storage` remain free for `_set` restore on Resource messages.
		assert.Contains(t, rendered, "@export_storage var _has_count_2: bool = false")
		assert.Contains(t, rendered, "@export_storage var _choice_storage_2: Variant = null")
		assert.Contains(t, rendered, "var _legacy_oneof_2: Variant = null")
		assert.Contains(t, rendered, "func _set(property: StringName, value: Variant) -> bool:")
		assert.Contains(t, rendered, `&"_choice_storage":`)
		assert.Contains(t, rendered, `&"_has_count":`)
	})

	t.Run("resource regular or map field named set relocates backing variable and routes legacy _set", func(t *testing.T) {
		const scalarSetSource = `syntax = "proto3";
message ScalarSetResource {
  option (gdproto.resource) = true;
  string set = 1;
  string set_2 = 2;
  oneof choice {
    int32 count = 3;
  }
}
`
		scalarFiles := generateFromSource(t, scalarSetSource, "set_scalar.proto")
		scalarRendered := mustSource(t, *findFile(scalarFiles, "SetScalarScalarSetResource"))
		assert.NotContains(t, scalarRendered, "var _set:")
		assert.Contains(t, scalarRendered, `@export_storage var _set_3: String = ""`)
		assert.Contains(t, scalarRendered, `@export_storage var _set_2: String = ""`)
		assert.Contains(t, scalarRendered, "func set_set(value: String) -> void:\n\t_set_3 = value")
		assert.Contains(t, scalarRendered, "func get_set() -> String:\n\treturn _set_3")
		assert.Contains(t, scalarRendered, "func _set(property: StringName, value: Variant) -> bool:")
		assert.Contains(t, scalarRendered, "&\"_set\":\n\t\t\tif value != null:\n\t\t\t\t_set_3 = value\n\t\t\treturn true")

		const repeatedSetSource = `syntax = "proto3";
message RepeatedSetResource {
  option (gdproto.resource) = true;
  repeated string set = 1;
  oneof choice {
    int32 count = 2;
  }
}
`
		repeatedFiles := generateFromSource(t, repeatedSetSource, "set_repeated.proto")
		repeatedRendered := mustSource(t, *findFile(repeatedFiles, "SetRepeatedRepeatedSetResource"))
		assert.NotContains(t, repeatedRendered, "var _set:")
		assert.Contains(t, repeatedRendered, "@export_storage var _set_2: Array[String] = []")
		assert.Contains(t, repeatedRendered, "&\"_set\":\n\t\t\tif value is Array and not is_same(_set_2, value):\n\t\t\t\t_set_2.clear()\n\t\t\t\tfor item: Variant in value:\n\t\t\t\t\t_set_2.append(item)\n\t\t\treturn true")

		const mapSetSource = `syntax = "proto3";
message MapSetResource {
  option (gdproto.resource) = true;
  map<string, int32> set = 1;
  oneof choice {
    int32 count = 2;
  }
}
`
		mapFiles := generateFromSource(t, mapSetSource, "set_map.proto")
		mapRendered := mustSource(t, *findFile(mapFiles, "SetMapMapSetResource"))
		assert.NotContains(t, mapRendered, "var _set:")
		assert.Contains(t, mapRendered, "@export_storage var _set_2: Dictionary[String, int] = {}")
		assert.Contains(t, mapRendered, "&\"_set\":\n\t\t\tif value is Dictionary and not is_same(_set_2, value):\n\t\t\t\t_set_2.clear()\n\t\t\t\tfor entry_key: Variant in value:\n\t\t\t\t\t_set_2[entry_key] = value[entry_key]\n\t\t\treturn true")
	})
}

func TestOneofFailClosed(t *testing.T) {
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

	t.Run("oneof group with zero fields fails closed", func(t *testing.T) {
		file := &ast.ProtoFile{
			Syntax: "proto3",
			Messages: []*ast.Message{{
				Name: "EmptyOneof",
				Oneofs: []*ast.Oneof{{
					Name: "choice",
				}},
			}},
		}
		_, err := generator.Generate(file, "empty_oneof.proto", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "EmptyOneof")
		assert.Contains(t, err.Error(), "choice")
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
