extends VestTest

const SAVE_PATH := "user://gdproto-resource-round-trip.tres"
const BINARY_SAVE_PATH := "user://gdproto-resource-round-trip.res"


func test_tres_round_trip_preserves_protobuf_state():
	_remove_saved_resource()
	var original := ResourceStoredMessage.new()
	var original_variant: Variant = original
	expect_equal(original is ProtoResourceMessage, true)
	expect_equal(original is Resource, true)
	expect_equal(original_variant is ProtoMessage, false)
	original.set_name_pb("stored")
	original.set_level(0)
	original.set_payload(PackedByteArray([1, 2, 3]))
	original.set_mode(ResourceResourceMode.ResourceMode.RESOURCE_MODE_ACTIVE)
	original.add_tags("one")
	original.add_tags("two")
	original.add_attributes("attack", 12)
	original.new_ref_counted_child().set_value(7)
	original.new_resource_child().set_value(8)
	original.set_count(0)

	var expected_bytes := original.to_bytes()
	var expected_text := original.to_text()
	expect_equal(ResourceSaver.save(original, SAVE_PATH), OK)

	var loaded_resource := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	)
	var loaded := loaded_resource as ResourceStoredMessage
	expect_equal(loaded == null, false)
	expect_equal(loaded == original, false)
	expect_equal(loaded is ProtoResourceMessage, true)
	expect_equal(loaded is Resource, true)
	expect_equal(loaded.get_name_pb(), "stored")
	expect_equal(loaded.has_level(), true)
	expect_equal(loaded.get_level(), 0)
	expect_equal(loaded.get_payload(), PackedByteArray([1, 2, 3]))
	expect_equal(loaded.get_mode(), ResourceResourceMode.ResourceMode.RESOURCE_MODE_ACTIVE)
	expect_equal(loaded.get_tags(), ["one", "two"] as Array[String])
	expect_equal(loaded.get_attributes()["attack"], 12)
	expect_equal(loaded.get_ref_counted_child().get_value(), 7)
	var ref_counted_child: Variant = loaded.get_ref_counted_child()
	expect_equal(ref_counted_child is ProtoMessage, true)
	expect_equal(ref_counted_child is RefCounted, true)
	expect_equal(ref_counted_child is ProtoResourceMessage, false)
	expect_equal(ref_counted_child is Resource, false)
	expect_equal(loaded.get_resource_child().get_value(), 8)
	expect_equal(loaded.get_resource_child() is ProtoResourceMessage, true)
	expect_equal(loaded.get_resource_child() is Resource, true)
	expect_equal(loaded.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.COUNT)
	expect_equal(loaded.get_count(), 0)
	expect_equal(loaded.to_bytes(), expected_bytes)
	expect_equal(loaded.to_text(), expected_text)
	_remove_saved_resource()


func test_decode_into_reused_resource_omits_inactive_arm_from_tres_and_preserves_merge_semantics():
	_remove_saved_resource()
	var receiver := ResourceStoredMessage.new()
	receiver.set_name_pb("retained-name")
	receiver.set_level(0)
	receiver.add_tags("first")
	receiver.add_attributes("strength", 10)
	receiver.set_count(42)

	# Decode an incoming message that replaces the oneof arm (`label`), appends a
	# repeated tag, and merges a map entry while omitting `name` and `level`.
	var incoming := ResourceStoredMessage.new()
	incoming.add_tags("second")
	incoming.add_attributes("agility", 15)
	incoming.set_label("hello")

	expect_equal(receiver.from_bytes(incoming.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(receiver.get_name_pb(), "retained-name")
	expect_equal(receiver.has_level(), true)
	expect_equal(receiver.get_level(), 0)
	expect_equal(receiver.get_tags(), ["first", "second"] as Array[String])
	expect_equal(receiver.get_attributes()["strength"], 10)
	expect_equal(receiver.get_attributes()["agility"], 15)
	expect_equal(receiver.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.LABEL)
	expect_equal(receiver.has_label(), true)
	expect_equal(receiver.get_label(), "hello")
	expect_equal(receiver.has_count(), false)
	expect_equal(receiver.get_count(), 0)

	expect_equal(ResourceSaver.save(receiver, SAVE_PATH), OK)
	var saved_tres := FileAccess.get_file_as_string(SAVE_PATH)
	expect_equal(saved_tres.contains("_count"), false)
	expect_equal(saved_tres.contains("_label"), false)
	expect_equal(saved_tres.contains("_varint_"), false)
	expect_equal(saved_tres.contains("_gdproto_varint"), false)
	expect_equal(saved_tres.contains("_choice_storage = \"hello\""), true)

	var loaded := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceStoredMessage
	expect_equal(loaded == null, false)
	expect_equal(loaded.get_name_pb(), "retained-name")
	expect_equal(loaded.has_level(), true)
	expect_equal(loaded.get_level(), 0)
	expect_equal(loaded.get_tags(), ["first", "second"] as Array[String])
	expect_equal(loaded.get_attributes()["strength"], 10)
	expect_equal(loaded.get_attributes()["agility"], 15)
	expect_equal(loaded.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.LABEL)
	expect_equal(loaded.has_label(), true)
	expect_equal(loaded.get_label(), "hello")
	expect_equal(loaded.has_count(), false)
	expect_equal(loaded.get_count(), 0)

	# Decoding an update whose oneof is absent preserves the active oneof arm
	# alongside non-oneof merge semantics.
	var non_oneof_update := ResourceStoredMessage.new()
	non_oneof_update.add_tags("third")
	expect_equal(loaded.from_text(non_oneof_update.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(loaded.get_tags(), ["first", "second", "third"] as Array[String])
	expect_equal(loaded.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.LABEL)
	expect_equal(loaded.has_label(), true)
	expect_equal(loaded.get_label(), "hello")
	expect_equal(loaded.has_count(), false)
	expect_equal(loaded.get_count(), 0)
	_remove_saved_resource()


func test_tres_carrying_legacy_stale_oneof_arm_exposes_only_active_arm():
	_remove_saved_resource()
	var original := ResourceStoredMessage.new()
	original.set_label("stale-label")
	expect_equal(ResourceSaver.save(original, SAVE_PATH), OK)

	# Simulate a legacy .tres written before single-slot storage (no `_choice_storage`
	# property at all), persisting both an inactive `_count = 42` and the active
	# `_label = "stale-label"` alongside `_oneof_choice = 2`.
	var clean_tres := FileAccess.get_file_as_string(SAVE_PATH)
	var legacy_tres := clean_tres.replace(
		"_choice_storage = \"stale-label\"",
		"_count = 42\n_label = \"stale-label\"",
	)
	expect_equal(legacy_tres.contains("_choice_storage"), false)
	expect_equal(legacy_tres.contains("_count = 42"), true)
	expect_equal(legacy_tres.contains("_label = \"stale-label\""), true)
	var writer := FileAccess.open(SAVE_PATH, FileAccess.WRITE)
	expect_equal(writer == null, false)
	writer.store_string(legacy_tres)
	writer.close()

	var loaded := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceStoredMessage
	expect_equal(loaded == null, false)
	expect_equal(loaded.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.LABEL)
	expect_equal(loaded.has_label(), true)
	expect_equal(loaded.get_label(), "stale-label")
	expect_equal(loaded.has_count(), false)
	expect_equal(loaded.get_count(), 0)
	expect_equal(loaded.to_bytes(), original.to_bytes())
	expect_equal(loaded.to_text(), original.to_text())
	expect_equal(str(loaded).contains("42"), false)
	expect_equal(str(loaded).contains("label: stale-label"), true)

	# Re-saving migrates the Resource cleanly to single-slot `_choice_storage`
	# without leaking legacy per-arm properties or internal staging state.
	expect_equal(ResourceSaver.save(loaded, SAVE_PATH), OK)
	var migrated_tres := FileAccess.get_file_as_string(SAVE_PATH)
	expect_equal(migrated_tres.contains("_choice_storage = \"stale-label\""), true)
	expect_equal(migrated_tres.contains("_label"), false)
	expect_equal(migrated_tres.contains("_count"), false)
	expect_equal(migrated_tres.contains("_legacy_oneof"), false)

	loaded.set_count(7)
	expect_equal(loaded.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.COUNT)
	expect_equal(loaded.has_count(), true)
	expect_equal(loaded.get_count(), 7)
	expect_equal(loaded.has_label(), false)
	expect_equal(loaded.get_label(), "")

	# Verify legacy .tres files written by v0.8.2 (only `_label` + `_oneof_choice`,
	# no `_choice_storage`) AND alternate property orders (stale `_count` after
	# `_label`, and `_oneof_choice` before per-arm properties) all restore the
	# active arm value intact.
	var legacy_variants := [
		clean_tres.replace(
			"_choice_storage = \"stale-label\"",
			"_label = \"stale-label\"",
		),
		clean_tres.replace(
			"_choice_storage = \"stale-label\"",
			"_label = \"stale-label\"\n_count = 42",
		),
		clean_tres.replace(
			"_choice_storage = \"stale-label\"\n_oneof_choice = 2",
			"_oneof_choice = 2\n_label = \"stale-label\"\n_count = 42",
		),
	]
	for variant_tres in legacy_variants:
		var variant_writer := FileAccess.open(SAVE_PATH, FileAccess.WRITE)
		expect_equal(variant_writer == null, false)
		variant_writer.store_string(variant_tres)
		variant_writer.close()

		var variant_loaded := ResourceLoader.load(
			SAVE_PATH,
			"",
			ResourceLoader.CACHE_MODE_IGNORE,
		) as ResourceStoredMessage
		expect_equal(variant_loaded == null, false)
		expect_equal(variant_loaded.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.LABEL)
		expect_equal(variant_loaded.has_label(), true)
		expect_equal(variant_loaded.get_label(), "stale-label")
		expect_equal(variant_loaded.has_count(), false)
		expect_equal(variant_loaded.get_count(), 0)
		expect_equal(variant_loaded.to_bytes(), original.to_bytes())
		expect_equal(variant_loaded.to_text(), original.to_text())

	# Verify a corrupted .tres carrying `_oneof_choice = 2` with neither
	# `_choice_storage` nor `_label` degrades safely to the arm's concrete default.
	var corrupted_tres := clean_tres.replace("_choice_storage = \"stale-label\"\n", "")
	var corrupted_writer := FileAccess.open(SAVE_PATH, FileAccess.WRITE)
	expect_equal(corrupted_writer == null, false)
	corrupted_writer.store_string(corrupted_tres)
	corrupted_writer.close()

	var loaded_corrupted := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceStoredMessage
	expect_equal(loaded_corrupted == null, false)
	expect_equal(loaded_corrupted.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.LABEL)
	expect_equal(loaded_corrupted.get_label(), "")
	expect_equal(loaded_corrupted.get_count(), 0)
	_remove_saved_resource()


func test_legacy_tres_restores_float_and_subresource_oneof_arms():
	_remove_saved_resource()

	# Legacy float arm (`_weight = 3.0`, no `_choice_storage_2`) preserves value and TYPE_FLOAT.
	var float_source := ResourceResourceOneofCategories.new()
	float_source.set_choice_storage("regular-kept")
	float_source.set_weight(3.0)
	expect_equal(ResourceSaver.save(float_source, SAVE_PATH), OK)
	var float_tres := FileAccess.get_file_as_string(SAVE_PATH).replace(
		"_choice_storage_2 = 3.0",
		"_weight = 3.0",
	)
	expect_equal(float_tres.contains("_choice_storage_2"), false)
	var float_writer := FileAccess.open(SAVE_PATH, FileAccess.WRITE)
	expect_equal(float_writer == null, false)
	float_writer.store_string(float_tres)
	float_writer.close()
	var loaded_float := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceResourceOneofCategories
	expect_equal(loaded_float == null, false)
	expect_equal(loaded_float.get_choice_storage(), "regular-kept")
	expect_equal(loaded_float.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.WEIGHT)
	expect_equal(typeof(loaded_float._choice_storage_2), TYPE_FLOAT)
	expect_equal(is_equal_approx(loaded_float.get_weight(), 3.0), true)
	expect_equal(loaded_float.to_bytes(), float_source.to_bytes())

	# Legacy sub-Resource arm (`_child = SubResource(...)`, no `_choice_storage_2`) preserves sub-resource.
	var child_source := ResourceResourceOneofCategories.new()
	var child := ResourceResourceChild.new()
	child.set_value(91)
	child_source.set_child(child)
	expect_equal(ResourceSaver.save(child_source, SAVE_PATH), OK)
	var child_tres := FileAccess.get_file_as_string(SAVE_PATH).replace(
		"_choice_storage_2 = SubResource(",
		"_child = SubResource(",
	)
	expect_equal(child_tres.contains("_choice_storage_2"), false)
	var child_writer := FileAccess.open(SAVE_PATH, FileAccess.WRITE)
	expect_equal(child_writer == null, false)
	child_writer.store_string(child_tres)
	child_writer.close()
	var loaded_child := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceResourceOneofCategories
	expect_equal(loaded_child == null, false)
	expect_equal(loaded_child.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.CHILD)
	expect_equal(loaded_child.get_child() is ResourceResourceChild, true)
	expect_equal(loaded_child.get_child().get_value(), 91)
	expect_equal(loaded_child.to_bytes(), child_source.to_bytes())

	# Resource with regular field named `set` + oneof compiles cleanly, round-trips,
	# and restores legacy `_set` alongside legacy `_label` from pre-single-slot .tres.
	var set_msg := ResourceResourceWithSetField.new()
	set_msg.set_set("regular-set-value")
	set_msg.set_set_2("second-set-value")
	set_msg.set_label("oneof-label")
	expect_equal(ResourceSaver.save(set_msg, SAVE_PATH), OK)
	var legacy_set_tres := FileAccess.get_file_as_string(SAVE_PATH).replace(
		"_set_3 = \"regular-set-value\"",
		"_set = \"regular-set-value\"",
	).replace(
		"_choice_storage = \"oneof-label\"",
		"_label = \"oneof-label\"",
	)
	var set_writer := FileAccess.open(SAVE_PATH, FileAccess.WRITE)
	expect_equal(set_writer == null, false)
	set_writer.store_string(legacy_set_tres)
	set_writer.close()
	var loaded_set := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceResourceWithSetField
	expect_equal(loaded_set == null, false)
	expect_equal(loaded_set.get_set(), "regular-set-value")
	expect_equal(loaded_set.get_set_2(), "second-set-value")
	expect_equal(loaded_set.get_choice_case(), ResourceResourceWithSetField.ChoiceOneOf.LABEL)
	expect_equal(loaded_set.get_label(), "oneof-label")
	expect_equal(loaded_set.to_bytes(), set_msg.to_bytes())
	expect_equal(loaded_set.to_text(), set_msg.to_text())

	# Repeated and map fields named `set` restore untyped collections (as delivered
	# by Godot's binary .res loader when `_set` resolves to the virtual hook).
	var repeated_set_msg := ResourceResourceWithRepeatedSetField.new()
	var untyped_array: Array = ["alpha", "beta"]
	repeated_set_msg.set(&"_set", untyped_array)
	repeated_set_msg.set(&"_count", 17)
	repeated_set_msg._oneof_choice = ResourceResourceWithRepeatedSetField.ChoiceOneOf.COUNT
	expect_equal(repeated_set_msg.get_set(), ["alpha", "beta"] as Array[String])
	expect_equal(repeated_set_msg.get_count(), 17)
	# Self-assignment via `&"_set"` is a safe no-op that preserves elements.
	repeated_set_msg.set(&"_set", repeated_set_msg.get_set())
	expect_equal(repeated_set_msg.get_set(), ["alpha", "beta"] as Array[String])

	var map_set_msg := ResourceResourceWithMapSetField.new()
	var untyped_dict: Dictionary = {"hp": 100, "mp": 45}
	map_set_msg.set(&"_set", untyped_dict)
	map_set_msg.set(&"_count", 23)
	map_set_msg._oneof_choice = ResourceResourceWithMapSetField.ChoiceOneOf.COUNT
	expect_equal(map_set_msg.get_set().size(), 2)
	expect_equal(map_set_msg.get_set()["hp"], 100)
	expect_equal(map_set_msg.get_set()["mp"], 45)
	expect_equal(map_set_msg.get_count(), 23)
	map_set_msg.set(&"_set", map_set_msg.get_set())
	expect_equal(map_set_msg.get_set().size(), 2)
	_remove_saved_resource()


func _save_and_reload_categories(
	source: ResourceResourceOneofCategories,
	path: String,
) -> ResourceResourceOneofCategories:
	expect_equal(ResourceSaver.save(source, path), OK)
	var loaded := ResourceLoader.load(
		path,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceResourceOneofCategories
	expect_equal(loaded == null, false)
	expect_equal(loaded == source, false)
	expect_equal(loaded.to_bytes(), source.to_bytes())
	expect_equal(loaded.to_text(), source.to_text())
	return loaded


func test_all_oneof_categories_persist_across_tres_and_binary_res():
	for save_path in [SAVE_PATH, BINARY_SAVE_PATH]:
		_remove_saved_resource()

		# Unset case
		var unset_msg := ResourceResourceOneofCategories.new()
		unset_msg.set_choice_storage("regular-field")
		var loaded_unset := _save_and_reload_categories(unset_msg, save_path)
		expect_equal(loaded_unset.get_choice_storage(), "regular-field")
		expect_equal(loaded_unset.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.UNSET)
		expect_equal(loaded_unset.get_count(), 0)
		expect_equal(loaded_unset.get_label(), "")
		expect_equal(loaded_unset.get_active(), false)
		expect_equal(loaded_unset.get_weight(), 0.0)
		expect_equal(loaded_unset.get_raw(), PackedByteArray())
		expect_equal(loaded_unset.get_mode(), ResourceResourceMode.ResourceMode.RESOURCE_MODE_UNSPECIFIED)
		expect_equal(loaded_unset.get_child(), null)
		expect_equal(loaded_unset.get_name_pb(), "")

		# int32 non-zero and explicit zero
		for count_value in [42, 0]:
			var int_msg := ResourceResourceOneofCategories.new()
			int_msg.set_choice_storage("kept")
			int_msg.set_count(count_value)
			var loaded_int := _save_and_reload_categories(int_msg, save_path)
			expect_equal(loaded_int.get_choice_storage(), "kept")
			expect_equal(loaded_int.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.COUNT)
			expect_equal(loaded_int.has_count(), true)
			expect_equal(loaded_int.get_count(), count_value)

		# string
		var str_msg := ResourceResourceOneofCategories.new()
		str_msg.set_label("persisted-label")
		var loaded_str := _save_and_reload_categories(str_msg, save_path)
		expect_equal(loaded_str.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.LABEL)
		expect_equal(loaded_str.get_label(), "persisted-label")

		# bool (true and explicit false, preserving TYPE_BOOL)
		for bool_value in [true, false]:
			var bool_msg := ResourceResourceOneofCategories.new()
			bool_msg.set_active(bool_value)
			var loaded_bool := _save_and_reload_categories(bool_msg, save_path)
			expect_equal(loaded_bool.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.ACTIVE)
			expect_equal(loaded_bool.has_active(), true)
			expect_equal(loaded_bool.get_active(), bool_value)
			var bool_variant: Variant = loaded_bool.get_active()
			expect_equal(typeof(bool_variant), TYPE_BOOL)

		# float = 3.0 (whole number must remain TYPE_FLOAT) and 1.5
		for float_value in [3.0, 1.5]:
			var float_msg := ResourceResourceOneofCategories.new()
			float_msg.set_weight(float_value)
			var loaded_float := _save_and_reload_categories(float_msg, save_path)
			expect_equal(loaded_float.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.WEIGHT)
			expect_equal(typeof(loaded_float._choice_storage_2), TYPE_FLOAT)
			var float_variant: Variant = loaded_float.get_weight()
			expect_equal(typeof(float_variant), TYPE_FLOAT)
			expect_equal(is_equal_approx(loaded_float.get_weight(), float_value), true)

		# bytes (non-empty and empty)
		for raw_value in [PackedByteArray([10, 20, 30]), PackedByteArray()]:
			var bytes_msg := ResourceResourceOneofCategories.new()
			bytes_msg.set_raw(raw_value)
			var loaded_bytes := _save_and_reload_categories(bytes_msg, save_path)
			expect_equal(loaded_bytes.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.RAW)
			expect_equal(loaded_bytes.has_raw(), true)
			expect_equal(loaded_bytes.get_raw(), raw_value)

		# enum
		var enum_msg := ResourceResourceOneofCategories.new()
		enum_msg.set_mode(ResourceResourceMode.ResourceMode.RESOURCE_MODE_ACTIVE)
		var loaded_enum := _save_and_reload_categories(enum_msg, save_path)
		expect_equal(loaded_enum.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.MODE)
		expect_equal(loaded_enum.get_mode(), ResourceResourceMode.ResourceMode.RESOURCE_MODE_ACTIVE)

		# sub-Resource message
		var msg_arm := ResourceResourceOneofCategories.new()
		var child := ResourceResourceChild.new()
		child.set_value(77)
		msg_arm.set_child(child)
		var loaded_msg_arm := _save_and_reload_categories(msg_arm, save_path)
		expect_equal(loaded_msg_arm.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.CHILD)
		expect_equal(loaded_msg_arm.get_child() is ResourceResourceChild, true)
		expect_equal(loaded_msg_arm.get_child().get_value(), 77)

		# Native Resource method collision arm (`name` -> `set_name_pb` / `get_name_pb`)
		var native_arm := ResourceResourceOneofCategories.new()
		native_arm.set_name_pb("mangled-oneof-name")
		var loaded_native := _save_and_reload_categories(native_arm, save_path)
		expect_equal(loaded_native.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.NAME)
		expect_equal(loaded_native.has_name_pb(), true)
		expect_equal(loaded_native.get_name_pb(), "mangled-oneof-name")
		expect_equal(str(loaded_native).contains("name: mangled-oneof-name"), true)

	_remove_saved_resource()


func test_binary_res_round_trip_preserves_backing_fields_and_oneof_discriminator():
	_remove_saved_resource()
	var original := ResourceStoredMessage.new()
	original.set_name_pb("binary-res")
	original.set_level(0)
	original.set_payload(PackedByteArray([9, 8, 7]))
	original.set_mode(ResourceResourceMode.ResourceMode.RESOURCE_MODE_ACTIVE)
	original.add_tags("alpha")
	original.add_attributes("defense", 25)
	original.new_resource_child().set_value(19)
	original.set_count(0)

	expect_equal(ResourceSaver.save(original, BINARY_SAVE_PATH), OK)
	var loaded := ResourceLoader.load(
		BINARY_SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceStoredMessage
	expect_equal(loaded == null, false)
	expect_equal(loaded is ProtoResourceMessage, true)
	expect_equal(loaded is Resource, true)
	expect_equal(loaded.get_name_pb(), "binary-res")
	expect_equal(loaded.has_level(), true)
	expect_equal(loaded.get_level(), 0)
	expect_equal(loaded.get_payload(), PackedByteArray([9, 8, 7]))
	expect_equal(loaded.get_mode(), ResourceResourceMode.ResourceMode.RESOURCE_MODE_ACTIVE)
	expect_equal(loaded.get_tags(), ["alpha"] as Array[String])
	expect_equal(loaded.get_attributes()["defense"], 25)
	expect_equal(loaded.get_resource_child().get_value(), 19)
	expect_equal(loaded.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.COUNT)
	expect_equal(loaded.has_count(), true)
	expect_equal(loaded.get_count(), 0)
	expect_equal(loaded.to_bytes(), original.to_bytes())
	expect_equal(loaded.to_text(), original.to_text())
	_remove_saved_resource()


func test_empty_and_mixed_kind_nested_messages_preserve_type_hierarchy_and_round_trips():
	_remove_saved_resource()

	var empty_plain := ResourceEmptyPlainMessage.new()
	var empty_plain_variant: Variant = empty_plain
	expect_equal(empty_plain is ProtoMessage, true)
	expect_equal(empty_plain is RefCounted, true)
	expect_equal(empty_plain_variant is ProtoResourceMessage, false)
	expect_equal(empty_plain_variant is Resource, false)
	expect_equal(empty_plain.to_bytes(), PackedByteArray())
	expect_equal(empty_plain.from_bytes(PackedByteArray()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(empty_plain.to_text(), "")
	expect_equal(empty_plain.from_text(""), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(str(empty_plain), "EmptyPlainMessage {}")

	var empty_resource := ResourceEmptyResourceMessage.new()
	var empty_resource_variant: Variant = empty_resource
	expect_equal(empty_resource is ProtoResourceMessage, true)
	expect_equal(empty_resource is Resource, true)
	expect_equal(empty_resource_variant is ProtoMessage, false)
	expect_equal(empty_resource.to_bytes(), PackedByteArray())
	expect_equal(empty_resource.from_bytes(PackedByteArray()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(ResourceSaver.save(empty_resource, SAVE_PATH), OK)
	var loaded_empty := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceEmptyResourceMessage
	expect_equal(loaded_empty == null, false)
	expect_equal(loaded_empty is ProtoResourceMessage, true)
	expect_equal(loaded_empty is Resource, true)
	_remove_saved_resource()

	var plain_parent := ResourcePlainParentWithNestedResource.new()
	var plain_parent_variant: Variant = plain_parent
	expect_equal(plain_parent is ProtoMessage, true)
	expect_equal(plain_parent is RefCounted, true)
	expect_equal(plain_parent_variant is ProtoResourceMessage, false)
	expect_equal(plain_parent_variant is Resource, false)
	plain_parent.set_parent_id(44)
	var nested_resource := plain_parent.new_child()
	var nested_resource_variant: Variant = nested_resource
	expect_equal(nested_resource is ProtoResourceMessage, true)
	expect_equal(nested_resource is Resource, true)
	expect_equal(nested_resource_variant is ProtoMessage, false)
	nested_resource.set_label("nested-resource")
	nested_resource.set_rank(0)

	var decoded_plain_parent := ResourcePlainParentWithNestedResource.new()
	expect_equal(decoded_plain_parent.from_bytes(plain_parent.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_plain_parent.get_parent_id(), 44)
	expect_equal(decoded_plain_parent.get_child().get_label(), "nested-resource")
	expect_equal(decoded_plain_parent.get_child().has_rank(), true)
	expect_equal(decoded_plain_parent.get_child().get_rank(), 0)
	expect_equal(decoded_plain_parent.get_child() is ProtoResourceMessage, true)

	expect_equal(ResourceSaver.save(nested_resource, SAVE_PATH), OK)
	var loaded_nested_resource := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourcePlainParentWithNestedResourceNestedResource
	expect_equal(loaded_nested_resource == null, false)
	expect_equal(loaded_nested_resource.get_label(), "nested-resource")
	expect_equal(loaded_nested_resource.has_rank(), true)
	expect_equal(loaded_nested_resource.get_rank(), 0)
	_remove_saved_resource()

	var resource_parent := ResourceResourceParentWithNestedPlain.new()
	var resource_parent_variant: Variant = resource_parent
	expect_equal(resource_parent is ProtoResourceMessage, true)
	expect_equal(resource_parent is Resource, true)
	expect_equal(resource_parent_variant is ProtoMessage, false)
	resource_parent.set_title("parent-resource")
	var nested_plain := resource_parent.new_child()
	var nested_plain_variant: Variant = nested_plain
	expect_equal(nested_plain is ProtoMessage, true)
	expect_equal(nested_plain is RefCounted, true)
	expect_equal(nested_plain_variant is ProtoResourceMessage, false)
	expect_equal(nested_plain_variant is Resource, false)
	nested_plain.set_note("nested-plain")
	nested_plain.set_step(3)

	var text_decoded_resource_parent := ResourceResourceParentWithNestedPlain.new()
	expect_equal(text_decoded_resource_parent.from_text(resource_parent.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(text_decoded_resource_parent.get_title(), "parent-resource")
	expect_equal(text_decoded_resource_parent.get_child().get_note(), "nested-plain")
	expect_equal(text_decoded_resource_parent.get_child().get_step(), 3)
	expect_equal(text_decoded_resource_parent.get_child() is ProtoMessage, true)

	expect_equal(ResourceSaver.save(resource_parent, SAVE_PATH), OK)
	var loaded_resource_parent := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceResourceParentWithNestedPlain
	expect_equal(loaded_resource_parent == null, false)
	expect_equal(loaded_resource_parent is ProtoResourceMessage, true)
	expect_equal(loaded_resource_parent.get_title(), "parent-resource")
	_remove_saved_resource()


func _remove_saved_resource():
	for save_path in [SAVE_PATH, BINARY_SAVE_PATH]:
		var absolute_path := ProjectSettings.globalize_path(save_path)
		if FileAccess.file_exists(save_path):
			DirAccess.remove_absolute(absolute_path)
