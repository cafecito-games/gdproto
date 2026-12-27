package generator_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cafecito-games/gdparser"
	gdparserast "github.com/cafecito-games/gdparser/ast"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cafecito-games/gdproto/internal/ast"
	"github.com/cafecito-games/gdproto/internal/gdast"
	"github.com/cafecito-games/gdproto/internal/generator"
	"github.com/cafecito-games/gdproto/internal/lexer"
	"github.com/cafecito-games/gdproto/internal/parser"
)

func sampleVarintBaseClassSpecs() []generator.BaseClassMemberSpec {
	return []generator.BaseClassMemberSpec{
		{
			PreferredName: "_varint_value",
			Build: func(names generator.BaseClassNames) gdast.Node {
				return gdast.VarDeclaration{
					Name:         names.Resolve("_varint_value"),
					TypeHint:     "int",
					InitialValue: gdast.Lit(0),
				}
			},
		},
		{
			PreferredName: "_varint_size",
			Build: func(names generator.BaseClassNames) gdast.Node {
				return gdast.VarDeclaration{
					Name:         names.Resolve("_varint_size"),
					TypeHint:     "int",
					InitialValue: gdast.Lit(0),
				}
			},
		},
		{
			PreferredName: "_decode_varint",
			Build: func(names generator.BaseClassNames) gdast.Node {
				return gdast.Function{
					Name: names.Resolve("_decode_varint"),
					Parameters: []gdast.Parameter{
						{Name: "data", TypeHint: "PackedByteArray"},
						{Name: "offset", TypeHint: "int"},
					},
					ReturnType: "bool",
					Body: []gdast.Statement{
						gdast.IfStatement{
							Condition: gdast.Ge(gdast.V("offset"), gdast.Call(gdast.Attr(gdast.V("data"), "size"))),
							Body:      []gdast.Statement{gdast.Ret(gdast.Lit(false))},
						},
						gdast.Assign(names.Resolve("_varint_value"), gdast.RawExpression{Code: "data[offset]"}),
						gdast.Assign(names.Resolve("_varint_size"), gdast.Lit(1)),
						gdast.Ret(gdast.Lit(true)),
					},
				}
			},
		},
	}
}

func mustParseProtoFile(t *testing.T, source, filename string) *ast.ProtoFile {
	t.Helper()
	tokens, err := lexer.Tokenize(source, filename)
	require.NoError(t, err)
	file, err := parser.Parse(tokens, filename)
	require.NoError(t, err)
	return file
}

func TestHasMessages(t *testing.T) {
	emptyFile := mustParseProtoFile(t, `syntax = "proto3";`, "empty.proto")
	enumOnlyFile := mustParseProtoFile(t, `syntax = "proto3";
enum Status {
  STATUS_UNSPECIFIED = 0;
}`, "enum_only.proto")
	messageFile := mustParseProtoFile(t, `syntax = "proto3";
message Ping {}`, "ping.proto")

	assert.False(t, generator.HasMessages())
	assert.False(t, generator.HasMessages(nil))
	assert.False(t, generator.HasMessages(emptyFile, enumOnlyFile))
	assert.True(t, generator.HasMessages(emptyFile, enumOnlyFile, messageFile))
}

func TestGenerateRuntimeBaseClassesDefaultVarintStateAndMangling(t *testing.T) {
	t.Run("default runtime base classes emit invariant varint state across non-colliding and colliding schemas", func(t *testing.T) {
		pingFile := mustParseProtoFile(t, `syntax = "proto3";
message Ping {
  int32 count = 1;
}`, "ping.proto")
		pingEntries := []generator.FileEntry{{File: pingFile, Filename: "ping.proto"}}

		baseClasses, err := generator.GenerateRuntimeBaseClasses(pingEntries)
		require.NoError(t, err)
		require.Len(t, baseClasses, 2)

		hostileFile := mustParseProtoFile(t, `syntax = "proto3";
message Sample {
  int64 varint_value = 1;
  int32 varint_size = 2;
  bool decode_varint = 3;
  int64 gdproto_varint_value = 4;
  int64 gdproto_varint_value_2 = 5;
  int32 gdproto_varint_size = 6;
  bool gdproto_decode_varint = 7;
  map<string, int32> gdproto_varint_map = 8;
}`, "sample.proto")
		hostileEntries := []generator.FileEntry{{File: hostileFile, Filename: "sample.proto"}}

		hostileBaseClasses, err := generator.GenerateRuntimeBaseClasses(hostileEntries)
		require.NoError(t, err)
		require.Len(t, hostileBaseClasses, 2)

		protoMessage := baseClasses[0]
		assert.Equal(t, generator.ProtoMessageFilename, protoMessage.Filename)
		assert.Equal(t, generator.ProtoMessageClassName, protoMessage.ClassName)
		require.NotNil(t, protoMessage.Class)
		protoMessageSource := mustSource(t, protoMessage)
		assert.Equal(t, protoMessageSource, mustSource(t, hostileBaseClasses[0]),
			"ProtoMessage must remain byte-identical across separate generation requests")
		assert.Contains(t, protoMessageSource, "class_name ProtoMessage\n")
		assert.Contains(t, protoMessageSource, "extends RefCounted\n")

		protoResourceMessage := baseClasses[1]
		assert.Equal(t, generator.ProtoResourceMessageFilename, protoResourceMessage.Filename)
		assert.Equal(t, generator.ProtoResourceMessageClassName, protoResourceMessage.ClassName)
		require.NotNil(t, protoResourceMessage.Class)
		protoResourceSource := mustSource(t, protoResourceMessage)
		assert.Equal(t, protoResourceSource, mustSource(t, hostileBaseClasses[1]),
			"ProtoResourceMessage must remain byte-identical across separate generation requests")
		assert.Contains(t, protoResourceSource, "class_name ProtoResourceMessage\n")
		assert.Contains(t, protoResourceSource, "extends Resource\n")

		for _, source := range []string{protoMessageSource, protoResourceSource} {
			assert.Contains(t, source, "var gdproto_varint_value: int = 0\n")
			assert.Contains(t, source, "var gdproto_varint_size: int = 0\n")
			assert.Contains(t, source, "func gdproto_decode_varint(data: PackedByteArray, offset: int, limit: int) -> bool:\n")
			assert.Contains(t, source, "if offset >= limit:\n")
			assert.Contains(t, source, "if first_byte < 0x80:\n")
			assert.Contains(t, source, "if second_byte < 0x80:\n")
			assert.Contains(t, source, "while cursor < limit:\n")
			assert.NotContains(t, source, ".size()")
			assert.Contains(t, source, "result |= (current_byte & 0x7f) << shift\n")
			assert.Contains(t, source, "if shift > 63:\n")
			assert.Contains(t, source, "\tgdproto_varint_value = 0\n\tgdproto_varint_size = -1\n\treturn false\n")
			assert.NotContains(t, source, "@export")
		}

		files, err := generator.Generate(hostileFile, "sample.proto", nil)
		require.NoError(t, err)
		sample := findFile(files, "SampleSample")
		require.NotNil(t, sample)
		sampleSource := mustSource(t, *sample)
		for _, want := range []string{
			"var _varint_value: int = 0\n",
			"var _varint_size: int = 0\n",
			"var _decode_varint: bool = false\n",
			"var _gdproto_varint_value: int = 0\n",
			"var _gdproto_varint_value_2: int = 0\n",
			"var _gdproto_varint_size: int = 0\n",
			"var _gdproto_decode_varint: bool = false\n",
			"func set_gdproto_varint_value(value: int) -> void:\n\t_gdproto_varint_value = value",
			"func get_gdproto_varint_value() -> int:\n\treturn _gdproto_varint_value",
			"if tag < 0x80:\n",
			"if not gdproto_decode_varint(data, offset, end):",
			"tag = gdproto_varint_value",
			"offset += gdproto_varint_size",
			"raw_byte = gdproto_varint_value",
			"_varint_value = raw_byte",
			"_gdproto_varint_value = raw_byte",
			"_gdproto_varint_size = raw_byte",
			"_gdproto_decode_varint = raw_byte != 0",
		} {
			assert.Contains(t, sampleSource, want)
		}
		assert.NotContains(t, sampleSource, "var gdproto_varint_value:")
		assert.NotContains(t, sampleSource, "var gdproto_varint_size:")
		assert.NotContains(t, sampleSource, "func gdproto_decode_varint(")
	})

	t.Run("nested enum colliding with fixed runtime base class member fails closed", func(t *testing.T) {
		file := mustParseProtoFile(t, `syntax = "proto3";
message Broken {
  enum gdproto_varint_value {
    ZERO = 0;
  }
}`, "broken.proto")
		_, err := generator.Generate(file, "broken.proto", nil)
		require.ErrorContains(t, err, `gdproto_varint_value`)
		require.ErrorContains(t, err, "reserved runtime base-class member")
	})

	t.Run("custom fixed spec colliding with field map or legacy resource oneof property fails closed", func(t *testing.T) {
		for _, testCase := range []struct {
			name          string
			schema        string
			fixedSpecName string
		}{
			{
				name: "regular_field",
				schema: `syntax = "proto3";
message Broken { int32 token = 1; }`,
				fixedSpecName: "_token",
			},
			{
				name: "map_field",
				schema: `syntax = "proto3";
message Broken { map<string, int32> weights = 1; }`,
				fixedSpecName: "_weights",
			},
			{
				name: "resource_legacy_oneof_arm",
				schema: `syntax = "proto3";
message Broken {
  option (gdproto.resource) = true;
  oneof choice { string label = 1; }
}`,
				fixedSpecName: "_label",
			},
			{
				name: "accessor_method",
				schema: `syntax = "proto3";
message Broken { int32 token = 1; }`,
				fixedSpecName: "get_token",
			},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				file := mustParseProtoFile(t, testCase.schema, "broken.proto")
				_, _, err := generator.GenerateWithBaseClassSpecs(
					file,
					"broken.proto",
					nil,
					generator.DefaultOptions(),
					[]generator.BaseClassMemberSpec{{
						PreferredName: testCase.fixedSpecName,
						Fixed:         true,
					}},
				)
				require.ErrorContains(t, err, "reserved runtime base-class member")
			})
		}
	})

	t.Run("empty explicit specs emit empty base class shells", func(t *testing.T) {
		file := mustParseProtoFile(t, `syntax = "proto3";
message Ping {}`, "ping.proto")
		baseClasses, err := generator.GenerateRuntimeBaseClassesWithSpecs(
			[]generator.FileEntry{{File: file, Filename: "ping.proto"}},
			nil,
		)
		require.NoError(t, err)
		require.Len(t, baseClasses, 2)
		for _, baseClass := range baseClasses {
			source := mustSource(t, baseClass)
			assert.NotContains(t, source, "var ")
			assert.NotContains(t, source, "func ")
		}
	})
}

func TestGeneratedMessageInheritanceAcrossKindsAndNesting(t *testing.T) {
	const schema = `syntax = "proto3";

enum TopMode {
  TOP_MODE_UNSPECIFIED = 0;
  TOP_MODE_ON = 1;
}

message EmptyPlain {}

message EmptyStored {
  option (gdproto.resource) = true;
}

message PlainParent {
  message StoredChild {
    option (gdproto.resource) = true;
    int32 score = 1;
  }

  StoredChild child = 1;
  optional int32 count = 2;
  oneof payload {
    string label = 3;
    int32 code = 4;
  }
}

message StoredParent {
  option (gdproto.resource) = true;

  message PlainChild {
    string tag = 1;
  }

  PlainChild child = 1;
  string name = 2;
}
`
	files := generateFromSource(t, schema, "hierarchy.proto")

	topEnum := findFile(files, "HierarchyTopMode")
	require.NotNil(t, topEnum)
	assert.Contains(t, mustSource(t, *topEnum), "extends RefCounted\n")

	emptyPlain := findFile(files, "HierarchyEmptyPlain")
	require.NotNil(t, emptyPlain)
	emptyPlainSource := mustSource(t, *emptyPlain)
	assert.Contains(t, emptyPlainSource, "extends ProtoMessage\n")
	assert.Contains(t, emptyPlainSource, "func to_bytes() -> PackedByteArray:\n")
	assert.Contains(t, emptyPlainSource, "func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:\n")
	assert.Contains(t, emptyPlainSource, "\treturn _from_bytes_range(data, 0, data.size())\n")
	assert.Contains(t, emptyPlainSource, "func _from_bytes_range(\n\t\t_data: PackedByteArray,\n\t\t_start: int,\n\t\t_end: int\n) -> ProtoCoreUtils.ProtobufError:\n")
	assert.Contains(t, emptyPlainSource, "func to_text(_indent_level: int = 0) -> String:\n")
	assert.Contains(t, emptyPlainSource, "func from_text(_text: String) -> ProtoCoreUtils.ProtobufError:\n")
	assert.Contains(t, emptyPlainSource, "func _to_string() -> String:\n")

	emptyStored := findFile(files, "HierarchyEmptyStored")
	require.NotNil(t, emptyStored)
	emptyStoredSource := mustSource(t, *emptyStored)
	assert.Contains(t, emptyStoredSource, "extends ProtoResourceMessage\n")
	assert.Contains(t, emptyStoredSource, "func to_bytes() -> PackedByteArray:\n")
	assert.Contains(t, emptyStoredSource, "func from_bytes(data: PackedByteArray) -> ProtoCoreUtils.ProtobufError:\n")
	assert.Contains(t, emptyStoredSource, "\treturn _from_bytes_range(data, 0, data.size())\n")
	assert.Contains(t, emptyStoredSource, "func _from_bytes_range(\n\t\t_data: PackedByteArray,\n\t\t_start: int,\n\t\t_end: int\n) -> ProtoCoreUtils.ProtobufError:\n")

	plainParent := findFile(files, "HierarchyPlainParent")
	require.NotNil(t, plainParent)
	plainParentSource := mustSource(t, *plainParent)
	assert.Contains(t, plainParentSource, "extends ProtoMessage\n")
	assert.Contains(t, plainParentSource, "func new_child() -> HierarchyPlainParentStoredChild:\n")
	assert.Contains(t, plainParentSource, "func get_child() -> HierarchyPlainParentStoredChild:\n")
	assert.Contains(t, plainParentSource, "func has_count() -> bool:\n")
	assert.Contains(t, plainParentSource, "func clear_count() -> void:\n")
	assert.Contains(t, plainParentSource, "func get_payload_case() -> PayloadOneOf:\n")

	storedChild := findFile(files, "HierarchyPlainParentStoredChild")
	require.NotNil(t, storedChild)
	storedChildSource := mustSource(t, *storedChild)
	assert.Contains(t, storedChildSource, "extends ProtoResourceMessage\n")
	assert.Contains(t, storedChildSource, "@export_storage var _score: int = 0\n")

	storedParent := findFile(files, "HierarchyStoredParent")
	require.NotNil(t, storedParent)
	storedParentSource := mustSource(t, *storedParent)
	assert.Contains(t, storedParentSource, "extends ProtoResourceMessage\n")
	assert.Contains(t, storedParentSource, "@export_storage var _child: HierarchyStoredParentPlainChild = null\n")
	assert.Contains(t, storedParentSource, "func set_name_pb(value: String) -> void:\n")
	assert.Contains(t, storedParentSource, "func get_name_pb() -> String:\n")

	plainChild := findFile(files, "HierarchyStoredParentPlainChild")
	require.NotNil(t, plainChild)
	plainChildSource := mustSource(t, *plainChild)
	assert.Contains(t, plainChildSource, "extends ProtoMessage\n")
	assert.NotContains(t, plainChildSource, "@export_storage")
}

func TestBaseClassNamespaceAllocationAndMangling(t *testing.T) {
	t.Run("non-colliding schema preserves preferred base class names", func(t *testing.T) {
		file := mustParseProtoFile(t, `syntax = "proto3";
message Packet {
  int32 id = 1;
  string payload = 2;
}`, "packet.proto")
		entries := []generator.FileEntry{{File: file, Filename: "packet.proto"}}
		specs := sampleVarintBaseClassSpecs()

		names, err := generator.AllocateBaseClassNamesWithSpecs(entries, specs)
		require.NoError(t, err)
		assert.Equal(t, "_varint_value", names.Resolve("_varint_value"))
		assert.Equal(t, "_varint_size", names.Resolve("_varint_size"))
		assert.Equal(t, "_decode_varint", names.Resolve("_decode_varint"))

		baseClasses, err := generator.GenerateRuntimeBaseClassesWithSpecs(entries, specs)
		require.NoError(t, err)
		for _, baseClass := range baseClasses {
			source := mustSource(t, baseClass)
			assert.Contains(t, source, "var _varint_value: int = 0\n")
			assert.Contains(t, source, "var _varint_size: int = 0\n")
			assert.Contains(t, source, "func _decode_varint(data: PackedByteArray, offset: int) -> bool:\n")
			assert.NotContains(t, source, "@export_storage")
		}
	})

	t.Run("colliding message fields mangle base class names without altering message API", func(t *testing.T) {
		file := mustParseProtoFile(t, `syntax = "proto3";
message Hostile {
  int64 varint_value = 1;
  int64 varint_value_2 = 2;
  int32 varint_size = 3;
  bool decode_varint = 4;
}`, "hostile.proto")
		entries := []generator.FileEntry{{File: file, Filename: "hostile.proto"}}
		specs := sampleVarintBaseClassSpecs()

		files, names, err := generator.GenerateWithBaseClassSpecs(
			file,
			"hostile.proto",
			nil,
			generator.DefaultOptions(),
			specs,
		)
		require.NoError(t, err)
		assert.Equal(t, "_varint_value_3", names.Resolve("_varint_value"))
		assert.Equal(t, "_varint_size_2", names.Resolve("_varint_size"))
		assert.Equal(t, "_decode_varint_2", names.Resolve("_decode_varint"))

		hostile := findFile(files, "HostileHostile")
		require.NotNil(t, hostile)
		hostileSource := mustSource(t, *hostile)
		for _, want := range []string{
			"extends ProtoMessage\n",
			"var _varint_value: int = 0\n",
			"var _varint_value_2: int = 0\n",
			"var _varint_size: int = 0\n",
			"var _decode_varint: bool = false\n",
			"func set_varint_value(value: int) -> void:\n",
			"func get_varint_value() -> int:\n",
			"func set_varint_size(value: int) -> void:\n",
			"func get_varint_size() -> int:\n",
			"func set_decode_varint(value: bool) -> void:\n",
			"func get_decode_varint() -> bool:\n",
		} {
			assert.Contains(t, hostileSource, want)
		}

		baseClasses, err := generator.GenerateRuntimeBaseClassesWithSpecs(entries, specs)
		require.NoError(t, err)
		for _, baseClass := range baseClasses {
			baseSource := mustSource(t, baseClass)
			assert.Contains(t, baseSource, "var _varint_value_3: int = 0\n")
			assert.Contains(t, baseSource, "var _varint_size_2: int = 0\n")
			assert.Contains(t, baseSource, "func _decode_varint_2(data: PackedByteArray, offset: int) -> bool:\n")
			assert.Contains(t, baseSource, "\t_varint_value_3 = data[offset]\n")
			assert.Contains(t, baseSource, "\t_varint_size_2 = 1\n")
			assert.NotContains(t, baseSource, "var _varint_value:")
			assert.NotContains(t, baseSource, "var _varint_size:")
			assert.NotContains(t, baseSource, "func _decode_varint(")
		}
	})

	t.Run("reserves sibling preferred base class names before choosing suffixes", func(t *testing.T) {
		file := mustParseProtoFile(t, `syntax = "proto3";
message Collide {
  int32 scratch = 1;
}`, "collide.proto")
		specs := []generator.BaseClassMemberSpec{
			{PreferredName: "_scratch"},
			{PreferredName: "_scratch_2"},
		}
		names, err := generator.AllocateBaseClassNamesWithSpecs(
			[]generator.FileEntry{{File: file, Filename: "collide.proto"}},
			specs,
		)
		require.NoError(t, err)
		assert.Equal(t, "_scratch_3", names.Resolve("_scratch"))
		assert.Equal(t, "_scratch_2", names.Resolve("_scratch_2"))
	})

	t.Run("detects collisions across nested imported optional oneof enum and native namespaces", func(t *testing.T) {
		importedFile := mustParseProtoFile(t, `syntax = "proto3";
package shared;

enum Mode {
  MODE_UNSPECIFIED = 0;
  MODE_FAST = 1;
}

message Outer {
  message DeepNested {
    optional int32 token = 1;
    map<string, int32> weights = 2;
    Mode mode = 3;
    oneof route {
      string direct = 4;
    }
  }
}`, "shared.proto")

		mainFile := mustParseProtoFile(t, `syntax = "proto3";
package app;
import "shared.proto";

message Stored {
  option (gdproto.resource) = true;
  string name = 1;
  shared.Outer.DeepNested nested = 2;
  string set = 3;
  oneof local_route {
    string legacy_arm = 4;
  }
}`, "app.proto")

		specs := []generator.BaseClassMemberSpec{
			{PreferredName: "_has_token"},
			{PreferredName: "_weights"},
			{PreferredName: "_oneof_route"},
			{PreferredName: "_route_storage"},
			{PreferredName: "_select_route"},
			{PreferredName: "_legacy_oneof"},
			{PreferredName: "_set_oneof_local_route"},
			{PreferredName: "_store_legacy_local_route"},
			{PreferredName: "_clear_legacy_local_route"},
			{PreferredName: "_legacy_arm"},
			{PreferredName: "_set_2"},
			{PreferredName: "_get_enum_name_mode"},
			{PreferredName: "set_name_pb"},
			{PreferredName: "get_class"},
			{PreferredName: "resource_path"},
			{PreferredName: "from_bytes"},
			{PreferredName: "offset"},
			{PreferredName: "arm_value"},
		}

		forwardEntries := []generator.FileEntry{
			{File: mainFile, Filename: "app.proto"},
			{File: importedFile, Filename: "shared.proto"},
		}
		reverseEntries := []generator.FileEntry{
			{File: importedFile, Filename: "shared.proto"},
			{File: mainFile, Filename: "app.proto"},
		}

		forwardNames, err := generator.AllocateBaseClassNamesWithSpecs(forwardEntries, specs)
		require.NoError(t, err)
		reverseNames, err := generator.AllocateBaseClassNamesWithSpecs(reverseEntries, specs)
		require.NoError(t, err)

		for _, spec := range specs {
			resolved := forwardNames.Resolve(spec.PreferredName)
			assert.Equal(t, spec.PreferredName+"_2", resolved, "expected %s to mangle", spec.PreferredName)
			assert.Equal(t, resolved, reverseNames.Resolve(spec.PreferredName), "allocation must not depend on file entry order")
		}

		_, disabledNames, err := generator.GenerateWithBaseClassSpecs(
			mainFile,
			"app.proto",
			[]generator.FileEntry{{File: importedFile, Filename: "shared.proto"}},
			generator.Options{EmitTextFormat: false},
			specs,
		)
		require.NoError(t, err)
		assert.Equal(t, "_get_enum_name_mode_2", disabledNames.Resolve("_get_enum_name_mode"),
			"enum helper reservation must remain invariant when emit_text_format=false")
	})

	t.Run("generated method locals and AST-extracted declarations mangle base class members", func(t *testing.T) {
		file := mustParseProtoFile(t, `syntax = "proto3";
message BytesCarrier {
  enum text_value {
    TEXT_VALUE_UNSPECIFIED = 0;
  }
  bytes payload = 1;
  repeated int32 ids = 2;
}`, "carrier.proto")

		// BytesCarrier declares nested enum text_value, emits local text_value_2 in
		// from_text, and emits local end_offset in from_bytes for repeated int32.
		// AST declaration inspection reserves all of them so the base class shifts
		// to text_value_3 and end_offset_2 without altering BytesCarrier's code.
		specs := []generator.BaseClassMemberSpec{
			{
				PreferredName: "text_value",
				Build: func(names generator.BaseClassNames) gdast.Node {
					return gdast.VarDeclaration{
						Name:         names.Resolve("text_value"),
						TypeHint:     "int",
						InitialValue: gdast.Lit(0),
					}
				},
			},
			{
				PreferredName: "end_offset",
				Build: func(names generator.BaseClassNames) gdast.Node {
					return gdast.VarDeclaration{
						Name:         names.Resolve("end_offset"),
						TypeHint:     "int",
						InitialValue: gdast.Lit(0),
					}
				},
			},
		}

		files, names, err := generator.GenerateWithBaseClassSpecs(
			file,
			"carrier.proto",
			nil,
			generator.DefaultOptions(),
			specs,
		)
		require.NoError(t, err)
		assert.Equal(t, "text_value_3", names.Resolve("text_value"))
		assert.Equal(t, "end_offset_2", names.Resolve("end_offset"))

		carrier := findFile(files, "CarrierBytesCarrier")
		require.NotNil(t, carrier)
		source := mustSource(t, *carrier)
		assert.Contains(t, source, "var text_value_2: String = str_result[\"value\"]")
		assert.Contains(t, source, "var end_offset: int = offset + length")
		assert.NotContains(t, source, "var text_value_3: String")
	})

	t.Run("every local parameter and loop variable across all field shapes mangles base class specs", func(t *testing.T) {
		const kitchenSinkSchema = `syntax = "proto3";

enum Status {
  STATUS_UNSPECIFIED = 0;
  STATUS_OK = 1;
}

message Child {
  int32 value = 1;
}

message EmptyMsg {}

message KitchenSink {
  option (gdproto.resource) = true;

  int32 count = 1;
  sint64 signed_val = 2;
  fixed32 fixed_val = 3;
  float ratio = 4;
  bool active = 5;
  string title = 6;
  bytes raw = 7;
  Status status = 8;
  Child child = 9;
  optional int32 opt_count = 10;
  repeated int32 packed_ids = 11;
  repeated string tags = 12;
  repeated bytes chunks = 13;
  repeated Status statuses = 14;
  repeated Child children = 15;
  map<string, int32> str_to_int = 16;
  map<string, string> str_to_str = 17;
  map<string, bytes> str_to_bytes = 18;
  map<string, Status> str_to_enum = 19;
  map<string, Child> str_to_msg = 20;
  map<int32, Child> int_to_msg = 21;
  string set = 22;
  repeated string repeated_items = 23;

  oneof choice {
    int32 oneof_int = 24;
    string oneof_str = 25;
    bytes oneof_bytes = 26;
    Status oneof_status = 27;
    Child oneof_child = 28;
  }
}

message SetCollectionResource {
  option (gdproto.resource) = true;
  repeated string set = 1;
  oneof pick {
    int32 a = 2;
  }
}

message SetMapResource {
  option (gdproto.resource) = true;
  map<string, int32> set = 1;
  oneof pick {
    int32 a = 2;
  }
}
`
		kitchenFile := mustParseProtoFile(t, kitchenSinkSchema, "kitchen.proto")
		generatedFiles, err := generator.Generate(kitchenFile, "kitchen.proto", nil)
		require.NoError(t, err)

		discoveredIdentifiers := map[string]bool{}
		for _, generated := range generatedFiles {
			if generated.ClassName == "KitchenStatus" {
				continue
			}
			parsed, parseErr := gdparser.ParseString(mustSource(t, generated))
			require.NoError(t, parseErr)
			gdparserast.Inspect(parsed, func(node gdparserast.Node) bool {
				switch declaration := node.(type) {
				case *gdparserast.VariableDeclaration:
					if declaration.Name != "" {
						discoveredIdentifiers[declaration.Name] = true
					}
				case *gdparserast.ForStatement:
					if declaration.Variable != "" {
						discoveredIdentifiers[declaration.Variable] = true
					}
				case *gdparserast.FunctionDeclaration:
					if declaration.Name != "" {
						discoveredIdentifiers[declaration.Name] = true
					}
					for index := range declaration.Parameters {
						if name := declaration.Parameters[index].Name; name != "" {
							discoveredIdentifiers[name] = true
						}
					}
				}
				return true
			})
		}
		require.True(t, discoveredIdentifiers["end_offset"], "expected end_offset in kitchen-sink AST")
		require.True(t, discoveredIdentifiers["byte_len"], "expected byte_len in kitchen-sink AST")
		require.True(t, discoveredIdentifiers["entry_msg_result"], "expected entry_msg_result in kitchen-sink AST")
		require.False(t, discoveredIdentifiers["tag_result"], "tag_result must not be emitted in kitchen-sink AST")
		require.False(t, discoveredIdentifiers["skip_result"], "skip_result must not be emitted in kitchen-sink AST")
		require.False(t, discoveredIdentifiers["skip_length_result"], "skip_length_result must not be emitted in kitchen-sink AST")

		specs := make([]generator.BaseClassMemberSpec, 0, len(discoveredIdentifiers))
		for identifier := range discoveredIdentifiers {
			specs = append(specs, generator.BaseClassMemberSpec{PreferredName: identifier})
		}
		names, err := generator.AllocateBaseClassNamesWithSpecs(
			[]generator.FileEntry{{File: kitchenFile, Filename: "kitchen.proto"}},
			specs,
		)
		require.NoError(t, err)
		for identifier := range discoveredIdentifiers {
			assert.NotEqual(t, identifier, names.Resolve(identifier),
				"identifier %q emitted in generated message AST was not mangled on base class", identifier)
		}

		minimalFile := mustParseProtoFile(t, `syntax = "proto3"; message Minimal { int32 x = 1; }`, "minimal.proto")
		for _, fixedLocal := range []string{
			"end_offset",
			"byte_len",
			"msg_len",
			"entry_msg_data",
			"entry_msg_result",
			"key_msg_data",
			"value_msg_data",
			"enum_name",
			"enum_value",
			"entry_name_result",
			"entry_field",
			"name",
		} {
			minimalNames, allocErr := generator.AllocateBaseClassNamesWithSpecs(
				[]generator.FileEntry{{File: minimalFile, Filename: "minimal.proto"}},
				[]generator.BaseClassMemberSpec{{PreferredName: fixedLocal}},
			)
			require.NoError(t, allocErr)
			assert.Equal(t, fixedLocal+"_2", minimalNames.Resolve(fixedLocal),
				"fixed local %q must be reserved even on schemas without that field shape", fixedLocal)
		}
	})

	t.Run("custom base class spec colliding with range decode method mangles cleanly", func(t *testing.T) {
		file := mustParseProtoFile(t, `syntax = "proto3";
message CollideRange {
  int32 from_bytes_range = 1;
}`, "collide_range.proto")
		specs := []generator.BaseClassMemberSpec{
			{
				PreferredName: "_from_bytes_range",
				Build: func(names generator.BaseClassNames) gdast.Node {
					return gdast.VarDeclaration{
						Name:         names.Resolve("_from_bytes_range"),
						TypeHint:     "int",
						InitialValue: gdast.Lit(0),
					}
				},
			},
		}
		files, names, err := generator.GenerateWithBaseClassSpecs(
			file,
			"collide_range.proto",
			nil,
			generator.DefaultOptions(),
			specs,
		)
		require.NoError(t, err)
		assert.Equal(t, "_from_bytes_range_3", names.Resolve("_from_bytes_range"))

		messageFile := findFile(files, "CollideRangeCollideRange")
		require.NotNil(t, messageFile)
		source := mustSource(t, *messageFile)
		assert.Contains(t, source, "var _from_bytes_range: int = 0\n")
		assert.Contains(t, source, "\treturn _from_bytes_range_2(data, 0, data.size())\n")
		assert.Contains(t, source, "func _from_bytes_range_2(\n\t\tdata: PackedByteArray,\n\t\tstart: int,\n\t\tend: int\n) -> ProtoCoreUtils.ProtobufError:\n")
	})
}

func TestBaseClassSpecAndRuntimeClassNameValidation(t *testing.T) {
	t.Run("empty preferred name fails closed", func(t *testing.T) {
		_, err := generator.AllocateBaseClassNamesWithSpecs(nil, []generator.BaseClassMemberSpec{
			{PreferredName: ""},
		})
		require.ErrorContains(t, err, "empty preferred name")
	})

	t.Run("duplicate preferred name fails closed", func(t *testing.T) {
		_, err := generator.AllocateBaseClassNamesWithSpecs(nil, []generator.BaseClassMemberSpec{
			{PreferredName: "_varint_value"},
			{PreferredName: "_varint_value"},
		})
		require.ErrorContains(t, err, `duplicate base class member spec "_varint_value"`)
	})

	t.Run("generated class colliding with runtime base class fails closed", func(t *testing.T) {
		for _, testCase := range []struct {
			messageName string
			wantClass   string
		}{
			{messageName: "Message", wantClass: "ProtoMessage"},
			{messageName: "ResourceMessage", wantClass: "ProtoResourceMessage"},
			{messageName: "CoreUtils", wantClass: "ProtoCoreUtils"},
		} {
			t.Run(testCase.wantClass, func(t *testing.T) {
				file := &ast.ProtoFile{
					Syntax:   "proto3",
					Messages: []*ast.Message{{Name: testCase.messageName}},
				}
				_, err := generator.Generate(file, "proto.proto", nil)
				require.Error(t, err)
				assert.True(t, strings.Contains(err.Error(), testCase.wantClass), err.Error())
				assert.Contains(t, err.Error(), "set option (gdproto.class_prefix)")
			})
		}
	})

	t.Run("enum-only generation allows ProtoMessage and ProtoResourceMessage wrapper names", func(t *testing.T) {
		importedWithMessages := mustParseProtoFile(t, `syntax = "proto3";
message SharedPayload {
  int32 id = 1;
}`, "shared.proto")

		for _, enumName := range []string{"ResourceMessage", "Message"} {
			t.Run(enumName, func(t *testing.T) {
				enumOnlyFile := &ast.ProtoFile{
					Syntax: "proto3",
					Enums: []*ast.Enum{{
						Name: enumName,
						Values: []*ast.EnumValue{
							{Name: "UNSPECIFIED", Number: 0},
						},
					}},
				}

				files, err := generator.Generate(enumOnlyFile, "proto.proto", []generator.FileEntry{
					{File: importedWithMessages, Filename: "shared.proto"},
				})
				require.NoError(t, err)
				require.Len(t, files, 1)
				assert.Equal(t, "Proto"+enumName, files[0].ClassName)
				assert.Contains(t, mustSource(t, files[0]), "extends RefCounted\n")

				resolver, err := generator.NewNameResolver([]generator.FileEntry{
					{File: enumOnlyFile, Filename: "proto.proto"},
				})
				require.NoError(t, err)
				resolvedClass, ok := resolver.Lookup(enumName)
				assert.True(t, ok)
				assert.Equal(t, "Proto"+enumName, resolvedClass)
			})
		}

		// ProtoCoreUtils is still emitted for enum-only files, so CoreUtils must still fail.
		coreUtilsEnumFile := mustParseProtoFile(t, `syntax = "proto3";
enum CoreUtils {
  CORE_UTILS_UNSPECIFIED = 0;
}`, "proto.proto")
		_, err := generator.Generate(coreUtilsEnumFile, "proto.proto", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ProtoCoreUtils")

		// When a message-bearing file is generated alongside an imported proto.proto
		// enum named ResourceMessage, ProtoResourceMessage IS emitted and must fail closed.
		resourceMessageEnumFile := mustParseProtoFile(t, `syntax = "proto3";
enum ResourceMessage {
  RESOURCE_MESSAGE_UNSPECIFIED = 0;
}`, "proto.proto")
		_, err = generator.Generate(importedWithMessages, "shared.proto", []generator.FileEntry{
			{File: resourceMessageEnumFile, Filename: "proto.proto"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "ProtoResourceMessage")
	})
}

func TestMangledRuntimeBaseClassesPassGodotStrictCompileAndPersistence(t *testing.T) {
	godotBinary, err := exec.LookPath("godot")
	if err != nil {
		t.Skip("godot not on PATH")
	}

	const timestampSchema = `syntax = "proto3";
package google.protobuf;
message Timestamp {
  int64 seconds = 1;
  int32 nanos = 2;
}
`
	const schema = `syntax = "proto3";
import "google/protobuf/timestamp.proto";

message HostilePlain {
  int64 varint_value = 1;
  int64 varint_value_2 = 2;
  int32 varint_size = 3;
  bool decode_varint = 4;
  repeated int32 ids = 5;
  int64 gdproto_varint_value = 6;
  int64 gdproto_varint_value_2 = 7;
  int32 gdproto_varint_size = 8;
  bool gdproto_decode_varint = 9;
  google.protobuf.Timestamp updated_at = 10;
}
message HostileStored {
  option (gdproto.resource) = true;
  int64 varint_value = 1;
  int32 varint_size = 2;
  bool decode_varint = 3;
  int64 gdproto_varint_value = 6;
  int32 gdproto_varint_size = 7;
  bool gdproto_decode_varint = 8;
  map<string, int32> gdproto_varint_map = 9;
  oneof choice {
    int32 count = 4;
    string label = 5;
  }
}
message HostileLegacyOneofStored {
  option (gdproto.resource) = true;
  oneof choice {
    string varint_value = 1;
    string gdproto_varint_value = 2;
    int32 count = 3;
  }
}
`
	timestampFile := mustParseProtoFile(t, timestampSchema, "google/protobuf/timestamp.proto")
	timestampEntry := generator.FileEntry{File: timestampFile, Filename: "google/protobuf/timestamp.proto"}

	file := mustParseProtoFile(t, schema, "hostile.proto")
	passOneEntries := []generator.FileEntry{
		{File: file, Filename: "hostile.proto"},
		timestampEntry,
	}

	names, err := generator.AllocateBaseClassNames(passOneEntries)
	require.NoError(t, err)
	require.Equal(t, "gdproto_varint_value", names.Resolve("gdproto_varint_value"))
	require.Equal(t, "gdproto_varint_size", names.Resolve("gdproto_varint_size"))
	require.Equal(t, "gdproto_decode_varint", names.Resolve("gdproto_decode_varint"))

	customNames, err := generator.AllocateBaseClassNamesWithSpecs(
		passOneEntries,
		[]generator.BaseClassMemberSpec{{PreferredName: "end_offset"}},
	)
	require.NoError(t, err)
	require.Equal(t, "end_offset_2", customNames.Resolve("end_offset"))

	passOneFiles, err := generator.Generate(file, "hostile.proto", []generator.FileEntry{timestampEntry})
	require.NoError(t, err)
	passOneBaseClasses, err := generator.GenerateRuntimeBaseClasses(passOneEntries)
	require.NoError(t, err)

	// Simulate the second separate generation pass (google/protobuf/timestamp.proto
	// into the same output directory), which overwrites proto_message.gd and
	// proto_resource_message.gd without visibility into hostile.proto.
	passTwoEntries := []generator.FileEntry{timestampEntry}
	passTwoFiles, err := generator.Generate(timestampFile, "google/protobuf/timestamp.proto", nil)
	require.NoError(t, err)
	passTwoBaseClasses, err := generator.GenerateRuntimeBaseClasses(passTwoEntries)
	require.NoError(t, err)
	require.Equal(t, mustSource(t, passOneBaseClasses[0]), mustSource(t, passTwoBaseClasses[0]))
	require.Equal(t, mustSource(t, passOneBaseClasses[1]), mustSource(t, passTwoBaseClasses[1]))

	projectDir := t.TempDir()
	generatedDir := filepath.Join(projectDir, "generated")
	require.NoError(t, os.MkdirAll(generatedDir, 0o750))

	const strictProjectGodot = `; Engine configuration file.
config_version=5

[application]

config/name="gdproto-mangled-base-check"
config/features=PackedStringArray("4.6")

[debug]

gdscript/warnings/enable=true
gdscript/warnings/treat_warnings_as_errors=true
gdscript/warnings/untyped_declaration=2
gdscript/warnings/inferred_declaration=2
gdscript/warnings/unsafe_property_access=2
gdscript/warnings/unsafe_method_access=2
gdscript/warnings/unsafe_call_argument=2
gdscript/warnings/unsafe_cast=2
gdscript/warnings/unsafe_void_return=2
`
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "project.godot"), []byte(strictProjectGodot), 0o600))

	// Write Pass 1 outputs, then overwrite shared runtime files with Pass 2 outputs.
	for _, generated := range append(append(passOneFiles, passOneBaseClasses...), append(passTwoFiles, passTwoBaseClasses...)...) {
		content := mustSource(t, generated)
		require.NoError(t, os.WriteFile(filepath.Join(generatedDir, generated.Filename), []byte(content), 0o600))
		require.NoError(t, os.WriteFile(
			filepath.Join(generatedDir, generator.SidecarFilename(generated.Filename)),
			[]byte(generator.SidecarSource(generated.Filename)),
			0o600,
		))
	}
	require.NoError(t, os.WriteFile(
		filepath.Join(generatedDir, generator.ProtoCoreUtilsFilename),
		[]byte(generator.GenerateProtoCoreUtilsRaw()),
		0o600,
	))
	require.NoError(t, os.WriteFile(
		filepath.Join(generatedDir, generator.SidecarFilename(generator.ProtoCoreUtilsFilename)),
		[]byte(generator.SidecarSource(generator.ProtoCoreUtilsFilename)),
		0o600,
	))

	strictCheckBytes, err := os.ReadFile("../../tests/godot/fixtures/strict_compile_check.gd")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "strict_compile_check.gd"), strictCheckBytes, 0o600))

	const runtimeCheckScript = `extends SceneTree


func _init() -> void:
	var plain: HostileHostilePlain = HostileHostilePlain.new()
	if not (plain is ProtoMessage) or not (plain is RefCounted):
		push_error("unexpected plain hierarchy")
		quit(1)
		return
	plain.set_varint_value(-9223372036854775808)
	plain.set_varint_value_2(9001)
	plain.set_varint_size(-1)
	plain.set_decode_varint(true)
	plain.set_gdproto_varint_value(-42)
	plain.set_gdproto_varint_value_2(12345)
	plain.set_gdproto_varint_size(77)
	plain.set_gdproto_decode_varint(true)
	plain.new_updated_at().set_seconds(1700000000)
	var decoded_plain: HostileHostilePlain = HostileHostilePlain.new()
	if decoded_plain.from_bytes(plain.to_bytes()) != ProtoCoreUtils.ProtobufError.NO_ERRORS:
		push_error("plain round-trip failed")
		quit(1)
		return
	if decoded_plain.get_varint_value() != -9223372036854775808 or decoded_plain.get_varint_value_2() != 9001:
		push_error("plain decoded int64 fields mismatch")
		quit(1)
		return
	if decoded_plain.get_varint_size() != -1 or not decoded_plain.get_decode_varint():
		push_error("plain decoded fields clobbered by base helper")
		quit(1)
		return
	if decoded_plain.get_gdproto_varint_value() != -42 or decoded_plain.get_gdproto_varint_value_2() != 12345:
		push_error("plain relocated gdproto_varint_value fields mismatch")
		quit(1)
		return
	if decoded_plain.get_gdproto_varint_size() != 77 or not decoded_plain.get_gdproto_decode_varint():
		push_error("plain relocated gdproto_varint_size/decode fields mismatch")
		quit(1)
		return
	if decoded_plain.get_updated_at().get_seconds() != 1700000000:
		push_error("second-pass timestamp round-trip mismatch")
		quit(1)
		return

	var stored: HostileHostileStored = HostileHostileStored.new()
	if not (stored is ProtoResourceMessage) or not (stored is Resource):
		push_error("unexpected resource hierarchy")
		quit(1)
		return
	stored.set_varint_value(777)
	stored.set_varint_size(3)
	stored.set_decode_varint(true)
	stored.set_gdproto_varint_value(888)
	stored.set_gdproto_varint_size(5)
	stored.set_gdproto_decode_varint(true)
	stored.add_gdproto_varint_map("k", 99)
	stored.set_count(0)
	var decoded_stored: HostileHostileStored = HostileHostileStored.new()
	if decoded_stored.from_bytes(stored.to_bytes()) != ProtoCoreUtils.ProtobufError.NO_ERRORS:
		push_error("resource round-trip failed")
		quit(1)
		return

	var save_path: String = "res://saved_hostile.tres"
	if ResourceSaver.save(decoded_stored, save_path) != OK:
		push_error("ResourceSaver.save failed")
		quit(1)
		return
	var saved_tres: String = FileAccess.get_file_as_string(save_path)
	if not saved_tres.contains("_gdproto_varint_value = 888"):
		push_error("persisted field _gdproto_varint_value lost original property spelling")
		quit(1)
		return
	for line: String in saved_tres.split("\n"):
		if line.begins_with("gdproto_varint_"):
			push_error("transient base scratch state leaked into .tres")
			quit(1)
			return
	var loaded: HostileHostileStored = ResourceLoader.load(
		save_path,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as HostileHostileStored
	if loaded == null or loaded.get_varint_value() != 777 or loaded.get_gdproto_varint_value() != 888 or not loaded.has_count() or loaded.get_count() != 0:
		push_error("loaded resource state mismatch")
		quit(1)
		return

	var legacy_source: HostileHostileLegacyOneofStored = HostileHostileLegacyOneofStored.new()
	legacy_source.set_gdproto_varint_value("legacy-gdproto-arm")
	var legacy_path: String = "res://saved_legacy_hostile.tres"
	if ResourceSaver.save(legacy_source, legacy_path) != OK:
		push_error("ResourceSaver.save legacy_source failed")
		quit(1)
		return
	var legacy_tres: String = FileAccess.get_file_as_string(legacy_path).replace(
		"_choice_storage = \"legacy-gdproto-arm\"",
		"_gdproto_varint_value = \"legacy-gdproto-arm\"",
	)
	var writer: FileAccess = FileAccess.open(legacy_path, FileAccess.WRITE)
	if writer == null:
		push_error("FileAccess.open legacy_path failed")
		quit(1)
		return
	writer.store_string(legacy_tres)
	writer.close()
	var loaded_legacy: HostileHostileLegacyOneofStored = ResourceLoader.load(
		legacy_path,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as HostileHostileLegacyOneofStored
	if loaded_legacy == null or loaded_legacy.get_gdproto_varint_value() != "legacy-gdproto-arm":
		push_error("legacy oneof arm _gdproto_varint_value failed to restore")
		quit(1)
		return

	print("MANGLED_BASE_RUNTIME_OK")
	quit(0)
`
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, "runtime_check.gd"), []byte(runtimeCheckScript), 0o600))

	importOutput, err := exec.Command(godotBinary, "--headless", "--path", projectDir, "--import").CombinedOutput()
	require.NoError(t, err, "godot --import failed:\n%s", string(importOutput))

	strictOutput, err := exec.Command(godotBinary, "--headless", "--path", projectDir, "-s", "res://strict_compile_check.gd").CombinedOutput()
	require.NoError(t, err, "strict_compile_check failed:\n%s", string(strictOutput))
	strictLog := string(strictOutput)
	assert.NotContains(t, strictLog, "SCRIPT ERROR:")
	assert.NotContains(t, strictLog, "SCRIPT WARNING:")
	assert.NotContains(t, strictLog, "Parse Error:")
	assert.NotContains(t, strictLog, "Compile Error:")
	assert.Contains(t, strictLog, "STRICT_COMPILE_OK count=7")

	runtimeOutput, err := exec.Command(godotBinary, "--headless", "--path", projectDir, "-s", "res://runtime_check.gd").CombinedOutput()
	require.NoError(t, err, "runtime_check failed:\n%s", string(runtimeOutput))
	runtimeLog := string(runtimeOutput)
	assert.NotContains(t, runtimeLog, "SCRIPT ERROR:")
	assert.NotContains(t, runtimeLog, "SCRIPT WARNING:")
	assert.Contains(t, runtimeLog, "MANGLED_BASE_RUNTIME_OK")
}
