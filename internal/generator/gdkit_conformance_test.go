package generator_test

import (
	"os"
	"path/filepath"
	"testing"

	gdkitformat "github.com/cafecito-games/gdkit/format"
	"github.com/cafecito-games/gdkit/lint"
	"github.com/cafecito-games/gdkit/project"
	gdkituid "github.com/cafecito-games/gdkit/uid"

	"github.com/cafecito-games/gdproto/internal/gdast"
	"github.com/cafecito-games/gdproto/internal/generator"
	"github.com/cafecito-games/gdproto/internal/lexer"
	"github.com/cafecito-games/gdproto/internal/parser"
)

// conformanceFixture is one schema the gdkit conformance gate generates from
// and then checks the output of.
type conformanceFixture struct {
	// name labels the subtest and names the schema in failure messages.
	name string
	// protoPath is the schema's location, relative to this package.
	protoPath string
}

// conformanceFixtures are the schemas the gate attests to. examples covers
// every construct the generator emits that gdkit has an opinion about: nested
// messages, enums, oneofs, maps and repeated fields. collections is the
// counterweight: its map-heavy Bag message generates well over a thousand
// lines, which is the only way a file-length limit is ever exercised.
var conformanceFixtures = []conformanceFixture{
	{name: "example", protoPath: "../../examples/example.proto"},
	{name: "optional", protoPath: "../../tests/godot/fixtures/proto/optional.proto"},
	{name: "collections", protoPath: "../../tests/godot/fixtures/proto/collections.proto"},
	{name: "oneof", protoPath: "../../tests/godot/fixtures/proto/oneof.proto"},
	{name: "resource", protoPath: "../../tests/godot/fixtures/proto/resource.proto"},
}

type conformanceProfile struct {
	name    string
	options generator.Options
}

var conformanceProfiles = []conformanceProfile{
	{name: "default", options: generator.DefaultOptions()},
	{name: "no_text_format", options: generator.Options{EmitTextFormat: false}},
}

// writeCorpusProject compiles a fixture's schema into a throwaway Godot
// project and returns its root. The project holds the generated .pb.gd files
// plus the proto_core_utils.gd runtime that gdproto ships alongside them, which
// is what a consumer's project actually contains.
func writeCorpusProject(t *testing.T, fixture conformanceFixture) string {
	return writeCorpusProjectWithOptions(t, fixture, generator.DefaultOptions())
}

func writeCorpusProjectWithOptions(t *testing.T, fixture conformanceFixture, options generator.Options) string {
	t.Helper()

	source, err := os.ReadFile(fixture.protoPath)
	if err != nil {
		t.Fatalf("read %s: %v", fixture.protoPath, err)
	}
	sourceName := filepath.Base(fixture.protoPath)
	tokens, err := lexer.Tokenize(string(source), sourceName)
	if err != nil {
		t.Fatalf("tokenize %s: %v", sourceName, err)
	}
	file, err := parser.Parse(tokens, sourceName)
	if err != nil {
		t.Fatalf("parse %s: %v", sourceName, err)
	}
	files, err := generator.GenerateWithOptions(file, sourceName, nil, options)
	if err != nil {
		t.Fatalf("generate %s: %v", sourceName, err)
	}

	root := t.TempDir()
	// gdkit identifies a Godot project by its project.godot; its contents are
	// irrelevant to the linter and the formatter, which only read .gd files.
	if err := os.WriteFile(filepath.Join(root, "project.godot"), []byte(""), 0o600); err != nil {
		t.Fatalf("write project.godot: %v", err)
	}
	for _, generated := range files {
		content, err := generated.Source()
		if err != nil {
			t.Fatalf("source for %s: %v", generated.Filename, err)
		}
		writeCorpusFile(t, root, generated.Filename, content)
	}
	if generator.HasMessages(file) {
		baseClasses, err := generator.GenerateRuntimeBaseClasses([]generator.FileEntry{
			{File: file, Filename: sourceName},
		})
		if err != nil {
			t.Fatalf("generate runtime base classes for %s: %v", sourceName, err)
		}
		for _, baseClass := range baseClasses {
			content, err := baseClass.Source()
			if err != nil {
				t.Fatalf("source for %s: %v", baseClass.Filename, err)
			}
			writeCorpusFile(t, root, baseClass.Filename, content)
		}
	}
	writeCorpusFile(t, root, generator.ProtoCoreUtilsFilename, generator.GenerateProtoCoreUtilsRaw())
	return root
}

// writeCorpusFile writes one generated GDScript file into the throwaway
// project along with its .uid sidecar, mirroring what both emission paths put
// on disk.
func writeCorpusFile(t *testing.T, root, filename, content string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(root, filename), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", filename, err)
	}
	sidecar := generator.SidecarFilename(filename)
	if err := os.WriteFile(filepath.Join(root, sidecar), []byte(generator.SidecarSource(filename)), 0o600); err != nil {
		t.Fatalf("write %s: %v", sidecar, err)
	}
}

// loadGdkitSnapshot discovers every GDScript file under root the way the gdkit
// command-line tools do.
func loadGdkitSnapshot(t *testing.T, root string) *project.Snapshot {
	t.Helper()

	snapshot, err := project.Load(project.Config{Root: root, SourceRoots: []string{"."}})
	if err != nil {
		t.Fatalf("load project: %v", err)
	}
	return snapshot
}

// TestGeneratedProjectPassesGdkitLint runs gdkit's linter, under its default
// configuration, over the GDScript generated from each conformance fixture and
// requires zero diagnostics.
//
// The gate is scoped to those schemas rather than to every possible schema.
// The formatter cannot break a single long identifier or type annotation across
// lines, so a schema with very long message, field or enum names still exceeds
// gdkit's max-line-length. Suppressing that rule in generated output would hide
// genuine formatting regressions, so the gate attests to the fixtures instead.
func TestGeneratedProjectPassesGdkitLint(t *testing.T) {
	for _, profile := range conformanceProfiles {
		for _, fixture := range conformanceFixtures {
			t.Run(profile.name+"/"+fixture.name, func(t *testing.T) {
				root := writeCorpusProjectWithOptions(t, fixture, profile.options)

				linter, err := lint.New(lint.DefaultConfig())
				if err != nil {
					t.Fatalf("new linter: %v", err)
				}
				snapshot := loadGdkitSnapshot(t, root)
				for _, diagnostic := range linter.Lint(snapshot).Diagnostics {
					t.Errorf("%s/%s: %s:%d:%d: %s (%s)", profile.name, fixture.name, diagnostic.Path,
						diagnostic.Line, diagnostic.Column, diagnostic.Message, diagnostic.Rule)
				}
				if len(snapshot.Scripts) == 0 {
					t.Errorf("%s/%s: lint examined no scripts, so it attests to nothing", profile.name, fixture.name)
				}
			})
		}
	}
}

// TestGeneratedProjectPassesGdkitFormat runs gdkit's formatter, under its
// default configuration, over the GDScript generated from each conformance
// fixture and requires that no file would be rewritten.
//
// This is the in-process equivalent of `gdkit format --check`: the formatter
// performs no I/O, and a file whose canonical form differs from what the
// generator emitted comes back as a result with Changed set. A file that could
// not be formatted at all — it does not parse, or formatting it would not
// preserve its syntax tree, its tokens or the code a lint suppression applies
// to — comes back as a diagnostic instead. Both are failures here.
//
// Like the lint gate, this covers the conformance fixtures rather than every
// schema; see TestGeneratedProjectPassesGdkitLint for why.
func TestGeneratedProjectPassesGdkitFormat(t *testing.T) {
	for _, profile := range conformanceProfiles {
		for _, fixture := range conformanceFixtures {
			t.Run(profile.name+"/"+fixture.name, func(t *testing.T) {
				root := writeCorpusProjectWithOptions(t, fixture, profile.options)

				formatter, err := gdkitformat.New(gdkitformat.DefaultConfig())
				if err != nil {
					t.Fatalf("new formatter: %v", err)
				}
				report := formatter.Format(loadGdkitSnapshot(t, root))

				for _, diagnostic := range report.Diagnostics {
					t.Errorf("%s/%s: %s:%d:%d: %s (%s)", profile.name, fixture.name, diagnostic.Path,
						diagnostic.Line, diagnostic.Column, diagnostic.Message, diagnostic.Rule)
				}
				// Report.Results carries an entry for every discovered file, so only
				// the ones flagged as changed are conformance failures.
				for _, result := range report.Changed() {
					t.Errorf("%s/%s: %s: generated source is not in gdkit canonical format",
						profile.name, fixture.name, result.Path)
				}
				if len(report.Results) == 0 {
					t.Errorf("%s/%s: format check examined no scripts, so it attests to nothing",
						profile.name, fixture.name)
				}
			})
		}
	}
}

// TestGeneratedProjectPassesGdkitUID runs gdkit's uid check over the project
// generated from each conformance fixture and requires zero diagnostics: every
// generated script must have a sidecar, holding a well-formed identifier no
// other script claims.
//
// This is the in-process equivalent of `gdkit uid check`.
func TestGeneratedProjectPassesGdkitUID(t *testing.T) {
	for _, profile := range conformanceProfiles {
		for _, fixture := range conformanceFixtures {
			t.Run(profile.name+"/"+fixture.name, func(t *testing.T) {
				root := writeCorpusProjectWithOptions(t, fixture, profile.options)

				report := gdkituid.Check(loadGdkitSnapshot(t, root))
				for _, diagnostic := range report.Diagnostics {
					t.Errorf("%s/%s: %s: %s (%s)", profile.name, fixture.name, diagnostic.Path,
						diagnostic.Message, diagnostic.Rule)
				}
				if report.Scripts == 0 {
					t.Errorf("%s/%s: uid check examined no scripts, so it attests to nothing",
						profile.name, fixture.name)
				}
			})
		}
	}
}

// TestNonConformingProtoIdentifiersReportNamingDiagnostics pins a *documented
// limitation*, not a bug, and must not be "fixed" by suppressing gdkit's
// naming rules or by renaming proto identifiers in the generator.
//
// Proto identifiers are carried through into GDScript names verbatim, so a
// schema that departs from protobuf's style guide produces GDScript names that
// gdkit's naming rules reject. The conformance guarantee is scoped to schemas
// that follow that style guide, and README.md and the website's generated-code
// page say so. This test keeps the documentation and the generator from
// drifting apart: a `camelCase` field must produce exactly the naming rules the
// docs predict and nothing else.
//
// Suppressing these rules in generated output would hide genuine naming
// problems there, and renaming identifiers would change the generated API,
// which is a deliberate decision this project has not taken. The remedy
// belongs in the consuming schema or in that project's own .gdkit/lint.json.
func TestNonConformingProtoIdentifiersReportNamingDiagnostics(t *testing.T) {
	const schema = `syntax = "proto3";
message Account {
  string userName = 1;
  int32 loginCount = 2;
}
`
	// The documented diagnostics: one class-variable-name per backing field,
	// and one function-name per accessor gdkit sees a non-snake_case name on.
	wantRules := map[string]int{
		"class-variable-name": 2,
		"function-name":       4,
	}

	dir := t.TempDir()
	protoPath := filepath.Join(dir, "account.proto")
	if err := os.WriteFile(protoPath, []byte(schema), 0o600); err != nil {
		t.Fatalf("write schema: %v", err)
	}

	root := writeCorpusProject(t, conformanceFixture{name: "camel_case_field", protoPath: protoPath})

	linter, err := lint.New(lint.DefaultConfig())
	if err != nil {
		t.Fatalf("new linter: %v", err)
	}
	snapshot := loadGdkitSnapshot(t, root)
	if len(snapshot.Scripts) == 0 {
		t.Fatal("lint examined no scripts, so it attests to nothing")
	}

	gotRules := map[string]int{}
	for _, diagnostic := range linter.Lint(snapshot).Diagnostics {
		gotRules[diagnostic.Rule]++
	}

	for rule, want := range wantRules {
		if gotRules[rule] != want {
			t.Errorf("rule %s: got %d diagnostics, want %d", rule, gotRules[rule], want)
		}
	}
	for rule, got := range gotRules {
		if _, documented := wantRules[rule]; !documented {
			t.Errorf("undocumented rule %s reported %d diagnostics; either the generator "+
				"regressed or the documented limits need updating", rule, got)
		}
	}
}

func TestMangledRuntimeBaseClassesPassGdkitLintFormatAndUID(t *testing.T) {
	const schema = `syntax = "proto3";
message CollidingPacket {
  int64 varint_value = 1;
  int64 varint_value_2 = 2;
  int32 varint_size = 3;
  bool decode_varint = 4;
}
message StoredCollidingPacket {
  option (gdproto.resource) = true;
  int64 varint_value = 1;
}
`
	specs := []generator.BaseClassMemberSpec{
		{
			PreferredName: "_varint_value",
			Build: func(names generator.BaseClassNames) gdast.Node {
				return gdast.VarDeclaration{
					Name:         names.Resolve("_varint_value"),
					TypeHint:     "int",
					InitialValue: gdast.Lit(0),
				}
			},
		},
		{
			PreferredName: "_varint_size",
			Build: func(names generator.BaseClassNames) gdast.Node {
				return gdast.VarDeclaration{
					Name:         names.Resolve("_varint_size"),
					TypeHint:     "int",
					InitialValue: gdast.Lit(0),
				}
			},
		},
		{
			PreferredName: "_decode_varint",
			Build: func(names generator.BaseClassNames) gdast.Node {
				return gdast.Function{
					Name: names.Resolve("_decode_varint"),
					Parameters: []gdast.Parameter{
						{Name: "data", TypeHint: "PackedByteArray"},
						{Name: "offset", TypeHint: "int"},
					},
					ReturnType: "bool",
					Body: []gdast.Statement{
						gdast.IfStatement{
							Condition: gdast.Ge(gdast.V("offset"), gdast.Call(gdast.Attr(gdast.V("data"), "size"))),
							Body:      []gdast.Statement{gdast.Ret(gdast.Lit(false))},
						},
						gdast.Assign(names.Resolve("_varint_value"), gdast.RawExpression{Code: "data[offset]"}),
						gdast.Assign(names.Resolve("_varint_size"), gdast.Lit(1)),
						gdast.Ret(gdast.Lit(true)),
					},
				}
			},
		},
	}

	tokens, err := lexer.Tokenize(schema, "colliding.proto")
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	file, err := parser.Parse(tokens, "colliding.proto")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	files, _, err := generator.GenerateWithBaseClassSpecs(
		file,
		"colliding.proto",
		nil,
		generator.DefaultOptions(),
		specs,
	)
	if err != nil {
		t.Fatalf("generate messages: %v", err)
	}
	baseClasses, err := generator.GenerateRuntimeBaseClassesWithSpecs(
		[]generator.FileEntry{{File: file, Filename: "colliding.proto"}},
		specs,
	)
	if err != nil {
		t.Fatalf("generate base classes: %v", err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "project.godot"), []byte(""), 0o600); err != nil {
		t.Fatalf("write project.godot: %v", err)
	}
	for _, generated := range append(files, baseClasses...) {
		content, err := generated.Source()
		if err != nil {
			t.Fatalf("source for %s: %v", generated.Filename, err)
		}
		writeCorpusFile(t, root, generated.Filename, content)
	}
	writeCorpusFile(t, root, generator.ProtoCoreUtilsFilename, generator.GenerateProtoCoreUtilsRaw())

	snapshot := loadGdkitSnapshot(t, root)

	linter, err := lint.New(lint.DefaultConfig())
	if err != nil {
		t.Fatalf("new linter: %v", err)
	}
	for _, diagnostic := range linter.Lint(snapshot).Diagnostics {
		t.Errorf("lint: %s:%d:%d: %s (%s)", diagnostic.Path,
			diagnostic.Line, diagnostic.Column, diagnostic.Message, diagnostic.Rule)
	}

	formatter, err := gdkitformat.New(gdkitformat.DefaultConfig())
	if err != nil {
		t.Fatalf("new formatter: %v", err)
	}
	formatReport := formatter.Format(snapshot)
	for _, diagnostic := range formatReport.Diagnostics {
		t.Errorf("format diagnostic: %s:%d:%d: %s (%s)", diagnostic.Path,
			diagnostic.Line, diagnostic.Column, diagnostic.Message, diagnostic.Rule)
	}
	for _, changed := range formatReport.Changed() {
		t.Errorf("format changed: %s", changed.Path)
	}

	uidReport := gdkituid.Check(snapshot)
	for _, diagnostic := range uidReport.Diagnostics {
		t.Errorf("uid: %s: %s (%s)", diagnostic.Path, diagnostic.Message, diagnostic.Rule)
	}
}
