//go:build unit

package typescript_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hpcsc/mutants/internal/diff"
	"github.com/hpcsc/mutants/internal/language"
	"github.com/hpcsc/mutants/internal/language/typescript"
	"github.com/hpcsc/mutants/internal/mutant"
	"github.com/hpcsc/mutants/internal/operator"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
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

const discountSource = "export function discount(total: number): number {\n  if (total >= 100) {\n    return 10\n  }\n  return 0\n}\n"

// countedTest appends the folder of the run to the file that MUTANTS_TEST_COUNTER names, so that a test can count
// the runs of each project.
const countedTest = `import { appendFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { discount } from '../src/discount'

test('gives 10 from 100', () => {
  appendFileSync(process.env.MUTANTS_TEST_COUNTER as string, process.cwd() + '\n')
  expect(discount(150)).toBe(10)
})
`

// unrelatedTest is larger than the other test files, so that vitest runs it first.
var unrelatedTest = "import { expect, test } from 'vitest'\n\n" + strings.Repeat("// a test that imports no file of the project\n", 40) +
	"test('adds', () => {\n  expect(1 + 1).toBe(2)\n})\n"

// jestUnrelatedTest is larger than the other test files, so that jest runs it first.
var jestUnrelatedTest = strings.Repeat("// a test that imports no file of the project\n", 40) + "test('adds', () => {\n  expect(1 + 1).toBe(2)\n})\n"

const vitestManifest = "{\"private\": true, \"type\": \"module\", \"devDependencies\": {\"vitest\": \"" + vitestVersion + "\"}}\n"

// vitestProject adds the files of a vitest project with tests in folder, and links its node_modules to the one
// install of the tests.
func vitestProject(t *testing.T, root, folder string, extra map[string]string) {
	t.Helper()
	vitestProjectWith(t, root, folder, vitestModules, extra)
}

func vitestProjectWith(t *testing.T, root, folder, modules string, extra map[string]string) {
	t.Helper()
	nodeProject(t, root, folder, modules, map[string]string{
		"package.json":          vitestManifest,
		"src/discount.ts":       discountSource,
		"test/discount.test.ts": countedTest,
	}, extra)
}

const jestTypeScriptConfig = "{\"compilerOptions\": {\"esModuleInterop\": true, \"isolatedModules\": true}}\n"

const jestManifest = "{\"private\": true, \"devDependencies\": {\"jest\": \"" + jestVersion + "\"}, \"jest\": {\"preset\": \"ts-jest\"}}\n"

const jestCountedTest = `import { appendFileSync } from 'node:fs'
import { discount } from '../src/discount'

test('gives 10 from 100', () => {
  appendFileSync(process.env.MUTANTS_TEST_COUNTER as string, process.cwd() + '\n')
  expect(discount(150)).toBe(10)
})
`

// jestProject adds the files of a jest project whose tests ts-jest transforms, and links its node_modules to the one
// install of the tests.
func jestProject(t *testing.T, root, folder string, extra map[string]string) {
	t.Helper()
	nodeProject(t, root, folder, jestModules, map[string]string{
		"package.json":          jestManifest,
		"tsconfig.json":         jestTypeScriptConfig,
		"src/discount.ts":       discountSource,
		"test/discount.test.ts": jestCountedTest,
	}, extra)
}

// commonJS gives the extra files of a jest project in JavaScript with the manifest, whose files babel-jest transforms
// when its config has no transform.
func commonJS(manifest string) map[string]string {
	return map[string]string{
		"package.json":          manifest,
		"src/discount.ts":       "",
		"test/discount.test.ts": "",
		"src/discount.js":       "function discount(total) {\n  if (total >= 100) {\n    return 10\n  }\n  return 0\n}\n\nmodule.exports = { discount }\n",
		"test/discount.test.js": "const { appendFileSync } = require('node:fs')\nconst { discount } = require('../src/discount')\n\ntest('gives 10 from 100', () => {\n  appendFileSync(process.env.MUTANTS_TEST_COUNTER, process.cwd() + '\\n')\n  expect(discount(150)).toBe(10)\n})\n",
	}
}

// nodeProject writes the files into folder, with each extra file in place of a file of the same name, and links the
// node_modules of folder to modules. An extra file with no content is not written.
func nodeProject(t *testing.T, root, folder, modules string, files, extra map[string]string) {
	t.Helper()
	files = maps.Clone(files)
	for name, content := range extra {
		files[name] = content
	}
	for name, content := range files {
		path := filepath.Join(root, folder, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		if content != "" {
			require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
		}
	}
	require.NoError(t, os.Symlink(modules, filepath.Join(root, folder, "node_modules")))
}

// slots holds one value for each scenario that runs, so that at most 2 scenarios start node processes at once, also
// when mutants runs the tests of 4 mutants at the same time.
var slots = make(chan struct{}, 2)

// parallel runs the scenario at the same time as other scenarios that call it.
func parallel(t *testing.T) {
	t.Helper()
	t.Parallel()
	slots <- struct{}{}
	t.Cleanup(func() { <-slots })
}

// runsOf gives the folder of each run of a counted test under root, from the file that MUTANTS_TEST_COUNTER names
// for all scenarios.
func runsOf(t *testing.T, root string) []string {
	t.Helper()
	content, err := os.ReadFile(os.Getenv("MUTANTS_TEST_COUNTER"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	require.NoError(t, err)
	var runs []string
	for _, run := range strings.Fields(string(content)) {
		if strings.HasPrefix(run, root+string(filepath.Separator)) {
			runs = append(runs, run)
		}
	}
	slices.Sort(runs)
	return runs
}

func mutantIn(file, function string) mutant.Mutant {
	return mutant.Mutant{ID: mutant.ID{File: file, Function: function, Operator: "TEST", Number: 1}, File: file, Language: "typescript", Line: 2, Operator: "TEST"}
}

// filesOf gives each file under the folder with its size and its time of change, and follows a node_modules link.
func filesOf(t *testing.T, folder string) map[string]string {
	t.Helper()
	files := map[string]string{}
	var walk func(string)
	walk = func(dir string) {
		require.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			require.NoError(t, err)
			if entry.Type()&fs.ModeSymlink != 0 {
				target, err := filepath.EvalSymlinks(path)
				require.NoError(t, err)
				walk(target)
				return nil
			}
			info, err := entry.Info()
			require.NoError(t, err)
			files[path] = fmt.Sprintf("%d %s", info.Size(), info.ModTime())
			return nil
		}))
	}
	walk(folder)
	return files
}

func mutantOf(t *testing.T, root, file, original, replacement string) mutant.Mutant {
	t.Helper()
	edit := editOf(t, root, file, "TEST", original, replacement)
	source, err := os.ReadFile(filepath.Join(root, file))
	require.NoError(t, err)
	before := string(source[:edit.Start])
	return mutant.Mutant{
		ID:          mutant.ID{File: file, Function: "f", Operator: "TEST", Number: edit.Start},
		File:        file,
		Language:    "typescript",
		Line:        strings.Count(before, "\n") + 1,
		Column:      edit.Start - strings.LastIndex(before, "\n"),
		Start:       edit.Start,
		End:         edit.End,
		Operator:    "TEST",
		Original:    original,
		Replacement: replacement,
	}
}

func verdictOf(t *testing.T, adapter language.Adapter, m mutant.Mutant) mutant.Verdict {
	t.Helper()
	_, err := adapter.Uncovered(context.Background(), []mutant.Mutant{m}, diff.Lines{})
	require.NoError(t, err)
	verdict, err := adapter.Runner().Run(context.Background(), m)
	require.NoError(t, err)
	return verdict
}

// fakeFramework runs the real framework of modules the first time, for the run with the real code, and runs the
// script after it. The project then finds its packages in the node_modules of a folder above it.
func fakeFramework(t *testing.T, root, folder, name, modules, after string) {
	t.Helper()
	called := filepath.Join(t.TempDir(), "called")
	script := "#!/bin/sh\nif [ -f " + called + " ]; then\n" + after + "\nfi\ntouch " + called + "\nexec " + filepath.Join(modules, ".bin", name) + " \"$@\"\n"
	require.NoError(t, os.Remove(filepath.Join(root, folder, "node_modules")))
	require.NoError(t, os.MkdirAll(filepath.Join(root, folder, "node_modules/.bin"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, folder, "node_modules/.bin", name), []byte(script), 0o755))
}

// geometrySource puts statements on one line, a statement on two lines, and a parameter that only its function holds,
// for the test of geometryTest. The last function runs, so that the parameter gets NOT COVERED only when the block of
// a function starts at its name.
const geometrySource = `export function long(a: boolean): number {
  const total =
    a ? 3 : 4
  return total
}

export function later(xs: number[]): number {
  return xs.map((x) => x + 5).length * 9
}

export function fallback(n: number = 6): number {
  return n
}

export function never(): number {
  return 7 +
    8
}

export function pick(a: boolean): number { if (a) { return 1 } return 2 }
`

const hooksSource = "export function size(): number {\n  return 4\n}\n\nexport function reset(): void {}\n"

const geometryTest = `import { expect, test } from 'vitest'
import { later, long, pick } from '../src/geometry'
import { reset } from '../src/hooks'

test('geometry', () => {
  reset()
  expect(pick(true)).toBe(1)
  expect(long(true)).toBe(3)
  expect(later([])).toBe(0)
})
`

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

		t.Run("keeps the RETURN_EMPTY value that fits the declared return type, also the T of the Promise of an async function or an async method", func(t *testing.T) {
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
				"async function pending() {\n  return q\n}\nfunction optional(): Array<number> | undefined {\n  return o\n}\n" +
				"class Shop {\n  async amount(): Promise<number> {\n    return am\n  }\n  public async ready(): Promise<boolean> {\n    return ar\n  }\n}\n"
			root := newProject(t, map[string]string{"a.ts": source})
			adapter := newAdapter(root)
			kept := map[string]string{}
			for _, original := range []string{
				"n", "s", "b", "xs", "ys", "d", "m", "nl", "c", "p", "t", "it", "pr", "u",
				"l", "g", "x", "e", "f", "ti", "le", "fa", "h", "li", "q", "o", "am", "ar",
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
				"am": "0", "ar": "false",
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

		t.Run("keeps an INVERT_LOGICAL and an EXPRESSION_REMOVE in a TypeScript file only where the value is a condition, also inside another && or || of a condition, and each one in a JavaScript file", func(t *testing.T) {
			source := "export function f(a, b, c, d, e, h) {\n  if (a && b) {\n    g()\n  }\n  while (!(c || d)) {\n    g()\n  }\n  if (d && e || h) {\n    g()\n  }\n" +
				"  const both = e > 1 && h < 2\n  const label = h || \"none\"\n  return a ? (b && c) : d\n}\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.js": source})
			adapter := newAdapter(root)
			var kept []string
			for _, file := range []string{"a.ts", "a.js"} {
				for _, logical := range []string{"a && b", "c || d", "d && e", "e > 1 && h < 2", "h || \"none\"", "b && c"} {
					inverted := strings.NewReplacer("&&", "||", "||", "&&").Replace(logical)
					if adapter.Keep(editOf(t, root, file, "INVERT_LOGICAL/x", logical, inverted)) {
						kept = append(kept, file+" "+logical)
					}
				}
			}

			require.Equal(t, []string{
				"a.ts a && b", "a.ts c || d", "a.ts d && e", "a.ts e > 1 && h < 2",
				"a.js a && b", "a.js c || d", "a.js d && e", "a.js e > 1 && h < 2", "a.js h || \"none\"", "a.js b && c",
			}, kept)
			require.Equal(t, []bool{true, false}, []bool{
				adapter.Keep(editOf(t, root, "a.ts", "EXPRESSION_REMOVE/and-right", "a && b", "a && true")),
				adapter.Keep(editOf(t, root, "a.ts", "EXPRESSION_REMOVE/or-right", "h || \"none\"", "h || false")),
			})
		})
		t.Run("keeps a BRANCH_IF, a BRANCH_ELSE and a BRANCH_CASE in a TypeScript file only when the function does not end with the branch, also in a braced case, a nested if, an else-if chain or with a comment after the return, or the branch does not end with a return or a throw, or the function can return undefined", func(t *testing.T) {
			source := "function rank(p: number): number {\n  switch (p) {\n    case 0:\n      g()\n      return -1\n    default:\n      return p\n  }\n}\n" +
				"function pick(a: boolean): number {\n  if (a) {\n    return 1\n  } else {\n    throw new Error('none')\n  }\n}\n" +
				"function early(a: boolean): number {\n  if (a) {\n    return 3\n  }\n  return 4\n}\n" +
				"function maybe(a: boolean): number | undefined {\n  if (a) {\n    return 5\n  } else {\n    return 6\n  }\n}\n" +
				"function braced(k: string): number {\n  switch (k) {\n    case 'a': {\n      return 7\n    }\n    default:\n      return 8\n  }\n}\n" +
				"function nested(a: boolean, b: boolean): number {\n  if (a) {\n    if (b) {\n      return 9\n    } else {\n      return 10\n    }\n  } else {\n    return 11\n  }\n}\n" +
				"function chain(a: boolean, b: boolean): number {\n  if (a) {\n    return 12\n  } else if (b) {\n    return 13\n  } else {\n    return 14\n  }\n}\n" +
				"function step(p: number): number {\n  switch (p) {\n    case 0:\n      return 15\n  }\n  if (p > 1) {\n    j()\n  } else {\n    return 16\n  }\n  return p\n}\n" +
				"function log(a: boolean) {\n  g()\n  if (a) {\n    h()\n  }\n}\n" +
				"function noted(a: boolean): number {\n  if (a) {\n    return 17\n  } else {\n    return 18\n    // the last\n  }\n}\n"
			root := newProject(t, map[string]string{"a.ts": source, "a.js": strings.NewReplacer(": number | undefined", "", ": number", "", ": boolean", "", ": string", "").Replace(source)})
			adapter := newAdapter(root)
			var kept []string
			for _, file := range []string{"a.ts", "a.js"} {
				for _, branch := range []struct{ rule, original string }{
					{"BRANCH_CASE/case", "g()\n      return -1"}, {"BRANCH_CASE/default", "return p"}, {"BRANCH_IF", "return 1"},
					{"BRANCH_ELSE", "throw new Error('none')"}, {"BRANCH_IF", "return 3"}, {"BRANCH_IF", "return 5"}, {"BRANCH_ELSE", "return 6"},
					{"BRANCH_CASE/case", "{\n      return 7\n    }"}, {"BRANCH_IF", "return 9"}, {"BRANCH_ELSE", "return 10"},
					{"BRANCH_IF", "return 13"}, {"BRANCH_ELSE", "return 14"}, {"BRANCH_CASE/case", "return 15"}, {"BRANCH_IF", "j()"},
					{"BRANCH_ELSE", "return 16"}, {"BRANCH_IF", "h()"}, {"BRANCH_IF", "if (b) {\n      return 9\n    } else {\n      return 10\n    }"},
					{"BRANCH_ELSE", "return 18\n    // the last"},
				} {
					if adapter.Keep(editOf(t, root, file, branch.rule, branch.original, "")) {
						kept = append(kept, file+" "+strings.Join(strings.Fields(branch.original), " "))
					}
				}
			}

			require.Equal(t, []string{
				"a.ts return 3", "a.ts return 5", "a.ts return 6", "a.ts return 15", "a.ts j()", "a.ts return 16", "a.ts h()",
				"a.js g() return -1", "a.js return p", "a.js return 1", "a.js throw new Error('none')", "a.js return 3", "a.js return 5", "a.js return 6",
				"a.js { return 7 }", "a.js return 9", "a.js return 10", "a.js return 13", "a.js return 14", "a.js return 15", "a.js j()",
				"a.js return 16", "a.js h()", "a.js if (b) { return 9 } else { return 10 }", "a.js return 18 // the last",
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

	t.Run("uncovered", func(t *testing.T) {
		t.Run("a mutant after characters outside the Basic Multilingual Plane on its line is decided by the statement that holds it", func(t *testing.T) {
			parallel(t)
			sizeTest := "import { expect, test } from 'vitest'\nimport { size } from '../src/size'\n\ntest('size', () => {\n  expect(size(true)).toBe(1)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{
				"src/size.ts":       "export function size(on: boolean): number { const t = \"😀😀😀😀😀😀😀😀😀😀😀😀\"; if (on) { return 1 } return t.length }\n",
				"test/size.test.ts": sizeTest,
			})
			never := mutantOf(t, root, "shop/src/size.ts", "t.length", "t.length + 1")

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantOf(t, root, "shop/src/size.ts", "return 1", "return 2"), never}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{never.ID: ""}, uncovered)
		})

		t.Run("a jest project whose tests leave a timer open gets its coverage and the verdicts of its mutants", func(t *testing.T) {
			parallel(t)
			timerTest := "import { discount } from '../src/discount'\n\ntest('gives 10 from 100', () => {\n  setInterval(() => {}, 1000)\n  expect(discount(150)).toBe(10)\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"test/discount.test.ts": timerTest})
			adapter := newAdapter(root)
			m := mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11")
			ended, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()

			uncovered, err := adapter.Uncovered(ended, []mutant.Mutant{m}, diff.Lines{})
			require.NoError(t, err)
			verdict, err := adapter.Runner().Run(ended, m)
			require.NoError(t, err)

			require.Empty(t, uncovered)
			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > gives 10 from 100", TestFile: "shop/test/discount.test.ts"}, verdict)
		})

		t.Run("a coverage run that writes no coverage, a coverage that is not JSON, or a list of unmeasured files that cannot be read, returns an error that names the project", func(t *testing.T) {
			parallel(t)
			results := `{"testResults":[{"name":"t","status":"passed","assertionResults":[{"fullName":"t","status":"passed"}]}]}`
			coverageFile := `mkdir -p "$coverage" && printf '{}' > "$coverage/coverage-final.json"`
			root := newProject(t, nil)
			for folder, coverage := range map[string]string{
				"missing":    ":",
				"broken":     `mkdir -p "$coverage" && printf 'not json' > "$coverage/coverage-final.json"`,
				"unreadable": coverageFile + ` && printf 'not json' > "$(dirname "$coverage")/unmeasured.json"`,
				"folder":     coverageFile + ` && mkdir "$(dirname "$coverage")/unmeasured.json"`,
			} {
				jestProject(t, root, folder, nil)
				script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do\n  case \"$1\" in\n    --config) coverage=\"$(dirname \"$2\")/coverage\" ;;\n" +
					"    --outputFile) printf '%s' '" + results + "' > \"$2\" ;;\n  esac\n  shift\ndone\n" + coverage + "\n"
				require.NoError(t, os.Remove(filepath.Join(root, folder, "node_modules")))
				require.NoError(t, os.MkdirAll(filepath.Join(root, folder, "node_modules/.bin"), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(root, folder, "node_modules/.bin/jest"), []byte(script), 0o755))
			}

			var errs []string
			for _, folder := range []string{"missing", "broken", "unreadable", "folder"} {
				_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn(folder+"/src/discount.ts", "discount")}, diff.Lines{})
				require.Error(t, err)
				errs = append(errs, strings.SplitN(err.Error(), ":", 2)[0])
			}

			require.Equal(t, []string{
				"read the coverage of the jest project in missing", "read the coverage of the jest project in broken",
				"read the coverage of the jest project in unreadable", "read the coverage of the jest project in folder",
			}, errs)
		})

		t.Run("the coverage covers a changed file that the coverage config of the project leaves out, with vitest and with jest", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "web", map[string]string{"vitest.config.ts": "export default { test: { coverage: { exclude: ['src/**'] } } }\n"})
			jestProject(t, root, "api", map[string]string{"package.json": "{\"private\": true, \"jest\": {\"preset\": \"ts-jest\", \"coveragePathIgnorePatterns\": [\"/src/\"]}}\n"})
			web := mutantOf(t, root, "web/src/discount.ts", "return 0", "return 1")
			api := mutantOf(t, root, "api/src/discount.ts", "return 0", "return 1")
			mutants := []mutant.Mutant{web, mutantOf(t, root, "web/src/discount.ts", "return 10", "return 11"), api, mutantOf(t, root, "api/src/discount.ts", "return 10", "return 11")}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{web.ID: "", api.ID: ""}, uncovered)
		})

		t.Run("a mutant of a file that is gone returns the error of its read", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/gone.ts", "gone")}, diff.Lines{})

			require.True(t, errors.Is(err, fs.ErrNotExist), "%v", err)
		})

		t.Run("runs the coverage also when the settings give no workers", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)
			skipped := mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1")

			uncovered, err := typescript.New(root, typescript.Settings{}).Uncovered(context.Background(), []mutant.Mutant{skipped}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{skipped.ID: ""}, uncovered)
		})

		t.Run("a temp folder that cannot be made returns its error, and the run writes no file into the project or into the working folder", func(t *testing.T) {
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)
			before := filesOf(t, root)
			working := t.TempDir()
			t.Chdir(working)
			t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.True(t, errors.Is(err, fs.ErrNotExist), "%v", err)
			require.Equal(t, before, filesOf(t, root))
			require.Equal(t, map[string]string{working: filesOf(t, working)[working]}, filesOf(t, working))
		})

		t.Run("a mutant of a file that gets shorter or changes its text during the coverage run gets no NOT COVERED, and INFRA ERROR from the run", func(t *testing.T) {
			parallel(t)
			results := `{"testResults":[{"name":"t","status":"passed","assertionResults":[{"fullName":"t","status":"passed"}]}]}`
			long := strings.Repeat("// a comment that makes the file longer than the 512 bytes that a read takes at least\n", 8) + discountSource
			root := newProject(t, nil)
			var mutants []mutant.Mutant
			for folder, after := range map[string]string{"cut": "export {}\n", "edited": strings.Replace(long, "return 0", "return 9", 1)} {
				jestProject(t, root, folder, map[string]string{"src/discount.ts": long})
				changed := filepath.Join(t.TempDir(), "discount.ts")
				require.NoError(t, os.WriteFile(changed, []byte(after), 0o644))
				script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do\n  case \"$1\" in\n    --config) coverage=\"$(dirname \"$2\")/coverage\" ;;\n" +
					"    --outputFile) printf '%s' '" + results + "' > \"$2\" ;;\n  esac\n  shift\ndone\n" +
					"mkdir -p \"$coverage\" && printf '{}' > \"$coverage/coverage-final.json\"\ncp '" + changed + "' '" + filepath.Join(root, folder, "src/discount.ts") + "'\n"
				require.NoError(t, os.Remove(filepath.Join(root, folder, "node_modules")))
				require.NoError(t, os.MkdirAll(filepath.Join(root, folder, "node_modules/.bin"), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(root, folder, "node_modules/.bin/jest"), []byte(script), 0o755))
				mutants = append(mutants, mutantOf(t, root, folder+"/src/discount.ts", "return 0", "return 1"))
			}
			adapter := newAdapter(root)

			uncovered, err := adapter.Uncovered(context.Background(), mutants, diff.Lines{})
			require.NoError(t, err)
			var statuses []mutant.Status
			for _, m := range mutants {
				verdict, err := adapter.Runner().Run(context.Background(), m)
				require.NoError(t, err)
				statuses = append(statuses, verdict.Status)
			}

			require.Empty(t, uncovered)
			require.Equal(t, []mutant.Status{mutant.InfraError, mutant.InfraError}, statuses)
		})

		t.Run("a mutant at the last byte of a file with no line end is decided by the coverage", func(t *testing.T) {
			parallel(t)
			usedTest := "import { expect, test } from 'vitest'\nimport { used } from '../src/tail'\n\ntest('used', () => {\n  expect(used()).toBe(1)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{
				"src/tail.ts":       "export function used(): number {\n  return 1\n}\n\nexport const unused = (): number => 2",
				"test/tail.test.ts": usedTest,
			})
			last := mutantOf(t, root, "shop/src/tail.ts", "2", "3")

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{last}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{last.ID: ""}, uncovered)
		})

		t.Run("runs the tests of each vitest project one time for all its mutants, in the folder of the project", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)
			vitestProject(t, root, "cart", nil)

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{
				mutantIn("shop/src/discount.ts", "discount"), mutantIn("shop/src/discount.ts", "other"), mutantIn("cart/src/discount.ts", "discount"),
			}, diff.Lines{})

			require.NoError(t, err)
			require.Empty(t, uncovered)
			require.Equal(t, []string{filepath.Join(root, "cart"), filepath.Join(root, "shop")}, runsOf(t, root))
		})

		t.Run("finds vitest in the dependencies or the dev dependencies of a project, in its vitest config, and in Settings.Framework", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "listed", nil)
			vitestProject(t, root, "configured", map[string]string{"package.json": "{\"private\": true}\n", "vitest.config.ts": "export default {}\n"})
			vitestProject(t, root, "plain", map[string]string{"package.json": "{\"private\": true}\n"})
			vitestProject(t, root, "dependency", map[string]string{"package.json": "{\"private\": true, \"dependencies\": {\"vitest\": \"" + vitestVersion + "\"}}\n"})
			mutants := []mutant.Mutant{
				mutantIn("listed/src/discount.ts", "a"), mutantIn("configured/src/discount.ts", "b"), mutantIn("plain/src/discount.ts", "c"), mutantIn("dependency/src/discount.ts", "d"),
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})
			require.NoError(t, err)
			uncoveredWithSetting, err := typescript.New(root, typescript.Settings{Workers: 2, Framework: "vitest"}).Uncovered(context.Background(), mutants, diff.Lines{})
			require.NoError(t, err)

			require.Equal(t, map[mutant.ID]string{mutants[2].ID: "the project in plain uses no test framework that mutants runs: jest or vitest"}, uncovered)
			require.Empty(t, uncoveredWithSetting)
			require.Equal(t, []string{
				filepath.Join(root, "configured"), filepath.Join(root, "configured"), filepath.Join(root, "dependency"), filepath.Join(root, "dependency"),
				filepath.Join(root, "listed"), filepath.Join(root, "listed"), filepath.Join(root, "plain"),
			}, runsOf(t, root))
		})

		t.Run("takes vitest from the node_modules of a folder above the project, up to the root", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "packages/app", nil)
			require.NoError(t, os.Remove(filepath.Join(root, "packages/app/node_modules")))
			require.NoError(t, os.Symlink(vitestModules, filepath.Join(root, "node_modules")))

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("packages/app/src/discount.ts", "discount")}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, []string{filepath.Join(root, "packages/app")}, runsOf(t, root))
		})

		t.Run("a vitest project with no vitest in node_modules returns an error that names the project and tells to install its dependencies", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)
			require.NoError(t, os.Remove(filepath.Join(root, "shop/node_modules")))

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.ErrorContains(t, err, "the vitest project in shop has no vitest in node_modules/.bin: install its dependencies")
		})

		t.Run("a vitest that does not start returns an error that names the project", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)
			require.NoError(t, os.Remove(filepath.Join(root, "shop/node_modules")))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "shop/node_modules/.bin"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "shop/node_modules/.bin/vitest"), []byte("not a program\n"), 0o644))
			require.NoError(t, os.Symlink(vitestModules, filepath.Join(root, "node_modules")))

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.ErrorContains(t, err, "start the tests of the vitest project in shop")
		})

		t.Run("a vitest that writes no test results returns an error with its exit code and its output", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"vitest.config.ts": "if (!process.env.SHOP_SECRET) {\n  throw new Error('the config needs a secret')\n}\nexport default {}\n"})

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.ErrorContains(t, err, "vitest exited with code 1 in the project in shop and wrote no test results")
			require.ErrorContains(t, err, "the config needs a secret")
		})

		t.Run("tests that fail with the real code return TestsFailWithRealCode, with the project and the output of the failure", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"test/broken.test.ts": "import { expect, test } from 'vitest'\n\ntest('broken total', () => {\n  expect(1 + 1).toBe(3)\n})\n"})

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			var failed *language.TestsFailWithRealCode
			require.True(t, errors.As(err, &failed), "%v", err)
			require.Equal(t, "the vitest project in shop", failed.Tests)
			require.Contains(t, failed.Output, "broken total")
		})

		t.Run("an error outside of each test with the real code returns TestsFailWithRealCode", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"test/rejected.test.ts": "import { test } from 'vitest'\n\ntest('starts a job', () => {\n  void Promise.reject(new Error('the job failed'))\n})\n"})

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			var failed *language.TestsFailWithRealCode
			require.True(t, errors.As(err, &failed), "%v", err)
			require.Contains(t, failed.Output, "the job failed")
		})

		t.Run("each mutant of a file in no project, of a project without vitest, or of a project with no test files is NOT COVERED, with the file or the project", func(t *testing.T) {
			parallel(t)
			root := newProject(t, map[string]string{"scripts/build.js": "export const n = 1\n", "lib/package.json": "{\"private\": true}\n", "lib/a.js": "export const n = 1\n"})
			vitestProject(t, root, "web", map[string]string{"test/discount.test.ts": ""})
			mutants := []mutant.Mutant{mutantIn("scripts/build.js", "n"), mutantIn("lib/a.js", "n"), mutantIn("web/src/discount.ts", "discount")}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{
				mutants[0].ID: "no folder above scripts/build.js has a package.json",
				mutants[1].ID: "the project in lib uses no test framework that mutants runs: jest or vitest",
				mutants[2].ID: "the vitest project in web has no tests",
			}, uncovered)
		})

		t.Run("runs the tests with the vitest config of the project, or with its vite config when it has no vitest config", func(t *testing.T) {
			parallel(t)
			aliasTest := "import { expect, test } from 'vitest'\nimport { discount } from '@/discount'\n\ntest('alias', () => {\n  expect(discount(150)).toBe(10)\n})\n"
			setupTest := "import { expect, test } from 'vitest'\n\ntest('setup', () => {\n  expect((globalThis as any).ready).toBe(true)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "aliased", map[string]string{
				"vitest.config.ts":   "import { defineConfig } from 'vitest/config'\nimport { fileURLToPath } from 'node:url'\n\nexport default defineConfig({ resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } } })\n",
				"test/alias.test.ts": aliasTest,
			})
			vitestProject(t, root, "prepared", map[string]string{
				"vite.config.mjs":    "export default { test: { setupFiles: ['./test/setup.ts'] } }\n",
				"test/setup.ts":      "(globalThis as any).ready = true\n",
				"test/setup.test.ts": setupTest,
			})

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("aliased/src/discount.ts", "a"), mutantIn("prepared/src/discount.ts", "b")}, diff.Lines{})

			require.NoError(t, err)
			require.Empty(t, uncovered)
			require.Equal(t, []string{filepath.Join(root, "aliased"), filepath.Join(root, "prepared")}, runsOf(t, root))
		})

		t.Run("a vitest config with more than one project returns an error that says that mutants does not run it", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "projects", map[string]string{"vitest.config.ts": "export default { test: { projects: ['packages/*'] } }\n"})
			vitestProject(t, root, "workspace", map[string]string{"vitest.workspace.ts": "export default ['packages/*']\n"})

			_, projectsErr := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("projects/src/discount.ts", "a")}, diff.Lines{})
			_, workspaceErr := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("workspace/src/discount.ts", "b")}, diff.Lines{})

			require.ErrorContains(t, projectsErr, "the vitest config of the project in projects has more than one project, and mutants does not run it")
			require.ErrorContains(t, workspaceErr, "the vitest project in workspace has vitest.workspace.ts, and mutants does not run a vitest workspace")
		})

		t.Run("a snapshot that the project does not hold fails the tests, and gives no snapshot file", func(t *testing.T) {
			parallel(t)
			snapshotTest := "import { expect, test } from 'vitest'\nimport { discount } from '../src/discount'\n\ntest('snapshot', () => {\n  expect(discount(150)).toMatchSnapshot()\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"test/discount.test.ts": snapshotTest})
			before := filesOf(t, root)

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			var failed *language.TestsFailWithRealCode
			require.True(t, errors.As(err, &failed), "%v", err)
			require.Equal(t, before, filesOf(t, root))
		})

		t.Run("a mutant in a statement that no test runs is NOT COVERED, and a mutant in a statement that a test runs is not, also in a file with glob characters in its name", func(t *testing.T) {
			parallel(t)
			routeTest := "import { expect, test } from 'vitest'\nimport { next } from '../src/routes/[id]'\n\ntest('next', () => {\n  expect(next(1)).toBe(2)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"src/routes/[id].ts": "export const next = (n: number) => n + 1\n", "test/route.test.ts": routeTest})
			skipped := mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1")
			mutants := []mutant.Mutant{
				skipped, mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"), mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total > 100"),
				mutantOf(t, root, "shop/src/routes/[id].ts", "n + 1", "n - 1"),
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{skipped.ID: ""}, uncovered)
		})

		t.Run("a mutant in a function that never ran is NOT COVERED, and a mutant in a function that ran is not", func(t *testing.T) {
			parallel(t)
			totalSource := "export function total(xs: number[]): number {\n  const twice = (n: number) => n * 2\n  const thrice = (n: number) => n * 3\n  return xs.map(thrice).length\n}\n"
			totalTest := "import { expect, test } from 'vitest'\nimport { total } from '../src/total'\n\ntest('total', () => {\n  expect(total([1])).toBe(1)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"src/total.ts": totalSource, "test/total.test.ts": totalTest})
			never := mutantOf(t, root, "shop/src/total.ts", "n * 2", "n / 2")

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{never, mutantOf(t, root, "shop/src/total.ts", "n * 3", "n / 3")}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{never.ID: ""}, uncovered)
		})

		t.Run("each mutant of a changed file whose code no test runs is NOT COVERED, with the file", func(t *testing.T) {
			parallel(t)
			totalTest := "import { expect, test } from 'vitest'\nimport { total } from '../src/total'\n\ntest('total', () => {\n  expect(total([1])).toBe(1)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{
				"src/unused.ts":      "export const limit = 5\n\nexport function cap(n: number): number {\n  return Math.min(n, limit)\n}\n",
				"src/total.ts":       "export function total(xs: number[]): number {\n  return xs.length * 1\n}\n",
				"test/total.test.ts": totalTest,
			})
			mutants := []mutant.Mutant{
				mutantOf(t, root, "shop/src/unused.ts", "5", "6"), mutantOf(t, root, "shop/src/unused.ts", "Math.min", "Math.max"),
				mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"), mutantOf(t, root, "shop/src/total.ts", "* 1", "/ 1"),
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{
				mutants[0].ID: "no test runs the code of shop/src/unused.ts",
				mutants[1].ID: "no test runs the code of shop/src/unused.ts",
			}, uncovered)
		})

		t.Run("decides by the innermost statement that holds the start of a mutant, and by its function when no statement holds it, with each provider", func(t *testing.T) {
			for _, provider := range []struct{ name, modules string }{{"v8", vitestModules}, {"istanbul", vitestIstanbulModules}} {
				t.Run(provider.name, func(t *testing.T) {
					parallel(t)
					root := newProject(t, nil)
					vitestProjectWith(t, root, "shop", provider.modules, map[string]string{
						"src/geometry.ts": geometrySource, "src/hooks.ts": hooksSource, "test/geometry.test.ts": geometryTest,
					})
					second := mutantOf(t, root, "shop/src/geometry.ts", "2 }", "3 }")
					callback := mutantOf(t, root, "shop/src/geometry.ts", "x + 5", "x - 5")
					callbackEnd := mutantOf(t, root, "shop/src/geometry.ts", "5)", "6)")
					parameter := mutantOf(t, root, "shop/src/geometry.ts", "6)", "7)")
					neverStart := mutantOf(t, root, "shop/src/geometry.ts", "7 +", "8 +")
					neverEnd := mutantOf(t, root, "shop/src/geometry.ts", "8\n", "9\n")
					size := mutantOf(t, root, "shop/src/hooks.ts", "4", "5")
					mutants := []mutant.Mutant{
						mutantOf(t, root, "shop/src/geometry.ts", "return 1", "return 0"), second,
						mutantOf(t, root, "shop/src/geometry.ts", "3 : 4", "4 : 4"), callback, callbackEnd,
						mutantOf(t, root, "shop/src/geometry.ts", "9\n", "10\n"), parameter, neverStart, neverEnd, size,
					}

					uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

					require.NoError(t, err)
					require.Equal(t, map[mutant.ID]string{
						second.ID: "", callback.ID: "", callbackEnd.ID: "", parameter.ID: "", neverStart.ID: "", neverEnd.ID: "", size.ID: "",
					}, uncovered)
				})
			}
		})

		t.Run("takes the coverage from @vitest/coverage-istanbul when the project installed it", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProjectWith(t, root, "shop", vitestIstanbulModules, nil)
			skipped := mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1")

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{skipped, mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11")}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{skipped.ID: ""}, uncovered)
		})

		t.Run("a vitest project with no coverage provider returns an error that names both providers and tells to add one", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProjectWith(t, root, "shop", vitestOnlyModules, nil)

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.ErrorContains(t, err, "the vitest project in shop has no @vitest/coverage-v8 or @vitest/coverage-istanbul: add one to its devDependencies")
		})

		t.Run("the coverage keeps the coverage folder of the project and ignores its thresholds, also when its config names that folder", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{
				"vitest.config.ts":             "export default { test: { coverage: { enabled: true, reportsDirectory: './coverage', thresholds: { lines: 100 } } } }\n",
				"coverage/coverage-final.json": "{}\n",
			})
			before := filesOf(t, root)

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11")}, diff.Lines{})

			require.NoError(t, err)
			require.Empty(t, uncovered)
			require.Equal(t, before, filesOf(t, root))
		})

		t.Run("writes no file into the project or into the node_modules that it links", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"vitest.config.ts": "export default { test: { coverage: { enabled: true } } }\n"})
			before := filesOf(t, root)

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, before, filesOf(t, root))
		})

		t.Run("finds jest in the dependencies or the dev dependencies of a project, in the jest key of its package.json, in a jest config file, and in Settings.Framework, and runs its tests one time", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "listed", commonJS("{\"private\": true, \"devDependencies\": {\"jest\": \""+jestVersion+"\"}}\n"))
			jestProject(t, root, "dependency", commonJS("{\"private\": true, \"dependencies\": {\"jest\": \""+jestVersion+"\"}}\n"))
			jestProject(t, root, "keyed", map[string]string{"package.json": "{\"private\": true, \"jest\": {\"preset\": \"ts-jest\"}}\n"})
			jestProject(t, root, "configured", map[string]string{"package.json": "{\"private\": true}\n", "jest.config.ts": "export default { preset: 'ts-jest' }\n"})
			jestProject(t, root, "plain", commonJS("{\"private\": true}\n"))
			mutants := []mutant.Mutant{
				mutantIn("listed/src/discount.js", "a"), mutantIn("listed/src/discount.js", "b"), mutantIn("dependency/src/discount.js", "c"),
				mutantIn("keyed/src/discount.ts", "d"), mutantIn("configured/src/discount.ts", "e"), mutantIn("plain/src/discount.js", "f"),
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})
			require.NoError(t, err)
			uncoveredWithSetting, err := typescript.New(root, typescript.Settings{Workers: 2, Framework: "jest"}).Uncovered(context.Background(), mutants, diff.Lines{})
			require.NoError(t, err)

			require.Equal(t, map[mutant.ID]string{mutants[5].ID: "the project in plain uses no test framework that mutants runs: jest or vitest"}, uncovered)
			require.Empty(t, uncoveredWithSetting)
			require.Equal(t, []string{
				filepath.Join(root, "configured"), filepath.Join(root, "configured"), filepath.Join(root, "dependency"), filepath.Join(root, "dependency"),
				filepath.Join(root, "keyed"), filepath.Join(root, "keyed"), filepath.Join(root, "listed"), filepath.Join(root, "listed"), filepath.Join(root, "plain"),
			}, runsOf(t, root))
		})

		t.Run("reads the jest config with the jest-config of the jest that the project installed, also when the project links only jest, as pnpm does", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", commonJS("{\"private\": true, \"devDependencies\": {\"jest\": \""+jestVersion+"\"}}\n"))
			require.NoError(t, os.Remove(filepath.Join(root, "shop/node_modules")))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "shop/node_modules/.bin"), 0o755))
			require.NoError(t, os.Symlink(filepath.Join(jestModules, "jest"), filepath.Join(root, "shop/node_modules/jest")))
			require.NoError(t, os.Symlink(filepath.Join(jestModules, ".bin/jest"), filepath.Join(root, "shop/node_modules/.bin/jest")))

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantOf(t, root, "shop/src/discount.js", "return 10", "return 11")}, diff.Lines{})

			require.NoError(t, err)
			require.Empty(t, uncovered)
			require.Equal(t, []string{filepath.Join(root, "shop")}, runsOf(t, root))
		})

		t.Run("a project that names both jest and vitest, with no Settings.Framework, returns an error that names the project and typescript.framework", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"jest.config.js": "module.exports = {}\n"})

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.EqualError(t, err, "the project in shop uses jest and vitest: name the framework of its tests with typescript.framework")
		})

		t.Run("takes jest from the node_modules of a folder above the project", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "packages/app", nil)
			require.NoError(t, os.Remove(filepath.Join(root, "packages/app/node_modules")))
			require.NoError(t, os.Symlink(jestModules, filepath.Join(root, "node_modules")))

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("packages/app/src/discount.ts", "discount")}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, []string{filepath.Join(root, "packages/app")}, runsOf(t, root))
		})

		t.Run("a jest project with no jest in node_modules returns an error that names the project and tells to install its dependencies", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", nil)
			require.NoError(t, os.Remove(filepath.Join(root, "shop/node_modules")))

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.ErrorContains(t, err, "the jest project in shop has no jest in node_modules/.bin: install its dependencies")
		})

		t.Run("jest tests that fail with the real code return TestsFailWithRealCode, with the project and the output of the failure", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"test/broken.test.ts": "test('broken total', () => {\n  expect(1 + 1).toBe(3)\n})\n"})

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			var failed *language.TestsFailWithRealCode
			require.True(t, errors.As(err, &failed), "%v", err)
			require.Equal(t, "the jest project in shop", failed.Tests)
			require.Contains(t, failed.Output, "broken total")
		})

		t.Run("each mutant of a jest project with no test files is NOT COVERED, with the project", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "web", map[string]string{"test/discount.test.ts": ""})
			m := mutantIn("web/src/discount.ts", "discount")

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{m}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{m.ID: "the jest project in web has no tests"}, uncovered)
		})

		t.Run("runs the jest tests with the config of the project and the project as rootDir, from the jest key or from a jest config file", func(t *testing.T) {
			parallel(t)
			aliasTest := "import { discount } from '@/discount'\n\ntest('alias', () => {\n  expect(discount(150)).toBe(10)\n})\n"
			setupTest := "test('setup', () => {\n  expect((globalThis as any).ready).toBe(true)\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "aliased", map[string]string{
				"package.json":       "{\"private\": true, \"jest\": {\"preset\": \"ts-jest\", \"moduleNameMapper\": {\"^@/(.*)$\": \"<rootDir>/src/$1\"}}}\n",
				"test/alias.test.ts": aliasTest,
			})
			jestProject(t, root, "prepared", map[string]string{
				"package.json":       "{\"private\": true}\n",
				"jest.config.ts":     "export default { preset: 'ts-jest', setupFiles: ['<rootDir>/test/setup.ts'] }\n",
				"test/setup.ts":      "(globalThis as any).ready = true\n",
				"test/setup.test.ts": setupTest,
			})

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("aliased/src/discount.ts", "a"), mutantIn("prepared/src/discount.ts", "b")}, diff.Lines{})

			require.NoError(t, err)
			require.Empty(t, uncovered)
			require.Equal(t, []string{filepath.Join(root, "aliased"), filepath.Join(root, "prepared")}, runsOf(t, root))
		})

		t.Run("a jest config with more than one project returns an error that says that mutants does not run it", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"package.json": "{\"private\": true, \"jest\": {\"projects\": [\"packages/*\"]}}\n"})

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.ErrorContains(t, err, "the jest config of the project in shop has more than one project, and mutants does not run it")
		})

		t.Run("a jest run writes no cache and no coverage into the project, also when its config names a cache folder and turns coverage on", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"package.json": "{\"private\": true, \"jest\": {\"preset\": \"ts-jest\", \"collectCoverage\": true, \"cacheDirectory\": \"<rootDir>/.jest-cache\"}}\n"})
			before := filesOf(t, root)

			_, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{mutantIn("shop/src/discount.ts", "discount")}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, before, filesOf(t, root))
		})

		t.Run("a mutant of a jest project in a statement that no test runs is NOT COVERED, and a mutant in a statement that a test runs is not, also in a file with glob characters in its name", func(t *testing.T) {
			parallel(t)
			routeTest := "import { next } from '../src/routes/[id]'\n\ntest('next', () => {\n  expect(next(1)).toBe(2)\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"src/routes/[id].ts": "export const next = (n: number) => n + 1\n", "test/route.test.ts": routeTest})
			skipped := mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1")
			mutants := []mutant.Mutant{
				skipped, mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"), mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total > 100"),
				mutantOf(t, root, "shop/src/routes/[id].ts", "n + 1", "n - 1"),
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{skipped.ID: ""}, uncovered)
		})

		t.Run("a mutant of a jest project in a function that never ran is NOT COVERED, and a mutant in a function that ran is not", func(t *testing.T) {
			parallel(t)
			totalSource := "export function total(xs: number[]): number {\n  const twice = (n: number) => n * 2\n  const thrice = (n: number) => n * 3\n  return xs.map(thrice).length\n}\n"
			totalTest := "import { total } from '../src/total'\n\ntest('total', () => {\n  expect(total([1])).toBe(1)\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"src/total.ts": totalSource, "test/total.test.ts": totalTest})
			never := mutantOf(t, root, "shop/src/total.ts", "n * 2", "n / 2")

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{never, mutantOf(t, root, "shop/src/total.ts", "n * 3", "n / 3")}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{never.ID: ""}, uncovered)
		})

		t.Run("each mutant of a changed file of a jest project whose code no test runs is NOT COVERED, with the file", func(t *testing.T) {
			parallel(t)
			totalTest := "import { total } from '../src/total'\n\ntest('total', () => {\n  expect(total([1])).toBe(1)\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{
				"src/unused.ts":      "export const limit = 5\n\nexport function cap(n: number): number {\n  return Math.min(n, limit)\n}\n",
				"src/total.ts":       "export function total(xs: number[]): number {\n  return xs.length * 1\n}\n",
				"test/total.test.ts": totalTest,
			})
			mutants := []mutant.Mutant{
				mutantOf(t, root, "shop/src/unused.ts", "5", "6"), mutantOf(t, root, "shop/src/unused.ts", "Math.min", "Math.max"),
				mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"), mutantOf(t, root, "shop/src/total.ts", "* 1", "/ 1"),
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{
				mutants[0].ID: "no test runs the code of shop/src/unused.ts",
				mutants[1].ID: "no test runs the code of shop/src/unused.ts",
			}, uncovered)
		})

		t.Run("decides a mutant of a jest project by the innermost statement that holds its start, and by its function when no statement holds it", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{
				"src/geometry.ts": geometrySource, "src/hooks.ts": hooksSource,
				"test/geometry.test.ts": strings.Replace(geometryTest, "import { expect, test } from 'vitest'\n", "", 1),
			})
			second := mutantOf(t, root, "shop/src/geometry.ts", "2 }", "3 }")
			callback := mutantOf(t, root, "shop/src/geometry.ts", "x + 5", "x - 5")
			callbackEnd := mutantOf(t, root, "shop/src/geometry.ts", "5)", "6)")
			parameter := mutantOf(t, root, "shop/src/geometry.ts", "6)", "7)")
			neverStart := mutantOf(t, root, "shop/src/geometry.ts", "7 +", "8 +")
			neverEnd := mutantOf(t, root, "shop/src/geometry.ts", "8\n", "9\n")
			size := mutantOf(t, root, "shop/src/hooks.ts", "4", "5")
			mutants := []mutant.Mutant{
				mutantOf(t, root, "shop/src/geometry.ts", "return 1", "return 0"), second,
				mutantOf(t, root, "shop/src/geometry.ts", "3 : 4", "4 : 4"), callback, callbackEnd,
				mutantOf(t, root, "shop/src/geometry.ts", "9\n", "10\n"), parameter, neverStart, neverEnd, size,
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{
				second.ID: "", callback.ID: "", callbackEnd.ID: "", parameter.ID: "", neverStart.ID: "", neverEnd.ID: "", size.ID: "",
			}, uncovered)
		})

		t.Run("the jest coverage takes the babel provider also when the config of the project chooses v8, so it marks the same mutants NOT COVERED", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{
				"package.json":    "{\"private\": true, \"jest\": {\"preset\": \"ts-jest\", \"coverageProvider\": \"v8\"}}\n",
				"src/geometry.ts": geometrySource, "src/hooks.ts": hooksSource,
				"test/geometry.test.ts": strings.Replace(geometryTest, "import { expect, test } from 'vitest'\n", "", 1),
			})
			second := mutantOf(t, root, "shop/src/geometry.ts", "2 }", "3 }")
			callback := mutantOf(t, root, "shop/src/geometry.ts", "x + 5", "x - 5")
			callbackEnd := mutantOf(t, root, "shop/src/geometry.ts", "5)", "6)")
			parameter := mutantOf(t, root, "shop/src/geometry.ts", "6)", "7)")
			neverStart := mutantOf(t, root, "shop/src/geometry.ts", "7 +", "8 +")
			neverEnd := mutantOf(t, root, "shop/src/geometry.ts", "8\n", "9\n")
			size := mutantOf(t, root, "shop/src/hooks.ts", "4", "5")
			mutants := []mutant.Mutant{
				mutantOf(t, root, "shop/src/geometry.ts", "return 1", "return 0"), second,
				mutantOf(t, root, "shop/src/geometry.ts", "3 : 4", "4 : 4"), callback, callbackEnd,
				mutantOf(t, root, "shop/src/geometry.ts", "9\n", "10\n"), parameter, neverStart, neverEnd, size,
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{
				second.ID: "", callback.ID: "", callbackEnd.ID: "", parameter.ID: "", neverStart.ID: "", neverEnd.ID: "", size.ID: "",
			}, uncovered)
		})

		t.Run("the jest coverage keeps the coverage folder of the project and ignores its thresholds, also when its config names that folder", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{
				"package.json":                 "{\"private\": true, \"jest\": {\"preset\": \"ts-jest\", \"collectCoverage\": true, \"coverageDirectory\": \"<rootDir>/coverage\", \"coverageThreshold\": {\"global\": {\"lines\": 100}}}}\n",
				"coverage/coverage-final.json": "{}\n",
			})
			before := filesOf(t, root)
			skipped := mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1")

			uncovered, err := newAdapter(root).Uncovered(context.Background(), []mutant.Mutant{skipped, mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11")}, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{skipped.ID: ""}, uncovered)
			require.Equal(t, before, filesOf(t, root))
		})

		t.Run("the coverage of a jest project whose config sets rootDir covers its changed files, and each mutant of each changed file outside rootDir runs", func(t *testing.T) {
			parallel(t)
			specTest := "import { discount } from './discount'\nimport { rate } from './rate'\nimport { fee } from '../lib/fee'\nimport { tax } from '../lib/tax'\n\ntest('discount', () => {\n  expect(discount(150)).toBe(10)\n  expect(rate()).toBe(2)\n  expect(fee()).toBe(1)\n  expect(tax()).toBe(5)\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{
				"package.json":          "{\"private\": true, \"jest\": {\"preset\": \"ts-jest\", \"rootDir\": \"src\", \"testRegex\": \".*\\\\.spec\\\\.ts$\"}}\n",
				"test/discount.test.ts": "",
				"src/discount.spec.ts":  specTest,
				"src/rate.ts":           "export function rate(): number {\n  return 2\n}\n\nexport function unused(): number {\n  return 3\n}\n",
				"lib/fee.ts":            "export function fee(): number {\n  return 1\n}\n\nexport function waived(): number {\n  return 0\n}\n",
				"lib/tax.ts":            "export function tax(): number {\n  return 5\n}\n",
			})
			skipped := mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1")
			unused := mutantOf(t, root, "shop/src/rate.ts", "return 3", "return 4")
			mutants := []mutant.Mutant{
				skipped, mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"), unused, mutantOf(t, root, "shop/src/rate.ts", "return 2", "return 1"),
				mutantOf(t, root, "shop/lib/fee.ts", "return 1", "return 2"), mutantOf(t, root, "shop/lib/fee.ts", "return 0", "return 1"),
				mutantOf(t, root, "shop/lib/tax.ts", "return 5", "return 6"),
			}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{skipped.ID: "", unused.ID: ""}, uncovered)
		})

		t.Run("the coverage of a vitest project whose config sets root covers its changed files, also one outside root", func(t *testing.T) {
			parallel(t)
			rootTest := "import { expect, test } from 'vitest'\nimport { discount } from './discount'\nimport { rate } from '../lib/rate'\n\ntest('discount', () => {\n  expect(discount(150)).toBe(10)\n  expect(rate()).toBe(2)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{
				"vitest.config.ts":      "export default { root: 'src' }\n",
				"test/discount.test.ts": "",
				"src/discount.test.ts":  rootTest,
				"lib/rate.ts":           "export function rate(): number {\n  return 2\n}\n\nexport function unused(): number {\n  return 3\n}\n",
			})
			skipped := mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1")
			unused := mutantOf(t, root, "shop/lib/rate.ts", "return 3", "return 4")
			mutants := []mutant.Mutant{skipped, mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"), unused, mutantOf(t, root, "shop/lib/rate.ts", "return 2", "return 1")}

			uncovered, err := newAdapter(root).Uncovered(context.Background(), mutants, diff.Lines{})

			require.NoError(t, err)
			require.Equal(t, map[mutant.ID]string{skipped.ID: "", unused.ID: ""}, uncovered)
		})
	})

	t.Run("run", func(t *testing.T) {
		t.Run("a mutant that a test catches is KILLED, with the test file and the full name of the first failed test", func(t *testing.T) {
			parallel(t)
			twoTests := strings.Replace(countedTest, "test('gives 10 from 100'", "test('gives 0 below 100', () => {\n  expect(discount(50)).toBe(0)\n})\n\ntest('gives 10 from 100'", 1)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"test/discount.test.ts": twoTests, "test/a.test.ts": unrelatedTest})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > gives 10 from 100", TestFile: "shop/test/discount.test.ts"}, verdict)
		})

		t.Run("a mutant of a .mjs file and of a .cjs file of a vitest project gets the mutated source", func(t *testing.T) {
			parallel(t)
			moneyTest := "import { expect, test } from 'vitest'\nimport { cents } from '../src/cents.mjs'\nimport { rate } from '../src/rate.cjs'\n\ntest('money', () => {\n  expect(cents(1.5)).toBe(150)\n  expect(rate()).toBe(2)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{
				"src/cents.mjs":      "export function cents(amount) {\n  return Math.round(amount * 100)\n}\n",
				"src/rate.cjs":       "function rate() {\n  return 2\n}\n\nmodule.exports = { rate }\n",
				"test/money.test.ts": moneyTest,
			})
			adapter := newAdapter(root)

			cents := verdictOf(t, adapter, mutantOf(t, root, "shop/src/cents.mjs", "amount * 100", "amount / 100"))
			rate := verdictOf(t, adapter, mutantOf(t, root, "shop/src/rate.cjs", "return 2", "return 3"))

			killed := mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/money.test.ts > money", TestFile: "shop/test/money.test.ts"}
			require.Equal(t, []mutant.Verdict{killed, killed}, []mutant.Verdict{cents, rate})
		})

		t.Run("the transformer of a jest project that reads its options from transformerConfig gets its own options in a mutant run", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{
				"package.json":          "{\"private\": true, \"devDependencies\": {\"jest\": \"" + jestVersion + "\"}, \"jest\": {\"transform\": {\"\\\\.js$\": [\"<rootDir>/factor.cjs\", {\"factor\": \"100\"}]}}}\n",
				"factor.cjs":            "module.exports = {\n  process(source, file, options) {\n    return { code: source.replaceAll('FACTOR', options.transformerConfig.factor) }\n  },\n}\n",
				"src/discount.ts":       "",
				"test/discount.test.ts": "",
				"src/cents.js":          "function cents(amount) {\n  return Math.round(amount * FACTOR)\n}\n\nfunction label(name) {\n  return 'L:' + name\n}\n\nmodule.exports = { cents, label }\n",
				"test/cents.test.js":    "const { cents, label } = require('../src/cents')\n\ntest('cents', () => {\n  label('x')\n  expect(cents(1.5)).toBe(150)\n})\n",
			})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/cents.js", "'L:'", "'M:'"))

			require.Equal(t, mutant.Verdict{Status: mutant.Lived}, verdict)
		})

		t.Run("a mutant that each test passes is LIVED", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total > 100"))

			require.Equal(t, mutant.Verdict{Status: mutant.Lived}, verdict)
		})

		t.Run("a mutant whose tests fail, and pass when they run again with the same limit, is UNSTABLE", func(t *testing.T) {
			parallel(t)
			secondRunFails := fmt.Sprintf(`import { appendFileSync, readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { discount } from '../src/discount'

test('gives 10 from 100', () => {
  const counter = %q
  appendFileSync(counter, 'run\n')
  expect(readFileSync(counter, 'utf8').split('\n').length - 1).not.toBe(2)
  expect(discount(150)).toBe(10)
})
`, filepath.Join(t.TempDir(), "runs"))
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"test/discount.test.ts": secondRunFails})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total > 100"))

			require.Equal(t, mutant.Unstable, verdict.Status)
			require.Contains(t, verdict.Detail, "a test failed, and passed when the tests ran again: shop/test/discount.test.ts > gives 10 from 100")
		})

		t.Run("a mutant whose file does not transform is NOT VIABLE with the error, and a mutant that throws while its module loads is KILLED", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"test/a.test.ts": unrelatedTest})
			adapter := newAdapter(root)

			broken := verdictOf(t, adapter, mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total >= "))
			throwing := verdictOf(t, adapter, mutantOf(t, root, "shop/src/discount.ts", "export function discount", "throw new Error('the module broke')\nexport function discount"))

			require.Equal(t, mutant.NotViable, broken.Status)
			require.Contains(t, broken.Detail, "Transform failed")
			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > the module broke", TestFile: "shop/test/discount.test.ts"}, throwing)
		})

		t.Run("a mutant that makes an error outside of each test is KILLED, with the exit code and the error", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "return 10", "void Promise.reject(new Error('nobody waits for this'))\n    return 10"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "vitest exited with code 1: Error: nobody waits for this"}, verdict)
		})

		t.Run("a file that changed or went away after its mutant was made gives INFRA ERROR", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"src/other.ts": "export const other = 1\n"})
			adapter := newAdapter(root)
			changed := mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11")
			gone := mutantOf(t, root, "shop/src/other.ts", "1", "2")
			_, err := adapter.Uncovered(context.Background(), []mutant.Mutant{changed, gone}, diff.Lines{})
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(root, "shop/src/discount.ts"), []byte("export const discount = () => 0\n"), 0o644))
			require.NoError(t, os.Remove(filepath.Join(root, "shop/src/other.ts")))

			changedVerdict, err := adapter.Runner().Run(context.Background(), changed)
			require.NoError(t, err)
			goneVerdict, err := adapter.Runner().Run(context.Background(), gone)
			require.NoError(t, err)

			require.Equal(t, mutant.Verdict{Status: mutant.InfraError, Detail: "shop/src/discount.ts changed after mutants read it"}, changedVerdict)
			require.Equal(t, mutant.InfraError, goneVerdict.Status)
			require.Contains(t, goneVerdict.Detail, "no such file or directory")
		})

		t.Run("a mutant of a file in no project with a test framework gives INFRA ERROR", func(t *testing.T) {
			parallel(t)
			root := newProject(t, map[string]string{"scripts/build.js": "export const n = 1\n"})

			verdict, err := newAdapter(root).Runner().Run(context.Background(), mutantOf(t, root, "scripts/build.js", "1", "2"))

			require.NoError(t, err)
			require.Equal(t, mutant.Verdict{Status: mutant.InfraError, Detail: "scripts/build.js is in no project with a test framework that mutants runs"}, verdict)
		})

		t.Run("a mutant that Uncovered did not see returns an error", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)

			_, err := newAdapter(root).Runner().Run(context.Background(), mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"))

			require.EqualError(t, err, "Uncovered did not see the mutants of shop/src/discount.ts before Run")
		})

		t.Run("a context that ended stops the run with its error", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)
			adapter := newAdapter(root)
			m := mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11")
			_, err := adapter.Uncovered(context.Background(), []mutant.Mutant{m}, diff.Lines{})
			require.NoError(t, err)
			ended, cancel := context.WithCancel(context.Background())
			cancel()

			_, err = adapter.Runner().Run(ended, m)

			require.ErrorIs(t, err, context.Canceled)
		})

		t.Run("the mutated source takes the place of the original file in each module that imports it, also through a re-export and an alias of the project config", func(t *testing.T) {
			parallel(t)
			aliasTest := "import { expect, test } from 'vitest'\nimport { discount } from '@/index'\n\ntest('alias', () => {\n  expect(discount(150)).toBe(10)\n})\n"
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{
				"vitest.config.ts":      "import { defineConfig } from 'vitest/config'\nimport { fileURLToPath } from 'node:url'\n\nexport default defineConfig({ resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } } })\n",
				"src/index.ts":          "export { discount } from './discount'\n",
				"test/discount.test.ts": aliasTest,
			})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > alias", TestFile: "shop/test/discount.test.ts"}, verdict)
		})

		t.Run("a repository that a symbolic link opens gets the mutant in place of the real file", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)
			linked := filepath.Join(t.TempDir(), "linked")
			require.NoError(t, os.Symlink(root, linked))

			verdict := verdictOf(t, newAdapter(linked), mutantOf(t, linked, "shop/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > gives 10 from 100", TestFile: "shop/test/discount.test.ts"}, verdict)
		})

		t.Run("a project whose config turns coverage on gets a verdict for each mutant, and no coverage folder", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", map[string]string{"vitest.config.ts": "export default { test: { coverage: { enabled: true } } }\n"})
			before := filesOf(t, root)

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Killed, verdict.Status)
			require.Equal(t, before, filesOf(t, root))
		})

		t.Run("a vitest that writes no test results, or that a signal stops, gives INFRA ERROR with its output", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "quiet", nil)
			vitestProject(t, root, "stopped", nil)
			fakeFramework(t, root, "quiet", "vitest", vitestModules, "  echo 'vitest lost its worker'\n  exit 3")
			fakeFramework(t, root, "stopped", "vitest", vitestModules, "  echo 'vitest got a signal'\n  kill -KILL $$")
			require.NoError(t, os.Symlink(vitestModules, filepath.Join(root, "node_modules")))
			adapter := newAdapter(root)

			quiet := verdictOf(t, adapter, mutantOf(t, root, "quiet/src/discount.ts", "return 10", "return 11"))
			stopped := verdictOf(t, adapter, mutantOf(t, root, "stopped/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Verdict{Status: mutant.InfraError, Detail: "vitest exited with code 3 and wrote no test results:\nvitest lost its worker"}, quiet)
			require.Equal(t, mutant.Verdict{Status: mutant.InfraError, Detail: "a signal stopped the tests:\nvitest got a signal"}, stopped)
		})

		t.Run("mutants of one file that run at the same time each get their own verdict, and write no file into the project", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			vitestProject(t, root, "shop", nil)
			adapter := newAdapter(root)
			mutants := []mutant.Mutant{
				mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"),
				mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total > 100"),
				mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1"),
			}
			_, err := adapter.Uncovered(context.Background(), mutants, diff.Lines{})
			require.NoError(t, err)
			before := filesOf(t, root)

			statuses := make([]mutant.Status, len(mutants))
			var group errgroup.Group
			for i, m := range mutants {
				group.Go(func() error {
					verdict, err := adapter.Runner().Run(context.Background(), m)
					statuses[i] = verdict.Status
					return err
				})
			}

			require.NoError(t, group.Wait())
			require.Equal(t, []mutant.Status{mutant.Killed, mutant.Lived, mutant.Lived}, statuses)
			require.Equal(t, before, filesOf(t, root))
		})

		t.Run("a mutant of a jest project that a test catches is KILLED, with the test file and the full name of the first failed test", func(t *testing.T) {
			parallel(t)
			describedTests := "import { discount } from '../src/discount'\n\ndescribe('discount', () => {\n  test('gives 0 below 100', () => {\n    expect(discount(50)).toBe(0)\n  })\n\n  test('gives 10 from 100', () => {\n    expect(discount(150)).toBe(10)\n  })\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"test/discount.test.ts": describedTests})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > discount gives 10 from 100", TestFile: "shop/test/discount.test.ts"}, verdict)
		})

		t.Run("a mutant of a jest project that each test passes is LIVED", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", nil)

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total > 100"))

			require.Equal(t, mutant.Verdict{Status: mutant.Lived}, verdict)
		})

		t.Run("a mutant of a jest project whose tests fail, and pass when they run again with the same limit, is UNSTABLE", func(t *testing.T) {
			parallel(t)
			secondRunFails := fmt.Sprintf(`import { appendFileSync, readFileSync } from 'node:fs'
import { discount } from '../src/discount'

test('gives 10 from 100', () => {
  const counter = %q
  appendFileSync(counter, 'run\n')
  expect(readFileSync(counter, 'utf8').split('\n').length - 1).not.toBe(2)
  expect(discount(150)).toBe(10)
})
`, filepath.Join(t.TempDir(), "runs"))
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"test/discount.test.ts": secondRunFails})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total > 100"))

			require.Equal(t, mutant.Unstable, verdict.Status)
			require.Contains(t, verdict.Detail, "a test failed, and passed when the tests ran again: shop/test/discount.test.ts > gives 10 from 100")
		})

		t.Run("a mutant of a jest project whose file does not compile or does not parse is NOT VIABLE with the error, also in a folder with a space and after a test file that passes, and a mutant that throws while its module loads, also a SyntaxError, or makes a test fail with a SyntaxError or with the text of a TypeScript error is KILLED", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "typed", map[string]string{"tsconfig.json": "{\"compilerOptions\": {\"esModuleInterop\": true}}\n", "test/a.test.ts": jestUnrelatedTest})
			jestProject(t, root, "plain shop", commonJS("{\"private\": true, \"devDependencies\": {\"jest\": \""+jestVersion+"\"}}\n"))
			adapter := newAdapter(root)

			mistyped := verdictOf(t, adapter, mutantOf(t, root, "typed/src/discount.ts", "return 10", "return '10'"))
			unparsed := verdictOf(t, adapter, mutantOf(t, root, "plain shop/src/discount.js", "total >= 100", "total >= "))
			throwing := verdictOf(t, adapter, mutantOf(t, root, "typed/src/discount.ts", "export function discount", "throw new Error('the module broke')\nexport function discount"))
			parsing := verdictOf(t, adapter, mutantOf(t, root, "typed/src/discount.ts", "return 10", "return JSON.parse('{')"))
			loading := verdictOf(t, adapter, mutantOf(t, root, "typed/src/discount.ts", "export function discount", "JSON.parse('{')\nexport function discount"))
			texting := verdictOf(t, adapter, mutantOf(t, root, "typed/src/discount.ts", "return 10", "return 'error TS2322' as any"))

			require.Equal(t, mutant.NotViable, mistyped.Status)
			require.Contains(t, mistyped.Detail, "error TS2322")
			require.Equal(t, mutant.NotViable, unparsed.Status)
			require.Contains(t, unparsed.Detail, "SyntaxError")
			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "typed/test/discount.test.ts > the module broke", TestFile: "typed/test/discount.test.ts"}, throwing)
			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "typed/test/discount.test.ts > gives 10 from 100", TestFile: "typed/test/discount.test.ts"}, parsing)
			require.Equal(t, []any{mutant.Killed, "typed/test/discount.test.ts"}, []any{loading.Status, loading.TestFile})
			require.Contains(t, loading.Detail, "typed/test/discount.test.ts > SyntaxError: ")
			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "typed/test/discount.test.ts > gives 10 from 100", TestFile: "typed/test/discount.test.ts"}, texting)
		})

		t.Run("the transformer of a jest project gets the options of its transform, so a mutant whose types ts-jest does not check runs its tests", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{"package.json": "{\"private\": true, \"jest\": {\"transform\": {\"^.+\\\\.ts$\": [\"ts-jest\", {\"diagnostics\": false}]}}}\n", "tsconfig.json": "{\"compilerOptions\": {\"esModuleInterop\": true}}\n"})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "return 10", "return '10'"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > gives 10 from 100", TestFile: "shop/test/discount.test.ts"}, verdict)
		})

		t.Run("a mutant of a file that no transform of a jest project matches gets the mutated source", func(t *testing.T) {
			parallel(t)
			centsTest := "import { cents } from '../src/cents'\n\ntest('cents', () => {\n  expect(cents(1.5)).toBe(150)\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{
				"src/cents.js":       "function cents(amount) {\n  return Math.round(amount * 100)\n}\n\nmodule.exports = { cents }\n",
				"test/cents.test.ts": centsTest,
			})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/cents.js", "amount * 100", "amount / 100"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/cents.test.ts > cents", TestFile: "shop/test/cents.test.ts"}, verdict)
		})

		t.Run("the mutated source takes the place of the original file in each module that imports it in a jest project, also through a re-export and a moduleNameMapper", func(t *testing.T) {
			parallel(t)
			aliasTest := "import { discount } from '@/index'\n\ntest('alias', () => {\n  expect(discount(150)).toBe(10)\n})\n"
			root := newProject(t, nil)
			jestProject(t, root, "shop", map[string]string{
				"package.json":          "{\"private\": true, \"jest\": {\"preset\": \"ts-jest\", \"moduleNameMapper\": {\"^@/(.*)$\": \"<rootDir>/src/$1\"}}}\n",
				"src/index.ts":          "export { discount } from './discount'\n",
				"test/discount.test.ts": aliasTest,
			})

			verdict := verdictOf(t, newAdapter(root), mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > alias", TestFile: "shop/test/discount.test.ts"}, verdict)
		})

		t.Run("a repository that a symbolic link opens gets the mutant in place of the real file of a jest project", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", nil)
			linked := filepath.Join(t.TempDir(), "linked")
			require.NoError(t, os.Symlink(root, linked))

			verdict := verdictOf(t, newAdapter(linked), mutantOf(t, linked, "shop/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Verdict{Status: mutant.Killed, Detail: "shop/test/discount.test.ts > gives 10 from 100", TestFile: "shop/test/discount.test.ts"}, verdict)
		})

		t.Run("a jest that writes no test results, or that a signal stops, gives INFRA ERROR with its output", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "quiet", nil)
			jestProject(t, root, "stopped", nil)
			fakeFramework(t, root, "quiet", "jest", jestModules, "  echo 'jest lost its worker'\n  exit 3")
			fakeFramework(t, root, "stopped", "jest", jestModules, "  echo 'jest got a signal'\n  kill -KILL $$")
			require.NoError(t, os.Symlink(jestModules, filepath.Join(root, "node_modules")))
			adapter := newAdapter(root)

			quiet := verdictOf(t, adapter, mutantOf(t, root, "quiet/src/discount.ts", "return 10", "return 11"))
			stopped := verdictOf(t, adapter, mutantOf(t, root, "stopped/src/discount.ts", "return 10", "return 11"))

			require.Equal(t, mutant.Verdict{Status: mutant.InfraError, Detail: "jest exited with code 3 and wrote no test results:\njest lost its worker"}, quiet)
			require.Equal(t, mutant.Verdict{Status: mutant.InfraError, Detail: "a signal stopped the tests:\njest got a signal"}, stopped)
		})

		t.Run("mutants of one file of a jest project that run at the same time each get their own verdict, and write no file into the project", func(t *testing.T) {
			parallel(t)
			root := newProject(t, nil)
			jestProject(t, root, "shop", nil)
			adapter := newAdapter(root)
			mutants := []mutant.Mutant{
				mutantOf(t, root, "shop/src/discount.ts", "return 10", "return 11"),
				mutantOf(t, root, "shop/src/discount.ts", "total >= 100", "total > 100"),
				mutantOf(t, root, "shop/src/discount.ts", "return 0", "return 1"),
			}
			_, err := adapter.Uncovered(context.Background(), mutants, diff.Lines{})
			require.NoError(t, err)
			before := filesOf(t, root)

			statuses := make([]mutant.Status, len(mutants))
			var group errgroup.Group
			for i, m := range mutants {
				group.Go(func() error {
					verdict, err := adapter.Runner().Run(context.Background(), m)
					statuses[i] = verdict.Status
					return err
				})
			}

			require.NoError(t, group.Wait())
			require.Equal(t, []mutant.Status{mutant.Killed, mutant.Lived, mutant.Lived}, statuses)
			require.Equal(t, before, filesOf(t, root))
		})
	})
}
