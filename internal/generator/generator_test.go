package generator_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/generator"
	"github.com/cafecito-games/gdproto/internal/lexer"
	"github.com/cafecito-games/gdproto/internal/parser"
	"github.com/cafecito-games/gdproto/internal/validator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mustSource renders gf to canonical GDScript, failing the test if the
// generated source does not parse.
func mustSource(t *testing.T, gf generator.GeneratedFile) string {
	t.Helper()
	source, err := gf.Source()
	if err != nil {
		t.Fatalf("source for %s: %v", gf.Filename, err)
	}
	return source
}

// findFile returns the GeneratedFile in files whose ClassName matches name,
// or nil if no such file was produced.
func findFile(files []generator.GeneratedFile, name string) *generator.GeneratedFile {
	for i := range files {
		if files[i].ClassName == name {
			return &files[i]
		}
	}
	return nil
}

// classNames returns the sorted list of ClassName values for diagnostics.
func classNames(files []generator.GeneratedFile) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.ClassName)
	}
	sort.Strings(out)
	return out
}

func TestGenerateEmptyProto(t *testing.T) {
	file := &ast.ProtoFile{Syntax: "proto3"}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}
	if len(files) != 0 {
		t.Errorf("expected no files for empty proto, got %d: %v", len(files), classNames(files))
	}
}

func TestGenerateFieldlessMessageCollapsesMethods(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax:   "proto3",
		Messages: []*ast.Message{{Name: "LeaveParty"}},
	}
	files, err := generator.Generate(file, "party.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f := findFile(files, "PartyLeaveParty")
	if f == nil {
		t.Fatalf("missing PartyLeaveParty class; got %v", classNames(files))
	}
	out := mustSource(t, *f)

	for _, want := range []string{
		"func to_bytes() -> PackedByteArray:",
		"\treturn PackedByteArray()",
		"func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:",
		"\treturn _from_bytes_range(data, 0, data.size())",
		"func _from_bytes_range(\n\t\t_data: PackedByteArray,\n\t\t_start: int,\n\t\t_end: int\n) -> ProtoCoreUtils.ProtobufError:",
		"func to_text(_indent_level: int = 0) -> String:",
		"\treturn \"\"",
		"func from_text(_text: String) -> ProtoCoreUtils.ProtobufError:",
		"\treturn ProtoCoreUtils.ProtobufError.NO_ERRORS",
		"return \"LeaveParty {}\"",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("fieldless message output missing fragment %q\n--- full output ---\n%s", want, out)
		}
	}

	for _, unwanted := range []string{"# Fields", "# Accessors", "while ", "var result", "var parts"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("fieldless message output should not contain %q\n--- full output ---\n%s", unwanted, out)
		}
	}
}

func TestGenerateHeaderUsesBasename(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Foo",
			Fields: []*ast.Field{
				{FieldType: "string", Name: "name", Number: 1},
			},
		}},
	}
	files, err := generator.Generate(file, "/tmp/foo/bar_baz.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f := findFile(files, "TmpFooBarBazFoo")
	if f == nil {
		t.Fatalf("missing TmpFooBarBazFoo class; got %v", classNames(files))
	}
	out := mustSource(t, *f)
	if !strings.Contains(out, "# Source: bar_baz.proto") {
		t.Errorf("output should reference basename of input path; got:\n%s", out)
	}
}

func TestGenerateTopLevelEnum(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Enums: []*ast.Enum{{
			Name: "PlayerStatus",
			Values: []*ast.EnumValue{
				{Name: "OFFLINE", Number: 0},
				{Name: "ONLINE", Number: 1},
				{Name: "AWAY", Number: 2},
				{Name: "IN_GAME", Number: 3},
			},
		}},
	}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f := findFile(files, "ExamplePlayerStatus")
	if f == nil {
		t.Fatalf("missing ExamplePlayerStatus wrapper class; got %v", classNames(files))
	}
	out := mustSource(t, *f)
	if !strings.Contains(out, "class_name ExamplePlayerStatus") {
		t.Errorf("output missing class_name directive:\n%s", out)
	}
	if !strings.Contains(out, "enum PlayerStatus {") {
		t.Errorf("output missing PlayerStatus enum:\n%s", out)
	}
	for _, want := range []string{"OFFLINE = 0", "ONLINE = 1", "AWAY = 2", "IN_GAME = 3"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing enum entry %q", want)
		}
	}
}

func TestGenerateMessageClassShell(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Player",
			Fields: []*ast.Field{
				{FieldType: "string", Name: "username", Number: 1},
				{FieldType: "int32", Name: "level", Number: 2},
				{FieldType: "string", Name: "inventory", Number: 5, Repeated: true},
			},
			NestedMessages: []*ast.Message{{
				Name: "Position",
				Fields: []*ast.Field{
					{FieldType: "float", Name: "x", Number: 1},
				},
			}},
		}},
	}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	player := findFile(files, "ExamplePlayer")
	if player == nil {
		t.Fatalf("missing ExamplePlayer; got %v", classNames(files))
	}
	position := findFile(files, "ExamplePlayerPosition")
	if position == nil {
		t.Fatalf("missing ExamplePlayerPosition sibling; got %v", classNames(files))
	}

	playerOut := mustSource(t, *player)
	for _, want := range []string{
		"class_name ExamplePlayer",
		"extends ProtoMessage",
		`var _username: String = ""`,
		"var _level: int = 0",
		"var _inventory: Array[String] = []",
		"func set_username(value: String) -> void:",
		"func get_username() -> String:",
		"func add_inventory(value: String) -> void:",
	} {
		if !strings.Contains(playerOut, want) {
			t.Errorf("ExamplePlayer missing fragment %q", want)
		}
	}
	if strings.Contains(playerOut, "class Position extends") {
		t.Errorf("ExamplePlayer should not embed Position as a nested class:\n%s", playerOut)
	}

	positionOut := mustSource(t, *position)
	for _, want := range []string{
		"class_name ExamplePlayerPosition",
		"extends ProtoMessage",
		"var _x: float = 0.0",
	} {
		if !strings.Contains(positionOut, want) {
			t.Errorf("ExamplePlayerPosition missing fragment %q", want)
		}
	}
}

func TestGenerateAccessorBodies(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Enums: []*ast.Enum{{
			Name: "PlayerStatus",
			Values: []*ast.EnumValue{
				{Name: "OFFLINE", Number: 0},
				{Name: "ONLINE", Number: 1},
			},
		}},
		Messages: []*ast.Message{{
			Name: "Player",
			Fields: []*ast.Field{
				{FieldType: "string", Name: "username", Number: 1},
				{FieldType: "PlayerStatus", Name: "status", Number: 2},
				{FieldType: "Position", Name: "position", Number: 3},
				{FieldType: "string", Name: "inventory", Number: 4, Repeated: true},
			},
			Maps: []*ast.MapField{{
				Name:      "stats",
				KeyType:   "string",
				ValueType: "int32",
				Number:    5,
			}},
			Oneofs: []*ast.Oneof{{
				Name: "contact",
				Fields: []*ast.Field{
					{FieldType: "string", Name: "email", Number: 6},
				},
			}},
			NestedMessages: []*ast.Message{{
				Name: "Position",
				Fields: []*ast.Field{
					{FieldType: "float", Name: "x", Number: 1},
				},
			}},
		}, {
			Name: "GameState",
			Fields: []*ast.Field{
				{FieldType: "Player", Name: "players", Number: 1, Repeated: true},
			},
		}},
	}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	player := findFile(files, "ExamplePlayer")
	if player == nil {
		t.Fatalf("missing ExamplePlayer; got %v", classNames(files))
	}
	out := mustSource(t, *player)
	for _, want := range []string{
		"func set_username(value: String) -> void:\n\t_username = value",
		"func get_username() -> String:\n\treturn _username",
		"var _status: ExamplePlayerStatus.PlayerStatus = 0 as ExamplePlayerStatus.PlayerStatus",
		"func set_status(value: ExamplePlayerStatus.PlayerStatus) -> void:\n\t_status = value",
		"func get_status() -> ExamplePlayerStatus.PlayerStatus:\n\treturn _status",
		"func new_position() -> ExamplePlayerPosition:\n\t_position = ExamplePlayerPosition.new()\n\treturn _position",
		"func add_inventory(value: String) -> void:\n\t_inventory.append(value)",
		"func add_stats(key: String, value: int) -> void:\n\t_stats[key] = value",
		"func get_stats() -> Dictionary[String, int]:\n\treturn _stats",
		"func _select_contact(next_case: ContactOneOf) -> void:\n\tif _oneof_contact == next_case:\n\t\treturn\n\t_contact_storage = null\n\t_oneof_contact = next_case",
		"func set_email(value: String) -> void:\n\t_select_contact(ContactOneOf.EMAIL)\n\t_contact_storage = value",
		"func get_email() -> String:\n\tif _oneof_contact == ContactOneOf.EMAIL and _contact_storage != null:\n\t\treturn _contact_storage\n\treturn \"\"",
		"func has_email() -> bool:\n\treturn _oneof_contact == ContactOneOf.EMAIL",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ExamplePlayer missing fragment:\n%s\n--- output ---\n%s", want, out)
		}
	}

	gameState := findFile(files, "ExampleGameState")
	if gameState == nil {
		t.Fatalf("missing ExampleGameState; got %v", classNames(files))
	}
	gsOut := mustSource(t, *gameState)
	if !strings.Contains(gsOut, "func add_players() -> ExamplePlayer:\n\tvar item: ExamplePlayer = ExamplePlayer.new()\n\t_players.append(item)\n\treturn item") {
		t.Errorf("GameState missing prefixed add_players accessor:\n%s", gsOut)
	}
}

func TestGenerateToBytesScalar(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Position",
			Fields: []*ast.Field{
				{FieldType: "float", Name: "x", Number: 1},
				{FieldType: "float", Name: "y", Number: 2},
				{FieldType: "float", Name: "z", Number: 3},
			},
		}},
	}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f := findFile(files, "ExamplePosition")
	if f == nil {
		t.Fatalf("missing ExamplePosition; got %v", classNames(files))
	}
	out := mustSource(t, *f)
	for _, want := range []string{
		"func to_bytes() -> PackedByteArray:",
		`"""Serialize message to bytes."""`,
		"var result: PackedByteArray = PackedByteArray()",
		"# Field x",
		"if _x != 0.0:",
		"ProtoCoreUtils.append_float_field(result, 13, _x)",
		"# Field z",
		"if _z != 0.0:",
		"ProtoCoreUtils.append_float_field(result, 29, _z)",
		"return result",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("to_bytes scalar output missing fragment %q\n--- full output ---\n%s", want, out)
		}
	}
}

func TestGenerateToBytesStringRepeatedMessageOneofMap(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Player",
			Fields: []*ast.Field{
				{FieldType: "string", Name: "username", Number: 1},
				{FieldType: "Position", Name: "position", Number: 2},
				{FieldType: "string", Name: "inventory", Number: 3, Repeated: true},
			},
			Oneofs: []*ast.Oneof{{
				Name: "contact",
				Fields: []*ast.Field{
					{FieldType: "string", Name: "email", Number: 4},
				},
			}},
			Maps: []*ast.MapField{{
				Name:      "stats",
				KeyType:   "string",
				ValueType: "int32",
				Number:    5,
			}},
			NestedMessages: []*ast.Message{{
				Name: "Position",
				Fields: []*ast.Field{
					{FieldType: "float", Name: "x", Number: 1},
				},
			}},
		}},
	}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f := findFile(files, "ExamplePlayer")
	if f == nil {
		t.Fatalf("missing ExamplePlayer; got %v", classNames(files))
	}
	out := mustSource(t, *f)
	for _, want := range []string{
		"# Field username",
		`if _username != "":`,
		"ProtoCoreUtils.append_string_field(result, 10, _username)",
		"# Field position",
		"if _position != null:",
		"var msg_offset: int = ProtoCoreUtils.begin_length_delimited(result, 18)",
		"_position._to_bytes_into(result)",
		"ProtoCoreUtils.end_length_delimited(result, msg_offset)",
		"# Field inventory (repeated)",
		"for item: String in _inventory:",
		"ProtoCoreUtils.append_string_field(result, 26, item)",
		"# Field email",
		"var arm_value: String = get_email()",
		"ProtoCoreUtils.append_string_field(result, 34, arm_value)",
		"# Map field stats",
		"for key: String in _stats:",
		"var value: int = _stats[key]",
		"var entry_offset: int = ProtoCoreUtils.begin_length_delimited(result, 42)",
		"ProtoCoreUtils.append_string_field(result, 10, key)",
		"ProtoCoreUtils.append_varint_field(result, 16, value)",
		"ProtoCoreUtils.end_length_delimited(result, entry_offset)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("to_bytes complex output missing fragment %q\n--- full output ---\n%s", want, out)
		}
	}
}

func TestGenerateFromBytesScalar(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Position",
			Fields: []*ast.Field{
				{FieldType: "float", Name: "x", Number: 1},
				{FieldType: "float", Name: "y", Number: 2},
				{FieldType: "float", Name: "z", Number: 3},
			},
		}},
	}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f := findFile(files, "ExamplePosition")
	if f == nil {
		t.Fatalf("missing ExamplePosition; got %v", classNames(files))
	}
	out := mustSource(t, *f)
	for _, want := range []string{
		"func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:",
		`"""Deserialize message from bytes."""`,
		"return _from_bytes_range(data, 0, data.size())",
		"func _from_bytes_range(data: PackedByteArray, start: int, end: int) -> ProtoCoreUtils.ProtobufError:",
		"var offset: int = start",
		"while offset < end:",
		"# Read field tag",
		"var tag: int = data[offset]",
		"if tag < 0x80:",
		"if not gdproto_decode_varint(data, offset, end):",
		"return ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND",
		"tag = gdproto_varint_value",
		"offset += gdproto_varint_size",
		"match tag >> 3:",
		"# Field x",
		"if offset + 4 > end:",
		"return ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE",
		"_x = data.decode_float(offset)",
		"offset += 4",
		"# Skip unknown field",
		"match tag & 0x7:",
		"return ProtoCoreUtils.ProtobufError.UNDEFINED_STATE",
		"return ProtoCoreUtils.ProtobufError.NO_ERRORS",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("from_bytes scalar output missing fragment %q\n--- full output ---\n%s", want, out)
		}
	}
}

func TestGenerateFromBytesComplex(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Player",
			Fields: []*ast.Field{
				{FieldType: "string", Name: "username", Number: 1},
				{FieldType: "int32", Name: "level", Number: 2},
				{FieldType: "Position", Name: "position", Number: 3},
				{FieldType: "string", Name: "inventory", Number: 4, Repeated: true},
				{FieldType: "Player", Name: "friends", Number: 5, Repeated: true},
			},
			Maps: []*ast.MapField{{
				Name:      "stats",
				KeyType:   "string",
				ValueType: "int32",
				Number:    6,
			}},
		}, {
			// Sibling target for the Position reference above.
			Name: "Position",
			Fields: []*ast.Field{
				{FieldType: "float", Name: "x", Number: 1},
			},
		}},
	}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f := findFile(files, "ExamplePlayer")
	if f == nil {
		t.Fatalf("missing ExamplePlayer; got %v", classNames(files))
	}
	out := f.Class.ToGDScript(0)
	for _, want := range []string{
		"# Field username",
		"_username = ProtoCoreUtils.decode_string(data, offset, length)",
		"# Field level",
		"if not gdproto_decode_varint(data, offset, end):",
		"raw_byte = gdproto_varint_value",
		"_level = raw_byte",
		"# Field position",
		"_position = ExamplePosition.new()",
		"var msg_result: ProtoCoreUtils.ProtobufError = _position._from_bytes_range(data, offset, offset + length)",
		"if msg_result != ProtoCoreUtils.ProtobufError.NO_ERRORS:",
		"# Field inventory",
		"_inventory.append(ProtoCoreUtils.decode_string(data, offset, length))",
		"# Field friends",
		"var msg_item: ExamplePlayer = ExamplePlayer.new()",
		"var msg_result: ProtoCoreUtils.ProtobufError = msg_item._from_bytes_range(data, offset, offset + length)",
		"_friends.append(msg_item)",
		"# Map field stats",
		"var entry_offset: int = offset",
		"var entry_end: int = offset + length",
		`var map_key: String = ""`,
		"var map_value: int = 0",
		"match entry_tag >> 3:",
		"# Entry key",
		"map_key = ProtoCoreUtils.decode_string(data, entry_offset, str_len)",
		"# Entry value",
		"if not gdproto_decode_varint(data, entry_offset, entry_end):",
		"raw_byte = gdproto_varint_value",
		"map_value = raw_byte",
		"_stats[map_key] = map_value",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("from_bytes complex output missing fragment %q\n--- full output ---\n%s", want, out)
		}
	}
}

func TestGenerateFromTextFloatSpecialValuesCastIdentifierPosition(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Reading",
			Fields: []*ast.Field{
				{FieldType: "float", Name: "speed", Number: 1},
				{FieldType: "double", Name: "ratio", Number: 2},
			},
		}},
	}
	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	f := findFile(files, "ExampleReading")
	if f == nil {
		t.Fatalf("missing ExampleReading; got %v", classNames(files))
	}
	got := mustSource(t, *f)
	for _, want := range []string{
		`var id_value: String = id_result["value"]`,
		`var id_pos: int = id_result["pos"]`,
		`match id_value:`,
		"float_result = ProtoCoreUtils.NumberParseResult.from_float(\n\t\t\t\t\t\t\t\t\t\tINF,\n\t\t\t\t\t\t\t\t\t\tid_pos\n\t\t\t\t\t\t\t\t)",
		"float_result = ProtoCoreUtils.NumberParseResult.from_float(\n\t\t\t\t\t\t\t\t\t\tNAN,\n\t\t\t\t\t\t\t\t\t\tid_pos\n\t\t\t\t\t\t\t\t)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("float special-value parser should narrow identifier values into typed locals; missing %q\n%s", want, got)
		}
	}
	for _, bad := range []string{
		`match id_result["value"]:`,
		`float_result = ProtoCoreUtils.NumberParseResult.from_float(INF, id_result["pos"])`,
		`float_result = ProtoCoreUtils.NumberParseResult.from_float(NAN, id_result["pos"])`,
		`float_result = ProtoCoreUtils.NumberParseResult.from_float(INF, int(id_result["pos"]))`,
		`float_result = ProtoCoreUtils.NumberParseResult.from_float(NAN, int(id_result["pos"]))`,
	} {
		if strings.Contains(got, bad) {
			t.Fatalf("float special-value parser uses unsafe Variant at a call site: %q\n%s", bad, got)
		}
	}
}

func TestGenerateExampleStrictGDScriptShape(t *testing.T) {
	src, err := os.ReadFile("../../examples/example.proto")
	require.NoError(t, err)
	tokens, err := lexer.Tokenize(string(src), "example.proto")
	require.NoError(t, err)
	file, err := parser.Parse(tokens, "example.proto")
	require.NoError(t, err)
	require.Empty(t, validator.Validate(file, "example.proto"))
	files, err := generator.Generate(file, "example.proto", nil)
	require.NoError(t, err)

	untypedVar := regexp.MustCompile(`(?m)^\s*var\s+[A-Za-z_][A-Za-z0-9_]*\s*=`)
	bareDictionaryVar := regexp.MustCompile(`(?m)^\s*var\s+[A-Za-z_][A-Za-z0-9_]*:\s*Dictionary(\s|$)`)
	untypedForVar := regexp.MustCompile(`(?m)^\s*for\s+[A-Za-z_][A-Za-z0-9_]*\s+in\b`)
	unsafeVariantCast := regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*_result\[[^\]]+\]\s+as\b`)
	for _, f := range files {
		out := mustSource(t, f)
		assert.NotContains(t, out, ":=", "%s contains inferred declaration operator :=\n%s", f.Filename, firstMatchingLine(out, ":="))
		assert.Empty(t, untypedVar.FindString(out), "%s contains untyped local declaration", f.Filename)
		assert.Empty(t, bareDictionaryVar.FindString(out), "%s contains bare Dictionary local declaration", f.Filename)
		assert.Empty(t, untypedForVar.FindString(out), "%s contains untyped for-loop iterator declaration", f.Filename)
		assert.Empty(t, unsafeVariantCast.FindString(out), "%s contains unsafe Variant dictionary cast", f.Filename)
		for _, forbidden := range []string{
			"result.size",
			"result.value",
			"tag_result.size",
			"tag_result.value",
			"length_result.size",
			"length_result.value",
			"entry_tag_result.size",
			"entry_tag_result.value",
			"len_result.size",
			"len_result.value",
		} {
			assert.NotContains(t, out, forbidden, "%s contains unsafe decode dictionary property access", f.Filename)
		}
		for _, forbidden := range []string{
			`int(num_result["value"])`,
			`int(enum_result["value"])`,
		} {
			assert.NotContains(t, out, forbidden, "%s passes Variant dictionary values directly to int()", f.Filename)
		}
	}
}

func TestProtoCoreUtilsStrictShape(t *testing.T) {
	out := generator.GenerateProtoCoreUtilsRaw()
	assert.NotContains(t, out, ":=", "proto_core_utils contains inferred declaration operator :=\n%s", firstMatchingLine(out, ":="))
	untypedVar := regexp.MustCompile(`(?m)^\s*var\s+[A-Za-z_][A-Za-z0-9_]*\s*=`)
	assert.Empty(t, untypedVar.FindString(out), "proto_core_utils contains untyped local declaration")
	untypedForVar := regexp.MustCompile(`(?m)^\s*for\s+[A-Za-z_][A-Za-z0-9_]*\s+in\b`)
	assert.Empty(t, untypedForVar.FindString(out), "proto_core_utils contains untyped for-loop iterator declaration")
	bareDictionaryReturn := regexp.MustCompile(`(?m)->\s*Dictionary:`)
	assert.Empty(t, bareDictionaryReturn.FindString(out), "proto_core_utils contains bare Dictionary return type")
	discardedPackedByteArrayMutation := regexp.MustCompile(`(?m)^\s*result\.(append|resize)\(`)
	assert.Empty(t, discardedPackedByteArrayMutation.FindString(out), "proto_core_utils discards PackedByteArray mutation return value")
}

func TestGenerateFromTextBytesUsesTypedLocalWithoutUnsafeCast(t *testing.T) {
	t.Run("single bytes field uses typed local", func(t *testing.T) {
		const source = `syntax = "proto3";
message Packet {
  bytes payload = 1;
}
`
		files := generateFromSource(t, source, "packet.proto")
		packet := findFile(files, "PacketPacket")
		require.NotNil(t, packet, "missing PacketPacket; got %v", classNames(files))
		got := mustSource(t, *packet)

		assert.Contains(t, got, "var text_value: String = str_result[\"value\"]\n\t\t\t\t_payload = text_value.to_utf8_buffer()")
		assert.NotContains(t, got, "as String")
	})

	t.Run("multiple bytes emission sites allocate unique local names", func(t *testing.T) {
		const source = `syntax = "proto3";
message MultiPacket {
  bytes first_payload = 1;
  optional bytes second_payload = 2;
  oneof body {
    bytes third_payload = 3;
    string label = 4;
  }
}
`
		files := generateFromSource(t, source, "packet.proto")
		packet := findFile(files, "PacketMultiPacket")
		require.NotNil(t, packet, "missing PacketMultiPacket; got %v", classNames(files))
		got := mustSource(t, *packet)

		assert.Contains(t, got, "var text_value: String = str_result[\"value\"]\n\t\t\t\t_first_payload = text_value.to_utf8_buffer()")
		assert.Contains(t, got, "var text_value_2: String = str_result[\"value\"]\n\t\t\t\t_second_payload = text_value_2.to_utf8_buffer()")
		assert.Contains(t, got, "var text_value_3: String = str_result[\"value\"]\n\t\t\t\t_body_storage = text_value_3.to_utf8_buffer()")
		assert.NotContains(t, got, "as String")
	})

	t.Run("local allocation avoids collisions with class declaration namespace", func(t *testing.T) {
		const source = `syntax = "proto3";
message CollidingPacket {
  enum text_value {
    TEXT_VALUE_UNSPECIFIED = 0;
  }
  bytes payload = 1;
}
`
		files := generateFromSource(t, source, "packet.proto")
		packet := findFile(files, "PacketCollidingPacket")
		require.NotNil(t, packet, "missing PacketCollidingPacket; got %v", classNames(files))
		got := mustSource(t, *packet)

		assert.Contains(t, got, "var text_value_2: String = str_result[\"value\"]\n\t\t\t\t_payload = text_value_2.to_utf8_buffer()")
		assert.NotContains(t, got, "var text_value: String")
		assert.NotContains(t, got, "as String")
	})
}

func firstMatchingLine(src, needle string) string {
	for _, line := range strings.Split(src, "\n") {
		if strings.Contains(line, needle) {
			return line
		}
	}
	return ""
}

func TestEnumFieldWireTypeIsVarint(t *testing.T) {
	src := `syntax = "proto3";
enum Platform {
	PLATFORM_UNSPECIFIED = 0;
	PLATFORM_DESKTOP = 1;
}
message Hello {
	string token = 1;
	Platform platform = 2;
}`
	tokens, err := lexer.Tokenize(src, "hello.proto")
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.Parse(tokens, "hello.proto")
	if err != nil {
		t.Fatal(err)
	}
	if errs := validator.Validate(file, "hello.proto"); len(errs) != 0 {
		t.Fatalf("validation: %+v", errs)
	}
	files, err := generator.Generate(file, "hello.proto", nil)
	if err != nil {
		t.Fatal(err)
	}
	f := findFile(files, "HelloHello")
	if f == nil {
		t.Fatalf("missing HelloHello; got %v", classNames(files))
	}
	out := mustSource(t, *f)
	// Field 2 with wire type 0 (varint) → tag = (2 << 3) | 0 = 16.
	if !strings.Contains(out, "ProtoCoreUtils.append_varint_field(result, 16, _platform)") {
		t.Errorf("expected append_varint_field(result, 16, _platform) for enum field 2; output:\n%s", out)
	}
	if strings.Contains(out, ", 18, _platform") {
		t.Errorf("enum field is using length-delimited wire type 2 (tag 18); should be varint (tag 16)")
	}
}

func TestGenerateImportedMessageUsesPrefixedClassName(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Uses",
			Fields: []*ast.Field{{
				FieldType:    "Shared",
				FullTypePath: "Shared",
				SourceFile:   "common.proto",
				Name:         "shared",
				Number:       1,
			}},
		}},
	}
	imported := &ast.ProtoFile{
		Syntax:   "proto3",
		Messages: []*ast.Message{{Name: "Shared"}},
	}

	files, err := generator.Generate(file, "main.proto", []generator.FileEntry{
		{File: imported, Filename: "common.proto"},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := findFile(files, "MainUses")
	if f == nil {
		t.Fatalf("missing MainUses; got %v", classNames(files))
	}
	got := mustSource(t, *f)
	if !strings.Contains(got, "var _shared: CommonShared = null") {
		t.Fatalf("missing imported prefixed class type:\n%s", got)
	}
	if !strings.Contains(got, "_shared = CommonShared.new()") {
		t.Fatalf("missing imported prefixed constructor:\n%s", got)
	}
	if strings.Contains(got, "_shared = Shared.new()") {
		t.Fatalf("from_text uses unqualified Shared.new():\n%s", got)
	}
}

func TestGenerateImportedEnumFieldEmitsHelpers(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Uses",
			Fields: []*ast.Field{{
				FieldType:    "Color",
				FullTypePath: "shared.Color",
				SourceFile:   "shared.proto",
				IsEnum:       true,
				Name:         "color",
				Number:       1,
				EnumValues: []*ast.EnumValue{
					{Name: "COLOR_UNSPECIFIED", Number: 0},
					{Name: "RED", Number: 1},
					{Name: "BLUE", Number: 2},
				},
			}},
		}},
	}
	imported := &ast.ProtoFile{
		Syntax:  "proto3",
		Package: "shared",
		Enums: []*ast.Enum{{
			Name: "Color",
			Values: []*ast.EnumValue{
				{Name: "COLOR_UNSPECIFIED", Number: 0},
				{Name: "RED", Number: 1},
				{Name: "BLUE", Number: 2},
			},
		}},
	}

	files, err := generator.Generate(file, "main.proto", []generator.FileEntry{
		{File: imported, Filename: "shared.proto"},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := findFile(files, "MainUses")
	if f == nil {
		t.Fatalf("missing MainUses; got %v", classNames(files))
	}
	got := mustSource(t, *f)
	if !strings.Contains(got, "_get_enum_name_color") {
		t.Fatalf("missing _get_enum_name_color helper:\n%s", got)
	}
	if !strings.Contains(got, "_parse_enum_value_color") {
		t.Fatalf("missing _parse_enum_value_color helper:\n%s", got)
	}
	if !strings.Contains(got, `"RED"`) || !strings.Contains(got, `"BLUE"`) {
		t.Fatalf("imported enum values missing from helpers:\n%s", got)
	}
	// Imported enum is referenced as the wrapper class for that imported
	// file, qualified with the inner enum name: prefix from "shared.proto"
	// -> "Shared", concatenated with the type path "shared.Color" -> "Color"
	// => "SharedColor"; the enum inside that wrapper is "Color", giving
	// "SharedColor.Color.<VALUE>".
	if !strings.Contains(got, "SharedColor.Color.RED") {
		t.Fatalf("imported enum match patterns are not qualified by their wrapper class and inner enum:\n%s", got)
	}
	if strings.Contains(got, "\tColor.RED") || strings.Contains(got, " Color.RED") {
		t.Fatalf("unqualified Color.RED reference would not parse in GDScript:\n%s", got)
	}
}

func TestGenerateMapEnumUsesVarintPaths(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Enums: []*ast.Enum{{
			Name: "Color",
			Values: []*ast.EnumValue{
				{Name: "COLOR_UNSPECIFIED", Number: 0},
				{Name: "RED", Number: 1},
			},
		}},
		Messages: []*ast.Message{{
			Name: "Uses",
			Maps: []*ast.MapField{{
				Name:        "colors",
				KeyType:     "string",
				ValueType:   "Color",
				ValueIsEnum: true,
				Number:      1,
			}},
		}},
	}

	files, err := generator.Generate(file, "map_enum.proto", nil)
	if err != nil {
		t.Fatal(err)
	}
	f := findFile(files, "MapEnumUses")
	if f == nil {
		t.Fatalf("missing MapEnumUses; got %v", classNames(files))
	}
	got := mustSource(t, *f)
	if !strings.Contains(got, "ProtoCoreUtils.append_varint_field(result, 16, value)") {
		t.Fatalf("missing enum varint serialization path:\n%s", got)
	}
	if strings.Contains(got, "value.to_bytes()") {
		t.Fatalf("map enum value incorrectly serialized as message:\n%s", got)
	}
	if !strings.Contains(got, "map_value = raw_byte as MapEnumColor.Color") {
		t.Fatalf("missing enum varint deserialization path:\n%s", got)
	}
}

func TestGenerateMessageEnumNameCollisionDoesNotUseEnumPaths(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{
			{
				Name: "A",
				NestedEnums: []*ast.Enum{{
					Name: "Status",
					Values: []*ast.EnumValue{
						{Name: "STATUS_UNSPECIFIED", Number: 0},
					},
				}},
			},
			{
				Name:           "B",
				NestedMessages: []*ast.Message{{Name: "Status"}},
				Fields: []*ast.Field{{
					FieldType:    "Status",
					FullTypePath: "B.Status",
					Name:         "status",
					Number:       1,
				}},
			},
		},
	}

	files, err := generator.Generate(file, "collision.proto", nil)
	if err != nil {
		t.Fatal(err)
	}
	f := findFile(files, "CollisionB")
	if f == nil {
		t.Fatalf("missing CollisionB; got %v", classNames(files))
	}
	got := mustSource(t, *f)
	if !strings.Contains(got, "var _status: CollisionBStatus = null") {
		t.Fatalf("message field should default to null with prefixed type:\n%s", got)
	}
	if !strings.Contains(got, "func new_status() -> CollisionBStatus:") {
		t.Fatalf("message field should use new_ accessor with prefixed type:\n%s", got)
	}
	if strings.Contains(got, "func set_status(value: CollisionBStatus) -> void:") {
		t.Fatalf("message field incorrectly treated as enum/scalar:\n%s", got)
	}
	if strings.Contains(got, "append_varint_field(result, 8, _status)") || strings.Contains(got, "encode_varint(_status)") {
		t.Fatalf("message field incorrectly serialized as enum varint:\n%s", got)
	}
}

func TestGenerateExampleGoldenDirectory(t *testing.T) {
	src, err := os.ReadFile("../../examples/example.proto")
	if err != nil {
		t.Fatalf("read example.proto: %v", err)
	}
	tokens, err := lexer.Tokenize(string(src), "example.proto")
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	file, err := parser.Parse(tokens, "example.proto")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if errs := validator.Validate(file, "example.proto"); len(errs) != 0 {
		t.Fatalf("validation errors: %+v", errs)
	}

	files, err := generator.Generate(file, "example.proto", nil)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}

	goldenDir := "../../examples/golden"
	seen := map[string]bool{}
	for _, f := range files {
		seen[f.Filename] = true
		path := filepath.Join(goldenDir, f.Filename)
		got, sourceErr := f.Source()
		if sourceErr != nil {
			t.Errorf("source for %s: %v", f.Filename, sourceErr)
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("missing golden for %s: %v\n--- got ---\n%s", f.Filename, err, got)
			continue
		}
		if got == string(want) {
			continue
		}
		gotLines := strings.Split(got, "\n")
		wantLines := strings.Split(string(want), "\n")
		for i := 0; i < len(gotLines) && i < len(wantLines); i++ {
			if gotLines[i] != wantLines[i] {
				t.Errorf("%s first diff at line %d:\n  got:  %q\n  want: %q",
					f.Filename, i+1, gotLines[i], wantLines[i])
				break
			}
		}
		if len(gotLines) != len(wantLines) {
			t.Errorf("%s line count mismatch: got %d, want %d", f.Filename, len(gotLines), len(wantLines))
		}
	}
	entries, err := os.ReadDir(goldenDir)
	if err != nil {
		t.Fatalf("read golden dir: %v", err)
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		if !seen[ent.Name()] {
			t.Errorf("golden file not produced: %s", ent.Name())
		}
	}
}

func TestProtoCoreUtilsGolden(t *testing.T) {
	got := generator.GenerateProtoCoreUtilsRaw()
	wantBytes, err := os.ReadFile("../../examples/proto_core_utils_golden.gd")
	if err != nil {
		t.Fatalf("read proto_core_utils_golden.gd: %v", err)
	}
	want := string(wantBytes)
	if got == want {
		return
	}
	gotLines := strings.Split(got, "\n")
	wantLines := strings.Split(want, "\n")
	for i := 0; i < len(gotLines) && i < len(wantLines); i++ {
		if gotLines[i] != wantLines[i] {
			t.Errorf("first diff at line %d:\n  got:  %q\n  want: %q", i+1, gotLines[i], wantLines[i])
			break
		}
	}
	if len(gotLines) != len(wantLines) {
		t.Errorf("line counts: got %d, want %d", len(gotLines), len(wantLines))
	}
}

func TestGenerateDetectsWithinFileClassNameCollision(t *testing.T) {
	src := `syntax = "proto3";
message FooBar { int32 a = 1; }
message Foo { message Bar { int32 b = 1; } }
`
	tokens, err := lexer.Tokenize(src, "collide.proto")
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.Parse(tokens, "collide.proto")
	if err != nil {
		t.Fatal(err)
	}

	_, err = generator.Generate(file, "collide.proto", nil)
	if err == nil {
		t.Fatal("expected collision error")
	}
	msg := err.Error()
	for _, want := range []string{"class name collision", "FooBar", "Foo.Bar", "CollideFooBar"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q: %s", want, msg)
		}
	}
}

func TestGenerateDetectsEnumMessageClassNameCollision(t *testing.T) {
	src := `syntax = "proto3";
enum Status { OK = 0; }
message Status { int32 a = 1; }
`
	tokens, err := lexer.Tokenize(src, "collide_enum.proto")
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.Parse(tokens, "collide_enum.proto")
	if err != nil {
		t.Fatal(err)
	}

	_, err = generator.Generate(file, "collide_enum.proto", nil)
	if err == nil {
		t.Fatal("expected collision error")
	}
	if !strings.Contains(err.Error(), "class name collision") {
		t.Errorf("missing collision marker: %s", err.Error())
	}
}

// TestGenerateUnresolvedCrossFileTypeIsError covers the defensive path in
// renderedType: a field with SourceFile set to a file that was never threaded
// through Generate's imports must surface an explicit error rather than
// silently emitting a guessed class name.
func TestGenerateUnresolvedCrossFileTypeIsError(t *testing.T) {
	file := &ast.ProtoFile{
		Syntax: "proto3",
		Messages: []*ast.Message{{
			Name: "Uses",
			Fields: []*ast.Field{{
				FieldType:    "Stranger",
				FullTypePath: "Stranger",
				SourceFile:   "unknown.proto",
				Name:         "x",
				Number:       1,
			}},
		}},
	}

	_, err := generator.Generate(file, "main.proto", nil)
	if err == nil {
		t.Fatal("expected error from unresolved cross-file reference")
	}
	if !strings.Contains(err.Error(), "no resolver entry") {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(err.Error(), "unknown.proto") {
		t.Fatalf("error missing source filename: %v", err)
	}
}

// generateFromSource lexes, parses, validates and generates source, failing the
// test on any error. It mirrors the full compiler pipeline so that annotation
// passes driven by parser output (such as local enum detection) are exercised.
func generateFromSource(t *testing.T, source, filename string) []generator.GeneratedFile {
	t.Helper()
	tokens, err := lexer.Tokenize(source, filename)
	require.NoError(t, err, "tokenize")
	file, err := parser.Parse(tokens, filename)
	require.NoError(t, err, "parse")
	require.Empty(t, validator.Validate(file, filename), "validate")
	files, err := generator.Generate(file, filename, nil)
	require.NoError(t, err, "generate")
	return files
}

func TestGeneratePackagedUnqualifiedTopLevelEnumField(t *testing.T) {
	const source = `syntax = "proto3";
package game.v1;
enum Team {
  TEAM_UNKNOWN = 0;
  TEAM_RED = 1;
}
message Unit {
  Team team = 1;
}
`
	files := generateFromSource(t, source, "game.proto")
	f := findFile(files, "GameUnit")
	require.NotNil(t, f, "missing GameUnit; got %v", classNames(files))
	got := mustSource(t, *f)

	assert.Contains(t, got, "var _team: GameTeam.Team = 0 as GameTeam.Team",
		"unqualified top-level enum field should default to the zero enum value\n%s", got)
	assert.NotContains(t, got, "var _team: GameTeam.Team = null",
		"unqualified top-level enum field was treated as a message\n%s", got)
	assert.NotContains(t, got, "func new_team()",
		"an enum field must not get a message constructor accessor\n%s", got)
	assert.NotContains(t, got, ".new()",
		"an enum class cannot be instantiated in GDScript\n%s", got)
}

func TestGeneratePackagedQualifiedTopLevelEnumField(t *testing.T) {
	const source = `syntax = "proto3";
package game.v1;
enum Team {
  TEAM_UNKNOWN = 0;
}
message Unit {
  game.v1.Team other = 1;
}
`
	files := generateFromSource(t, source, "game.proto")
	f := findFile(files, "GameUnit")
	require.NotNil(t, f, "missing GameUnit; got %v", classNames(files))
	got := mustSource(t, *f)

	assert.Contains(t, got, "var _other: GameTeam.Team = 0 as GameTeam.Team",
		"fully qualified top-level enum field regressed\n%s", got)
	assert.NotContains(t, got, "func new_other()",
		"an enum field must not get a message constructor accessor\n%s", got)
	assert.NotContains(t, got, ".new()",
		"an enum class cannot be instantiated in GDScript\n%s", got)
}

func TestGeneratePackagedUnqualifiedTopLevelEnumMapValue(t *testing.T) {
	const source = `syntax = "proto3";
package game.v1;
enum Team {
  TEAM_UNKNOWN = 0;
}
message Unit {
  map<string, Team> rosters = 1;
}
`
	files := generateFromSource(t, source, "game.proto")
	f := findFile(files, "GameUnit")
	require.NotNil(t, f, "missing GameUnit; got %v", classNames(files))
	got := mustSource(t, *f)

	assert.Contains(t, got, "ProtoCoreUtils.append_varint_field(result, 16, value)",
		"map value typed as an unqualified top-level enum should serialize as a varint\n%s", got)
	assert.NotContains(t, got, "value.to_bytes()",
		"map value typed as an unqualified top-level enum was treated as a message\n%s", got)
	assert.NotContains(t, got, ".new()",
		"an enum class cannot be instantiated in GDScript\n%s", got)
}

func TestGeneratePackagedUnqualifiedTopLevelEnumOneofField(t *testing.T) {
	const source = `syntax = "proto3";
package game.v1;
enum Team {
  TEAM_UNKNOWN = 0;
}
message Unit {
  oneof pick {
    Team favorite = 1;
  }
}
`
	files := generateFromSource(t, source, "game.proto")
	f := findFile(files, "GameUnit")
	require.NotNil(t, f, "missing GameUnit; got %v", classNames(files))
	got := mustSource(t, *f)

	assert.Contains(t, got, "var _pick_storage: Variant = null",
		"oneof group should emit a single Variant storage slot\n%s", got)
	assert.NotContains(t, got, "var _favorite:",
		"oneof arm must not declare a per-arm backing variable\n%s", got)
	assert.Contains(t, got, "func set_favorite(value: GameTeam.Team) -> void:",
		"oneof enum field setter must take the resolved enum type\n%s", got)
	assert.Contains(t, got, "return 0 as GameTeam.Team",
		"oneof field typed as an unqualified top-level enum should default to the zero enum value\n%s", got)
	assert.NotContains(t, got, "func new_favorite()",
		"an enum field must not get a message constructor accessor\n%s", got)
	assert.NotContains(t, got, ".new()",
		"an enum class cannot be instantiated in GDScript\n%s", got)
}

func TestGeneratePackagedUnqualifiedNestedEnumField(t *testing.T) {
	const source = `syntax = "proto3";
package game.v1;
message Unit {
  enum Stance {
    STANCE_UNKNOWN = 0;
  }
  Stance stance = 1;
}
`
	files := generateFromSource(t, source, "game.proto")
	f := findFile(files, "GameUnit")
	require.NotNil(t, f, "missing GameUnit; got %v", classNames(files))
	got := mustSource(t, *f)

	assert.Contains(t, got, "var _stance: Stance = 0 as Stance",
		"nested enum referenced from its declaring message should resolve innermost-first\n%s", got)
	assert.NotContains(t, got, "func new_stance()",
		"an enum field must not get a message constructor accessor\n%s", got)
	assert.NotContains(t, got, ".new()",
		"an enum class cannot be instantiated in GDScript\n%s", got)
}

func TestOneofEnumIsEmittedBeforeFieldVars(t *testing.T) {
	const source = `syntax = "proto3";
message Contact {
	int32 id = 1;
	oneof channel {
		string email = 2;
		string phone = 3;
	}
}
`
	files := generateFromSource(t, source, "contact.proto")
	f := findFile(files, "ContactContact")
	require.NotNil(t, f, "missing ContactContact; got %v", classNames(files))
	got := mustSource(t, *f)

	enumAt := strings.Index(got, "enum ChannelOneOf")
	varAt := strings.Index(got, "var _id:")
	require.NotEqual(t, -1, enumAt, "missing the oneof enum\n%s", got)
	require.NotEqual(t, -1, varAt, "missing the id field\n%s", got)
	assert.Less(t, enumAt, varAt,
		"oneof enum must precede field vars for gdkit slot order\n%s", got)
}

func TestGeneratedFilesOpenWithGdkitSuppressionDirective(t *testing.T) {
	source := `syntax = "proto3";
enum Status { UNKNOWN = 0; }
message Thing { int32 id = 1; }`
	tokens, err := lexer.Tokenize(source, "thing.proto")
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	file, err := parser.Parse(tokens, "thing.proto")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	files, err := generator.Generate(file, "thing.proto", nil)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("want generated files, got none")
	}

	for _, f := range files {
		lines := strings.Split(mustSource(t, f), "\n")
		if lines[0] != "# gdkit:disable = max-returns, max-public-methods, max-file-lines" {
			t.Errorf("%s line 1 = %q, want the gdkit:disable directive", f.Filename, lines[0])
		}
		if !strings.HasPrefix(lines[1], "class_name ") {
			t.Errorf("%s line 2 = %q, want the class_name directive", f.Filename, lines[1])
		}
	}
}

func TestOptionalScalarPresence(t *testing.T) {
	tokens, err := lexer.Tokenize(`syntax = "proto3";
message Value { optional int32 pivot_row = 1; int32 ordinary = 2; }`, "optional.proto")
	require.NoError(t, err)
	file, err := parser.Parse(tokens, "optional.proto")
	require.NoError(t, err)
	files, err := generator.Generate(file, "optional.proto", nil)
	require.NoError(t, err)
	source := mustSource(t, *findFile(files, "OptionalValue"))
	for _, want := range []string{"func has_pivot_row() -> bool:", "func clear_pivot_row() -> void:", "_has_pivot_row = true", "if _has_pivot_row:", "if _ordinary != 0:"} {
		assert.Contains(t, source, want)
	}
	assert.NotContains(t, source, "func has_ordinary")
}

func TestOptionalPresenceRejectsNativeMethodCollisions(t *testing.T) {
	for _, name := range []string{"method", "signal", "user_signal", "meta", "connections"} {
		t.Run(name, func(t *testing.T) {
			field := &ast.Field{Name: name, Number: 1, FieldType: "string", Optional: true}
			file := &ast.ProtoFile{Syntax: "proto3", Messages: []*ast.Message{{Name: "Value", Fields: []*ast.Field{field}}}}
			_, err := generator.Generate(file, "native.proto", nil)
			require.ErrorContains(t, err, "has_"+name)
			require.ErrorContains(t, err, "inherited Godot method")
			field.Optional = false
			_, err = generator.Generate(file, "native.proto", nil)
			require.NoError(t, err)
		})
	}
}

func TestGenerateResourceMessageUsesStoragePropertiesAndManglesNativeAccessors(t *testing.T) {
	const source = `syntax = "proto3";
message Stored {
  option (gdproto.resource) = true;
  string name = 1;
  string path = 2;
  optional int32 level = 3;
  repeated string tags = 4;
  map<string, int32> attributes = 5;
  string translation_domain = 8;
  optional bool connections = 9;
  oneof choice {
    int32 count = 6;
    string label = 7;
  }
}
message Plain {
  string name = 1;
}
message Outer {
  message NestedStored {
    option (gdproto.resource) = true;
    int32 value = 1;
  }
}
`

	files := generateFromSource(t, source, "resource.proto")
	stored := findFile(files, "ResourceStored")
	require.NotNil(t, stored, "missing ResourceStored; got %v", classNames(files))
	got := mustSource(t, *stored)
	assert.Contains(t, got, "extends ProtoResourceMessage")
	for _, declaration := range []string{
		`@export_storage var _name: String = ""`,
		`@export_storage var _path: String = ""`,
		"@export_storage var _level: int = 0",
		"@export_storage var _has_level: bool = false",
		"@export_storage var _tags: Array[String] = []",
		"@export_storage var _attributes: Dictionary[String, int] = {}",
		"@export_storage var _choice_storage: Variant = null",
		"@export_storage var _oneof_choice: ChoiceOneOf = ChoiceOneOf.UNSET",
	} {
		assert.Contains(t, got, declaration)
	}
	assert.NotContains(t, got, "var _count:")
	assert.NotContains(t, got, "var _label:")
	for _, method := range []string{
		"func set_name_pb(value: String) -> void:",
		"func get_name_pb() -> String:",
		"func set_path_pb(value: String) -> void:",
		"func get_path_pb() -> String:",
		"func set_translation_domain_pb(value: String) -> void:",
		"func get_translation_domain_pb() -> String:",
		"func has_connections_pb() -> bool:",
	} {
		assert.Contains(t, got, method)
	}
	assert.NotContains(t, got, "func set_name(value: String)")
	assert.NotContains(t, got, "func get_name() -> String")

	plain := findFile(files, "ResourcePlain")
	require.NotNil(t, plain, "missing ResourcePlain; got %v", classNames(files))
	plainSource := mustSource(t, *plain)
	assert.Contains(t, plainSource, "extends ProtoMessage")
	assert.NotContains(t, plainSource, "@export_storage")
	assert.Contains(t, plainSource, "func set_name(value: String) -> void:")

	nested := findFile(files, "ResourceOuterNestedStored")
	require.NotNil(t, nested, "missing nested resource; got %v", classNames(files))
	assert.Contains(t, mustSource(t, *nested), "extends ProtoResourceMessage")
}

func TestGenerateResourceOptionMustBeBoolean(t *testing.T) {
	const source = `syntax = "proto3";
message Stored {
  option (gdproto.resource) = "yes";
}`
	tokens, err := lexer.Tokenize(source, "resource.proto")
	require.NoError(t, err)
	file, err := parser.Parse(tokens, "resource.proto")
	require.NoError(t, err)
	_, err = generator.Generate(file, "resource.proto", nil)
	require.ErrorContains(t, err, "option (gdproto.resource) must be a bool")
}

func TestGenerateResourceAccessorManglingReservesPreferredNames(t *testing.T) {
	const source = `syntax = "proto3";
message Stored {
  option (gdproto.resource) = true;
  string name = 1;
  string name_pb = 2;
}`
	files := generateFromSource(t, source, "resource.proto")
	stored := findFile(files, "ResourceStored")
	require.NotNil(t, stored)
	got := mustSource(t, *stored)
	assert.Contains(t, got, "func set_name_pb2(value: String) -> void:")
	assert.Contains(t, got, "func get_name_pb2() -> String:")
	assert.Contains(t, got, "func set_name_pb(value: String) -> void:")
	assert.Contains(t, got, "func get_name_pb() -> String:")
}

func TestFromBytesEliminatesPerVarintDictionaryAllocation(t *testing.T) {
	t.Run("all varint decode sites use base class instance state without Dictionary locals", func(t *testing.T) {
		const schema = `syntax = "proto3";

enum Mode {
  MODE_UNSPECIFIED = 0;
  MODE_ACTIVE = 1;
}

message Child {
  int64 id = 1;
}

message Everything {
  int32 v_int32 = 1;
  int64 v_int64 = 2;
  uint32 v_uint32 = 3;
  uint64 v_uint64 = 4;
  bool v_bool = 5;
  sint32 v_sint32 = 6;
  sint64 v_sint64 = 7;
  Mode v_enum = 8;
  string v_string = 9;
  bytes v_bytes = 10;
  Child v_child = 11;
  optional int32 opt_int = 12;

  repeated int32 rep_int = 13;
  repeated bool rep_bool = 14;
  repeated sint32 rep_sint32 = 15;
  repeated sint64 rep_sint64 = 16;
  repeated Mode rep_enum = 17;
  repeated string rep_string = 18;
  repeated bytes rep_bytes = 19;
  repeated Child rep_child = 20;

  map<int32, int64> map_varint = 21;
  map<sint64, sint32> map_zigzag = 22;
  map<bool, Mode> map_bool_enum = 23;
  map<string, string> map_string = 24;
  map<int32, bytes> map_bytes = 25;
  map<string, Child> map_message = 26;
  map<int32, bool> map_bool_val = 27;

  oneof choice {
    int64 arm_int = 28;
    bool arm_bool = 29;
    sint64 arm_sint = 30;
    Mode arm_enum = 31;
    string arm_string = 32;
    bytes arm_bytes = 33;
    Child arm_child = 34;
  }
}
`
		files := generateFromSource(t, schema, "everything.proto")
		everything := findFile(files, "EverythingEverything")
		require.NotNil(t, everything)
		rendered := mustSource(t, *everything)

		fromBytesDelegation := extractFunctionBody(t, rendered, "func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:")
		assert.Contains(t, fromBytesDelegation, "\treturn _from_bytes_range(data, 0, data.size())")

		fromBytesBody := extractFunctionBody(t, rendered, "func _from_bytes_range(data: PackedByteArray, start: int, end: int) -> ProtoCoreUtils.ProtobufError:")
		assert.NotContains(t, fromBytesBody, "Dictionary")
		assert.NotContains(t, fromBytesBody, "ProtoCoreUtils.decode_varint(")
		assert.NotContains(t, fromBytesBody, `["value"]`)
		assert.NotContains(t, fromBytesBody, `["size"]`)

		for _, want := range []string{
			"if not gdproto_decode_varint(data, offset, end):\n\t\t\t\treturn ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND",
			"tag = gdproto_varint_value\n\t\t\toffset += gdproto_varint_size",
			"match tag >> 3:",
			"if not gdproto_decode_varint(data, offset, end):\n\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_NOT_FOUND",
			"return ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH",
			"if not gdproto_decode_varint(data, entry_offset, entry_end):",
			"match entry_tag >> 3:",
			"if length < 0 or length > end - offset:\n\t\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH\n\t\t\t\t\t\toffset += length",
			"_v_sint32 = raw_byte >> 1 ^ -(raw_byte & 0x1)",
			"_v_sint64 = ProtoCoreUtils.decode_zigzag64(raw_byte)",
			"_rep_sint32.append(raw_byte >> 1 ^ -(raw_byte & 0x1))",
			"_rep_sint64.append(ProtoCoreUtils.decode_zigzag64(raw_byte))",
			"_rep_enum.append(raw_byte as EverythingMode.Mode)",
			"map_key = ProtoCoreUtils.decode_zigzag64(raw_byte)",
			"map_value = raw_byte >> 1 ^ -(raw_byte & 0x1)",
			"str_len = gdproto_varint_value",
			"byte_len = gdproto_varint_value",
			"msg_len = gdproto_varint_value",
		} {
			assert.Contains(t, fromBytesBody, want)
		}
	})

	t.Run("colliding fields preserve original _<field> storage names while base varint identifiers stay outside _* namespace", func(t *testing.T) {
		const collidingSchema = `syntax = "proto3";
message CollidingOneof {
  bool decode_varint = 1;
  bool gdproto_decode_varint = 2;
  int64 gdproto_varint_value = 3;
  int32 gdproto_varint_size = 4;
  map<string, int64> entries = 5;
  oneof choice {
    int64 varint_value = 6;
    int32 varint_size = 7;
  }
}
`
		files := generateFromSource(t, collidingSchema, "colliding_oneof.proto")
		colliding := findFile(files, "CollidingOneofCollidingOneof")
		require.NotNil(t, colliding)
		rendered := mustSource(t, *colliding)

		assert.Contains(t, rendered, "var _decode_varint: bool = false\n")
		assert.Contains(t, rendered, "var _gdproto_decode_varint: bool = false\n")
		assert.Contains(t, rendered, "var _gdproto_varint_value: int = 0\n")
		assert.Contains(t, rendered, "var _gdproto_varint_size: int = 0\n")

		fromBytesBody := extractFunctionBody(t, rendered, "func _from_bytes_range(data: PackedByteArray, start: int, end: int) -> ProtoCoreUtils.ProtobufError:")
		assert.NotContains(t, fromBytesBody, "Dictionary")
		assert.NotContains(t, fromBytesBody, "ProtoCoreUtils.decode_varint(")
		assert.Contains(t, fromBytesBody, "if not gdproto_decode_varint(data, offset, end):")
		assert.Contains(t, fromBytesBody, "if not gdproto_decode_varint(data, entry_offset, entry_end):")
		assert.Contains(t, fromBytesBody, "_decode_varint = raw_byte != 0")
		assert.Contains(t, fromBytesBody, "_gdproto_decode_varint = raw_byte != 0")
		assert.Contains(t, fromBytesBody, "_gdproto_varint_value = raw_byte")
		assert.Contains(t, fromBytesBody, "_gdproto_varint_size = raw_byte")
		assert.Contains(t, fromBytesBody, "_select_choice(ChoiceOneOf.VARINT_VALUE)\n\t\t\t\t_choice_storage = raw_byte")
		assert.Contains(t, fromBytesBody, "_select_choice(ChoiceOneOf.VARINT_SIZE)\n\t\t\t\t_choice_storage = raw_byte")
	})

	t.Run("ProtoCoreUtils.decode_varint public static remains unchanged for external callers", func(t *testing.T) {
		coreUtils := generator.GenerateProtoCoreUtilsRaw()
		assert.Contains(t, coreUtils, "static func decode_varint(data: PackedByteArray, offset: int) -> Dictionary[String, int]:")
	})
}

func TestFromBytesRangeInPlaceDecodeEliminatesNestedAndMapSlices(t *testing.T) {
	t.Run("nested messages and map entries emit zero slice allocations and zero buffer size checks in range method", func(t *testing.T) {
		const schema = `syntax = "proto3";

enum Mode {
  MODE_UNSPECIFIED = 0;
  MODE_ACTIVE = 1;
}

message Leaf {
  int32 value = 1;
  fixed32 checksum = 2;
}

message Envelope {
  string label = 1;
  fixed64 timestamp = 2;
  Leaf single_leaf = 3;
  repeated Leaf repeated_leaves = 4;
  repeated int32 packed_numbers = 5;
  repeated float packed_floats = 6;
  repeated Mode packed_modes = 7;
  map<string, int32> scalar_map = 8;
  map<int32, fixed64> fixed_map = 9;
  map<string, Mode> enum_map = 10;
  map<string, Leaf> leaf_map = 11;

  oneof payload {
    Leaf oneof_leaf = 12;
    string oneof_note = 13;
  }
}
`
		files := generateFromSource(t, schema, "envelope.proto")
		envelope := findFile(files, "EnvelopeEnvelope")
		require.NotNil(t, envelope)
		rendered := mustSource(t, *envelope)

		publicFromBytes := extractFunctionBody(t, rendered, "func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:")
		assert.Equal(t,
			"func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:\n"+
				"\t\"\"\"Deserialize message from bytes.\"\"\"\n"+
				"\treturn _from_bytes_range(data, 0, data.size())",
			strings.TrimSpace(publicFromBytes),
		)

		rangeBody := extractFunctionBody(t, rendered, "func _from_bytes_range(data: PackedByteArray, start: int, end: int) -> ProtoCoreUtils.ProtobufError:")
		assert.NotContains(t, rangeBody, ".slice(")
		assert.NotContains(t, rangeBody, ".size()")
		assert.NotContains(t, rangeBody, "msg_data")
		assert.NotContains(t, rangeBody, "entry_data")
		assert.NotContains(t, rangeBody, "entry_msg_data")
		assert.NotContains(t, rangeBody, ".from_bytes(")

		for _, want := range []string{
			"var offset: int = start",
			"while offset < end:",
			"if offset + 8 > end:\n\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE",
			"if length < 0 or length > end - offset:\n\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH",
			"_single_leaf._from_bytes_range(\n\t\t\t\t\t\tdata,\n\t\t\t\t\t\toffset,\n\t\t\t\t\t\toffset + length\n\t\t\t\t)",
			"msg_item._from_bytes_range(\n\t\t\t\t\t\tdata,\n\t\t\t\t\t\toffset,\n\t\t\t\t\t\toffset + length\n\t\t\t\t)",
			"if not gdproto_decode_varint(data, offset, end_offset):\n\t\t\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND",
			"if length < 0:\n\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH\n\t\t\t\t\tif length > end - offset:\n\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND",
			"if length < 0:\n\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH\n\t\t\t\t\tif length > end - offset:\n\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE",
			"if offset + 4 > end_offset:\n\t\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE",
			"var entry_offset: int = offset\n\t\t\t\tvar entry_end: int = offset + length",
			"while entry_offset < entry_end:",
			"if entry_offset + 8 > entry_end:\n\t\t\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE",
			"if str_len < 0 or str_len > entry_end - entry_offset:\n\t\t\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH",
			"if msg_len < 0 or msg_len > entry_end - entry_offset:\n\t\t\t\t\t\t\t\treturn ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH",
			"map_value._from_bytes_range(\n\t\t\t\t\t\t\t\t\tdata,\n\t\t\t\t\t\t\t\t\tentry_offset,\n\t\t\t\t\t\t\t\t\tentry_offset + msg_len\n\t\t\t\t\t\t\t)",
		} {
			assert.Contains(t, rangeBody, want)
		}
	})

	t.Run("bytes fields retain owned PackedByteArray slices without intermediate map entry copy", func(t *testing.T) {
		const schema = `syntax = "proto3";

message BytesHolder {
  bytes single_bytes = 1;
  repeated bytes repeated_bytes = 2;
  map<int32, bytes> mapped_bytes = 3;
  oneof choice {
    bytes oneof_bytes = 4;
  }
}
`
		files := generateFromSource(t, schema, "bytes_holder.proto")
		holder := findFile(files, "BytesHolderBytesHolder")
		require.NotNil(t, holder)
		rendered := mustSource(t, *holder)

		rangeBody := extractFunctionBody(t, rendered, "func _from_bytes_range(data: PackedByteArray, start: int, end: int) -> ProtoCoreUtils.ProtobufError:")
		assert.NotContains(t, rangeBody, ".size()")
		assert.NotContains(t, rangeBody, "entry_data")
		assert.Equal(t, 4, strings.Count(rangeBody, "data.slice("))
		assert.Contains(t, rangeBody, "_single_bytes = data.slice(offset, offset + length)")
		assert.Contains(t, rangeBody, "_repeated_bytes.append(data.slice(offset, offset + length))")
		assert.Contains(t, rangeBody, "map_value = data.slice(entry_offset, entry_offset + byte_len)")
		assert.Contains(t, rangeBody, "_choice_storage = data.slice(offset, offset + length)")
	})
}

func TestFromBytesRangeMethodNameCollisionMangling(t *testing.T) {
	t.Run("forward-referenced child with colliding fields mangles child range entry point while parent keeps preferred name", func(t *testing.T) {
		const schema = `syntax = "proto3";

message Parent {
  Child single_child = 1;
  repeated Child repeated_children = 2;
  map<string, Child> mapped_children = 3;
  oneof choice {
    Child oneof_child = 4;
    string label = 5;
  }
}

message Child {
  int32 from_bytes_range = 1;
  string from_bytes_range_2 = 2;
}
`
		files := generateFromSource(t, schema, "range_collision.proto")

		parent := findFile(files, "RangeCollisionParent")
		require.NotNil(t, parent)
		parentSource := mustSource(t, *parent)
		assert.Contains(t, parentSource, "\treturn _from_bytes_range(data, 0, data.size())\n")
		assert.Contains(t, parentSource, "func _from_bytes_range(data: PackedByteArray, start: int, end: int) -> ProtoCoreUtils.ProtobufError:\n")
		assert.Equal(t, 4, strings.Count(parentSource, "._from_bytes_range_3("))
		assert.NotContains(t, parentSource, "._from_bytes_range(")

		child := findFile(files, "RangeCollisionChild")
		require.NotNil(t, child)
		childSource := mustSource(t, *child)
		assert.Contains(t, childSource, "var _from_bytes_range: int = 0\n")
		assert.Contains(t, childSource, "var _from_bytes_range_2: String = \"\"\n")
		assert.Contains(t, childSource, "\treturn _from_bytes_range_3(data, 0, data.size())\n")
		assert.Contains(t, childSource, "func _from_bytes_range_3(\n\t\tdata: PackedByteArray,\n\t\tstart: int,\n\t\tend: int\n) -> ProtoCoreUtils.ProtobufError:\n")
	})

	t.Run("colliding parent calls non-colliding imported child preferred range entry point across separate passes and options", func(t *testing.T) {
		importedFile := mustParseProtoFile(t, `syntax = "proto3";
package shared;

message ImportedPlain {
  int32 score = 1;
}

message ImportedColliding {
  oneof item {
    int32 from_bytes_range = 1;
  }
}
`, "shared.proto")

		mainFile := mustParseProtoFile(t, `syntax = "proto3";
package app;

import "shared.proto";

message Host {
  int32 from_bytes_range = 1;
  shared.ImportedPlain plain_child = 2;
  shared.ImportedColliding colliding_child = 3;
}
`, "app.proto")

		for _, emitTextFormat := range []bool{true, false} {
			options := generator.Options{EmitTextFormat: emitTextFormat}
			standaloneImported, err := generator.GenerateWithOptions(importedFile, "shared.proto", nil, options)
			require.NoError(t, err)
			mainGenerated, err := generator.GenerateWithOptions(
				mainFile,
				"app.proto",
				[]generator.FileEntry{{File: importedFile, Filename: "shared.proto"}},
				options,
			)
			require.NoError(t, err)

			importedPlain := findFile(standaloneImported, "SharedImportedPlain")
			require.NotNil(t, importedPlain)
			assert.Contains(t, mustSource(t, *importedPlain), "func _from_bytes_range(data: PackedByteArray, start: int, end: int)")

			importedColliding := findFile(standaloneImported, "SharedImportedColliding")
			require.NotNil(t, importedColliding)
			assert.Contains(t, mustSource(t, *importedColliding), "func _from_bytes_range_2(\n\t\tdata: PackedByteArray,\n\t\tstart: int,\n\t\tend: int\n) -> ProtoCoreUtils.ProtobufError:")

			host := findFile(mainGenerated, "AppHost")
			require.NotNil(t, host)
			hostSource := mustSource(t, *host)
			assert.Contains(t, hostSource, "func _from_bytes_range_2(\n\t\tdata: PackedByteArray,\n\t\tstart: int,\n\t\tend: int\n) -> ProtoCoreUtils.ProtobufError:")
			assert.Contains(t, hostSource, "_plain_child._from_bytes_range(")
			assert.Contains(t, hostSource, "_colliding_child._from_bytes_range_2(")
		}
	})

	t.Run("nested enums colliding with range parameters and entry_end local mangle cleanly", func(t *testing.T) {
		const schema = `syntax = "proto3";

message NonEmptyShadow {
  enum start {
    START_UNSPECIFIED = 0;
  }
  enum end {
    END_UNSPECIFIED = 0;
  }
  enum entry_end {
    ENTRY_END_UNSPECIFIED = 0;
  }

  int32 ticks = 1;
  map<string, int32> scores = 2;
}

message EmptyShadow {
  enum _data {
    DATA_UNSPECIFIED = 0;
  }
  enum _start {
    EMPTY_START_UNSPECIFIED = 0;
  }
  enum _end {
    EMPTY_END_UNSPECIFIED = 0;
  }
}
`
		files := generateFromSource(t, schema, "shadow_enums.proto")

		nonEmpty := findFile(files, "ShadowEnumsNonEmptyShadow")
		require.NotNil(t, nonEmpty)
		nonEmptySource := mustSource(t, *nonEmpty)
		assert.Contains(t, nonEmptySource, "func _from_bytes_range(\n\t\tdata: PackedByteArray,\n\t\tstart_2: int,\n\t\tend_2: int\n) -> ProtoCoreUtils.ProtobufError:")
		assert.Contains(t, nonEmptySource, "\tvar offset: int = start_2\n\n\twhile offset < end_2:")
		assert.Contains(t, nonEmptySource, "if not gdproto_decode_varint(data, offset, end_2):")
		assert.Contains(t, nonEmptySource, "var entry_end_2: int = offset + length")
		assert.Contains(t, nonEmptySource, "while entry_offset < entry_end_2:")
		assert.Contains(t, nonEmptySource, "if not gdproto_decode_varint(data, entry_offset, entry_end_2):")

		empty := findFile(files, "ShadowEnumsEmptyShadow")
		require.NotNil(t, empty)
		emptySource := mustSource(t, *empty)
		assert.Contains(t, emptySource, "func _from_bytes_range(\n\t\t_data_2: PackedByteArray,\n\t\t_start_2: int,\n\t\t_end_2: int\n) -> ProtoCoreUtils.ProtobufError:")
	})
}

func TestToBytesIntoInPlaceSerializationAndCollisionMangling(t *testing.T) {
	t.Run("forward-referenced child with colliding fields mangles child _to_bytes_into entry point", func(t *testing.T) {
		const schema = `syntax = "proto3";

message Parent {
  Child single_child = 1;
  repeated Child repeated_children = 2;
  map<string, Child> mapped_children = 3;
  oneof choice {
    Child oneof_child = 4;
    string label = 5;
  }
}

message Child {
  int32 to_bytes_into = 1;
  string to_bytes_into_2 = 2;
}
`
		files := generateFromSource(t, schema, "into_collision.proto")

		parent := findFile(files, "IntoCollisionParent")
		require.NotNil(t, parent)
		parentSource := mustSource(t, *parent)
		assert.Contains(t, parentSource, "\t_to_bytes_into(result)\n\treturn result\n")
		assert.Contains(t, parentSource, "func _to_bytes_into(result: PackedByteArray) -> void:\n")
		assert.Equal(t, 4, strings.Count(parentSource, "._to_bytes_into_3(result)"))
		assert.NotContains(t, parentSource, "._to_bytes_into(result)")
		assert.NotContains(t, parentSource, ".to_bytes()")

		child := findFile(files, "IntoCollisionChild")
		require.NotNil(t, child)
		childSource := mustSource(t, *child)
		assert.Contains(t, childSource, "var _to_bytes_into: int = 0\n")
		assert.Contains(t, childSource, "var _to_bytes_into_2: String = \"\"\n")
		assert.Contains(t, childSource, "\t_to_bytes_into_3(result)\n\treturn result\n")
		assert.Contains(t, childSource, "func _to_bytes_into_3(result: PackedByteArray) -> void:\n")
	})

	t.Run("nested enums shadowing result, _result, and msg_offset mangle cleanly", func(t *testing.T) {
		const schema = `syntax = "proto3";

message Leaf {
  enum _result {
    RESULT_UNSPECIFIED = 0;
  }
}

message Host {
  enum result {
    HOST_RESULT_UNSPECIFIED = 0;
  }
  enum msg_offset {
    MSG_OFFSET_UNSPECIFIED = 0;
  }
  Leaf leaf = 1;
}
`
		files := generateFromSource(t, schema, "into_shadow.proto")

		leaf := findFile(files, "IntoShadowLeaf")
		require.NotNil(t, leaf)
		assert.Contains(t, mustSource(t, *leaf), "func _to_bytes_into(_result_2: PackedByteArray) -> void:\n\tpass\n")

		host := findFile(files, "IntoShadowHost")
		require.NotNil(t, host)
		hostSource := mustSource(t, *host)
		assert.Contains(t, hostSource, "var result_2: PackedByteArray = PackedByteArray()\n\t_to_bytes_into(result_2)\n\treturn result_2\n")
		assert.Contains(t, hostSource, "func _to_bytes_into(result_2: PackedByteArray) -> void:\n")
		assert.Contains(t, hostSource, "var msg_offset_2: int = ProtoCoreUtils.begin_length_delimited(result_2, 10)\n\t\t_leaf._to_bytes_into(result_2)\n\t\tProtoCoreUtils.end_length_delimited(result_2, msg_offset_2)\n")
	})
}
