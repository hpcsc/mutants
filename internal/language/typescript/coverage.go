package typescript

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/hpcsc/mutants/internal/language"
	"github.com/hpcsc/mutants/internal/mutant"
	"github.com/hpcsc/mutants/internal/process"
	"golang.org/x/sync/errgroup"
)

type coverage struct {
	settings Settings
	projects *projects
	mutex    sync.Mutex
	runs     map[string]*coverageRun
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
	sources := map[string][]byte{}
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
		source, found := sources[m.File]
		if !found {
			read, err := os.ReadFile(filepath.Join(c.projects.root, m.File))
			if err != nil {
				return nil, err
			}
			source, sources[m.File] = read, read
		}
		// The runner gives INFRA ERROR to a mutant whose file changed after the scan.
		if m.End > len(source) || string(source[m.Start:m.End]) != m.Original {
			continue
		}
		if detail, notCovered := run.notCovered(m.File, m.Line, utf16Column(source, m.Start)); notCovered {
			uncovered[m.ID] = detail
		}
	}
	return uncovered, nil
}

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

func (c *coverage) measured(project project) (*coverageRun, bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	run, found := c.runs[project.folder]
	return run, found
}

type coverageRun struct {
	once       sync.Once
	project    project
	changed    []string
	noTests    bool
	covered    map[string]coveredFile
	unmeasured map[string]bool
	duration   time.Duration
	err        error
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
	var changed []string
	for _, file := range r.changed {
		changed = append(changed, r.project.realPathOf(file))
	}
	test, err := r.project.framework.coverageCommand(r.project, temp, changed)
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
	unmeasured, err := readUnmeasured(temp.unmeasuredFile())
	if err != nil {
		return fmt.Errorf("read the coverage of the %s project in %s: %w", name, projectPath, err)
	}
	r.unmeasured = map[string]bool{}
	for _, file := range unmeasured {
		r.unmeasured[r.project.pathOf(file)] = true
	}
	return nil
}

// notCovered gives the detail of NOT COVERED for a mutant at the line and the column of the file, and false when the
// coverage does not show that no test runs the mutant.
func (r *coverageRun) notCovered(file string, line, column int) (string, bool) {
	covered := r.covered[file]
	switch {
	case r.noTests:
		return fmt.Sprintf("the %s project in %s has no tests", r.project.framework.name(), r.project.path), true
	case r.unmeasured[file]:
		// jest measures no file outside its rootDir, so each mutant of such a file runs.
	case !covered.ran():
		return fmt.Sprintf("no test runs the code of %s", file), true
	case !covered.covers(line, column):
		return "", true
	}
	return "", false
}

func (r *coverageRun) testLimit() time.Duration {
	return process.TestLimit(r.duration)
}

// readUnmeasured reads the real paths of the changed files that the wrapper config names as outside the coverage. Only
// the wrapper config of jest writes the file, so no file names no file.
func readUnmeasured(path string) ([]string, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	if err := json.Unmarshal(content, &files); err != nil {
		return nil, err
	}
	return files, nil
}

// utf16Column gives the 1-based column of the byte offset in its line, in the UTF-16 code units that istanbul counts.
func utf16Column(source []byte, offset int) int {
	line := source[bytes.LastIndexByte(source[:offset], '\n')+1 : offset]
	return len(utf16.Encode([]rune(string(line)))) + 1
}
