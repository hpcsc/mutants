package typescript

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/hpcsc/mutants/internal/language"
	"github.com/hpcsc/mutants/internal/mutant"
	"golang.org/x/sync/errgroup"
)

type coverage struct {
	settings Settings
	projects *projects
	mutex    sync.Mutex
	runs     map[string]*coverageRun
}

type coverageRun struct {
	once    sync.Once
	project project
	noTests bool
	err     error
}

func newCoverage(settings Settings, projects *projects) *coverage {
	return &coverage{settings: settings, projects: projects, runs: map[string]*coverageRun{}}
}

func (c *coverage) uncovered(ctx context.Context, mutants []mutant.Mutant) (map[mutant.ID]string, error) {
	group, groupContext := errgroup.WithContext(ctx)
	group.SetLimit(max(1, c.settings.Workers))
	measured := map[string]bool{}
	for _, m := range mutants {
		project, found := c.projects.of(m.File)
		if found && project.framework != nil && !measured[project.folder] {
			measured[project.folder] = true
			group.Go(func() error {
				_, err := c.run(groupContext, project)
				return err
			})
		}
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	uncovered := map[mutant.ID]string{}
	for _, m := range mutants {
		project, found := c.projects.of(m.File)
		switch {
		case !found:
			uncovered[m.ID] = fmt.Sprintf("no folder above %s has a package.json", m.File)
			continue
		case project.framework == nil:
			uncovered[m.ID] = fmt.Sprintf("the project in %s uses no test framework that mutants runs: vitest", project.path)
			continue
		}
		run, err := c.run(ctx, project)
		if err != nil {
			return nil, err
		}
		if run.noTests {
			uncovered[m.ID] = fmt.Sprintf("the %s project in %s has no tests", project.framework.name(), project.path)
		}
	}
	return uncovered, nil
}

func (c *coverage) run(ctx context.Context, project project) (*coverageRun, error) {
	c.mutex.Lock()
	run, found := c.runs[project.folder]
	if !found {
		run = &coverageRun{project: project}
		c.runs[project.folder] = run
	}
	c.mutex.Unlock()
	return run, run.measureOnce(ctx)
}

func (r *coverageRun) measureOnce(ctx context.Context) error {
	r.once.Do(func() { r.err = r.measure(ctx) })
	return r.err
}

func (r *coverageRun) measure(ctx context.Context) error {
	name, path := r.project.framework.name(), r.project.path
	if r.project.binary == "" {
		return fmt.Errorf("the %s project in %s has no %s in node_modules/.bin: install its dependencies, for example with npm install", name, path, name)
	}
	folder, err := os.MkdirTemp("", "mutants-coverage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	temp := tempFolder(folder)
	test, err := r.project.framework.coverageCommand(r.project, temp)
	if err != nil {
		return err
	}
	tested, err := test.Run(ctx)
	if err != nil {
		return fmt.Errorf("start the tests of the %s project in %s: %w", name, path, err)
	}
	if strings.Contains(tested.Tail, workspaceMarker) {
		return fmt.Errorf("the %s config of the project in %s has more than one project, and mutants does not run it", name, path)
	}
	results, err := readTestResults(temp.testResults())
	switch {
	case err != nil:
		return fmt.Errorf("%s exited with code %d in the project in %s and wrote no test results:\n%s", name, tested.Code, path, strings.TrimSpace(tested.Tail))
	case len(results.TestResults) == 0:
		r.noTests = true
	case !results.Success:
		return &language.TestsFailWithRealCode{Tests: fmt.Sprintf("the %s project in %s", name, path), Output: strings.TrimSpace(tested.Tail)}
	}
	return nil
}
