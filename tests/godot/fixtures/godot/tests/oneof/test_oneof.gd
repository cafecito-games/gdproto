extends VestTest

func test_unset_default_case():
	var msg := OneofOneofHost.new()
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.UNSET)

	var bytes := msg.to_bytes()
	expect_equal(bytes.size(), 0)
	var decoded := OneofOneofHost.new()
	expect_equal(decoded.from_bytes(bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.UNSET)

func test_scalar_variant_round_trip():
	var msg := OneofOneofHost.new()
	msg.set_number(42)
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.NUMBER)

	var decoded := OneofOneofHost.new()
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(decoded.get_number(), 42)

	var text_decoded := OneofOneofHost.new()
	expect_equal(text_decoded.from_text(msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(text_decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(text_decoded.get_number(), 42)

func test_string_variant_round_trip():
	var msg := OneofOneofHost.new()
	msg.set_text("oneof-string")
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.TEXT)

	var decoded := OneofOneofHost.new()
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(decoded.get_text(), "oneof-string")

	var text_decoded := OneofOneofHost.new()
	expect_equal(text_decoded.from_text(msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(text_decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(text_decoded.get_text(), "oneof-string")

func test_message_variant_round_trip():
	var msg := OneofOneofHost.new()
	var payload := OneofOneofPayload.new()
	payload.set_note("inside")
	msg.set_payload(payload)
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.PAYLOAD)

	var decoded := OneofOneofHost.new()
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.PAYLOAD)
	expect_equal(decoded.get_payload().get_note(), "inside")

func test_enum_variant_round_trip():
	var msg := OneofOneofHost.new()
	msg.set_outcome(OneofOutcome.Outcome.OUTCOME_WIN)
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.OUTCOME)

	var decoded := OneofOneofHost.new()
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.OUTCOME)
	expect_equal(decoded.get_outcome(), OneofOutcome.Outcome.OUTCOME_WIN)

func test_bytes_variant_round_trip():
	var msg := OneofOneofHost.new()
	msg.set_raw("oneof-bytes".to_utf8_buffer())
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.RAW)

	var decoded := OneofOneofHost.new()
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.RAW)
	expect_equal(decoded.get_raw(), "oneof-bytes".to_utf8_buffer())

	var text_decoded := OneofOneofHost.new()
	expect_equal(text_decoded.from_text(msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(text_decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.RAW)
	expect_equal(text_decoded.get_raw(), "oneof-bytes".to_utf8_buffer())

func test_switching_all_categories_resets_previous_arms():
	var msg := OneofOneofHost.new()
	msg.set_number(7)
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(msg.get_number(), 7)

	msg.set_flag(true)
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.FLAG)
	expect_equal(msg.get_number(), 0)
	expect_equal(msg.get_flag(), true)

	msg.set_ratio(3.5)
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.RATIO)
	expect_equal(msg.get_flag(), false)
	expect_equal(is_equal_approx(msg.get_ratio(), 3.5), true)

	msg.set_raw(PackedByteArray([1, 2, 3]))
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.RAW)
	expect_equal(msg.get_ratio(), 0.0)
	expect_equal(msg.get_raw(), PackedByteArray([1, 2, 3]))

	var payload := OneofOneofPayload.new()
	payload.set_note("nested")
	msg.set_payload(payload)
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.PAYLOAD)
	expect_equal(msg.get_raw().size(), 0)
	expect_equal(msg.get_payload().get_note(), "nested")

	msg.set_outcome(OneofOutcome.Outcome.OUTCOME_LOSS)
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.OUTCOME)
	expect_equal(msg.get_payload(), null)
	expect_equal(msg.get_outcome(), OneofOutcome.Outcome.OUTCOME_LOSS)

	msg.set_text("final")
	expect_equal(msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(msg.get_outcome(), OneofOutcome.Outcome.OUTCOME_UNSPECIFIED)
	expect_equal(msg.get_text(), "final")

	var decoded := OneofOneofHost.new()
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_choice_case(), OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(decoded.get_text(), "final")

func _assert_single_active_choice(
	message: OneofOneofHost,
	expected_case: OneofOneofHost.ChoiceOneOf,
) -> void:
	expect_equal(message.get_choice_case(), expected_case)
	expect_equal(message.has_number(), expected_case == OneofOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(message.has_text(), expected_case == OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(message.has_payload(), expected_case == OneofOneofHost.ChoiceOneOf.PAYLOAD)
	expect_equal(message.has_outcome(), expected_case == OneofOneofHost.ChoiceOneOf.OUTCOME)
	expect_equal(message.has_flag(), expected_case == OneofOneofHost.ChoiceOneOf.FLAG)
	expect_equal(message.has_ratio(), expected_case == OneofOneofHost.ChoiceOneOf.RATIO)
	expect_equal(message.has_raw(), expected_case == OneofOneofHost.ChoiceOneOf.RAW)

	if expected_case != OneofOneofHost.ChoiceOneOf.NUMBER:
		expect_equal(message.get_number(), 0)
	if expected_case != OneofOneofHost.ChoiceOneOf.TEXT:
		expect_equal(message.get_text(), "")
	if expected_case != OneofOneofHost.ChoiceOneOf.PAYLOAD:
		expect_equal(message.get_payload(), null)
	if expected_case != OneofOneofHost.ChoiceOneOf.OUTCOME:
		expect_equal(message.get_outcome(), OneofOutcome.Outcome.OUTCOME_UNSPECIFIED)
	if expected_case != OneofOneofHost.ChoiceOneOf.FLAG:
		expect_equal(message.get_flag(), false)
	if expected_case != OneofOneofHost.ChoiceOneOf.RATIO:
		expect_equal(message.get_ratio(), 0.0)
	if expected_case != OneofOneofHost.ChoiceOneOf.RAW:
		expect_equal(message.get_raw(), PackedByteArray())


func test_binary_and_text_decode_across_all_categories_clear_previous_arm():
	for use_text in [false, true]:
		var reused := OneofOneofHost.new()
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.UNSET)

		var number_source := OneofOneofHost.new()
		number_source.set_number(77)
		if use_text:
			expect_equal(reused.from_text(number_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		else:
			expect_equal(reused.from_bytes(number_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.NUMBER)
		expect_equal(reused.get_number(), 77)

		var flag_source := OneofOneofHost.new()
		flag_source.set_flag(true)
		if use_text:
			expect_equal(reused.from_text(flag_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		else:
			expect_equal(reused.from_bytes(flag_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.FLAG)
		expect_equal(reused.get_flag(), true)

		var ratio_source := OneofOneofHost.new()
		ratio_source.set_ratio(3.5)
		if use_text:
			expect_equal(reused.from_text(ratio_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		else:
			expect_equal(reused.from_bytes(ratio_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.RATIO)
		expect_equal(is_equal_approx(reused.get_ratio(), 3.5), true)

		var raw_source := OneofOneofHost.new()
		raw_source.set_raw(PackedByteArray([65, 66, 67]))
		if use_text:
			expect_equal(reused.from_text(raw_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		else:
			expect_equal(reused.from_bytes(raw_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.RAW)
		expect_equal(reused.get_raw(), PackedByteArray([65, 66, 67]))

		var payload_source := OneofOneofHost.new()
		var payload := OneofOneofPayload.new()
		payload.set_note("decoded-payload")
		payload_source.set_payload(payload)
		if use_text:
			expect_equal(reused.from_text(payload_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		else:
			expect_equal(reused.from_bytes(payload_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.PAYLOAD)
		expect_equal(reused.get_payload().get_note(), "decoded-payload")

		var outcome_source := OneofOneofHost.new()
		outcome_source.set_outcome(OneofOutcome.Outcome.OUTCOME_LOSS)
		if use_text:
			expect_equal(reused.from_text(outcome_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		else:
			expect_equal(reused.from_bytes(outcome_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.OUTCOME)
		expect_equal(reused.get_outcome(), OneofOutcome.Outcome.OUTCOME_LOSS)

		var text_source := OneofOneofHost.new()
		text_source.set_text("decoded-text")
		if use_text:
			expect_equal(reused.from_text(text_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		else:
			expect_equal(reused.from_bytes(text_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.TEXT)
		expect_equal(reused.get_text(), "decoded-text")

		# Decode a default-valued scalar arm over a non-default sibling arm.
		var zero_number_source := OneofOneofHost.new()
		zero_number_source.set_number(0)
		if use_text:
			expect_equal(reused.from_text(zero_number_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		else:
			expect_equal(reused.from_bytes(zero_number_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(reused, OneofOneofHost.ChoiceOneOf.NUMBER)
		expect_equal(reused.get_number(), 0)


func test_decode_absent_oneof_retains_existing_active_arm():
	var empty_source := OneofOneofHost.new()

	var binary_target := OneofOneofHost.new()
	binary_target.set_number(55)
	expect_equal(binary_target.from_bytes(empty_source.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_assert_single_active_choice(binary_target, OneofOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(binary_target.get_number(), 55)

	var text_target := OneofOneofHost.new()
	text_target.set_text("preserved")
	expect_equal(text_target.from_text(empty_source.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_assert_single_active_choice(text_target, OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(text_target.get_text(), "preserved")


func test_concatenated_multi_arm_decode_exposes_only_last_arm():
	var first := OneofOneofHost.new()
	first.set_number(99)
	var second := OneofOneofHost.new()
	second.set_text("second")

	var combined_bytes := PackedByteArray()
	combined_bytes.append_array(first.to_bytes())
	combined_bytes.append_array(second.to_bytes())

	var decoded_binary := OneofOneofHost.new()
	expect_equal(decoded_binary.from_bytes(combined_bytes), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_assert_single_active_choice(decoded_binary, OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(decoded_binary.get_text(), "second")
	expect_equal(str(decoded_binary).contains("number:"), false)
	expect_equal(str(decoded_binary).contains("text: second"), true)

	var combined_text := first.to_text() + second.to_text()
	var decoded_text := OneofOneofHost.new()
	expect_equal(decoded_text.from_text(combined_text), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_assert_single_active_choice(decoded_text, OneofOneofHost.ChoiceOneOf.TEXT)
	expect_equal(decoded_text.get_text(), "second")
	expect_equal(str(decoded_text).contains("number:"), false)
	expect_equal(str(decoded_text).contains("text: second"), true)


func test_failed_oneof_decode_preserves_previously_active_arm():
	var target := OneofOneofHost.new()
	target.set_number(123)

	# Tag for `text` (field 2, length-delimited = 18) with truncated length varint.
	var truncated_text := PackedByteArray([18, 128])
	expect_equal(
		target.from_bytes(truncated_text),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_NOT_FOUND,
	)
	_assert_single_active_choice(target, OneofOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(target.get_number(), 123)

	# Tag for `payload` (field 3, length-delimited = 26), outer length 2, inner tag
	# for `note` (field 1, length-delimited = 10) claiming length 5 (truncated inner).
	var truncated_nested := PackedByteArray([26, 2, 10, 5])
	expect_equal(
		target.from_bytes(truncated_nested),
		ProtoCoreUtils.ProtobufError.LENGTH_DELIMITED_SIZE_MISMATCH,
	)
	_assert_single_active_choice(target, OneofOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(target.get_number(), 123)

	# Malformed text payload for nested message arm.
	expect_equal(
		target.from_text("payload { note: \"unterminated }"),
		ProtoCoreUtils.ProtobufError.UNDEFINED_STATE,
	)
	_assert_single_active_choice(target, OneofOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(target.get_number(), 123)


func test_multiple_oneof_groups_remain_independent():
	var msg := OneofDualOneofHost.new()
	msg.set_first_number(11)
	msg.set_second_flag(true)
	expect_equal(msg.get_primary_case(), OneofDualOneofHost.PrimaryOneOf.FIRST_NUMBER)
	expect_equal(msg.get_secondary_case(), OneofDualOneofHost.SecondaryOneOf.SECOND_FLAG)

	msg.set_first_text("switched")
	expect_equal(msg.get_primary_case(), OneofDualOneofHost.PrimaryOneOf.FIRST_TEXT)
	expect_equal(msg.get_first_number(), 0)
	expect_equal(msg.get_first_text(), "switched")
	expect_equal(msg.get_secondary_case(), OneofDualOneofHost.SecondaryOneOf.SECOND_FLAG)
	expect_equal(msg.get_second_flag(), true)

	msg.set_second_ratio(2.25)
	expect_equal(msg.get_secondary_case(), OneofDualOneofHost.SecondaryOneOf.SECOND_RATIO)
	expect_equal(msg.get_second_flag(), false)
	expect_equal(is_equal_approx(msg.get_second_ratio(), 2.25), true)
	expect_equal(msg.get_primary_case(), OneofDualOneofHost.PrimaryOneOf.FIRST_TEXT)
	expect_equal(msg.get_first_text(), "switched")

	var primary_update := OneofDualOneofHost.new()
	primary_update.set_first_number(303)
	expect_equal(msg.from_bytes(primary_update.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(msg.get_primary_case(), OneofDualOneofHost.PrimaryOneOf.FIRST_NUMBER)
	expect_equal(msg.has_first_number(), true)
	expect_equal(msg.get_first_number(), 303)
	expect_equal(msg.has_first_text(), false)
	expect_equal(msg.get_first_text(), "")
	expect_equal(msg.get_secondary_case(), OneofDualOneofHost.SecondaryOneOf.SECOND_RATIO)
	expect_equal(msg.has_second_ratio(), true)
	expect_equal(is_equal_approx(msg.get_second_ratio(), 2.25), true)
	expect_equal(msg.has_second_flag(), false)
	expect_equal(msg.get_second_flag(), false)

func test_collision_named_field_and_oneof_helper_coexist():
	var msg := OneofCollideOneofHost.new()
	msg.set_select_choice("keep-me")
	msg.set_number(5)
	expect_equal(msg.get_select_choice(), "keep-me")
	expect_equal(msg.get_choice_case(), OneofCollideOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(msg.has_number(), true)
	expect_equal(msg.get_number(), 5)

	var text_only := OneofCollideOneofHost.new()
	text_only.set_text("decoded-switch")
	expect_equal(msg.from_bytes(text_only.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(msg.get_select_choice(), "keep-me")
	expect_equal(msg.get_choice_case(), OneofCollideOneofHost.ChoiceOneOf.TEXT)
	expect_equal(msg.has_number(), false)
	expect_equal(msg.get_number(), 0)
	expect_equal(msg.has_text(), true)
	expect_equal(msg.get_text(), "decoded-switch")

	var number_only := OneofCollideOneofHost.new()
	number_only.set_number(19)
	expect_equal(msg.from_text(number_only.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(msg.get_select_choice(), "keep-me")
	expect_equal(msg.get_choice_case(), OneofCollideOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(msg.has_text(), false)
	expect_equal(msg.get_text(), "")
	expect_equal(msg.has_number(), true)
	expect_equal(msg.get_number(), 19)

	# Updating only the non-oneof field leaves the active oneof arm untouched.
	var header_only := OneofCollideOneofHost.new()
	header_only.set_select_choice("updated-header")
	expect_equal(msg.from_bytes(header_only.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(msg.get_select_choice(), "updated-header")
	expect_equal(msg.get_choice_case(), OneofCollideOneofHost.ChoiceOneOf.NUMBER)
	expect_equal(msg.has_number(), true)
	expect_equal(msg.get_number(), 19)


func test_single_arm_oneof_and_same_case_overwrite():
	var msg := OneofSingleArmOneofHost.new()
	expect_equal(msg.get_only_case(), OneofSingleArmOneofHost.OnlyOneOf.UNSET)
	expect_equal(msg.has_single_value(), false)
	expect_equal(msg.get_single_value(), 0)

	msg.set_single_value(10)
	expect_equal(msg.get_only_case(), OneofSingleArmOneofHost.OnlyOneOf.SINGLE_VALUE)
	expect_equal(msg.has_single_value(), true)
	expect_equal(msg.get_single_value(), 10)

	# Same-case overwrite replaces the stored value and preserves explicit zero.
	msg.set_single_value(0)
	expect_equal(msg.get_only_case(), OneofSingleArmOneofHost.OnlyOneOf.SINGLE_VALUE)
	expect_equal(msg.has_single_value(), true)
	expect_equal(msg.get_single_value(), 0)

	var decoded_binary := OneofSingleArmOneofHost.new()
	expect_equal(decoded_binary.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_binary.get_only_case(), OneofSingleArmOneofHost.OnlyOneOf.SINGLE_VALUE)
	expect_equal(decoded_binary.has_single_value(), true)
	expect_equal(decoded_binary.get_single_value(), 0)

	var decoded_text := OneofSingleArmOneofHost.new()
	expect_equal(decoded_text.from_text(msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_text.get_only_case(), OneofSingleArmOneofHost.OnlyOneOf.SINGLE_VALUE)
	expect_equal(decoded_text.has_single_value(), true)
	expect_equal(decoded_text.get_single_value(), 0)


func test_explicit_default_and_float_type_preservation_in_oneof():
	# Empty bytes keeps RAW active across wire and text round-trips.
	var empty_bytes_msg := OneofOneofHost.new()
	empty_bytes_msg.set_raw(PackedByteArray())
	var decoded_empty_bytes := OneofOneofHost.new()
	expect_equal(decoded_empty_bytes.from_bytes(empty_bytes_msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_assert_single_active_choice(decoded_empty_bytes, OneofOneofHost.ChoiceOneOf.RAW)
	expect_equal(decoded_empty_bytes.get_raw(), PackedByteArray())
	var text_empty_bytes := OneofOneofHost.new()
	expect_equal(text_empty_bytes.from_text(empty_bytes_msg.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_assert_single_active_choice(text_empty_bytes, OneofOneofHost.ChoiceOneOf.RAW)
	expect_equal(text_empty_bytes.get_raw(), PackedByteArray())

	# Explicit false bool keeps FLAG active across wire and text round-trips.
	var false_flag_msg := OneofOneofHost.new()
	false_flag_msg.set_flag(false)
	var decoded_false_flag := OneofOneofHost.new()
	expect_equal(decoded_false_flag.from_bytes(false_flag_msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	_assert_single_active_choice(decoded_false_flag, OneofOneofHost.ChoiceOneOf.FLAG)
	expect_equal(decoded_false_flag.get_flag(), false)
	var flag_variant: Variant = decoded_false_flag.get_flag()
	expect_equal(typeof(flag_variant), TYPE_BOOL)

	# Whole-number float 3.0 and fractional 1.5 preserve TYPE_FLOAT.
	for sample_ratio in [3.0, 1.5]:
		var float_msg := OneofOneofHost.new()
		float_msg.set_ratio(sample_ratio)
		var direct_variant: Variant = float_msg.get_ratio()
		expect_equal(typeof(direct_variant), TYPE_FLOAT)
		var decoded_float := OneofOneofHost.new()
		expect_equal(decoded_float.from_bytes(float_msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
		_assert_single_active_choice(decoded_float, OneofOneofHost.ChoiceOneOf.RATIO)
		var decoded_variant: Variant = decoded_float.get_ratio()
		expect_equal(typeof(decoded_variant), TYPE_FLOAT)
		expect_equal(is_equal_approx(decoded_float.get_ratio(), sample_ratio), true)

	# Null message arm is handled safely by to_bytes, to_text, and _to_string.
	var null_payload_msg := OneofOneofHost.new()
	null_payload_msg.set_payload(null)
	expect_equal(null_payload_msg.get_choice_case(), OneofOneofHost.ChoiceOneOf.PAYLOAD)
	expect_equal(null_payload_msg.get_payload(), null)
	expect_equal(null_payload_msg.to_bytes().size(), 0)
	expect_equal(null_payload_msg.to_text(), "")
	expect_equal(str(null_payload_msg), "OneofHost {  }")


func test_hostile_storage_and_discriminator_collisions_round_trip():
	var hostile := OneofHostileOneofHost.new()
	hostile.set_choice_storage("regular-storage-field")
	hostile.set_oneof_choice("regular-discriminator-field")
	hostile.set_select_choice("regular-helper-field")
	hostile.set_state(OneofHostileOneofHost.ArmState.ARM_STATE_ACTIVE)

	var decoded_binary := OneofHostileOneofHost.new()
	expect_equal(decoded_binary.from_bytes(hostile.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_binary.get_choice_storage(), "regular-storage-field")
	expect_equal(decoded_binary.get_oneof_choice(), "regular-discriminator-field")
	expect_equal(decoded_binary.get_select_choice(), "regular-helper-field")
	expect_equal(decoded_binary.get_choice_case(), OneofHostileOneofHost.ChoiceOneOf.STATE)
	expect_equal(decoded_binary.get_state(), OneofHostileOneofHost.ArmState.ARM_STATE_ACTIVE)

	var payload := OneofOneofPayload.new()
	payload.set_note("hostile-payload")
	decoded_binary.set_payload(payload)
	var decoded_text := OneofHostileOneofHost.new()
	expect_equal(decoded_text.from_text(decoded_binary.to_text()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_text.get_choice_storage(), "regular-storage-field")
	expect_equal(decoded_text.get_oneof_choice(), "regular-discriminator-field")
	expect_equal(decoded_text.get_select_choice(), "regular-helper-field")
	expect_equal(decoded_text.get_choice_case(), OneofHostileOneofHost.ChoiceOneOf.PAYLOAD)
	expect_equal(decoded_text.get_payload().get_note(), "hostile-payload")
	expect_equal(decoded_text.get_state(), OneofHostileOneofHost.ArmState.ARM_STATE_UNSPECIFIED)

	# Arm literally named `choice_storage` inside `oneof choice`.
	var arm_named := OneofArmNamedStorageOneofHost.new()
	arm_named.set_choice_storage(404)
	expect_equal(arm_named.get_choice_case(), OneofArmNamedStorageOneofHost.ChoiceOneOf.CHOICE_STORAGE)
	expect_equal(arm_named.has_choice_storage(), true)
	expect_equal(arm_named.get_choice_storage(), 404)
	var decoded_arm_named := OneofArmNamedStorageOneofHost.new()
	expect_equal(decoded_arm_named.from_bytes(arm_named.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded_arm_named.get_choice_case(), OneofArmNamedStorageOneofHost.ChoiceOneOf.CHOICE_STORAGE)
	expect_equal(decoded_arm_named.get_choice_storage(), 404)


func test_scalar_wire_encodings_in_oneof_round_trip():
	var msg := OneofScalarWireTypesOneofHost.new()

	msg.set_sint32_arm(-12345)
	var decoded := OneofScalarWireTypesOneofHost.new()
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_value_case(), OneofScalarWireTypesOneofHost.ValueOneOf.SINT32_ARM)
	expect_equal(decoded.get_sint32_arm(), -12345)

	msg.set_sint64_arm(-9876543210)
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_value_case(), OneofScalarWireTypesOneofHost.ValueOneOf.SINT64_ARM)
	expect_equal(decoded.get_sint64_arm(), -9876543210)
	expect_equal(decoded.get_sint32_arm(), 0)

	msg.set_fixed32_arm(10203040)
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_value_case(), OneofScalarWireTypesOneofHost.ValueOneOf.FIXED32_ARM)
	expect_equal(decoded.get_fixed32_arm(), 10203040)

	msg.set_sfixed64_arm(-5566778899)
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_value_case(), OneofScalarWireTypesOneofHost.ValueOneOf.SFIXED64_ARM)
	expect_equal(decoded.get_sfixed64_arm(), -5566778899)

	msg.set_double_arm(3.0)
	expect_equal(decoded.from_bytes(msg.to_bytes()), ProtoCoreUtils.ProtobufError.NO_ERRORS)
	expect_equal(decoded.get_value_case(), OneofScalarWireTypesOneofHost.ValueOneOf.DOUBLE_ARM)
	var double_variant: Variant = decoded.get_double_arm()
	expect_equal(typeof(double_variant), TYPE_FLOAT)
	expect_equal(is_equal_approx(decoded.get_double_arm(), 3.0), true)
