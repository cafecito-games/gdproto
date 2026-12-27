package generator_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cafecito-games/gdproto/internal/gdast"
	"github.com/cafecito-games/gdproto/internal/generator"
)

func TestSchemaMatchesPerFileGenerateAndHandlesDuplicateDeclarations(t *testing.T) {
	t.Run("multi-file batch produces byte-identical output to per-file GenerateWithOptions", func(t *testing.T) {
		sharedFile := mustParseProtoFile(t, `syntax = "proto3";
package shared.v1;

enum SharedMode {
  SHARED_MODE_UNSPECIFIED = 0;
  SHARED_MODE_LIVE = 1;
}

message SharedRef {
  uint64 id = 1;
  string tag = 2;
}
`, "shared/v1/shared.proto")

		enumOnlyFile := mustParseProtoFile(t, `syntax = "proto3";
package game.v1;

enum Phase {
  PHASE_UNSPECIFIED = 0;
  PHASE_READY = 1;
}
`, "game/v1/phase.proto")

		consumerFile := mustParseProtoFile(t, `syntax = "proto3";
package game.v1;
import "shared/v1/shared.proto";
import "game/v1/phase.proto";

message Envelope {
  shared.v1.SharedRef reference = 1;
  shared.v1.SharedMode mode = 2;
  Phase phase = 3;
  sint32 delta_x = 4;
  sint64 delta_time = 5;
  fixed32 checksum = 6;
  sfixed32 offset_x = 7;
  fixed64 nonce = 8;
  sfixed64 signed_nonce = 9;
  float ratio = 10;
  double precise_ratio = 11;
  bool active = 12;
  bytes raw_payload = 13;
  map<string, shared.v1.SharedRef> references_by_key = 14;
}
`, "game/v1/envelope.proto")

		entries := []generator.FileEntry{
			{File: sharedFile, Filename: "shared/v1/shared.proto"},
			{File: enumOnlyFile, Filename: "game/v1/phase.proto"},
			{File: consumerFile, Filename: "game/v1/envelope.proto"},
		}

		schema, err := generator.NewSchema(entries)
		require.NoError(t, err)

		for index, entry := range entries {
			imports := make([]generator.FileEntry, 0, len(entries)-1)
			for otherIndex, otherEntry := range entries {
				if otherIndex == index {
					continue
				}
				imports = append(imports, otherEntry)
			}
			wantFiles, wantErr := generator.GenerateWithOptions(entry.File, entry.Filename, imports, generator.DefaultOptions())
			require.NoError(t, wantErr)

			gotFiles, gotErr := schema.GenerateFile(index, generator.DefaultOptions())
			require.NoError(t, gotErr)
			require.Len(t, gotFiles, len(wantFiles))

			gotSources, err := generator.RenderSources(gotFiles)
			require.NoError(t, err)
			require.Len(t, gotSources, len(gotFiles))

			for fileIndex := range wantFiles {
				assert.Equal(t, wantFiles[fileIndex].Filename, gotFiles[fileIndex].Filename)
				assert.Equal(t, mustSource(t, wantFiles[fileIndex]), gotSources[fileIndex])
			}
		}

		wantBases, err := generator.GenerateRuntimeBaseClasses(entries)
		require.NoError(t, err)
		gotBases := schema.GenerateRuntimeBaseClasses()
		require.Len(t, gotBases, len(wantBases))
		for index := range wantBases {
			assert.Equal(t, mustSource(t, wantBases[index]), mustSource(t, gotBases[index]))
		}
	})

	t.Run("duplicate FQN across synthetic entries preserves target-file-first precedence", func(t *testing.T) {
		firstFile := mustParseProtoFile(t, `syntax = "proto3";
package dup.v1;
enum Collision {
  COLLISION_ZERO = 0;
}
message Holder {
  Collision item = 1;
}
`, "first.proto")
		secondFile := mustParseProtoFile(t, `syntax = "proto3";
package dup.v1;
message Collision {
  int32 count = 1;
}
message HolderTwo {
  Collision item = 1;
}
`, "second.proto")

		entries := []generator.FileEntry{
			{File: firstFile, Filename: "first.proto"},
			{File: secondFile, Filename: "second.proto"},
		}
		schema, err := generator.NewSchema(entries)
		require.NoError(t, err)

		secondGenerated, err := schema.GenerateFile(1, generator.DefaultOptions())
		require.NoError(t, err)
		holderTwo := findFile(secondGenerated, "SecondHolderTwo")
		require.NotNil(t, holderTwo)
		rendered := mustSource(t, *holderTwo)
		assert.Contains(t, rendered, "var _item: SecondCollision = null")
		assert.Contains(t, rendered, "func new_item() -> SecondCollision:")
	})

	t.Run("out of range entry index fails closed", func(t *testing.T) {
		file := mustParseProtoFile(t, `syntax = "proto3"; message Ping {}`, "ping.proto")
		schema, err := generator.NewSchema([]generator.FileEntry{{File: file, Filename: "ping.proto"}})
		require.NoError(t, err)
		_, err = schema.GenerateFile(-1, generator.DefaultOptions())
		require.ErrorContains(t, err, "out of range")
		_, err = schema.GenerateFile(1, generator.DefaultOptions())
		require.ErrorContains(t, err, "out of range")
	})
}

func TestRenderSourcesPreservesOrderAndReportsFirstFailingFile(t *testing.T) {
	emptySources, err := generator.RenderSources(nil)
	require.NoError(t, err)
	assert.Empty(t, emptySources)

	validFiles := make([]generator.GeneratedFile, 0, 8)
	for index := 0; index < 8; index++ {
		className := fmt.Sprintf("BatchItem%d", index)
		validFiles = append(validFiles, generator.GeneratedFile{
			Filename:  className + ".pb.gd",
			ClassName: className,
			Class: &gdast.ClassDefinition{
				ClassNameDirective: className,
				Extends:            "RefCounted",
				Statements: []gdast.Node{
					gdast.Var("count", "int", gdast.Lit(index)),
				},
			},
		})
	}

	singleSources, err := generator.RenderSources(validFiles[:1])
	require.NoError(t, err)
	require.Len(t, singleSources, 1)
	assert.Equal(t, mustSource(t, validFiles[0]), singleSources[0])

	batchSources, err := generator.RenderSources(validFiles)
	require.NoError(t, err)
	require.Len(t, batchSources, len(validFiles))
	for index, generated := range validFiles {
		assert.Equal(t, mustSource(t, generated), batchSources[index])
	}

	withBrokenFiles := append([]generator.GeneratedFile(nil), validFiles...)
	withBrokenFiles[2] = generator.GeneratedFile{
		Filename:  "first_broken.gd",
		ClassName: "FirstBroken",
		Class: &gdast.ClassDefinition{
			Extends: "RefCounted",
			Statements: []gdast.Node{
				gdast.RawStatement{Code: "func ((("},
			},
		},
	}
	withBrokenFiles[5] = generator.GeneratedFile{
		Filename:  "second_broken.gd",
		ClassName: "SecondBroken",
		Class: &gdast.ClassDefinition{
			Extends: "RefCounted",
			Statements: []gdast.Node{
				gdast.RawStatement{Code: "func )))"},
			},
		},
	}
	_, err = generator.RenderSources(withBrokenFiles)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "first_broken.gd")
}

func TestToBytesAvoidsIntermediateVarintAndEntryAllocationsAndManglesCollidingEntryOffset(t *testing.T) {
	const schema = `syntax = "proto3";

message Child {
  int32 score = 1;
}

message CollidingMapPacket {
  enum entry_offset {
    ENTRY_OFFSET_UNSPECIFIED = 0;
  }
  bool flag = 1;
  sint32 delta_32 = 2;
  sint64 delta_64 = 3;
  fixed32 fixed_u32 = 4;
  sfixed32 fixed_s32 = 5;
  fixed64 fixed_u64 = 6;
  sfixed64 fixed_s64 = 7;
  float single_float = 8;
  double double_float = 9;
  bytes payload = 16;
  map<int32, Child> children = 17;
}
`
	files := generateFromSource(t, schema, "colliding_map.proto")
	packet := findFile(files, "CollidingMapCollidingMapPacket")
	require.NotNil(t, packet)
	rendered := mustSource(t, *packet)

	toBytesDelegation := extractFunctionBody(t, rendered, "func to_bytes() -> PackedByteArray:")
	assert.Contains(t, toBytesDelegation, "\t_to_bytes_into(result)\n\treturn result")

	toBytesBody := extractFunctionBody(t, rendered, "func _to_bytes_into(result: PackedByteArray) -> void:")
	assert.NotContains(t, toBytesBody, "ProtoCoreUtils.encode_varint(")
	assert.NotContains(t, toBytesBody, "var entry: PackedByteArray")
	assert.NotContains(t, toBytesBody, "var str_data:")
	assert.NotContains(t, toBytesBody, "var msg_data:")
	assert.NotContains(t, toBytesBody, "var entry_offset:")
	assert.NotContains(t, toBytesBody, ".to_bytes()")

	for _, want := range []string{
		"ProtoCoreUtils.append_bool_field(result, 8, _flag)",
		"ProtoCoreUtils.append_sint32_field(result, 16, _delta_32)",
		"ProtoCoreUtils.append_sint64_field(result, 24, _delta_64)",
		"ProtoCoreUtils.append_fixed32_field(result, 37, _fixed_u32)",
		"ProtoCoreUtils.append_sfixed32_field(result, 45, _fixed_s32)",
		"ProtoCoreUtils.append_fixed64_field(result, 49, _fixed_u64)",
		"ProtoCoreUtils.append_sfixed64_field(result, 57, _fixed_s64)",
		"ProtoCoreUtils.append_float_field(result, 69, _single_float)",
		"ProtoCoreUtils.append_double_field(result, 73, _double_float)",
		"ProtoCoreUtils.append_bytes_field(result, 130, _payload)",
		"var entry_offset_2: int = ProtoCoreUtils.begin_length_delimited(result, 138)",
		"ProtoCoreUtils.append_varint_field(result, 8, key)",
		"if value != null:\n\t\t\tvar msg_offset: int = ProtoCoreUtils.begin_length_delimited(result, 18)\n\t\t\tvalue._to_bytes_into(result)\n\t\t\tProtoCoreUtils.end_length_delimited(result, msg_offset)",
		"ProtoCoreUtils.end_length_delimited(result, entry_offset_2)",
	} {
		assert.Contains(t, toBytesBody, want)
	}
}
