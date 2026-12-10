package typescript

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hpcsc/mutants/internal/language"
	"github.com/hpcsc/mutants/internal/mutant"
	"golang.org/x/sync/errgroup"
)

var globCharacter = regexp.MustCompile(`[\[\]{}()*?!+@]`)

type coverage struct {
	settings Settings
	projects *projects
	mutex    sync.Mutex
	runs     map[string]*coverageRun
}

type coverageRun struct {
	once     sync.Once
	project  project
	changed  []string
	noTests  bool
	covered  map[string]coveredFile
	duration time.Duration
	err      error
}

func newCoverage(settings Settings, projects *projects) *coverage {
	return &coverage{settings: settings, projects: projects, runs: map[string]*coverageRun{}}
}

func (c *coverage) uncovered(ctx context.Context, mutants []mutant.Mutant) (map[mutant.ID]string, error) {
	group, groupContext := errgroup.WithContext(ctx)
	group.SetLimit(max(1, c.settings.Workers))
	files := map[string][]string{}
	var measured []project
	for _, m := range mutants {
		project, _ := c.projects.of(m.File)
		if project.conflict != nil {
			return nil, project.conflict
		}
		if project.framework == nil {
			continue
		}
		if _, seen := files[project.folder]; !seen {
			measured = append(measured, project)
		}
		if !slices.Contains(files[project.folder], m.File) {
			files[project.folder] = append(files[project.folder], m.File)
		}
	}
	for _, project := range measured {
		run := c.runOf(project, files[project.folder])
		group.Go(func() error {
			return run.measureOnce(groupContext)
		})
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
			uncovered[m.ID] = fmt.Sprintf("the project in %s uses no test framework that mutants runs: %s", project.path, strings.Join(Frameworks(), " or "))
			continue
		}
		run := c.runOf(project, files[project.folder])
		if err := run.measureOnce(ctx); err != nil {
			return nil, err
		}
		file := run.covered[m.File]
		switch {
		case run.noTests:
			uncovered[m.ID] = fmt.Sprintf("the %s project in %s has no tests", project.framework.name(), project.path)
		case !file.ran():
			uncovered[m.ID] = fmt.Sprintf("no test runs the code of %s", m.File)
		case !file.covers(m.Line, m.Column):
			uncovered[m.ID] = ""
		}
	}
	return uncovered, nil
}

// runOf gives the run of the project, and makes one that measures the changed files when the project has none.
func (c *coverage) runOf(project project, changed []string) *coverageRun {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	run, found := c.runs[project.folder]
	if !found {
		run = &coverageRun{project: project, changed: changed}
		c.runs[project.folder] = run
	}
	return run
}

// measured gives the run of the project that uncovered made, and false when it made none.
func (c *coverage) measured(project project) (*coverageRun, bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	run, found := c.runs[project.folder]
	return run, found
}

func (r *coverageRun) measureOnce(ctx context.Context) error {
	r.once.Do(func() { r.err = r.measure(ctx) })
	return r.err
}

func (r *coverageRun) measure(ctx context.Context) error {
	name, projectPath := r.project.framework.name(), r.project.path
	if r.project.binary == "" {
		return fmt.Errorf("the %s project in %s has no %s in node_modules/.bin: install its dependencies, for example with npm install", name, projectPath, name)
	}
	temp, err := newTempFolder("mutants-coverage-")
	if err != nil {
		return err
	}
	defer temp.remove()
	var include []string
	for _, file := range r.changed {
		include = append(include, globCharacter.ReplaceAllString(r.project.fromFolder(file), `\$0`))
	}
	test, err := r.project.framework.coverageCommand(r.project, temp, include)
	if err != nil {
		return err
	}
	started := time.Now()
	tested, err := test.Run(ctx)
	r.duration = time.Since(started)
	if err != nil {
		return fmt.Errorf("start the tests of the %s project in %s: %w", name, projectPath, err)
	}
	tail := withoutColor(tested.Tail)
	if strings.Contains(tail, workspaceMarker) {
		return fmt.Errorf("the %s config of the project in %s has more than one project, and mutants does not run it", name, projectPath)
	}
	results, err := readTestResults(temp.testResultsFile())
	switch {
	case err != nil:
		return fmt.Errorf("%s exited with code %d in the project in %s and wrote no test results:\n%s", name, tested.Code, projectPath, strings.TrimSpace(tail))
	case len(results.TestResults) == 0:
		r.noTests = true
		return nil
	case tested.Code != 0:
		return &language.TestsFailWithRealCode{Tests: fmt.Sprintf("the %s project in %s", name, projectPath), Output: strings.TrimSpace(tail)}
	}
	covered, err := readCoverage(filepath.Join(temp.coverageFolder(), "coverage-final.json"))
	if err != nil {
		return fmt.Errorf("read the coverage of the %s project in %s: %w", name, projectPath, err)
	}
	r.covered = map[string]coveredFile{}
	for file, measured := range covered {
		r.covered[r.project.pathOf(file)] = measured
	}
	return nil
}
