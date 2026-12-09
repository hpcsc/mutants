package typescript

import (
	"path/filepath"

	"github.com/hpcsc/mutants/internal/process"
)

type tempFolder string

func (f tempFolder) testResults() string {
	return filepath.Join(string(f), "results.json")
}

func (f tempFolder) cache() string {
	return filepath.Join(string(f), "cache")
}

type framework interface {
	name() string
	configured(folder string) bool
	coverageCommand(p project, temp tempFolder) (process.Command, error)
}

var frameworks = map[string]framework{"vitest": vitest{}}
