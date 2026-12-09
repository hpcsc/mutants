//go:build unit

package typescript_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hpcsc/mutants/internal/language"
	"github.com/hpcsc/mutants/internal/language/typescript"
	"github.com/hpcsc/mutants/internal/operator"
	"github.com/stretchr/testify/require"
)

func newProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for name, content := range files {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return root
}

func newAdapter(root string) language.Adapter {
	return typescript.New(root, typescript.Settings{Workers: 2})
}

func editOf(t *testing.T, root, file, rule, original, replacement string) operator.Edit {
	t.Helper()
	source, err := os.ReadFile(filepath.Join(root, file))
	require.NoError(t, err)
	start := strings.Index(string(source), original)
	require.GreaterOrEqual(t, start, 0, "%q is not in %s", original, file)
	operatorName, _, _ := strings.Cut(rule, "/")
	return operator.Edit{File: file, Operator: operatorName, Rule: rule, Start: start, End: start + len(original), Original: original, Replacement: replacement}
}

func functionsOf(t *testing.T, adapter language.Adapter, root, file string, places ...string) []string {
	t.Helper()
	source, err := os.ReadFile(filepath.Join(root, file))
	require.NoError(t, err)
	var names []string
	for _, place := range places {
		offset := strings.Index(string(source), place)
		require.GreaterOrEqual(t, offset, 0, "%q is not in %s", place, file)
		names = append(names, adapter.Function(file, offset))
	}
	return names
}

func TestAdapter(t *testing.T) {
	t.Run("files", func(t *testing.T) {
		t.Run("takes the TypeScript and JavaScript files of the typescript pack, where indentation does not matter", func(t *testing.T) {
			adapter := typescript.New(t.TempDir(), typescript.Settings{})

			require.Equal(t,
				[]any{"typescript", []string{".ts", ".mts", ".cts", ".tsx", ".js", ".mjs", ".cjs", ".jsx"}, false},
				[]any{adapter.Name(), adapter.Extensions(), adapter.IndentationMatters()})
		})
	})

	t.Run("keep", func(t *testing.T) {
		t.Run("drops an edit whose replacement is the same as the original, and keeps one with another replacement", func(t *testing.T) {
			root := newProject(t, map[string]string{"a.js": "export function f(a) {\n  return a < 1\n}\n"})
			adapter := newAdapter(root)

			require.Equal(t, []bool{false, true}, []bool{
				adapter.Keep(editOf(t, root, "a.js", "CONDITIONALS_BOUNDARY/lt", "a < 1", "a < 1")),
				adapter.Keep(editOf(t, root, "a.js", "CONDITIONALS_BOUNDARY/lt", "a < 1", "a <= 1")),
			})
		})
	})

	t.Run("test file", func(t *testing.T) {
		t.Run("takes the files that the skip rule test-file skips", func(t *testing.T) {
			adapter := typescript.New(t.TempDir(), typescript.Settings{})
			taken := map[string]bool{}
			for _, file := range []string{
				"src/cart.test.ts", "src/cart.spec.jsx", "src/__tests__/cart.ts", "__mocks__/api.js",
				"src/cart.ts", "src/testing.ts", "src/contest.js", "types.d.ts",
			} {
				taken[file] = adapter.TestFile(file)
			}

			require.Equal(t, map[string]bool{
				"src/cart.test.ts": true, "src/cart.spec.jsx": true, "src/__tests__/cart.ts": true, "__mocks__/api.js": true,
				"src/cart.ts": false, "src/testing.ts": false, "src/contest.js": false, "types.d.ts": false,
			}, taken)
		})
	})

	t.Run("function", func(t *testing.T) {
		t.Run("names the declarations that hold the offset, from the outside in, also at the first byte of a declaration", func(t *testing.T) {
			source := `export const LIMIT = 1

export class Cart {
  handle = () => {
    return 7
  }

  total(items: number[]) {
    const add = (a: number, b: number) => a + b
    return items.reduce(add, 2)
  }
}

export function discount(total: number) {
  return total >= 100 ? 10 : 3
}

export const handlers = {
  save() {
    return 4
  },
  load: async () => 5,
}

let compute = function () {
  return 6
}
`
			root := newProject(t, map[string]string{"a.ts": source})

			names := functionsOf(t, newAdapter(root), root, "a.ts", "1", "7", "a + b", "add, 2", "100", "4", "5", "load:", "6")

			require.Equal(t, []string{"LIMIT", "Cart.handle", "Cart.total.add", "Cart.total", "discount", "handlers.save", "handlers.load", "handlers.load", "compute"}, names)
		})

		t.Run("outside a function gives the name of the declaration that holds the offset, and nothing when no declaration holds it or when a declaration takes values apart", func(t *testing.T) {
			source := "export const config = { limit: 1 }\n\nif (process.env.CI) {\n  setLimit(2)\n}\n\nexport default function () {\n  return 3\n}\n\n" +
				"export const { retries = 4 } = config\nexport const [first = 5] = list\n"
			root := newProject(t, map[string]string{"a.js": source})

			names := functionsOf(t, newAdapter(root), root, "a.js", "1", "2", "3", "4", "5")

			require.Equal(t, []string{"config", "", "", "", ""}, names)
		})

		t.Run("a value that a const holds in a function keeps the name of the function", func(t *testing.T) {
			source := "export function f(a) {\n  const total = a + 1\n  const parts = { first: a - 2 }\n  return [total, parts]\n}\n"
			root := newProject(t, map[string]string{"a.js": source})

			names := functionsOf(t, newAdapter(root), root, "a.js", "a + 1", "a - 2")

			require.Equal(t, []string{"f", "f"}, names)
		})

		t.Run("no name holds a colon, also the name of a method that is a string or a computed key", func(t *testing.T) {
			source := "export class Route {\n  \"GET:/cart\"() {\n    return 1\n  }\n\n  [Symbol.iterator]() {\n    return 2\n  }\n}\n"
			root := newProject(t, map[string]string{"a.ts": source})

			names := functionsOf(t, newAdapter(root), root, "a.ts", "1", "2")

			require.Equal(t, []string{"Route.GET_/cart", "Route.[Symbol.iterator]"}, names)
		})

		t.Run("the same code gets the same name in a TypeScript, a .tsx and a JavaScript file, also after a change in another function", func(t *testing.T) {
			source := "export function first(a) {\n  return a + 1\n}\n\nexport const second = (b) => b * 2\n"
			changed := "export function first(a) {\n  const doubled = a * 2\n  return doubled + 1\n}\n\nexport const second = (b) => b * 2\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.tsx": source, "a.js": source, "b.js": changed})
			adapter := newAdapter(root)

			var names []string
			for _, file := range []string{"a.ts", "a.tsx", "a.js", "b.js"} {
				names = append(names, functionsOf(t, adapter, root, file, "b * 2")...)
			}

			require.Equal(t, []string{"second", "second", "second", "second"}, names)
		})
	})
}
