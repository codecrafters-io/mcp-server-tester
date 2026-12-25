package internal

import (
	"fmt"
	"slices"
	"strings"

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

	// Case: a server that hard-codes the id, or turns string ids into numbers. The requests go out together, and MCP
	// lets a server answer them in any order.
	ids := randomPingIDs()
	logger.Infof("Sending %d pings at once, with different ids", len(ids))
	for _, id := range ids {
		if err := session.sendMessage(requestMessage(id, "ping", nil)); err != nil {
			return err
		}
	}

	unanswered := slices.Clone(ids)
	for len(unanswered) > 0 {
		waitingFor := "a response to the ping with id " + describeIDs(unanswered)
		response, err := session.readResponse(waitingFor)
		if err != nil {
			return withNoResponseHint(err, batchedPingsHint(len(ids)))
		}

		index := slices.IndexFunc(unanswered, func(id any) bool { return response.expectID(id, "ping") == nil })
		if index == -1 {
			got := "one with no \"id\""
			if response.id.present {
				got = "one with \"id\": " + compactJSON(response.id.value)
			}

			if response.isError && (!response.id.present || response.id.value == nil) {
				return fmt.Errorf("Expected %s, got %s and an error with code %s\nHint: %s", waitingFor, got, describeErrorCode(response.errorCode), batchedPingsHint(len(ids)))
			}

			return fmt.Errorf("Expected %s, got %s\nHint: answer each request once, with the id it carried. A string id stays a string, so 7 and \"7\" are different ids", waitingFor, got)
		}

		if err := expectPingResult(response); err != nil {
			return err
		}

		unanswered = slices.Delete(unanswered, index, index+1)
	}

	logger.Successf("Each ping got a response with its own id")

	if err := session.finish(true); err != nil {
		return err
	}

	// MCP doesn't allow an id to be used twice in a session, so the second request with id 0 needs a new one.
	logger.Infof("Starting a new session")
	session, err = startSession(harness, folder)
	if err != nil {
		return err
	}

	// Cases: a server that answers every request with a result, turns every id into a string or a number in its
	// errors, or leaves out an id of 0 there. One method has no slash, which catches a server that tells requests from
	// notifications by the shape of the name.
	methods := random.ShuffleArray([]string{randomUnknownMethod(), randomUnknownMethod(), random.RandomElementFromArray(contentWords)})
	for index, id := range random.ShuffleArray([]any{0, random.RandomInt(100, 1000), randomNumericStringID()}) {
		method := methods[index]
		response, err := session.requestWithID(id, method, nil)
		if err != nil {
			return withNoResponseHint(err, "a request for a method your server doesn't know still gets a response: an error with code -32601 (Method not found)")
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

// describeIDs lists ids as JSON, such as 7, "cloud-20" or 0.
func describeIDs(ids []any) string {
	texts := []string{}
	for _, id := range ids {
		texts = append(texts, compactJSON(id))
	}

	if len(texts) == 1 {
		return texts[0]
	}

	return strings.Join(texts[:len(texts)-1], ", ") + " or " + texts[len(texts)-1]
}

func batchedPingsHint(count int) string {
	return fmt.Sprintf("the %d pings were sent together, so they can arrive in a single read. Split what you read on \"\\n\" and handle each line as its own message", count)
}

func randomUnknownMethod() string {
	return fmt.Sprintf("%s/%s", random.RandomElementFromArray(contentWords), random.RandomElementFromArray(contentWords))
}
