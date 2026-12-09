package typescript

import (
	"encoding/json"
	"os"
)

// testResults reads the JSON that vitest and jest write, which has the same shape for both.
type testResults struct {
	Success     bool `json:"success"`
	TestResults []struct {
		Name string `json:"name"`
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
