# Test TypeScript and JavaScript Code with vitest and jest

## Contents
1. Task 1: Run each typescript rule also as tsx, and parse JavaScript files as tsx
2. Task 2: Add the TypeScript rule pack for each required operator
3. Task 3: Skip the TypeScript code that no operator changes
4. Task 4: Name the function of each TypeScript edit in a new adapter
5. Task 5: Keep only the TypeScript edits that the declared types show to be type-correct
6. Task 6: Run the tests of each vitest project once with the real code
7. Task 7: Run each TypeScript mutant with vitest
8. Task 8: Mark the mutants that no vitest test runs NOT COVERED
9. Task 9: Connect the TypeScript adapter in the commands
10. Task 10: Test vitest projects end to end
11. Task 11: Run the TypeScript mutants of a jest project
12. Task 12: Mark the mutants that no jest test runs NOT COVERED
13. Task 13: Test jest projects end to end
14. Task 14: Document TypeScript and JavaScript

## Story Reference

The user's words: "what would be needed to support javascript/typescript?", then, after an analysis, "start
with vitest and add support for jest / start implementation".

The scope agreed in the analysis: a pack for a family of ast-grep languages, the rule pack and the skip rules
of TypeScript, the adapter `internal/language/typescript/`, a vitest runner and coverage, then a jest runner and
coverage, the config and the commands, and the tests and the documents. The order wanted: family pack, rule
pack and skip rules, adapter, vitest coverage and runner, config and commands, e2e for vitest, jest runner and
coverage and e2e, documents. vitest must be fully usable before jest starts.

## Boundaries

**Out of scope** (from the story, verbatim):
- "Each mutant runs all tests of its project (no `related` selection yet)."
- "no CallerGapFinder"
- "2 optional ones (GUARD_REMOVE, RETURN_ERROR — not for TS)"

**Out of scope** (added by this breakdown):
- Test frameworks other than vitest and jest, such as mocha, `node:test`, ava, jasmine, `bun test` and
  `deno test`. The mutants of a project with neither vitest nor jest are NOT COVERED, with a detail that names
  the project.
- A type check of each mutant. mutants runs no `tsc`, so a rule that cannot see a type (for example `+` of two
  string variables in ARITHMETIC_BASE) can make a type-wrong mutant that runs. The rules and `Keep` drop each
  type-wrong edit that the code shows; `docs/design.md` names the rest.
- vitest workspaces (`test.projects`, `vitest.workspace.*`) and jest `projects`. Such a project stops the run
  with a message, because the plugin of the mutant can miss its inner projects and give a false LIVED.
- vitest browser mode, and the files of other front ends: `.vue`, `.svelte`, `.astro`, Flow.
- A user rule with `language: tsx` or `language: javascript` in `.mutants/operators/typescript/`. The pack
  takes `language: typescript` rules, and each one runs for tsx too.
- Operators for JSX itself. JSX expressions get the mutants of ordinary code.
- The Stryker report gives a `.js` file the language `typescript`, the name of the adapter.

**Deferred:**
- Test selection by coverage for TypeScript (`vitest related`, or the tests of each statement). It goes with
  the "Test selection by coverage" row of "Later" in `docs/design.md`.
- TypeScript repositories in the regression test (`cmd/regression`, `docs/regression-test.md`).
- A git worktree for each worker, which the "Later" row of `docs/design.md` plans for TypeScript. The temp
  folder with a wrapper config takes its place, and task 14 changes that row.

## Codebase Context

- **The seam.** `language.Adapter` (`internal/language/adapter.go`) is the only way the core in `internal/run`
  knows a language. `docs/language-adapters.md` gives the 6 steps. The Python adapter is the closest model:
  `adapter.go` (Keep with `emptyOf` over the return annotation), `source_files.go` with `declarations.yml`
  (names and return types read with ast-grep through `operator.Matcher`), `projects.go` (nearest project
  folder), `coverage.go` (one run for each project, which is also the baseline, `TestsFailWithRealCode`,
  a missing coverage tool stops the run), `runner.go` (temp folder, embedded support files, `process.Command`
  with `TestLimit`, `RunAgainAfterTimeout`, `mutant.ConfirmKill`, exit 97 for NOT VIABLE). Its unit tests
  build a venv one time in the user cache in `main_test.go`.
- **The pack.** `operator.Load(language, root, sharedGitFolder)` reads `operators/<language>/` and
  `skip/<language>/` from the embedded folders and from `.mutants/`, refuses a rule whose `language` differs
  (EqualFold), and runs `catalog.Check`: each of the 25 required operators needs a rule, so a pack cannot land
  in parts. `Pack.Edits` hands all rule texts to one `operator.Matcher`.
- **The scanner.** `internal/operator/astgrep/scanner.go` writes all rule texts into one temp `rules.yml` and
  runs `ast-grep scan --rule … --json=stream --hint -- files…` in the root. It is the only code that hands
  text to ast-grep, and the adapters' declaration rules go through it too. Checked with ast-grep 0.45.1: two
  rules with the same id, one `language: typescript` and one `language: tsx`, give one match for each file,
  each under the grammar of its extension; `--config` in another folder keeps relative paths and `files:`
  globs working; and today a scan reads an `sgconfig.yml` in the root of the repository when one exists.
  So the family lives in the scanner: it is ast-grep knowledge, and the pack, the skip rules, the user's
  rules and the adapter's `declarations.yml` all get it with one change.
- **The hook.** `NAMED_VALUE_SWAP` (`internal/operator/named_value_swap.go`) reads commas, white space, `//`
  and `/* */` between two matches, and needs `$VALUE`.
- **The commands.** `newInstance` and `newLanguages` (`internal/cmd/run.go`), `rerunMutant`
  (`internal/cmd/rerun.go`) and `listOperators` (`internal/cmd/operators.go`) take one settings parameter for
  each language. `config` (`internal/cmd/config.go`) holds a section for each language, and
  `configTemplate` (`internal/cmd/config_init.go`) must name each key (a test checks it). The commits
  a73993e and f142fe9 connected Python and Elixir.
- **This repository runs mutants on itself.** `.mutants.yml` excludes the Python support files of the
  adapter. Once TypeScript is connected, the `e2e/` TypeScript and the JavaScript support files of the new
  adapter need the same exclusion.
- **Tests.** Go tests are `//go:build unit`, one umbrella `Test{Type}` with `t.Run` groups by operation and
  sentence names, `testify/require`, fresh temp projects for each leaf — this repository's style matches the
  user's rules. Pack rules are tested in `internal/operator/pack_test.go` (groups `"python edits"`,
  `"elixir edits"`). End-to-end tests are vitest in `e2e/tests/`, with repository helpers in
  `e2e/testUtils.ts`, tools that `globalSetup.ts` installs one time outside Docker and `e2e/Dockerfile`
  installs in the image, and stored mutant lists in `e2e/tests/__snapshots__/`.
- **Time.** No unit test of an adapter tests TIMED OUT. The limit is enforced by `process.Command` on a real
  child process, and each language tests TIMED OUT end to end (`e2e/tests/python.test.ts:153`).
- **Words.** "runner" is taken: `mutant.Runner`, "the Python runner", "the Go runner". So vitest and jest are
  the **framework** of a project, and the setting is `typescript.framework`, not `typescript.runner`.
  "report" is taken by `internal/report`, so the JSON that vitest and jest write is the **test results**.
  "project" is the word of the Python and Elixir adapters for the folder whose tests run.

## Tasks

### Task 1: Run each typescript rule also as tsx, and parse JavaScript files as tsx

**Behavior:** ast-grep has two grammars for TypeScript: `typescript` and `tsx`. A scan runs each rule whose
language is `typescript` for both, so one rule finds its code in `.ts`, `.mts`, `.cts`, `.tsx`, `.js`, `.mjs`,
`.cjs` and `.jsx` files. The JavaScript extensions go to the `tsx` grammar, and the TypeScript extensions keep
the `typescript` grammar, which reads `<T>(x: T) => x` and `<T>value` correctly.

**Acceptance Criteria:**
- [x] A rule whose language is `typescript` (in any case) finds its matches in `.ts`, `.mts`, `.cts`, `.tsx`,
      `.js`, `.mjs`, `.cjs` and `.jsx` files, with the rule id of the rule, one match for each place
- [x] A `.ts` file that holds a generic arrow function `<T>(x: T) => x` and a type assertion `<T>value` gets
      the matches of the code around them, as a file of the `typescript` grammar
- [x] A rule with `files:` globs matches only the files of its globs, also in a `.js` file
- [x] A scan reads no `sgconfig.yml` of the repository: a repository with its own `sgconfig.yml` gets the same
      matches as one without it
- [x] The rules of the other languages give the same matches as before (the existing pack and adapter tests
      pass unchanged)

**Affected Files/Modules:**
- `internal/operator/astgrep/scanner.go` — the second copy of each `typescript` rule, and a temp config that
  gives the JavaScript extensions to `tsx`, passed with `--config`
- `internal/operator/astgrep/scanner_test.go` — new, `TestScanner`

**Patterns to Follow:**
- `internal/operator/astgrep/scanner.go:28-55` for the temp folder of one scan
- `internal/operator/pack.go:371-395` for the read of the `language` of each document of a rule text
- `internal/operator/astgrep/version_test.go` for the test file of this package

**Testable:** Yes

**Certainty:** medium — the scanner already writes one temp rules file for each scan, but no code rewrites a
rule for a second ast-grep language or passes ast-grep a config of its own

**Blast radius:** low — internal to the scan; a fault shows at once in every pack test

**Verification:** `go test -tags=unit ./internal/operator/...` passes

**Depends on:** None

---

### Task 2: Add the TypeScript rule pack for each required operator

**Behavior:** `operator.Load("typescript", …)` loads a pack with a rule for each required operator of the
catalog, written for TypeScript and JavaScript syntax. Each rule finds its code in TypeScript and JavaScript
files alike. `RETURN_EMPTY`, `RETURN_TRUE` and the other operators whose value depends on a type give each
candidate, for `Keep` (task 5) to choose, as the Python pack does.

**Acceptance Criteria:**
- [x] `operator.Load("typescript", root, "")` gives a pack with no error, so the catalog check passes: each
      required operator of `internal/operator/catalog.go` has a TypeScript rule, and no operator outside the
      catalog has one
- [x] No rule for `GUARD_REMOVE` or `RETURN_ERROR`
- [x] For each operator of the pack, a JavaScript source (no type annotations) gives the same edits in a `.js`,
      a `.mjs`, a `.cjs`, a `.jsx` and a `.tsx` file as in a `.ts` file
- [x] CONDITIONALS_NEGATION changes `===` and `!==` into each other, and `==` and `!=` into each other
- [x] ERROR_REMOVE changes a `throw`, and ERROR_CAUSE_REMOVE removes the `{ cause: err }` option of an error
- [x] INVERT_CALL changes `startsWith`/`endsWith`, `Math.min`/`Math.max`, `some`/`every`,
      `indexOf`/`lastIndexOf`, `toUpperCase`/`toLowerCase`, `trimStart`/`trimEnd` and `padStart`/`padEnd` into
      each other, and leaves a declaration or another method of the same name alone, as the Go and Python
      packs do
- [x] NAMED_VALUE_REMOVE and NAMED_VALUE_SWAP work on the properties of an object literal, also with `//` and
      `/* */` comments between them, and leave a shorthand property (`{ total }`) alone
- [x] RETURN_EMPTY and RETURN_TRUE give each candidate value for the filter of task 5 to choose
- [x] Each edit is type-correct where the rule can see the types: for example INTEGER_INCREMENT moves a bigint
      literal by `1n`, and ARITHMETIC_BASE leaves a `+` with a string or template literal alone
- [x] A rule in `.mutants/operators/typescript/` of a repository also finds its code in `.tsx` and `.js` files

**Affected Files/Modules:**
- `internal/operator/operators/typescript/` — new, one YAML file for each required operator
- `internal/operator/pack_test.go` — a `"typescript edits"` group, and `.ts`/`.js` in the extension map of
  `findEditsIn`

**Patterns to Follow:**
- `internal/operator/operators/python/CONDITIONALS_NEGATION.yml`
- `internal/operator/operators/python/NAMED_VALUE_SWAP.yml`
- `internal/operator/operators/python/NAMED_VALUE_REMOVE.yml`
- `internal/operator/operators/python/RETURN_EMPTY.yml`
- `internal/operator/operators/go/INVERT_CALL.yml`
- `internal/operator/pack_test.go:761-860` for the tests of each rule against a small source

**Testable:** Yes

**Certainty:** medium — three packs show how to write each operator, but no pack must match under two
grammars, and no pack must make type-correct edits for a language whose tests run without a type check

**Blast radius:** low — no command loads the pack before task 9

**Verification:** `go test -tags=unit ./internal/operator/...` passes

**Depends on:** Task 1

---

### Task 3: Skip the TypeScript code that no operator changes

**Behavior:** Skip rules in `internal/operator/skip/typescript/` drop each edit in code that has no behaviour
to test, or whose change a test cannot see: the type positions, the console and logger calls, the generated
files, the test files and the declaration files.

**Acceptance Criteria:**
- [x] No operator makes an edit inside a type position: any node that the `typescript` and `tsx` grammars
      parse as a type, which holds type aliases, interfaces, type annotations and type arguments
- [x] No operator makes an edit inside an `as const` expression or a `declare` declaration
- [x] No operator makes an edit inside a call of `console` or of a logger, as the Python skip rule `logging`
      does for Python
- [x] A file whose leading comments hold `@generated` or `DO NOT EDIT` gets no edit
- [x] The skip rule `test-file` drops each edit in `*.test.*`, `*.spec.*`, and in each file under a
      `__tests__` or `__mocks__` folder
- [x] A `.d.ts` file gets no edit
- [x] The skip rules work the same in `.ts`, `.tsx` and `.js` files, where the code exists in that syntax

**Affected Files/Modules:**
- `internal/operator/skip/typescript/` — new, the skip rules
- `internal/operator/pack_test.go` — scenarios in the `"typescript edits"` group

**Patterns to Follow:**
- `internal/operator/skip/python/annotation.yml`
- `internal/operator/skip/python/logging.yml`
- `internal/operator/skip/python/generated.yml`
- `internal/operator/skip/python/test_file.yml`
- `internal/operator/skip/elixir/typespec.yml`

**Testable:** Yes

**Certainty:** medium — the Python and Elixir skip rules show each kind, but a TypeScript type position spans
many node kinds, in two grammars

**Blast radius:** low — a missed skip makes extra mutants, and the stored snapshot of task 10 shows them

**Verification:** `go test -tags=unit ./internal/operator/...` passes

**Depends on:** Task 2

---

### Task 4: Name the function of each TypeScript edit in a new adapter

**Behavior:** A new package `internal/language/typescript` gives `New(root, Settings) language.Adapter`. The
adapter takes the TypeScript and JavaScript extensions, finds the test files, and names the function of each
edit for the mutant id, from a `declarations.yml` that it reads with ast-grep. `Uncovered` and `Runner` come
in tasks 6 to 8; no command builds the adapter before task 9.

**Acceptance Criteria:**
- [x] The adapter has the name `typescript`, takes `.ts`, `.mts`, `.cts`, `.tsx`, `.js`, `.mjs`, `.cjs` and
      `.jsx`, and says that indentation does not matter
- [x] `TestFile` takes the files that the skip rule `test-file` of task 3 skips, and no other file
- [x] `Function` names the declarations that hold the offset, from the outside in, joined by `.`: a
      `function`, a class and its method, a function or an arrow function that a `const` or `let` holds, and a
      method or a function property of an object literal that a `const` holds
- [x] Outside a function, `Function` gives the name of the declaration that holds the offset, and `""` when
      no declaration holds it
- [x] No name holds a `:`, also for a method whose name is a string or a computed key
- [x] The same code gets the same name in a `.ts`, a `.tsx` and a `.js` file, and a change in another
      function of the file does not change the name
- [x] `Keep` drops an edit whose replacement is the same as its original

**Affected Files/Modules:**
- `internal/language/typescript/adapter.go` — new, `Settings`, `New` and the adapter
- `internal/language/typescript/source_files.go` — new, the declarations of each file
- `internal/language/typescript/declarations.yml` — new, the ast-grep rules of the declarations
- `internal/language/typescript/adapter_test.go` — new, `TestAdapter`

**Patterns to Follow:**
- `internal/language/python/adapter.go:26-91`
- `internal/language/python/source_files.go:52-149`
- `internal/language/python/declarations.yml`
- `internal/language/python/adapter_test.go:186-213`

**Testable:** Yes

**Certainty:** medium — the Python adapter reads names and return types the same way, but TypeScript also
names a function through the `const` that holds it and through an object literal, which no Python or Elixir
declaration has

**Blast radius:** high — the function name is the second part of each mutant id, and the entries of a
repository's `.mutants/equivalent.yml` match on it: a later change of the names makes those entries stale (a
contract consumed outside this repository)

**Verification:** `go test -tags=unit ./internal/language/typescript/...` passes

**Depends on:** Task 1, Task 3

---

### Task 5: Keep only the TypeScript edits that the declared types show to be type-correct

**Behavior:** vitest and jest remove the types without a type check, so a type-wrong mutant runs and is never
NOT VIABLE. `Keep` drops each TypeScript edit whose type the code does not show to be correct. A JavaScript
file has no declared types, so its edits stay.

**Acceptance Criteria:**
- [x] RETURN_EMPTY keeps the one value whose type is the declared return type of its function. For an async
      function, the declared type is the `T` of `Promise<T>`. A declared type with no empty value, such as a
      class, keeps no value
- [x] In a JavaScript file, RETURN_EMPTY keeps only `undefined`
- [x] In a TypeScript function with no return annotation, RETURN_EMPTY keeps no value, because the inferred
      type is not in the code
- [x] RETURN_TRUE of a value that is not a condition stays only in a function whose declared return type is
      `boolean`, or `Promise<boolean>` for an async function
- [x] For each rule of the TypeScript pack whose fix can give a value of another type than the code it
      replaces, `Keep` in a TypeScript file keeps an edit only when the declared types show it type-correct,
      and in a JavaScript file keeps it. For example, in a `.ts` file: a swap of a string and a number
      property value is dropped and a swap of two number literals stays; a `throw` that becomes a `return`
      stays only in a function whose declared return type is `void`; the removal of an object literal
      property is dropped, because the literal does not show whether the property is optional
- [x] The same edits in a `.js` file stay

**Affected Files/Modules:**
- `internal/language/typescript/adapter.go` — `Keep`
- `internal/language/typescript/source_files.go` — the return type and the `async` of each function
- `internal/language/typescript/declarations.yml` — the rules of the return type and of `async`
- `internal/language/typescript/adapter_test.go` — the `"keep"` group

**Patterns to Follow:**
- `internal/language/python/adapter.go:66-116`
- `internal/language/elixir/adapter.go:73-110`
- `internal/language/python/adapter_test.go:109-185`

**Testable:** Yes

**Certainty:** low — the design is what the task decides: Python and Elixir have no static types and Go keeps
edits with `go/types`, so no adapter here decides which edits the annotations of the code alone show to be
type-correct

**Blast radius:** low — a wrong filter makes extra or missing mutants; the type check of task 10 shows a
type-wrong one

**Verification:** `go test -tags=unit ./internal/language/typescript/...` passes

**Depends on:** Task 2, Task 4

---

### Task 6: Run the tests of each vitest project once with the real code

**Behavior:** `Uncovered` finds the project of each mutant, finds vitest and its binary, and runs the tests of
each project one time with the real code, before the mutants. vitest runs with a wrapper config in a temp
folder, which loads the config of the project and keeps vitest's cache out of the work tree. A red suite stops
the run. This run is the baseline of the time limit, and task 8 adds the coverage to it.

**Acceptance Criteria:**
- [x] The project of a file is the nearest folder above it, inside the repository, that holds a
      `package.json`. Its tests run one time for all its mutants, in that folder, with that folder as the root
      of vitest, and the runs of different projects run at the same time, up to `Settings.Workers`
- [x] A project uses vitest when its `package.json` names `vitest` in `dependencies` or `devDependencies`, or
      its folder holds a vitest config file, or `Settings.Framework` is `vitest`
- [x] vitest runs from `node_modules/.bin` of the project, or of the nearest folder above it up to the root of
      the repository that has one, as in a workspace that hoists its dependencies
- [x] A vitest project with no vitest binary up to the root: `Uncovered` returns an error that names the
      project and tells to install its dependencies
- [x] Tests that fail with the real code: `Uncovered` returns a `*language.TestsFailWithRealCode` that names
      the project and holds the output of the failure
- [x] Each mutant of a file in no project, of a project without vitest, or of a project with no test files is
      NOT COVERED, with a detail that names the file or the project, so that such a project gives one row
- [x] The tests run with the settings of the vitest config of the project, or of its vite config when it has
      no vitest config, so that a test that needs an alias or a setup file of that config passes
- [x] A project whose config defines more than one vitest project (`test.projects` or a workspace file) makes
      `Uncovered` return an error that says that mutants does not run vitest workspaces
- [x] The run writes no file into the work tree: `git status --porcelain --ignored` of the repository is the
      same before and after

**Affected Files/Modules:**
- `internal/language/typescript/projects.go` — new, the project, the framework and the binary of each file
- `internal/language/typescript/coverage.go` — new, the one run of each project and its baseline
- `internal/language/typescript/vitest.go` — new, the commands of vitest
- `internal/language/typescript/mutants.vitest.config.mjs` — new, the embedded wrapper config
- `internal/language/typescript/adapter.go` — `Uncovered`
- `internal/language/typescript/main_test.go` — new, installs pinned vitest packages one time in the user
  cache
- `internal/language/typescript/adapter_test.go` — the `"uncovered"` group

**Patterns to Follow:**
- `internal/language/python/projects.go:25-67`
- `internal/language/elixir/projects.go:26-53`
- `internal/language/python/coverage.go:96-228`
- `internal/language/python/coverage.go:247-258` and `internal/language/python/adapter.go:17-18` for the
  embedded support files
- `internal/language/python/main_test.go:20-64` for the one install in the user cache

**Testable:** Yes

**Certainty:** low — no instance here: no adapter runs its test framework through a generated config that
loads the config of the project, and none reads a framework from `package.json`

**Blast radius:** low — the run adds files only to a temp folder, and the criterion on `git status` checks it

**Verification:** `go test -tags=unit ./internal/language/typescript/...` passes

**Depends on:** Task 5 (it needs the adapter of task 4, and it changes `adapter.go` and `adapter_test.go` after
task 5)

---

### Task 7: Run each TypeScript mutant with vitest

**Behavior:** `Runner().Run` writes the mutated file and the wrapper config into a temp folder. A Vite plugin
in the wrapper config gives the mutated source for the original file. vitest runs all the tests of the project
with a JSON reporter, and the verdict comes from the test results. Nothing is written into the work tree.

**Acceptance Criteria:**
- [x] A mutant that a test catches is KILLED, with the first failed test (its file and its full name) as the
      detail
- [x] A mutant that each test of the project passes is LIVED
- [x] A mutant whose tests fail, and then pass when they run again with the same limit, is UNSTABLE
- [x] A mutant whose file does not transform is NOT VIABLE, with the error as the detail; a mutant that throws
      while its module loads is KILLED
- [x] The mutated source takes the place of the original file in each module of the test run that imports
      it, also through a re-export and through an alias of the config of the project; no other file changes
- [x] The coverage setting of the project does not run in a mutant run: a project whose config turns coverage
      on still gets each verdict, and gets no coverage folder
- [x] A signal that stops vitest, or a run that writes no test results, gives INFRA ERROR with the output as
      the detail
- [x] The tests of a mutant run with `process.TestLimit` of the baseline of task 6, run again after a timeout
      with twice the limit, and stop as one process group (task 10 checks TIMED OUT end to end)
- [x] The run writes no file into the work tree, also when several mutants of one file run at the same time

**Affected Files/Modules:**
- `internal/language/typescript/runner.go` — new, `Run`
- `internal/language/typescript/test_results.go` — new, reads the test results of a run
- `internal/language/typescript/vitest.go` — the command of a mutant run
- `internal/language/typescript/mutants.vitest.config.mjs` — the plugin of the mutated file
- `internal/language/typescript/adapter.go` — `Runner`
- `internal/language/typescript/adapter_test.go` — the `"run"` group

**Patterns to Follow:**
- `internal/language/python/runner.go:29-133`
- `internal/language/python/sitecustomize.py` for the swap of a module and the exit code of a mutant that does
  not compile
- `internal/language/python/adapter_test.go:286-400`
- The tests do not test TIMED OUT; `e2e/tests/python.test.ts:153-178` is the end-to-end test of it

**Testable:** Yes

**Certainty:** low — no instance here swaps the source of a module through a Vite plugin, and how the test
results keep a mutant that does not transform apart from a failed test is undecided

**Blast radius:** low — the mutated file goes only to a temp folder, and the last criterion checks the work
tree

**Verification:** `go test -tags=unit ./internal/language/typescript/...` passes

**Depends on:** Task 6

---

### Task 8: Mark the mutants that no vitest test runs NOT COVERED

**Behavior:** The one run of task 6 turns on the coverage of the provider that the project installed, with a
`json` reporter into the temp folder, for the changed files of the project. The istanbul `coverage-final.json`
gives each statement and each function with its line, its column and its count, and a mutant that no test
runs is NOT COVERED.

**Acceptance Criteria:**
- [x] A mutant whose start lies in a statement that no test ran is NOT COVERED with an empty detail; a mutant
      in a statement that a test ran is not. Where statements nest, the innermost statement that holds the
      start decides
- [x] A mutant that no statement holds is NOT COVERED only when the function that holds it never ran
- [x] Each mutant of a changed file that no test loads is NOT COVERED, with the file in the detail
- [x] The coverage comes from `@vitest/coverage-v8` or `@vitest/coverage-istanbul`, whichever the project
      installed. A project with neither makes `Uncovered` return an error that names both and tells to add one
      to the `devDependencies` of the project
- [x] The coverage run is the one run of the project before the mutants: it stays the baseline of the limit,
      and a failure still gives `TestsFailWithRealCode`
- [x] The coverage covers only the changed files of the project, and writes nothing into the work tree: a
      `coverage` folder that the project already has stays the same, also when the config of the project names
      it as the folder of its reports

**Affected Files/Modules:**
- `internal/language/typescript/coverage.go` — the read of the coverage, and `uncovered`
- `internal/language/typescript/covered_file.go` — new, the statements and the functions of one file
- `internal/language/typescript/vitest.go` — the coverage command
- `internal/language/typescript/mutants.vitest.config.mjs` — the coverage options
- `internal/language/typescript/main_test.go` — a second install without a coverage provider
- `internal/language/typescript/adapter_test.go` — the `"uncovered"` group

**Patterns to Follow:**
- `internal/language/golang/coverage.go:56-66` for a block that holds a line and a column
- `internal/language/golang/coverage.go:160-196` for a mutant that no block holds, and its function
- `internal/language/python/coverage.go:96-134`
- `internal/language/python/coverage.go:173-219` for a missing coverage tool

**Testable:** Yes

**Certainty:** medium — the Go adapter decides NOT COVERED from blocks with a line and a column and from the
function, but istanbul statements nest, and the coverage tool comes from the project

**Blast radius:** high — a coverage run whose reports folder stays in the project deletes or overwrites the
`coverage` folder of the user (a destructive write into the work tree)

**Verification:** `go test -tags=unit ./internal/language/typescript/...` passes

**Depends on:** Task 7 (it extends the run of task 6, and changes the files of task 7)

---

### Task 9: Connect the TypeScript adapter in the commands

**Behavior:** `mutants run` and `mutants rerun` build the TypeScript adapter and load its pack, so a branch
that changes TypeScript or JavaScript code gets its mutants. `.mutants.yml` gets a `typescript` section with
`framework`. The commands take the settings of all languages in one value. This repository excludes its own
end-to-end tests and the JavaScript support files of the adapter from its own runs.

**Acceptance Criteria:**
- [x] `.mutants.yml` takes a `typescript` section with the key `framework`; an unknown key in it gives the
      error that names the keys of `typescript`, as for the other languages
- [x] `mutants run` and `mutants rerun` exit 2 when `typescript.framework` names a framework that mutants does
      not run, with a message that names `vitest`
- [x] `mutants run` and `mutants rerun` give each changed `.ts`, `.mts`, `.cts`, `.tsx`, `.js`, `.mjs`,
      `.cjs` and `.jsx` file to the TypeScript adapter, with the workers and `typescript.framework`; `rerun`
      uses one worker
- [x] `mutants operators` lists each operator of the TypeScript pack with `typescript` in its first column
- [x] `mutants config init` writes a `typescript` section that names each of its keys, commented, and the
      uncommented template loads with the defaults
- [x] `newInstance`, `newLanguages`, `rerunMutant` and `listOperators` take one value that holds the settings
      of each language
- [x] This repository's `.mutants.yml` excludes `e2e/**` and the JavaScript support files of
      `internal/language/typescript`, as it excludes the Python support files

**Affected Files/Modules:**
- `internal/cmd/config.go` — the `typescript` section, and the settings of each language in one value
- `internal/cmd/config_init.go` — the `typescript` section of the template
- `internal/cmd/run.go` — `newInstance`, `newLanguages`
- `internal/cmd/rerun.go` — `rerunMutant`
- `internal/cmd/operators.go` — `listOperators`
- `internal/cmd/config_test.go`, `internal/cmd/operators_test.go` — the new section and the new rows
- `e2e/tests/run.test.ts` — the `mutants operators` row of `typescript`
- `.mutants.yml` — the exclusions

**Patterns to Follow:**
- `internal/cmd/config.go:28-52` and `internal/cmd/config.go:175-191`
- `internal/cmd/run.go:147-178`
- `internal/cmd/rerun.go:58-66`
- `internal/cmd/operators.go:30-45`
- `internal/cmd/config_init.go:103-111`
- `internal/cmd/config_test.go:161-212`

**Testable:** Yes

**Certainty:** high — the commits that connected Python and Elixir make the same change in the same places

**Blast radius:** high — the keys of `.mutants.yml` are a contract that the repositories of users hold, and a
repository whose branch changes JavaScript or TypeScript files now gets their mutants, so the exit code of an
existing run can change (a contract consumed outside this repository)

**Verification:** `go test -tags=unit ./internal/cmd/...` passes, and `go run ./cmd/mutants operators` lists
the `typescript` rows

**Depends on:** Task 8

---

### Task 10: Test vitest projects end to end

**Behavior:** The end-to-end tests run the binary against small vitest projects in git repositories, with
known answers, and store each mutant of a fixed TypeScript project. A type check of each stored mutant guards
the rule that each mutant must be type-correct.

**Acceptance Criteria:**
- [x] `e2e/testUtils.ts` makes a git repository with a TypeScript project that uses vitest. Its `node_modules`
      comes from one install of pinned packages, which `globalSetup.ts` makes outside Docker and `e2e/Dockerfile`
      makes in the image; the folder of that install is in `.gitignore`
- [x] `e2e/tests/typescript.test.ts` checks, against vitest fixtures: a swap of two property values that lives
      with equal values and dies with different values; a branch that no test enters; a loop of one item and
      of two items; a proposal that does not parse (NOT VIABLE, and `rerun` exits 1); an endless loop that
      times out with no process alive after the run; an untracked file with `git status --porcelain
      --ignored` the same after the run; a red suite that exits 2 and names the project; a project in a
      subfolder whose `node_modules` is in a folder above it; a `.js` and a `.tsx` file; no mutant in a console
      call or a type annotation; `rerun` with the verdict of the run, exiting 10 when the mutant lives; and a
      repository with Go and TypeScript code in one run
- [x] `e2e/tests/snapshot.test.ts` stores each mutant that the operators make in a fixed TypeScript project
      with no tests, with a `.ts` and a `.js` file, in `e2e/tests/__snapshots__/typescript-mutants.txt`
- [x] Each mutant of the `.ts` file of that project, applied alone, passes `tsc --noEmit --strict`

**Affected Files/Modules:**
- `e2e/testUtils.ts` — the TypeScript repository helper
- `e2e/globalSetup.ts` — the one install of the vitest packages
- `e2e/Dockerfile` — the same install in the image
- `e2e/package.json`, `e2e/package-lock.json` — `typescript` for the type check
- `e2e/tests/typescript.test.ts` — new
- `e2e/tests/snapshot.test.ts`, `e2e/tests/__snapshots__/typescript-mutants.txt` — the stored list
- `.gitignore` — the install folder

**Patterns to Follow:**
- `e2e/tests/python.test.ts`
- `e2e/testUtils.ts:110-146`
- `e2e/globalSetup.ts`
- `e2e/Dockerfile`
- `e2e/tests/snapshot.test.ts:300-327`

**Testable:** Yes

**Certainty:** medium — the Python tests show each part, but no fixture yet shares one install of a
framework through a link to it, and no test type-checks the stored mutants

**Blast radius:** low — test code only

**Verification:** `task test:e2e` passes

**Depends on:** Task 9

---

### Task 11: Run the TypeScript mutants of a jest project

**Behavior:** The adapter finds jest projects and runs them as it runs vitest projects. A wrapper config in
the temp folder reads the jest config of the project with the project's own `jest-config`, sets `rootDir` to
the project, and wraps each `transform` of the config (`babel-jest` when it has none) in a mutants transformer,
which gives the mutated source for the original file and then calls the transformer of the project.

**Acceptance Criteria:**
- [ ] A project uses jest when its `package.json` names `jest` in `dependencies` or `devDependencies` or has a
      `jest` key, or its folder holds a jest config file, or `Settings.Framework` is `jest`;
      `typescript.framework: jest` loads, and the message of task 9 names both frameworks
- [ ] A project where both vitest and jest are found, with no `typescript.framework`, makes `Uncovered` return
      an error that names the project and `typescript.framework`
- [ ] The one run with the real code works for jest as for vitest: the binary from `node_modules/.bin` up to
      the root, `TestsFailWithRealCode` for a red suite, NOT COVERED for a project with no test files, and an
      error for a missing binary
- [ ] The tests run with the jest config of the project, from the `jest` key of `package.json` or from a jest
      config file (also `jest.config.ts`), with the project as `rootDir`, and through each transform of that
      config, or `babel-jest` when it has none
- [ ] A jest config with `projects` makes `Uncovered` return an error that says that mutants does not run it
- [ ] A mutant run gives KILLED with the first failed test, LIVED, UNSTABLE, NOT VIABLE for a mutant whose file
      does not transform, and INFRA ERROR, as for vitest; the mutated source takes the place of the original
      file in each module that imports it
- [ ] A jest run writes no file into the work tree: no cache and no coverage in the project

**Affected Files/Modules:**
- `internal/language/typescript/projects.go` — jest projects
- `internal/language/typescript/jest.go` — new, the commands of jest
- `internal/language/typescript/mutants.jest.config.cjs` — new, the embedded wrapper config
- `internal/language/typescript/mutants_transformer.cjs` — new, the embedded transformer
- `internal/cmd/config.go` — `jest` as a value of `typescript.framework`
- `internal/language/typescript/main_test.go` — one install of pinned jest packages
- `internal/language/typescript/adapter_test.go` — jest scenarios in each group

**Patterns to Follow:**
- `task:6` for the project, the binary and the one run
- `task:7` for the verdicts and the temp folder of a mutant
- `internal/language/python/sitecustomize.py` for the swap of a module

**Testable:** Yes

**Certainty:** low — introduces an integration not used here: a config that reads the jest config of the
project through its own `jest-config`, and wraps a transformer of the project

**Blast radius:** low — the run writes into a temp folder, and the last criterion checks the work tree

**Verification:** `go test -tags=unit ./internal/language/typescript/... ./internal/cmd/...` passes

**Depends on:** Task 10

---

### Task 12: Mark the mutants that no jest test runs NOT COVERED

**Behavior:** The one run of a jest project turns on the coverage with a `json` reporter into the temp folder,
for the changed files of the project, and the same istanbul coverage as for vitest marks the mutants that no
test runs.

**Acceptance Criteria:**
- [ ] A mutant of a jest project gets NOT COVERED by the rules of task 8: a statement that no test ran, a
      function that never ran, and a changed file that no test loads
- [ ] The coverage run is the one run of the project before the mutants, and stays the baseline of the limit
- [ ] The coverage covers only the changed files of the project, and writes nothing into the work tree: a
      `coverage` folder that the project already has stays the same, also when its jest config names it

**Affected Files/Modules:**
- `internal/language/typescript/jest.go` — the coverage command
- `internal/language/typescript/mutants.jest.config.cjs` — the coverage options
- `internal/language/typescript/adapter_test.go` — jest scenarios in the `"uncovered"` group

**Patterns to Follow:**
- `task:8`

**Testable:** Yes

**Certainty:** high — repeats the coverage of task 8, with the coverage flags of jest

**Blast radius:** high — a coverage run whose reports folder stays in the project overwrites the `coverage`
folder of the user (a destructive write into the work tree)

**Verification:** `go test -tags=unit ./internal/language/typescript/...` passes

**Depends on:** Task 11

---

### Task 13: Test jest projects end to end

**Behavior:** The end-to-end tests run the binary against small jest projects, and against a repository with a
vitest project and a jest project.

**Acceptance Criteria:**
- [ ] `e2e/testUtils.ts` makes a git repository with a TypeScript project that uses jest, from one install of
      pinned packages that `globalSetup.ts` and `e2e/Dockerfile` make
- [ ] `e2e/tests/typescript.test.ts` checks, against jest fixtures: a swap that lives with equal values and
      dies with different values; a branch that no test enters; a red suite that exits 2; an untracked file
      with `git status --porcelain --ignored` the same after the run; and `rerun` with the verdict of the run
- [ ] A repository with a vitest project and a jest project gets the verdicts of each in one run

**Affected Files/Modules:**
- `e2e/testUtils.ts`, `e2e/globalSetup.ts`, `e2e/Dockerfile` — the jest install
- `e2e/tests/typescript.test.ts` — the jest fixtures

**Patterns to Follow:**
- `task:10`

**Testable:** Yes

**Certainty:** high — repeats the vitest end-to-end tests of task 10 with a jest install

**Blast radius:** low — test code only

**Verification:** `task test:e2e` passes

**Depends on:** Task 12

---

### Task 14: Document TypeScript and JavaScript

**Behavior:** The documents tell a user how to run mutants on TypeScript and JavaScript code, and tell a
developer how the adapter, the scan and the two frameworks work.

**Acceptance Criteria:**
- [ ] `README.md` names TypeScript and JavaScript with vitest or jest, and what they need
- [ ] `docs/install.md` lists what a TypeScript project needs: Node, the dependencies of the project
      installed, and a coverage provider for vitest
- [ ] `docs/usage.md` has a TypeScript section (projects, the two frameworks and how a project gets one,
      `typescript.framework`, the coverage, what runs for each mutant) and `typescript` in the settings of
      `.mutants.yml`
- [ ] `docs/operators.md` has an "In TypeScript" section with the changes in TypeScript and JavaScript, the
      skip rules, and the edits that `Keep` drops in a TypeScript file
- [ ] `docs/design.md` has "The TypeScript runner" for vitest and jest, the filters of TypeScript, the family
      of ast-grep languages, the rules whose type-wrong edits a TypeScript file can still get, the package in
      "Packages", and a "Later" without the TypeScript row
- [ ] `docs/language-adapters.md` tells that a rule for `typescript` also runs for `tsx` and that JavaScript
      files parse as `tsx`, and no longer cites a plan for TypeScript
- [ ] `docs/e2e-tests.md` names `typescript.test.ts`, the TypeScript snapshot, and the install of the
      fixtures' `node_modules`
- [ ] Each relative link in the changed documents points to a file and a heading that exist

**Affected Files/Modules:**
- `README.md`, `docs/install.md`, `docs/usage.md`, `docs/operators.md`, `docs/design.md`,
  `docs/language-adapters.md`, `docs/e2e-tests.md`

**Patterns to Follow:**
- `docs/design.md:596-661` for a runner section
- `docs/usage.md:538-598` for a language section
- `docs/operators.md:74-126` for the changes in one language

**Testable:** No

**Certainty:** high — the Python and Elixir sections of each document give the shape

**Blast radius:** low — documents only

**Verification:** each relative link resolves, and the sections exist

**Depends on:** Task 13

## Summary

- **Total tasks:** 14
- **Ordering:** the order the user asked for, dependency-first. The scan comes first, because the rule pack, the
  skip rules and the names of the adapter all run through it. The rule pack is one task because
  `operator.Load` refuses a pack that misses a required operator. Within vitest, the one run with the real code
  comes before the runner, which needs its baseline, and the runner (the riskiest part, a Vite plugin) comes
  before the coverage. The commands connect TypeScript only after vitest gives each verdict, and the vitest
  end-to-end tests land before jest starts.
- **Assessments:** low certainty for tasks 5, 6, 7 and 11, the parts with no precedent here; high blast radius
  for task 4 (function names in ids), tasks 8 and 12 (a coverage folder in the work tree) and task 9 (the
  `.mutants.yml` contract and the exit code of existing runs).
- **The story's scope, covered:**
  - Part 1, the family of ast-grep languages: task 1. It lives in the scanner, not in the pack or the adapter.
  - Part 2, the rule pack and the skip rules: tasks 2 and 3, with the type-correct filter in task 5.
  - Part 3, the adapter: tasks 4 and 5 (names, filters), task 6 (projects, framework, binary).
  - Part 4, vitest: tasks 6, 7 and 8.
  - Part 5, jest: tasks 11 and 12.
  - Part 6, config and commands: task 9, with `jest` added in task 11.
  - Part 7, tests and documents: the tests of each task, tasks 10 and 13 end to end, task 14.
- **Changed from the story's words:** the setting is `typescript.framework`, not `typescript.runner`,
  because "runner" names `mutant.Runner` in this repository.
- **Decisions the story left open,** each in a criterion: a scan reads no `sgconfig.yml` of the repository
  (task 1); an unannotated TypeScript function gets no RETURN_EMPTY, and a TypeScript file gets no
  NAMED_VALUE_REMOVE (task 5); a project without a framework or without tests gives NOT COVERED, not an error
  (task 6); a project with both frameworks and no setting stops the run (task 11); vitest workspaces and jest
  `projects` stop the run (tasks 6 and 11).
- **Deferred:** test selection, TypeScript in the regression test, see Boundaries.
