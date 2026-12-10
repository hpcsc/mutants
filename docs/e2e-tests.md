# How the end-to-end tests work

The end-to-end tests run the mutants binary as a person or an agent runs it. They find faults that the Go
tests cannot find: the real output, files on disk, processes that stay alive, and exit codes.

The tests are in `e2e/`. `e2e/testUtils.ts` has the helpers, `e2e/fixtures.ts` has the Go code that more than
one test file uses, and `e2e/tests/` has the tests:

| File | Tests |
| --- | --- |
| `run.test.ts` | the core of `mutants run` and `mutants rerun`: the diff, the settings, the reports, the proposals and the exit codes. Its fixtures are Go code, but no test depends on how the Go adapter works. |
| `go.test.ts` | the Go adapter: its filters, its coverage, its runner, its build cache and its caller gaps |
| `python.test.ts` | the Python adapter: its skip rules, its coverage, its test selection, its runner and its projects, and a repository with Go and Python code |
| `elixir.test.ts` | the Elixir adapter: its skip rules, its coverage, its runner and its projects, and a repository with Go and Elixir code |
| `typescript.test.ts` | the TypeScript adapter with vitest and with jest: its skip rules, its coverage, its runner and its projects, a repository with a vitest project and a jest project, and a repository with Go and TypeScript code |
| `snapshot.test.ts` | each mutant that the operators make in a fixed Go project, a fixed Python project, a fixed Elixir project and a fixed TypeScript project, against the lists in `tests/__snapshots__/` |
| `cli.test.ts` | the root command, `mutants config init` and `mutants version` |
| `update.test.ts` | `mutants update` |

## Parts

| Part | Job |
| --- | --- |
| vitest | Finds and runs the tests in `e2e/tests/`. |
| tuistory | Starts a program in a pseudo-terminal, sends keys to it, and gives its screen as text. |
| node-pty | Makes the pseudo-terminal for tuistory. |
| ghostty-opentui | The terminal emulator in tuistory. It turns the output of the CLI into a screen of text. |
| `testUtils.ts` | Makes throwaway folders and git repositories with Go modules, Python projects, Mix projects, vitest projects or jest projects, starts the CLI, and deletes the folders after each test. |
| `globalSetup.ts` | Makes the two venvs of the Python fixtures and the two npm installs of the TypeScript fixtures, when the environment does not give them. |

```mermaid
flowchart LR
    T["test in e2e/tests"] -- "press, type" --> TU["tuistory"]
    TU -- "keys" --> PTY["pseudo-terminal"]
    PTY --> SH["sh -c (the CLI, then echo the exit status)"]
    SH --> C["mutants"]
    C -- "escape sequences" --> PTY
    PTY -- "bytes" --> E["ghostty-opentui emulator"]
    E -- "screen text" --> TU
    TU -- "waitForText, text" --> T
```

## Plain commands and screen tests

Two helpers start the CLI:

| Helper | Use for | How it works |
| --- | --- | --- |
| `runCli(cwd, args, env)` | Commands that print and stop, such as `run`, `rerun`, `version` and `update` | Starts the CLI as a child process with pipes. It gives stdout, stderr and the exit status. |
| `openCli(cwd, args, env)` | The screen, and commands that ask for input | Starts `sh -c 'printf "\033[20l"; <env> <cli> <args>; echo "EXIT:$?"'` in a pseudo-terminal. When the CLI stops, the shell writes its exit status on the screen, so a test can wait for `EXIT:0`. [New line mode](#new-line-mode) tells why the command starts with `printf`. |

`runCli` does not block. The update tests run a fake server in the test process, and that server must
answer while the CLI waits for it.

## New line mode

The emulator in tuistory starts in new line mode. In that mode, a line feed moves the cursor to the next
line and also back to column 1. A real terminal starts with the mode off, so a line feed keeps the column.

A full screen program, such as a Bubble Tea one, draws only the cells that change. It moves the cursor
down with a line feed and expects the column to stay the same. In new line mode, the text then goes to the
wrong column.

So `openCli` writes `\e[20l`, which turns new line mode off, before it starts the CLI.

## The run tests

Each run test makes a git repository with `goRepository(files)`. The repository holds a Go module and one
commit. The test then writes the code under test with `writeFiles`, so that git sees untracked files, and
runs `mutants run --base HEAD`. `runMutants(dir, args)` adds `--format json` and gives the mutants of the
report.

Each fixture has a known answer from the design:

| Fixture | Expected |
| --- | --- |
| Two figures of one type with equal values in the test | `NAMED_VALUE_SWAP` LIVED. With different values in the test: KILLED. |
| An error branch that no test enters | `BRANCH_IF` LIVED and `ERROR_REMOVE` NOT COVERED, with `inside` in the JSON and no row of its own |
| A line whose only change is its white space, and a line with a real change | a mutant on the second line only |
| A function that only the tests of a changed caller run, and two proposals in it | KILLED by the test of the caller, and LIVED with the caller in the detail. `rerun --base HEAD` gives the same verdicts, and `rerun` with a base that git cannot read gives NOT COVERED and says why. |
| `go.exclude_types: [Fake*]`, a fake with a method and a constructor | a mutant in the real type only |
| A condition that holds the only use of a variable and of an import | `EXPRESSION_REMOVE` LIVED, not NOT VIABLE |
| A deadline that a test checks one hour before and one hour after | `CONDITIONALS_BOUNDARY` LIVED. With a check at the deadline itself: KILLED. |
| A due date three calendar days after a start, the `CALENDAR_DAY` rule of [operators.md](operators.md#operators-of-your-own) in the repository, and a test in UTC | `CALENDAR_DAY` LIVED. With a test in Sydney across the start of daylight saving time: KILLED. |
| A loop over a list that a test runs with one item | `BREAK_AT_END` LIVED. With two items: KILLED. |
| A swap that lives, and an entry for it with a reason in `.mutants/equivalent.yml` | EQUIVALENT, with the reason as the detail, and exit 0 |
| A busy loop and a removed `close` | TIMED OUT for both, and the child process of the test is not alive after the run |
| `diff.mnemonicPrefix=true` in the git config of the fixture | the same mutants as with `false` |
| An untracked new file | its mutants run, and `git status` is the same after the run |
| A folder name that differs from its package name | the mutants run the tests of that package |
| A repository in a folder whose name has spaces, parentheses and an apostrophe | the same verdicts as in any other folder |
| A `go.work` with two modules, and a function in one module that only the tests of the other module run | its mutants get their verdicts from the tests of the other module |
| A file with `import "C"` | its mutants run, also the ones that need types, and get the same verdicts as in a file without cgo |
| A test file with a build tag | without `--tags`, the detail names the tag, and with `--tags`, its tests run |
| Two runs | the same verdicts, mutant by mutant |
| A package with no test files | one row with the count of its mutants, and each mutant in the JSON |
| A file of proposals, with one that lives, one that dies and one whose `old` occurs two times | LIVED and KILLED, the third rejected with "old found 2 times", and `git status` the same after the run |
| A file of proposals, with one that dies and one whose `old` occurs two times | KILLED, the second rejected, and exit 10 |
| A committed file, with `--operators=none` and `--proposals-anywhere`, and two proposals with the same edit and different refs | one mutant with both refs, the rejected proposal with its ref, and exit 2 for `--operators=none` alone |
| A proposed mutant after the run | `rerun` finds it by its id without the file. After its `old` changes: exit 1, "the proposal does not fit the code". |
| A new gate, and a changed caller that wires it in but whose tests use a fake | with `--caller-gaps`: the statements of the gate in the rows and the JSON, and exit 10 |

A Python test makes its repository with `pythonRepository(files)`. The repository holds `pyproject.toml`,
which puts the root on the path of pytest, and a `.gitignore` with `.venv`. Its `.venv` is a link to a venv
with pytest and coverage.py, or with pytest only for `pythonRepository(files, pythonVenv(false))`. The
`.gitignore` holds `.venv` and not `.venv/`, because a pattern with `/` matches only a folder, and git then
shows the link as an untracked file.

| Fixture | Expected |
| --- | --- |
| Two keyword arguments with a `#` comment between them, and equal values in the test | `NAMED_VALUE_SWAP` LIVED. With different values in the test: KILLED. |
| An error branch that no test enters | `BRANCH_IF` NOT COVERED |
| A second test file that runs no line of the mutant | the second test runs only in the coverage run |
| A loop over a list that a test runs with one item | `BREAK_AT_END` LIVED. With two items: KILLED. |
| A constant that the mutant makes raise `IndexError` when the module loads | KILLED, with `IndexError` in the detail |
| A proposal that does not compile | NOT VIABLE, and `rerun` exits 1 |
| A loop that the mutant makes endless, in a test that starts a child process | TIMED OUT, and no child process is alive after the run |
| An untracked new file | its mutants run, and `git status --ignored` is the same after the run |
| A venv without coverage.py | exit 2, and a message that tells to add coverage or pytest-cov |
| A test that fails with the real code | exit 2, and a message that names the project |
| A project in a subfolder, with its own `pyproject.toml` and `.venv` | its mutants run with its tests |
| A call of a logger and a type annotation | no mutant in them |
| A Python mutant that lives | `rerun` exits 10 |
| Go and Python code in one repository | the mutants of both, and the Stryker report gives the language of each file |
| `exclude: ["**/*.py"]` | no mutant of a Python file |

An Elixir test makes its repository with `elixirRepository(files)`. The repository holds `mix.exs` of a
project with no dependencies, `test/test_helper.exs`, and a `.gitignore` with `/_build/`, the build that
`mutants` makes as `mix test` does.

| Fixture | Expected |
| --- | --- |
| Two keywords of a map with a `#` comment between them, and equal values in the test | `NAMED_VALUE_SWAP` LIVED. With different values in the test: KILLED. |
| An error branch that no test enters | `BRANCH_IF` NOT COVERED |
| An `Enum.reduce` over a list that a test runs with one item | `BREAK_AT_END` LIVED. With two items: KILLED. |
| A proposal that does not compile | NOT VIABLE, and `rerun` exits 1 |
| A recursion that the mutant makes endless, in a test that starts `cat` through a port | TIMED OUT, and no `cat` is alive after the run, because each VM stops |
| Two runs of the same mutants, the second with `elixir.reuse_vm: true` | the same verdict for each mutant, and no VM alive after the second run |
| An untracked new file | its mutants run, and `git status --ignored` adds only `_build/` |
| A module that does not compile | exit 2, and a message that names the project |
| A test that fails with the real code | exit 2, and a message that names the project |
| A project in a subfolder, with its own `mix.exs` | its mutants run with its tests |
| A call of `Logger` and a typespec | no mutant in them |
| An Elixir mutant that lives | `rerun` exits 10 |
| Go and Elixir code in one repository | the mutants of both, and the Stryker report gives the language of each file |
| `exclude: ["**/*.ex"]` | no mutant of an Elixir file |

A TypeScript test makes its repository with `vitestRepository(files)` or `jestRepository(files)`. The
repository holds the `package.json` of a vitest project or of a jest project, and a `.gitignore` with
`node_modules`. Its `node_modules` is a link to one npm install of pinned packages: vitest and
`@vitest/coverage-v8`, or jest, ts-jest, typescript and `@types/jest`. A jest repository also holds a
`tsconfig.json` with `isolatedModules`, so that ts-jest checks no types and the runs stay short.

| Fixture | Expected |
| --- | --- |
| Two properties of an object with a `//` comment between them, and equal values in the test, with vitest and with jest | `NAMED_VALUE_SWAP` LIVED. With different values in the test: KILLED. |
| An error branch that no test enters, with vitest and with jest | `BRANCH_IF` NOT COVERED |
| A loop over a list that a test runs with one item | `BREAK_AT_END` LIVED. With two items: KILLED. |
| A proposal that does not parse | NOT VIABLE, with `Transform failed` in the detail, and `rerun` exits 1 |
| A loop that the mutant makes endless, in a test that starts `sleep` | TIMED OUT, and no `sleep` is alive after the run |
| An untracked new file, with vitest and with jest | its mutants run, and `git status --porcelain --ignored` is the same after the run |
| A test that fails with the real code, with vitest and with jest | exit 2, and a message that names the project |
| A project in a subfolder, with the vitest of a folder above it | its mutants run with its tests |
| A JavaScript file and a `.tsx` file | the mutants of both |
| A `console` call and a type | no mutant in them |
| A TypeScript mutant that lives, with vitest and with jest | `rerun` exits 10 |
| A vitest project and a jest project in one repository | the mutants of each project get the verdicts of its own tests |
| Go and TypeScript code in one repository | the mutants of both, and the Stryker report gives the language of each file |

To keep each test short, a test names the operators that it needs with `--operators`.

## The snapshot tests

`snapshot.test.ts` runs each operator, also the ones that are off by default, on a Go project, a Python
project, an Elixir project and a TypeScript project that have no tests. So each mutant is NOT COVERED, and
no test runs. The test compares the id, the place, the status and the edit of each mutant with a list in
`tests/__snapshots__/`. A change to a rule, a skip rule or a filter then shows in review as a change of a
list. The TypeScript project holds a TypeScript file and a JavaScript file. The test also applies each
mutant of the TypeScript file alone, and checks it with `tsc --noEmit --strict`, so a filter that lets
through a change that the types forbid fails the test.

After a change on purpose, write the lists again, and read their diff before the commit:

```shell
cd e2e && EXECUTABLE=../bin/mutants-e2e BUILD_TAG=v0.1.0 npx vitest run tests/snapshot.test.ts -u
```

## The update tests

The update tests start a fake GitHub API in the test process and point the CLI at it with
`GITHUB_API_URL`. The fake release holds an archive for the platform of the test and a `checksums.txt`.
The "new binary" in the archive is a shell script, so the test can see that the update replaced the file.

```mermaid
sequenceDiagram
    participant Test
    participant API as fake GitHub API
    participant Copy as copy of the CLI
    Test->>API: listen on 127.0.0.1, on a free port
    Test->>Copy: mutants update, with GITHUB_API_URL set to the fake API
    Copy->>API: GET /repos/hpcsc/mutants/releases/latest
    API-->>Copy: tag v9.0.0 and two assets
    Copy->>API: GET the archive and checksums.txt
    Copy->>Copy: check the SHA-256, extract the binary, rename it over the old file
    Test->>Copy: run the file again
    Copy-->>Test: prints "the new mutants"
```

Each update test runs a copy of the CLI in its own folder. The update replaces that copy, so the other
tests keep the original binary.

## Where the tests run

| Command | Where | What it needs |
| --- | --- | --- |
| `task test:e2e` | Docker | Docker. CI runs this command. |
| `task test:e2e:local` | This machine | Node 24, Go, ast-grep 0.45.0 or later, and Python 3. The first run downloads pytest and coverage.py into `e2e/.venvs/`, and the packages of the TypeScript fixtures into `e2e/.npm-installs/`. |

For `task test:e2e:local`, the `node` on the `PATH` must be the Node 24 that mise installs. npm builds
node-pty for one version of Node, and vitest cannot load node-pty with another version. When an older Node
comes first on the `PATH`, put the Node of mise in front, for example with
`PATH="$(mise where node)/bin:$PATH" task test:e2e:local`.

Both commands build the CLI with the tag in `E2E_TAG` in `Taskfile.test.yml`, which is `v0.1.0`. They set
two environment variables for the tests: `EXECUTABLE`, the path of the binary, and `BUILD_TAG`, the tag.
The `version` and `update` tests compare the output of the CLI with `BUILD_TAG`.

The Docker image has two stages:

```mermaid
flowchart LR
    subgraph builder["stage 1: golang:1.27.1"]
        G["go build, with releaseTag set to v0.1.0"] --> BIN[/"mutants binary"/]
    end
    subgraph runner["stage 2: node:24-trixie-slim"]
        APT["apt-get install python3 python3-venv make g++ git"] --> VENV["the two venvs of the Python fixtures"]
        VENV --> NODE["the two npm installs of the TypeScript fixtures"]
        NODE --> GO["the Go toolchain from stage 1"]
        GO --> SG["npm install --global the ast-grep binary"]
        SG --> NPM["npm ci"]
        NPM --> RUN["npx vitest run"]
    end
    BIN --> RUN
```

`python3`, `make` and `g++` let npm build node-pty when no prebuilt node-pty fits the platform. Go also needs
the C compiler of `g++` for the fixture with `import "C"`. mutants needs
git, Go and ast-grep. The Python fixtures need two venvs: one with pytest and coverage.py, and one with pytest
only. The image makes them with fixed versions, and gives their folders to the tests in `E2E_PYTHON_VENV` and
`E2E_PYTHON_VENV_WITHOUT_COVERAGE`. The TypeScript fixtures need one npm install with vitest and one with
jest. The image makes them with fixed versions in `/opt/npm-installs/`, and gives their `node_modules` to the
tests in `E2E_VITEST_MODULES` and `E2E_JEST_MODULES`. `.dockerignore` leaves `e2e/.npm-installs/` out of
the build, because those installs are for the platform of this machine. The image installs the platform
package of ast-grep, for example
`@ast-grep/cli-linux-arm64-gnu`, because that package holds the binary and needs no install script. The image
runs `npm ci` when `e2e/package-lock.json` is in the repository, and `npm install` when it is not. Commit the
lock file, so every run installs the same packages.

`task test:e2e` starts the container with `--init`. The init process reaps the processes that mutants
stops, so that a test can see that they are gone.

In GitHub Actions, the `e2e` job in `.github/workflows/ci.yml` runs `task test:e2e` on `ubuntu-latest`,
which has Docker. The release workflow calls the CI workflow, so a release waits for these tests too.

## How to write a new test

For a command that prints and stops:

1. Make a folder with `scratchDir()`, or a git repository with a Go module with `goRepository(files)`, with
   a Python project with `pythonRepository(files)`, or with a vitest or a jest project with
   `vitestRepository(files)` or `jestRepository(files)`.
2. Run the command with `runCli(dir, args)`, or `mutants run` with `runMutants(dir, args)`.
3. Check the exit status, then the output.

For a command that shows a screen or asks for input:

1. Make a folder with `scratchDir()`.
2. Start the CLI with `openCli(dir)`.
3. Wait for text that shows that the screen is ready.
4. Send keys with `press`. Use `type` for text and for capital letters, because the key names in tuistory
   have lower case letters only.
5. Wait for the text that proves the result. Then check the rest of the screen with `expect`.

Keep these rules:

- **Wait for the text that you check, not for a title:** a program that loads in the background can show a
  title before its content.
- **Give each test its own folder:** `scratchDir()` makes the folder, and `onTestFinished` deletes it.
- **Do not change the terminal size:** `openCli` uses 160 columns and 40 rows, and the tests expect text
  that fits that size.
