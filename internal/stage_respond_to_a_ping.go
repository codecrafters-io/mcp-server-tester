package internal

import (
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Respond to a ping
func testRespondToAPing(harness *test_case_harness.TestCaseHarness) error {
	folder, err := newEmptySharedFolder(harness)
	if err != nil {
		return err
	}

	session, err := startSession(harness, folder)
	if err != nil {
		return err
	}

	// The design fixes this first request, so it's small enough to check by hand.
	if err := session.sendLine(`{"jsonrpc": "2.0", "id": 1, "method": "ping"}`); err != nil {
		return err
	}

	response, err := session.readResponse("a response to ping (id 1)")
	if err != nil {
		return err
	}

	if err := response.expectID(1, "ping"); err != nil {
		return err
	}

	result, err := response.expectResult("ping")
	if err != nil {
		return err
	}

	if err := result.equals(map[string]any{}); err != nil {
		return err
	}

	harness.Logger.Successf("Received the empty result for ping")

	if err := session.finish(false); err != nil {
		return err
	}

	harness.Logger.Successf("No other output on stdout")
	return nil
}
