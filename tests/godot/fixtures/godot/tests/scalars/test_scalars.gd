extends VestTest

func _populate(msg: ScalarsAllScalars) -> void:
	msg.set_v_int32(-2147483648)
	msg.set_v_int64(-9223372036854775808)
	msg.set_v_uint32(4294967295)
	msg.set_v_uint64(9223372036854775807) # GDScript int is signed 64-bit; uint64 max won't fit.
	msg.set_v_sint32(-1)
	msg.set_v_sint64(-2)
	msg.set_v_fixed32(123456)
	msg.set_v_fixed64(7890123)
	msg.set_v_sfixed32(-321)
	msg.set_v_sfixed64(-987)
	msg.set_v_float(1.5)
	msg.set_v_double(3.141592653589793)
	msg.set_v_bool(true)
	msg.set_v_string("héllo, 世界")
	msg.set_v_bytes(PackedByteArray([0, 1, 2, 255]))
	msg.add_packed_ints(1)
	msg.add_packed_ints(2)
	msg.add_packed_ints(3)

func _expect_populated(msg: ScalarsAllScalars) -> void:
	expect_equal(msg.get_v_int32(), -2147483648)
	expect_equal(msg.get_v_int64(), -9223372036854775808)
	expect_equal(msg.get_v_uint32(), 4294967295)
	expect_equal(msg.get_v_uint64(), 9223372036854775807)
	expect_equal(msg.get_v_sint32(), -1)
	expect_equal(msg.get_v_sint64(), -2)
	expect_equal(msg.get_v_fixed32(), 123456)
	expect_equal(msg.get_v_fixed64(), 7890123)
	expect_equal(msg.get_v_sfixed32(), -321)
	expect_equal(msg.get_v_sfixed64(), -987)
	expect_equal(msg.get_v_float(), 1.5)
	expect_equal(msg.get_v_double(), 3.141592653589793)
	expect_equal(msg.get_v_bool(), true)
	expect_equal(msg.get_v_string(), "héllo, 世界")
	expect_equal(msg.get_v_bytes(), PackedByteArray([0, 1, 2, 255]))
	expect_equal(msg.get_packed_ints(), [1, 2, 3] as Array[int])

func test_default_values_round_trip_binary():
	var msg := ScalarsAllScalars.new()
	var bytes := msg.to_bytes()
	# proto3 omits scalar defaults, so the wire form is empty.
	expect_equal(bytes.size(), 0)

	var decoded := ScalarsAllScalars.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_v_int32(), 0)
	expect_equal(decoded.get_v_string(), "")
	expect_equal(decoded.get_v_bool(), false)
	expect_equal(decoded.get_v_bytes(), PackedByteArray())

func test_extreme_values_round_trip_binary():
	var msg := ScalarsAllScalars.new()
	_populate(msg)
	var bytes := msg.to_bytes()

	var decoded := ScalarsAllScalars.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_expect_populated(decoded)

func test_extreme_values_round_trip_text():
	# Bytes go through to_utf8_buffer in from_text, so we use a UTF-8 payload
	# here. Non-UTF-8 byte sequences are still binary-only.
	var msg := ScalarsAllScalars.new()
	_populate(msg)
	msg.set_v_bytes("ascii".to_utf8_buffer())
	var text := msg.to_text()

	var decoded := ScalarsAllScalars.new()
	expect_equal(decoded.from_text(text), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_v_int32(), -2147483648)
	expect_equal(decoded.get_v_string(), "héllo, 世界")
	expect_equal(decoded.get_v_bool(), true)
	expect_equal(decoded.get_packed_ints(), [1, 2, 3] as Array[int])
	expect_equal(decoded.get_v_bytes(), "ascii".to_utf8_buffer())


func test_bytes_text_format_preserves_empty_and_non_utf8_behavior():
	# Default empty bytes elide from text output and parse back as empty.
	var empty_msg := ScalarsAllScalars.new()
	expect_equal(empty_msg.to_text(), "")
	var parsed_default := ScalarsAllScalars.new()
	expect_equal(parsed_default.from_text(empty_msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(parsed_default.get_v_bytes(), PackedByteArray())

	# Explicit empty string literal for bytes parses to an empty PackedByteArray.
	var parsed_explicit_empty := ScalarsAllScalars.new()
	parsed_explicit_empty.set_v_bytes("prefilled".to_utf8_buffer())
	expect_equal(parsed_explicit_empty.from_text('v_bytes: ""\n'), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(parsed_explicit_empty.get_v_bytes(), PackedByteArray())

	# Non-UTF-8 byte sequences preserve the existing escape_bytes_text_format ->
	# parse_string_literal -> String.to_utf8_buffer() text behavior identically.
	var non_utf8 := PackedByteArray([128, 200, 255])
	var raw_msg := ScalarsAllScalars.new()
	raw_msg.set_v_bytes(non_utf8)
	var raw_text := raw_msg.to_text()
	expect_equal(raw_text, "v_bytes: \"\\x80\\xc8\\xff\"\n")
	var parsed_non_utf8 := ScalarsAllScalars.new()
	expect_equal(parsed_non_utf8.from_text(raw_text), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	var legacy_parsed: Dictionary[String, Variant] = ProtoCoreUtils.parse_string_literal('"\\x80\\xc8\\xff"', 0)
	expect_equal(parsed_non_utf8.get_v_bytes(), (legacy_parsed["value"] as String).to_utf8_buffer())
	expect_equal(parsed_non_utf8.get_v_bytes(), PackedByteArray([194, 128, 195, 136, 195, 191]))

	# Multiple bytes fields in one message round-trip independently through text.
	var multi := ScalarsMultiBytes.new()
	multi.set_first_bytes("alpha".to_utf8_buffer())
	multi.set_second_bytes("beta".to_utf8_buffer())
	var decoded_multi := ScalarsMultiBytes.new()
	expect_equal(decoded_multi.from_text(multi.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_multi.get_first_bytes(), "alpha".to_utf8_buffer())
	expect_equal(decoded_multi.get_second_bytes(), "beta".to_utf8_buffer())


func test_varint_edge_cases_and_truncation_errors():
	# 10-byte negative varints round-trip cleanly through base-class instance state.
	var negative_message := ScalarsAllScalars.new()
	negative_message.set_v_int32(-1)
	negative_message.set_v_int64(-9223372036854775808)
	var decoded_negative := ScalarsAllScalars.new()
	expect_equal(decoded_negative.from_bytes(negative_message.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_negative.get_v_int32(), -1)
	expect_equal(decoded_negative.get_v_int64(), -9223372036854775808)

	# Truncated field tag -> VARINT_NOT_FOUND.
	expect_equal(
		ScalarsAllScalars.new().from_bytes(PackedByteArray([0x80])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)

	# Truncated scalar varint value -> VARINT_NOT_FOUND.
	expect_equal(
		ScalarsAllScalars.new().from_bytes(PackedByteArray([0x08, 0x80, 0x80])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)

	# Overlong 11-byte varint -> VARINT_NOT_FOUND.
	expect_equal(
		ScalarsAllScalars.new().from_bytes(
			PackedByteArray([0x08, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01])
		),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)

	# Truncated length prefix on v_string (field 14, wire type 2 => 0x72) -> LENGTH_DELIMITED_SIZE_NOT_FOUND.
	expect_equal(
		ScalarsAllScalars.new().from_bytes(PackedByteArray([0x72, 0x80])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_NOT_FOUND,
	)

	# Short length-delimited payload -> LENGTH_DELIMITED_SIZE_MISMATCH.
	expect_equal(
		ScalarsAllScalars.new().from_bytes(PackedByteArray([0x72, 0x04, 0x61])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)

	# Truncated packed repeated length prefix on packed_ints (field 16, wire type 2 => 0x82, 0x01).
	expect_equal(
		ScalarsAllScalars.new().from_bytes(PackedByteArray([0x82, 0x01, 0x80])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_NOT_FOUND,
	)
	expect_equal(
		ScalarsAllScalars.new().from_bytes(PackedByteArray([0x82, 0x01, 0x01, 0x80])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)

	# Unknown varint (field 99, wire type 0 => 0x98, 0x06) and unknown length-delimited
	# (field 99, wire type 2 => 0x9a, 0x06) skip cleanly and preserve trailing fields.
	var with_unknowns := PackedByteArray([
		0x98, 0x06, 0xac, 0x02,
		0x9a, 0x06, 0x02, 0xde, 0xad,
		0x08, 0x2a,
	])
	var decoded_unknowns := ScalarsAllScalars.new()
	expect_equal(decoded_unknowns.from_bytes(with_unknowns), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_unknowns.get_v_int32(), 42)

	expect_equal(
		ScalarsAllScalars.new().from_bytes(PackedByteArray([0x98, 0x06, 0x80])),
		ProtoCoreUtils.ProtobufError.VARINT_NOT_FOUND,
	)
	expect_equal(
		ScalarsAllScalars.new().from_bytes(PackedByteArray([0x9a, 0x06, 0x80])),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_NOT_FOUND,
	)

	# Public static ProtoCoreUtils.decode_varint stays backward-compatible.
	var legacy_ok: Dictionary[String, int] = ProtoCoreUtils.decode_varint(PackedByteArray([0xac, 0x02]), 0)
	expect_equal(legacy_ok["value"], 300)
	expect_equal(legacy_ok["size"], 2)
	var legacy_error: Dictionary[String, int] = ProtoCoreUtils.decode_varint(PackedByteArray([0x80]), 0)
	expect_equal(legacy_error["value"], 0)
	expect_equal(legacy_error["size"], -1)


func test_varint_width_and_zigzag_boundaries_round_trip():
	var varint_boundaries := [
		0,
		1,
		127,
		128,
		300,
		16383,
		16384,
		2097151,
		2097152,
		268435455,
		268435456,
		9223372036854775807,
		-1,
		-128,
		-16384,
		-9223372036854775808,
	]
	for boundary_value in varint_boundaries:
		var message := ScalarsAllScalars.new()
		message.set_v_int64(boundary_value)
		message.set_v_sint64(boundary_value)
		message.add_packed_ints(127)
		message.add_packed_ints(128)
		message.add_packed_ints(16383)
		message.add_packed_ints(16384)
		var decoded := ScalarsAllScalars.new()
		expect_equal(decoded.from_bytes(message.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		expect_equal(decoded.get_v_int64(), boundary_value)
		expect_equal(decoded.get_v_sint64(), boundary_value)
		expect_equal(decoded.get_packed_ints(), [127, 128, 16383, 16384] as Array[int])

	for sint32_value in [0, 1, -1, 127, -128, 16383, -16384, 2147483647, -2147483648]:
		var message := ScalarsAllScalars.new()
		message.set_v_sint32(sint32_value)
		var decoded := ScalarsAllScalars.new()
		expect_equal(decoded.from_bytes(message.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		expect_equal(decoded.get_v_sint32(), sint32_value)

	var long_string := "x".repeat(300)
	var long_bytes := PackedByteArray()
	long_bytes.resize(300)
	long_bytes[0] = 0x42
	long_bytes[299] = 0x99
	var large_payload_message := ScalarsAllScalars.new()
	large_payload_message.set_v_string(long_string)
	large_payload_message.set_v_bytes(long_bytes)
	var decoded_large := ScalarsAllScalars.new()
	expect_equal(decoded_large.from_bytes(large_payload_message.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_large.get_v_string(), long_string)
	expect_equal(decoded_large.get_v_bytes(), long_bytes)


func test_text_format_escaping_unescaping_and_number_digit_boundaries():
	# Clean strings take the zero-copy fast path while escaped strings preserve all escapes.
	expect_equal(ProtoCoreUtils.escape_string_text_format("plain_identifier_123"), "plain_identifier_123")
	expect_equal(ProtoCoreUtils.unescape_string_text_format("plain_identifier_123"), "plain_identifier_123")

	var tricky_string := "line1\nline2\r\t\"quoted\"\\slash" + char(0x07) + "héllo"
	var escaped := ProtoCoreUtils.escape_string_text_format(tricky_string)
	expect_equal(ProtoCoreUtils.unescape_string_text_format(escaped), tricky_string)

	var parsed_literal: Dictionary[String, Variant] = ProtoCoreUtils.parse_string_literal('"' + escaped + '" rest', 0)
	expect_equal(parsed_literal["value"], tricky_string)
	expect_equal(parsed_literal["pos"], escaped.length() + 2)

	# 18-digit and 19-digit signed integers exercise both direct accumulation and substring fallback.
	for int64_boundary in [
		0,
		999999999999999999,
		-999999999999999999,
		1000000000000000000,
		-1000000000000000000,
		9223372036854775807,
		-9223372036854775808,
	]:
		var msg := ScalarsAllScalars.new()
		msg.set_v_int64(int64_boundary)
		var decoded := ScalarsAllScalars.new()
		expect_equal(decoded.from_text(msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		expect_equal(decoded.get_v_int64(), int64_boundary)

	# Special floats (inf, -inf, nan) and brace matching round-trip cleanly.
	for special_float in [INF, -INF]:
		var float_msg := ScalarsAllScalars.new()
		float_msg.set_v_double(special_float)
		var decoded_float := ScalarsAllScalars.new()
		expect_equal(decoded_float.from_text(float_msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		expect_equal(decoded_float.get_v_double(), special_float)
	var nan_msg := ScalarsAllScalars.new()
	nan_msg.set_v_double(NAN)
	var decoded_nan := ScalarsAllScalars.new()
	expect_equal(decoded_nan.from_text(nan_msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(is_nan(decoded_nan.get_v_double()), true)
	expect_equal(ProtoCoreUtils.find_matching_brace("a { b { c } } } tail", 0), 14)
	expect_equal(ProtoCoreUtils.find_matching_brace('label: "quoted } \\" } brace" # comment }\n} tail', 0), 41)
