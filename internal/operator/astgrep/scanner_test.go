//go:build unit

package astgrep_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hpcsc/mutants/internal/operator"
	"github.com/hpcsc/mutants/internal/operator/astgrep"
	"github.com/stretchr/testify/require"
)

const lessThan = "id: lt\nlanguage: typescript\nrule:\n  pattern: $A < $B\nfix: $A <= $B\n"

func writeSources(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return root
}

type found struct {
	Rule, File, Text, Replacement string
}

func match(t *testing.T, root string, rules []string, files ...string) []found {
	t.Helper()
	var given []operator.Rule
	for _, text := range rules {
		given = append(given, operator.Rule{Text: text})
	}

	matches, err := astgrep.New(root).Match(context.Background(), given, files)

	require.NoError(t, err)
	var result []found
	for _, m := range matches {
		source, err := os.ReadFile(filepath.Join(root, m.File))
		require.NoError(t, err)
		result = append(result, found{Rule: m.Rule, File: m.File, Text: string(source[m.Start:m.End]), Replacement: m.Replacement})
	}
	slices.SortFunc(result, func(a, b found) int {
		if a.File < b.File {
			return -1
		}
		if a.File > b.File {
			return 1
		}
		return 0
	})
	return result
}

func TestScanner(t *testing.T) {
	t.Run("match", func(t *testing.T) {
		t.Run("a typescript rule finds its code once in each TypeScript and JavaScript file", func(t *testing.T) {
			files := map[string]string{
				"a.ts":  "export const f = (a: number, b: number) => a < b\n",
				"a.mts": "export const f = (a: number, b: number) => a < b\n",
				"a.cts": "export const f = (a: number, b: number) => a < b\n",
				"a.tsx": "export const F = (p: { n: number }) => <div>{p.n < 10}</div>\n",
				"a.js":  "export const f = (a, b) => a < b\n",
				"a.mjs": "export const f = (a, b) => a < b\n",
				"a.cjs": "module.exports = (a, b) => a < b\n",
				"a.jsx": "export const F = (p) => <div>{p.n < 10}</div>\n",
			}
			root := writeSources(t, files)

			matches := match(t, root, []string{lessThan}, "a.ts", "a.mts", "a.cts", "a.tsx", "a.js", "a.mjs", "a.cjs", "a.jsx")

			require.Equal(t, []found{
				{Rule: "lt", File: "a.cjs", Text: "a < b", Replacement: "a <= b"},
				{Rule: "lt", File: "a.cts", Text: "a < b", Replacement: "a <= b"},
				{Rule: "lt", File: "a.js", Text: "a < b", Replacement: "a <= b"},
				{Rule: "lt", File: "a.jsx", Text: "p.n < 10", Replacement: "p.n <= 10"},
				{Rule: "lt", File: "a.mjs", Text: "a < b", Replacement: "a <= b"},
				{Rule: "lt", File: "a.mts", Text: "a < b", Replacement: "a <= b"},
				{Rule: "lt", File: "a.ts", Text: "a < b", Replacement: "a <= b"},
				{Rule: "lt", File: "a.tsx", Text: "p.n < 10", Replacement: "p.n <= 10"},
			}, matches)
		})

		t.Run("the language of a typescript rule can have any case", func(t *testing.T) {
			root := writeSources(t, map[string]string{"a.tsx": "export const F = () => <div>{a < b}</div>\n"})

			matches := match(t, root, []string{"id: lt\nlanguage: TypeScript\nrule:\n  pattern: $A < $B\nfix: $A <= $B\n"}, "a.tsx")

			require.Equal(t, []found{{Rule: "lt", File: "a.tsx", Text: "a < b", Replacement: "a <= b"}}, matches)
		})

		t.Run("a TypeScript file with a generic arrow function and a type assertion gets the matches of the code around them", func(t *testing.T) {
			root := writeSources(t, map[string]string{"a.ts": "export const id = <T>(x: T): T => x\nexport const n = <number>value\nexport const c = a < b\n"})

			matches := match(t, root, []string{lessThan}, "a.ts")

			require.Equal(t, []found{{Rule: "lt", File: "a.ts", Text: "a < b", Replacement: "a <= b"}}, matches)
		})

		t.Run("a rule with files globs finds its code only in the files of its globs, also in a JavaScript file", func(t *testing.T) {
			root := writeSources(t, map[string]string{
				"src/a.js": "export const f = (a, b) => a < b\n",
				"lib/b.js": "export const f = (a, b) => a < b\n",
			})
			rule := "id: lt\nlanguage: typescript\nfiles:\n  - 'src/**'\nrule:\n  pattern: $A < $B\nfix: $A <= $B\n"

			matches := match(t, root, []string{rule}, "src/a.js", "lib/b.js")

			require.Equal(t, []found{{Rule: "lt", File: "src/a.js", Text: "a < b", Replacement: "a <= b"}}, matches)
		})

		t.Run("the sgconfig.yml of the repository changes no match", func(t *testing.T) {
			root := writeSources(t, map[string]string{
				"sgconfig.yml": "ruleDirs: []\nlanguageGlobs:\n  html: [\"*.ts\"]\n",
				"a.ts":         "export const c = a < b\n",
			})

			matches := match(t, root, []string{lessThan}, "a.ts")

			require.Equal(t, []found{{Rule: "lt", File: "a.ts", Text: "a < b", Replacement: "a <= b"}}, matches)
		})

		t.Run("each rule of one scan finds its code", func(t *testing.T) {
			root := writeSources(t, map[string]string{"a.js": "export const f = (a, b) => a < b || a > b\n"})
			greaterThan := "id: gt\nlanguage: typescript\nrule:\n  pattern: $A > $B\nfix: $A >= $B\n"

			matches := match(t, root, []string{lessThan, greaterThan}, "a.js")

			require.ElementsMatch(t, []found{
				{Rule: "lt", File: "a.js", Text: "a < b", Replacement: "a <= b"},
				{Rule: "gt", File: "a.js", Text: "a > b", Replacement: "a >= b"},
			}, matches)
		})

		t.Run("a scan of more files than one call of ast-grep takes finds the code of each file", func(t *testing.T) {
			files := map[string]string{}
			var names []string
			var expected []found
			for i := range 1001 {
				name := fmt.Sprintf("f%04d.js", i)
				files[name] = "export const c = a < b\n"
				names = append(names, name)
				expected = append(expected, found{Rule: "lt", File: name, Text: "a < b", Replacement: "a <= b"})
			}
			root := writeSources(t, files)

			matches := match(t, root, []string{lessThan}, names...)

			require.Equal(t, expected, matches)
		})

		t.Run("a rule of another language keeps its own files", func(t *testing.T) {
			root := writeSources(t, map[string]string{
				"a.py": "def f(a, b):\n    return a < b\n",
				"a.js": "export const f = (a, b) => a < b\n",
			})
			rule := "id: lt\nlanguage: python\nrule:\n  pattern: $A < $B\nfix: $A <= $B\n"

			matches := match(t, root, []string{rule}, "a.py", "a.js")

			require.Equal(t, []found{{Rule: "lt", File: "a.py", Text: "a < b", Replacement: "a <= b"}}, matches)
		})
	})
}
