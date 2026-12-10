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

const (
	returnEmptyRules    = "RETURN_EMPTY/"
	returnTrueAnnotated = "RETURN_TRUE/annotated"
)

var (
	typeScriptExtensions = []string{".ts", ".mts", ".cts", ".tsx"}
	javaScriptExtensions = []string{".js", ".mjs", ".cjs", ".jsx"}
)

type Settings struct {
	Workers   int
	Framework string
}

type adapter struct {
	sources  *sourceFiles
	coverage *coverage
	runner   *runner
}

func New(root string, settings Settings) language.Adapter {
	projects := newProjects(root, settings.Framework)
	coverage := newCoverage(settings, projects)
	return &adapter{
		sources:  newSourceFiles(root, astgrep.New(root)),
		coverage: coverage,
		runner:   &runner{root: root, projects: projects, coverage: coverage},
	}
}

func (a *adapter) Name() string {
	return "typescript"
}

func (a *adapter) Extensions() []string {
	return slices.Concat(typeScriptExtensions, javaScriptExtensions)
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

// vitest and babel-jest strip the types with no check, so a mutant with a type error runs, and ts-jest makes it NOT
// VIABLE.
func (a *adapter) Keep(candidate operator.Edit) bool {
	if candidate.Replacement == candidate.Original {
		return false
	}
	javaScript := slices.Contains(javaScriptExtensions, path.Ext(candidate.File))
	switch {
	case strings.HasPrefix(candidate.Rule, returnEmptyRules) && javaScript:
		return candidate.Replacement == "undefined"
	case strings.HasPrefix(candidate.Rule, returnEmptyRules):
		return candidate.Replacement == a.emptyOf(a.sources.returnType(candidate.File, candidate.Start))
	case candidate.Rule == returnTrueAnnotated:
		return a.sources.returnType(candidate.File, candidate.Start) == "boolean"
	case javaScript:
		return true
	}
	switch candidate.Operator {
	case "ERROR_REMOVE":
		return a.emptyOf(a.sources.returnType(candidate.File, candidate.Start)) == "undefined"
	case "NAMED_VALUE_REMOVE", "ARGUMENT_EMPTY":
		return false
	case "NAMED_VALUE_SWAP":
		return a.sources.canSwap(candidate.File, candidate.Start, candidate.End)
	case "INVERT_LOGICAL", "EXPRESSION_REMOVE":
		return a.sources.isBooleanLogical(candidate.File, candidate.Start, candidate.End)
	case "BRANCH_IF", "BRANCH_ELSE", "BRANCH_CASE":
		return !a.sources.leavesFunction(candidate.File, candidate.Start, candidate.End) ||
			a.emptyOf(a.sources.returnType(candidate.File, candidate.Start)) == "undefined"
	}
	return true
}

func (a *adapter) Function(file string, offset int) string {
	return a.sources.function(file, offset)
}

func (a *adapter) Uncovered(ctx context.Context, mutants []mutant.Mutant, _ diff.Lines) (map[mutant.ID]string, error) {
	return a.coverage.uncovered(ctx, mutants)
}

func (a *adapter) Runner() mutant.Runner {
	return a.runner
}

func (a *adapter) emptyOf(returnType string) string {
	members := a.unionOf(returnType)
	switch {
	case slices.Contains(members, "undefined"), slices.Contains(members, "void"):
		return "undefined"
	case slices.Contains(members, "null"):
		return "null"
	case len(members) != 1:
		return ""
	}
	switch name := members[0]; {
	case name == "number":
		return "0"
	case name == "string":
		return `""`
	case name == "boolean":
		return "false"
	case name == "any", name == "unknown":
		return "undefined"
	case name == "object", strings.HasPrefix(name, "Record<"):
		return "{}"
	case strings.HasSuffix(name, "[]"), strings.HasPrefix(name, "Array<"), strings.HasPrefix(name, "ReadonlyArray<"):
		return "[]"
	}
	return ""
}

func (a *adapter) unionOf(returnType string) []string {
	var members []string
	depth, start := 0, 0
	for i := 0; i < len(returnType); i++ {
		switch returnType[i] {
		case '<', '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '>':
			if !strings.HasSuffix(returnType[:i], "=") {
				depth--
			} else if depth == 0 {
				return nil
			}
		case '|':
			if depth == 0 {
				members = append(members, strings.TrimSpace(returnType[start:i]))
				start = i + 1
			}
		}
	}
	members = append(members, strings.TrimSpace(returnType[start:]))
	return slices.DeleteFunc(members, func(member string) bool { return member == "" })
}

var _ language.Adapter = (*adapter)(nil)
