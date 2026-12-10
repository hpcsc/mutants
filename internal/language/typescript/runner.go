package typescript

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/hpcsc/mutants/internal/mutant"
	"github.com/hpcsc/mutants/internal/process"
)

var errorLine = regexp.MustCompile(`(?m)^\w*Error: .+$`)

type runner struct {
	root     string
	projects *projects
	coverage *coverage
}

func (r *runner) Run(ctx context.Context, m mutant.Mutant) (mutant.Verdict, error) {
	project, _ := r.projects.of(m.File)
	if project.framework == nil {
		return mutant.Verdict{Status: mutant.InfraError, Detail: fmt.Sprintf("%s is in no project with a test framework that mutants runs", m.File)}, nil
	}
	run, found := r.coverage.measured(project)
	if !found {
		return mutant.Verdict{}, fmt.Errorf("Uncovered did not see the mutants of %s before Run", m.File)
	}
	original := filepath.Join(r.root, m.File)
	source, err := os.ReadFile(original)
	if err != nil {
		return mutant.Verdict{Status: mutant.InfraError, Detail: err.Error()}, nil
	}
	content, err := m.Apply(source)
	if err != nil {
		return mutant.Verdict{Status: mutant.InfraError, Detail: err.Error()}, nil
	}

	temp, err := newTempFolder("mutants-mutant-")
	if err != nil {
		return mutant.Verdict{}, err
	}
	defer temp.remove()
	mutated := temp.mutated(original)
	if err := os.MkdirAll(filepath.Dir(mutated), 0o700); err != nil {
		return mutant.Verdict{}, err
	}
	if err := os.WriteFile(mutated, []byte(content), 0o600); err != nil {
		return mutant.Verdict{}, err
	}

	test, err := project.framework.mutantCommand(project, temp, overlay{OriginalPath: original, MutatedPath: mutated})
	if err != nil {
		return mutant.Verdict{}, err
	}
	test.Limit = process.TestLimit(run.duration)
	tested, limit, err := test.RunAgainAfterTimeout(ctx)
	if err != nil {
		return mutant.Verdict{}, err
	}
	return mutant.ConfirmKill(ctx, r.verdict(project, tested, limit, temp), func(ctx context.Context) (mutant.Verdict, error) {
		if err := os.Remove(temp.testResultsFile()); err != nil {
			return mutant.Verdict{}, err
		}
		test.Limit = limit
		again, err := test.Run(ctx)
		return r.verdict(project, again, limit, temp), err
	})
}

func (r *runner) verdict(p project, tested process.Exit, limit time.Duration, temp tempFolder) mutant.Verdict {
	tail := withoutColor(tested.Tail)
	switch {
	case tested.TimedOut:
		return mutant.Verdict{Status: mutant.TimedOut, Detail: fmt.Sprintf("the tests ran past %s", limit)}
	case tested.Signaled:
		return mutant.Verdict{Status: mutant.InfraError, Detail: "a signal stopped the tests:\n" + strings.TrimSpace(tail)}
	}
	results, err := readTestResults(temp.testResultsFile())
	switch {
	case err != nil:
		return mutant.Verdict{Status: mutant.InfraError, Detail: fmt.Sprintf("%s exited with code %d and wrote no test results:\n%s", p.framework.name(), tested.Code, strings.TrimSpace(tail))}
	// vitest exits with code 1 and still writes success when an error happens outside of each test
	case tested.Code == 0:
		return mutant.Verdict{Status: mutant.Lived}
	}
	if message, found := p.framework.notViable(results); found {
		return mutant.Verdict{Status: mutant.NotViable, Detail: message}
	}
	file, test := results.failure()
	if file == "" {
		return mutant.Verdict{Status: mutant.Killed, Detail: strings.TrimSpace(fmt.Sprintf("%s exited with code %d: %s", p.framework.name(), tested.Code, errorLine.FindString(tail)))}
	}
	testFile := p.pathOf(file)
	return mutant.Verdict{Status: mutant.Killed, Detail: testFile + " > " + test, TestFile: testFile}
}

var _ mutant.Runner = (*runner)(nil)
