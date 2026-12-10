package typescript

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hpcsc/mutants/internal/process"
)

var (
	//go:embed mutants.jest.config.cjs
	jestWrapperConfig string
	//go:embed mutants_transformer.cjs
	jestTransformer string
)

// typescriptError is a diagnostic of ts-jest, which fails the test file that imports a mutated file that does not
// compile.
var typescriptError = regexp.MustCompile(`error TS\d+`)

// parseError is a SyntaxError of babel, which names the absolute path of the file that it cannot parse and the place.
// A SyntaxError that the code throws while its module loads, such as one of JSON.parse, has neither.
var parseError = regexp.MustCompile(`SyntaxError: (/|[A-Za-z]:\\).*?: .+ \(\d+:\d+\)`)

var jestConfigs = []string{"jest.config.js", "jest.config.ts", "jest.config.mjs", "jest.config.cjs", "jest.config.mts", "jest.config.cts", "jest.config.json"}

type jestPaths struct {
	CacheFolder    string `json:"cacheFolder"`
	CoverageFolder string `json:"coverageFolder"`
	UnmeasuredFile string `json:"unmeasuredFile"`
	Transformer    string `json:"transformer"`
}

type jestCoverage struct {
	Changed []string `json:"changed"`
}

type jest struct{}

func (j jest) name() string {
	return "jest"
}

func (j jest) configured(folder string) bool {
	for _, file := range jestConfigs {
		if _, err := os.Stat(filepath.Join(folder, file)); err == nil {
			return true
		}
	}
	var manifest map[string]json.RawMessage
	content, _ := os.ReadFile(filepath.Join(folder, "package.json"))
	_ = json.Unmarshal(content, &manifest)
	_, found := manifest["jest"]
	return found
}

func (j jest) coverageCommand(p project, temp tempFolder, changed []string) (process.Command, error) {
	return j.command(p, temp, nil, &jestCoverage{Changed: changed})
}

func (j jest) mutantCommand(p project, temp tempFolder, o overlay) (process.Command, error) {
	return j.command(p, temp, &o, nil)
}

// notViable gives the error of a test file that did not load because the mutated file does not compile.
func (j jest) notViable(results testResults) (string, bool) {
	for _, file := range results.TestResults {
		if strings.Contains(file.Message, jestSuiteFailure) && (typescriptError.MatchString(file.Message) || parseError.MatchString(file.Message)) {
			return strings.TrimSpace(file.Message), true
		}
	}
	return "", false
}

func (j jest) command(p project, temp tempFolder, o *overlay, coverage *jestCoverage) (process.Command, error) {
	paths := jestPaths{CacheFolder: temp.cacheFolder(), CoverageFolder: temp.coverageFolder(), UnmeasuredFile: temp.unmeasuredFile()}
	if o != nil {
		paths.Transformer = filepath.Join(string(temp), "mutants_transformer.cjs")
		if err := os.WriteFile(paths.Transformer, []byte(jestTransformer), 0o600); err != nil {
			return process.Command{}, err
		}
	}
	var values []string
	for _, value := range []any{p.folder, paths, o, coverage} {
		text, err := json.Marshal(value)
		if err != nil {
			return process.Command{}, err
		}
		values = append(values, string(text))
	}
	config := filepath.Join(string(temp), "mutants.jest.config.cjs")
	text := fmt.Sprintf("const projectFolder = %s\nconst paths = %s\nconst overlay = %s\nconst coverage = %s\n\n%s", values[0], values[1], values[2], values[3], jestWrapperConfig)
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
		return process.Command{}, err
	}
	return process.Command{
		Program:   p.binary,
		Arguments: []string{"--config", config, "--ci", "--runInBand", "--forceExit", "--passWithNoTests", "--json", "--outputFile", temp.testResultsFile()},
		Folder:    p.folder,
	}, nil
}
