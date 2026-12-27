#!/usr/bin/env bash
# Integration smoke test: builds protoc-gen-gdscript, generates the
# fixture .pb.gd wrappers under tests/godot/fixtures/godot/generated,
# imports the project headlessly, and runs the Vest test suite under
# res://tests to exercise round-tripping over the cross-file paths
# that have regressed before. Vest runs in a real SceneTree, so
# class_name resolution behaves the same way it does in a downstream
# game (running tests via --check-only / --script bypasses that and
# gives false negatives on cross-file enum references).
#
# Required on PATH: go, protoc, godot (4.6.x).

set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$HERE/../.." && pwd)"
PROTO_ROOT="$HERE/fixtures/proto"
GODOT_PROJECT="$HERE/fixtures/godot"
GENERATED_DIR="$GODOT_PROJECT/generated"
BIN_DIR="$HERE/.bin"
PLUGIN="$BIN_DIR/protoc-gen-gdscript"

GODOT="${GODOT:-godot}"

for tool in go protoc "$GODOT"; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        echo "error: required tool '$tool' not found on PATH" >&2
        exit 127
    fi
done

mkdir -p "$BIN_DIR"
(cd "$REPO_ROOT" && go build -o "$PLUGIN" ./cmd/protoc-gen-gdscript)

rm -rf "$GENERATED_DIR" "$GODOT_PROJECT/.godot"
mkdir -p "$GENERATED_DIR"

# Drive every fixture .proto through the plugin in one protoc invocation
# so transitive imports (well-known timestamp.proto, sibling shared.proto)
# are exercised the same way buf would invoke us.
PROTO_FILES=()
while IFS= read -r line; do
    PROTO_FILES+=("$line")
done < <(cd "$PROTO_ROOT" && find . -type f -name '*.proto' -not -path './google/*' | sed 's|^\./||')
protoc \
    --plugin=protoc-gen-gdscript="$PLUGIN" \
    --gdscript_out="$GENERATED_DIR" \
    -I "$PROTO_ROOT" \
    -I "$REPO_ROOT/proto" \
    "${PROTO_FILES[@]}"

# Imported files are not generated transitively (matching protoc-gen-go), so the
# well-known types the fixtures reference need their own pass. Downstream
# consumers do the same thing with a second buf generate scoped to
# google/protobuf, and keeping it separate here leaves the exclusion above
# exercising the transitive-import path.
protoc \
    --plugin=protoc-gen-gdscript="$PLUGIN" \
    --gdscript_out="$GENERATED_DIR" \
    -I "$PROTO_ROOT" \
    -I "$REPO_ROOT/proto" \
    google/protobuf/timestamp.proto

required_strict_settings=(
    "gdscript/warnings/treat_warnings_as_errors=true"
    "gdscript/warnings/untyped_declaration=2"
    "gdscript/warnings/inferred_declaration=2"
    "gdscript/warnings/unsafe_property_access=2"
    "gdscript/warnings/unsafe_method_access=2"
    "gdscript/warnings/unsafe_call_argument=2"
    "gdscript/warnings/unsafe_cast=2"
    "gdscript/warnings/unsafe_void_return=2"
)
for setting in "${required_strict_settings[@]}"; do
    if ! grep -Fxq "$setting" "$GODOT_PROJECT/project.godot"; then
        echo "error: test Godot project is missing strict GDScript setting '$setting'" >&2
        exit 1
    fi
done

project_backup="$(mktemp)"
cp "$GODOT_PROJECT/project.godot" "$project_backup"
vest_log=""
no_text_project=""
no_text_vest_log=""
collision_project=""
collision_vest_log=""
strict_temp_dirs=()
cleanup() {
    if [[ -f "$project_backup" ]]; then
        cp "$project_backup" "$GODOT_PROJECT/project.godot"
        rm -f "$project_backup"
    fi
    if [[ -n "${vest_log:-}" ]]; then
        rm -f "$vest_log"
    fi
    if [[ -n "${no_text_vest_log:-}" ]]; then
        rm -f "$no_text_vest_log"
    fi
    if [[ -n "${no_text_project:-}" && -d "$no_text_project" ]]; then
        rm -rf "$no_text_project"
    fi
    if [[ -n "${collision_vest_log:-}" ]]; then
        rm -f "$collision_vest_log"
    fi
    if [[ -n "${collision_project:-}" && -d "$collision_project" ]]; then
        rm -rf "$collision_project"
    fi
    for dir in ${strict_temp_dirs[@]+"${strict_temp_dirs[@]}"}; do
        if [[ -n "$dir" && -d "$dir" ]]; then
            rm -rf "$dir"
        fi
    done
}
trap cleanup EXIT

# Compile and instantiate every generated .gd script under the full strict
# warning configuration. Godot's `--import` step only scans class_name headers
# without compiling script bodies, so a dedicated strict SceneTree runner loads
# every generated script directly before the project is relaxed for Vest.
run_strict_compile_gate() {
    local generated_source_dir="$1"
    local profile_label="$2"
    local strict_project
    strict_project="$(mktemp -d)"
    strict_temp_dirs+=("$strict_project")

    awk '
        /^\[editor_plugins\]$/ { skip = 1; next }
        /^\[/ { skip = 0 }
        skip != 1 { print }
    ' "$project_backup" > "$strict_project/project.godot"

    mkdir -p "$strict_project/generated"
    cp -R "$generated_source_dir"/. "$strict_project/generated/"
    cp "$HERE/fixtures/strict_compile_check.gd" "$strict_project/strict_compile_check.gd"

    local expected_count
    expected_count="$(find "$strict_project/generated" -maxdepth 1 -type f -name '*.gd' | wc -l | tr -d ' ')"
    if [[ "$expected_count" -eq 0 ]]; then
        echo "error: strict compile gate ($profile_label) found no generated .gd files" >&2
        exit 1
    fi

    "$GODOT" --headless --path "$strict_project" --import

    local strict_log="$strict_project/strict_compile.log"
    if ! "$GODOT" --headless --path "$strict_project" -s res://strict_compile_check.gd 2>&1 | tee "$strict_log"; then
        echo "error: strict GDScript compile check failed ($profile_label)" >&2
        exit 1
    fi
    if grep -E 'SCRIPT ERROR:|SCRIPT WARNING:|Parse Error:|Compile Error:' "$strict_log" >/dev/null; then
        echo "error: strict GDScript compile check reported script errors or warnings ($profile_label)" >&2
        exit 1
    fi
    if ! grep -Fx "STRICT_COMPILE_OK count=$expected_count" "$strict_log" >/dev/null; then
        echo "error: strict GDScript compile check did not confirm all $expected_count scripts ($profile_label)" >&2
        exit 1
    fi
}

run_strict_compile_gate "$GENERATED_DIR" "emit_text_format=true"

# Vest and the handwritten fixture tests are not strict-clean. Keep the strict
# import above as the generated-code gate, then temporarily relax the project
# for the existing runtime round-trip suite.
awk '
    /^\[debug\]$/ { skip = 1; next }
    /^\[/ { skip = 0 }
    skip != 1 { print }
' "$project_backup" > "$GODOT_PROJECT/project.godot"
rm -rf "$GODOT_PROJECT/.godot"
"$GODOT" --headless --path "$GODOT_PROJECT" --import

vest_log="$(mktemp)"
"$GODOT" --headless --path "$GODOT_PROJECT" \
    -s addons/vest/cli/vest-cli.gd \
    --vest-glob 'res://tests/**/test_*.gd' \
    --vest-report-format tap 2>&1 | tee "$vest_log"

# Vest's CLI exits 0 even when assertions fail; parse the TAP output.
if grep -E '^not ok ' "$vest_log" >/dev/null; then
    echo "error: at least one Vest assertion failed" >&2
    exit 1
fi
if ! grep -E '^ok ' "$vest_log" >/dev/null; then
    echo "error: no Vest tests ran" >&2
    exit 1
fi

# Vest drops a suite whose script fails to parse from its plan instead of
# reporting it as a failure, so by the checks above a suite that never loaded
# looks exactly like one that passed. Derive the expected suites from the
# filesystem instead and require every one of them to report: that way neither a
# script that stops parsing nor a script that disappears from its suite
# directory can go unnoticed, and a new suite is covered automatically.
ran_suites=()
while IFS= read -r line; do
    ran_suites+=("$line")
done < <(sed -n 's/^ok [0-9]* - //p' "$vest_log")

suite_missing=0
while IFS= read -r suite_script; do
    suite="res://tests/${suite_script#"$GODOT_PROJECT/tests/"}"
    found=0
    for ran_suite in ${ran_suites[@]+"${ran_suites[@]}"}; do
        if [[ "$ran_suite" == "$suite" ]]; then
            found=1
            break
        fi
    done
    if [[ "$found" -ne 1 ]]; then
        echo "error: $suite is absent from the Vest plan;" \
            "the classes it loads most likely failed to parse" >&2
        suite_missing=$((suite_missing + 1))
    fi
done < <(find "$GODOT_PROJECT/tests" -type f -name 'test_*.gd' | sort)

# A suite directory with no script at all would drop out of the loop above
# silently, so require each one to still hold a test script.
while IFS= read -r suite_dir; do
    if [[ -z "$(find "$suite_dir" -type f -name 'test_*.gd')" ]]; then
        echo "error: suite directory res://tests/${suite_dir#"$GODOT_PROJECT/tests/"}" \
            "holds no test_*.gd script" >&2
        suite_missing=$((suite_missing + 1))
    fi
done < <(find "$GODOT_PROJECT/tests" -mindepth 1 -maxdepth 1 -type d | sort)

if [[ "$suite_missing" -ne 0 ]]; then
    echo "error: $suite_missing expected Vest suite(s) did not run" >&2
    exit 1
fi

# Second pass: compile every fixture under emit_text_format=false with strict
# Godot warnings enabled, verify no text-format methods are emitted, and run
# the disabled-profile runtime round-trip and str(message) Vest suite.
no_text_project="$(mktemp -d)"
cp "$project_backup" "$no_text_project/project.godot"
cp -R "$GODOT_PROJECT/addons" "$no_text_project/addons"
mkdir -p "$no_text_project/generated" "$no_text_project/tests/no_text"
cp "$HERE/fixtures/no_text_tests/test_no_text_format.gd" "$no_text_project/tests/no_text/test_no_text_format.gd"

protoc \
    --plugin=protoc-gen-gdscript="$PLUGIN" \
    --gdscript_out="$no_text_project/generated" \
    --gdscript_opt=emit_text_format=false \
    -I "$PROTO_ROOT" \
    -I "$REPO_ROOT/proto" \
    "${PROTO_FILES[@]}"

protoc \
    --plugin=protoc-gen-gdscript="$PLUGIN" \
    --gdscript_out="$no_text_project/generated" \
    --gdscript_opt=emit_text_format=false \
    -I "$PROTO_ROOT" \
    -I "$REPO_ROOT/proto" \
    google/protobuf/timestamp.proto

if grep -rnE 'func (to_text|from_text)\(|\.(to_text|from_text)\(' "$no_text_project/generated"/*.pb.gd; then
    echo "error: emit_text_format=false generated text-format methods or calls" >&2
    exit 1
fi

run_strict_compile_gate "$no_text_project/generated" "emit_text_format=false"

awk '
    /^\[debug\]$/ { skip = 1; next }
    /^\[/ { skip = 0 }
    skip != 1 { print }
' "$project_backup" > "$no_text_project/project.godot"
rm -rf "$no_text_project/.godot"
"$GODOT" --headless --path "$no_text_project" --import

no_text_vest_log="$(mktemp)"
"$GODOT" --headless --path "$no_text_project" \
    -s addons/vest/cli/vest-cli.gd \
    --vest-glob 'res://tests/**/test_*.gd' \
    --vest-report-format tap 2>&1 | tee "$no_text_vest_log"

if grep -E '^not ok ' "$no_text_vest_log" >/dev/null; then
    echo "error: at least one disabled-profile Vest assertion failed" >&2
    exit 1
fi
if ! grep -Fx 'ok 1 - res://tests/no_text/test_no_text_format.gd' "$no_text_vest_log" >/dev/null; then
    echo "error: disabled-profile Vest suite res://tests/no_text/test_no_text_format.gd did not run" >&2
    exit 1
fi

# Third pass: two-invocation project exercising messages whose field names
# collide with base-class varint state alongside a separate well-known-type
# invocation writing into the same output directory, under strict compile and
# Vest runtime round-trip/persistence checks.
collision_project="$(mktemp -d)"
cp "$project_backup" "$collision_project/project.godot"
cp -R "$GODOT_PROJECT/addons" "$collision_project/addons"
mkdir -p "$collision_project/generated" "$collision_project/tests/collision"
cp "$HERE/fixtures/collision_tests/test_base_collision.gd" "$collision_project/tests/collision/test_base_collision.gd"

protoc \
    --plugin=protoc-gen-gdscript="$PLUGIN" \
    --gdscript_out="$collision_project/generated" \
    -I "$HERE/fixtures/collision_proto" \
    -I "$PROTO_ROOT" \
    -I "$REPO_ROOT/proto" \
    base_collision.proto

protoc \
    --plugin=protoc-gen-gdscript="$PLUGIN" \
    --gdscript_out="$collision_project/generated" \
    -I "$PROTO_ROOT" \
    -I "$REPO_ROOT/proto" \
    google/protobuf/timestamp.proto

run_strict_compile_gate "$collision_project/generated" "base_collision"

awk '
    /^\[debug\]$/ { skip = 1; next }
    /^\[/ { skip = 0 }
    skip != 1 { print }
' "$project_backup" > "$collision_project/project.godot"
rm -rf "$collision_project/.godot"
"$GODOT" --headless --path "$collision_project" --import

collision_vest_log="$(mktemp)"
"$GODOT" --headless --path "$collision_project" \
    -s addons/vest/cli/vest-cli.gd \
    --vest-glob 'res://tests/**/test_*.gd' \
    --vest-report-format tap 2>&1 | tee "$collision_vest_log"

if grep -E '^not ok ' "$collision_vest_log" >/dev/null; then
    echo "error: at least one base-collision Vest assertion failed" >&2
    exit 1
fi
if ! grep -Fx 'ok 1 - res://tests/collision/test_base_collision.gd' "$collision_vest_log" >/dev/null; then
    echo "error: base-collision Vest suite res://tests/collision/test_base_collision.gd did not run" >&2
    exit 1
fi

cleanup
trap - EXIT
