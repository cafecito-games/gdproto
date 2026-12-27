extends VestTest

const SAVE_PATH := "user://gdproto-no-text-resource.tres"
const BINARY_SAVE_PATH := "user://gdproto-no-text-resource.res"


func test_text_format_methods_omitted_and_debug_string_preserved():
	var empty := MessagesEmptyMessage.new()
	var empty_variant: Variant = empty
	expect_equal(empty is ProtoMessage, true)
	expect_equal(empty is RefCounted, true)
	expect_equal(empty_variant is ProtoResourceMessage, false)
	expect_equal(empty.has_method("to_text"), false)
	expect_equal(empty.has_method("from_text"), false)
	expect_equal(empty.has_method("to_bytes"), true)
	expect_equal(empty.has_method("from_bytes"), true)
	expect_equal(str(empty), "EmptyMessage {}")

	var host := MessagesNestedHost.new()
	expect_equal(host.has_method("to_text"), false)
	expect_equal(host.has_method("from_text"), false)
	host.new_outer().new_middle().new_inner().set_value(123)
	host.new_empty()

	var decoded_host := MessagesNestedHost.new()
	expect_equal(decoded_host.from_bytes(host.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_host.get_outer().get_middle().get_inner().get_value(), 123)
	expect_equal(str(decoded_host).contains("outer:"), true)

	var range_host := MessagesRangeBoundaryHost.new()
	range_host.set_leading_marker(9)
	range_host.new_child().set_note("in-place")
	range_host.new_empty_child()
	var mapped_child := MessagesRangeBoundaryChild.new()
	mapped_child.set_code(33)
	range_host.add_mapped_children("k", mapped_child)
	range_host.set_trailing_marker(19)
	var decoded_range_host := MessagesRangeBoundaryHost.new()
	expect_equal(decoded_range_host.from_bytes(range_host.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_range_host.get_leading_marker(), 9)
	expect_equal(decoded_range_host.get_child().get_note(), "in-place")
	expect_equal(decoded_range_host.get_empty_child() != null, true)
	expect_equal(decoded_range_host.get_mapped_children()["k"].get_code(), 33)
	expect_equal(decoded_range_host.get_trailing_marker(), 19)


func test_imported_messages_and_enums_binary_round_trip_without_text_format():
	var event := EventEvent.new()
	expect_equal(event.has_method("to_text"), false)
	expect_equal(event.has_method("from_text"), false)
	event.new_occurred_at().set_seconds(1700000000)
	event.set_color(SharedHue.Hue.BLUE)
	event.new_payload().set_data("binary-only")
	event.set_kind(SharedSourceKind.SourceKind.SYSTEM)

	var decoded := EventEvent.new()
	expect_equal(decoded.from_bytes(event.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_occurred_at().get_seconds(), 1700000000)
	expect_equal(decoded.get_color(), SharedHue.Hue.BLUE)
	expect_equal(decoded.get_payload().get_data(), "binary-only")
	expect_equal(decoded.get_source_case(), EventEvent.SourceOneOf.KIND)
	expect_equal(decoded.get_kind(), SharedSourceKind.SourceKind.SYSTEM)
	expect_equal(str(decoded).contains("Event {"), true)


func test_oneof_optional_collections_and_resource_without_text_format():
	var oneof_msg := OneofOneofHost.new()
	expect_equal(oneof_msg.has_method("to_text"), false)
	expect_equal(oneof_msg.has_method("from_text"), false)
	oneof_msg.set_number(5)
	oneof_msg.set_text("hello")
	expect_equal(oneof_msg.get_number(), 0)
	expect_equal(oneof_msg.get_text(), "hello")
	var decoded_oneof := OneofOneofHost.new()
	decoded_oneof.set_number(91)
	expect_equal(decoded_oneof.from_bytes(oneof_msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_oneof.get_choice_case(), OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(decoded_oneof.has_number(), false)
	expect_equal(decoded_oneof.get_number(), 0)
	expect_equal(decoded_oneof.has_text(), true)
	expect_equal(decoded_oneof.get_text(), "hello")

	var opt := OptionalOptionalScalars.new()
	expect_equal(opt.has_method("to_text"), false)
	opt.set_int_value(0)
	var decoded_opt := OptionalOptionalScalars.new()
	expect_equal(decoded_opt.from_bytes(opt.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_opt.has_int_value(), true)
	expect_equal(decoded_opt.get_int_value(), 0)

	var bag := CollectionsBag.new()
	expect_equal(bag.has_method("to_text"), false)
	bag.add_numbers(10)
	bag.add_labels("tag")
	bag.add_string_to_int("hp", 50)
	var decoded_bag := CollectionsBag.new()
	expect_equal(decoded_bag.from_bytes(bag.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_bag.get_numbers(), [10] as Array[int])
	expect_equal(decoded_bag.get_labels(), ["tag"] as Array[String])
	expect_equal(decoded_bag.get_string_to_int()["hp"], 50)

	_remove_saved_resource()
	var stored := ResourceStoredMessage.new()
	var stored_variant: Variant = stored
	expect_equal(stored is ProtoResourceMessage, true)
	expect_equal(stored is Resource, true)
	expect_equal(stored_variant is ProtoMessage, false)
	expect_equal(stored.has_method("to_text"), false)
	expect_equal(stored.has_method("from_text"), false)
	stored.set_name_pb("wire-only")
	stored.set_level(0)
	stored.set_count(9)
	expect_equal(ResourceSaver.save(stored, SAVE_PATH), OK)
	var loaded := ResourceLoader.load(
		SAVE_PATH,
		"",
		ResourceLoader.CACHE_MODE_IGNORE,
	) as ResourceStoredMessage
	expect_equal(loaded == null, false)
	expect_equal(loaded.get_name_pb(), "wire-only")
	expect_equal(loaded.has_level(), true)
	expect_equal(loaded.get_count(), 9)
	expect_equal(loaded.to_bytes(), stored.to_bytes())
	expect_equal(str(loaded).contains("StoredMessage {"), true)

	for save_path in [SAVE_PATH, BINARY_SAVE_PATH]:
		var float_stored := ResourceResourceOneofCategories.new()
		float_stored.set_choice_storage("no-text-regular")
		float_stored.set_weight(3.0)
		expect_equal(ResourceSaver.save(float_stored, save_path), OK)
		var loaded_float := ResourceLoader.load(
			save_path,
			"",
			ResourceLoader.CACHE_MODE_IGNORE,
		) as ResourceResourceOneofCategories
		expect_equal(loaded_float == null, false)
		expect_equal(loaded_float.get_choice_storage(), "no-text-regular")
		expect_equal(loaded_float.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.WEIGHT)
		expect_equal(typeof(loaded_float._choice_storage_2), TYPE_FLOAT)
		expect_equal(is_equal_approx(loaded_float.get_weight(), 3.0), true)
		expect_equal(loaded_float.to_bytes(), float_stored.to_bytes())

		var child_stored := ResourceResourceOneofCategories.new()
		var child := ResourceResourceChild.new()
		child.set_value(19)
		child_stored.set_child(child)
		expect_equal(ResourceSaver.save(child_stored, save_path), OK)
		var loaded_child := ResourceLoader.load(
			save_path,
			"",
			ResourceLoader.CACHE_MODE_IGNORE,
		) as ResourceResourceOneofCategories
		expect_equal(loaded_child == null, false)
		expect_equal(loaded_child.get_choice_case(), ResourceResourceOneofCategories.ChoiceOneOf.CHILD)
		expect_equal(loaded_child.get_child().get_value(), 19)
		expect_equal(loaded_child.to_bytes(), child_stored.to_bytes())

	_remove_saved_resource()


func _remove_saved_resource():
	for path in [SAVE_PATH, BINARY_SAVE_PATH]:
		var absolute_path := ProjectSettings.globalize_path(path)
		if FileAccess.file_exists(path):
			DirAccess.remove_absolute(absolute_path)
