extends VestTest

func test_empty_message_round_trip():
	var msg := MessagesEmptyMessage.new()
	var bytes := msg.to_bytes()
	expect_equal(bytes.size(), 0)

	var decoded := MessagesEmptyMessage.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)

func test_deeply_nested_round_trip():
	var host := MessagesNestedHost.new()
	var outer := host.new_outer()
	var middle := outer.new_middle()
	var inner := middle.new_inner()
	inner.set_value(42)

	var bytes := host.to_bytes()
	var decoded := MessagesNestedHost.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_outer().get_middle().get_inner().get_value(), 42)

func test_self_reference_round_trip():
	var head := MessagesLinkedListNode.new()
	head.set_value(1)
	var second := head.new_next()
	second.set_value(2)
	var third := second.new_next()
	third.set_value(3)

	var bytes := head.to_bytes()
	var decoded := MessagesLinkedListNode.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_value(), 1)
	expect_equal(decoded.get_next().get_value(), 2)
	expect_equal(decoded.get_next().get_next().get_value(), 3)

func test_deeply_nested_round_trip_text():
	var host := MessagesNestedHost.new()
	var outer := host.new_outer()
	var middle := outer.new_middle()
	var inner := middle.new_inner()
	inner.set_value(7)

	var text := host.to_text()
	var decoded := MessagesNestedHost.new()
	expect_equal(decoded.from_text(text), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_outer().get_middle().get_inner().get_value(), 7)


func test_four_level_deep_tree_with_nonzero_offsets_and_siblings():
	var batch := MessagesDeepTreeBatch.new()
	batch.set_tick(9001)
	batch.set_batch_footer("end-of-batch")

	var primary := batch.new_primary_group()
	primary.set_group_name("alpha")
	primary.set_group_footer(77)

	var first_event := primary.add_events()
	first_event.set_sequence(10)
	first_event.set_tag("ev-10")
	var first_delta := first_event.new_primary_delta()
	first_delta.set_before_value(-40)
	first_delta.set_action("move")
	first_delta.set_after_value(1024)
	var extra_delta := first_event.add_extra_deltas()
	extra_delta.set_before_value(1)
	extra_delta.set_action("boost")
	extra_delta.set_after_value(2)

	var keyed_event := MessagesDeepTreeEvent.new()
	keyed_event.set_sequence(20)
	keyed_event.set_tag("ev-keyed")
	var keyed_delta := keyed_event.new_primary_delta()
	keyed_delta.set_before_value(300)
	keyed_delta.set_action("spawn")
	keyed_delta.set_after_value(600)
	primary.add_keyed_events("spawn_key", keyed_event)

	var secondary := batch.add_groups()
	secondary.set_group_name("beta")
	secondary.set_group_footer(88)
	var beta_event := secondary.add_events()
	beta_event.set_sequence(30)
	beta_event.set_tag("ev-beta")
	var beta_delta := beta_event.new_primary_delta()
	beta_delta.set_before_value(5)
	beta_delta.set_action("heal")
	beta_delta.set_after_value(99)

	var decoded_binary := MessagesDeepTreeBatch.new()
	expect_equal(decoded_binary.from_bytes(batch.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_binary.get_tick(), 9001)
	expect_equal(decoded_binary.get_batch_footer(), "end-of-batch")
	expect_equal(decoded_binary.get_primary_group().get_group_name(), "alpha")
	expect_equal(decoded_binary.get_primary_group().get_group_footer(), 77)
	expect_equal(decoded_binary.get_primary_group().get_events().size(), 1)
	expect_equal(decoded_binary.get_primary_group().get_events()[0].get_sequence(), 10)
	expect_equal(decoded_binary.get_primary_group().get_events()[0].get_tag(), "ev-10")
	expect_equal(decoded_binary.get_primary_group().get_events()[0].get_primary_delta().get_before_value(), -40)
	expect_equal(decoded_binary.get_primary_group().get_events()[0].get_primary_delta().get_action(), "move")
	expect_equal(decoded_binary.get_primary_group().get_events()[0].get_primary_delta().get_after_value(), 1024)
	expect_equal(decoded_binary.get_primary_group().get_events()[0].get_extra_deltas().size(), 1)
	expect_equal(decoded_binary.get_primary_group().get_events()[0].get_extra_deltas()[0].get_action(), "boost")
	expect_equal(decoded_binary.get_primary_group().get_keyed_events()["spawn_key"].get_primary_delta().get_action(), "spawn")
	expect_equal(decoded_binary.get_primary_group().get_keyed_events()["spawn_key"].get_tag(), "ev-keyed")
	expect_equal(decoded_binary.get_groups().size(), 1)
	expect_equal(decoded_binary.get_groups()[0].get_group_name(), "beta")
	expect_equal(decoded_binary.get_groups()[0].get_group_footer(), 88)
	expect_equal(decoded_binary.get_groups()[0].get_events()[0].get_primary_delta().get_after_value(), 99)

	var text_batch := MessagesDeepTreeBatch.new()
	text_batch.set_tick(9001)
	text_batch.set_batch_footer("end-of-batch")
	var text_group := text_batch.new_primary_group()
	text_group.set_group_name("alpha")
	text_group.set_group_footer(77)
	var text_event := text_group.add_events()
	text_event.set_sequence(10)
	text_event.set_tag("ev-10")
	var text_delta := text_event.new_primary_delta()
	text_delta.set_before_value(-40)
	text_delta.set_action("move")
	text_delta.set_after_value(1024)

	var decoded_text := MessagesDeepTreeBatch.new()
	expect_equal(decoded_text.from_text(text_batch.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_text.to_bytes(), text_batch.to_bytes())


func test_nonzero_offset_nested_repeated_map_oneof_and_empty_messages():
	var host := MessagesRangeBoundaryHost.new()
	host.set_leading_marker(111)
	host.set_leading_label("before")

	var single_child := host.new_child()
	single_child.set_code(-42)
	single_child.set_checksum(0x12345678)
	single_child.set_stamp(0x0102030405060708)
	single_child.set_note("single")
	single_child.add_packed_values(10)
	single_child.add_packed_values(-20)
	single_child.add_packed_checksums(0xdeadbeef)

	host.new_empty_child()

	var repeated_first := host.add_repeated_children()
	repeated_first.set_code(1)
	repeated_first.set_note("rep-1")
	var repeated_empty_payload := host.add_repeated_children()
	expect_equal(repeated_empty_payload.to_bytes().size(), 0)
	var repeated_third := host.add_repeated_children()
	repeated_third.set_code(3)
	repeated_third.set_note("rep-3")

	host.add_repeated_empty()
	host.add_repeated_empty()

	var mapped_first := MessagesRangeBoundaryChild.new()
	mapped_first.set_code(501)
	mapped_first.set_note("map-a")
	host.add_mapped_children("a", mapped_first)

	var mapped_default := MessagesRangeBoundaryChild.new()
	host.add_mapped_children("empty_payload", mapped_default)

	host.add_mapped_empty("e1", MessagesEmptyMessage.new())
	host.add_mapped_empty("e2", MessagesEmptyMessage.new())

	var oneof_child := MessagesRangeBoundaryChild.new()
	oneof_child.set_code(808)
	oneof_child.set_note("active-oneof")
	host.set_oneof_child(oneof_child)

	host.set_trailing_marker(999)
	host.set_trailing_label("after")

	var decoded := MessagesRangeBoundaryHost.new()
	expect_equal(decoded.from_bytes(host.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_leading_marker(), 111)
	expect_equal(decoded.get_leading_label(), "before")
	expect_equal(decoded.get_child().get_code(), -42)
	expect_equal(decoded.get_child().get_checksum(), 0x12345678)
	expect_equal(decoded.get_child().get_stamp(), 0x0102030405060708)
	expect_equal(decoded.get_child().get_note(), "single")
	expect_equal(decoded.get_child().get_packed_values(), [10, -20] as Array[int])
	expect_equal(decoded.get_child().get_packed_checksums(), [0xdeadbeef] as Array[int])
	expect_equal(decoded.get_empty_child() != null, true)
	expect_equal(decoded.get_repeated_children().size(), 3)
	expect_equal(decoded.get_repeated_children()[0].get_code(), 1)
	expect_equal(decoded.get_repeated_children()[0].get_note(), "rep-1")
	expect_equal(decoded.get_repeated_children()[1].get_code(), 0)
	expect_equal(decoded.get_repeated_children()[1].get_note(), "")
	expect_equal(decoded.get_repeated_children()[2].get_code(), 3)
	expect_equal(decoded.get_repeated_children()[2].get_note(), "rep-3")
	expect_equal(decoded.get_repeated_empty().size(), 2)
	expect_equal(decoded.get_repeated_empty()[0] != null, true)
	expect_equal(decoded.get_repeated_empty()[1] != null, true)
	expect_equal(decoded.get_mapped_children()["a"].get_code(), 501)
	expect_equal(decoded.get_mapped_children()["a"].get_note(), "map-a")
	expect_equal(decoded.get_mapped_children()["empty_payload"].get_code(), 0)
	expect_equal(decoded.get_mapped_empty()["e1"] != null, true)
	expect_equal(decoded.get_mapped_empty()["e2"] != null, true)
	expect_equal(decoded.get_choice_case(), MessagesRangeBoundaryHost.ChoiceOneOf.ONEOF_CHILD)
	expect_equal(decoded.get_oneof_child().get_code(), 808)
	expect_equal(decoded.get_oneof_child().get_note(), "active-oneof")
	expect_equal(decoded.get_trailing_marker(), 999)
	expect_equal(decoded.get_trailing_label(), "after")


func test_child_range_bounds_enforced_against_child_end_not_parent_buffer_size():
	# Child declared length overruns parent remaining bytes -> LENGTH_DELIMITED_SIZE_MISMATCH.
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([0x08, 0x07, 0x1a, 0x05, 0x08, 0x01])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([0x08, 0x07, 0x22, 0x03, 0x00])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([0x08, 0x07, 0x2a, 0x05, 0x08, 0x01])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([0x08, 0x07, 0x3a, 0x08, 0x0a, 0x01, 0x6b])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)

	# Map entry message value claims msg_len = 5 with only 1 byte left in entry,
	# while parent buffer has 8 trailing sibling bytes -> LENGTH_DELIMITED_SIZE_MISMATCH.
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x08, 0x07,
			0x3a, 0x06, 0x0a, 0x01, 0x6b, 0x12, 0x05, 0x08,
			0x58, 0x2a, 0x62, 0x04, 0x74, 0x61, 0x69, 0x6c,
		])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)

	# Truncated varint (0x80) at child end right before parent's valid sibling tag (0x58, 0x2a)
	# must fail with VARINT_NOT_FOUND rather than reading data[end].
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x08, 0x01,
			0x1a, 0x02, 0x08, 0x80,
			0x58, 0x2a,
		])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)

	# Truncated fixed32 and fixed64 at child end with ample parent sibling bytes
	# must fail with PARSE_INCOMPLETE rather than reading into sibling data.
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x08, 0x01,
			0x1a, 0x03, 0x15, 0xaa, 0xbb,
			0x58, 0x2a, 0x62, 0x04, 0x74, 0x61, 0x69, 0x6c,
		])),
		ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x08, 0x01,
			0x1a, 0x05, 0x19, 0x01, 0x02, 0x03, 0x04,
			0x58, 0x2a, 0x62, 0x06, 0x73, 0x69, 0x62, 0x6c, 0x69, 0x6e,
		])),
		ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE,
	)

	# Child inner string claiming length 4 when only 1 byte remains in child,
	# followed by parent sibling bytes -> LENGTH_DELIMITED_SIZE_MISMATCH.
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x08, 0x01,
			0x1a, 0x03, 0x22, 0x04, 0x61,
			0x58, 0x2a, 0x62, 0x02, 0x6f, 0x6b,
		])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)

	# Packed repeated varint and fixed32 truncated at end_offset before child's own trailing field,
	# and packed payloads whose declared length exceeds remaining bytes (both top-level and inside child).
	expect_equal(
		MessagesRangeBoundaryChild.new().from_bytes(PackedByteArray([0x32, 0x04, 0xaa, 0xbb])),
		ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE,
	)
	expect_equal(
		MessagesRangeBoundaryChild.new().from_bytes(PackedByteArray([0x2a, 0x04, 0x01])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)
	expect_equal(
		MessagesRangeBoundaryChild.new().from_bytes(PackedByteArray([
			0x2a, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01,
		])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x1a, 0x04, 0x32, 0x04, 0xaa, 0xbb,
			0x58, 0x2a, 0x62, 0x04, 0x74, 0x61, 0x69, 0x6c,
		])),
		ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x1a, 0x03, 0x2a, 0x04, 0x01,
			0x58, 0x2a, 0x62, 0x04, 0x74, 0x61, 0x69, 0x6c,
		])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x1a, 0x05, 0x2a, 0x01, 0x80, 0x08, 0x07,
		])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x1a, 0x06, 0x32, 0x02, 0xaa, 0xbb, 0x08, 0x07,
		])),
		ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE,
	)

	# Unknown fixed64, unknown fixed32, and unknown length-delimited fields inside child
	# overrunning child end into parent sibling bytes.
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x1a, 0x05, 0x99, 0x06, 0x01, 0x02, 0x03,
			0x58, 0x2a, 0x62, 0x06, 0x73, 0x69, 0x62, 0x6c, 0x69, 0x6e,
		])),
		ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x1a, 0x04, 0x9d, 0x06, 0x01, 0x02,
			0x58, 0x2a, 0x62, 0x04, 0x74, 0x61, 0x69, 0x6c,
		])),
		ProtoCoreUtils.ProtobufError.PARSE_INCOMPLETE,
	)
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x1a, 0x04, 0x9a, 0x06, 0x05, 0xaa,
			0x58, 0x2a, 0x62, 0x04, 0x74, 0x61, 0x69, 0x6c,
		])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)

	# Negative 64-bit varint length prefix (-1 encoded as 10-byte varint) at nonzero offset
	# must fail with LENGTH_DELIMITED_SIZE_MISMATCH instead of moving offset backwards.
	expect_equal(
		MessagesRangeBoundaryHost.new().from_bytes(PackedByteArray([
			0x08, 0x2a,
			0x1a, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01,
			0x58, 0x01,
		])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)

	# Truncated oneof message child at nonzero offset preserves previously active arm.
	var preserved := MessagesRangeBoundaryHost.new()
	preserved.set_oneof_code(77)
	expect_equal(
		preserved.from_bytes(PackedByteArray([0x08, 0x05, 0x4a, 0x02, 0x08, 0x80, 0x58, 0x09])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)
	expect_equal(preserved.get_choice_case(), MessagesRangeBoundaryHost.ChoiceOneOf.ONEOF_CODE)
	expect_equal(preserved.get_oneof_code(), 77)
