# Commands, Flags and Settings of mutants

This page lists each command of `mutants`, its flags and its exit codes, the formats of its reports, and the
settings that a repository keeps in `.mutants.yml`. The [README](../README.md) shows a first run.

## The lines that a run tests

`mutants run` makes mutants only on the changed lines:

```mermaid
gitGraph
    commit id: "A"
    commit id: "B, the merge base"
    branch your-branch
    commit id: "C"
    commit id: "D, HEAD"
    commit id: "changes that you did not commit" type: HIGHLIGHT
    checkout main
    commit id: "E, origin/HEAD"
```

In this example, the run tests the lines that changed from B to the work tree. E came to the base after B,
so its lines do not count.

- It compares the work tree with the merge base of `HEAD` and the base. The merge base is the point where
  the branch left the base, so commits that land on the base later do not count.
- The base is `origin/HEAD`, unless `--base` or `.mutants.yml` sets another one.
- It includes the lines that you did not commit, and each line of an untracked file.
- `mutants run --base HEAD` tests only the changes that you did not commit.
- `mutants run --all FOLDER...` tests each line of the files in each folder, tracked or untracked.
  `FOLDER/...` adds the subfolders.
- `mutants run --only FILE` makes mutants only on the changed lines of `FILE`. Give `--only` one time for
  each file, with the path from the root of the repository. The whole diff still decides which callers
  changed, so a mutant still runs with the tests of a changed caller, and a proposal can still touch each
  changed line. Use it after a fix, to test again only the files that the fix changed.
- In Go, a line whose only change is the amount of white space in it does not count, for example a line
  that `gofmt` aligns again. In Python, such a line counts, because indentation changes what the code does.

A mutant runs when its change touches a changed line. `mutants` never writes to the work tree or to the git
index. When the changed lines give no mutant, it says so in one line, with the reason:

```text
no mutant: no operator changes the 13 changed lines in 1 file, and 2 changed lines are in 1 test file (base 1a2b3c4d5e)
no mutant: the 9 changed lines are in 1 test file (base 1a2b3c4d5e)
no mutant: no changed line in a file that mutants tests (base 1a2b3c4d5e)
```

The line counts the changed lines of the test files apart, because a test file gets no mutant. A change only
to the text of a string, such as a prompt, gives the first line.

## Commands

| Command | Does |
| --- | --- |
| `mutants run` | runs the mutants of the changed lines |
| `mutants run --all FOLDER...` | runs the mutants of each line in the folders |
| `mutants rerun ID` | runs one mutant again, by its id, with no cache |
| `mutants operators` | lists each operator of each language, whether it runs by default, and its rules |
| `mutants config init` | writes a first `.mutants.yml`, see [Settings in .mutants.yml](#settings-in-mutantsyml) |
| `mutants version` | prints the version, see [docs/install.md](install.md) |
| `mutants update` | installs the latest release, see [docs/install.md](install.md) |

## Flags of mutants run

| Flag | Does |
| --- | --- |
| `--base REF` | compares with the merge base of `HEAD` and `REF`. The default is `origin/HEAD`. |
| `--all FOLDER...` | tests each line of the files in each folder |
| `--only FILE` | makes mutants only on the changed lines of `FILE`, a path from the root of the repository. Give it one time for each file. It does not go with `--all`. |
| `--workers N` | tests `N` mutants at the same time. The default is 4. |
| `--limit DURATION` | stops the whole run after this time, prints the mutants that have a status, and exits with 124 |
| `--build-limit DURATION` | the least time for the build of one mutant. The default is 2 minutes. See [Time limits](#time-limits). |
| `--tags a,b` | the build tags for `go list`, for the coverage run and for each build |
| `--operators=-NAME,+NAME` | `-NAME` takes an operator out, `+NAME` adds one, and `NAME` with no sign runs only the named operators. `none` runs no operator, for example to run only `--proposals`. A run with no operator, no proposal and no `--caller-gaps` exits with 2. |
| `--format rows\|json` | prints rows, or one JSON document. The default is rows. |
| `--json PATH` | also writes the JSON report to `PATH` |
| `--stryker PATH` | also writes the Stryker report to `PATH` |
| `--proposals PATH` | also runs the mutants that the file proposes. See [Proposed mutants](#proposed-mutants). |
| `--proposals-anywhere` | accepts a proposal also on a line that the diff does not change. It needs `--proposals`. |
| `--caller-gaps` | also finds the changed statements that no test of a changed caller runs. See [Caller gaps](#caller-gaps). |

## Flags of mutants rerun

`mutants rerun` takes the id in `[ ]` at the end of a row, with or without the `[ ]`:

```shell
mutants rerun 'internal/order/handler.go:(*Handler).accounts:BRANCH_IF#1'
```

It finds the mutant with all the rules of its operator, also an operator that is off by default. It needs
no diff to find the mutant, so it also works after a commit. It reads the changes against the base only to
find the [tests of a changed caller](#tests-of-a-changed-caller), so give it the `--base` of the run. When it
cannot read the changes, it says so on stderr and uses only the tests of the package of the mutant. It
prints one row, and the detail of the status below the row. When the tests fail with the real code, it prints
their output, and then a last line, so that the reason stays when you cut the output with `tail`:

```text
NO VERDICT: the tests of example.com/shop/calc fail with the real code, without the mutant
```

| Flag | Does |
| --- | --- |
| `--base REF` | finds the changed callers against the merge base of `HEAD` and `REF`. The default is `origin/HEAD`. |
| `--tags a,b` | the build tags for `go list`, for the coverage run and for the build |
| `--build-limit DURATION` | the least time for the build of the mutant |
| `--json PATH` | also writes the [JSON report](#the-json-report) of the one mutant to `PATH`, with the test file of a kill |

## Exit codes

Each command exits 2 for a usage error, for example a flag that it does not know.

| Command | Code | Meaning |
| --- | --- | --- |
| `mutants run` | 0 | no mutant survived |
| | 10 | at least one mutant survived, the run found a caller gap, or the run rejected a proposal |
| | 1 | no mutant survived, but at least one mutant has no verdict, such as INFRA ERROR or UNSTABLE. Run each one again with `mutants rerun`. |
| | 124 | the run reached `--limit` |
| | 2 | a usage error or a tool error, for example a test that fails with the real code, or a file of proposals that `mutants` cannot read |
| | 130 | an interrupt or SIGTERM stopped the run |
| `mutants rerun` | 0 | a test killed the mutant, or the mutant is EQUIVALENT |
| | 10 | the mutant lived, or no test runs its line |
| | 1 | no verdict: the mutant timed out, did not build, or the computer stopped it, a test failed and then passed, the proposal of the mutant does not fit the code, or the tests fail with the real code |
| | 2 | the text is not a mutant id, no mutant has this id, a usage error or a tool error before the mutant runs, for example a key of `.mutants.yml` that `mutants` does not know, or a `--json` file that it cannot write |

## Statuses

| Status | Meaning | Survivor |
| --- | --- | --- |
| KILLED | a test failed | no |
| LIVED | every test passed | yes |
| NOT COVERED | no test runs the line | yes |
| NOT VIABLE | the mutant does not build | no |
| TIMED OUT | the tests ran past their time limit two times | no |
| INFRA ERROR | the computer stopped the run, for example when it had no more memory, or the build ran past its limit. In Go, also tests that passed and wrote a file in the work tree, such as a new snapshot: the detail names the file, so that you can remove it. | no |
| UNSTABLE | a test failed with the mutant, and the same tests passed when they ran again. The detail gives the failure of the first run. | no |
| EQUIVALENT | every test passed, and an entry of `.mutants/equivalent.yml` gives the reason why no test can kill the mutant. The detail gives the reason. See [Equivalent mutants](#equivalent-mutants). | no |

A package whose tests fail with the real code stops the run with exit code 2, because its mutants cannot get
a verdict.

## Rows

The rows are the default output. They show only the mutants that need a look, grouped by status:

```text
LIVED:
  internal/order/handler.go:42 BRANCH_IF: { return nil, fmt.Errorf("load the accounts ... -> {}  [internal/order/handler.go:(*Handler).accounts:BRANCH_IF#1]
    and 1 mutant inside it that no test runs
NOT COVERED:
  package cmd/report has no test files: 12 mutants
  internal/order/payment.go:17 RETURN_EMPTY: Payment{ID: id, Amount: amount} -> Payment{}  [internal/order/payment.go:newPayment:RETURN_EMPTY#1]
    and 2 mutants inside it that no test runs
mutants: 81, killed: 64, lived: 1, not covered: 15, not viable: 1 (base 1a2b3c4d5e)
```

- Each row gives the file and the line, the operator, the code before and after the change, and the id.
- A row cuts the code at 40 characters. When the code is long, the row starts a few words before the
  first difference, so that you see the difference.
- An empty replacement shows as `(nothing)`.
- A package with no test files gives one row for all its mutants. When the package has test files that need
  a build tag that the run does not name, the row names the tag:
  `the test files of package store need the tag integration: name it with --tags or go.tags`.
- A NOT COVERED mutant in the code of another survivor has no row of its own. The row of that survivor
  counts it, because that row already tells that no test runs the code. In the example, the BRANCH_IF lives
  because no test makes the call fail, so no test runs the `fmt.Errorf` inside it either. One test that
  makes the call fail kills both.
- The last line counts the mutants of each status, and gives the base.

The progress lines and the messages go to stderr, so they do not mix with a report on stdout.

## Proposed mutants

An agent, or a person, can propose bugs that no operator makes, for example a condition that is too narrow
for the rule of the business. Write each proposal as one JSON object on one line of a file:

```json
{"file": "internal/order/wait.go", "old": "waited && !note", "new": "waited && open && !note", "bug": "a note after the deadline does not stop the close"}
```

| Field | Holds |
| --- | --- |
| `file` | the path of the file from the repository root |
| `old` | the exact text to replace. It must occur once in the file. |
| `new` | the text that takes its place, or `""` to remove `old` |
| `bug` | the bug that the edit puts in the code, in one sentence |
| `ref` | optional: a text that the JSON report gives back on the mutant, so a tool can match each result to its source, for example a review finding |

Then give the file to the run:

```shell
mutants run --proposals proposals.jsonl
```

- Each proposal whose edit touches a changed line becomes a mutant with the operator `PROPOSED`. Its row
  shows the bug in place of the code.
- Each other proposal is rejected. The rows list it under `REJECTED PROPOSALS` with its reason, for
  example `old found 3 times` or `not on a changed line (--proposals-anywhere accepts it)`.
- The last line counts the proposals: `proposals: 7 accepted, 1 rejected`.
- A rejected proposal makes the run exit with 10, as a survivor does, because no test checked its bug.
- Proposals with the same edit make one mutant. Each of them counts as accepted, and the mutant carries the
  `ref` of each in `refs` in the JSON report. A rejected proposal keeps its `ref` in the JSON report too.
- `--proposals-anywhere` accepts a proposal on any line, for example to check a review finding about a test
  that the diff made weaker, or to move a new check above an old one. The operators still mutate only the
  changed lines.
- The number in the id of a proposed mutant comes from `old` and `new`, so the id stays the same when the
  other proposals change.
- `mutants` keeps the accepted proposals in the git folder, so `mutants rerun ID` works without the file.
  When `old` does not occur once in the file any more, `rerun` exits with 1 and says that the proposal does
  not fit the code.

`mutants` never calls a model itself. The agent that proposes the bugs writes the file.

## Caller gaps

A change can wire new code of one package into another changed package while the tests of the caller use a
fake, so no test runs the new code from the caller. `--caller-gaps` finds these lines:

```shell
mutants run --caller-gaps
```

```mermaid
flowchart LR
    subgraph handler["package handler, changed"]
        W["a changed line calls gate.New"]
        HT["the tests of handler"]
    end
    subgraph gate["package gate, changed"]
        A["(*Checker).Allow"]
        GT["the tests of gate"]
    end
    W -- "reaches" --> A
    GT -- "run" --> A
    HT -- "run" --> F["a fake checker"]
```

In this example, the tests of `gate` run `Allow`, so the mutants of `Allow` die. A changed line of `handler`
calls `gate.New`, so `handler` reaches `Allow`. But the tests of `handler` use a fake checker, so no test of
a caller runs `Allow`. The changed statements of `Allow` are a caller gap.

- A caller is a changed package that imports another changed package. A package with no test file, such as
  the main package of a command, is not a caller, because no test of it can run the code.
- `mutants` runs the tests of each caller one more time, and follows the code that the changed lines of the
  caller reach.
- A caller gap is a changed statement that the tests of its own package run, but that no test of a caller
  runs.
- When the changed lines of a caller call only an interface of the caller, the caller gives no gap.
- A method of a value that the caller gets from a constructor counts only when the caller calls a method with
  that name, also through an interface.
- A statement inside an `if err != nil` branch is not a gap.

The rows list the gaps under `CALLER GAPS`, by function, and a last line counts them:

```text
CALLER GAPS:
  gate/gate.go:16-17,19 (*Checker).Allow, not run by the tests of handler
mutants: 3, killed: 2, lived: 1 (base 1a2b3c4d5e)
caller gaps: 1
```

A run that stops at `--limit` before the check ends lists no caller gaps. A run whose changed files are only
in Python, Elixir or TypeScript also lists none, because the check looks at Go code only. A run that finds a caller gap exits
with 10. The check is off by default. Turn it on for each run with
`caller_gaps: true` in `.mutants.yml`.

## Tests of a changed caller

The tests of a package can leave a function out when the tests of a package that calls it run it. For each Go
mutant that the tests of its own package do not run, `mutants` looks at the tests of each changed caller:

- A caller is a changed package that imports the package of the mutant, as for [caller gaps](#caller-gaps).
- When the tests of a caller run the line of the mutant, the mutant is not NOT COVERED. `mutants` builds the
  tests of the caller with the mutant, and runs them. A test that fails kills the mutant.
- When the tests of each such caller pass, the mutant lives, and its detail names the callers:
  `only the tests of handler run it`.
- A caller that did not change does not count. `mutants rerun` finds the changed callers against its
  `--base`.
- The tests of each caller run one time for the coverage, and the check for caller gaps uses the same run.

## Mutant ids

An id has this shape:

```text
<file from the repository root>:<function>:<operator>#<n>
internal/order/handler.go:(*Handler).accounts:BRANCH_IF#1
```

`n` counts the mutants of that operator in that function, in the order of the code. So a change in another
function does not change the id, and the id is the same with `--base HEAD` and with the base of the branch.
For a proposed mutant, `n` comes from the text of its edit.

## The JSON report

`--format json` prints one JSON document, and `--json PATH` writes the same document to a file. It holds
each mutant, also the killed ones:

```json
{
  "base": "4eea6345364a533490b97b7ed4d7b188d1c99e5c",
  "mutants": [
    {
      "id": "shop/discount.go:Discount:CONDITIONALS_BOUNDARY#1",
      "file": "shop/discount.go",
      "line": 5,
      "column": 5,
      "operator": "CONDITIONALS_BOUNDARY",
      "status": "KILLED",
      "original": "total >= 100",
      "replacement": "total > 100",
      "detail": "--- FAIL: TestDiscount (0.00s)",
      "testFile": "shop/discount_test.go",
      "internalTest": true
    }
  ]
}
```

`detail` tells why the mutant has its status, for example the test that failed or the build error. It is
not there when the status has no detail.

For a Go mutant that a test killed, `testFile` names the file that declares the first test that failed.
`internalTest` is true when that file is in the package of the mutant, for example `package shop` and not
`package shop_test`. Such a test can read the names that the package does not export, so it can check the
code and not the behaviour. Read the test of each such kill. A test of a caller in another package is never
internal. For a TypeScript mutant that a test killed, `testFile` names the test file of the first test that
failed, and the mutant has no `internalTest`. Python and Elixir mutants have neither field.

`bug` holds the bug of a proposed mutant. `inside` holds the id of the survivor that holds a NOT COVERED
mutant, as the rows show it under that survivor. A mutant that no other survivor holds has no `inside`.

With `--proposals`, the document also holds `proposals`, with the number of accepted proposals and each
rejected proposal with its reason:

```json
"proposals": {
  "accepted": 7,
  "rejected": [{"file": "a.go", "old": "return", "new": "", "bug": "the case never closes", "reason": "old found 3 times"}]
}
```

With `--caller-gaps`, the document also holds `callerGaps`, also when the run found none. A run that stops
at `--limit` before the check ends has no `callerGaps`.

```json
"callerGaps": [{"file": "gate/gate.go", "function": "(*Checker).Allow", "lines": [16, 17, 19], "callers": ["handler"]}]
```

With a stale entry in the list of [equivalent mutants](#equivalent-mutants), the document also holds
`staleEquivalents`, with the file and the line of each such entry:

```json
"staleEquivalents": [{"file": ".mutants/equivalent.yml", "line": 1, "id": "shop/discount.go:Discount:RETURN_EMPTY#1", "original": "total", "replacement": "0", "reason": "no caller reads the discount of an empty order"}]
```

The JSON encoder writes `<`, `>` and `&` in strings as `\u003c`, `\u003e` and `\u0026`, and a JSON parser
reads them back as the same characters.

## The Stryker report

`--stryker PATH` writes version 2 of the
[mutation-testing-elements](https://github.com/stryker-mutator/mutation-testing-elements) report format.
Its HTML viewer shows each mutant in the code of its file.

## Settings in .mutants.yml

A repository can keep its settings in `.mutants.yml` at its root. A flag wins over the file. To keep the
settings out of the repository, see [Settings that git does not track](#settings-that-git-does-not-track).

`mutants config init` writes a first `.mutants.yml` at the root of the repository:

- `base` is the default branch of origin, such as `origin/main`, when the clone knows it.
- `go.tags` lists the build tag of the test files when they need one tag, such as `unit`. When they need
  more than one, the file lists each tag with its number of files, and you choose. A tag such as
  `integration` can need a service, such as a database.
- Each other setting is a comment.

`mutants config init` does not replace a `.mutants.yml` that exists, and then it exits with 2.

```yaml
base: origin/main
workers: 4
operators: [-ERROR_CAUSE_REMOVE]
exclude: ["**/*_gen.go", "vendor/**"]
caller_gaps: true
go:
  tags: [unit]
  zero_functions: [maybe.None, money.Zero]
  exclude_types: [Fake*]
python:
  command: [uv, run, python]
elixir:
  confirm_kills: true
  reuse_vm: true
typescript:
  framework: vitest
```

| Key | Does |
| --- | --- |
| `base` | the base of the changed lines, as `--base` |
| `workers` | the number of mutants that run at the same time, as `--workers` |
| `operators` | the operators, as `--operators`. The names are the same in each language. |
| `exclude` | the files that get no mutant, as globs from the repository root. `["**/*.py"]` leaves a language out of each run. |
| `caller_gaps` | `true` looks for caller gaps in each run, as `--caller-gaps` |
| `go.tags` | the build tags, as `--tags` |
| `python.command` | the command that starts the Python of a project, in the folder of the project. See [Python](#python). |
| `elixir.confirm_kills` | `true` runs the tests of a mutant again after a kill, as in Go and Python, and gives UNSTABLE when they pass. It is off by default, because each second run starts a new VM. See [Elixir](#elixir). |
| `elixir.reuse_vm` | `true` tests the mutants in VMs that load the application and the tests one time, and a new VM checks each mutant that lives in the code that runs before the tests: when the application starts, or when a test file compiles. It is experimental and off by default. See [Elixir](#elixir). |
| `typescript.framework` | the test framework of each TypeScript and JavaScript project, `vitest` or `jest`. Without it, each project names its own. See [TypeScript and JavaScript](#typescript-and-javascript). |
| `go.zero_functions` | the functions that return the zero value of their type, as `package.Function`. `NAMED_VALUE_REMOVE` skips a field or a map entry whose value is a call of one of them, and `RETURN_EMPTY` skips a struct literal whose fields are all such calls, because the change gives the same value. Use the name of the package, not its path. |
| `go.exclude_types` | the types that get no mutant, as globs of the name of the type, such as `Fake*`. A method of such a type, and a function that returns one, get no mutant. Use it for the fakes that live in a file that is not a test file, so that the tests of other packages can use them. |

The settings of one language are under the key of the language, such as `go`. An unknown key is an error
that names the key, its line and the known keys.

### Settings that git does not track

Put the settings that only your work uses in `mutants.yml` in the git folder that all work trees of the
clone share. `git rev-parse --git-common-dir` gives that folder, for example `.git`:

```sh
mutants config init
mv .mutants.yml "$(git rev-parse --git-common-dir)/mutants.yml"
```

- Git does not track the file. One file serves the main work tree and each linked work tree, for example a
  work tree of `git worktree add`.
- An error in `mutants.yml` names its path, for example `unknown key workerz in .git/mutants.yml (line 1)`.

`mutants run` and `mutants rerun` find the settings in this order. They read one file at most, so the
settings of the two files do not merge:

```mermaid
flowchart TD
    START["mutants run or mutants rerun, in the main work tree or in a linked work tree"] --> ROOT{".mutants.yml at the root of the work tree?"}
    ROOT -- no --> SHARED{"mutants.yml in the git folder that the work trees share?"}
    SHARED -- yes --> READSHARED["read mutants.yml"]
    SHARED -- no --> NONE["no settings"]
    ROOT -- yes --> BOTH{"mutants.yml in the git folder that the work trees share?"}
    BOTH -- yes --> IGNORE["write on stderr: mutants ignores mutants.yml, because .mutants.yml exists"]
    BOTH -- no --> READROOT["read .mutants.yml"]
    IGNORE --> READROOT
    READSHARED --> FLAGS["a flag wins over a setting, and a setting wins over the default"]
    NONE --> FLAGS
    READROOT --> FLAGS
```

## Your own operators

A repository can add its own operators as [ast-grep](https://ast-grep.github.io) rules with a `fix`. Put
each rule in a YAML file in `.mutants/operators/go/`:

```yaml
id: NIL_MAP
language: go
rule:
  pattern: map[$K]$V{}
fix: nil
```

- The operator is the part of the id before the first `/`. So the rules `NIL_MAP/empty` and `NIL_MAP/make`
  make one operator, `NIL_MAP`.
- A rule with the id of a standard rule replaces that rule.
- A rule that binds `$$$EDIT` replaces only the text of those nodes. For example, `pattern: 'if $C { $$$EDIT }'`
  with `fix: return` replaces the statements of the body, and keeps the `if` and the braces.
- A rule with `metadata: {default: off}` runs only when `--operators` or `.mutants.yml` names its operator.
- A rule in `.mutants/operators/typescript/` with `language: typescript` also runs on the `.tsx` files and on
  the JavaScript files.
- To keep your rules out of git, put them in `mutants/operators/go/` in the git folder that all work trees
  share, for example `.git/mutants/operators/go/`. `mutants` reads that folder only when
  `.mutants/operators/go/` has no rule, and it says on stderr when it ignores the folder.
  A rule for an operator that is off by default, such as `ERROR_CAUSE_REMOVE`, is also off by default.
- `mutants operators` lists each rule, and the file of each rule that the repository adds.

## Code that mutants skips

A skip rule is an [ast-grep](https://ast-grep.github.io) rule with no `fix`. `mutants` makes no mutant inside
a match of a skip rule, and it does not empty a branch that holds only such matches. The standard skip rules
of Go match a zerolog call that ends in `Msg`, `Msgf` or `Send`, an assignment such as
`logEvent = logEvent.Str("id", id)` that adds fields to the event that it assigns, and an `if` whose branches
hold only such code, when its condition calls no function. The standard skip rules of
Python match a call of a logger, such as `logger.info(...)`, a type annotation, an `if TYPE_CHECKING:` block,
a comparison with `sys.version_info`, a test file, and a file whose first comments say that it is generated.
The standard skip rules of Elixir match a call of `Logger`, a typespec, `import`, `alias` and `require`,
`@compile` and `@dialyzer`, a capture such as `&f/1`, a macro, a guard, `defstruct`, `defexception`, a file in
a `test` folder, and a file whose first comments say that it is generated. The standard skip rules of
TypeScript and JavaScript match a call of `console` or of a logger, such as `logger.info(...)`, a type, such as
an annotation, an interface or a type alias, `as const`, a declaration file such as `index.d.ts`, a test file,
and a file whose first comments say that it is generated.

To skip the calls of another logger, or other code whose change no test can see, put a rule in a YAML file
in `.mutants/skip/go/`:

```yaml
id: slog
language: go
rule:
  kind: call_expression
  has:
    field: function
    regex: ^slog\.(Debug|Info|Warn|Error)$
```

- A skip rule with the id of a standard skip rule replaces that rule.
- To keep your skip rules out of git, put them in `mutants/skip/go/` in the git folder that all work trees
  share, for example `.git/mutants/skip/go/`. `mutants` reads that folder only when `.mutants/skip/go/` has
  no rule.
- A skip rule with a `fix` stops the run with an error, because a skip rule changes no code.

## Equivalent mutants

An equivalent mutant changes the code, but no test can see the change. For example, a swap of two values
that each caller sets to the same value. Such a survivor stays in each run of the branch, so the run never
exits 0. Write it in `.mutants/equivalent.yml`, with the reason:

```yaml
- id: shop/discount.go:Discount:RETURN_EMPTY#1
  original: total
  replacement: "0"
  reason: no caller reads the discount of an empty order
```

| Key | Holds |
| --- | --- |
| `id` | the id of the mutant, from its row or from the JSON report |
| `original` | the code before the change, as `original` in the JSON report |
| `replacement` | the code after the change, as `replacement` in the JSON report. An empty value is an empty replacement. |
| `reason` | why no test can kill the mutant. A reviewer reads it in the diff of the file. |

- **The match.** An entry fits a mutant with the file, the function and the operator of its id, and with the
  same original and replacement. Each run of white space counts as one space. `mutants` does not compare the
  number after `#`, because a new mutant earlier in the function changes that number.
- **The status.** A LIVED mutant that an entry fits is EQUIVALENT, with the reason as its detail. It is not a
  survivor, so it does not change the exit code. The mutant still runs, so a mutant that a new test kills is
  KILLED. A NOT COVERED mutant stays NOT COVERED, because no test runs its line.
- **A stale entry.** A run reads the whole file of each changed line. When it reads the file of an entry with
  the operator of the entry, and no mutant of the file fits the entry, the code changed. The rows then list
  the entry under `STALE EQUIVALENT ENTRIES`, with its line in the file, and the JSON report holds it in
  `staleEquivalents`. Remove the entry, or write it again for the new code. A stale entry does not change the
  exit code.
- **The place.** Without `.mutants/equivalent.yml`, `mutants` reads `mutants/equivalent.yml` in the git folder
  that all work trees share, for example `.git/mutants/equivalent.yml`. When both files exist, it reads only
  `.mutants/equivalent.yml`, and says on stderr that it ignores the other one.
- `mutants rerun` reads the same file, so it gives the same status as the run.

## Python

`mutants` runs the tests of Python code with pytest.

- **The project.** The project of a file is the nearest folder above it with `pyproject.toml`, `setup.cfg`,
  `setup.py`, `pytest.ini` or `tox.ini`, or else the root of the repository. pytest runs in the folder of
  the project, so a repository can hold more than one Python project.
- **The Python of a project.** `python.command` in `.mutants.yml` starts it, for example
  `command: [uv, run, python]`, or `command: [poetry, run, python]` for a venv that Poetry keeps outside the
  project. Without the setting, `mutants` takes `.venv/bin/python` of the project when it exists, and
  `python3` when it does not.
- **pytest and coverage.py.** The environment of the tests must have both. pytest-cov installs coverage.py.
  Without coverage.py, the run stops with exit 2, and the message names the project.
- **The code of the repository.** The tests must import the files of the repository, for example through an
  editable install or `pythonpath` in the settings of pytest. A test that imports a copy in `site-packages`
  tests no mutant.
- **The tests of a mutant.** `mutants` runs the tests of each project one time with coverage.py, and then
  gives each mutant only the tests that run its line. A line that runs when its module loads, such as a
  constant, runs each test of the project.
- **pytest-xdist.** `mutants` turns pytest-xdist off, because its own workers already test mutants at the
  same time. When `addopts` holds `-n`, pytest stops with a usage error. Take `-n` out of `addopts`.
- **Limits.** A comparison chain such as `0 < x < 10` gets no `CONDITIONALS_BOUNDARY` or
  `CONDITIONALS_NEGATION` mutant. A line that runs only in a process that a test starts is NOT COVERED,
  because coverage.py does not measure that process. `--caller-gaps` looks at Go code only.

## Elixir

`mutants` runs the tests of Elixir code with `mix test`, in `MIX_ENV=test`.

- **The project.** The project of a file is the nearest folder above it with `mix.exs`, for example an app in
  `apps/` of an umbrella. `mix test` runs in the folder of the project, so a repository can hold more than one
  Mix project. A file in no Mix project gets NOT COVERED.
- **The files.** `mutants` changes the `.ex` files, and no `.exs` file, such as a test, a config or `mix.exs`.
- **The build.** `mutants` runs `mix compile` one time for each project, before the first mutant. The build
  goes to `_build` of the project, as with `mix test`. The project must have its dependencies, for example from
  `mix deps.get`. A project that does not compile stops the run with exit 2.
- **The tests of a mutant.** `mutants` runs the tests of each project one time with `:cover`, to find the
  lines that no test runs. Each other mutant runs each test of its project, and stops at the first failure.
  An alias for `test` in `mix.exs`, such as one that creates the database, runs as it does for `mix test`.
- **The database.** The workers run the tests of more than one mutant at the same time, against the same test
  database. When the tests of a project cannot run two times at the same time, use `--workers 1`. With
  `elixir.confirm_kills: true`, a test that fails only when another worker uses the database gives UNSTABLE,
  because it passes when it runs again.
- **One run of a kill.** A kill does not run the tests again, unless `elixir.confirm_kills` is `true`. Each
  run starts a new VM, which costs about 2 s on a Phoenix app, so the second run makes a run much longer.
- **Reused VMs (experimental).** With `elixir.reuse_vm: true`, each worker keeps a VM for each project. The VM
  starts the application, loads the tests and runs them one time. For each mutant, it then loads the mutant,
  runs the tests, and loads the real code again. A mutant that lives in such a VM runs again in a new VM
  when a module of its file loaded before the first test, while the application started or a test file
  compiled, such as a function that a macro calls. That code ran before the mutant loaded. The VM does not run the `test` alias, so the
  coverage run must create the database first, as it does. When the tests fail in a VM, or the VM stops, the
  mutants of the project run in a new VM each, as without the setting. The reused VMs are about 2.5 to 4
  times as fast for code that the tests call. They are no faster for code that runs while the test files
  compile, such as the code that a macro or a sigil calls, because each such mutant that lives runs again in
  a new VM.
- **One order.** `mutants` runs the tests with `--seed 0`, so the tests run in the same order in each run.
- **Limits.** A mutant of a macro, a guard or the defaults of a struct gets no row: a module that uses them
  keeps the code that it got when it compiled. A program that a test starts through a port, such as with
  `System.cmd`, stays alive after the time limit of a mutant when it does not read its input, as after
  `mix test`. `--caller-gaps` looks at Go code only.

## TypeScript and JavaScript

`mutants` runs the tests of TypeScript and JavaScript code with vitest or jest.

- **The files.** `mutants` changes the files with the extensions `.ts`, `.tsx`, `.mts`, `.cts`, `.js`, `.jsx`,
  `.mjs` and `.cjs`. It makes no mutant in a declaration file such as `index.d.ts`, in a test file
  (`*.test.*`, `*.spec.*`, and each file in `__tests__` or `__mocks__`), or in a file whose first comments say
  that it is generated.
- **The project.** The project of a file is the nearest folder above it with `package.json`, for example a
  package of a monorepo. The tests run in the folder of the project, so a repository can hold more than one
  project, also a vitest project and a jest project. A file in no project gets NOT COVERED.
- **The framework of a project.** A project uses vitest when its `package.json` names `vitest` in
  `dependencies` or `devDependencies`, or when its folder holds a vitest config, such as `vitest.config.ts`. It
  uses jest when its `package.json` names `jest` or has a `jest` key, or when its folder holds a jest config,
  such as `jest.config.ts`. Each mutant of a project that names neither gets NOT COVERED. A project that names
  both stops the run with exit 2: set `typescript.framework` in `.mutants.yml` to `vitest` or `jest`, and the
  setting then gives the framework of each project.
- **The binary of the framework.** `mutants` runs `node_modules/.bin/vitest` or `node_modules/.bin/jest` of
  the project, or of the nearest folder above it, up to the root of the repository. So the project must have
  its dependencies, for example from `npm install`. Without the binary, the run stops with exit 2.
- **The config of the project.** vitest runs with the vitest config of the project, or with its vite config
  when it has no vitest config. jest runs with the jest config of the project, from the `jest` key of
  `package.json` or from a config file, also `jest.config.ts`, and with each `transform` of the config, or with
  `babel-jest` when it has none. `mutants` writes its own config into a temp folder. That config loads the
  config of the project, and changes only what the run needs. A vitest workspace, a vitest config with
  `test.projects` and a jest config with `projects` stop the run with exit 2, because `mutants` does not run
  more than one project from one config.
- **The coverage.** `mutants` runs the tests of each project one time with the real code, with the coverage of
  the changed files of the project, to find the statements and the functions that no test runs. vitest takes
  the coverage from `@vitest/coverage-v8` or `@vitest/coverage-istanbul`, from the one that the project
  installed. Without either, the run stops with exit 2. jest takes its coverage with babel, also when the
  config of the project chooses `v8`. The coverage goes to a temp folder, so the `coverage` folder of the
  project stays the same, and the thresholds of the project do not apply. When a test fails with the real
  code, the run stops with exit 2, and the message names the project. A project with no test files gets NOT
  COVERED.
- **The tests of a mutant.** Each mutant runs each test of its project in one worker of the framework, and
  stops at the first test file that fails. vitest gets the mutated source from a Vite plugin, and jest gets it
  from a transformer that then calls the transformer of the project, so the file in the project does not
  change. The run sets `CI=true` for vitest and `--ci` for jest, so a snapshot that the project does not hold
  fails its test and gives no snapshot file.
- **NOT VIABLE.** A mutant is NOT VIABLE when vitest cannot transform its file, or when jest cannot load a test
  file because of a TypeScript error or because babel cannot parse its file. A mutant that throws when its module
  loads is KILLED, also with a `SyntaxError`, such as one of `JSON.parse`.
- **Types.** In a TypeScript file, `mutants` drops a change that the declared types show to be wrong, such as
  an empty string in a function that returns a number. [docs/operators.md](operators.md#in-typescript) lists
  these changes. A JavaScript file gets each change.
- **Limits.** `mutants` runs the binary of the framework, not the `test` script of `package.json`. An option
  that the script gives, such as `NODE_OPTIONS=--experimental-vm-modules` for jest with ES modules, must be in
  the environment of `mutants`. jest measures the coverage only of the files under its `rootDir`, so each
  mutant of a changed file outside `rootDir` runs, also when no test runs that file. `--caller-gaps` looks at
  Go code only.

## Time limits

| Limit | Value |
| --- | --- |
| The build of one mutant | 3 × the time of the build of the real code of its package, and at least `--build-limit` |
| The tests of one mutant | 3 × the time of the tests of its package with the real code, plus 5 s |
| The whole run | `--limit`, with no limit by default |

The load of the computer can grow during a run. So a mutant whose tests run past their limit runs one more
time with twice the limit. It is TIMED OUT only when the second run also runs past the limit.

## Workers

| Setting | Default | Notes |
| --- | --- | --- |
| `--workers` | 4 | each worker tests one mutant at a time |
| `-p` in `GOFLAGS` | 2 | for each build, unless you set `GOFLAGS` |
| `GOMAXPROCS` of the tests | the number of CPUs ÷ the number of workers | so the tests of all the workers do not use all the CPUs at the same time |
