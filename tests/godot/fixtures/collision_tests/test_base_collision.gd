extends VestTest

const SAVE_PATH := "user://gdproto-base-collision-resource.tres"


func test_colliding_field_names_round_trip_and_persist_across_both_base_classes():
	var plain := BaseCollisionPlainColliding.new()
	var plain_variant: Variant = plain
	expect_equal(plain is ProtoMessage, true)
	expect_equal(plain is RefCounted, true)
	expect_equal(plain_variant is ProtoResourceMessage, false)
	expect_equal(plain_variant is Resource, false)
	plain.set_varint_value(-9223372036854775808)
	plain.set_varint_value_2(9002)
	plain.set_varint_size(-1)
	plain.set_decode_varint(true)
	plain.set_scratch(0)
	plain.set_gdproto_varint_value(-42)
	plain.set_gdproto_varint_value_2(12345)
	plain.set_gdproto_varint_size(77)
	plain.set_gdproto_decode_varint(true)
	plain.new_updated_at().set_seconds(1700000000)
	var single_range_child := plain.new_range_child()
	single_range_child.set_from_bytes_range(404)
	single_range_child.set_from_bytes_range_2("single-colliding-child")
	single_range_child.set_to_bytes_into(414)
	single_range_child.set_to_bytes_into_2("single-into-child")
	var repeated_range_child := plain.add_repeated_range_children()
	repeated_range_child.set_from_bytes_range(505)
	repeated_range_child.set_from_bytes_range_2("repeated-colliding-child")
	repeated_range_child.set_to_bytes_into(515)
	repeated_range_child.set_to_bytes_into_2("repeated-into-child")

	var text_decoded_plain := BaseCollisionPlainColliding.new()
	expect_equal(text_decoded_plain.from_text(plain.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(text_decoded_plain.get_varint_value(), -9223372036854775808)
	expect_equal(text_decoded_plain.get_varint_value_2(), 9002)
	expect_equal(text_decoded_plain.get_varint_size(), -1)
	expect_equal(text_decoded_plain.get_decode_varint(), true)
	expect_equal(text_decoded_plain.has_scratch(), true)
	expect_equal(text_decoded_plain.get_scratch(), 0)
	expect_equal(text_decoded_plain.get_gdproto_varint_value(), -42)
	expect_equal(text_decoded_plain.get_gdproto_varint_value_2(), 12345)
	expect_equal(text_decoded_plain.get_gdproto_varint_size(), 77)
	expect_equal(text_decoded_plain.get_gdproto_decode_varint(), true)
	expect_equal(text_decoded_plain.get_updated_at().get_seconds(), 1700000000)
	expect_equal(text_decoded_plain.get_range_child().get_from_bytes_range(), 404)
	expect_equal(text_decoded_plain.get_range_child().get_from_bytes_range_2(), "single-colliding-child")
	expect_equal(text_decoded_plain.get_repeated_range_children().size(), 1)
	expect_equal(text_decoded_plain.get_repeated_range_children()[0].get_from_bytes_range(), 505)

	var mapped_range_child := BaseCollisionRangeCollidingChild.new()
	mapped_range_child.set_from_bytes_range(606)
	mapped_range_child.set_from_bytes_range_2("mapped-colliding-child")
	plain.add_mapped_range_children("entry", mapped_range_child)

	var decoded_plain := BaseCollisionPlainColliding.new()
	expect_equal(decoded_plain.from_bytes(plain.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_plain.get_varint_value(), -9223372036854775808)
	expect_equal(decoded_plain.get_varint_value_2(), 9002)
	expect_equal(decoded_plain.get_varint_size(), -1)
	expect_equal(decoded_plain.get_decode_varint(), true)
	expect_equal(decoded_plain.has_scratch(), true)
	expect_equal(decoded_plain.get_scratch(), 0)
	expect_equal(decoded_plain.get_gdproto_varint_value(), -42)
	expect_equal(decoded_plain.get_gdproto_varint_value_2(), 12345)
	expect_equal(decoded_plain.get_gdproto_varint_size(), 77)
	expect_equal(decoded_plain.get_gdproto_decode_varint(), true)
	expect_equal(decoded_plain.get_updated_at().get_seconds(), 1700000000)
	expect_equal(decoded_plain.get_range_child().get_from_bytes_range(), 404)
	expect_equal(decoded_plain.get_range_child().get_from_bytes_range_2(), "single-colliding-child")
	expect_equal(decoded_plain.get_range_child().get_to_bytes_into(), 414)
	expect_equal(decoded_plain.get_range_child().get_to_bytes_into_2(), "single-into-child")
	expect_equal(decoded_plain.get_repeated_range_children().size(), 1)
	expect_equal(decoded_plain.get_repeated_range_children()[0].get_from_bytes_range(), 505)
	expect_equal(decoded_plain.get_repeated_range_children()[0].get_to_bytes_into(), 515)
	expect_equal(decoded_plain.get_mapped_range_children()["entry"].get_from_bytes_range(), 606)
	expect_equal(decoded_plain.get_mapped_range_children()["entry"].get_from_bytes_range_2(), "mapped-colliding-child")

	_remove_saved_resource()
	var stored := BaseCollisionStoredColliding.new()
	var stored_variant: Variant = stored
	expect_equal(stored is ProtoResourceMessage, true)
	expect_equal(stored is Resource, true)
	expect_equal(stored_variant is ProtoMessage, false)
	stored.set_varint_value(-1)
	stored.set_varint_size(4)
	stored.set_decode_varint(true)
	stored.set_gdproto_varint_value(888)
	stored.set_gdproto_varint_size(5)
	stored.set_gdproto_decode_varint(true)
	stored.set_from_bytes_range(31337)
	var oneof_range_child := BaseCollisionRangeCollidingChild.new()
	oneof_range_child.set_from_bytes_range(707)
	oneof_range_child.set_from_bytes_range_2("oneof-colliding-child")
	stored.set_nested_range(oneof_range_child)
	stored.set_count(0)

	var decoded_stored := BaseCollisionStoredColliding.new()
	expect_equal(decoded_stored.from_bytes(stored.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(ResourceSaver.save(decoded_stored, SAVE_PATH), OK)
	var saved_tres := FileAccess.get_file_as_string(SAVE_PATH)
	expect_equal(saved_tres.contains("_gdproto_varint_value = 888"), true)
	expect_equal(saved_tres.contains("_gdproto_varint_size = 5"), true)
	expect_equal(saved_tres.contains("_gdproto_decode_varint = true"), true)
	for line in saved_tres.split("\n"):
		expect_equal(line.begins_with("gdproto_varint_"), false)
	var loaded := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as BaseCollisionStoredColliding
	expect_equal(loaded == null, false)
	expect_equal(loaded is ProtoResourceMessage, true)
	expect_equal(loaded is Resource, true)
	expect_equal(loaded.get_varint_value(), -1)
	expect_equal(loaded.get_varint_size(), 4)
	expect_equal(loaded.get_decode_varint(), true)
	expect_equal(loaded.get_gdproto_varint_value(), 888)
	expect_equal(loaded.get_gdproto_varint_size(), 5)
	expect_equal(loaded.get_gdproto_decode_varint(), true)
	expect_equal(loaded.get_from_bytes_range(), 31337)
	expect_equal(loaded.get_choice_case(), BaseCollisionStoredColliding.ChoiceOneOf.COUNT)
	expect_equal(loaded.has_count(), true)
	expect_equal(loaded.get_count(), 0)
	expect_equal(loaded.to_bytes(), stored.to_bytes())
	expect_equal(loaded.to_text(), stored.to_text())

	# Simulate reloading an existing .tres written by a prior generator version
	# using the original `_gdproto_varint_*` property spellings.
	var pre_existing_tres := saved_tres.replace(
		"_gdproto_varint_value = 888",
		"_gdproto_varint_value = 424242",
	)
	var writer := FileAccess.open(SAVE_PATH, FileAccess.WRITE)
	expect_equal(writer == null, false)
	writer.store_string(pre_existing_tres)
	writer.close()
	var reloaded_existing := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as BaseCollisionStoredColliding
	expect_equal(reloaded_existing == null, false)
	expect_equal(reloaded_existing.get_gdproto_varint_value(), 424242)

	var stored_with_nested := BaseCollisionStoredColliding.new()
	stored_with_nested.set_from_bytes_range(99)
	var nested_arm := BaseCollisionRangeCollidingChild.new()
	nested_arm.set_from_bytes_range(808)
	nested_arm.set_from_bytes_range_2("persisted-arm")
	stored_with_nested.set_nested_range(nested_arm)
	var decoded_nested := BaseCollisionStoredColliding.new()
	expect_equal(decoded_nested.from_bytes(stored_with_nested.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_nested.get_from_bytes_range(), 99)
	expect_equal(decoded_nested.get_choice_case(), BaseCollisionStoredColliding.ChoiceOneOf.NESTED_RANGE)
	expect_equal(decoded_nested.get_nested_range().get_from_bytes_range(), 808)
	expect_equal(decoded_nested.get_nested_range().get_from_bytes_range_2(), "persisted-arm")

	var enum_shadow := BaseCollisionEnumShadowColliding.new()
	enum_shadow.set_ticks(42)
	enum_shadow.add_weights("alpha", 9)
	enum_shadow.new_child().set_to_bytes_into(909)
	var decoded_enum_shadow := BaseCollisionEnumShadowColliding.new()
	expect_equal(decoded_enum_shadow.from_bytes(enum_shadow.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_enum_shadow.get_ticks(), 42)
	expect_equal(decoded_enum_shadow.get_weights()["alpha"], 9)
	expect_equal(decoded_enum_shadow.get_child().get_to_bytes_into(), 909)

	var empty_enum_shadow := BaseCollisionEmptyEnumShadowColliding.new()
	expect_equal(empty_enum_shadow.from_bytes(empty_enum_shadow.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_remove_saved_resource()


func _remove_saved_resource():
	var absolute_path := ProjectSettings.globalize_path(SAVE_PATH)
	if FileAccess.file_exists(SAVE_PATH):
		DirAccess.remove_absolute(absolute_path)
