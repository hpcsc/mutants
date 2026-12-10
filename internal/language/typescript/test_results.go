package typescript

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
)

// colorCode is an ANSI escape code. ts-jest writes the TypeScript errors in color also when NO_COLOR is set.
var colorCode = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// jestSuiteFailure is the first line of the message of a jest test file that did not load.
const jestSuiteFailure = "● Test suite failed to run"

// testResults reads the JSON that vitest and jest write, which has the same shape for both.
type testResults struct {
	TestResults []struct {
		Name             string `json:"name"`
		Status           string `json:"status"`
		Message          string `json:"message"`
		AssertionResults []struct {
			FullName string `json:"fullName"`
			Status   string `json:"status"`
		} `json:"assertionResults"`
	} `json:"testResults"`
}

func readTestResults(path string) (testResults, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return testResults{}, err
	}
	var results testResults
	if err := json.Unmarshal(content, &results); err != nil {
		return testResults{}, err
	}
	for i := range results.TestResults {
		results.TestResults[i].Message = withoutColor(results.TestResults[i].Message)
	}
	return results, nil
}

// failure gives the test file and the full name of the first failed test, or the first line of the error of the
// first test file that did not load, and nothing when no test file failed.
func (r testResults) failure() (string, string) {
	for _, file := range r.TestResults {
		for _, test := range file.AssertionResults {
			if test.Status == "failed" {
				return file.Name, test.FullName
			}
		}
	}
	for _, file := range r.TestResults {
		if file.Status == "failed" {
			message := strings.TrimPrefix(strings.TrimSpace(file.Message), jestSuiteFailure)
			line, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
			return file.Name, line
		}
	}
	return "", ""
}

func withoutColor(text string) string {
	return colorCode.ReplaceAllString(text, "")
}
