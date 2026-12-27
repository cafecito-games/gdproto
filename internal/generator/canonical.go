package generator

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/cafecito-games/gdparser"
	"github.com/cafecito-games/gdparser/format"
)

var godotFormatStyle = format.GodotStyle()

// Canonicalize returns source in the canonical GDScript form that gdkit's
// formatter produces. gdkit's `format` tool delegates to gdparser's
// formatter, and gdkit's default config is field-for-field gdparser's
// GodotStyle, so output that has been through this function passes
// `gdkit format check` against gdkit's defaults.
//
// filename is used to place errors. An error means gdproto emitted GDScript
// that does not parse, or that the formatter is not idempotent over it —
// either way a bug, so callers surface it rather than writing the source.
func Canonicalize(filename, source string) (string, error) {
	file, err := gdparser.ParseFile(filename, []byte(source))
	if err != nil {
		return "", fmt.Errorf("gdproto emitted GDScript that does not parse: %w", err)
	}

	formatted := format.FileWithOptions(file, godotFormatStyle)
	canonical := formatted
	if !strings.HasSuffix(canonical, "\n") {
		canonical += "\n"
	}

	// When source already matches the formatted output, ParseFile(source) has
	// already parsed canonical verbatim and FileWithOptions(file) has already
	// demonstrated that canonical is a fixed point of the formatter. Otherwise,
	// reparse and reformat to verify parseability and idempotence explicitly.
	if canonical != source && formatted != source {
		reparsed, err := gdparser.ParseFile(filename, []byte(formatted))
		if err != nil {
			return "", fmt.Errorf("formatted output does not parse: %w", err)
		}

		// `gdkit format check` reports a file when a formatting pass would change
		// it, so conformance rests on the formatter being idempotent rather than
		// merely producing parseable output. Checking that here means a gdparser
		// regression surfaces as a generation failure instead of as output that
		// looks canonical and fails in every downstream project.
		if again := format.FileWithOptions(reparsed, godotFormatStyle); again != formatted {
			return "", fmt.Errorf("formatting %s is not idempotent: a second pass changes the output", filename)
		}
	}

	return canonical, nil
}

// RenderSources canonicalizes each GeneratedFile in files concurrently across
// bounded workers and returns their rendered GDScript sources in the exact
// input slice order. If one or more files fail to canonicalize, RenderSources
// returns the error from the lowest failing index so diagnostics remain
// deterministic.
func RenderSources(files []GeneratedFile) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if len(files) == 1 {
		source, err := files[0].Source()
		if err != nil {
			return nil, err
		}
		return []string{source}, nil
	}

	sources := make([]string, len(files))
	renderErrors := make([]error, len(files))
	workerCount := runtime.GOMAXPROCS(0)
	if workerCount < 1 {
		workerCount = 1
	}
	if workerCount > len(files) {
		workerCount = len(files)
	}

	var nextIndex atomic.Int64
	var waitGroup sync.WaitGroup
	waitGroup.Add(workerCount)
	for worker := 0; worker < workerCount; worker++ {
		go func() {
			defer waitGroup.Done()
			for {
				index := int(nextIndex.Add(1) - 1)
				if index >= len(files) {
					return
				}
				sources[index], renderErrors[index] = files[index].Source()
			}
		}()
	}
	waitGroup.Wait()

	for _, err := range renderErrors {
		if err != nil {
			return nil, err
		}
	}
	return sources, nil
}
