package typescript

import (
	"encoding/json"
	"os"
	"strings"
)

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
	err = json.Unmarshal(content, &results)
	return results, err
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
			line, _, _ := strings.Cut(strings.TrimSpace(file.Message), "\n")
			return file.Name, line
		}
	}
	return "", ""
}
