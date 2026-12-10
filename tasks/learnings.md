# Implementation learnings

## Adapter tests that start a test framework must not run in the package folder
- Type: constraint
- Recorded: 2026-12-10
- Observed: task 12 — TypeScript and JavaScript support
- Learning: mutants runs the test binary of each mutant in the folder of its package, so a mutant that empties a temp-folder path makes a node-based adapter test write its wrapper config at a relative path, over the embedded source files of the package. internal/language/typescript/main_test.go changes the working folder to a temp folder in TestMain for this reason.
- Apply when: When the tests of an adapter run a test framework that writes files, or when clerk mutants leaves an embedded file of the package changed.

## clerk mutants needs operator groups for a package whose tests start node
- Type: constraint
- Recorded: 2026-12-10
- Observed: task 11 — TypeScript and JavaScript support
- Learning: clerk mutants stops at 600 s, and each mutant of internal/language/typescript runs the whole package test, about 50 CPU-seconds of node processes, so a task with more than about 40 mutants there gets an INCOMPLETE row. Run clerk mutants once for each group of operators with --operators, and keep at most 2 node scenarios in parallel (the slots channel in adapter_test.go), so that 4 mutant workers do not give false TIMED OUT verdicts.
- Apply when: When a task changes Go code in a package whose tests start vitest, jest or another node test runner.

## Reproduce each runtime finding of the audit before the fix
- Type: recurring-finding
- Recorded: 2026-12-10
- Observed: task 11 — TypeScript and JavaScript support
- Learning: The audit verifiers in this repo could not run go test, ast-grep or node, so each runtime finding came back NOT EXECUTED, and one of nine medium runtime findings (vitest skips the plugin for .mjs files) was false when a scenario ran it. Write the failing scenario first, and decline the finding when the scenario passes with no change.
- Apply when: When an audit round returns runtime findings whose evidence says NOT EXECUTED.

## istanbul counts columns in UTF-16 units and starts a function block at its body
- Type: pattern
- Recorded: 2026-12-10
- Observed: task 8 — TypeScript and JavaScript support
- Learning: coverage-final.json counts columns in UTF-16 code units and gives the loc of a function from its body, but mutants counts columns in bytes. covered_file.go starts the block of a function at its decl, and coverage.go converts the column of each mutant with utf16Column; a new reader of istanbul output must do the same, or a mutant after non-ASCII text, or in a parameter, gets the wrong verdict.
- Apply when: When code maps mutants to the blocks of istanbul or v8-to-istanbul coverage.

## The coverage of a second test framework is not a repeat of the first
- Type: recurring-finding
- Recorded: 2026-12-10
- Observed: task 12 — TypeScript and JavaScript support
- Learning: The breakdown called the jest coverage high certainty because it repeated the vitest coverage, but each framework matches its coverage globs from its own root (jest rootDir, vitest root), jest instruments no file outside rootDir, and the v8 provider of jest gives coarser blocks than babel. The task needed three fixes and two audit rounds; plan the coverage of each framework as a task of its own with scenarios for its root and its provider.
- Apply when: When a breakdown adds a second test framework or coverage provider to an adapter.

## Audit fixes of a shared adapter test file fold only into the newest task
- Type: constraint
- Recorded: 2026-12-10
- Observed: task 12 — TypeScript and JavaScript support
- Learning: Each task of the TypeScript adapter changed adapter_test.go and coverage.go, so 10 fixup marks were ambiguous, and a fold into an earlier task conflicted with the later changes of the same lines. Fold such a fix into the newest commit that touches the file, and say in that commit message what it fixes.
- Apply when: When an audit fix touches a test file or a source file that several tasks of the branch changed.
