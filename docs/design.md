# Design

`mutants` finds weak tests in the lines that a branch changes. It makes one small change to the code at a
time, a mutant, and runs the tests after each one. When the tests still pass, the mutant lives, and that
shows a behaviour that no test pins.

Go is the first language, Python is the second, and Elixir is the third. ast-grep finds the code to change,
and `mutants` runs the tests and reports the result. The design keeps the language out of the core, so that a
new language needs a rule pack and a language adapter, and no change to the core.
[docs/language-adapters.md](language-adapters.md) tells how to add one.

## What it must do

Each requirement comes from a fault that a measurement of five Go mutation tools found on a large Go
monorepo (1,652 packages): gremlins, mutago, gomutants, mutest and togi. This document calls it the measured
monorepo. Later measurements ran `mutants` on pull requests of the same monorepo, and this document calls them
the measured PRs.

| Requirement | The fault that it prevents |
| --- | --- |
| Mutate only the lines that the branch changes. | On whole packages, 138 of 143 survivors were in code that the branch did not change. |
| Read the diff with fixed prefixes. | With `diff.mnemonicPrefix` set, git prints `+++ w/<path>`. gomutants, mutago and togi then found no changed line, and each reported a clean result with exit 0. |
| Count uncommitted and untracked lines. | A developer or an AI coding agent runs `mutants` before the commit, on a change that is not committed yet. togi reads only `<base>..HEAD`, and no tool reads untracked files. |
| Never write into the work tree or the index. | gomutants, mutago and togi left report or lock files in the project root. mewt and universalmutator write each mutant into the real file. |
| Find each package with `go list`. | gremlins matches the folder name to the package name. Where they differ, it ran the wrong package and reported every mutant as killed. That was 31 % of the packages. |
| Keep a test failure, a build failure, a timeout and a host failure apart. | mutago and gremlins count every exit code 1 as a kill, and both reported false kills. |
| Run each mutant fresh. | mutago lets Go's test cache answer, and its first and second runs gave different verdicts. |
| Stop the whole process group at the limit, and set the limit from a baseline. | gremlins left a test process alive. togi waits a fixed 30 s, so a small module with hangs took 132 s, against 42 s with a limit from a baseline. |
| Test every mutant by default. | togi tests 20 mutants by default, and it took a sample of 20 from 107. |
| Make the mutants that no tool makes. | No measured tool swaps two values of the same type, or stops a loop after its first item. Both shapes hid real test gaps. |
| Run one mutant again, with clear exit codes. | An agent or a reviewer checks one survivor at a time, after a new test. |
| Give the same verdicts in two runs. | gomutants did, in 4 of 4 pairs. mutago did not, in 0 of 3. |

## Where it runs

`mutants` is a command. A developer, a reviewer or an AI coding agent runs it at three points of the work on
a branch:

```mermaid
flowchart TD
    subgraph CHANGE["1. after each change, before the commit"]
        direction LR
        T1["the tests pass"] --> M1["mutants run --base HEAD"]
        M1 -- "LIVED or NOT COVERED rows" --> F1["add a test, or write down why no test is needed"]
        F1 --> R1["mutants rerun ID"]
        R1 --> C1["commit"]
    end
    subgraph REVIEW["2. before the review of the branch"]
        direction LR
        M2["mutants run --format json"] --> L["read each survivor"]
        L -- "a gap in the tests, with its mutant id" --> R2["3. mutants rerun ID"]
    end
    C1 --> M2
```

1. **After each change, before the commit.** `--base HEAD` limits the run to the lines that are not committed
   yet, so the run stays short enough to follow each small step. Each survivor gets a test, or a note that
   says why no test is needed.
2. **Before the review of the branch.** The default base is the point where the branch left `origin/HEAD`, so
   the run covers each line that the branch changes, committed or not. `--format json` gives each survivor,
   with its mutant id, to a tool or an agent.
3. **To check one survivor.** `mutants rerun ID` runs that one mutant again. It exits 10 when the mutant lives
   and 0 when a test kills it, so a script or an agent gets the verdict from the exit code, and needs no
   judgement. A reviewer can name a gap in the tests with one id, and the author can show the fix with the
   same id.

## How a run works

```mermaid
flowchart LR
    subgraph FIND["1. find the mutants"]
        direction TB
        A["changed lines<br/>git diff --merge-base, untracked files"] --> C["ast-grep scan<br/>all rules, all changed files"]
        C --> F["filters<br/>Go: go/types"]
        F --> G["ids"]
        G --> E["keep the mutants on changed lines"]
        P["proposals<br/>with --proposals"] --> E
    end
    subgraph RUN["2. run them"]
        direction TB
        CG["caller gaps<br/>with --caller-gaps"] --> H["coverage of each package<br/>NOT COVERED without a test run"]
        H --> I["workers"]
        I --> J["runner<br/>Go: overlay build, then the test binary"]
        J --> K["status of each mutant"]
    end
    subgraph OUT["3. report"]
        direction TB
        L["rows, JSON, Stryker"] --> X["exit code"]
    end
    E --> CG
    K --> L
    class A,E,G,I,K,L,X,P core
    class C astg
    class F,H,J,CG lang
    classDef core stroke:#4a6fd1,stroke-width:3px
    classDef astg stroke:#3f9a55,stroke-width:3px
    classDef lang stroke:#d07a2d,stroke-width:3px
```

A blue border marks a step of the core. A green border marks ast-grep. An orange border marks a step that comes from the adapter of the language.

1. **Changed lines.** `mutants` asks git for the changed lines of the files that an adapter takes (see
   [Changed lines](#changed-lines)). Each file goes to the adapter whose extensions hold the extension of the
   file, so one run tests each language that the diff changes.
2. **Candidates.** For each language, one ast-grep call scans its changed files with the rules of its pack. Each
   match is a candidate edit, with byte offsets and the replacement text.
3. **Filters.** The language adapter drops a candidate that cannot build or that changes nothing (see
   [Filters](#filters)).
4. **Ids.** Each candidate in the changed files gets an id that stays the same when other code moves (see
   [Mutant ids](#mutant-ids)).
5. **Scope.** It keeps a mutant only when its edit touches a changed line.
6. **Proposals.** With `--proposals`, each proposal becomes a mutant, or the run rejects it with a reason
   (see [Proposed mutants](#proposed-mutants)).
7. **Caller gaps.** With `--caller-gaps`, the adapter finds the changed lines that no test of a changed caller
   runs (see [Caller gaps](#caller-gaps)).
8. **Coverage.** The adapter of each language gets the mutants of its files and the changed lines. One
   coverage run for each package marks the mutants that no test runs. For a Go mutant that the tests of its
   own package do not run, the tests of a changed caller can run it (see
   [Tests of a changed caller](#tests-of-a-changed-caller)). The other mutants are NOT COVERED, and they do
   not run.
9. **Run.** The workers give each mutant to the runner of its language. The runner returns a status. A LIVED
   mutant that an entry of the list of [equivalent mutants](#equivalent-mutants) fits becomes EQUIVALENT.
10. **Report.** It prints the rows, writes the files that the user asks for, and sets the exit code.

### Changed lines

```sh
git -c core.quotePath=false diff --merge-base <base> --unified=0 --inter-hunk-context=0 \
    --no-color --no-ext-diff --no-textconv --no-relative --find-renames \
    --src-prefix=a/ --dst-prefix=b/ -- ':(glob)**/*.go' ':(glob,exclude)<exclude>'...
git ls-files --others --exclude-standard -z -- ':(glob)**/*.go' ':(glob,exclude)<exclude>'...
```

- **`--src-prefix` and `--dst-prefix` fix the prefixes**, so `diff.mnemonicPrefix` and `diff.noprefix` in a
  user config change nothing. The other flags fix the context, the colour, the diff tool, the text
  conversion, `diff.relative` and the rename detection in the same way.
- **`--merge-base`** compares the work tree with the point where the branch left `<base>`. So it reads
  uncommitted lines, and it ignores commits that landed on `<base>` later.
- **Every line of an untracked file counts as changed.** `mutants` reads the list of untracked files. It does
  not add them to the index.
- **The default base** is the merge base of `HEAD` and `origin/HEAD`. `--base` sets it.
- **A name that git quotes** keeps its name: `mutants` reads the C quotes of git, and the tab that git puts
  after a name with a space.
- **`--ignore-space-change`** is on for the files of a language whose indentation does not matter, such as Go.
  A line that `gofmt` aligns again then does not count, and gives no mutant that tests nothing new. Python
  reads the diff without it, because a change of indentation moves a statement into or out of a block.
  `mutants` asks git once for each of the two groups of extensions.
- **`--all FOLDER...`** reads every line of the files in each folder, tracked or untracked, from
  `git ls-files`. `FOLDER/...` adds the subfolders.

When the changed files give no mutant, `mutants` says so in one line, with the reason. That line shows a diff
that is empty by mistake, and a change that only a test file holds:

```text
no mutant: no changed line in a file that mutants tests (base 1a2b3c4d5e)
no mutant: the 9 changed lines are in 1 test file (base 1a2b3c4d5e)
no mutant: no operator changes the 13 changed lines in 1 file (base 1a2b3c4d5e)
```

Each adapter says which of its files are test files: in Go a `_test.go` file, and in Python, Elixir and TypeScript the files
of the skip rule `test-file`. The run counts the changed lines of the test files apart, because they get no
mutant.

### Operators

An operator is one kind of change, for example "replace `<` with `<=`". A rule is one ast-grep rule with a
`fix`. An operator has one or more rules, or a hook in Go when a rule cannot express it.

The catalog in `internal/operator/catalog.go` names each operator, its tier, and whether it runs by default.
The pack of each language must give rules for each required operator, unless the catalog leaves the operator
out of that language and gives the reason. The pack can give rules for an optional operator, and it gives
rules for no operator outside the catalog. So an operator is the same change in each language that has it.
`operator.Load` checks these rules for each language, and a test checks that no required operator is left out
of two or more languages. A change of one library, such as the `AddDate` of calendar days in Go, is a rule of a
repository. [Why an operator is required or optional](#decisions) tells why.

```yaml
# internal/operator/operators/go/CONDITIONALS_BOUNDARY.yml, two of its eight rules
id: CONDITIONALS_BOUNDARY/lt
language: go
rule:
  pattern: $A < $B
fix: $A <= $B
---
id: CONDITIONALS_BOUNDARY/gt
language: go
rule:
  pattern: $A > $B
fix: $A >= $B
```

```yaml
# internal/operator/operators/go/BREAK_AT_END.yml
id: BREAK_AT_END
language: go
rule:
  pattern: for $$$HEAD { $$$BODY }
  not:
    has:
      field: body
      has:
        kind: statement_list
        has:
          any:
            - kind: return_statement
            - kind: break_statement
            - kind: continue_statement
          nthChild:
            position: 1
            reverse: true
fix: |-
  for $$$HEAD {
  	$$$BODY
  	break
  }
```

The `not` part skips a loop whose last statement is `return`, `break` or `continue`, because a `break` after
it changes nothing. `ast-grep scan --json` returns each match with its `replacement` and its byte offsets, so
one match is one mutant. `mutants` runs the scan with `--hint`, so a rule with `severity: error` does not
change the exit code of ast-grep. A fix replaces the whole match, and a rule that binds `$$$EDIT` replaces
only the text from the first node of `$$$EDIT` to the last, for example the statements of a body that has no
node of its own. An edit leaves out the white space at the start and the end of that text. The rules live in three places, and a later place adds to an earlier one:

| Place | Holds |
| --- | --- |
| `internal/operator/operators/<language>/` in the binary (`go:embed`) | the standard pack |
| `.mutants/operators/<language>/` in the target repository, or, when it has no rule, `mutants/operators/<language>/` in the shared git folder | rules for that repository, for example a shape that its code often gets wrong. A rule with the id of a standard rule replaces that rule. |
| `--operators` | the operators to run in this call: `-NAME` takes an operator out, `+NAME` adds one, and `NAME` with no sign runs only the named operators. `none` runs no operator, so a run can hold only proposals or only the check for caller gaps. |

A rule with `metadata: {default: off}` runs only when `--operators` names its operator. `mutants operators`
lists each operator, whether it runs by default, and its rules.

ast-grep has two grammars for TypeScript, `typescript` and `tsx`, and a rule applies only to the files of its
own grammar. So the language `typescript` of `mutants` is a family of two ast-grep languages. The scan runs each
rule with `language: typescript` also as a rule with `language: tsx`. A temp `sgconfig.yml`, which the scan
gets with `--config`, maps `.js`, `.jsx`, `.mjs` and `.cjs` to `tsx` with `languageGlobs`. So one pack serves
the TypeScript files and the JavaScript files, and a `.ts` file keeps the `typescript` grammar, where
`<T>value` is a type assertion and not JSX. A kind that a TypeScript rule names must exist in both grammars.
Because the scan reads its own config, an `sgconfig.yml` of the target repository does not change a scan.

A rule can also carry a filter for its own operator, such as the `not` part of `BREAK_AT_END`. Code that no
operator must change, such as a log call, has a skip rule: an ast-grep rule with no `fix`, in
`internal/operator/skip/<language>/`. The scan runs the skip rules together with the rules of the operators.
`mutants` then drops each edit inside a match of a skip rule. It also drops each edit that changes only the
code of such matches: the text of the edit has no letter and no digit outside them, for example a block that
holds only log calls. The first skip rule of zerolog, below, matches a zerolog call chain that ends in `Msg`,
`Msgf` or `Send`. `\s*` finds a chain over more than one line, where white space comes between the dot and
`Msg`. The second matches an assignment that adds fields to the event that it assigns, such as
`logEvent = logEvent.Str("id", id)`: the outer call is a field method of zerolog, and the variable on the left
starts the chain on the right. The third matches an `if` whose branches hold only such code, so that its
condition gets no mutant either. It leaves out an `if` whose condition calls a function, or whose header
declares a variable, because a mutant there can change more than a log line. A repository adds
its own skip rules in `.mutants/skip/<language>/`, or in `mutants/skip/<language>/` of the shared git folder,
and a skip rule with the id of a standard skip rule
replaces that rule.

```yaml
# internal/operator/skip/go/zerolog.yml, the first of its three rules
id: zerolog
language: go
rule:
  kind: call_expression
  has:
    field: function
    regex: \.\s*(Msgf?|Send)$
```

A hook is Go code for an operator that needs more than one match. `NAMED_VALUE_SWAP` is a hook: a rule can
swap the two fields of a literal with exactly two fields, but not each adjacent pair of a longer literal.

```go
package operator

// Hook makes the edits of an operator from the matches of its rules in one file.
type Hook interface {
	Operator() string
	Edits(source []byte, matches []Match) []Edit
}
```

A rule cannot know a type, so a rule gives every candidate and the type filter of the adapter chooses.
`RETURN_EMPTY` has one rule for each zero value (`nil`, `0`, `""` and `false`) and one rule that makes a
struct literal `T{}`, and the filter keeps the one that is the zero value of the slot. `ARGUMENT_EMPTY` does
the same for the parameter of a call argument.

The Go pack for v1:

| Operator | Change | Notes |
| --- | --- | --- |
| `CONDITIONALS_BOUNDARY` | `<` to `<=`, `>` to `>=`, `a.After(b)` to `!a.Before(b)`, `a.Before(b)` to `!a.After(b)`, and back | Go compares two `time.Time` values with `After` and `Before`, and each pair differs only when the two times are equal |
| `CONDITIONALS_NEGATION` | `==` to `!=`, `<` to `>=`, and the rest | |
| `ARITHMETIC_BASE` | `+` to `-`, `-` to `+`, `*` to `/`, `/` to `*`, `%` to `*` | |
| `INCREMENT_DECREMENT` | `++` to `--`, `+=` to `-=`, and back | |
| `INVERT_LOGICAL` | `&&` to `\|\|`, and back | |
| `REMOVE_LOGICAL_NOT` | `!x` to `x` | |
| `EXPRESSION_REMOVE` | `a && b` to `true && b` and to `a && true`, `a \|\| b` to `false \|\| b` and to `a \|\| false` | |
| `BRANCH_IF`, `BRANCH_ELSE`, `BRANCH_CASE` | the body of an `if` or an `else` to `{}`, and no statement in a `case` | finds an error branch that no test enters |
| `STATEMENT_REMOVE` | `x = expr` to `_ = expr`, and removes a call that stands alone, such as `close(done)` or `wg.Done()` | skips `panic` |
| `RETURN_EMPTY` | a return value to the zero value of its type, and a struct literal `T{…}` to `T{}` | the type comes from `go/types` |
| `ERROR_REMOVE` | an error return value to `nil` | `go/types` finds the error slot |
| `RETURN_TRUE` | a bool return value to `true` | `go/types` finds the bool slot; `RETURN_EMPTY` already makes it `false` |
| `INTEGER_INCREMENT`, `INTEGER_DECREMENT` | `n` to `(n+1)`, `(n-1)` | a limit of a comparison of integers moves only to the side that `CONDITIONALS_BOUNDARY` does not test |
| `INVERT_NEGATIVES` | `-x` to `x` | |
| `INVERT_CALL` | `strings.HasPrefix` to `strings.HasSuffix`, `strings.TrimLeft` to `strings.TrimRight`, `strings.Index` to `strings.LastIndex`, `slices.Min` to `slices.Max`, `math.Min` to `math.Max`, `min` to `max`, the same calls of `bytes`, and the reverse of each | a filter or a search that each test passes with either call |
| `BREAK_AT_START` | `break` at the start of a `range` body | |
| `BREAK_AT_END` | `break` at the end of a `for` body | a loop that keeps only its first item |
| `NAMED_VALUE_SWAP` | swap the values of two adjacent keyed fields of the same type | a hook; two equal figures hide a swap |
| `NAMED_VALUE_REMOVE` | removes one keyed field from a struct literal, so the field gets the zero value of its type, and one entry from a map literal whose key has a named type. It empties a map literal whose key has a basic type. | shows a field that no test reads, a key that no test looks up, or a map that no test reads |
| `ARGUMENT_EMPTY` | a call argument to the zero value of its parameter type | off by default: each argument of each call makes a mutant, so it is noisy until it has a filter |
| `ERROR_CAUSE_REMOVE` | `%w` to `%v` | off by default: on two measured commits it made 3 of 5 survivors, and no caller unwrapped those errors |
| `CONDITION_TRUE` | the condition of an `if` with no `else` to `true` | off by default: each `if err != nil` also gets a mutant, and the tests of the success path kill it |

### Filters

A filter drops a candidate before it costs a build. The Go adapter has these:

| Filter | Drops |
| --- | --- |
| Same text | an edit whose replacement is the same as the original |
| Test file | an edit in a `_test.go` file |
| Generated code | a file with the `// Code generated ... DO NOT EDIT.` line |
| Build tags | an edit in a file that `go list` leaves out of its package with the build tags of the run |
| Type | a `NAMED_VALUE_SWAP` pair outside a struct literal, or whose two values do not have identical types in `go/types` |
| Table | a `NAMED_VALUE_SWAP` pair in a table of named values, where each value is a literal of one named type with constant fields, such as `NoMatch: Reason{"NoMatch"}`. A swap there lives unless a test reads the text. |
| Type | a `RETURN_EMPTY` value that is not the zero value of its slot, that fills an error slot, or that is zero already |
| Type | an `ERROR_REMOVE` value that does not fill an error slot, and a `RETURN_TRUE` value that does not fill a bool slot or is `true` already |
| Error beside | a `RETURN_EMPTY` or `RETURN_TRUE` value of a return that also gives an error that is not nil: a call of `errors.New` or `fmt.Errorf`, a struct literal or a pointer to one, or a variable that an enclosing `if err != nil` checks. A caller reads the error first, so it does not read the other values. |
| Negative index | an `INTEGER_DECREMENT` of a literal `0` in an index, a slice bound or a size for `make` |
| Boundary | an `INTEGER_INCREMENT` or `INTEGER_DECREMENT` of the limit of a comparison of integers that makes the change of `CONDITIONALS_BOUNDARY`: `total >= (100+1)` is `total > 100`. A comparison of floats keeps both, because `go/types` gives the type. |
| Missing return | a `BRANCH_IF`, `BRANCH_ELSE` or `BRANCH_CASE` edit that empties a branch that its function needs to end in a terminating statement, such as one case of a `switch` whose cases each return. The build would give `missing return`. |
| Type | a `NAMED_VALUE_REMOVE` element outside a struct literal or a map literal, or whose value is zero already. The entry of a set, whose value is an empty struct, stays, because its removal changes `_, ok := m[k]` and `len(m)`. Also an entry of a map whose key has a basic type, such as `string`, because one mutant empties that map. That mutant goes too when the map is not such a map, or when each entry is zero already. |
| Type | an `ARGUMENT_EMPTY` value that is not the zero value of its parameter, that fills an error parameter, or that is zero already, and an argument of a builtin, of a conversion or of a variadic parameter. Also a `context.Context`, and the constant text of a call whose only result is an error, such as `errors.New` or `fmt.Errorf`. |
| Type | a `CONDITIONALS_BOUNDARY` edit of `After` or `Before` of a method that `go/types` does not find on `time.Time` |
| Type | an `INCREMENT_DECREMENT` of `+=` whose left side is not a number, such as a string, because a string has no `-=` |

A value is zero already when `go/types` gives it the zero value of its type, or when it is a call of a function
of `go.zero_functions`. A struct literal is zero already when each of its fields is zero already, so
`RETURN_EMPTY` drops `Trigger{position: maybe.None[int64]()}` to `Trigger{}`. A `&T{}` is not zero, because
a pointer to an empty struct is not `nil`.

The type filters read the types of a file from `go/packages`. For a package with a file that imports `C`,
`go/packages` gives the files that cgo writes, whose names and offsets differ from the files on disk. So the
adapter checks the files on disk again with `FakeImportC`: each name in `C` gets no type, and each other name
keeps its type.

The Python adapter has these:

| Filter | Drops |
| --- | --- |
| Same text | an edit whose replacement is the same as the original |
| Return type | a `RETURN_EMPTY` value that does not fit the return type of its function: `0` for `int` or `float`, `""` for `str`, `False` for `bool`, `[]` for a list or a sequence, `{}` for a dict or a mapping, and `None` for each other type and for a function with no return type |
| Return type | a `RETURN_TRUE` value that is not a comparison, a `not` or `False`, in a function whose return type is not `bool` |
| No value before | a `STATEMENT_REMOVE` of `x = e` when `x` has no value before the statement in its function: no parameter, no earlier assignment, no `for` or `with` target, and no `global` or `nonlocal`. The next read of `x` then raises `NameError`. |

The skip rules of Python drop the edits in the test files, in the generated files, in the calls of a logger,
in the type annotations, in the `if TYPE_CHECKING:` blocks and in the comparisons with `sys.version_info`. The
tests run on one version of Python. On it, a change of the version in such a comparison gives the same result,
or it runs the code that is for another version of Python. A survivor of either kind shows no gap in the
tests. The branches of such an `if` keep their mutants.

The Elixir adapter has these:

| Filter | Drops |
| --- | --- |
| Same text | an edit whose replacement is the same as the original |
| Return type | a `RETURN_EMPTY` value that does not fit the `@spec` of its function: `0` for `integer()` or `float()`, `""` for `String.t()` or `binary()`, `false` for `boolean()`, `[]` for a list, `%{}` for a map, and `nil` for each other type. With no `@spec`, `false` for a function whose name ends in `?`, and `nil` for each other function. |
| Return type | a `RETURN_TRUE` value that is not a condition, in a function whose `@spec` does not return `boolean()`, or with no `@spec`, whose name does not end in `?` |
| No value before | a `STATEMENT_REMOVE` of `x = e` when `x` has no value before the statement in its function: no parameter, and no earlier match, generator or clause pattern. The next read of `x` then does not compile. |
| Struct default | a `NAMED_VALUE_REMOVE` of a field of a struct literal whose value is the literal default of that field in a `defstruct` of the repository, such as `coef: 0` in `%Decimal{coef: 0, exp: e}`. The struct then has the same value without the field. |

The skip rules of Elixir drop the edits in the test files, in the generated files, in the calls of `Logger`, in
the typespecs, in `import`, `alias` and `require`, in `@compile` and `@dialyzer`, and in a capture such as
`&f/1`. They also drop the edits in the macros, the guards, `defstruct` and `defexception`. A module that uses such code gets its expansion when
it compiles, and the runner does not compile it again with the mutant (see
[The Elixir runner](#the-elixir-runner)).

The TypeScript adapter has these:

| Filter | Drops |
| --- | --- |
| Same text | an edit whose replacement is the same as the original |
| Return type | a `RETURN_EMPTY` value that is not the empty value of the declared return type of its function: `0` for `number`, `""` for `string`, `false` for `boolean`, `[]` for an array, `{}` for `object` or a `Record`, `null` for a type with `null`, and `undefined` for a type with `undefined` or `void`, and for `any` and `unknown`. An `async` function takes the type in its `Promise`. A function with no declared return type keeps no value. In a JavaScript file, each value except `undefined`. |
| Return type | a `RETURN_TRUE` value that is not a condition, in a function that does not return `boolean` |
| Return type | an `ERROR_REMOVE` in a function whose declared return type has no `undefined` as its empty value, also a function with no declared return type |
| Type | each `NAMED_VALUE_REMOVE` and `ARGUMENT_EMPTY` in a TypeScript file, because the type of the object or of the parameter usually needs the value |
| Literal | a `NAMED_VALUE_SWAP` of two values that are not literals of one kind, such as two numbers or two strings |
| Condition | an `INVERT_LOGICAL` or `EXPRESSION_REMOVE` whose `&&` or `\|\|` gives a value, such as `name \|\| "guest"`, and is not a condition |
| Missing return | a `BRANCH_IF`, `BRANCH_ELSE` or `BRANCH_CASE` edit that empties a branch after which its function ends, when the branch ends with a `return`, a `throw`, or an `if` whose two branches end so, and the function cannot return `undefined`. Such a branch is a branch of an `if` or a case of a `switch` that is the last statement of the function, or the last statement of such a branch, also in an `else if` or a case in braces. Without the branch, the function reaches its end, and TypeScript gives `TS2366`. |

The filters read the declarations of each file with the ast-grep rules of
`internal/language/typescript/declarations.yml`: the names, each function with its declared return type and
whether it is `async`, the literals, the `&&` and `\|\|` of a condition, and the branches after which a
function ends. Only the first filter and the `RETURN_EMPTY` filter apply to a JavaScript file, because it has no
declared types.

The skip rules of TypeScript drop the edits in the test files, in the declaration files, in the generated
files, in the calls of `console` and of a logger, in the types and in `as const`. The skip rule of the types
matches each kind of the grammar for a type, such as an annotation, an interface, a type alias or the
arguments of a generic type, so a literal in a type, such as the `1` of `type Level = 1 | 2`, gets no mutant.

A rule has no type, and the filters see only the declared types. So a TypeScript file can still get a change
that the types forbid: an `ARITHMETIC_BASE` or `INCREMENT_DECREMENT` of a string that holds no literal, such
as `label + id` to `label - id`, an `INVERT_CALL` of a method of another type with the same name, and a `REMOVE_LOGICAL_NOT` of a
value that is not a boolean. vitest and babel-jest do not check the types, so such a mutant runs, and its
tests decide. ts-jest checks the types unless the project turns the check off, so with ts-jest such a mutant
is NOT VIABLE.

In Python, Elixir and TypeScript, the rules of `INTEGER_INCREMENT` and `INTEGER_DECREMENT` skip the move of a limit that
makes the change of `CONDITIONALS_BOUNDARY`, as the boundary filter of Go does. A rule has no type, so it also
skips the move for a float, where `x >= (100+1)` and `x > 100` differ for a value such as 100.5.

A candidate that passes the filters and still fails to build is NOT VIABLE.

### Mutant ids

```text
<file from the repository root>:<function>:<operator>#<n>
internal/order/handler.go:(*Handler).accounts:BRANCH_IF#1
```

- **The function** comes from the adapter. For Go, it is the receiver and the name of the `FuncDecl` that
  holds the edit: `(*Handler).accounts`, `Handler.name` or `total`. A generic receiver drops its type
  parameters. Outside a function, it is the name of the declaration, for example a package variable.
- **`n`** counts the mutants of that operator in that function, in source order. It counts after the
  filters and before the scope, so `n` does not depend on the lines that the diff holds.

So an edit in another function does not change the id, and a mutant has the same id with `--base HEAD` and
with the merge base of the branch. An id with a line number changes each time the code above it moves, so a
survivor of a run with `--base HEAD` does not match the same mutant in a later run on the whole branch.

### Proposed mutants

An operator cannot make a bug of the domain, for example a condition that is too narrow for the rule of
the business. A person or an AI coding agent that knows the purpose of the change can propose such a bug.
`mutants run --proposals PATH` reads the proposals from a file, one JSON object on each line:

```json
{"file": "internal/order/refund.go", "old": "paid && !cancelled", "new": "paid && shipped && !cancelled", "bug": "a paid order that has not shipped gets no refund"}
```

| Field | Holds |
| --- | --- |
| `file` | the path of the file from the repository root |
| `old` | the exact text to replace. It must occur once in the file. |
| `new` | the text that takes its place, or `""` to remove `old` |
| `bug` | the bug that the edit puts in the code, in one sentence |
| `ref` | optional: a text that the JSON report gives back on the mutant, so a tool can match each result to its source, for example a review finding |

`mutants` turns each proposal into a mutant with the operator `PROPOSED`, and runs it with the same runner,
the same retry after an unused import or variable, and the same statuses. A proposal that cannot become a
mutant is rejected with its reason:

| Reason | When |
| --- | --- |
| the file is not in the repository | `file` is an absolute path, or goes above the root |
| the go adapter does not take this file | the file is not a `.go` file |
| the file does not exist | no file has that path |
| old not found, old found N times | `old` does not occur exactly once |
| old and new are the same | the edit changes nothing |
| the go adapter drops the edit | the file is a test file, generated code, or out of the build |
| not on a changed line (--proposals-anywhere accepts it) | the edit does not touch a changed line, and the run has no `--proposals-anywhere` |

- **The id** is `<file>:<function>:PROPOSED#<n>`. `n` has six digits from a hash of `old` and `new`, so an
  edit keeps its id when a later file proposes a different set of other edits.
- **The same edit.** Proposals with the same edit have the same id, so they make one mutant. Each of them
  counts as accepted, and the mutant carries the `ref` of each, so no source of a proposal loses its verdict.
- **The store.** The run saves each accepted proposal in
  `$(git rev-parse --absolute-git-dir)/mutants/proposals.jsonl`, so `rerun ID` finds a proposed mutant
  without the file. A linked work tree has a git folder, and so a store, of its own.
- **A stale proposal.** When `old` does not occur once in the file any more, `rerun` exits 1 and says that
  the proposal does not fit the code.
- **No silent clean result.** A file that cannot be read, a line that is not a proposal, and a file with no
  proposal stop the run with exit 2. The rows list each rejected proposal with its reason, and a last line
  counts the accepted and the rejected proposals. A rejected proposal makes the run exit 10, as a survivor
  does, because no test checked its bug.

On two reviewed commits of the measured monorepo, two AI agents read only the code and the diff, and each
proposed 8 mutants. On one commit 4 of 8 lived, and on the other 8 of 8 lived. Each commit had one survivor
that a reviewer found by hand, and that no operator makes.

### Equivalent mutants

An equivalent mutant changes the code, but no test can see the change. Such a survivor stays in each run of the
branch, so a run never exits 0, and an agent that runs `mutants` until exit 0 never stops. The other ways out
act on all code of a shape: `--operators` takes out an operator, and a skip rule or `zero_functions` drops each
edit of a pattern. They also drop real gaps.

`.mutants/equivalent.yml`, or `mutants/equivalent.yml` in the shared git folder, lists single mutants:

```yaml
- id: shop/discount.go:Discount:RETURN_EMPTY#1
  original: total
  replacement: "0"
  reason: no caller reads the discount of an empty order
```

- **The match.** An entry fits a mutant with the file, the function and the operator of its id, and the same
  original and replacement, with each run of white space as one space. The number after `#` does not count.
- **The status.** A LIVED mutant that an entry fits is EQUIVALENT, with the reason as its detail. It is not a
  survivor. The mutant still runs, so a test that kills it gives KILLED.
- **Stale entries.** The run keeps each mutant of a changed file before the scope. An entry whose file the
  run read with the operator of the entry, and that fits none of these mutants, is stale. The rows and the
  JSON report list it.
- **A reason is required.** An entry says that no test can kill the mutant. A reviewer reads that claim in the
  diff of the file, and the reason lets the reviewer check it.

### Caller gaps

A change can wire new code of one package into another changed package, while the tests of the caller use a
fake for that code. No test then runs the new code from the caller. The tests of the new package kill each
mutant there, so no mutant shows the gap. On a measured PR, two event handlers in other packages started to
call a new check, and a reviewer found that no test of these handlers reached it.

With `--caller-gaps`, or `caller_gaps: true` in `.mutants.yml`, the run looks for these gaps:

1. **Callers.** A caller is a changed package that imports another changed package, its callee. `go/types`
   gives the imports. A package with no test file is not a caller. Each line that it reaches would be a
   gap, and no test can close it: on the measured runs, 56 gaps of `main` packages each got the same reason
   for no test.
2. **Reach.** The check follows each function of the callee that a changed line of the caller calls, then
   each function that those functions call. It also follows the methods of a type that a reached function
   returns, or builds with a composite literal, when the caller calls a method with that name, also through
   an interface. So a constructor that a changed line calls reaches each method of the value that it returns
   and that the caller uses. A method that the caller never calls by its name, such as a `MarshalJSON` that
   `json.Marshal` calls, stays out. A changed line that calls only an interface of the caller reaches
   nothing, so a caller whose tests use a fake gives no gap.
3. **One test run for each caller.** The tests of the caller run once with `-coverpkg` on its callees.
4. **Gaps.** A caller gap is a changed line of a reached function, where a statement starts, that the tests
   of its own package run but that the tests of no caller that reaches the function run. The check takes
   the line where a statement starts, because Go 1.26 starts a coverage block on the line of the brace
   before the statement, and Go 1.27 starts it on the statement. A statement inside an `if err != nil`
   branch is not a gap: the tests of a caller reach it only with a fake that fails, and the tests of its own
   package already run it.

The rows list each gap apart from the statuses of the mutants, by function:

```text
CALLER GAPS:
  gate/gate.go:12-14,16 (*Checker).Allow, not run by the tests of orders/handler, refunds/handler
mutants: 81, killed: 64, lived: 1, not covered: 3, not viable: 13 (base 1a2b3c4d5e)
caller gaps: 1
```

A run that finds a caller gap exits 10, as a run with a survivor does. The check costs one more test run for
each caller. It is off by default until its noise is measured on more PRs.

Only the Go adapter has the check. A run whose changed files are only in other languages has no caller gaps in
its rows and its JSON, so no reader takes it for a check that found 0 gaps.

### The Go runner

The runner builds the test binary with an overlay, and then runs the binary itself. It never runs `go test`
on a mutant.

```mermaid
sequenceDiagram
    participant W as worker
    participant R as Go runner
    participant G as go
    participant B as test binary
    W->>R: mutant
    R->>R: write the mutated file and overlay.json in a temp folder
    R->>G: go test -c -vet=off -overlay overlay.json -o pkg.test -ldflags="-s -w" . (in the package folder)
    opt the build fails with an unused import or variable
        R->>G: the same build, with each unused import made blank and _ = x for each unused variable x
    end
    alt the build fails
        G-->>R: exit code not 0
        R-->>W: NOT VIABLE
    else the build passes
        R->>B: pkg.test -test.count=1 -test.failfast, new process group, in the package folder
        opt the limit ends first
            R->>B: SIGKILL to the process group
            R->>B: the same binary again, with twice the limit
        end
        alt the limit ends first
            R->>B: SIGKILL to the process group
            R-->>W: TIMED OUT
        else the binary exits
            B-->>R: exit code and output
            opt a test failed
                R->>B: the same binary again, with the same limit
            end
            R-->>W: KILLED, LIVED, UNSTABLE or INFRA ERROR
        end
    end
```

- **No write to the work tree.** The mutated file and the overlay file stay in a temp folder. `-overlay`
  makes the build read the mutated file in place of the real one.
- **No test cache.** The runner runs the binary itself, so Go's test cache never gives a result.
- **No growth of the build cache.** No later build reads the compiled packages of a mutant, so they must not
  stay in the build cache of the user. The runner sets `GOCACHEPROG` to `mutants build-cache`, which reads
  the cache of the user and writes each new entry to a folder of the mutant. The runner deletes the folder
  after the mutant. Without it, each mutant of `internal/run` adds 1.2 MB, and go keeps an entry for 5 days.
  - A `GOCACHEPROG` of the user stays in place, for example a remote cache in CI.
  - A build whose cache program fails gives INFRA ERROR, not NOT VIABLE.
  - Before Go 1.24, go reads `GOCACHEPROG` only with `GOEXPERIMENT=cacheprog`. Without it, the mutant
    builds write to the cache of the user.
  - The coverage runs write to the cache of the user, because the next run of the same commit reads them.
- **A clean split.** A build failure comes from `go test -c`, and a test failure comes from the binary. The
  runner does not read `[build failed]` out of mixed output.
- **The package folder.** The binary runs in the package folder, as `go test` does, so a test can read its
  `testdata`.
- **Build tags.** `--tags` goes to `go list`, to the coverage run and to `go test -c`.
- **No vet.** `-vet=off` keeps a vet check out of the build, because a vet check is not a build failure.
- **No debug data.** `-ldflags="-s -w"` leaves the symbol table and the DWARF data out of the binary of a
  mutant and of a coverage run, as `go test` does when it runs the tests itself. No one debugs these
  binaries. On a package of a monorepo, the build of a mutant used about 18 % less CPU, and the binary was
  34 MB, not 46 MB. An `-ldflags` in `GOFLAGS` stays in place, because an `-ldflags` flag of `go test`
  replaces it.
- **Unused imports, variables and labels.** A mutant that removes the only use of an import, such as the
  `fmt.Errorf` of an error branch, fails with "imported and not used". A mutant that removes the only use of a
  variable, such as `|| !slices.Contains(requested, id)`, fails with "declared and not used". A mutant that
  removes the only `break` or `goto` to a label, such as `if x > 0 { break outer }`, fails with "label outer
  defined and not used". The runner then makes each import that the compiler names blank, and adds `_ = x` for
  each variable `x` that it names: after the statement that declares `x`, or at the start of each body whose
  header declares `x`, such as `if v, ok := m[k]; ok {` or `case v := <-c:`. It removes each label that the
  compiler names, which changes nothing that the code does. Then it builds one more time. Without this,
  `BRANCH_IF` on an error branch is NOT VIABLE. On 12 measured PRs, 56 of 78 NOT VIABLE mutants failed only
  with "declared and not used", and two of them live when they build.
- **No process stays alive.** Each build and each test binary runs in its own process group. At its limit,
  after it exits, and when `mutants` gets SIGINT or SIGTERM, the runner sends SIGKILL to the whole group.
- **A test that writes into the work tree.** The test binary runs in the package folder of the work tree, so
  a test can write a file there. A snapshot library such as go-snaps adds a snapshot that is missing and
  passes, so the mutant lives, and the file stays in the work tree. Before the test binary runs, and after
  it when the mutant lives, the runner reads `git status --untracked-files=all` of the package folder, and a
  hash of each file that it lists. When the two differ, the mutant is INFRA ERROR, and its detail names the
  files. A test that fails kills the mutant whatever it wrote, so a mutant that dies keeps its verdict. Two
  mutants of one package can run at the same time, so a write can make both INFRA ERROR. A Go test binary
  writes nothing by itself, so each difference comes from a test. When git cannot read the folder, the
  runner skips the check.

### The Python runner

The Python runner never writes a mutant to the work tree. It writes the mutated file into a temp folder,
together with two Python files that the binary holds: `sitecustomize.py`, an import hook, and
`mutants_plugin.py`, a pytest plugin. The temp folder comes first in `PYTHONPATH`, so each Python process
of the tests loads the hook when it starts, also a process that a test starts.

```mermaid
sequenceDiagram
    participant W as worker
    participant R as Python runner
    participant P as pytest
    participant H as sitecustomize.py
    W->>R: mutant
    R->>R: write the mutated file, sitecustomize.py and mutants_plugin.py in a temp folder
    R->>P: python -m pytest -x -p mutants_plugin the tests of the line, in the folder of the project
    P->>H: start
    alt the mutant does not compile
        H-->>R: exit 97
        R-->>W: NOT VIABLE
    else the mutant compiles
        H->>H: load the mutant for the module whose file is the original file
        alt the limit ends first, two times
            R->>P: SIGKILL to the process group
            R-->>W: TIMED OUT
        else pytest exits
            P-->>R: exit code and output
            opt a test failed
                R->>P: the same tests again, with the same limit
            end
            R-->>W: KILLED, LIVED, UNSTABLE or INFRA ERROR
        end
    end
```

- **The project.** The project of a file is the nearest folder above it with `pyproject.toml`, `setup.cfg`,
  `setup.py`, `pytest.ini` or `tox.ini`, or else the root of the repository. pytest runs in the folder of the
  project, with the Python of the project: `python.command` of `.mutants.yml`, or `.venv/bin/python` of the
  project, or `python3`.
- **No write to the work tree.** The hook reads the mutant from the temp folder, and the module keeps the
  original file as its `__file__`. `PYTHONDONTWRITEBYTECODE=1` keeps `__pycache__` out,
  `-p no:cacheprovider` keeps `.pytest_cache` out, and `HYPOTHESIS_STORAGE_DIRECTORY` in the temp folder
  keeps the `.hypothesis` folder of Hypothesis out. A `HYPOTHESIS_STORAGE_DIRECTORY` that the user sets wins.
- **Not a worktree.** An editable install, such as `pip install -e .` or `uv sync`, points the imports at the
  folder of the repository. In a copy of the repository in a git worktree, the tests import the real code.
- **Coverage and test selection.** pytest runs one time for each project, with coverage.py and one context
  for each test. For each statement, the coverage gives the node ids of the tests that run it, and a mutant
  runs only those tests. A statement that runs only when its module loads, such as a constant, runs each
  test of the project. coverage.py counts a statement on more than one line at its first line, so the
  runner takes the last statement that starts on or before the line of the mutant.
- **NOT COVERED.** A mutant whose statement no test runs, and each mutant of a file that no test imports. A
  project with no tests gives one row for its mutants. coverage.py measures no child process, so a line
  that runs only in a process that a test starts is NOT COVERED.
- **The sysmon core.** The coverage run sets `COVERAGE_CORE=ctrace`. On Python 3.12 and later, coverage.py
  takes its sysmon core, and that core records no context for each test.
- **pytest-cov.** The plugin turns off pytest-cov, also when `addopts` has `--cov`, because a second tracer
  in the same process takes the lines away from the first.
- **No coverage.py.** A project without coverage.py stops the run with exit 2, and the message tells to add
  `coverage` or `pytest-cov` to its dev dependencies.
- **Statuses.** pytest exits with 0 for LIVED, and with 1, 2, 3 or 4 for KILLED. Exit 2 is an error when
  pytest collects a test module, and exit 4 is an error when it loads a `conftest.py`, such as an import that
  the mutant breaks. pytest also gives 4 for a usage error, but the run with the real code passed with the
  same arguments. Exit 5 is INFRA ERROR. The detail of KILLED is the first `FAILED` or `ERROR` line of the
  summary, or the conftest that failed and its error.
- **No process stays alive.** pytest runs in its own process group, as each test binary of Go does.

### The Elixir runner

The Elixir runner never writes a mutant to disk. It writes the mutated file into a temp folder, together
with `mutants_task.exs`, a Mix task that the binary holds. `elixir -r` loads the task before Mix starts, and
the task loads the mutant into the VM of the tests.

```mermaid
sequenceDiagram
    participant W as worker
    participant R as Elixir runner
    participant T as mutants_task.exs
    participant M as mix test
    W->>R: mutant
    R->>R: write the mutated file and mutants_task.exs in a temp folder
    R->>T: elixir -r mutants_task.exs -S mix mutants.test --no-compile --seed 0 --max-failures 1, in the folder of the project
    T->>T: load the build of the project
    alt the mutant does not compile
        T-->>R: exit 97
        R-->>W: NOT VIABLE
    else the mutant compiles
        T->>T: load the modules of the mutant in place of the modules of the original file
        T->>M: start the application and run the tests
        alt the limit ends first, two times
            R->>M: SIGKILL to the process group
            R-->>W: TIMED OUT
        else mix test exits
            M-->>R: exit code and output
            opt a test failed, and elixir.confirm_kills is true
                R->>T: the same command again, with the same limit
            end
            R-->>W: KILLED, LIVED, UNSTABLE or INFRA ERROR
        end
    end
```

- **The project.** The project of a file is the nearest folder above it with `mix.exs`, for example an app in
  `apps/` of an umbrella. A file in no project is NOT COVERED.
- **The build.** Before the coverage run, `mix compile` builds the real code into `_build` of the project with
  `MIX_ENV=test`, as `mix test` does. A project that does not compile stops the run with exit 2. The runs of
  the mutants use this build with `--no-compile`.
- **No write of a mutant.** The task compiles the mutated file in memory with `Code.compile_string`, with the
  path of the original file, and its modules replace the modules of the build in the VM. The task does this
  before the application starts, so a mutant of the code that starts the application also has an effect.
- **No failures file in the build.** `mix test` keeps the failed tests for `mix test --failed` in `_build`.
  The task puts this file in the temp folder, so a mutant does not change the next `mix test --failed` of the
  user. `ERL_CRASH_DUMP` also points to the temp folder.
- **The modules that use a macro.** A module that uses a macro, a guard or a struct of the mutated file keeps
  the expansion of the real code, because the runner does not compile it again. So the skip rules drop the
  edits in these places.
- **Coverage.** `mix test` runs one time for each project, with `:cover` on each module of the build of the
  project. A mutant on a line that no test runs is NOT COVERED, and so is each mutant of a file whose code no
  test calls. `:cover` counts no line for a literal that ends a clause, such as the `10` of `if a do 10`, or
  for a tuple of two elements. A mutant on such a line is NOT COVERED only when its function clause did not
  run. A function clause did not run when each of its counted lines has a count of 0, or when it has no
  counted line: each function clause that compiles has one, so such a clause is not in the build, for example
  in the branch of an `if` outside a function that the build does not take. A project with no tests gives one
  row for its mutants.
- **Clause heads.** `:cover` also counts the line of a clause head, such as `n when n > 5 -> :many`, for the
  body of the clause. So a guard or a condition that a test runs can sit on a line with a count of 0. A
  mutant in the head of a clause of `case`, `cond`, `receive`, `with` or `fn` is NOT COVERED only when its
  function clause did not run, or when each counted line of that construct has a count of 0. A mutant in the
  head of a function, such as its guard, is NOT COVERED only when no clause of the function ran, or when its
  own clause is not in the build.
- **All the tests.** `:cover` gives no coverage for each test, so a mutant runs each test of its project, and
  `--max-failures 1` stops the tests at the first failure.
- **One order.** `--seed 0` turns off the random order of ExUnit, so that two runs give the same verdicts.
- **Statuses.** `mix test` exits with 0 for LIVED, and with 2 when a test fails. Each other exit code is also
  KILLED, because the tests passed with the real code: for example, the mutant stops the application. The
  detail of KILLED is the first failed test and its file, or else the first `** (` line of an error.
- **Workers.** The workers run `mix` at the same time in one project. Mix holds a lock on `_build` while it
  loads the build, and `--no-compile` keeps that time short.
- **Reused VMs (experimental).** With `elixir.reuse_vm`, each worker keeps one VM for each project, with
  `mutants_worker.exs`, a second Mix task in the binary. The VM starts the application, loads the test files
  and runs the tests one time. For each line on stdin, the path of the original file and of the mutated file,
  it compiles the mutant, runs the tests with `ExUnit.run/1`, loads the real modules from the build again, and
  writes one reply line on stdout. After a mutant that does not compile, it loads each module of the file from
  the build again, because a module of the file can load before the error. When `:code.soft_purge` fails, a process still runs the mutated code, so the
  runner stops that VM and starts a new one. A LIVED mutant runs again in a new VM when a module of its file
  loaded before the first test: while the application started, or while a test file compiled, such as a
  function that a macro calls. That code ran before the mutant loaded, and the runner without reused VMs runs
  it again after the mutant loads. The VM takes the list of loaded modules after the test files compile. A VM whose mutant runs again
  in a new VM stops first, so that the run holds no more VMs, and no more database connections, than workers. A VM that does not reply within the limit of the tests
  stops, and the mutant runs in a new VM.
- **No process stays alive.** The VM runs in its own process group, as each test binary of Go does. The VM
  gives each port program, such as the program of a `System.cmd`, a session of its own, so the kill of the
  group does not reach it. A port program stops when its input ends, as at the end of `mix test`, and a port
  program that does not read its input stays alive.

### The TypeScript runner

The TypeScript runner never writes a mutant to the work tree. It writes the mutated file into a temp folder,
together with a wrapper config that the binary holds: `mutants.vitest.config.mjs` for vitest, or
`mutants.jest.config.cjs` and `mutants_transformer.cjs` for jest. Above the text of the wrapper config, the
runner writes the config or the folder of the project, the paths in the temp folder, the overlay of the
mutant and the options of the coverage, as constants. The wrapper config loads the config of the project and
gives the mutated source in place of the original file.

```mermaid
sequenceDiagram
    participant W as worker
    participant R as TypeScript runner
    participant F as vitest or jest
    participant C as wrapper config
    W->>R: mutant
    R->>R: write the mutated file and the wrapper config in a temp folder
    R->>F: vitest run --config, or jest --config --ci --runInBand, in the folder of the project
    F->>C: load
    C->>C: load the config of the project, and add the source of the mutant
    alt the limit ends first, two times
        R->>F: SIGKILL to the process group
        R-->>W: TIMED OUT
    else the framework exits
        F-->>R: exit code, output, and the JSON of the test results
        alt the mutated file does not transform, or a test file does not load
            R-->>W: NOT VIABLE
        else the tests ran
            opt a test failed
                R->>F: the same command again, with the same limit
            end
            R-->>W: KILLED, LIVED, UNSTABLE or INFRA ERROR
        end
    end
```

- **The project.** The project of a file is the nearest folder above it with `package.json`. Its framework is
  `typescript.framework` when `.mutants.yml` sets it. Without the setting, a project uses vitest when
  `package.json` names `vitest` or the folder holds a vitest config, and jest when `package.json` names `jest`
  or has a `jest` key, or the folder holds a jest config. A project that names both stops the run before any
  test runs, with an error that names `typescript.framework`. The binary is `node_modules/.bin/vitest` or
  `node_modules/.bin/jest` of the project, or of the nearest folder above it, up to the root.
- **vitest.** The wrapper config imports the vitest config of the project, or its vite config. That config
  can be a function of the env of Vite. The wrapper config adds a Vite plugin with `enforce: 'pre'`, whose
  `load` hook gives the mutated source for the real path of the original file. Vite then transforms that
  source as it transforms the file, so each import of the file gets the mutant, also through an alias or a
  re-export. The wrapper config sets `cacheDir` in the temp folder, `fsModuleCache: false`, `maxWorkers: 1`,
  `bail: 1` for a mutant run, and the `json` reporter into the temp folder. It turns off the coverage of the
  project for a mutant run. The run sets `CI=true`, so that a snapshot that the project does not hold fails
  its test and gives no snapshot file, and `NO_COLOR=1`, because `CI` turns on the colors of vitest. A
  workspace file or `test.projects` stops the run, because the wrapper config runs one project.
- **jest.** The wrapper config reads the jest config of the project with the `jest-config` package of the
  jest of the project. It finds that package through `jest` and `jest-cli`, so a project that links only
  `jest`, as pnpm does, also works. The wrapper config keeps `rootDir`, so each `<rootDir>` of the project
  config stays the same. For a mutant run, it puts one more transform first, which matches only the real path
  of the original file. That transform is `mutants_transformer.cjs`, which gives the mutated source to the
  transformer of the project that matches the file, with its options, also as the `transformerConfig` of each
  call. When no transformer of the project matches the file, such as a JavaScript file in a ts-jest project,
  it gives the mutated source as it is. The other files keep the transforms of the project. The wrapper config also sets `cache: false`, the cache
  folder in the temp folder, and `bail: 1` for a mutant run. jest runs with `--ci --runInBand --forceExit
  --passWithNoTests --json --outputFile`. `--forceExit` ends jest after the tests, also when a test leaves a
  timer or a socket open, because jest writes the test results before it exits. A config with `projects` stops the run.
- **No write to the work tree.** The caches, the test results and the coverage go to the temp folder. The
  coverage folder and the thresholds of the project do not apply.
- **Coverage.** The tests of each project run one time with the real code and with the coverage of the
  changed files of the project. vitest takes `@vitest/coverage-v8` or `@vitest/coverage-istanbul`, from the
  one that the project installed, and jest takes the coverage of babel, also when the project config chooses
  `v8`, because babel gives the blocks of each statement. Each framework matches the globs of the coverage
  from its own root, `root` of vitest or `rootDir` of jest. So the runner gives the changed files as real
  absolute paths, and the wrapper config makes the globs from that root. vitest also gets `allowExternal`, so
  a changed file outside `root` keeps its coverage. Both frameworks write the `coverage-final.json` of
  istanbul. istanbul counts the columns of a line in UTF-16 code units, and a mutant counts them in bytes, so
  the runner gives the column of each mutant in UTF-16 code units first. A mutant is NOT COVERED when the
  innermost statement that holds its start has a count of 0. When
  no statement holds it, the innermost function decides. istanbul gives the block of a function from the
  start of its body, so the runner starts the block at the name of the function, and the block then also
  holds the parameters. Each mutant of a changed file that is not in the coverage gets the detail "no test
  runs the code of" the file. babel-plugin-istanbul does not instrument a file outside the `rootDir` of jest,
  so the coverage cannot show that no test runs such a file. The jest wrapper config writes the changed files
  outside `rootDir` into the temp folder, and each mutant of such a file runs. This run is the baseline of the
  time limit.
- **All the tests.** The coverage gives no list of tests for each statement, so a mutant runs each test of
  its project, and the first test file that fails stops the run.
- **Statuses.** The exit code decides between LIVED and a failure, because vitest writes `success: true`
  also when it exits 1 after an error outside of each test. Exit 0 is LIVED. A test file that did not load
  because vitest could not transform the mutated file, or because jest got a TypeScript error or a
  `SyntaxError` of babel that names the file and the place, makes the mutant NOT VIABLE. A `SyntaxError` that the
  code throws when its module loads, such as one of `JSON.parse`, is KILLED. Each other failure is KILLED. Its detail is the test file and the
  full name of the first failed test, or the first line of the error of the first test file that did not
  load, or else the exit code and the first error line of the output. A run that writes no test results, or
  that a signal stops, is INFRA ERROR. The runner removes the color codes from the output and from the test
  results, because ts-jest writes its errors in color, also with `NO_COLOR`.
- **No process stays alive.** The framework runs in its own process group, as each test binary of Go does.

### Statuses

```mermaid
flowchart TD
    S["mutant"] --> CV{"does a block with count 0 hold its start,<br/>with no covered block on its line?"}
    CV -- "yes" --> NC["NOT COVERED"]
    CV -- "no" --> BLD{"does the test binary build?"}
    BLD -- "no" --> NV["NOT VIABLE"]
    BLD -- "past its limit" --> IE
    BLD -- "yes" --> RUN{"how did the binary end?"}
    RUN -- "the limit ended first, two times" --> TO["TIMED OUT"]
    RUN -- "exit 0" --> LV["LIVED"]
    RUN -- "a test failed or panicked" --> AGAIN{"the same tests again"}
    AGAIN -- "a test failed" --> KD["KILLED"]
    AGAIN -- "exit 0" --> UN["UNSTABLE"]
    RUN -- "a signal or out of memory" --> IE["INFRA ERROR"]
```

| Status | Meaning | Counts as a survivor |
| --- | --- | --- |
| KILLED | a test failed | no |
| LIVED | every test passed | yes |
| NOT COVERED | no test runs the line | yes |
| NOT VIABLE | the mutant does not build | no |
| TIMED OUT | the tests ran past the limit | no |
| INFRA ERROR | the host stopped the run, for example out of memory, or the build ran past its limit. In Go, also tests that passed and wrote a file in the work tree. | no |
| UNSTABLE | a test failed, and the same tests passed when they ran again | no |
| EQUIVALENT | every test passed, and an entry of `.mutants/equivalent.yml` gives the reason why no test can kill the mutant | no |

An INFRA ERROR and an UNSTABLE mutant have no verdict. A run with one and no survivor exits 1, not 0, so that a
script that reads only the exit code does not take the run for a clean result. A NOT VIABLE mutant is no verdict either, but no run
of the same code gives it one, so it does not change the exit code.

Go's coverage profile has no block for the part of a statement that comes after a function literal, and from
Go 1.27 it has none for the brace that opens a branch. A tool that reads "no block" as "not covered" never
runs the mutants on those lines. So `mutants` marks a mutant NOT COVERED when a block with a count of 0 holds
the line and the column of its start. A mutant that no block holds runs when a test enters its function, and
is NOT COVERED when the count of each block of its function is 0.

A mutant on a line that a test runs also runs. So `BRANCH_IF` of an error branch that no test enters starts
on the line of its `if`, and is LIVED, while the `return` inside the branch is NOT COVERED. The rows show the
`return` under the `BRANCH_IF` (see [Output](#output)).

### Tests of a changed caller

The tests of a package can leave a function out when a package that calls it has the tests. On a measured PR,
a test of an event handler ran each line of a new function of another package, and that package had no test
of the function: each mutant of the function was NOT COVERED, and a person had to put a mutant in by hand to
see that the tests of the handler caught it.

For each Go mutant that the tests of its own package do not run, the adapter looks at each changed package
that imports the package of the mutant, as the check for [caller gaps](#caller-gaps) does:

1. **One test run for each caller.** The tests of the caller run once with `-coverpkg` on each changed package
   that it imports. The check for caller gaps reads the same run, so the two checks cost one run together.
2. **Covered.** When the profile of a caller runs the mutant, by the rules above, the mutant is not NOT
   COVERED, and the adapter keeps the callers that run it.
3. **Run.** The runner builds the tests of each such caller with the overlay of the mutant, and runs them,
   one caller after the other. A failed test kills the mutant. When the tests of each caller pass, the
   mutant is LIVED, and its detail names the callers.

`Uncovered` gets the changed lines for this check, and the runner tests a mutant with the callers that
`Uncovered` found, so `Uncovered` must see a mutant before the runner does. `rerun` reads the changed lines
against its `--base`. When git cannot read them, `rerun` says so and uses the tests of the package only.

### Time limits

| Limit | Value |
| --- | --- |
| The build of one mutant | the build time of the real code of its package × 3, and at least 120 s or `--build-limit` |
| The test run of one mutant | the baseline test time of its package × 3 + 5 s, and twice that for the second run |
| The whole run | `--limit`, none by default |

`mutants` measures the baseline once for each package, with the real code, before the first mutant. The
coverage run is the baseline, so the baseline includes the cost of `-cover`. A package whose baseline fails
stops the run with exit 2: a red suite gives no verdict.

The coverage run also measures the build of the real code, and that build has no limit of its own.

The load of the host can grow after the baseline. A mutant that runs past its limit therefore runs one more
time with twice the limit, and it is TIMED OUT only when the second run also runs past the limit.

A mutant whose tests fail runs its tests one more time, with the limit of the run that failed. It is KILLED
only when the second run does not pass. In Elixir, this second run happens only with `elixir.confirm_kills`.

At the `--limit` of the whole run, `mutants` stops the workers, writes the rows that it has, and exits 124.
At SIGINT or SIGTERM, it stops the workers and exits 130.

### Workers

| Setting | Default | Notes |
| --- | --- | --- |
| `--workers` | 4 | one mutant at a time for each worker |
| `-p` in `GOFLAGS` | 2 | for each build, unless the user sets `GOFLAGS` |
| `GOMAXPROCS` of a test binary | CPUs ÷ workers | so the test binaries do not use all the CPUs at once |

The workers take the mutants in the order of their files, so the mutants of one package follow each other.
The first mutant of a package pays for the cold build, and the next mutants reuse the build cache. The
coverage runs of different packages run at the same time, as many as there are workers.

## Commands

| Command | Does | Exit |
| --- | --- | --- |
| `mutants run` | runs the mutants of the changed lines | 0 no survivor, 10 survivors, caller gaps or rejected proposals, 1 no survivor but a mutant with no verdict, 124 the limit, 2 a usage or tool error, 130 SIGINT or SIGTERM |
| `mutants run --all FOLDER...` | runs the mutants of whole packages | same |
| `mutants rerun ID` | runs one mutant again, with no cache. It takes the id with or without the `[ ]` of a row. When the tests fail with the real code, its last line is `NO VERDICT: ...`. | 0 killed or equivalent, 10 lived or not covered, 1 no verdict, 2 a text that is not an id, an unknown id, or an error before the mutant runs |
| `mutants operators` | lists the operators and their rules | 0 |
| `mutants config init` | writes a first `.mutants.yml`, with the default branch of origin and the build tags of the tests | 0 written, 2 the file exists |
| `mutants version` | prints the tag of the binary, or its commit when it has no tag | 0 |
| `mutants update` | replaces the binary with the latest release, or with the latest prerelease | 0, or 1 on an error |

Each command exits 2 for a usage error, for example a flag that it does not know.

The flags of `run`: `--base`, `--workers`, `--limit`, `--build-limit`, `--tags`, `--operators`,
`--format rows|json`, `--json PATH`, `--stryker PATH`, `--proposals PATH`, `--caller-gaps`. The flags of
`rerun`: `--base`, `--tags`, `--build-limit`.

`rerun` finds the mutant with all the rules of its operator, also an operator that is off by default, and
with no diff. Then it reads the changed lines against `--base` for the tests of a changed caller, runs the
coverage and the mutant as `run` does, and prints one row with the detail of the status.

## Output

The rows are for a person or an agent. Each row is one mutant that needs a look, grouped by status. A KILLED
or a NOT VIABLE mutant gets no row:

```text
LIVED:
  internal/order/handler.go:42 BRANCH_IF: { return nil, fmt.Errorf("load the accounts ... -> {}  [internal/order/handler.go:(*Handler).accounts:BRANCH_IF#1]
    and 1 mutant inside it that no test runs
mutants: 81, killed: 64, lived: 1, not covered: 3, not viable: 13 (base 1a2b3c4d5e)
```

A NOT COVERED mutant in the code of another survivor gets no row of its own: the row of that survivor counts
it. Here the `ERROR_REMOVE` of the `fmt.Errorf` on line 43 is inside the branch that the `BRANCH_IF` empties.
Both rows told one fact, that no test makes the call fail, and a review that read them as two gaps paid
twice. The last line still counts each mutant, and the JSON gives the folded mutant the id of its survivor in
`inside`. Only a NOT COVERED mutant folds, and only when its whole edit lies in the edit of a LIVED mutant or
of a NOT COVERED mutant with its own row. A LIVED mutant inside another one keeps its row, because a test runs
its code and the gap is a different one.

An EQUIVALENT mutant gets a row with its reason on the next line, so that a reviewer reads the claim in the
output too. A stale entry of the list of equivalent mutants gets a row under `STALE EQUIVALENT ENTRIES`, with
the file and the line of the entry.

Each row shows the original and the replacement on one line, cut at 40 characters. When both are long, both
start a few words before the first difference, so that the row shows it. An empty replacement shows as
`(nothing)`.

A package with no test files gives one row for all its mutants, not one row for each mutant:

```text
NOT COVERED:
  package cmd/report has no test files: 502 mutants
```

When the package has test files, but each one needs a build tag that the run does not name, the row names the
tags, for example `the test files of package store need the tag integration: name it with --tags or go.tags`.
The adapter reads the build lines of the test files in the folder of the package. It leaves out the tags of an
operating system, an architecture and a Go version, which `--tags` cannot change, and each tag that the run
already names.

`--format json` prints every mutant as one JSON document: `base`, and `mutants` with the fields `id`, `file`,
`line`, `column`, `operator`, `status`, `original`, `replacement`, `bug`, `detail` and `inside`. `detail`
tells why the mutant has its status. With `--proposals` and `--caller-gaps`, the document also holds
`proposals` and `callerGaps`, as [The JSON report](usage.md#the-json-report) shows.
`--stryker` writes version 2 of the `mutation-testing-elements` report format, which has an HTML viewer and
does not depend on the language. The progress lines and the messages go to stderr, so they do not mix with
the JSON on stdout.

## Config

A repository can keep its settings in `.mutants.yml` at its root. A flag wins over the file. An unknown key
is an error that names the key, its line and the known keys. The settings of one language are under the key
of the language, so a repository with two languages keeps them apart.

Without `.mutants.yml` at the root, `mutants` reads `mutants.yml` in the git folder that the work trees share,
from `git rev-parse --git-common-dir`. Git does not track that file, and one file serves each work tree of the
clone. When both files exist, `mutants` reads only `.mutants.yml`, and writes on stderr that it ignores
`mutants.yml`. Each error names the file that `mutants` read.

```yaml
base: origin/main
workers: 4
operators: [-ERROR_CAUSE_REMOVE]
exclude: ["**/*_gen.go", "vendor/**"]
go:
  tags: [unit]
  zero_functions: [maybe.None, money.Zero]
```

`go.zero_functions` names the functions that return the zero value of their type, as `package.Function` with
the name of the package, not its path. `NAMED_VALUE_REMOVE` skips a field or a map entry whose value is a call
of one of them, and `RETURN_EMPTY` skips a struct literal whose fields are all such calls, because the change
gives the same value.

`go.exclude_types` names the types that get no mutant, as globs of the name of the type, such as `Fake*`. A
method of such a type, and a function that returns one, get no mutant. A fake that the tests of other
packages use must live in a file that is not a test file, and its mutants are noise: on a measured PR, two
NOT COVERED rows of a `FakeService` reached the review. The filter reads the receiver and the results of the
declaration, so it needs no type check and does not depend on the diff.

v1 keeps no cache. Its one state file is the store of accepted proposals, in
`$(git rev-parse --absolute-git-dir)/mutants/`, so the work tree stays clean. The rules for a scan, the
mutated files, the overlays, the test binaries, the build cache entries of the mutants and the coverage
profiles go to temp folders that `mutants` removes after each use. The v2 cache goes in the same folder
as the store.

## Packages

```mermaid
flowchart TD
    CMD["internal/cmd<br/>run, rerun, operators"]
    RUN["internal/run<br/>one run, from the changed lines to the verdicts"]
    DIFF["internal/diff<br/>diff.Lines, diff.Repository"]
    OP["internal/operator<br/>operator.Rule, operator.Hook, operator.Matcher"]
    AG["internal/operator/astgrep<br/>the ast-grep CLI"]
    MUT["internal/mutant<br/>mutant.Mutant, mutant.ID, mutant.Status, mutant.Runner"]
    LANG["internal/language<br/>language.Adapter"]
    GO["internal/language/golang<br/>go list, go/types, coverage, the Go runner"]
    PY["internal/language/python<br/>declarations, coverage.py, the Python runner"]
    EX["internal/language/elixir<br/>declarations, :cover, the Elixir runner"]
    TS["internal/language/typescript<br/>declarations, istanbul coverage, the vitest and jest runners"]
    REP["internal/report<br/>rows, JSON, Stryker"]
    PROP["internal/proposal<br/>proposal.Proposal, proposal.Store"]
    EQ["internal/equivalent<br/>equivalent.List, equivalent.Entry"]
    PROG["internal/progress<br/>the progress lines"]
    PROC["internal/process<br/>process.Command"]
    CMD --> RUN
    CMD --> AG
    CMD --> GO
    CMD --> REP
    CMD --> EQ
    EQ --> MUT
    RUN --> DIFF
    RUN --> OP
    RUN --> LANG
    RUN --> MUT
    RUN --> PROP
    RUN --> EQ
    RUN --> PROG
    AG --> OP
    GO --> LANG
    GO --> DIFF
    GO --> OP
    GO --> MUT
    GO --> PROC
    PY --> LANG
    PY --> AG
    PY --> MUT
    PY --> PROC
    EX --> LANG
    EX --> AG
    EX --> MUT
    EX --> PROC
    TS --> LANG
    TS --> AG
    TS --> MUT
    TS --> PROC
    LANG --> DIFF
    LANG --> OP
    LANG --> MUT
    REP --> RUN
    REP --> MUT
```

An arrow means "imports". The diagram leaves out the other imports of `cmd`, and the packages `release` and
`version`, which only the commands `update` and `version` use. `cmd` gives the ast-grep matcher and the Go
adapter to `run`, so `run` knows only the interfaces. `cmd` writes the reports from the mutants that `run`
gives back.

| Package | Holds |
| --- | --- |
| `diff` | `diff.Lines`, the changed lines of each file, and `diff.Repository`, the git calls that read them |
| `operator` | the catalog of the operators, the rule packs, the skip rules, `operator.Rule`, `operator.Hook`, `operator.Matcher`, and the hooks |
| `operator/astgrep` | an `operator.Matcher` that calls `ast-grep scan --json` and parses its matches |
| `mutant` | `mutant.Mutant` with `Apply`, which puts the mutant into a source, `mutant.Status`, `mutant.Runner`, and `mutant.ID` with the `mutant.Counter` that numbers the ids |
| `language` | `language.Adapter`: the name of its rule pack, the files it supports, its filters, the function that holds an offset, its coverage and its runner. `language.CallerGapFinder`: the caller gaps of a language that has the check. |
| `language/golang` | the Go adapter |
| `language/python` | the Python adapter, with its import hook and its pytest plugin |
| `language/elixir` | the Elixir adapter, with its two Mix tasks: one that tests one mutant in a new VM, and one for the reused VMs |
| `language/typescript` | the TypeScript and JavaScript adapter, with the wrapper configs of vitest and jest, and the transformer of jest |
| `process` | `process.Command`, which runs a program of a runner in a process group of its own, with a time limit, and stops each process of the group when the program ends. `RunAgainAfterTimeout` runs the program a second time with twice the limit, and `process.TestLimit` gives the limit of the tests of one mutant from its baseline. |
| `run` | one run: changed lines, candidates, filters, ids, scope, proposals, stale equivalent entries, caller gaps, coverage and workers |
| `report` | the rows, the line for a run with no mutant, the JSON and the Stryker format |
| `equivalent` | the list of equivalent mutants: the file format, the place of the file, and the match of an entry and a mutant |
| `proposal` | the file format of the proposed mutants, the place of each edit in its file, the number of their ids, the summary of the proposals of a run, and the store that `rerun` reads |
| `progress` | the progress line of each step, on stderr |

```go
package language

// Adapter is everything that the core needs from one language. A file is a path from the root of the
// repository.
type Adapter interface {
	Name() string
	Extensions() []string
	Keep(candidate operator.Edit) bool
	Function(file string, offset int) string
	// Uncovered maps each mutant that no test runs to its detail: empty, or a text that holds for each mutant of
	// one package.
	Uncovered(ctx context.Context, mutants []mutant.Mutant) (map[mutant.ID]string, error)
	Runner() mutant.Runner
}

// An adapter must not implement CallerGapFinder without the check, because a run reads an empty result as no gap.
type CallerGapFinder interface {
	CallerGaps(ctx context.Context, changed diff.Lines) ([]CallerGap, error)
}
```

ast-grep is a separate binary. mise pins its version beside the other tools, and `mutants` checks the
version when it starts.

## Tests of the tool

| Level | What it checks |
| --- | --- |
| Unit (`-tags=unit`) | the parse of a diff with each prefix setting, the scope of edits, the ids, the filters, the status of each exit, each rule against a small Go source. The tests of `run` use the real rules and ast-grep, and a fake `language.Adapter`. |
| End to end (`e2e/`) | the binary against small Go modules in git repositories that the tests make, with known answers |
| Acceptance | a real branch with known test gaps, two runs, compared mutant by mutant |

The end-to-end fixtures:

| Fixture | Expected |
| --- | --- |
| Two figures of one type with equal values in the test | `NAMED_VALUE_SWAP` LIVED. With different values in the test: KILLED. |
| An error branch that no test enters | `BRANCH_IF` LIVED and `ERROR_REMOVE` NOT COVERED |
| A condition that holds the only use of a variable and of an import | `EXPRESSION_REMOVE` LIVED, not NOT VIABLE |
| A deadline that a test checks one hour before and one hour after | `CONDITIONALS_BOUNDARY` LIVED. With a check at the deadline itself: KILLED. |
| A due date three calendar days after a start, the `CALENDAR_DAY` rule of [operators.md](operators.md#operators-of-your-own) in the repository, and a test in UTC | `CALENDAR_DAY` LIVED. With a test in Sydney across the start of daylight saving time: KILLED. |
| A loop over a list that a test runs with one item | `BREAK_AT_END` LIVED. With two items: KILLED. |
| A swap that lives, and an entry for it with a reason in `.mutants/equivalent.yml` | EQUIVALENT, with the reason as the detail, and exit 0 |
| A busy loop and a removed `close` | TIMED OUT for both, and the child process of the test is not alive after the run |
| `diff.mnemonicPrefix=true` in the git config of the fixture | the same mutants as without it |
| An untracked new file | its mutants run, and `git status` is the same after the run |
| A folder name that differs from its package name | the mutants run the tests of that package |
| A test file with a build tag | with `--tags`, its tests run |
| Two runs | the same verdicts, mutant by mutant |
| A package with no test files | one row with the count of its mutants, and each mutant in the JSON |
| A file of proposals, with one that lives, one that dies and one whose `old` occurs two times | LIVED and KILLED, the third rejected with "old found 2 times", and `git status` the same after the run |
| A file of proposals, with one that dies and one whose `old` occurs two times | KILLED, the second rejected, and exit 10 |
| A committed file, with `--operators=none` and `--proposals-anywhere`, and two proposals with the same edit and different refs | one mutant with both refs, the rejected proposal with its ref, and exit 2 for `--operators=none` alone |
| A proposed mutant after the run | `rerun` finds it by its id without the file. After its `old` changes: exit 1, "the proposal does not fit the code". |
| A new check in one package, and a changed caller that calls it but whose tests use a fake | with `--caller-gaps`: the statements of the check in the rows and the JSON, and exit 10 |

## Later

| Version | Adds |
| --- | --- |
| v2 | **Test selection by coverage.** A map from each line to the tests that run it, so a mutant runs only those tests. This was the main speed gain of gomutants. |
| v2 | **A cache.** A verdict keyed by a hash of the package files, the test files, the rules and the `mutants` version, so a second run reuses it. |
| v3 | Other languages that ast-grep parses: the same shape, a rule pack and a runner. |
| later | **A command that proposes mutants.** For a CI job with no AI agent, `.mutants.yml` names a command. The command reads a JSON request on stdin, with the changed functions and the diff, and writes proposals on stdout in the format of `--proposals`. Any model then works through its own CLI, and `mutants` still holds no key and makes no network call. |

## Decisions

**Why ast-grep rather than tree-sitter.** ast-grep is tree-sitter plus a pattern language, a rewriter and the
grammars. With tree-sitter alone, `mutants` has to build those three again. The rules then stay data that a
user can add to without a new release.

**Why the ast-grep CLI rather than a library.** ast-grep has no Go binding. One call returns all the matches
as JSON, and the parse takes much less time than one test run.

**Why `mutants` starts ast-grep rather than read its matches from a pipe.** With a pipe, an ast-grep that
fails gives empty input. Unless the shell has `pipefail` on, the pipe returns exit 0, and `mutants` reports a
clean result for 0 mutants. That is the same fault as a diff with the wrong prefix. When `mutants` starts
ast-grep, it reads the exit code, stderr and the version. A pipe also leaves the hard parts to the caller: the
changed files, and the rule packs that live in the binary.

A pipe does not remove the tie to ast-grep. `mutants` still parses the JSON of ast-grep, because the hooks,
the filters and the ids take matches as input. With a pipe, `rerun ID` needs the user to repeat the exact
ast-grep call, and a script or an agent that runs `mutants` gets two commands and two exit codes. A unit test
can give `run` a fake `operator.Matcher` with fixed matches, so a test of the core does not need ast-grep.
Another generator, for example comby, is a second `operator.Matcher`.

**Why the binary rather than `go test`.** The binary gives a test failure and a build failure from two
different commands, and Go's test cache never answers.

**Why the whole package in v1 rather than the tests that cover a line.** A run of the whole package gives a
correct verdict with no map. For a branch of about 100 mutants, it takes about 1 to 2 minutes with 4 workers.
The map comes in v2, for speed.

**Why the coverage takes mutants rather than files.** A line is not enough to say that no test runs a
mutant. The code after a function literal shares a line with the end of the block of the literal, and the
profile has no block for that code. So the adapter needs the line and the column of each mutant, and
returns the ids of the mutants that no test runs.

**Why the ids count after the filters and before the scope.** The scope depends on the diff, and the diff of a
run with `--base HEAD` differs from the diff of a run on the whole branch. When `n` counts only the mutants in
scope, one mutant gets two ids. The filters depend only on the code, so the ids can count after them, and have
no gaps.

**Why the limit has a margin and a second run.** A limit of only 3 × the baseline gave false TIMED OUT
verdicts on the measured monorepo, under a load average of 10 to 20: 3 × 1.2 s for a mutant that a test
kills in 0.55 s alone. PIT adds 4 s to its factor, and Stryker adds 5 s. A second run with twice the limit
costs time only for a mutant that really hangs, and such a mutant is rare.

**Why the build limit comes from the build of the real code.** A fixed limit of 120 s gave INFRA ERROR to
11 builds of one large package on the measured monorepo, under a load average of up to 111. The build of
the real code runs under the same load, so 3 × its time fits the package and the host.

**Why an operator is required or optional, in one catalog for each language.** `--operators`, `.mutants.yml`
and the ids name operators. When each language has its own operators, one setting means two different changes
in two repositories, and the list of operators holds changes that the language of the reader cannot make. So
the catalog has one list of names, and an operator is the same change in each language that has it. Each
operator of the catalog has a tier:

- A **required** operator has a rule in each language. A language leaves one out only when it has no such
  code, for example a `switch` in HCL, and the catalog gives the reason. A rule for an operator that the
  language leaves out is an error, because the two disagree. `mutants operators` shows each left-out operator
  with its reason, so a reader does not take the gap for an operator that found nothing.
- An **optional** operator has a rule only in the languages where it makes sense, such as `count` to `0` in
  Terraform. A language with no rule for it gives no reason. A new operator starts optional, and it becomes
  required when each language has a rule for it.

A required operator that two or more languages leave out becomes optional, and a test of the catalog checks
this limit. So the gaps in the required operators stay few, and an operator that only some languages have
makes no gap in the others.

The tier tells whether a language must have an operator, and the default tells whether it runs. They are
separate: a required operator can be off by default, as `ERROR_CAUSE_REMOVE` is. Today each operator of the
catalog except `GUARD_REMOVE` and `RETURN_ERROR` is required, and Go, Python, Elixir and TypeScript have a rule for each of
them. Only Elixir has a rule for `GUARD_REMOVE`, which removes the guard of a clause, and for `RETURN_ERROR`,
which changes an ok tuple that a function returns to an error tuple.

Separate sets of operators, for example one for programming languages and one for infrastructure such as
Terraform, do not fit. Most operators, such as the comparisons, the logic and the numbers, are the same change
in both kinds of language. So separate sets either copy these names, which then name two changes, or split
them between the sets. A repository with Go and Terraform code then needs one setting for each set. A change
of one library, such as the `AddDate` of calendar days in Go, stays a rule of a repository.

**Why the settings that git does not track are in the shared git folder.** A tool or an agent can make a new
linked work tree for each change, and copy no untracked file into it. A file in the git folder that the work
trees share serves each work tree with no copy, and git never tracks it. `.mutants.yml` wins and the two files
do not merge, so a reader of `.mutants.yml` sees each setting of the run. The line on stderr tells why a
setting in `mutants.yml` has no effect. The rules follow the same order for each kind and language: a folder
such as `.mutants/skip/go/` with rules wins over `mutants/skip/go/` in the shared git folder. So a person can
add rules to a repository whose team has none, with no commit, and a folder of the repository still holds
each rule of its kind when it has one.

**Why NAMED_VALUE_REMOVE runs by default.** On 12 measured PRs, it made 329 mutants, about a third more than
the other operators made, and 40 of them lived. About 33 of the 40 were fields that no test reads, for example
a rule that loses one of its conditions. Three more were values that `zero_functions` now skips. So most of
its survivors are real test gaps, and they are worth the longer run.

**Why a map whose key has a basic type gets one mutant.** The key of such a map is data, such as a street suffix or the id of a client. A survivor of one entry asks for a test of that entry, and that test restates the map. In one run, the entries of one map of street suffixes made 309 survivors, and each got the same reason for no test. In another run, one test restated a map of 17 entries to close 16 survivors. A key of a named type, such as a case type, is one value of a known set. One test can walk the set and kill the mutant of each entry, with no copy of the map, so each entry keeps its mutant.

**Why a kill runs the tests again.** A test can fail for a reason other than the mutant: a test that depends on
the time or on the order of goroutines, or two workers that write the same rows of one test database. Such a
failure gives KILLED, and a false KILLED hides a gap in the tests. The second run costs one more test run for each
KILLED mutant: in Go, only a run of the test binary, which is built already, and in Python, Elixir and TypeScript, the whole
command. The second run runs the same tests in the same order, not only the test that failed, because a mutant can
make a test fail only after an earlier test changed the state.

**Why the Elixir runner runs a kill once by default.** Each run of the Elixir runner starts a new VM. On a Phoenix
app with 94 tests, the start took 2.0 s to 2.2 s, and the tests of a killed mutant 0.55 s. On five files of that
app, the second run used 60 % to 80 % more CPU, and no mutant was UNSTABLE. So the second run is off unless
`elixir.confirm_kills` is `true`.

**Why an equivalent mutant still runs.** The entry is a claim. When a later test kills the mutant, the run
shows KILLED, and the claim was wrong. A run that skipped the mutant shows nothing.

**Why an entry does not compare the number of the id.** The number counts the mutants of one operator in one
function, in source order. A new `if` earlier in the function changes the number of each later mutant of that
operator, and the entry then fits nothing. The function, the operator and the text of the edit change only
when the code of the mutant changes.

**Why a stale entry does not change the exit code.** A stale entry fits no mutant, so it hides no survivor
now. A later change can bring back a mutant that the entry fits, and the claim of the entry can then be wrong.
The rows and the JSON report name it, so that the author removes it in the same change.

**Why the reused VMs of Elixir are experimental and off by default.** On a Phoenix app with 94 tests, on
`decimal` and on `nimble_options`, the tests call most code at run time, and the reused VMs ran 2.5 to 4 times
as fast. On `jason`, much code runs while the test files compile, through macros and sigils, and each LIVED
mutant of such a module runs again in a new VM. There, the reused VMs ran no faster. On five projects with both
runners, the verdicts matched, apart from timeouts when the machine was busy. But a reused VM can keep state from
an earlier mutant: on `plug`, a test with no relation to a mutant killed it in a reused VM, and the cause is not
known. A new VM for each mutant cannot keep such state, so it stays the default.

**Why a reused VM checks a LIVED mutant by its module and not by its line.** The lines that ran before the first
test, from `:cover`, give fewer new VMs: 11 against 30 on the Phoenix app, and 31 against 452 on `decimal`. But
the check by line needs four rules: the counted lines, the lines of the function for a guard or for the last
literal of a clause, the whole file for a module attribute, and a new VM for each mutant of module-level code,
such as an `if` that chooses which macro a module defines. The measurement found the last two only through
mutants that an earlier version missed. The check by module needs one fact, whether the module loaded before the
first test, and it sends to a new VM each mutant that the check by line sends there.

**Why the move of a limit skips the side of CONDITIONALS_BOUNDARY also when that operator is off.** The ids count
after the filters, and `rerun` runs only the operator of its id. A filter that reads the operators of the run
gives one mutant two numbers. So with `--operators=-CONDITIONALS_BOUNDARY`, no mutant moves a limit to the side
that the boundary tests.

**Why RETURN_TRUE is its own operator.** `true` is not a zero value, so it does not belong in `RETURN_EMPTY`.
Without it, a guard that returns `false` gets no mutant.

**Why CONDITION_TRUE changes only an if with no else.** `BRANCH_IF` already makes the body of such an `if` run
never. With an `else`, `CONDITIONALS_NEGATION` and `BRANCH_ELSE` test both sides. A true condition is the one
change that needs a test where the condition is false and the body must not run. For a guard such as
`if !slices.Contains(ids, id)`, or `if m[k] == nil { m[k] = map[string]int{} }`, the first test kills each
other operator, because their mutants drop the item or write to a nil map, so the guard looks tested. On one
measured branch, two such guards had no test of their false side, and only hand-written proposals found them.

**Why a caller gap needs the reach of the changed lines.** A caller whose tests use a fake for its callee
never runs the callee, and that is often the intent: the tests of the callee test the callee. When the check
reported each line of each callee that no caller test runs, those callers gave rows that are not gaps. A
changed line that calls the callee directly, for example a call of a constructor in the setup of the caller, is new code that
depends on the real callee, so its reach is where a gap matters. On three measured implement runs, 22 of 24
caller gaps were still not gaps. Most were methods of a built value that the caller never called, such as
`MarshalJSON`, `Parse` or `Doc`, and error branches that the fakes of the caller could not make fail. So a
method of a built value needs a call with its name, and a statement inside `if err != nil` is left out.

**Why mutants reads proposals and never calls a model.** An AI agent that writes or reviews the change is
already a model, and it knows the purpose of the change and the diff. A model SDK, its keys and network access
do not belong in a test tool that must give the same verdict offline, each time. A file of proposals keeps
`mutants` deterministic: the same file and the same code give the same mutants and ids.

**Why read untracked files rather than add them to the index.** A change to the index can stay behind when a
run stops halfway, and the user then sees files that they did not stage.
