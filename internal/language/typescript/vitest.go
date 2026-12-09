package typescript

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hpcsc/mutants/internal/process"
)

//go:embed mutants.vitest.config.mjs
var vitestConfig string

const workspaceMarker = "MUTANTS_WORKSPACE"

var globCharacter = regexp.MustCompile(`[\[\]{}()*?!+@]`)

var (
	coverageProviders = []string{"v8", "istanbul"}
	vitestConfigs     = []string{"vitest.config.ts", "vitest.config.mts", "vitest.config.cts", "vitest.config.js", "vitest.config.mjs", "vitest.config.cjs"}
	viteConfigs       = []string{"vite.config.ts", "vite.config.mts", "vite.config.cts", "vite.config.js", "vite.config.mjs", "vite.config.cjs"}
	vitestWorkspaces  = []string{"vitest.workspace.ts", "vitest.workspace.mts", "vitest.workspace.js", "vitest.workspace.mjs", "vitest.workspace.json"}
)

type vitestPaths struct {
	CacheFolder     string `json:"cacheFolder"`
	TestResultsFile string `json:"testResultsFile"`
	CoverageFolder  string `json:"coverageFolder"`
}

type vitestCoverage struct {
	Provider string   `json:"provider"`
	Include  []string `json:"include"`
}

type vitest struct{}

func (v vitest) name() string {
	return "vitest"
}

func (v vitest) configured(folder string) bool {
	return v.find(folder, vitestConfigs) != ""
}

func (v vitest) coverageCommand(p project, temp tempFolder, changed []string) (process.Command, error) {
	provider := v.coverageProvider(p)
	if provider == "" {
		return process.Command{}, fmt.Errorf("the vitest project in %s has no @vitest/coverage-v8 or @vitest/coverage-istanbul: add one to its devDependencies", p.path)
	}
	include := make([]string, 0, len(changed))
	for _, file := range changed {
		include = append(include, globCharacter.ReplaceAllString(file, `\$0`))
	}
	return v.command(p, temp, nil, &vitestCoverage{Provider: provider, Include: include})
}

func (v vitest) mutantCommand(p project, temp tempFolder, file mutatedFile) (process.Command, error) {
	return v.command(p, temp, &file, nil)
}

// coverageProvider looks for a provider as Node looks for a package: in node_modules of the project and of each
// folder above it.
func (v vitest) coverageProvider(p project) string {
	for folder := p.folder; ; folder = filepath.Dir(folder) {
		for _, provider := range coverageProviders {
			if _, err := os.Stat(filepath.Join(folder, "node_modules", "@vitest", "coverage-"+provider, "package.json")); err == nil {
				return provider
			}
		}
		if folder == filepath.Dir(folder) {
			return ""
		}
	}
}

func (v vitest) command(p project, temp tempFolder, file *mutatedFile, coverage *vitestCoverage) (process.Command, error) {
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
	var values []string
	for _, value := range []any{vitestPaths{CacheFolder: temp.cacheFolder(), TestResultsFile: temp.testResultsFile(), CoverageFolder: temp.coverageFolder()}, file, coverage} {
		text, err := json.Marshal(value)
		if err != nil {
			return process.Command{}, err
		}
		values = append(values, string(text))
	}
	config := filepath.Join(string(temp), "mutants.vitest.config.mjs")
	text := fmt.Sprintf("%sconst paths = %s\nconst mutatedFile = %s\nconst coverage = %s\n\n%s", header, values[0], values[1], values[2], vitestConfig)
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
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
