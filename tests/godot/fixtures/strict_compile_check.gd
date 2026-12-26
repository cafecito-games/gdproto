extends SceneTree


func _init() -> void:
	var directory: DirAccess = DirAccess.open("res://generated")
	if directory == null:
		push_error("strict compile check failed to open res://generated")
		quit(1)
		return

	var script_names: Array[String] = []
	for file_name: String in directory.get_files():
		if file_name.ends_with(".gd"):
			script_names.append(file_name)
	script_names.sort()

	if script_names.is_empty():
		push_error("strict compile check found no generated .gd files")
		quit(1)
		return

	var failure_count: int = 0
	for script_name: String in script_names:
		var resource_path: String = "res://generated/" + script_name
		var loaded_resource: Resource = ResourceLoader.load(
			resource_path,
			"GDScript",
			ResourceLoader.CACHE_MODE_IGNORE,
		)
		var script: GDScript = loaded_resource as GDScript
		if script == null or not script.can_instantiate():
			push_error("strict compile failed: " + resource_path)
			failure_count += 1
			continue
		var instance: Variant = script.new()
		if instance == null:
			push_error("strict instantiation failed: " + resource_path)
			failure_count += 1

	if failure_count > 0:
		quit(1)
		return

	print("STRICT_COMPILE_OK count=%d" % script_names.size())
	quit(0)
