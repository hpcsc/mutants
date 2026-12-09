package typescript

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

type project struct {
	folder    string
	path      string
	framework framework
	binary    string
}

// fromFolder takes a file of the project as a path from the root of the repository, and gives its path from the
// folder of the project.
func (p project) fromFolder(file string) string {
	return strings.TrimPrefix(file, p.path+"/")
}

// pathOf takes the real absolute path of a file of the project, as the frameworks give it, and gives its path from the
// root of the repository, also when a symbolic link opens the repository.
func (p project) pathOf(real string) string {
	folder, err := filepath.EvalSymlinks(p.folder)
	if err != nil {
		folder = p.folder
	}
	relative, err := filepath.Rel(folder, real)
	if err != nil {
		return filepath.ToSlash(real)
	}
	return path.Join(p.path, filepath.ToSlash(relative))
}

type projects struct {
	root      string
	framework string
	mutex     sync.Mutex
	found     map[string]project
}

func newProjects(root, framework string) *projects {
	return &projects{root: root, framework: framework, found: map[string]project{}}
}

// of gives the nearest folder above the file with a package.json, and false when no folder in the repository has one.
func (p *projects) of(file string) (project, bool) {
	start := filepath.Dir(filepath.Join(p.root, file))
	p.mutex.Lock()
	defer p.mutex.Unlock()
	found, seen := p.found[start]
	if !seen {
		found = p.find(start)
		p.found[start] = found
	}
	return found, found.folder != ""
}

func (p *projects) find(start string) project {
	folder := p.nearest(start, "package.json")
	if folder == "" {
		return project{}
	}
	path, err := filepath.Rel(p.root, folder)
	if err != nil {
		return project{}
	}
	found := project{folder: folder, path: filepath.ToSlash(path), framework: p.frameworkOf(folder)}
	if found.framework != nil {
		if bin := p.nearest(folder, filepath.Join("node_modules", ".bin", found.framework.name())); bin != "" {
			found.binary = filepath.Join(bin, "node_modules", ".bin", found.framework.name())
		}
	}
	return found
}

// nearest gives the nearest folder from start up to the root that holds the path, and "" when no folder holds it.
func (p *projects) nearest(start, path string) string {
	for folder := start; strings.HasPrefix(folder, p.root); folder = filepath.Dir(folder) {
		if _, err := os.Stat(filepath.Join(folder, path)); err == nil {
			return folder
		}
		if folder == p.root {
			break
		}
	}
	return ""
}

func (p *projects) frameworkOf(folder string) framework {
	if p.framework != "" {
		return frameworks[p.framework]
	}
	var manifest struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if content, err := os.ReadFile(filepath.Join(folder, "package.json")); err == nil {
		_ = json.Unmarshal(content, &manifest)
	}
	for _, f := range frameworks {
		_, dependency := manifest.Dependencies[f.name()]
		_, devDependency := manifest.DevDependencies[f.name()]
		if dependency || devDependency || f.configured(folder) {
			return f
		}
	}
	return nil
}
