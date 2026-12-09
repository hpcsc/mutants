package typescript

import (
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/hpcsc/mutants/internal/process"
)

type tempFolder string

func newTempFolder(prefix string) (tempFolder, error) {
	folder, err := os.MkdirTemp("", prefix)
	return tempFolder(folder), err
}

func (f tempFolder) remove() {
	_ = os.RemoveAll(string(f))
}

func (f tempFolder) testResultsFile() string {
	return filepath.Join(string(f), "results.json")
}

func (f tempFolder) cacheFolder() string {
	return filepath.Join(string(f), "cache")
}

func (f tempFolder) coverageFolder() string {
	return filepath.Join(string(f), "coverage")
}

type mutatedFile struct {
	OriginalPath string `json:"originalPath"`
	MutatedPath  string `json:"mutatedPath"`
}

func (f tempFolder) mutated(original string) string {
	return filepath.Join(string(f), "mutant", filepath.Base(original))
}

type framework interface {
	name() string
	configured(folder string) bool
	// coverageCommand takes the changed files of the project as paths from its folder, and writes the istanbul coverage
	// of them into the coverage folder of temp.
	coverageCommand(p project, temp tempFolder, changed []string) (process.Command, error)
	mutantCommand(p project, temp tempFolder, file mutatedFile) (process.Command, error)
	notViable(results testResults) (string, bool)
}

var frameworks = map[string]framework{"vitest": vitest{}}

// Frameworks gives the names that Settings.Framework takes.
func Frameworks() []string {
	return slices.Sorted(maps.Keys(frameworks))
}
