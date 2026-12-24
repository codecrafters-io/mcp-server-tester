package internal

import (
	"fmt"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Reject malformed messages
func testRejectMalformedMessages(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	folder, err := newEmptySharedFolder(harness)
	if err != nil {
		return err
	}

	session, err := startSession(harness, folder)
	if err != nil {
		return err
	}

	// Case: a server that crashes on a line it can't parse.
	if err := session.sendLine(randomInvalidJSON()); err != nil {
		return err
	}

	if err := expectUnidentifiedError(session, -32700, "a line that isn't valid JSON", nil); err != nil {
		return withNoResponseHint(err, "even a line that isn't valid JSON gets a response: an error with code -32700 (Parse error) and no \"id\"")
	}

	logger.Successf("Invalid JSON got error -32700")

	// Cases: JSON that parses, but isn't a valid request.
	for _, invalidRequest := range randomInvalidRequests() {
		if err := session.sendLine(invalidRequest.line); err != nil {
			return err
		}

		if err := expectUnidentifiedError(session, -32600, "a request "+invalidRequest.description, invalidRequest.id); err != nil {
			return withNoResponseHint(err, "JSON that isn't a valid request still gets a response: an error with code -32600 (Invalid Request)")
		}

		logger.Successf("A request %s got error -32600", invalidRequest.description)
	}

	// Cases: a server that answers a notification, or knows one by its name instead of by its missing id.
	for _, notification := range []string{"notifications/" + random.RandomElementFromArray(contentWords), randomUnknownMethod(), "ping"} {
		if err := session.sendNotification(notification, nil); err != nil {
			return err
		}

		if err := session.expectPing(); err != nil {
			return withHintAfterNotification(err, notification)
		}

		logger.Successf("The notification %s got no response", notification)
	}

	return session.finish(true)
}

// expectUnidentifiedError reads an error for a message whose id the server may not be able to read. JSON-RPC
// says its id is null, but MCP doesn't allow that, so it's left out. If the request had a readable id, that's
// allowed too.
func expectUnidentifiedError(session *mcpSession, code int64, what string, requestID any) error {
	response, err := session.readResponse(fmt.Sprintf("an error response to %s", what))
	if err != nil {
		return err
	}

	if err := response.expectError(code, what); err != nil {
		return err
	}

	if !response.id.present {
		return nil
	}

	if response.id.value == nil {
		return fmt.Errorf("Expected the error for %s to have no \"id\", got \"id\": null\nHint: MCP doesn't allow a null id, so MCP clients can't read this error; leave \"id\" out", what)
	}

	if requestID != nil && response.expectID(requestID, what) == nil {
		return nil
	}

	return fmt.Errorf("Expected the error for %s to have no \"id\", got \"id\": %s", what, compactJSON(response.id.value))
}

func randomInvalidJSON() string {
	id := random.RandomInt(1, 1000)

	return random.RandomElementFromArray([]string{
		fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "method": "ping"`, id),
		fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, method: "ping"}`, id),
		fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "method": "ping",}`, id),
		fmt.Sprintf(`{'jsonrpc': '2.0', 'id': %d, 'method': 'ping'}`, id),
	})
}

type invalidRequest struct {
	description string
	line        string
	id          any // The request's id, when a server can read it.
}

func randomInvalidRequests() []invalidRequest {
	requests := []invalidRequest{}

	id := random.RandomInt(1, 1000)
	requests = append(requests, invalidRequest{
		description: "with no \"method\"",
		line:        fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "params": {}}`, id),
		id:          id,
	})

	id = random.RandomInt(1, 1000)
	requests = append(requests, invalidRequest{
		description: "with \"jsonrpc\": \"1.0\"",
		line:        fmt.Sprintf(`{"jsonrpc": "1.0", "id": %d, "method": "ping"}`, id),
		id:          id,
	})

	id = random.RandomInt(1, 1000)
	requests = append(requests, invalidRequest{
		description: "with the number 2.0 as \"jsonrpc\"",
		line:        fmt.Sprintf(`{"jsonrpc": 2.0, "id": %d, "method": "ping"}`, id),
		id:          id,
	})

	id = random.RandomInt(1, 1000)
	requests = append(requests, invalidRequest{
		description: "with no \"jsonrpc\"",
		line:        fmt.Sprintf(`{"id": %d, "method": "ping"}`, id),
		id:          id,
	})

	id = random.RandomInt(1, 1000)
	requests = append(requests, invalidRequest{
		description: "with a number as \"method\"",
		line:        fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "method": %d}`, id, random.RandomInt(1, 100)),
		id:          id,
	})

	id = random.RandomInt(1, 1000)
	requests = append(requests, random.RandomElementFromArray([]invalidRequest{
		{"with an array as \"method\"", fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "method": ["ping"]}`, id), id},
		{"with an object as \"method\"", fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "method": {"name": "ping"}}`, id), id},
	}))

	// With no id it looks like a notification, but it isn't a valid message, so it still gets an error.
	requests = append(requests, invalidRequest{
		description: "with \"jsonrpc\": \"1.0\" and no \"id\"",
		line:        `{"jsonrpc": "1.0", "method": "ping"}`,
	})

	requests = random.ShuffleArray(requests)

	// A message that isn't an object has no id to read. These go last, as a server that reads fields from one
	// is likely to crash. An array and null often get past a check that turns away the simpler values.
	notObjects := []string{
		random.RandomElementFromArray([]string{`"ping"`, fmt.Sprintf("%d", random.RandomInt(1, 1000)), "true"}),
		fmt.Sprintf(`[{"jsonrpc": "2.0", "id": %d, "method": "ping"}]`, random.RandomInt(1, 1000)),
		"null",
	}
	for _, line := range notObjects {
		requests = append(requests, invalidRequest{description: fmt.Sprintf("that isn't a JSON object (%s)", line), line: line})
	}

	return requests
}
