package internal

import (
	"os"
	"regexp"
	"testing"

	tester_utils_testing "github.com/codecrafters-io/tester-utils/testing"
)

func TestStages(t *testing.T) {
	os.Setenv("CODECRAFTERS_RANDOM_SEED", "1234567890")

	testCases := map[string]tester_utils_testing.TesterOutputTestCase{
		"pass_all": {
			UntilStageSlug:      "wr1",
			CodePath:            "./test_helpers/pass_all",
			ExpectedExitCode:    0,
			StdoutFixturePath:   "./test_helpers/fixtures/pass_all",
			NormalizeOutputFunc: normalizeTesterOutput,
		},
	}

	tester_utils_testing.TestTesterOutput(t, testerDefinition, testCases)
}

// The shared folder is a new temporary folder on each run.
var temporaryFolderPattern = regexp.MustCompile(`/[^\s"']*mcp-server-tester-[0-9]+`)

func normalizeTesterOutput(testerOutput []byte) []byte {
	return temporaryFolderPattern.ReplaceAll(testerOutput, []byte("<tmp>"))
}
