package generator

import "fmt"

// Schema holds precomputed cross-file type resolution, declaration indexing,
// and runtime base-class identifier state for a fixed set of proto FileEntries.
// Reusing a Schema across a multi-file compilation batch avoids rebuilding
// O(N) cross-file indexes for every file in the request.
type Schema struct {
	entries             []FileEntry
	baseClassSpecs      []BaseClassMemberSpec
	baseClassNames      BaseClassNames
	declarations        *declarationIndex
	coreResolver        *NameResolver
	coreResolverErr     error
	coreResolverReady   bool
	messageResolver     *NameResolver
	messageResolverErr  error
	messageResolverInit bool
}

// NewSchema builds a reusable Schema for entries using the default runtime
// base-class member specifications.
func NewSchema(entries []FileEntry) (*Schema, error) {
	return NewSchemaWithBaseClassSpecs(entries, defaultBaseClassMemberSpecs)
}

// NewSchemaWithBaseClassSpecs builds a reusable Schema for entries using
// baseClassSpecs.
func NewSchemaWithBaseClassSpecs(entries []FileEntry, baseClassSpecs []BaseClassMemberSpec) (*Schema, error) {
	copiedEntries := make([]FileEntry, len(entries))
	copy(copiedEntries, entries)

	baseClassNames, err := AllocateBaseClassNamesWithSpecs(copiedEntries, baseClassSpecs)
	if err != nil {
		return nil, err
	}
	return &Schema{
		entries:        copiedEntries,
		baseClassSpecs: baseClassSpecs,
		baseClassNames: baseClassNames,
		declarations:   newDeclarationIndex(copiedEntries),
	}, nil
}

func (s *Schema) resolverFor(reserveMessageBaseClasses bool) (*NameResolver, error) {
	if reserveMessageBaseClasses {
		if !s.messageResolverInit {
			s.messageResolver, s.messageResolverErr = newNameResolver(s.entries, true)
			s.messageResolverInit = true
		}
		return s.messageResolver, s.messageResolverErr
	}
	if !s.coreResolverReady {
		s.coreResolver, s.coreResolverErr = newNameResolver(s.entries, false)
		s.coreResolverReady = true
	}
	return s.coreResolver, s.coreResolverErr
}

// GenerateFile generates the GDScript files for s.entries[entryIndex] using the
// schema's shared cross-file indexes.
func (s *Schema) GenerateFile(entryIndex int, options Options) ([]GeneratedFile, error) {
	if entryIndex < 0 || entryIndex >= len(s.entries) {
		return nil, fmt.Errorf("schema entry index %d out of range [0, %d)", entryIndex, len(s.entries))
	}
	target := s.entries[entryIndex]
	prefix, err := ResolvePrefix(target.File, target.Filename)
	if err != nil {
		return nil, err
	}
	resolver, err := s.resolverFor(HasMessages(target.File))
	if err != nil {
		return nil, err
	}

	declarations := s.declarations
	if declarations.hasDuplicateFullName {
		orderedEntries := make([]FileEntry, 0, len(s.entries))
		orderedEntries = append(orderedEntries, target)
		for otherIndex, otherEntry := range s.entries {
			if otherIndex == entryIndex {
				continue
			}
			orderedEntries = append(orderedEntries, otherEntry)
		}
		declarations = newDeclarationIndex(orderedEntries)
	}

	g := newGeneratorWithIndex(
		target.File,
		target.Filename,
		prefix,
		options,
		s.baseClassNames,
		resolver,
		declarations,
	)
	g.resolveFieldTypes()
	if g.firstErr != nil {
		return nil, g.firstErr
	}
	return g.generate()
}

// GenerateRuntimeBaseClasses builds the shared ProtoMessage and
// ProtoResourceMessage runtime base class files using the schema's preallocated
// BaseClassNames.
func (s *Schema) GenerateRuntimeBaseClasses() []GeneratedFile {
	return []GeneratedFile{
		buildRuntimeBaseClassFile(
			ProtoMessageFilename,
			ProtoMessageClassName,
			"RefCounted",
			"Shared base class for generated RefCounted protobuf messages",
			s.baseClassSpecs,
			s.baseClassNames,
		),
		buildRuntimeBaseClassFile(
			ProtoResourceMessageFilename,
			ProtoResourceMessageClassName,
			"Resource",
			"Shared base class for generated Resource protobuf messages",
			s.baseClassSpecs,
			s.baseClassNames,
		),
	}
}
