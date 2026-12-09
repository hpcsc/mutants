package typescript

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hpcsc/mutants/internal/process"
)

//go:embed mutants.vitest.config.mjs
var vitestConfig string

const workspaceMarker = "MUTANTS_WORKSPACE"

var (
	vitestConfigs    = []string{"vitest.config.ts", "vitest.config.mts", "vitest.config.cts", "vitest.config.js", "vitest.config.mjs", "vitest.config.cjs"}
	viteConfigs      = []string{"vite.config.ts", "vite.config.mts", "vite.config.cts", "vite.config.js", "vite.config.mjs", "vite.config.cjs"}
	vitestWorkspaces = []string{"vitest.workspace.ts", "vitest.workspace.mts", "vitest.workspace.js", "vitest.workspace.mjs", "vitest.workspace.json"}
)

type vitestPaths struct {
	CacheFolder     string `json:"cacheFolder"`
	TestResultsFile string `json:"testResultsFile"`
	Original        string `json:"original,omitempty"`
	Mutated         string `json:"mutated,omitempty"`
}

type vitest struct{}

func (v vitest) name() string {
	return "vitest"
}

func (v vitest) configured(folder string) bool {
	return v.find(folder, vitestConfigs) != ""
}

func (v vitest) coverageCommand(p project, temp tempFolder) (process.Command, error) {
	return v.command(p, temp, vitestPaths{})
}

func (v vitest) mutantCommand(p project, temp tempFolder, original, mutated string) (process.Command, error) {
	return v.command(p, temp, vitestPaths{Original: original, Mutated: mutated})
}

func (v vitest) command(p project, temp tempFolder, paths vitestPaths) (process.Command, error) {
	if workspace := v.find(p.folder, vitestWorkspaces); workspace != "" {
		return process.Command{}, fmt.Errorf("the vitest project in %s has %s, and mutants does not run a vitest workspace", p.path, workspace)
	}
	header := "const project = {}\n"
	if config := v.find(p.folder, slices.Concat(vitestConfigs, viteConfigs)); config != "" {
		path, err := json.Marshal(filepath.Join(p.folder, config))
		if err != nil {
			return process.Command{}, err
		}
		header = fmt.Sprintf("import project from %s\n", path)
	}
	paths.CacheFolder, paths.TestResultsFile = temp.cacheFolder(), temp.testResultsFile()
	values, err := json.Marshal(paths)
	if err != nil {
		return process.Command{}, err
	}
	config := filepath.Join(string(temp), "mutants.vitest.config.mjs")
	if err := os.WriteFile(config, []byte(header+"const paths = "+string(values)+"\n\n"+vitestConfig), 0o600); err != nil {
		return process.Command{}, err
	}
	return process.Command{
		Program:   p.binary,
		Arguments: []string{"run", "--config", config},
		Folder:    p.folder,
		Env:       append(os.Environ(), "CI=true", "NO_COLOR=1"),
	}, nil
}

// notViable gives the error of a test file that did not load because the mutated file did not transform.
func (v vitest) notViable(results testResults) (string, bool) {
	for _, file := range results.TestResults {
		if strings.Contains(file.Message, "Transform failed") {
			return strings.TrimSpace(file.Message), true
		}
	}
	return "", false
}

// find gives the first of the files that the folder holds, and "" when it holds none.
func (v vitest) find(folder string, files []string) string {
	for _, file := range files {
		if _, err := os.Stat(filepath.Join(folder, file)); err == nil {
			return file
		}
	}
	return ""
}
