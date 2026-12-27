extends VestTest

func test_repeated_scalars_round_trip():
	var bag := CollectionsBag.new()
	bag.add_numbers(10)
	bag.add_numbers(20)
	bag.add_numbers(30)
	bag.add_labels("one")
	bag.add_labels("two")

	var bytes := bag.to_bytes()
	var decoded := CollectionsBag.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_numbers(), [10, 20, 30] as Array[int])
	expect_equal(decoded.get_labels(), ["one", "two"] as Array[String])

func test_repeated_messages_round_trip():
	var bag := CollectionsBag.new()
	var first := bag.add_items()
	first.set_id(1)
	first.set_name("first")
	var second := bag.add_items()
	second.set_id(2)
	second.set_name("second")

	var bytes := bag.to_bytes()
	var decoded := CollectionsBag.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	var got := decoded.get_items()
	expect_equal(got.size(), 2)
	expect_equal(got[0].get_id(), 1)
	expect_equal(got[0].get_name(), "first")
	expect_equal(got[1].get_id(), 2)
	expect_equal(got[1].get_name(), "second")

func test_scalar_keyed_maps_round_trip():
	var bag := CollectionsBag.new()
	bag.add_string_to_int("a", 1)
	bag.add_string_to_int("b", 2)
	bag.add_int_to_string(7, "seven")
	bag.add_int64_to_double(10, 1.5)
	bag.add_int64_to_double(20, 2.5)
	bag.add_bool_to_string(true, "yes")
	bag.add_bool_to_string(false, "no")

	var bytes := bag.to_bytes()
	var decoded := CollectionsBag.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)

	var s2i := decoded.get_string_to_int()
	expect_equal(s2i["a"], 1)
	expect_equal(s2i["b"], 2)

	var i2s := decoded.get_int_to_string()
	expect_equal(i2s[7], "seven")

	var i64d := decoded.get_int64_to_double()
	expect_equal(i64d[10], 1.5)
	expect_equal(i64d[20], 2.5)

	var b2s := decoded.get_bool_to_string()
	expect_equal(b2s[true], "yes")
	expect_equal(b2s[false], "no")

func test_message_valued_map_round_trip():
	var bag := CollectionsBag.new()
	var item := CollectionsItemEntry.new()
	item.set_id(99)
	item.set_name("named")
	bag.add_string_to_message("k", item)

	var bytes := bag.to_bytes()
	var decoded := CollectionsBag.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	var m := decoded.get_string_to_message()
	expect_equal(m["k"].get_id(), 99)
	expect_equal(m["k"].get_name(), "named")


func test_interleaved_nested_messages_and_map_truncation_errors():
	# Interleave nested messages, message-valued maps, scalar maps, and trailing
	# varints in one wire buffer to verify child decodes never clobber parent state.
	var first_chunk := CollectionsBag.new()
	var child_item := first_chunk.add_items()
	child_item.set_id(300)
	child_item.set_name("nested-item")
	var map_item := CollectionsItemEntry.new()
	map_item.set_id(-500)
	map_item.set_name("map-nested")
	first_chunk.add_string_to_message("nested", map_item)

	var second_chunk := CollectionsBag.new()
	second_chunk.add_numbers(-1)
	second_chunk.add_numbers(16384)
	second_chunk.add_string_to_int("after_nested", 777)

	var combined := PackedByteArray()
	combined.append_array(first_chunk.to_bytes())
	combined.append_array(second_chunk.to_bytes())

	var decoded := CollectionsBag.new()
	expect_equal(decoded.from_bytes(combined), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_items().size(), 1)
	expect_equal(decoded.get_items()[0].get_id(), 300)
	expect_equal(decoded.get_items()[0].get_name(), "nested-item")
	expect_equal(decoded.get_string_to_message()["nested"].get_id(), -500)
	expect_equal(decoded.get_numbers(), [-1, 16384] as Array[int])
	expect_equal(decoded.get_string_to_int()["after_nested"], 777)

	# Map entry (string_to_int = field 4, wire type 2 => 0x22) with truncated entry tag -> VARINT_NOT_FOUND.
	expect_equal(
		CollectionsBag.new().from_bytes(PackedByteArray([0x22, 0x01, 0x80])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)

	# Map entry with key tag 0x0a and truncated string length prefix -> LENGTH_DELIMITED_SIZE_NOT_FOUND.
	expect_equal(
		CollectionsBag.new().from_bytes(PackedByteArray([0x22, 0x02, 0x0a, 0x80])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_NOT_FOUND,
	)


func test_large_map_entries_exceeding_single_byte_length_prefix_round_trip():
	var bag := CollectionsBag.new()
	var large_value := "payload_segment_".repeat(16)
	var large_item := CollectionsItemEntry.new()
	large_item.set_id(16384)
	large_item.set_name("nested_entry_".repeat(20))
	bag.add_int_to_string(42, large_value)
	bag.add_int_to_string(7, "short")
	bag.add_string_to_message("large_entry", large_item)

	var decoded := CollectionsBag.new()
	expect_equal(decoded.from_bytes(bag.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_int_to_string()[42], large_value)
	expect_equal(decoded.get_int_to_string()[7], "short")
	expect_equal(decoded.get_string_to_message()["large_entry"].get_id(), 16384)
	expect_equal(decoded.get_string_to_message()["large_entry"].get_name(), large_item.get_name())
