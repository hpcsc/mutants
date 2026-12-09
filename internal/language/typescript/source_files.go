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

var declarationKinds = []string{"named-function", "class", "variable", "property", "field"}

type declaration struct {
	name       string
	start, end int
}

func (d declaration) holds(offset int) bool {
	return d.start <= offset && offset < d.end
}

type function struct {
	start, end int
	returns    string
	async      bool
}

func (f function) holds(offset int) bool {
	return f.start <= offset && offset < f.end
}

// returnType gives the type that a return statement of the function gives: the T of Promise<T> when it is async.
func (f function) returnType() string {
	if !f.async {
		return f.returns
	}
	promised, _ := strings.CutPrefix(f.returns, "Promise<")
	return strings.TrimSpace(strings.TrimSuffix(promised, ">"))
}

type literal struct {
	kind       string
	start, end int
}

type parsedFile struct {
	declarations    []declaration
	functions       []function
	literals        []literal
	booleanLogicals []operator.Span
	exits           []operator.Span
}

func newParsedFile(declarations []declaration, functions []function, literals []literal, booleanLogicals, exits []operator.Span) parsedFile {
	slices.SortFunc(declarations, func(a, b declaration) int { return a.start - b.start })
	return parsedFile{declarations: declarations, functions: functions, literals: literals, booleanLogicals: booleanLogicals, exits: exits}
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

// functionAt gives the zero function when no function holds the offset.
func (p parsedFile) functionAt(offset int) function {
	var inner function
	for _, f := range p.functions {
		if f.holds(offset) && f.start >= inner.start {
			inner = f
		}
	}
	return inner
}

// canSwap takes the span of a swap: from the start of its first value to the end of its second value.
func (p parsedFile) canSwap(start, end int) bool {
	var first, second string
	for _, l := range p.literals {
		if l.start == start {
			first = l.kind
		}
		if l.end == end {
			second = l.kind
		}
	}
	return first != "" && first == second
}

// leavesFunction tells whether the code from start to end is a branch that ends the function with a return or a throw,
// so that the function has no return at its end without the branch.
func (p parsedFile) leavesFunction(start, end int) bool {
	return slices.ContainsFunc(p.exits, func(exit operator.Span) bool { return exit.Start <= start && end <= exit.End })
}

func (p parsedFile) isBooleanLogical(start, end int) bool {
	return slices.Contains(p.booleanLogicals, operator.Span{Start: start, End: end})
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

func (s *sourceFiles) returnType(file string, offset int) string {
	return s.parse(file).functionAt(offset).returnType()
}

func (s *sourceFiles) canSwap(file string, start, end int) bool {
	return s.parse(file).canSwap(start, end)
}

func (s *sourceFiles) leavesFunction(file string, start, end int) bool {
	return s.parse(file).leavesFunction(start, end)
}

func (s *sourceFiles) isBooleanLogical(file string, start, end int) bool {
	return s.parse(file).isBooleanLogical(start, end)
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
	text := func(span operator.Span) string { return string(source[span.Start:span.End]) }
	var declarations []declaration
	var literals []literal
	var booleanLogicals, exits []operator.Span
	var functions []function
	functionIndex := map[[2]int]int{}
	for _, match := range matches {
		switch kind, isLiteral := strings.CutPrefix(match.Rule, "literal-"); {
		case isLiteral:
			literals = append(literals, literal{kind: kind, start: match.Start, end: match.End})
		case match.Rule == "boolean-logical":
			booleanLogicals = append(booleanLogicals, operator.Span{Start: match.Start, End: match.End})
		case match.Rule == "function-exit":
			exits = append(exits, operator.Span{Start: match.Start, End: match.End})
		case match.Rule == "function", match.Rule == "returns", match.Rule == "async":
			key := [2]int{match.Start, match.End}
			if _, seen := functionIndex[key]; !seen {
				functionIndex[key] = len(functions)
				functions = append(functions, function{start: match.Start, end: match.End})
			}
			f := &functions[functionIndex[key]]
			if match.Rule == "returns" {
				f.returns = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text(match.Variables["RETURNS"])), ":"))
			}
			f.async = f.async || match.Rule == "async"
		case slices.Contains(declarationKinds, match.Rule):
			declarations = append(declarations, declaration{name: s.nameOf(text(match.Variables["NAME"])), start: match.Start, end: match.End})
		}
	}
	parsed := newParsedFile(declarations, functions, literals, booleanLogicals, exits)
	s.files[file] = parsed
	return parsed
}

// nameOf must give no colon, because a mutant id ends with :<operator>#<number>.
func (s *sourceFiles) nameOf(text string) string {
	text = strings.Join(strings.Fields(strings.Trim(text, "\"'`")), " ")
	return strings.ReplaceAll(text, ":", "_")
}
