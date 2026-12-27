extends VestTest

const SAVE_PATH := "user://gdproto-resource-round-trip.tres"


func test_tres_round_trip_preserves_protobuf_state():
	_remove_saved_resource()
	var original := ResourceStoredMessage.new()
	expect_equal(original is Resource, true)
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
	expect_equal(loaded.get_name_pb(), "stored")
	expect_equal(loaded.has_level(), true)
	expect_equal(loaded.get_level(), 0)
	expect_equal(loaded.get_payload(), PackedByteArray([1, 2, 3]))
	expect_equal(loaded.get_mode(), ResourceResourceMode.ResourceMode.RESOURCE_MODE_ACTIVE)
	expect_equal(loaded.get_tags(), ["one", "two"] as Array[String])
	expect_equal(loaded.get_attributes()["attack"], 12)
	expect_equal(loaded.get_ref_counted_child().get_value(), 7)
	var ref_counted_child: Variant = loaded.get_ref_counted_child()
	expect_equal(ref_counted_child is Resource, false)
	expect_equal(loaded.get_resource_child().get_value(), 8)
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
	expect_equal(saved_tres.contains("_label = \"hello\""), true)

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

	# Simulate a .tres written by an older build that persisted a non-default
	# inactive `_count = 42` alongside `_label = "stale-label"` and `_oneof_choice = 2`.
	var clean_tres := FileAccess.get_file_as_string(SAVE_PATH)
	var legacy_tres := clean_tres.replace(
		"_label = \"stale-label\"",
		"_count = 42\n_label = \"stale-label\"",
	)
	expect_equal(legacy_tres.contains("_count = 42"), true)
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

	loaded.set_count(7)
	expect_equal(loaded.get_choice_case(), ResourceStoredMessage.ChoiceOneOf.COUNT)
	expect_equal(loaded.has_count(), true)
	expect_equal(loaded.get_count(), 7)
	expect_equal(loaded.has_label(), false)
	expect_equal(loaded.get_label(), "")
	_remove_saved_resource()


func _remove_saved_resource():
	var absolute_path := ProjectSettings.globalize_path(SAVE_PATH)
	if FileAccess.file_exists(SAVE_PATH):
		DirAccess.remove_absolute(absolute_path)
