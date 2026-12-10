//go:build unit

package typescript_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const vitestVersion = "5.1.2"

const jestVersion = "30.5.2"

var vitestModules, vitestIstanbulModules, vitestOnlyModules, jestModules string

func TestMain(m *testing.M) {
	var err error
	vitestModules, err = nodeModules("vitest@"+vitestVersion, "@vitest/coverage-v8@"+vitestVersion)
	if err == nil {
		vitestIstanbulModules, err = nodeModules("vitest@"+vitestVersion, "@vitest/coverage-istanbul@"+vitestVersion)
	}
	if err == nil {
		vitestOnlyModules, err = nodeModules("vitest@" + vitestVersion)
	}
	if err == nil {
		jestModules, err = nodeModules("jest@"+jestVersion, "ts-jest@29.4.15", "typescript@5.9.3", "@types/jest@30.0.0", "@types/node@24.19.4")
	}
	var counters string
	if err == nil {
		counters, err = os.MkdirTemp("", "mutants-test-counter-")
	}
	// A mutant of the adapter can make a run write files at relative paths. Under mutants, the tests of a mutant run
	// in the folder of this package, so the tests work in a folder of their own, away from its source.
	if err == nil {
		err = os.Chdir(counters)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("MUTANTS_TEST_COUNTER", filepath.Join(counters, "runs"))
	code := m.Run()
	os.RemoveAll(counters)
	os.Exit(code)
}

// nodeModules installs the packages one time in the cache of the user, so that a later run of the tests needs no
// network.
func nodeModules(packages ...string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	name := "test-node-" + strings.NewReplacer("/", "_", "@", "").Replace(strings.Join(packages, "-"))
	folder := filepath.Join(cache, "mutants", name)
	modules := filepath.Join(folder, "node_modules")
	if _, err := os.Stat(modules); err == nil {
		return modules, nil
	}
	temporary := folder + fmt.Sprintf(".%d", os.Getpid())
	if err := os.MkdirAll(temporary, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(temporary, "package.json"), []byte("{\"private\": true}\n"), 0o644); err != nil {
		return "", err
	}
	install := exec.Command("npm", append([]string{"install", "--no-audit", "--no-fund", "--loglevel=error"}, packages...)...)
	install.Dir = temporary
	if output, err := install.CombinedOutput(); err != nil {
		os.RemoveAll(temporary)
		return "", fmt.Errorf("install %v with npm: %w\n%s", packages, err, output)
	}
	if err := os.Rename(temporary, folder); err != nil {
		os.RemoveAll(temporary)
		if _, statErr := os.Stat(modules); statErr != nil {
			return "", err
		}
	}
	return modules, nil
}
