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

func editIn(t *testing.T, root, file, rule, context, original, replacement string) operator.Edit {
	t.Helper()
	edit := editOf(t, root, file, rule, context, "")
	edit.Start += strings.Index(context, original)
	edit.End, edit.Original, edit.Replacement = edit.Start+len(original), original, replacement
	return edit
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

	t.Run("keep types", func(t *testing.T) {
		t.Run("keeps the RETURN_EMPTY value that fits the declared return type, also the T of the Promise of an async function", func(t *testing.T) {
			source := "function count(): number {\n  return n\n}\nfunction label(): string {\n  return s\n}\nfunction ok(): boolean {\n  return b\n}\n" +
				"function items(): number[] {\n  return xs\n}\nfunction names(): ReadonlyArray<string> {\n  return ys\n}\n" +
				"function table(): Record<string, number> {\n  return d\n}\nfunction maybe(): number | undefined {\n  return m\n}\n" +
				"function nullable(): string | null {\n  return nl\n}\nfunction cart(): Cart {\n  return c\n}\nfunction plain() {\n  return p\n}\n" +
				"async function total(): Promise<number> {\n  return t\n}\nconst lines = async (): Promise<string[]> => {\n  return it\n}\n" +
				"function later(): Promise<number> {\n  return pr\n}\nfunction anything(): unknown {\n  return u\n}\n" +
				"function list(): Array<string> {\n  return l\n}\nfunction grouped(): Array<number | string> {\n  return g\n}\n" +
				"function mixed(): (number | string)[] {\n  return x\n}\nfunction either(): string | number {\n  return e\n}\n" +
				"function first(): undefined | number {\n  return f\n}\nfunction tight(): number|null {\n  return ti\n}\n" +
				"function leading():\n  | number {\n  return le\n}\nfunction factory(): () => number | undefined {\n  return fa\n}\n" +
				"function hook(): (() => void) | undefined {\n  return h\n}\nfunction limits(): Record<string, number | null> {\n  return li\n}\n" +
				"async function pending() {\n  return q\n}\nfunction optional(): Array<number> | undefined {\n  return o\n}\n"
			root := newProject(t, map[string]string{"a.ts": source})
			adapter := newAdapter(root)
			kept := map[string]string{}
			for _, original := range []string{
				"n", "s", "b", "xs", "ys", "d", "m", "nl", "c", "p", "t", "it", "pr", "u",
				"l", "g", "x", "e", "f", "ti", "le", "fa", "h", "li", "q", "o",
			} {
				for _, empty := range []string{"undefined", "null", "0", `""`, "false", "[]", "{}"} {
					if adapter.Keep(editIn(t, root, "a.ts", "RETURN_EMPTY/x", "return "+original+"\n", original, empty)) {
						kept[original] = empty
					}
				}
			}

			require.Equal(t, map[string]string{
				"n": "0", "s": `""`, "b": "false", "xs": "[]", "ys": "[]", "d": "{}", "m": "undefined", "nl": "null", "t": "0", "it": "[]", "u": "undefined",
				"l": "[]", "g": "[]", "x": "[]", "f": "undefined", "ti": "null", "le": "0", "h": "undefined", "li": "{}", "o": "undefined",
			}, kept)
		})

		t.Run("keeps only undefined for RETURN_EMPTY in a JavaScript file", func(t *testing.T) {
			root := newProject(t, map[string]string{"a.js": "export function count() {\n  return n\n}\n"})
			adapter := newAdapter(root)
			var kept []string
			for _, empty := range []string{"undefined", "null", "0", `""`, "false", "[]", "{}"} {
				if adapter.Keep(editIn(t, root, "a.js", "RETURN_EMPTY/x", "return n\n", "n", empty)) {
					kept = append(kept, empty)
				}
			}

			require.Equal(t, []string{"undefined"}, kept)
		})

		t.Run("keeps a RETURN_TRUE of a value that is not a condition only in a function that returns boolean, or a Promise of boolean when it is async", func(t *testing.T) {
			source := "function ok(): boolean {\n  return check(a)\n}\nasync function ready(): Promise<boolean> {\n  return poll(a)\n}\n" +
				"function count(): number {\n  return size(a)\n}\nfunction plain() {\n  return last(a)\n}\nfunction less(): number {\n  return a < 1\n}\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.js": "export function ok() {\n  return check(a)\n}\n"})
			adapter := newAdapter(root)

			require.Equal(t, []bool{true, true, false, false, true, false}, []bool{
				adapter.Keep(editOf(t, root, "a.ts", "RETURN_TRUE/annotated", "check(a)", "true")),
				adapter.Keep(editOf(t, root, "a.ts", "RETURN_TRUE/annotated", "poll(a)", "true")),
				adapter.Keep(editOf(t, root, "a.ts", "RETURN_TRUE/annotated", "size(a)", "true")),
				adapter.Keep(editOf(t, root, "a.ts", "RETURN_TRUE/annotated", "last(a)", "true")),
				adapter.Keep(editOf(t, root, "a.ts", "RETURN_TRUE/condition", "a < 1", "true")),
				adapter.Keep(editOf(t, root, "a.js", "RETURN_TRUE/annotated", "check(a)", "true")),
			})
		})

		t.Run("keeps an ERROR_REMOVE in a TypeScript file only in a function that can return undefined, and each one in a JavaScript file", func(t *testing.T) {
			source := "function save(): void {\n  throw new Error(\"save\")\n}\nasync function load(): Promise<void> {\n  throw new Error(\"load\")\n}\n" +
				"function find(): string | undefined {\n  throw new Error(\"find\")\n}\nfunction count(): number {\n  throw new Error(\"count\")\n}\n" +
				"function plain() {\n  throw new Error(\"plain\")\n}\nfunction fail(): never {\n  throw new Error(\"fail\")\n}\n" +
				"function size(): number {\n  const log = (): void => {}\n  log()\n  throw new Error(\"size\")\n}\n" +
				"function wrap(): number {\n  const run = async (): Promise<void> => {\n    throw new Error(\"wrap\")\n  }\n  void run()\n  return 1\n}\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.js": "export function count() {\n  throw new Error(\"count\")\n}\n"})
			adapter := newAdapter(root)
			var kept []string
			for _, name := range []string{"save", "load", "find", "count", "plain", "fail", "size", "wrap"} {
				if adapter.Keep(editOf(t, root, "a.ts", "ERROR_REMOVE", `throw new Error("`+name+`")`, "return")) {
					kept = append(kept, name)
				}
			}

			require.Equal(t, []string{"save", "load", "find", "wrap"}, kept)
			require.True(t, adapter.Keep(editOf(t, root, "a.js", "ERROR_REMOVE", `throw new Error("count")`, "return")))
		})

		t.Run("drops each NAMED_VALUE_REMOVE and ARGUMENT_EMPTY in a TypeScript file, and keeps them in a JavaScript file", func(t *testing.T) {
			source := "export const f = (a) => g(a.id, { paid: a.paid, owed: a.owed })\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.js": source})
			adapter := newAdapter(root)

			require.Equal(t, []bool{false, false, true, true}, []bool{
				adapter.Keep(editOf(t, root, "a.ts", "NAMED_VALUE_REMOVE", "paid: a.paid,", "")),
				adapter.Keep(editOf(t, root, "a.ts", "ARGUMENT_EMPTY", "a.id", "undefined")),
				adapter.Keep(editOf(t, root, "a.js", "NAMED_VALUE_REMOVE", "paid: a.paid,", "")),
				adapter.Keep(editOf(t, root, "a.js", "ARGUMENT_EMPTY", "a.id", "undefined")),
			})
		})

		t.Run("keeps a NAMED_VALUE_SWAP in a TypeScript file only between two literals of one kind, and each one in a JavaScript file", func(t *testing.T) {
			source := "export const numbers = { a: 1, b: 2 }\nexport const mixed = { c: 3, d: \"four\" }\nexport const names = { e: x, f: y }\n" +
				"export const texts = { g: \"g\", h: `h` }\nexport const flags = { i: true, j: false }\nexport const sizes = { k: 1n, l: 2 }\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.js": source})
			adapter := newAdapter(root)
			swap := func(file, first, between, second string) bool {
				return adapter.Keep(editOf(t, root, file, "NAMED_VALUE_SWAP", first+between+second, second+between+first))
			}

			require.Equal(t, []bool{true, false, false, true, true, false, true}, []bool{
				swap("a.ts", "1", ", b: ", "2"),
				swap("a.ts", "3", ", d: ", "\"four\""),
				swap("a.ts", "x", ", f: ", "y"),
				swap("a.ts", "\"g\"", ", h: ", "`h`"),
				swap("a.ts", "true", ", j: ", "false"),
				swap("a.ts", "1n", ", l: ", "2"),
				swap("a.js", "3", ", d: ", "\"four\""),
			})
		})

		t.Run("keeps an INVERT_LOGICAL and an EXPRESSION_REMOVE in a TypeScript file only where the value is a condition, and each one in a JavaScript file", func(t *testing.T) {
			source := "export function f(a, b, c, d, e, h) {\n  if (a && b) {\n    g()\n  }\n  while (!(c || d)) {\n    g()\n  }\n" +
				"  const both = e > 1 && h < 2\n  const label = h || \"none\"\n  return a ? (b && c) : d\n}\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.js": source})
			adapter := newAdapter(root)
			var kept []string
			for _, file := range []string{"a.ts", "a.js"} {
				for _, logical := range []string{"a && b", "c || d", "e > 1 && h < 2", "h || \"none\"", "b && c"} {
					inverted := strings.NewReplacer("&&", "||", "||", "&&").Replace(logical)
					if adapter.Keep(editOf(t, root, file, "INVERT_LOGICAL/x", logical, inverted)) {
						kept = append(kept, file+" "+logical)
					}
				}
			}

			require.Equal(t, []string{
				"a.ts a && b", "a.ts c || d", "a.ts e > 1 && h < 2",
				"a.js a && b", "a.js c || d", "a.js e > 1 && h < 2", "a.js h || \"none\"", "a.js b && c",
			}, kept)
			require.Equal(t, []bool{true, false}, []bool{
				adapter.Keep(editOf(t, root, "a.ts", "EXPRESSION_REMOVE/and-right", "a && b", "a && true")),
				adapter.Keep(editOf(t, root, "a.ts", "EXPRESSION_REMOVE/or-right", "h || \"none\"", "h || false")),
			})
		})
		t.Run("keeps a BRANCH_IF, a BRANCH_ELSE and a BRANCH_CASE in a TypeScript file only when the function still ends with a return without it, or can return undefined", func(t *testing.T) {
			source := "function rank(p: number): number {\n  switch (p) {\n    case 0:\n      g()\n      return -1\n    default:\n      return p\n  }\n}\n" +
				"function pick(a: boolean): number {\n  if (a) {\n    return 1\n  } else {\n    throw new Error('none')\n  }\n}\n" +
				"function early(a: boolean): number {\n  if (a) {\n    return 3\n  }\n  return 4\n}\n" +
				"function maybe(a: boolean): number | undefined {\n  if (a) {\n    return 5\n  } else {\n    return 6\n  }\n}\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.js": strings.NewReplacer(": number | undefined", "", ": number", "", ": boolean", "").Replace(source)})
			adapter := newAdapter(root)
			var kept []string
			for _, file := range []string{"a.ts", "a.js"} {
				for _, branch := range []struct{ rule, original string }{
					{"BRANCH_CASE/case", "g()\n      return -1"}, {"BRANCH_CASE/default", "return p"}, {"BRANCH_IF", "return 1"},
					{"BRANCH_ELSE", "throw new Error('none')"}, {"BRANCH_IF", "return 3"}, {"BRANCH_IF", "return 5"}, {"BRANCH_ELSE", "return 6"},
				} {
					if adapter.Keep(editOf(t, root, file, branch.rule, branch.original, "")) {
						kept = append(kept, file+" "+strings.ReplaceAll(branch.original, "\n      ", " "))
					}
				}
			}

			require.Equal(t, []string{
				"a.ts return 3", "a.ts return 5", "a.ts return 6",
				"a.js g() return -1", "a.js return p", "a.js return 1", "a.js throw new Error('none')", "a.js return 3", "a.js return 5", "a.js return 6",
			}, kept)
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
