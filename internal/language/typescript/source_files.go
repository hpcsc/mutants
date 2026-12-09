package typescript

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/hpcsc/mutants/internal/operator"
)

//go:embed declarations.yml
var declarationRules string

type declaration struct {
	name       string
	start, end int
}

func (d declaration) holds(offset int) bool {
	return d.start <= offset && offset < d.end
}

type parsedFile struct {
	declarations []declaration
}

func newParsedFile(declarations []declaration) parsedFile {
	slices.SortFunc(declarations, func(a, b declaration) int { return a.start - b.start })
	return parsedFile{declarations: declarations}
}

func (p parsedFile) namesAt(offset int) []string {
	var names []string
	for _, d := range p.declarations {
		if d.holds(offset) {
			names = append(names, d.name)
		}
	}
	return names
}

type sourceFiles struct {
	root    string
	matcher operator.Matcher
	mutex   sync.Mutex
	files   map[string]parsedFile
}

func newSourceFiles(root string, matcher operator.Matcher) *sourceFiles {
	return &sourceFiles{root: root, matcher: matcher, files: map[string]parsedFile{}}
}

func (s *sourceFiles) function(file string, offset int) string {
	return strings.Join(s.parse(file).namesAt(offset), ".")
}

func (s *sourceFiles) parse(file string) parsedFile {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if found, read := s.files[file]; read {
		return found
	}
	var rules []operator.Rule
	for _, text := range strings.Split(declarationRules, "\n---\n") {
		rules = append(rules, operator.Rule{Text: text})
	}
	matches, err := s.matcher.Match(context.Background(), rules, []string{file})
	source, readErr := os.ReadFile(filepath.Join(s.root, file))
	if err != nil || readErr != nil {
		s.files[file] = parsedFile{}
		return parsedFile{}
	}
	var declarations []declaration
	for _, match := range matches {
		name := match.Variables["NAME"]
		declarations = append(declarations, declaration{name: s.nameOf(string(source[name.Start:name.End])), start: match.Start, end: match.End})
	}
	parsed := newParsedFile(declarations)
	s.files[file] = parsed
	return parsed
}

// nameOf must give no colon, because a mutant id ends with :<operator>#<number>.
func (s *sourceFiles) nameOf(text string) string {
	text = strings.Join(strings.Fields(strings.Trim(text, "\"'`")), " ")
	return strings.ReplaceAll(text, ":", "_")
}
