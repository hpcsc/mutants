//go:build unit

package operator_test

import (
	"cmp"
	"context"
	"go/format"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hpcsc/mutants/internal/operator"
	"github.com/hpcsc/mutants/internal/operator/astgrep"
	"github.com/stretchr/testify/require"
)

func loadPack(t *testing.T, repository string) operator.Pack {
	t.Helper()
	pack, err := operator.Load("go", repository, "")
	require.NoError(t, err)
	return pack
}

func operatorsOf(pack operator.Pack) []string {
	var operators []string
	for _, rule := range pack.Rules() {
		if !slices.Contains(operators, rule.Operator) {
			operators = append(operators, rule.Operator)
		}
	}
	return operators
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func editsOf(t *testing.T, operatorName, source string) []string {
	t.Helper()
	return changesOf(findEdits(t, operatorName, source))
}

func pythonEditsOf(t *testing.T, operatorName, source string) []string {
	t.Helper()
	return changesOf(findEditsIn(t, "a.py", operatorName, source))
}

func elixirEditsOf(t *testing.T, operatorName, source string) []string {
	t.Helper()
	return changesOf(findEditsIn(t, "a.ex", operatorName, source))
}

func typescriptEditsOf(t *testing.T, operatorName, source string) []string {
	t.Helper()
	return changesOf(findEditsIn(t, "a.ts", operatorName, source))
}

var typescriptPackExtensions = []string{".ts", ".mts", ".cts", ".tsx", ".js", ".mjs", ".cjs", ".jsx"}

func sameEditsInEachExtension(t *testing.T, operatorName, source string) []string {
	t.Helper()
	root := t.TempDir()
	var files []string
	for _, extension := range typescriptPackExtensions {
		files = append(files, "a"+extension)
		writeFile(t, filepath.Join(root, "a"+extension), source)
	}
	loaded, err := operator.Load("typescript", root, "")
	require.NoError(t, err)
	pack, err := loaded.Select([]string{operatorName})
	require.NoError(t, err)

	edits, err := pack.Edits(context.Background(), astgrep.New(root), root, files)

	require.NoError(t, err)
	slices.SortFunc(edits, func(a, b operator.Edit) int {
		return cmp.Or(a.Start-b.Start, strings.Compare(a.Replacement, b.Replacement))
	})
	changes := map[string][]string{}
	for _, edit := range edits {
		changes[edit.File] = append(changes[edit.File], edit.Original+" -> "+edit.Replacement)
	}
	for _, file := range files {
		require.Equal(t, changes["a.ts"], changes[file], file)
	}
	return changes["a.ts"]
}

func changesOf(edits []operator.Edit) []string {
	var changes []string
	for _, edit := range edits {
		changes = append(changes, edit.Original+" -> "+edit.Replacement)
	}
	return changes
}

func findEdits(t *testing.T, operatorName, source string) []operator.Edit {
	t.Helper()
	return findEditsIn(t, "a.go", operatorName, source)
}

func findEditsIn(t *testing.T, file, operatorName, source string) []operator.Edit {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, file), source)
	languages := map[string]string{".go": "go", ".py": "python", ".ex": "elixir"}
	for _, extension := range typescriptPackExtensions {
		languages[extension] = "typescript"
	}
	loaded, err := operator.Load(languages[filepath.Ext(file)], root, "")
	require.NoError(t, err)
	pack, err := loaded.Select([]string{operatorName})
	require.NoError(t, err)

	edits, err := pack.Edits(context.Background(), astgrep.New(root), root, []string{file})

	require.NoError(t, err)
	slices.SortFunc(edits, func(a, b operator.Edit) int { return a.Start - b.Start })
	return edits
}

func mutated(t *testing.T, source string, edit operator.Edit) string {
	t.Helper()
	return formatted(t, source[:edit.Start]+edit.Replacement+source[edit.End:])
}

func formatted(t *testing.T, source string) string {
	t.Helper()
	result, err := format.Source([]byte(source))
	require.NoError(t, err)
	var lines []string
	for _, line := range strings.Split(string(result), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

type fixedMatches []operator.Match

func (m fixedMatches) Match(context.Context, []operator.Rule, []string) ([]operator.Match, error) {
	return m, nil
}

func TestPack(t *testing.T) {
	t.Run("load", func(t *testing.T) {
		t.Run("a rule in the repository adds an operator", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/NIL_MAP.yml"), "id: NIL_MAP\nlanguage: go\nrule:\n  pattern: map[$K]$V{}\nfix: nil\n")

			pack := loadPack(t, repository)

			require.Contains(t, operatorsOf(pack), "NIL_MAP")
			require.Contains(t, operatorsOf(pack), "CONDITIONALS_BOUNDARY")
		})

		t.Run("a rule in mutants of the shared git folder adds an operator that is not standard, and names its file in full when the folder is outside the root", func(t *testing.T) {
			repository, sharedGitFolder := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(sharedGitFolder, "mutants/operators/go/NIL_MAP.yml"), "id: NIL_MAP\nlanguage: go\nrule:\n  pattern: map[$K]$V{}\nfix: nil\n")

			pack, err := operator.Load("go", repository, sharedGitFolder)

			require.NoError(t, err)
			nilMap := pack.Rules()[slices.IndexFunc(pack.Rules(), func(rule operator.Rule) bool { return rule.Operator == "NIL_MAP" })]
			boundary := pack.Rules()[slices.IndexFunc(pack.Rules(), func(rule operator.Rule) bool { return rule.Operator == "CONDITIONALS_BOUNDARY" })]
			require.Equal(t, filepath.Join(sharedGitFolder, "mutants/operators/go/NIL_MAP.yml"), nilMap.File)
			require.Equal(t, []bool{false, true}, []bool{nilMap.IsStandard(), boundary.IsStandard()})
			require.Empty(t, pack.Ignored())
		})

		t.Run("a skip rule in mutants of the shared git folder skips the edits inside its matches", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".git/mutants/skip/go/slog.yml"), "id: slog\nlanguage: go\nrule:\n  kind: call_expression\n  has:\n    field: function\n    regex: ^slog\\.Info$\n")
			writeFile(t, filepath.Join(repository, "a.go"), "package a\n\nfunc f(a int) int {\n\tslog.Info(\"total\", \"n\", a+1)\n\treturn a + 1\n}\n")
			loaded, err := operator.Load("go", repository, filepath.Join(repository, ".git"))
			require.NoError(t, err)
			pack, err := loaded.Select([]string{"ARITHMETIC_BASE"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(repository), repository, []string{"a.go"})

			require.NoError(t, err)
			require.Equal(t, []string{"a + 1 -> a - 1"}, changesOf(edits))
		})

		t.Run("with rules in .mutants and in the shared git folder, reads only .mutants, and names the folder that it ignores", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/NIL_MAP.yml"), "id: NIL_MAP\nlanguage: go\nrule:\n  pattern: map[$K]$V{}\nfix: nil\n")
			writeFile(t, filepath.Join(repository, ".git/mutants/operators/go/EMPTY_SLICE.yml"), "id: EMPTY_SLICE\nlanguage: go\nrule:\n  pattern: '[]$T{}'\nfix: nil\n")

			pack, err := operator.Load("go", repository, filepath.Join(repository, ".git"))

			require.NoError(t, err)
			require.Contains(t, operatorsOf(pack), "NIL_MAP")
			require.NotContains(t, operatorsOf(pack), "EMPTY_SLICE")
			require.Equal(t, []operator.IgnoredFolder{{Folder: ".git/mutants/operators/go", Because: ".mutants/operators/go"}}, pack.Ignored())
		})

		t.Run("a folder of skip rules in .mutants does not stop the rules of operators in the shared git folder", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/skip/go/slog.yml"), "id: slog\nlanguage: go\nrule:\n  kind: call_expression\n  has:\n    field: function\n    regex: ^slog\\.Info$\n")
			writeFile(t, filepath.Join(repository, ".git/mutants/operators/go/NIL_MAP.yml"), "id: NIL_MAP\nlanguage: go\nrule:\n  pattern: map[$K]$V{}\nfix: nil\n")

			pack, err := operator.Load("go", repository, filepath.Join(repository, ".git"))

			require.NoError(t, err)
			require.Contains(t, operatorsOf(pack), "NIL_MAP")
			require.Empty(t, pack.Ignored())
		})

		t.Run("a rule in the repository replaces the standard rule with the same id", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/plus.yml"), "id: ARITHMETIC_BASE/plus\nlanguage: go\nrule:\n  pattern: $A + $B\nfix: $A * $B\n")
			writeFile(t, filepath.Join(repository, "a.go"), "package a\n\nvar x = 1 + 2\n")
			pack, err := loadPack(t, repository).Select([]string{"ARITHMETIC_BASE"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(repository), repository, []string{"a.go"})

			require.NoError(t, err)
			require.Len(t, edits, 1)
			require.Equal(t, "1 * 2", edits[0].Replacement)
		})

		t.Run("a rule without a fix returns an error that names it", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/bad.yml"), "id: NO_FIX\nlanguage: go\nrule:\n  pattern: $A + $B\n")

			_, err := operator.Load("go", repository, "")

			require.ErrorContains(t, err, "NO_FIX has no fix")
		})

		t.Run("a rule for another language returns an error that names it", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/ts.yml"), "id: TS\nlanguage: typescript\nrule:\n  pattern: $A + $B\nfix: $A - $B\n")

			_, err := operator.Load("go", repository, "")

			require.ErrorContains(t, err, "TS is for \"typescript\"")
		})

		t.Run("a .yaml file in the repository can hold several rules, split by --- with a comment", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/nil.yaml"),
				"id: NIL_MAP\nlanguage: go\nrule:\n  pattern: map[$K]$V{}\nfix: nil\n--- # slices\nid: NIL_SLICE\nlanguage: go\nrule:\n  pattern: '[]$T{}'\nfix: nil\n")

			pack := loadPack(t, repository)

			require.Subset(t, operatorsOf(pack), []string{"NIL_MAP", "NIL_SLICE"})
		})

		t.Run("a rule without an id returns an error that names its file", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/bad.yml"), "language: go\nrule:\n  pattern: $A + $B\nfix: $A - $B\n")

			_, err := operator.Load("go", repository, "")

			require.ErrorContains(t, err, "read .mutants/operators/go/bad.yml: a rule has no id")
		})

		t.Run("a rule of an operator with the id of a skip rule returns an error that names it", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/log.yml"), "id: zerolog\nlanguage: go\nrule:\n  pattern: log.Print($A)\nfix: log.Print()\n")

			_, err := operator.Load("go", repository, "")

			require.EqualError(t, err, "the skip rule zerolog has the id of a rule of an operator")
		})

		t.Run("a skip rule in the repository with a fix returns an error that names it", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/skip/go/print.yml"), "id: print\nlanguage: go\nrule:\n  pattern: fmt.Println($$$A)\nfix: ''\n")

			_, err := operator.Load("go", repository, "")

			require.EqualError(t, err, "read .mutants/skip/go/print.yml: the skip rule print has a fix, but a skip rule changes no code")
		})

		t.Run("a language with no operators returns an error", func(t *testing.T) {
			_, err := operator.Load("cobol", t.TempDir(), "")

			require.ErrorContains(t, err, "no operators for cobol")
		})
	})

	t.Run("select", func(t *testing.T) {
		t.Run("no name runs every operator except the ones that are off by default", func(t *testing.T) {
			pack, err := loadPack(t, t.TempDir()).Select(nil)

			require.NoError(t, err)
			require.Contains(t, operatorsOf(pack), "CONDITIONALS_BOUNDARY")
			require.Contains(t, operatorsOf(pack), "NAMED_VALUE_SWAP")
			require.NotContains(t, operatorsOf(pack), "ERROR_CAUSE_REMOVE")
			require.NotContains(t, operatorsOf(pack), "ARGUMENT_EMPTY")
			require.NotContains(t, operatorsOf(pack), "CONDITION_TRUE")
		})

		t.Run("a rule in the repository for an operator that is off by default is also off by default", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/sprintf.yml"), "id: ERROR_CAUSE_REMOVE/sprintf\nlanguage: go\nrule:\n  pattern: fmt.Sprintf($$$A)\nfix: fmt.Sprint($$$A)\n")

			pack, err := loadPack(t, repository).Select(nil)

			require.NoError(t, err)
			require.NotContains(t, operatorsOf(pack), "ERROR_CAUSE_REMOVE")
		})

		t.Run("a name with - takes an operator out", func(t *testing.T) {
			pack, err := loadPack(t, t.TempDir()).Select([]string{"-NAMED_VALUE_SWAP"})

			require.NoError(t, err)
			require.Contains(t, operatorsOf(pack), "CONDITIONALS_BOUNDARY")
			require.NotContains(t, operatorsOf(pack), "NAMED_VALUE_SWAP")
		})

		t.Run("a name with + adds an operator that is off by default", func(t *testing.T) {
			pack, err := loadPack(t, t.TempDir()).Select([]string{"+ERROR_CAUSE_REMOVE"})

			require.NoError(t, err)
			require.Contains(t, operatorsOf(pack), "CONDITIONALS_BOUNDARY")
			require.Contains(t, operatorsOf(pack), "ERROR_CAUSE_REMOVE")
		})

		t.Run("names without a sign run only those operators", func(t *testing.T) {
			pack, err := loadPack(t, t.TempDir()).Select([]string{"BRANCH_IF", "ERROR_CAUSE_REMOVE"})

			require.NoError(t, err)
			require.ElementsMatch(t, []string{"BRANCH_IF", "ERROR_CAUSE_REMOVE"}, operatorsOf(pack))
		})

		t.Run("none runs no operator, and a name with + after it adds one", func(t *testing.T) {
			pack := loadPack(t, t.TempDir())

			none, err := pack.Select([]string{operator.None})
			require.NoError(t, err)
			oneMore, err := pack.Select([]string{operator.None, "+ERROR_CAUSE_REMOVE"})
			require.NoError(t, err)

			require.Empty(t, operatorsOf(none))
			require.Equal(t, []string{"ERROR_CAUSE_REMOVE"}, operatorsOf(oneMore))
		})

		t.Run("a name without a sign runs its operator in each pack that has it, and no default operator in the other packs", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/NIL_MAP.yml"), "id: NIL_MAP\nlanguage: go\nrule:\n  pattern: map[$K]$V{}\nfix: nil\n")
			inPython, err := operator.Load("python", repository, "")
			require.NoError(t, err)

			packs, err := operator.Select([]operator.Pack{loadPack(t, repository), inPython}, []string{"NIL_MAP"})

			require.NoError(t, err)
			require.Equal(t, [][]string{{"NIL_MAP"}, nil}, [][]string{operatorsOf(packs[0]), operatorsOf(packs[1])})
		})

		t.Run("a name with a sign changes only the packs that have its operator", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/NIL_MAP.yml"), "id: NIL_MAP\nlanguage: go\nrule:\n  pattern: map[$K]$V{}\nfix: nil\n")
			inPython, err := operator.Load("python", repository, "")
			require.NoError(t, err)

			packs, err := operator.Select([]operator.Pack{loadPack(t, repository), inPython}, []string{"-NIL_MAP"})

			require.NoError(t, err)
			require.NotContains(t, operatorsOf(packs[0]), "NIL_MAP")
			require.Contains(t, operatorsOf(packs[1]), "CONDITIONALS_BOUNDARY")
		})

		t.Run("a name that no pack has returns an error that names it", func(t *testing.T) {
			inPython, err := operator.Load("python", t.TempDir(), "")
			require.NoError(t, err)

			_, err = operator.Select([]operator.Pack{loadPack(t, t.TempDir()), inPython}, []string{"+NIL_MAP"})

			require.EqualError(t, err, "mutants has no operator NIL_MAP: mutants operators lists the operators")
		})

		t.Run("an unknown name returns an error that names it", func(t *testing.T) {
			_, err := loadPack(t, t.TempDir()).Select([]string{"-NOT_AN_OPERATOR"})

			require.ErrorContains(t, err, "no operator NOT_AN_OPERATOR")
		})

	})

	t.Run("edits", func(t *testing.T) {
		t.Run("CONDITIONALS_BOUNDARY moves each comparison to its boundary", func(t *testing.T) {
			edits := editsOf(t, "CONDITIONALS_BOUNDARY", "package a\n\nfunc f(a, b int) bool {\n\treturn a < b || a <= b || a > b || a >= b\n}\n")

			require.Equal(t, []string{"a < b -> a <= b", "a <= b -> a < b", "a > b -> a >= b", "a >= b -> a > b"}, edits)
		})

		t.Run("CONDITIONALS_NEGATION negates each comparison", func(t *testing.T) {
			edits := editsOf(t, "CONDITIONALS_NEGATION", "package a\n\nfunc f(a, b int) bool {\n\treturn a == b || a != b || a < b || a >= b || a > b || a <= b\n}\n")

			require.Equal(t, []string{
				"a == b -> a != b", "a != b -> a == b", "a < b -> a >= b", "a >= b -> a < b", "a > b -> a <= b", "a <= b -> a > b",
			}, edits)
		})

		t.Run("ARITHMETIC_BASE changes each arithmetic operator", func(t *testing.T) {
			edits := editsOf(t, "ARITHMETIC_BASE", "package a\n\nfunc f(a, b int) []int {\n\treturn []int{a + b, a - b, a * b, a / b, a % b}\n}\n")

			require.Equal(t, []string{"a + b -> a - b", "a - b -> a + b", "a * b -> a / b", "a / b -> a * b", "a % b -> a * b"}, edits)
		})

		t.Run("ARITHMETIC_BASE skips a + in a zerolog chain that ends in Msg, Msgf or Send, also over more lines", func(t *testing.T) {
			source := "package a\n\nfunc f(a int) {\n\tlog.Info().Msgf(\"%d\", a+1)\n\tr.log(p).\n\t\tInt(\"n\", a+1).\n\t\tMsg(\"x\")\n" +
				"\tlog.Info().Int(\"n\", a+1).Send()\n}\n"

			edits := editsOf(t, "ARITHMETIC_BASE", source)

			require.Empty(t, edits)
		})

		t.Run("each operator skips its edits inside a zerolog chain", func(t *testing.T) {
			source := "package a\n\nfunc f(a, b int) bool {\n\tlog.Info().Bool(\"late\", a < b).Msg(\"x\")\n\treturn a < b\n}\n"

			edits := editsOf(t, "CONDITIONALS_BOUNDARY", source)

			require.Equal(t, []string{"a < b -> a <= b"}, edits)
		})

		t.Run("each operator skips an assignment that adds zerolog fields to the event that it assigns, and keeps another chain", func(t *testing.T) {
			source := "package a\n\nfunc f(log L, q Q, other E, n int) {\n\tlogEvent := log.Info()\n" +
				"\tlogEvent = logEvent.\n\t\tStr(\"id\", \"x\").\n\t\tInt(\"n\", n+1)\n" +
				"\tq = q.Where(n + 2).Limit(10)\n\tother = logEvent.Int(\"n\", n + 3)\n\tlogEvent.Msg(\"x\")\n}\n"

			edits := editsOf(t, "ARITHMETIC_BASE", source)

			require.Equal(t, []string{"n + 2 -> n - 2", "n + 3 -> n - 3"}, edits)
		})

		t.Run("each operator skips an if whose branches only add zerolog fields or write a log line, when its condition calls no function", func(t *testing.T) {
			source := "package a\n\nfunc f(log L, m map[string]int, escalated bool, n int) {\n\tlogEvent := log.Info()\n" +
				"\tif escalated {\n\t\tlogEvent = logEvent.Str(\"outcome\", \"escalated\")\n\t} else {\n\t\t// classified\n\t\tlogEvent = logEvent.Str(\"outcome\", \"classified\")\n\t}\n" +
				"\tlogEvent.Msg(\"x\")\n" +
				"\tif n > 1 {\n\t\tlog.Info().Msg(\"many\")\n\t}\n" +
				"\tif n > 2 {\n\t\tlog.Info().Msg(\"more\")\n\t\tg()\n\t}\n" +
				"\tif ready(n) {\n\t\tlog.Info().Msg(\"ready\")\n\t}\n" +
				"\tif v, ok := m[\"a\"]; ok {\n\t\tlog.Info().Int(\"v\", v).Msg(\"found\")\n\t}\n}\n"

			require.Equal(t, []string{"n > 2 -> true", "ready(n) -> true", "ok -> true"}, editsOf(t, "CONDITION_TRUE", source))
			require.Equal(t, []string{"n > 2 -> n <= 2"}, editsOf(t, "CONDITIONALS_NEGATION", source))
		})

		t.Run("a skip rule in the repository skips the edits inside its matches", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/skip/go/slog.yml"), "id: slog\nlanguage: go\nrule:\n  kind: call_expression\n  has:\n    field: function\n    regex: ^slog\\.Info$\n")
			writeFile(t, filepath.Join(repository, "a.go"), "package a\n\nfunc f(a int) int {\n\tslog.Info(\"total\", \"n\", a+1)\n\treturn a + 1\n}\n")
			pack, err := loadPack(t, repository).Select([]string{"ARITHMETIC_BASE"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(repository), repository, []string{"a.go"})

			require.NoError(t, err)
			require.Equal(t, []string{"a + 1 -> a - 1"}, changesOf(edits))
		})

		t.Run("a skip rule in the repository with the id of a standard skip rule replaces it", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/skip/go/zerolog.yml"), "id: zerolog\nlanguage: go\nrule:\n  pattern: log.Print($$$A)\n")
			writeFile(t, filepath.Join(repository, "a.go"), "package a\n\nfunc f(a int) {\n\tlog.Info().Int(\"n\", a+1).Msg(\"x\")\n}\n")
			pack, err := loadPack(t, repository).Select([]string{"ARITHMETIC_BASE"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(repository), repository, []string{"a.go"})

			require.NoError(t, err)
			require.Equal(t, []string{"a+1 -> a - 1"}, changesOf(edits))
		})

		t.Run("a rule that binds $$$EDIT replaces only the text of the nodes of $$$EDIT", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/BODY_EMPTY.yml"), "id: BODY_EMPTY\nlanguage: go\nrule:\n  pattern: 'if $C { $$$EDIT }'\nfix: return\n")
			writeFile(t, filepath.Join(repository, "a.go"), "package a\n\nfunc f(a bool) {\n\tif a { g(); /* h is last */ h() }\n}\n")
			pack, err := loadPack(t, repository).Select([]string{"BODY_EMPTY"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(repository), repository, []string{"a.go"})

			require.NoError(t, err)
			require.Equal(t, []operator.Edit{
				{File: "a.go", Operator: "BODY_EMPTY", Rule: "BODY_EMPTY", Start: 36, End: 60, Original: "g(); /* h is last */ h()", Replacement: "return"},
			}, edits)
		})

		t.Run("an edit leaves out the white space at the start and the end of its match", func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "a.go"), "package a\n\nvar x = 1 + 2\n")
			pack, err := loadPack(t, root).Select([]string{"ARITHMETIC_BASE"})
			require.NoError(t, err)
			matcher := fixedMatches{{Rule: "ARITHMETIC_BASE/plus", File: "a.go", Start: 18, End: 25, Replacement: "1 - 2"}}

			edits, err := pack.Edits(context.Background(), matcher, root, []string{"a.go"})

			require.NoError(t, err)
			require.Equal(t, []operator.Edit{
				{File: "a.go", Operator: "ARITHMETIC_BASE", Rule: "ARITHMETIC_BASE/plus", Start: 19, End: 24, Original: "1 + 2", Replacement: "1 - 2"},
			}, edits)
		})

		t.Run("INCREMENT_DECREMENT swaps ++ and --", func(t *testing.T) {
			edits := editsOf(t, "INCREMENT_DECREMENT", "package a\n\nfunc f(a, b int) {\n\ta++\n\tb--\n}\n")

			require.Equal(t, []string{"a++ -> a--", "b-- -> b++"}, edits)
		})

		t.Run("INCREMENT_DECREMENT swaps += and -=", func(t *testing.T) {
			edits := editsOf(t, "INCREMENT_DECREMENT", "package a\n\nfunc f(a, b int) {\n\ta += b\n\ta -= 1\n\tfor i := 0; i < b; i += 2 {\n\t}\n}\n")

			require.Equal(t, []string{"a += b -> a -= b", "a -= 1 -> a += 1", "i += 2 -> i -= 2"}, edits)
		})

		t.Run("INVERT_LOGICAL swaps && and ||", func(t *testing.T) {
			edits := editsOf(t, "INVERT_LOGICAL", "package a\n\nfunc f(a, b bool) []bool {\n\treturn []bool{a && b, a || b}\n}\n")

			require.Equal(t, []string{"a && b -> a || b", "a || b -> a && b"}, edits)
		})

		t.Run("INVERT_CALL changes a call of the standard library to its opposite, and skips a declaration and a method of the same name", func(t *testing.T) {
			source := "package a\n\nimport (\n\t\"slices\"\n\t\"strings\"\n)\n\nfunc min(a, b int) int { return a }\n\n" +
				"func f(s string, xs []int, r *strings.Replacer) []any {\n\treturn []any{strings.HasPrefix(s, \"a\"), slices.Max(xs), max(1, 2), r.Replace(s), strings.Repeat(s, 2)}\n}\n"

			edits := editsOf(t, "INVERT_CALL", source)

			require.Equal(t, []string{"strings.HasPrefix -> strings.HasSuffix", "slices.Max -> slices.Min", "max -> min"}, edits)
		})

		t.Run("INVERT_NEGATIVES removes the minus of a negative value, and skips a subtraction", func(t *testing.T) {
			edits := editsOf(t, "INVERT_NEGATIVES", "package a\n\nfunc f(a, b int) int { return -a + (a - b) * -1 }\n")

			require.Equal(t, []string{"-a -> a", "-1 -> 1"}, edits)
		})

		t.Run("REMOVE_LOGICAL_NOT removes a !", func(t *testing.T) {
			edits := editsOf(t, "REMOVE_LOGICAL_NOT", "package a\n\nfunc f(ok bool) bool {\n\treturn !ok\n}\n")

			require.Equal(t, []string{"!ok -> ok"}, edits)
		})

		t.Run("EXPRESSION_REMOVE makes each side of && true and each side of || false", func(t *testing.T) {
			edits := editsOf(t, "EXPRESSION_REMOVE", "package a\n\nfunc f(a, b bool) []bool {\n\treturn []bool{a && b, a || b}\n}\n")

			require.ElementsMatch(t, []string{"a && b -> true && b", "a && b -> a && true", "a || b -> false || b", "a || b -> a || false"}, edits)
		})

		t.Run("BRANCH_IF, BRANCH_ELSE and BRANCH_CASE skip a body that has only log lines", func(t *testing.T) {
			source := "package a\n\nfunc f(a bool, n int) {\n\tif a {\n\t\tr.log(p).\n\t\t\tInt(\"n\", n).\n\t\t\tMsg(\"x\")\n\t} else {\n\t\tlog.Info().Send()\n\t\tg()\n\t}\n" +
				"\tswitch n {\n\tcase 1:\n\t\t// only a log line\n\t\tlog.Info().Msgf(\"%d\", n)\n\t}\n}\n"

			require.Empty(t, editsOf(t, "BRANCH_IF", source))
			require.Equal(t, []string{"{\n\t\tlog.Info().Send()\n\t\tg()\n\t} -> {}"}, editsOf(t, "BRANCH_ELSE", source))
			require.Empty(t, editsOf(t, "BRANCH_CASE", source))
		})

		t.Run("BRANCH_IF empties the body of an if, and skips a body that is empty", func(t *testing.T) {
			edits := editsOf(t, "BRANCH_IF", "package a\n\nfunc f(a bool) {\n\tif a {\n\t\tg()\n\t}\n\tif a {\n\t}\n}\n")

			require.Equal(t, []string{"{\n\t\tg()\n\t} -> {}"}, edits)
		})

		t.Run("BRANCH_ELSE empties the body of an else, and skips an else if", func(t *testing.T) {
			edits := editsOf(t, "BRANCH_ELSE", "package a\n\nfunc f(a, b bool) {\n\tif a {\n\t\tg()\n\t} else if b {\n\t\th()\n\t} else {\n\t\tk()\n\t}\n}\n")

			require.Equal(t, []string{"{\n\t\tk()\n\t} -> {}"}, edits)
		})

		t.Run("CONDITION_TRUE makes the condition of an if with no else true, also of the last else if and after an init statement", func(t *testing.T) {
			source := "package a\n\nfunc f(xs []string, m map[string]int, k string, a bool) []string {\n" +
				"\tif !slices.Contains(xs, k) {\n\t\txs = append(xs, k)\n\t}\n" +
				"\tif n, ok := m[k]; ok {\n\t\tg(n)\n\t}\n" +
				"\tif a {\n\t\tg(1)\n\t} else if len(xs) > 2 {\n\t\tg(2)\n\t}\n" +
				"\treturn xs\n}\n"

			require.Equal(t, []string{"!slices.Contains(xs, k) -> true", "ok -> true", "len(xs) > 2 -> true"}, editsOf(t, "CONDITION_TRUE", source))
		})

		t.Run("CONDITION_TRUE skips an if with an else, and an if with an empty body", func(t *testing.T) {
			source := "package a\n\nfunc f(a, b bool) {\n\tif a {\n\t\tg()\n\t} else {\n\t\th()\n\t}\n\tif a {\n\t\tg()\n\t} else if b {\n\t\th()\n\t} else {\n\t\tk()\n\t}\n\tif b {\n\t}\n}\n"

			require.Empty(t, editsOf(t, "CONDITION_TRUE", source))
		})

		t.Run("BRANCH_CASE removes the statements of each case", func(t *testing.T) {
			source := "package a\n\nfunc f(a int, v any, c chan int) {\n\tswitch a {\n\tcase 1, 2:\n\t\tg()\n\tdefault:\n\t\th()\n\t}\n" +
				"\tswitch v.(type) {\n\tcase int, string:\n\t\tk()\n\t}\n\tselect {\n\tcase <-c:\n\t\tm()\n\t}\n}\n"

			edits := findEdits(t, "BRANCH_CASE", source)

			require.Len(t, edits, 4)
			require.Equal(t, formatted(t, "package a\n\nfunc f(a int, v any, c chan int) {\n\tswitch a {\n\tcase 1, 2:\n\tdefault:\n\t\th()\n\t}\n"+
				"\tswitch v.(type) {\n\tcase int, string:\n\t\tk()\n\t}\n\tselect {\n\tcase <-c:\n\t\tm()\n\t}\n}\n"), mutated(t, source, edits[0]))
			require.Equal(t, formatted(t, "package a\n\nfunc f(a int, v any, c chan int) {\n\tswitch a {\n\tcase 1, 2:\n\t\tg()\n\tdefault:\n\t}\n"+
				"\tswitch v.(type) {\n\tcase int, string:\n\t\tk()\n\t}\n\tselect {\n\tcase <-c:\n\t\tm()\n\t}\n}\n"), mutated(t, source, edits[1]))
			require.Equal(t, formatted(t, "package a\n\nfunc f(a int, v any, c chan int) {\n\tswitch a {\n\tcase 1, 2:\n\t\tg()\n\tdefault:\n\t\th()\n\t}\n"+
				"\tswitch v.(type) {\n\tcase int, string:\n\t}\n\tselect {\n\tcase <-c:\n\t\tm()\n\t}\n}\n"), mutated(t, source, edits[2]))
			require.Equal(t, formatted(t, "package a\n\nfunc f(a int, v any, c chan int) {\n\tswitch a {\n\tcase 1, 2:\n\t\tg()\n\tdefault:\n\t\th()\n\t}\n"+
				"\tswitch v.(type) {\n\tcase int, string:\n\t\tk()\n\t}\n\tselect {\n\tcase <-c:\n\t}\n}\n"), mutated(t, source, edits[3]))
		})

		t.Run("STATEMENT_REMOVE assigns the value to _ in place of the variable", func(t *testing.T) {
			edits := editsOf(t, "STATEMENT_REMOVE", "package a\n\nfunc f(p *P) {\n\tx := g()\n\tx = g()\n\tp.n = x\n}\n")

			require.Equal(t, []string{"x = g() -> _ = g()", "p.n = x -> _ = x"}, edits)
		})

		t.Run("STATEMENT_REMOVE removes a call that stands alone, except a log line and panic", func(t *testing.T) {
			source := "package a\n\nfunc f(done chan struct{}, p *P) {\n\tclose(done)\n\twg.Done()\n\tp.apply(event)\n" +
				"\tlog.Info().Str(\"a\", b).Msg(\"x\")\n\tlog.Info().Msgf(\"x %d\", 1)\n\tlog.Info().Send()\n\tpanic(\"x\")\n" +
				"\tr.log(p).\n\t\tStr(\"a\", b).\n\t\tMsg(\"x\")\n\tdefer mu.Unlock()\n\tgo run()\n}\n"

			edits := editsOf(t, "STATEMENT_REMOVE", source)

			require.Equal(t, []string{"close(done) -> ", "wg.Done() -> ", "p.apply(event) -> "}, edits)
		})

		t.Run("RETURN_EMPTY gives each return value the four zero values, for the type filter to choose", func(t *testing.T) {
			edits := editsOf(t, "RETURN_EMPTY", "package a\n\nfunc f() (int, error) {\n\treturn n + 1, err\n}\n")

			require.ElementsMatch(t, []string{
				"n + 1 -> nil", "n + 1 -> 0", `n + 1 -> ""`, "n + 1 -> false",
				"err -> nil", "err -> 0", `err -> ""`, "err -> false",
			}, edits)
		})

		t.Run("RETURN_EMPTY empties a struct literal, for the type filter to check the slot", func(t *testing.T) {
			edits := editsOf(t, "RETURN_EMPTY", "package a\n\nfunc f() (*T, T, error) {\n\treturn &T{n: 1}, pkg.T{n: 1}, nil\n}\n")

			require.Contains(t, edits, "pkg.T{n: 1} -> pkg.T{}")
			require.NotContains(t, edits, "T{n: 1} -> T{}")
		})

		t.Run("ERROR_REMOVE makes each return value nil, for the type filter to find the error", func(t *testing.T) {
			edits := editsOf(t, "ERROR_REMOVE", "package a\n\nfunc f() (*T, error) {\n\treturn t, fmt.Errorf(\"load: %w\", err)\n}\n")

			require.Equal(t, []string{"t -> nil", "fmt.Errorf(\"load: %w\", err) -> nil"}, edits)
		})

		t.Run("RETURN_TRUE makes each return value true, for the type filter to find the bool slot", func(t *testing.T) {
			edits := editsOf(t, "RETURN_TRUE", "package a\n\nfunc f(a, b int) (bool, error) {\n\treturn a < b, nil\n}\n")

			require.Equal(t, []string{"a < b -> true", "nil -> true"}, edits)
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT move an integer by one", func(t *testing.T) {
			source := "package a\n\nvar limit = 3\n"

			require.Equal(t, []string{"3 -> (3+1)"}, editsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"3 -> (3-1)"}, editsOf(t, "INTEGER_DECREMENT", source))
		})

		t.Run("BREAK_AT_START stops a range loop before its first item", func(t *testing.T) {
			source := "package a\n\nfunc f(xs []int) {\n\tfor _, x := range xs {\n\t\tg(x)\n\t}\n\tfor i := 0; i < 3; i++ {\n\t\tg(i)\n\t}\n}\n"

			edits := findEdits(t, "BREAK_AT_START", source)

			require.Len(t, edits, 1)
			require.Equal(t, formatted(t, "package a\n\nfunc f(xs []int) {\n\tfor _, x := range xs {\n\t\tbreak\n\t\tg(x)\n\t}\n\tfor i := 0; i < 3; i++ {\n\t\tg(i)\n\t}\n}\n"),
				mutated(t, source, edits[0]))
		})

		t.Run("BREAK_AT_END stops a loop after its first item", func(t *testing.T) {
			source := "package a\n\nfunc f(xs []int) {\n\tfor _, x := range xs {\n\t\tg(x)\n\t}\n}\n"

			edits := findEdits(t, "BREAK_AT_END", source)

			require.Len(t, edits, 1)
			require.Equal(t, formatted(t, "package a\n\nfunc f(xs []int) {\n\tfor _, x := range xs {\n\t\tg(x)\n\t\tbreak\n\t}\n}\n"), mutated(t, source, edits[0]))
		})

		t.Run("BREAK_AT_END skips a loop that ends with return, break or continue", func(t *testing.T) {
			source := "package a\n\nfunc f(xs []int) int {\n\tfor _, x := range xs {\n\t\treturn x\n\t}\n\tfor x := range xs {\n\t\tbreak\n\t}\n" +
				"\tfor i := 0; i < 3; i++ {\n\t\tcontinue\n\t}\n\treturn 0\n}\n"

			require.Empty(t, editsOf(t, "BREAK_AT_END", source))
		})

		t.Run("NAMED_VALUE_SWAP swaps the values of each two adjacent keyed elements", func(t *testing.T) {
			source := "package a\n\nvar p = P{\n\tX: 1, // the first\n\tY: Q{A: \"a\", B: \"b\"},\n\tZ: 3,\n}\n"

			edits := editsOf(t, "NAMED_VALUE_SWAP", source)

			require.Equal(t, []string{
				"1, // the first\n\tY: Q{A: \"a\", B: \"b\"} -> Q{A: \"a\", B: \"b\"}, // the first\n\tY: 1",
				"Q{A: \"a\", B: \"b\"},\n\tZ: 3 -> 3,\n\tZ: Q{A: \"a\", B: \"b\"}",
				"\"a\", B: \"b\" -> \"b\", B: \"a\"",
			}, edits)
		})

		t.Run("CONDITIONALS_BOUNDARY moves the boundary of After and Before, also under a !", func(t *testing.T) {
			edits := editsOf(t, "CONDITIONALS_BOUNDARY", "package a\n\nfunc f(a, b time.Time) []bool {\n\treturn []bool{a.After(b), a.Before(b), !a.After(b), !s.next().Before(b)}\n}\n")

			require.Equal(t, []string{
				"a.After(b) -> !a.Before(b)", "a.Before(b) -> !a.After(b)", "!a.After(b) -> a.Before(b)", "!s.next().Before(b) -> s.next().After(b)",
			}, edits)
		})

		t.Run("NAMED_VALUE_REMOVE removes each keyed element with its comma", func(t *testing.T) {
			source := "package a\n\nvar p = P{A: 1, B: two,\n\tC: Q{D: 3},\n}\n"

			edits := slices.DeleteFunc(findEdits(t, "NAMED_VALUE_REMOVE", source), func(edit operator.Edit) bool { return edit.Rule != "NAMED_VALUE_REMOVE" })

			require.Len(t, edits, 4)
			require.Equal(t, formatted(t, "package a\n\nvar p = P{B: two,\n\tC: Q{D: 3},\n}\n"), mutated(t, source, edits[0]))
			require.Equal(t, formatted(t, "package a\n\nvar p = P{A: 1,\n\tC: Q{D: 3},\n}\n"), mutated(t, source, edits[1]))
			require.Equal(t, formatted(t, "package a\n\nvar p = P{A: 1, B: two}\n"), mutated(t, source, edits[2]))
			require.Equal(t, formatted(t, "package a\n\nvar p = P{A: 1, B: two,\n\tC: Q{},\n}\n"), mutated(t, source, edits[3]))
		})

		t.Run("NAMED_VALUE_REMOVE empties each literal with a keyed element, for the type filter to keep a map whose key has a basic type", func(t *testing.T) {
			source := "package a\n\nvar p = P{A: 1,\n\tC: Q{D: 3},\n}\n\nvar days = []int{1, 2}\n\nvar none = map[string]int{}\n"
			var sources []string
			for _, edit := range findEdits(t, "NAMED_VALUE_REMOVE", source) {
				if edit.Rule == "NAMED_VALUE_REMOVE/empty-map" {
					sources = append(sources, mutated(t, source, edit))
				}
			}

			require.Equal(t, []string{
				formatted(t, "package a\n\nvar p = P{}\n\nvar days = []int{1, 2}\n\nvar none = map[string]int{}\n"),
				formatted(t, "package a\n\nvar p = P{A: 1,\n\tC: Q{},\n}\n\nvar days = []int{1, 2}\n\nvar none = map[string]int{}\n"),
			}, sources)
		})

		t.Run("ARGUMENT_EMPTY gives each argument the zero values, for the type filter to choose, and skips a log chain", func(t *testing.T) {
			source := "package a\n\nfunc f() {\n\tresolve(id.String(), Point{X: 1})\n\tlog.Info().Str(\"id\", id.String()).Msg(\"x\")\n}\n"

			edits := editsOf(t, "ARGUMENT_EMPTY", source)

			require.ElementsMatch(t, []string{
				"id.String() -> nil", "id.String() -> 0", `id.String() -> ""`, "id.String() -> false",
				"Point{X: 1} -> nil", "Point{X: 1} -> 0", `Point{X: 1} -> ""`, "Point{X: 1} -> false", "Point{X: 1} -> Point{}",
			}, edits)
		})

		t.Run("NAMED_VALUE_SWAP also swaps two values with a block comment between them", func(t *testing.T) {
			edits := editsOf(t, "NAMED_VALUE_SWAP", "package a\n\nvar p = P{X: 1, /* c */ Y: 2}\n")

			require.Equal(t, []string{"1, /* c */ Y: 2 -> 2, /* c */ Y: 1"}, edits)
		})

		t.Run("ERROR_CAUSE_REMOVE skips an Errorf with no %w", func(t *testing.T) {
			edits := editsOf(t, "ERROR_CAUSE_REMOVE", "package a\n\nfunc f() error {\n\treturn fmt.Errorf(\"load %d: %v\", n, err)\n}\n")

			require.Empty(t, edits)
		})

		t.Run("each edit takes its text from its own file", func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "a.go"), "package a\n\nvar x = 1 + 2\n")
			writeFile(t, filepath.Join(root, "b/b.go"), "package b\n\nfunc f(n int) int {\n\treturn n + 10\n}\n")
			pack, err := loadPack(t, root).Select([]string{"ARITHMETIC_BASE"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(root), root, []string{"a.go", "b/b.go"})

			require.NoError(t, err)
			require.Equal(t, []operator.Edit{
				{File: "a.go", Operator: "ARITHMETIC_BASE", Rule: "ARITHMETIC_BASE/plus", Start: 19, End: 24, Original: "1 + 2", Replacement: "1 - 2"},
				{File: "b/b.go", Operator: "ARITHMETIC_BASE", Rule: "ARITHMETIC_BASE/plus", Start: 39, End: 45, Original: "n + 10", Replacement: "n - 10"},
			}, edits)
		})

		t.Run("a rule that ast-grep cannot read returns the reason from ast-grep", func(t *testing.T) {
			repository := t.TempDir()
			writeFile(t, filepath.Join(repository, ".mutants/operators/go/bad.yml"), "id: BAD\nlanguage: go\nrule:\n  kind: not_a_kind\nfix: x\n")
			writeFile(t, filepath.Join(repository, "a.go"), "package a\n")
			pack, err := loadPack(t, repository).Select([]string{"BAD"})
			require.NoError(t, err)

			_, err = pack.Edits(context.Background(), astgrep.New(repository), repository, []string{"a.go"})

			require.ErrorContains(t, err, "not_a_kind")
		})

		t.Run("a match that ends past the end of its file returns an error that names it", func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "a.go"), "package a\n")
			pack, err := loadPack(t, root).Select([]string{"CONDITIONALS_BOUNDARY"})
			require.NoError(t, err)
			matcher := fixedMatches{{Rule: "CONDITIONALS_BOUNDARY/lt", File: "a.go", Start: 5, End: 50}}

			_, err = pack.Edits(context.Background(), matcher, root, []string{"a.go"})

			require.ErrorContains(t, err, "the match of CONDITIONALS_BOUNDARY/lt in a.go at bytes 5 to 50 is not in the file")
		})

		t.Run("ERROR_CAUSE_REMOVE turns %w into %v", func(t *testing.T) {
			edits := editsOf(t, "ERROR_CAUSE_REMOVE", "package a\n\nfunc f() error {\n\treturn fmt.Errorf(\"load: %w\", err)\n}\n")

			require.Equal(t, []string{"fmt.Errorf(\"load: %w\", err) -> fmt.Errorf(\"load: %v\", err)"}, edits)
		})
	})

	t.Run("python edits", func(t *testing.T) {
		t.Run("CONDITIONALS_BOUNDARY moves a comparison of two operands to its boundary, and skips a chain", func(t *testing.T) {
			edits := pythonEditsOf(t, "CONDITIONALS_BOUNDARY", "def f(a, b):\n    return a < b or a <= b or a > b or a >= b or 0 < a < 9\n")

			require.Equal(t, []string{"a < b -> a <= b", "a <= b -> a < b", "a > b -> a >= b", "a >= b -> a > b"}, edits)
		})

		t.Run("CONDITIONALS_NEGATION negates each comparison, also is and in", func(t *testing.T) {
			edits := pythonEditsOf(t, "CONDITIONALS_NEGATION", "def f(a, b):\n    return [a == b, a != b, a < b, a >= b, a > b, a <= b, a is b, a is not b, a in b, a not in b]\n")

			require.Equal(t, []string{
				"a == b -> a != b", "a != b -> a == b", "a < b -> a >= b", "a >= b -> a < b", "a > b -> a <= b", "a <= b -> a > b",
				"a is b -> a is not b", "a is not b -> a is b", "a in b -> a not in b", "a not in b -> a in b",
			}, edits)
		})

		t.Run("ARITHMETIC_BASE changes each arithmetic operator, and skips the % of a format string and a + or * with a string", func(t *testing.T) {
			edits := pythonEditsOf(t, "ARITHMETIC_BASE", "def f(a, b):\n    return [a + b, a - b, a * b, a / b, a // b, a % b, \"%s\" % a, \"a\" + b, \"-\" * b]\n")

			require.Equal(t, []string{"a + b -> a - b", "a - b -> a + b", "a * b -> a / b", "a / b -> a * b", "a // b -> a * b", "a % b -> a * b"}, edits)
		})

		t.Run("INCREMENT_DECREMENT swaps += and -=", func(t *testing.T) {
			edits := pythonEditsOf(t, "INCREMENT_DECREMENT", "def f(a, b):\n    a += b\n    a -= 1\n")

			require.Equal(t, []string{"a += b -> a -= b", "a -= 1 -> a += 1"}, edits)
		})

		t.Run("INVERT_LOGICAL swaps and and or", func(t *testing.T) {
			edits := pythonEditsOf(t, "INVERT_LOGICAL", "def f(a, b):\n    return [a and b, a or b]\n")

			require.Equal(t, []string{"a and b -> a or b", "a or b -> a and b"}, edits)
		})

		t.Run("EXPRESSION_REMOVE makes each side of and True and each side of or False", func(t *testing.T) {
			edits := pythonEditsOf(t, "EXPRESSION_REMOVE", "def f(a, b):\n    return [a and b, a or b]\n")

			require.ElementsMatch(t, []string{"a and b -> True and b", "a and b -> a and True", "a or b -> False or b", "a or b -> a or False"}, edits)
		})

		t.Run("INVERT_CALL changes a builtin or a method of a string to its opposite, and skips a definition of the same name", func(t *testing.T) {
			source := "def max(a, b):\n    return a\n\n\ndef f(s, xs):\n    return [min(xs), all(xs), s.startswith(\"a\"), s.lstrip(), s.split()]\n"

			edits := pythonEditsOf(t, "INVERT_CALL", source)

			require.Equal(t, []string{"min -> max", "all -> any", "startswith -> endswith", "lstrip -> rstrip"}, edits)
		})

		t.Run("INVERT_NEGATIVES removes the minus of a negative value, also of an index, and skips a subtraction", func(t *testing.T) {
			edits := pythonEditsOf(t, "INVERT_NEGATIVES", "def f(a, b, xs):\n    return -a + (a - b) * xs[-1]\n")

			require.Equal(t, []string{"-a -> a", "-1 -> 1"}, edits)
		})

		t.Run("REMOVE_LOGICAL_NOT removes a not, and skips not in", func(t *testing.T) {
			edits := pythonEditsOf(t, "REMOVE_LOGICAL_NOT", "def f(a, b):\n    return [not a, a not in b]\n")

			require.Equal(t, []string{"not a -> a"}, edits)
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT move an integer by one", func(t *testing.T) {
			source := "def f(xs):\n    return xs[0] + 1_000\n"

			require.Equal(t, []string{"0 -> (0+1)", "1_000 -> (1_000+1)"}, pythonEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"0 -> (0-1)", "1_000 -> (1_000-1)"}, pythonEditsOf(t, "INTEGER_DECREMENT", source))
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT skip a number in a case pattern, where (0+1) does not compile, and keep a number in a guard", func(t *testing.T) {
			source := "def f(a):\n    match a:\n        case 0 | [1, -2] | {\"k\": 3} | Point(x=4):\n            pass\n        case n if n == 5:\n            pass\n"

			require.Equal(t, []string{"5 -> (5+1)"}, pythonEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"5 -> (5-1)"}, pythonEditsOf(t, "INTEGER_DECREMENT", source))
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT skip the move of a limit that makes the same change as CONDITIONALS_BOUNDARY", func(t *testing.T) {
			source := "def f(n):\n    return [n >= 10, n < 20, n > 30, n <= 40, 50 > n, 60 <= n, n == 70, 0 < n < 80]\n"

			require.Equal(t, []string{"30 -> (30+1)", "40 -> (40+1)", "70 -> (70+1)", "0 -> (0+1)", "80 -> (80+1)"}, pythonEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"10 -> (10-1)", "20 -> (20-1)", "50 -> (50-1)", "60 -> (60-1)", "70 -> (70-1)", "0 -> (0-1)", "80 -> (80-1)"}, pythonEditsOf(t, "INTEGER_DECREMENT", source))
		})

		t.Run("BRANCH_IF puts pass in place of the body of an if and of an elif", func(t *testing.T) {
			edits := pythonEditsOf(t, "BRANCH_IF", "def f(a):\n    if a > 1:\n        g(a)\n        h(a)\n    elif a: return a\n")

			require.Equal(t, []string{"g(a)\n        h(a) -> pass", "return a -> pass"}, edits)
		})

		t.Run("BRANCH_ELSE puts pass in place of the body of the else of an if, and skips the else of a loop", func(t *testing.T) {
			edits := pythonEditsOf(t, "BRANCH_ELSE", "def f(a):\n    if a:\n        g(a)\n    else:\n        h(a)\n    for x in a:\n        g(x)\n    else:\n        h(a)\n")

			require.Equal(t, []string{"h(a) -> pass"}, edits)
		})

		t.Run("CONDITION_TRUE makes the condition of an if with no elif or else True, and of the last elif when no else follows", func(t *testing.T) {
			source := "def f(xs, k, a):\n    if k not in xs:\n        xs.append(k)\n    if a:\n        g(1)\n    elif len(xs) > 1:\n        g(2)\n    elif xs:\n        g(3)\n    return xs\n"

			require.Equal(t, []string{"k not in xs -> True", "xs -> True"}, pythonEditsOf(t, "CONDITION_TRUE", source))
		})

		t.Run("CONDITION_TRUE skips an if or an elif that an else follows", func(t *testing.T) {
			source := "def f(a, b):\n    if a:\n        g(1)\n    else:\n        g(2)\n    if a:\n        g(1)\n    elif b:\n        g(2)\n    else:\n        g(3)\n"

			require.Empty(t, pythonEditsOf(t, "CONDITION_TRUE", source))
		})

		t.Run("BRANCH_CASE puts pass in place of the body of each case", func(t *testing.T) {
			edits := pythonEditsOf(t, "BRANCH_CASE", "def f(a):\n    match a:\n        case 1:\n            g(a)\n        case _:\n            h(a)\n")

			require.Equal(t, []string{"g(a) -> pass", "h(a) -> pass"}, edits)
		})

		t.Run("STATEMENT_REMOVE assigns the value to _ in a function, and puts pass in place of a call that stands alone", func(t *testing.T) {
			edits := pythonEditsOf(t, "STATEMENT_REMOVE", "LIMIT = 10\n\n\nasync def f(self, client):\n    self.total = 0\n    g(self)\n    await client.close()\n")

			require.Equal(t, []string{"self.total = 0 -> _ = 0", "g(self) -> pass", "await client.close() -> pass"}, edits)
		})

		t.Run("RETURN_EMPTY gives each return value the empty values, for the filter of the adapter to choose", func(t *testing.T) {
			edits := pythonEditsOf(t, "RETURN_EMPTY", "def f(a):\n    return a.total\n")

			require.ElementsMatch(t, []string{
				"a.total -> None", "a.total -> 0", `a.total -> ""`, "a.total -> False", "a.total -> []", "a.total -> {}",
			}, edits)
		})

		t.Run("RETURN_TRUE makes each return value True", func(t *testing.T) {
			edits := findEditsIn(t, "a.py", "RETURN_TRUE", "def f(a, b):\n    if a:\n        return a < b\n    return g(b)\n")

			require.Equal(t, []operator.Edit{
				{File: "a.py", Operator: "RETURN_TRUE", Rule: "RETURN_TRUE/condition", Start: 38, End: 43, Original: "a < b", Replacement: "True"},
				{File: "a.py", Operator: "RETURN_TRUE", Rule: "RETURN_TRUE/annotated", Start: 55, End: 59, Original: "g(b)", Replacement: "True"},
			}, edits)
		})

		t.Run("ERROR_REMOVE puts return in place of a raise in a function, and skips a raise outside a function", func(t *testing.T) {
			edits := pythonEditsOf(t, "ERROR_REMOVE", "def f(a):\n    if not a:\n        raise ValueError(a)\n\n\nraise SystemExit(1)\n")

			require.Equal(t, []string{"raise ValueError(a) -> return"}, edits)
		})

		t.Run("ERROR_CAUSE_REMOVE removes the cause of a raise, and skips from None", func(t *testing.T) {
			edits := pythonEditsOf(t, "ERROR_CAUSE_REMOVE", "def f(a):\n    try:\n        g(a)\n    except KeyError as err:\n        raise ValueError(a) from err\n    except TypeError:\n        raise ValueError(a) from None\n")

			require.Equal(t, []string{"raise ValueError(a) from err -> raise ValueError(a)"}, edits)
		})

		t.Run("BREAK_AT_START stops a for loop before its first item", func(t *testing.T) {
			source := "def f(xs):\n    for x in xs:\n        g(x)\n        h(x)\n"

			edits := findEditsIn(t, "a.py", "BREAK_AT_START", source)

			require.Len(t, edits, 1)
			require.Equal(t, "def f(xs):\n    for x in xs:\n        break\n        g(x)\n        h(x)\n", source[:edits[0].Start]+edits[0].Replacement+source[edits[0].End:])
		})

		t.Run("BREAK_AT_END stops a for or while loop after its first item", func(t *testing.T) {
			source := "def f(xs):\n    for x in xs:\n        g(x)\n"

			edits := findEditsIn(t, "a.py", "BREAK_AT_END", source)

			require.Len(t, edits, 1)
			require.Equal(t, "def f(xs):\n    for x in xs:\n        g(x)\n        break\n", source[:edits[0].Start]+edits[0].Replacement+source[edits[0].End:])
		})

		t.Run("BREAK_AT_END skips a loop that ends with return, break, continue or raise", func(t *testing.T) {
			source := "def f(xs):\n    for x in xs:\n        return x\n    while xs:\n        break\n    for x in xs:\n        continue\n    while xs:\n        raise ValueError(xs)\n"

			require.Empty(t, pythonEditsOf(t, "BREAK_AT_END", source))
		})

		t.Run("NAMED_VALUE_REMOVE removes each keyword argument with its comma", func(t *testing.T) {
			source := "def f(a):\n    return Totals(a, paid=a.paid, owed=a.owed)\n"

			edits := findEditsIn(t, "a.py", "NAMED_VALUE_REMOVE", source)

			require.Len(t, edits, 2)
			require.Equal(t, "def f(a):\n    return Totals(a,  owed=a.owed)\n", source[:edits[0].Start]+edits[0].Replacement+source[edits[0].End:])
			require.Equal(t, "def f(a):\n    return Totals(a, paid=a.paid, )\n", source[:edits[1].Start]+edits[1].Replacement+source[edits[1].End:])
		})

		t.Run("NAMED_VALUE_SWAP swaps the values of two keyword arguments next to each other, also with a # comment between them", func(t *testing.T) {
			edits := pythonEditsOf(t, "NAMED_VALUE_SWAP", "def f(a):\n    return Totals(\n        paid=a.paid,  # the paid part\n        owed=a.owed,\n    )\n")

			require.Equal(t, []string{"a.paid,  # the paid part\n        owed=a.owed -> a.owed,  # the paid part\n        owed=a.paid"}, edits)
		})

		t.Run("ARGUMENT_EMPTY gives each argument None, and skips *args and **kwargs", func(t *testing.T) {
			edits := pythonEditsOf(t, "ARGUMENT_EMPTY", "def f(a, args, kwargs):\n    g(a.id, *args, key=a.key, **kwargs)\n")

			require.Equal(t, []string{"a.id -> None", "a.key -> None"}, edits)
		})

		t.Run("each operator skips its edits in a log call, a type annotation and a TYPE_CHECKING block", func(t *testing.T) {
			source := "from typing import TYPE_CHECKING, Literal\n\nif TYPE_CHECKING:\n    LIMIT = 1\n\n\n" +
				"def f(n: Literal[1]) -> int:\n    logger.info(\"n %d\", n + 1)\n    self.log.debug(n + 1)\n    return n + 2\n"

			require.Equal(t, []string{"2 -> (2+1)"}, pythonEditsOf(t, "INTEGER_INCREMENT", source))
		})

		t.Run("each operator skips its edits in a comparison with sys.version_info, and keeps the ones in the branches", func(t *testing.T) {
			source := "import sys\nfrom sys import version_info\n\n\ndef f(n):\n    if sys.version_info >= (3, 14):\n        return n + 1\n" +
				"    if version_info[0] > 2 and sys.version_info.minor < 10:\n        return n + 2\n    if n >= 3:\n        return n + 3\n    return n\n"

			require.Equal(t, []string{"1 -> (1+1)", "2 -> (2+1)", "3 -> (3+1)"}, pythonEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"n >= 3 -> n > 3"}, pythonEditsOf(t, "CONDITIONALS_BOUNDARY", source))
		})

		t.Run("each operator skips the test files and the generated files", func(t *testing.T) {
			root := t.TempDir()
			for _, file := range []string{"test_cart.py", "cart_test.py", "conftest.py", "tests/helpers.py", "cart_pb2.py", "cart.py"} {
				writeFile(t, filepath.Join(root, file), "LIMIT = 1\n")
			}
			writeFile(t, filepath.Join(root, "cart_pb2.py"), "# -*- coding: utf-8 -*-\n# Generated by the protocol buffer compiler.  DO NOT EDIT!\nLIMIT = 1\n")
			loaded, err := operator.Load("python", root, "")
			require.NoError(t, err)
			pack, err := loaded.Select([]string{"INTEGER_INCREMENT"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(root), root, []string{"test_cart.py", "cart_test.py", "conftest.py", "tests/helpers.py", "cart_pb2.py", "cart.py"})

			require.NoError(t, err)
			require.Equal(t, []operator.Edit{
				{File: "cart.py", Operator: "INTEGER_INCREMENT", Rule: "INTEGER_INCREMENT", Start: 8, End: 9, Original: "1", Replacement: "(1+1)"},
			}, edits)
		})
	})
	t.Run("elixir edits", func(t *testing.T) {
		t.Run("CONDITIONALS_BOUNDARY moves each comparison to its boundary, also after? and before? of a calendar type", func(t *testing.T) {
			edits := elixirEditsOf(t, "CONDITIONALS_BOUNDARY", "def f(a, b), do: [a < b, a <= b, a > b, a >= b, DateTime.after?(a, b), Date.before?(a, b), Cart.after?(a, b)]\n")

			require.Equal(t, []string{
				"a < b -> a <= b", "a <= b -> a < b", "a > b -> a >= b", "a >= b -> a > b",
				"DateTime.after?(a, b) -> not DateTime.before?(a, b)", "Date.before?(a, b) -> not Date.after?(a, b)",
			}, edits)
		})

		t.Run("CONDITIONALS_NEGATION negates each comparison, also the strict ones and in", func(t *testing.T) {
			edits := elixirEditsOf(t, "CONDITIONALS_NEGATION", "def f(a, b), do: [a == b, a != b, a === b, a !== b, a < b, a >= b, a > b, a <= b, a in b, a not in b]\n")

			require.Equal(t, []string{
				"a == b -> a != b", "a != b -> a == b", "a === b -> a !== b", "a !== b -> a === b", "a < b -> a >= b",
				"a >= b -> a < b", "a > b -> a <= b", "a <= b -> a > b", "a in b -> a not in b", "a not in b -> a in b",
			}, edits)
		})

		t.Run("ARITHMETIC_BASE changes each arithmetic operator, also div and rem, and skips a function capture and the addition of a rebinding", func(t *testing.T) {
			source := "def f(a, b, total) do\n  total = total + b\n  Enum.map([a + b, a - b, a * b, a / b, div(a, b), rem(a, b)], &round/1)\nend\n"

			require.Equal(t, []string{
				"a + b -> a - b", "a - b -> a + b", "a * b -> a / b", "a / b -> a * b", "div(a, b) -> (a * b)", "rem(a, b) -> (a * b)",
			}, elixirEditsOf(t, "ARITHMETIC_BASE", source))
		})

		t.Run("INCREMENT_DECREMENT changes the addition of a rebinding to a subtraction, and back", func(t *testing.T) {
			edits := elixirEditsOf(t, "INCREMENT_DECREMENT", "def f(count, n) do\n  count = count + 1\n  n = n - count\n  total = n + 1\nend\n")

			require.Equal(t, []string{"count = count + 1 -> count = count - 1", "n = n - count -> n = n + count"}, edits)
		})

		t.Run("INVERT_LOGICAL swaps and and or, and && and ||", func(t *testing.T) {
			edits := elixirEditsOf(t, "INVERT_LOGICAL", "def f(a, b), do: [a and b, a or b, a && b, a || b]\n")

			require.Equal(t, []string{"a and b -> a or b", "a or b -> a and b", "a && b -> a || b", "a || b -> a && b"}, edits)
		})

		t.Run("EXPRESSION_REMOVE makes each side of and or && true, and each side of or or || false", func(t *testing.T) {
			edits := elixirEditsOf(t, "EXPRESSION_REMOVE", "def f(a, b), do: [a and b, a or b, a && b, a || b]\n")

			require.ElementsMatch(t, []string{
				"a and b -> true and b", "a and b -> a and true", "a or b -> false or b", "a or b -> a or false",
				"a && b -> true && b", "a && b -> a && true", "a || b -> false || b", "a || b -> a || false",
			}, edits)
		})

		t.Run("INVERT_CALL changes a call of Enum, Stream, List or String to its opposite, also in a pipe, and skips a capture", func(t *testing.T) {
			source := "def f(xs, s) do\n  [xs |> Enum.filter(&keep?/1), Enum.any?(xs), List.first(xs), String.starts_with?(s, \"a\"), Enum.map(xs, &f/1), &Enum.take/2]\nend\n"

			edits := elixirEditsOf(t, "INVERT_CALL", source)

			require.Equal(t, []string{"Enum.filter -> Enum.reject", "Enum.any? -> Enum.all?", "List.first -> List.last", "String.starts_with? -> String.ends_with?"}, edits)
		})

		t.Run("INVERT_NEGATIVES removes the minus of a negative value, and skips a subtraction and the size of a bitstring segment", func(t *testing.T) {
			edits := elixirEditsOf(t, "INVERT_NEGATIVES", "def f(a, b, now), do: [-a, a - b, DateTime.add(now, -b, :day), <<a::signed-64>>]\n")

			require.Equal(t, []string{"-a -> a", "-b -> b"}, edits)
		})

		t.Run("REMOVE_LOGICAL_NOT removes a not and a !, and skips not in", func(t *testing.T) {
			edits := elixirEditsOf(t, "REMOVE_LOGICAL_NOT", "def f(a, b), do: [not a, !b, a not in b]\n")

			require.Equal(t, []string{"not a -> a", "!b -> b"}, edits)
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT move an integer by one", func(t *testing.T) {
			source := "def f(xs), do: Enum.at(xs, 0) + 1_000\n"

			require.Equal(t, []string{"0 -> (0+1)", "1_000 -> (1_000+1)"}, elixirEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"0 -> (0-1)", "1_000 -> (1_000-1)"}, elixirEditsOf(t, "INTEGER_DECREMENT", source))
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT skip a number in a pattern, where (0+1) does not compile, and keep a number in a guard", func(t *testing.T) {
			source := `def f(0, [1 | _]), do: :zero
def f(n, size \\ 2) when n == 3 do
  {:ok, 4} = g(n)
  <<_::size(5), _::6>> = h(n)
  case n do
    7 -> :seven
    m when m == 8 -> m
  end
end
`

			require.Equal(t, []string{"3 -> (3+1)", "8 -> (8+1)"}, elixirEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"3 -> (3-1)", "8 -> (8-1)"}, elixirEditsOf(t, "INTEGER_DECREMENT", source))
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT skip the move of a limit that makes the same change as CONDITIONALS_BOUNDARY", func(t *testing.T) {
			source := "def f(n), do: [n >= 10, n < 20, n > 30, n <= 40, 50 > n, 60 <= n, n == 70]\n"

			require.Equal(t, []string{"30 -> (30+1)", "40 -> (40+1)", "70 -> (70+1)"}, elixirEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"10 -> (10-1)", "20 -> (20-1)", "50 -> (50-1)", "60 -> (60-1)", "70 -> (70-1)"}, elixirEditsOf(t, "INTEGER_DECREMENT", source))
		})

		t.Run("BRANCH_IF puts nil in place of the statements of an if or unless body, with the comments between them, and of a do: value", func(t *testing.T) {
			source := `def f(a) do
  if a > 1 do
    g(a)
    # then h
    h(a)
    k(a)
  else
    l(a)
  end
  unless a, do: g(a)
  if a do
    # nothing yet
  end
end
`

			require.Equal(t, []string{"g(a)\n    # then h\n    h(a)\n    k(a) -> nil", "g(a) -> nil"}, elixirEditsOf(t, "BRANCH_IF", source))
		})

		t.Run("BRANCH_ELSE puts nil in place of the statements of an else, and of an else: value", func(t *testing.T) {
			source := `def f(a) do
  unless a do
    g(a)
  else
    h(a)
    k(a)
  end
  if a, do: g(a), else: h(a)
end
`

			require.Equal(t, []string{"h(a)\n    k(a) -> nil", "h(a) -> nil"}, elixirEditsOf(t, "BRANCH_ELSE", source))
		})

		t.Run("BRANCH_IF and BRANCH_ELSE skip an if outside a function, which chooses the functions of a module when it compiles", func(t *testing.T) {
			source := "defmodule A do\n  if Code.ensure_loaded?(D) do\n    def g(x), do: x\n  else\n    def g(_), do: nil\n  end\nend\n"

			require.Empty(t, elixirEditsOf(t, "BRANCH_IF", source))
			require.Empty(t, elixirEditsOf(t, "BRANCH_ELSE", source))
		})

		t.Run("CONDITION_TRUE makes the condition of an if with no else true, with a do block and with do:", func(t *testing.T) {
			source := `def f(xs, k) do
  if k not in xs do
    send(self(), k)
  end
  if Map.has_key?(xs, k), do: send(self(), k)
  xs
end
`

			require.Equal(t, []string{"k not in xs -> true", "Map.has_key?(xs, k) -> true"}, elixirEditsOf(t, "CONDITION_TRUE", source))
		})

		t.Run("CONDITION_TRUE skips an if with an else, an unless, an if with an empty body and an if outside a function", func(t *testing.T) {
			source := `defmodule A do
  if Code.ensure_loaded?(D) do
    def g(x), do: x
  end

  def f(a) do
    if a do
      g(1)
    else
      g(2)
    end
    if a, do: g(1), else: g(2)
    unless a do
      g(3)
    end
    if a do
      # nothing yet
    end
  end
end
`

			require.Empty(t, elixirEditsOf(t, "CONDITION_TRUE", source))
		})

		t.Run("BRANCH_CASE puts nil in place of the body of each clause of case, cond and the else of with, and skips the clauses of fn", func(t *testing.T) {
			source := `def f(a) do
  case a do
    1 -> g(a)
    _ ->
      h(a)
      k(a)
  end
  cond do
    a -> :none
  end
  with {:ok, b} <- g(a) do
    b
  else
    {:error, e} -> h(e)
  end
  Enum.map(a, fn x -> x end)
end
`

			require.Equal(t, []string{"g(a) -> nil", "h(a)\n      k(a) -> nil", ":none -> nil", "h(e) -> nil"}, elixirEditsOf(t, "BRANCH_CASE", source))
		})

		t.Run("GUARD_REMOVE removes the guard of a function head, a clause of case, fn and with, and skips a typespec and a guard outside a function", func(t *testing.T) {
			source := `defmodule A do
  defguard is_small(n) when n < 10

  @spec f(x) :: x when x: term()
  def f(x) when is_binary(x) do
    case x do
      y when y > "a" and y < "z" -> y
      _ -> nil
    end
  end

  defp g(conn) do
    with id when is_binary(id) <- get(conn) do
      Enum.map([id], fn i when i != "" -> i end)
    end
  end
end
`

			require.Equal(t, []string{
				`when is_binary(x) -> `, `when y > "a" and y < "z" -> `, `when is_binary(id) -> `, `when i != "" -> `,
			}, elixirEditsOf(t, "GUARD_REMOVE", source))
		})

		t.Run("STATEMENT_REMOVE assigns the value to _ in place of a variable, and puts nil in place of a call or a pipe that stands alone, except the last statement", func(t *testing.T) {
			source := `def f(cart) do
  total = sum(cart)
  _seen = total
  send(self(), {:total, total})
  if total > 0, do: notify(cart)
  cart |> Map.get(:items) |> Enum.each(&ship/1)
  raise "stop"
  total = total * 2
end
`

			require.Equal(t, []string{
				"total = sum(cart) -> _ = sum(cart)", "send(self(), {:total, total}) -> nil", "cart |> Map.get(:items) |> Enum.each(&ship/1) -> nil",
				"|> Map.get(:items) -> ", "|> Enum.each(&ship/1) -> ",
			}, elixirEditsOf(t, "STATEMENT_REMOVE", source))
		})

		t.Run("STATEMENT_REMOVE removes each step of a pipe in a function, also the last, and skips a pipe outside a function and in a quote", func(t *testing.T) {
			source := `defmodule A do
  @names ["a"] |> Enum.map(&String.upcase/1)

  def f(conn) do
    conn
    |> put_status(422)
    |> halt()
  end

  def g(x), do: quote(do: unquote(x) |> h())
end
`

			require.Equal(t, []string{"|> put_status(422) -> ", "|> halt() -> "}, elixirEditsOf(t, "STATEMENT_REMOVE", source))
		})

		t.Run("RETURN_EMPTY gives each value of a function the empty values, for the filter of the adapter to choose", func(t *testing.T) {
			edits := elixirEditsOf(t, "RETURN_EMPTY", "def f(a), do: a.total\n")

			require.ElementsMatch(t, []string{
				"a.total -> nil", "a.total -> 0", `a.total -> ""`, "a.total -> false", "a.total -> []", "a.total -> %{}",
			}, edits)
		})

		t.Run("RETURN_EMPTY changes the last value of each branch that gives the value of a function, and skips a raise and an error tuple", func(t *testing.T) {
			source := `def f(a) do
  g(a)
  case a do
    {:ok, b} -> if b, do: b.total, else: 0
    :missing -> {:error, :not_found}
    _ -> raise ArgumentError
  end
end
`
			var originals []string
			for _, edit := range findEditsIn(t, "a.ex", "RETURN_EMPTY", source) {
				if edit.Rule == "RETURN_EMPTY/zero" {
					originals = append(originals, edit.Original)
				}
			}

			require.Equal(t, []string{"b.total", "0"}, originals)
		})

		t.Run("RETURN_EMPTY gives no nil to the only value of a branch, because BRANCH_IF, BRANCH_ELSE and BRANCH_CASE put nil there", func(t *testing.T) {
			source := `def f(a) do
  case a do
    1 -> :one
    _ ->
      g(a)
      :other
  end
end

def h(a), do: if(a, do: :yes, else: :no)
`
			var originals []string
			for _, edit := range findEditsIn(t, "a.ex", "RETURN_EMPTY", source) {
				if edit.Rule == "RETURN_EMPTY/nil" {
					originals = append(originals, edit.Original)
				}
			}

			require.Equal(t, []string{":other"}, originals)
		})

		t.Run("RETURN_TRUE makes each value of a function true, with one rule for a condition and one for the filter of the adapter", func(t *testing.T) {
			source := "def a(x), do: x == 1\ndef b(x), do: !x\ndef c(_), do: false\ndef d(x), do: Enum.empty?(x)\ndef e(x), do: is_nil(x)\ndef f(x), do: x.total\n"
			rules := map[string][]string{}
			for _, edit := range findEditsIn(t, "a.ex", "RETURN_TRUE", source) {
				rules[edit.Rule] = append(rules[edit.Rule], edit.Original+" -> "+edit.Replacement)
			}

			require.Equal(t, map[string][]string{
				"RETURN_TRUE/condition": {"x == 1 -> true", "!x -> true", "false -> true", "Enum.empty?(x) -> true", "is_nil(x) -> true"},
				"RETURN_TRUE/annotated": {"x.total -> true"},
			}, rules)
		})

		t.Run("ERROR_REMOVE puts nil in place of a raise in a function, and :ok in place of an error tuple that a function returns", func(t *testing.T) {
			source := `def f(a) do
  if a, do: raise(ArgumentError), else: {:error, :missing}
end

def g(a) do
  {:error, reason} = h(a)
  reason
end
`

			require.Equal(t, []string{"raise(ArgumentError) -> nil", "{:error, :missing} -> :ok"}, elixirEditsOf(t, "ERROR_REMOVE", source))
		})

		t.Run("RETURN_ERROR puts :error in place of :ok in an ok tuple that a function returns, and skips an ok tuple in a pattern or before the end of a body", func(t *testing.T) {
			source := `def f(a) do
  {:ok, b} = g(a)
  {:ok, _} = h(b)

  case b do
    {:ok, c} -> {:ok, c, a}
    _ -> {:ok, b}
  end
end

def k(a), do: if(a, do: {:ok, a}, else: :error)
`

			require.Equal(t, []string{"{:ok, c, a} -> {:error, c, a}", "{:ok, b} -> {:error, b}", "{:ok, a} -> {:error, a}"}, elixirEditsOf(t, "RETURN_ERROR", source))
		})

		t.Run("ERROR_CAUSE_REMOVE puts raise in place of reraise, which loses the stacktrace", func(t *testing.T) {
			source := "def f(a) do\n  g(a)\nrescue\n  e in KeyError -> reraise e, __STACKTRACE__\n  e -> reraise(Error, [cause: e], __STACKTRACE__)\nend\n"

			require.Equal(t, []string{"reraise e, __STACKTRACE__ -> raise(e)", "reraise(Error, [cause: e], __STACKTRACE__) -> raise(Error, [cause: e])"}, elixirEditsOf(t, "ERROR_CAUSE_REMOVE", source))
		})

		t.Run("BREAK_AT_START and BREAK_AT_END give a loop of for or of Enum no item, and only its first item", func(t *testing.T) {
			source := "def f(xs) do\n  for x <- xs, do: g(x)\n  Enum.each(xs, &g/1)\n  xs |> Enum.map(&g/1)\nend\n"

			require.Equal(t, []string{
				"x <- xs -> x <- []", "Enum.each(xs, &g/1) -> Enum.each([], &g/1)", "Enum.map(&g/1) -> Enum.take(0) |> Enum.map(&g/1)",
			}, elixirEditsOf(t, "BREAK_AT_START", source))
			require.Equal(t, []string{
				"x <- xs -> x <- Enum.take(xs, 1)", "Enum.each(xs, &g/1) -> Enum.each(Enum.take(xs, 1), &g/1)", "Enum.map(&g/1) -> Enum.take(1) |> Enum.map(&g/1)",
			}, elixirEditsOf(t, "BREAK_AT_END", source))
		})

		t.Run("BREAK_AT_START and BREAK_AT_END skip a loop outside a function, which makes the functions of a module when it compiles", func(t *testing.T) {
			source := "defmodule P do\n  for x <- [:a, :b], do: def(unquote(x)(), do: 1)\n  Enum.each([:c], fn name -> def unquote(name)(), do: 2 end)\nend\n"

			require.Empty(t, elixirEditsOf(t, "BREAK_AT_START", source))
			require.Empty(t, elixirEditsOf(t, "BREAK_AT_END", source))
		})

		t.Run("NAMED_VALUE_REMOVE removes each keyword with a comma, and keeps the arity of a call and the update of a struct", func(t *testing.T) {
			source := "def f(s, a) do\n  g(a, timeout: 1)\n  g(a, timeout: 1, retries: 2)\n  %S{s | name: a}\n  %{name: a}\nend\n"

			edits := findEditsIn(t, "a.ex", "NAMED_VALUE_REMOVE", source)

			var mutants []string
			for _, edit := range edits {
				mutants = append(mutants, source[:edit.Start]+edit.Replacement+source[edit.End:])
			}
			require.Equal(t, []string{
				"def f(s, a) do\n  g(a, timeout: 1)\n  g(a,  retries: 2)\n  %S{s | name: a}\n  %{name: a}\nend\n",
				"def f(s, a) do\n  g(a, timeout: 1)\n  g(a, timeout: 1)\n  %S{s | name: a}\n  %{name: a}\nend\n",
				"def f(s, a) do\n  g(a, timeout: 1)\n  g(a, timeout: 1, retries: 2)\n  %S{s | name: a}\n  %{}\nend\n",
			}, mutants)
		})

		t.Run("NAMED_VALUE_REMOVE removes the only keyword of an Ecto from, whose keywords are optional, with its comma, with and without parentheses, and one keyword of two", func(t *testing.T) {
			source := "def f(n) do\n  Repo.delete_all(from c in C, where: c.n <= ^n)\n  Repo.one(Ecto.Query.from(c in C, select: c.n))\n  Repo.all(from c in C, where: c.n > 1, select: c.n)\nend\n"

			edits := findEditsIn(t, "a.ex", "NAMED_VALUE_REMOVE", source)

			var mutants []string
			for _, edit := range edits {
				mutants = append(mutants, source[:edit.Start]+edit.Replacement+source[edit.End:])
			}
			require.Equal(t, []string{
				"def f(n) do\n  Repo.delete_all(from c in C)\n  Repo.one(Ecto.Query.from(c in C, select: c.n))\n  Repo.all(from c in C, where: c.n > 1, select: c.n)\nend\n",
				"def f(n) do\n  Repo.delete_all(from c in C, where: c.n <= ^n)\n  Repo.one(Ecto.Query.from(c in C))\n  Repo.all(from c in C, where: c.n > 1, select: c.n)\nend\n",
				"def f(n) do\n  Repo.delete_all(from c in C, where: c.n <= ^n)\n  Repo.one(Ecto.Query.from(c in C, select: c.n))\n  Repo.all(from c in C,  select: c.n)\nend\n",
				"def f(n) do\n  Repo.delete_all(from c in C, where: c.n <= ^n)\n  Repo.one(Ecto.Query.from(c in C, select: c.n))\n  Repo.all(from c in C, where: c.n > 1)\nend\n",
			}, mutants)
		})

		t.Run("NAMED_VALUE_REMOVE keeps a field of a pattern that binds a variable, which the body then reads, and removes a field of a pattern with a literal value", func(t *testing.T) {
			source := "def round(%Decimal{coef: :inf}), do: :inf\ndef round(%Decimal{sign: sign, coef: coef, exp: _exp}), do: {sign, coef}\n"

			require.Equal(t, []string{"coef: :inf -> ", ", exp: _exp -> "}, elixirEditsOf(t, "NAMED_VALUE_REMOVE", source))
		})

		t.Run("NAMED_VALUE_SWAP swaps the values of two keywords next to each other, also with a # comment between them, and skips do: and else:", func(t *testing.T) {
			source := "def f(a) do\n  %Totals{\n    paid: a.paid, # the paid part\n    owed: a.owed\n  }\n  if a, do: 1, else: 2\nend\n"

			require.Equal(t, []string{"a.paid, # the paid part\n    owed: a.owed -> a.owed, # the paid part\n    owed: a.paid"}, elixirEditsOf(t, "NAMED_VALUE_SWAP", source))
		})

		t.Run("ARGUMENT_EMPTY gives each argument nil, and skips a parameter, a capture and a module attribute", func(t *testing.T) {
			source := "@limit 10\ndef f(a, opts) do\n  g(a.id, key: a.key)\n  Enum.map(a, &h(&1, 2))\nend\n"

			require.Equal(t, []string{"a.id -> nil", "a.key -> nil", "a -> nil"}, elixirEditsOf(t, "ARGUMENT_EMPTY", source))
		})

		t.Run("each operator skips its edits in a call of Logger, a typespec, a directive, @compile, a function capture, a macro and a struct", func(t *testing.T) {
			source := `defmodule A do
  import Bitwise, only: [band: 2]
  @compile {:inline, f: 1}
  @spec f(integer) :: integer
  defstruct n: 1
  defmacro m(x), do: quote(do: unquote(x) + 1)

  def f(n) do
    Logger.info("n #{n + 1}")
    Enum.map([n], &g/1)
    n + 3
  end
end
`

			require.Equal(t, []string{"3 -> (3+1)"}, elixirEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"n + 3 -> n - 3"}, elixirEditsOf(t, "ARITHMETIC_BASE", source))
		})

		t.Run("each operator skips the test files and the generated files", func(t *testing.T) {
			root := t.TempDir()
			files := []string{"test/support/factory.ex", "apps/shop/test/support/case.ex", "lib/shop_pb.ex", "lib/shop.ex"}
			for _, file := range files {
				writeFile(t, filepath.Join(root, file), "defmodule A do\n  @limit 1\nend\n")
			}
			writeFile(t, filepath.Join(root, "lib/shop_pb.ex"), "# Code generated by protoc-gen-elixir. DO NOT EDIT.\ndefmodule A do\n  @limit 1\nend\n")
			loaded, err := operator.Load("elixir", root, "")
			require.NoError(t, err)
			pack, err := loaded.Select([]string{"INTEGER_INCREMENT"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(root), root, files)

			require.NoError(t, err)
			require.Equal(t, []operator.Edit{
				{File: "lib/shop.ex", Operator: "INTEGER_INCREMENT", Rule: "INTEGER_INCREMENT", Start: 24, End: 25, Original: "1", Replacement: "(1+1)"},
			}, edits)
		})
	})

	t.Run("typescript edits", func(t *testing.T) {
		t.Run("the pack has a rule for each required operator of the catalog, and none for GUARD_REMOVE or RETURN_ERROR", func(t *testing.T) {
			pack, err := operator.Load("typescript", t.TempDir(), "")

			require.NoError(t, err)
			require.ElementsMatch(t, []string{
				"ARGUMENT_EMPTY", "ARITHMETIC_BASE", "BRANCH_CASE", "BRANCH_ELSE", "BRANCH_IF", "BREAK_AT_END", "BREAK_AT_START",
				"CONDITIONALS_BOUNDARY", "CONDITIONALS_NEGATION", "CONDITION_TRUE", "ERROR_CAUSE_REMOVE", "ERROR_REMOVE",
				"EXPRESSION_REMOVE", "INCREMENT_DECREMENT", "INTEGER_DECREMENT", "INTEGER_INCREMENT", "INVERT_CALL",
				"INVERT_LOGICAL", "INVERT_NEGATIVES", "NAMED_VALUE_REMOVE", "NAMED_VALUE_SWAP", "REMOVE_LOGICAL_NOT",
				"RETURN_EMPTY", "RETURN_TRUE", "STATEMENT_REMOVE",
			}, operatorsOf(pack))
		})

		t.Run("CONDITIONALS_BOUNDARY moves each comparison to its boundary", func(t *testing.T) {
			edits := sameEditsInEachExtension(t, "CONDITIONALS_BOUNDARY", "export const f = (a, b) => [a < b, a <= b, a > b, a >= b]\n")

			require.Equal(t, []string{"a < b -> a <= b", "a <= b -> a < b", "a > b -> a >= b", "a >= b -> a > b"}, edits)
		})

		t.Run("CONDITIONALS_NEGATION negates each comparison, also the strict ones", func(t *testing.T) {
			edits := sameEditsInEachExtension(t, "CONDITIONALS_NEGATION", "export const f = (a, b) => [a === b, a !== b, a == b, a != b, a < b, a >= b, a > b, a <= b]\n")

			require.Equal(t, []string{
				"a === b -> a !== b", "a !== b -> a === b", "a == b -> a != b", "a != b -> a == b",
				"a < b -> a >= b", "a >= b -> a < b", "a > b -> a <= b", "a <= b -> a > b",
			}, edits)
		})

		t.Run("ARITHMETIC_BASE changes each arithmetic operator, and skips a + that joins a string or a template", func(t *testing.T) {
			source := "export const f = (a, b) => [a + b, a - b, a * b, a / b, a % b, \"id: \" + a, \"id: \" + a + b, a + \"-\" + b, a + `-${b}` + a, `${a}` + b, a + g(\"s\")]\n"

			edits := sameEditsInEachExtension(t, "ARITHMETIC_BASE", source)

			require.Equal(t, []string{"a + b -> a - b", "a - b -> a + b", "a * b -> a / b", "a / b -> a * b", "a % b -> a * b", `a + g("s") -> a - g("s")`}, edits)
		})

		t.Run("INCREMENT_DECREMENT swaps ++ and --, and += and -=, and skips a += of a string or of a join with a string", func(t *testing.T) {
			source := "export function f(a, b, s) {\n  a++\n  b--\n  ++a\n  --b\n  a += b\n  a -= 1\n  s += \"x\"\n  s += \", \" + a\n  s += a + \", \"\n}\n"

			edits := sameEditsInEachExtension(t, "INCREMENT_DECREMENT", source)

			require.Equal(t, []string{"a++ -> a--", "b-- -> b++", "++a -> --a", "--b -> ++b", "a += b -> a -= b", "a -= 1 -> a += 1"}, edits)
		})

		t.Run("INVERT_LOGICAL swaps && and ||", func(t *testing.T) {
			edits := sameEditsInEachExtension(t, "INVERT_LOGICAL", "export const f = (a, b) => [a && b, a || b]\n")

			require.Equal(t, []string{"a && b -> a || b", "a || b -> a && b"}, edits)
		})

		t.Run("EXPRESSION_REMOVE makes each side of && true and each side of || false", func(t *testing.T) {
			edits := sameEditsInEachExtension(t, "EXPRESSION_REMOVE", "export const f = (a, b) => [a && b, a || b]\n")

			require.ElementsMatch(t, []string{"a && b -> true && b", "a && b -> a && true", "a || b -> false || b", "a || b -> a || false"}, edits)
		})

		t.Run("INVERT_CALL changes a method of a string or an array and Math.min or Math.max to its opposite, and skips a function and a method declaration of the same name", func(t *testing.T) {
			source := "class Text {\n  startsWith(s) {\n    return s\n  }\n}\n\nexport const f = (s, xs, a, b) => [\n" +
				"  s.startsWith(\"a\"), s.endsWith(\"a\"), xs.some(g), xs.every(g), s.indexOf(\"a\"), s.lastIndexOf(\"a\"),\n" +
				"  s.toUpperCase(), s.toLowerCase(), s.trimStart(), s.trimEnd(), s.padStart(2), s.padEnd(2),\n" +
				"  Math.min(a, b), Math.max(a, b), startsWith(s), s.split(\",\"),\n]\n"

			edits := sameEditsInEachExtension(t, "INVERT_CALL", source)

			require.Equal(t, []string{
				"startsWith -> endsWith", "endsWith -> startsWith", "some -> every", "every -> some", "indexOf -> lastIndexOf", "lastIndexOf -> indexOf",
				"toUpperCase -> toLowerCase", "toLowerCase -> toUpperCase", "trimStart -> trimEnd", "trimEnd -> trimStart", "padStart -> padEnd", "padEnd -> padStart",
				"Math.min -> Math.max", "Math.max -> Math.min",
			}, edits)
		})

		t.Run("INVERT_NEGATIVES removes the minus of a negative value, and skips a subtraction", func(t *testing.T) {
			edits := sameEditsInEachExtension(t, "INVERT_NEGATIVES", "export const f = (a, b, xs) => -a + (a - b) * xs.at(-1)\n")

			require.Equal(t, []string{"-a -> a", "-1 -> 1"}, edits)
		})

		t.Run("REMOVE_LOGICAL_NOT removes each !", func(t *testing.T) {
			edits := sameEditsInEachExtension(t, "REMOVE_LOGICAL_NOT", "export const f = (a, b) => [!a, !!b]\n")

			require.Equal(t, []string{"!a -> a", "!!b -> !b", "!b -> b"}, edits)
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT move an integer by one and a bigint by 1n, and skip a float, a hex number and the key of a property", func(t *testing.T) {
			source := "export const f = (xs) => [xs[0] + 1_000, 10n, 1.5, 0x10, { 7: xs }]\n"

			require.Equal(t, []string{"0 -> (0+1)", "1_000 -> (1_000+1)", "10n -> (10n+1n)"}, sameEditsInEachExtension(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"0 -> (0-1)", "1_000 -> (1_000-1)", "10n -> (10n-1n)"}, sameEditsInEachExtension(t, "INTEGER_DECREMENT", source))
		})

		t.Run("INTEGER_INCREMENT and INTEGER_DECREMENT skip the move of a limit that makes the same change as CONDITIONALS_BOUNDARY", func(t *testing.T) {
			source := "export const f = (n) => [n >= 10, n < 20, n > 30, n <= 40, 50 > n, 60 <= n, n === 70]\n"

			require.Equal(t, []string{"30 -> (30+1)", "40 -> (40+1)", "70 -> (70+1)"}, sameEditsInEachExtension(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"10 -> (10-1)", "20 -> (20-1)", "50 -> (50-1)", "60 -> (60-1)", "70 -> (70-1)"}, sameEditsInEachExtension(t, "INTEGER_DECREMENT", source))
		})

		t.Run("BRANCH_IF removes the statements of the body of an if and of an else if, and skips an empty body", func(t *testing.T) {
			source := "export function f(a) {\n  if (a > 1) { g(a); h(a) } else if (a) { return a }\n  if (a) {}\n}\n"

			edits := sameEditsInEachExtension(t, "BRANCH_IF", source)

			require.Equal(t, []string{"g(a); h(a) -> ", "return a -> "}, edits)
		})

		t.Run("BRANCH_ELSE removes the statements of the body of an else, and skips an else if", func(t *testing.T) {
			source := "export function f(a, b) {\n  if (a) { g(a) } else { h(a) }\n  if (b) { g(b) } else if (a) { h(b) }\n}\n"

			edits := sameEditsInEachExtension(t, "BRANCH_ELSE", source)

			require.Equal(t, []string{"h(a) -> "}, edits)
		})

		t.Run("CONDITION_TRUE makes the condition of an if with no else true, also of the last else if", func(t *testing.T) {
			source := "export function f(a, b) {\n  if (a) { g(1) }\n  if (a) { g(2) } else { g(3) }\n  if (a) { g(4) } else if (b) { g(5) }\n}\n"

			edits := sameEditsInEachExtension(t, "CONDITION_TRUE", source)

			require.Equal(t, []string{"(a) -> (true)", "(b) -> (true)"}, edits)
		})

		t.Run("BRANCH_CASE puts break in place of the statements of a case and of a default, and skips a case with no statement", func(t *testing.T) {
			source := "export function f(a) {\n  switch (a) {\n    case 1:\n    case 2: g(a); h(a); break\n    default: h(a)\n  }\n}\n"

			edits := sameEditsInEachExtension(t, "BRANCH_CASE", source)

			require.Equal(t, []string{"g(a); h(a); break -> break", "h(a) -> break"}, edits)
		})

		t.Run("STATEMENT_REMOVE keeps the value of an assignment and drops the assignment, and removes a call that stands alone, except super", func(t *testing.T) {
			source := "export class A extends B {\n  constructor(o, client) {\n    super(o)\n    o.total = 0\n    g(o);\n    const n = 1\n  }\n\n" +
				"  async close(client) {\n    await client.close()\n  }\n}\n"

			edits := sameEditsInEachExtension(t, "STATEMENT_REMOVE", source)

			require.Equal(t, []string{"o.total = 0 -> void (0)", "g(o); -> ;", "await client.close() -> ;"}, edits)
		})

		t.Run("RETURN_EMPTY gives each return value the empty values, for the filter of the adapter to choose", func(t *testing.T) {
			edits := sameEditsInEachExtension(t, "RETURN_EMPTY", "export function f(a) {\n  return a.total\n}\n")

			require.ElementsMatch(t, []string{
				"a.total -> undefined", "a.total -> null", "a.total -> 0", `a.total -> ""`, "a.total -> false", "a.total -> []", "a.total -> {}",
			}, edits)
		})

		t.Run("RETURN_TRUE makes each return value true, with one rule for a condition, false and a not, and one for the filter of the adapter", func(t *testing.T) {
			source := "function f(a, b) {\n  if (a) {\n    return a < b\n  }\n  if (b) {\n    return false\n  }\n  if (a === b) {\n    return !a\n  }\n  return g(b)\n}\n"

			var rules []string
			for _, edit := range findEditsIn(t, "a.ts", "RETURN_TRUE", source) {
				rules = append(rules, edit.Rule+" "+edit.Original+" -> "+edit.Replacement)
			}

			require.Equal(t, []string{
				"RETURN_TRUE/condition a < b -> true", "RETURN_TRUE/condition false -> true", "RETURN_TRUE/condition !a -> true",
				"RETURN_TRUE/annotated g(b) -> true",
			}, rules)
		})

		t.Run("ERROR_REMOVE puts return in place of a throw in a function, an arrow function and a method, also before a statement on its line, and skips a throw outside a function", func(t *testing.T) {
			source := "export function f(a) {\n  if (!a) {\n    throw new Error(\"a\")\n  }\n}\n" +
				"export const g = () => {\n  throw new Error(\"g\")\n}\n" +
				"export class C {\n  m() {\n    throw new Error(\"m\")\n  }\n}\n" +
				"export function k(a) {\n  if (!a) throw new Error(\"k\"); g(a)\n}\n" +
				"throw new Error(\"top\")\n"

			edits := sameEditsInEachExtension(t, "ERROR_REMOVE", source)

			require.Equal(t, []string{
				`throw new Error("a") -> return;`, `throw new Error("g") -> return;`, `throw new Error("m") -> return;`, `throw new Error("k"); -> return;`,
			}, edits)
		})

		t.Run("ERROR_CAUSE_REMOVE removes the cause of an error, also a cause in short form", func(t *testing.T) {
			source := "export function f(err, cause) {\n  g(new Error(\"load\", { cause: err }))\n  g(new Error(\"save\", { cause }))\n  g(new Error(\"stop\"))\n}\n"

			edits := sameEditsInEachExtension(t, "ERROR_CAUSE_REMOVE", source)

			require.Equal(t, []string{
				`new Error("load", { cause: err }) -> new Error("load")`,
				`new Error("save", { cause }) -> new Error("save")`,
			}, edits)
		})

		t.Run("BREAK_AT_START stops a for of loop before its first item, and skips a counting for loop", func(t *testing.T) {
			source := "export function f(xs) {\n  for (const x of xs) {\n    g(x)\n    h(x)\n  }\n  for (let i = 0; i < 3; i++) {\n    g(i)\n  }\n}\n"

			edits := findEditsIn(t, "a.js", "BREAK_AT_START", source)

			require.Len(t, edits, 1)
			require.Equal(t,
				"export function f(xs) {\n  for (const x of xs) {\n    break\n    g(x)\n    h(x)\n  }\n  for (let i = 0; i < 3; i++) {\n    g(i)\n  }\n}\n",
				source[:edits[0].Start]+edits[0].Replacement+source[edits[0].End:])
		})

		t.Run("BREAK_AT_END stops each loop after its first item", func(t *testing.T) {
			source := "export function f(xs, n) {\n  for (const x of xs) {\n    g(x)\n  }\n  for (let i = 0; i < n; i++) {\n    g(i)\n  }\n" +
				"  while (n) {\n    n--\n  }\n  do {\n    n++\n  } while (n < 3)\n}\n"

			edits := sameEditsInEachExtension(t, "BREAK_AT_END", source)

			require.Equal(t, []string{"g(x) -> g(x)\n    break", "g(i) -> g(i)\n    break", "n-- -> n--\n    break", "n++ -> n++\n    break"}, edits)
		})

		t.Run("BREAK_AT_END skips a loop that ends with return, break, continue or throw", func(t *testing.T) {
			source := "export function f(xs) {\n  for (const x of xs) {\n    return x\n  }\n  while (xs) {\n    break\n  }\n" +
				"  for (const x of xs) {\n    continue\n  }\n  while (xs) {\n    throw new Error(\"x\")\n  }\n}\n"

			require.Empty(t, sameEditsInEachExtension(t, "BREAK_AT_END", source))
		})

		t.Run("NAMED_VALUE_REMOVE removes each property of an object with its comma, and skips a property in short form", func(t *testing.T) {
			source := "export function f(a, total) {\n  return { paid: a.paid, owed: a.owed, total }\n}\n"

			edits := findEditsIn(t, "a.js", "NAMED_VALUE_REMOVE", source)

			require.Len(t, edits, 2)
			require.Equal(t, "export function f(a, total) {\n  return {  owed: a.owed, total }\n}\n", source[:edits[0].Start]+edits[0].Replacement+source[edits[0].End:])
			require.Equal(t, "export function f(a, total) {\n  return { paid: a.paid,  total }\n}\n", source[:edits[1].Start]+edits[1].Replacement+source[edits[1].End:])
		})

		t.Run("NAMED_VALUE_SWAP swaps the values of two properties next to each other, also with a comment between them, and skips a property in short form", func(t *testing.T) {
			source := "export function f(a, total) {\n  return {\n    paid: a.paid, // the paid part\n    owed: a.owed, /* the rest */ due: a.due,\n    total,\n  }\n}\n"

			edits := sameEditsInEachExtension(t, "NAMED_VALUE_SWAP", source)

			require.Equal(t, []string{
				"a.paid, // the paid part\n    owed: a.owed -> a.owed, // the paid part\n    owed: a.paid",
				"a.owed, /* the rest */ due: a.due -> a.due, /* the rest */ due: a.owed",
			}, edits)
		})

		t.Run("ARGUMENT_EMPTY gives each argument undefined, and skips a spread", func(t *testing.T) {
			edits := sameEditsInEachExtension(t, "ARGUMENT_EMPTY", "export function f(a, rest) {\n  g(a.id, ...rest)\n}\n")

			require.Equal(t, []string{"a.id -> undefined"}, edits)
		})

		t.Run("each operator skips its edits in a type, a type declaration, an overload, an as const and a declare, in a TypeScript file and a .tsx file", func(t *testing.T) {
			source := "type N = 1 | 2\ninterface P {\n  n: 3\n}\ndeclare const d: 4\ndeclare const VERSION = 13\nexport const w = v as 14\nexport function over(a: 5): void\n" +
				"export function over(a: number) {\n  return a + 6\n}\nexport const x = [7, 8] as const\nexport const y = z satisfies { k: 9 }\n" +
				"export function h<T extends 10>(a: T, n: number = 11): a is T {\n  return g<12>(a, n)\n}\n"

			require.Equal(t, []string{"6 -> (6+1)", "11 -> (11+1)"}, typescriptEditsOf(t, "INTEGER_INCREMENT", source))
			require.Equal(t, []string{"6 -> (6+1)", "11 -> (11+1)"}, changesOf(findEditsIn(t, "a.tsx", "INTEGER_INCREMENT", source)))
		})

		t.Run("each operator skips its edits in a call of console or of a logger", func(t *testing.T) {
			source := "export function f(n, log, logger) {\n  console.log(\"n\", n + 1)\n  this.logger.info(n + 2)\n  log.debug(n + 3)\n  logger?.warn(n + 4)\n  return n + 5\n}\n"

			require.Equal(t, []string{"5 -> (5+1)"}, sameEditsInEachExtension(t, "INTEGER_INCREMENT", source))
		})

		t.Run("each operator skips the test files, the declaration files and the generated files", func(t *testing.T) {
			root := t.TempDir()
			files := []string{"cart.test.ts", "src/cart.spec.js", "__tests__/cart.ts", "src/__mocks__/api.ts", "types.d.ts", "gen.ts", "cli.js", "late.ts", "cart.ts"}
			for _, file := range files {
				writeFile(t, filepath.Join(root, file), "export const LIMIT = 1\n")
			}
			writeFile(t, filepath.Join(root, "gen.ts"), "// Code generated by protoc-gen-ts. DO NOT EDIT.\nexport const LIMIT = 1\n")
			writeFile(t, filepath.Join(root, "cli.js"), "#!/usr/bin/env node\n/* @generated */\nexport const LIMIT = 1\n")
			writeFile(t, filepath.Join(root, "late.ts"), "export const LIMIT = 1\n// DO NOT EDIT the limit without a test\n")
			loaded, err := operator.Load("typescript", root, "")
			require.NoError(t, err)
			pack, err := loaded.Select([]string{"INTEGER_INCREMENT"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(root), root, files)

			require.NoError(t, err)
			require.Equal(t, []operator.Edit{
				{File: "cart.ts", Operator: "INTEGER_INCREMENT", Rule: "INTEGER_INCREMENT/number", Start: 21, End: 22, Original: "1", Replacement: "(1+1)"},
				{File: "late.ts", Operator: "INTEGER_INCREMENT", Rule: "INTEGER_INCREMENT/number", Start: 21, End: 22, Original: "1", Replacement: "(1+1)"},
			}, edits)
		})

		t.Run("a rule in .mutants/operators/typescript of the repository also finds its code in a .tsx and a JavaScript file", func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, ".mutants/operators/typescript/NULLISH.yml"), "id: NULLISH\nlanguage: typescript\nrule:\n  pattern: $A ?? $B\nfix: $A || $B\n")
			writeFile(t, filepath.Join(root, "a.tsx"), "export const F = (p) => <div>{p.n ?? 0}</div>\n")
			writeFile(t, filepath.Join(root, "a.js"), "export const f = (n) => n ?? 0\n")
			loaded, err := operator.Load("typescript", root, "")
			require.NoError(t, err)
			pack, err := loaded.Select([]string{"NULLISH"})
			require.NoError(t, err)

			edits, err := pack.Edits(context.Background(), astgrep.New(root), root, []string{"a.tsx", "a.js"})

			require.NoError(t, err)
			require.ElementsMatch(t, []string{"p.n ?? 0 -> p.n || 0", "n ?? 0 -> n || 0"}, changesOf(edits))
		})
	})
}
