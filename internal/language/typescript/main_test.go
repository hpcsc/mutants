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

var vitestModules, vitestIstanbulModules, vitestOnlyModules string

func TestMain(m *testing.M) {
	var err error
	vitestModules, err = nodeModules("vitest@"+vitestVersion, "@vitest/coverage-v8@"+vitestVersion)
	if err == nil {
		vitestIstanbulModules, err = nodeModules("vitest@"+vitestVersion, "@vitest/coverage-istanbul@"+vitestVersion)
	}
	if err == nil {
		vitestOnlyModules, err = nodeModules("vitest@" + vitestVersion)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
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
