package typescript

import (
	"encoding/json"
	"math"
	"os"
	"slices"
	"strconv"
)

// block has a 1-based line and a 1-based column, as a mutant has, and ends before its end column.
type block struct {
	startLine, startColumn int
	endLine, endColumn     int
	count                  int
}

func (b block) holds(line, column int) bool {
	afterStart := line > b.startLine || line == b.startLine && column >= b.startColumn
	beforeEnd := line < b.endLine || line == b.endLine && column < b.endColumn
	return afterStart && beforeEnd
}

type coveredFile struct {
	statements []block
	functions  []block
}

func (f coveredFile) ran() bool {
	return slices.ContainsFunc(slices.Concat(f.statements, f.functions), func(b block) bool { return b.count > 0 })
}

// covers gives false only when the coverage shows that no test runs the place.
func (f coveredFile) covers(line, column int) bool {
	if statement, found := f.innermost(f.statements, line, column); found {
		return statement.count > 0
	}
	if function, found := f.innermost(f.functions, line, column); found {
		return function.count > 0
	}
	return true
}

// innermost takes the blocks in the order of istanbul, where a later block that holds a place is inside an earlier one
// or starts after it.
func (f coveredFile) innermost(blocks []block, line, column int) (block, bool) {
	for _, b := range slices.Backward(blocks) {
		if b.holds(line, column) {
			return b, true
		}
	}
	return block{}, false
}

// readCoverage reads the coverage-final.json of istanbul, which keys each file by its absolute path, numbers its blocks
// from 0 in the order of the code, counts columns from 0, and gives no end column at the end of a line. The block of a
// function starts at its name, so that it holds the parameters, which istanbul leaves out of the body.
func readCoverage(path string) (map[string]coveredFile, error) {
	type position struct {
		Line   int  `json:"line"`
		Column *int `json:"column"`
	}
	type location struct {
		Start position `json:"start"`
		End   position `json:"end"`
	}
	blockOf := func(l location, count int) block {
		result := block{startLine: l.Start.Line, startColumn: 1, endLine: l.End.Line, endColumn: math.MaxInt, count: count}
		if l.Start.Column != nil {
			result.startColumn = *l.Start.Column + 1
		}
		if l.End.Column != nil {
			result.endColumn = *l.End.Column + 1
		}
		return result
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var report map[string]struct {
		StatementMap map[string]location `json:"statementMap"`
		S            map[string]int      `json:"s"`
		FnMap        map[string]struct {
			Decl location `json:"decl"`
			Loc  location `json:"loc"`
		} `json:"fnMap"`
		F map[string]int `json:"f"`
	}
	if err := json.Unmarshal(content, &report); err != nil {
		return nil, err
	}
	files := map[string]coveredFile{}
	for file, measured := range report {
		var covered coveredFile
		for id := range len(measured.StatementMap) {
			key := strconv.Itoa(id)
			covered.statements = append(covered.statements, blockOf(measured.StatementMap[key], measured.S[key]))
		}
		for id := range len(measured.FnMap) {
			key := strconv.Itoa(id)
			function := measured.FnMap[key]
			covered.functions = append(covered.functions, blockOf(location{Start: function.Decl.Start, End: function.Loc.End}, measured.F[key]))
		}
		files[file] = covered
	}
	return files, nil
}
