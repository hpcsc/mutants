package typescript

import (
	"maps"
	"slices"

	"github.com/hpcsc/mutants/internal/process"
)

// workspaceMarker starts the error that each wrapper config throws for a config with more than one project.
const workspaceMarker = "MUTANTS_WORKSPACE"

// overlay pairs the original file of a mutant run with the file that holds its mutated source, which the run reads in
// its place.
type overlay struct {
	OriginalPath string `json:"originalPath"`
	MutatedPath  string `json:"mutatedPath"`
}

type framework interface {
	name() string
	configured(folder string) bool
	// coverageCommand takes the changed files of the project as real absolute paths, and writes the istanbul coverage of
	// them into the coverage folder of temp.
	coverageCommand(p project, temp tempFolder, changed []string) (process.Command, error)
	mutantCommand(p project, temp tempFolder, o overlay) (process.Command, error)
	notViable(results testResults) (string, bool)
}

var frameworks = map[string]framework{"jest": jest{}, "vitest": vitest{}}

// Frameworks gives the names that Settings.Framework takes.
func Frameworks() []string {
	return slices.Sorted(maps.Keys(frameworks))
}
