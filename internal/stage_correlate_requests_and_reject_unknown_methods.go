package internal

import (
	"fmt"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Correlate requests and reject unknown methods
func testCorrelateRequestsAndRejectUnknownMethods(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	folder, err := newEmptySharedFolder(harness)
	if err != nil {
		return err
	}

	session, err := startSession(harness, folder)
	if err != nil {
		return err
	}

	// Case: a server that hard-codes the id, or turns string ids into numbers. The requests go out together, so
	// a server must also answer them in order.
	ids := randomPingIDs()
	logger.Infof("Sending %d pings at once, with different ids", len(ids))
	for _, id := range ids {
		if err := session.sendMessage(requestMessage(id, "ping", nil)); err != nil {
			return err
		}
	}

	for _, id := range ids {
		response, err := session.readResponse(fmt.Sprintf("a response to ping (id %s)", compactJSON(id)))
		if err != nil {
			return withNoResponseHint(err, batchedPingsHint(len(ids)))
		}

		if err := response.expectID(id, "ping"); err != nil {
			if response.isError && (!response.id.present || response.id.value == nil) {
				return fmt.Errorf("%v, and an error with code %s\nHint: %s", err, describeErrorCode(response.errorCode), batchedPingsHint(len(ids)))
			}

			return fmt.Errorf("%v\nHint: answer each request with the id it carried, in the order the requests came", err)
		}

		if err := expectPingResult(response); err != nil {
			return err
		}
	}

	logger.Successf("Each ping got a response with its own id")

	// Cases: a server that answers every request with a result, turns every id into a string or a number in its
	// errors, or leaves out an id of 0 there.
	for _, id := range random.ShuffleArray([]any{0, random.RandomInt(100, 1000), randomNumericStringID()}) {
		method := randomUnknownMethod()
		response, err := session.requestWithID(id, method, nil)
		if err != nil {
			return err
		}

		if err := response.expectError(-32601, "the unknown method "+method); err != nil {
			if response.isError {
				return fmt.Errorf("%v\nHint: an unknown method gets -32601 (Method not found). If your server rejects requests before initialize, check that the method exists before checking whether the session is initialized", err)
			}

			return err
		}

		logger.Successf("The unknown method %s got error -32601", method)
	}

	// Cases: a server that stops after an error, or handles ids differently after one.
	response, err := session.requestWithID(randomWordID(), "ping", nil)
	if err != nil {
		return err
	}

	if err := expectPingResult(response); err != nil {
		return err
	}

	logger.Successf("The server still answers after an error")

	// Case: a server that crashes or hangs when stdin closes.
	return session.finish(true)
}

// randomPingIDs mixes integer and string ids. One string looks like a number, so a server that parses strings gets
// caught, and one id is 0, which many languages treat as if there were none.
func randomPingIDs() []any {
	ids := []any{
		random.RandomInt(1000, 10000),
		randomWordID(),
		randomNumericStringID(),
		0,
	}

	return random.ShuffleArray(ids)
}

// randomWordID is a string id that can't be read as a number, such as "cloud-20".
func randomWordID() string {
	return fmt.Sprintf("%s-%d", random.RandomElementFromArray(contentWords), random.RandomInt(1, 100))
}

// randomNumericStringID is a string id that looks like a number, such as "512".
func randomNumericStringID() string {
	return fmt.Sprintf("%d", random.RandomInt(100, 1000))
}

func batchedPingsHint(count int) string {
	return fmt.Sprintf("the %d pings were sent together, so they can arrive in a single read. Split what you read on \"\\n\" and handle each line as its own message", count)
}

func randomUnknownMethod() string {
	return fmt.Sprintf("%s/%s", random.RandomElementFromArray(contentWords), random.RandomElementFromArray(contentWords))
}
