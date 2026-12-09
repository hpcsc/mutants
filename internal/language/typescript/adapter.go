package typescript

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/hpcsc/mutants/internal/diff"
	"github.com/hpcsc/mutants/internal/language"
	"github.com/hpcsc/mutants/internal/mutant"
	"github.com/hpcsc/mutants/internal/operator"
	"github.com/hpcsc/mutants/internal/operator/astgrep"
)

type Settings struct {
	Workers   int
	Framework string
}

type adapter struct {
	sources *sourceFiles
}

func New(root string, settings Settings) language.Adapter {
	return &adapter{sources: newSourceFiles(root, astgrep.New(root))}
}

func (a *adapter) Name() string {
	return "typescript"
}

func (a *adapter) Extensions() []string {
	return []string{".ts", ".mts", ".cts", ".tsx", ".js", ".mjs", ".cjs", ".jsx"}
}

func (a *adapter) IndentationMatters() bool {
	return false
}

// TestFile takes the files of the skip rule test-file in skip/typescript/test_file.yml.
func (a *adapter) TestFile(file string) bool {
	name := path.Base(file)
	folders := strings.Split(path.Dir(file), "/")
	return strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") ||
		slices.Contains(folders, "__tests__") || slices.Contains(folders, "__mocks__")
}

func (a *adapter) Keep(candidate operator.Edit) bool {
	return candidate.Replacement != candidate.Original
}

func (a *adapter) Function(file string, offset int) string {
	return a.sources.function(file, offset)
}

func (a *adapter) Uncovered(ctx context.Context, mutants []mutant.Mutant, _ diff.Lines) (map[mutant.ID]string, error) {
	return map[mutant.ID]string{}, nil
}

func (a *adapter) Runner() mutant.Runner {
	return nil
}

var _ language.Adapter = (*adapter)(nil)
