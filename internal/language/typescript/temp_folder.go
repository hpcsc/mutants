package typescript

import (
	"os"
	"path/filepath"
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

func (f tempFolder) unmeasuredFile() string {
	return filepath.Join(string(f), "unmeasured.json")
}

func (f tempFolder) mutated(original string) string {
	return filepath.Join(string(f), "mutant", filepath.Base(original))
}
