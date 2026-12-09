package typescript

import (
	"os"
	"path/filepath"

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

func (f tempFolder) mutated(original string) string {
	return filepath.Join(string(f), "mutant", filepath.Base(original))
}

type framework interface {
	name() string
	configured(folder string) bool
	coverageCommand(p project, temp tempFolder) (process.Command, error)
	mutantCommand(p project, temp tempFolder, original, mutated string) (process.Command, error)
	notViable(results testResults) (string, bool)
}

var frameworks = map[string]framework{"vitest": vitest{}}
