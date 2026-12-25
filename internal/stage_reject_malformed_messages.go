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

	// Cases: a server that crashes on a line it can't parse, or that only sees invalid JSON in a line that starts like
	// an object.
	for _, line := range []string{randomInvalidJSON(session.newID()), randomInvalidJSONThatIsNotAnObject(session.newID())} {
		if err := session.sendLine(line); err != nil {
			return err
		}

		if err := expectUnidentifiedError(session, -32700, "a line that isn't valid JSON", nil); err != nil {
			return withNoResponseHint(err, "even a line that isn't valid JSON gets a response: an error with code -32700 (Parse error) and no \"id\"")
		}

		logger.Successf("Invalid JSON got error -32700")
	}

	// Cases: JSON that parses, but isn't a valid request.
	for _, invalidRequest := range randomInvalidRequests(session.newID) {
		if err := session.sendLine(invalidRequest.line); err != nil {
			return err
		}

		if err := expectUnidentifiedError(session, -32600, "a request "+invalidRequest.description, invalidRequest.id); err != nil {
			return withNoResponseHint(err, "JSON that isn't a valid request still gets a response: an error with code -32600 (Invalid Request)")
		}

		logger.Successf("A request %s got error -32600", invalidRequest.description)
	}

	// Cases: a server that answers a notification, or knows one by its name or its slash instead of by its missing id.
	notifications := []struct {
		method string
		params any
	}{
		// With params, it catches a server that takes anything with params for a request.
		{"notifications/" + random.RandomElementFromArray(contentWords), object("text", random.RandomElementFromArray(contentWords))},
		{random.RandomElementFromArray(contentWords), nil},
		{"ping", nil},
	}
	for _, message := range notifications {
		notification := message.method
		if err := session.sendNotification(notification, message.params); err != nil {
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

func randomInvalidJSON(id int) string {
	return random.RandomElementFromArray([]string{
		fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "method": "ping"`, id),
		fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, method: "ping"}`, id),
		fmt.Sprintf(`{"jsonrpc": "2.0", "id": %d, "method": "ping",}`, id),
		fmt.Sprintf(`{'jsonrpc': '2.0', 'id': %d, 'method': 'ping'}`, id),
	})
}

func randomInvalidJSONThatIsNotAnObject(id int) string {
	return random.RandomElementFromArray([]string{
		"ping",
		`"ping`,
		fmt.Sprintf(`[{"jsonrpc": "2.0", "id": %d, "method": "ping"}`, id),
	})
}

type invalidRequest struct {
	description string
	line        string
	id          any // The request's id, when a server can read it.
}

func randomInvalidRequests(newID func() int) []invalidRequest {
	withID := func(description string, format string, args ...any) invalidRequest {
		id := newID()
		return invalidRequest{description, fmt.Sprintf(format, append([]any{id}, args...)...), id}
	}

	requests := []invalidRequest{
		withID("with no \"method\"", `{"jsonrpc": "2.0", "id": %d, "params": {}}`),
		withID("with a number as \"method\"", `{"jsonrpc": "2.0", "id": %d, "method": %d}`, random.RandomInt(1, 100)),
		random.RandomElementFromArray([]invalidRequest{
			withID("with an array as \"method\"", `{"jsonrpc": "2.0", "id": %d, "method": ["ping"]}`),
			withID("with an object as \"method\"", `{"jsonrpc": "2.0", "id": %d, "method": {"name": "ping"}}`),
		}),
		withID("with no \"jsonrpc\"", `{"id": %d, "method": "ping"}`),
		withID("with \"jsonrpc\": \"1.0\"", `{"jsonrpc": "1.0", "id": %d, "method": "ping"}`),
		withID("with the number 2.0 as \"jsonrpc\"", `{"jsonrpc": 2.0, "id": %d, "method": "ping"}`),

		// With no id these look like notifications, but they aren't valid messages, so they still get an error.
		{description: "with \"jsonrpc\": \"2.1\" and no \"id\"", line: `{"jsonrpc": "2.1", "method": "ping"}`},
		{description: "with a number as \"method\" and no \"id\"", line: fmt.Sprintf(`{"jsonrpc": "2.0", "method": %d}`, random.RandomInt(1, 100))},

		// An id that's there but has the wrong type doesn't make a request, or a notification.
		{description: "with null as \"id\"", line: `{"jsonrpc": "2.0", "id": null, "method": "ping"}`},
		{description: "with 0.1 as \"id\"", line: `{"jsonrpc": "2.0", "id": 0.1, "method": "ping"}`},
		random.RandomElementFromArray([]invalidRequest{
			{description: "with true as \"id\"", line: `{"jsonrpc": "2.0", "id": true, "method": "ping"}`},
			{description: "with an array as \"id\"", line: `{"jsonrpc": "2.0", "id": [7], "method": "ping"}`},
			{description: "with an object as \"id\"", line: `{"jsonrpc": "2.0", "id": {"value": 7}, "method": "ping"}`},
		}),
	}

	requests = random.ShuffleArray(requests)

	// A message that isn't an object has no id to read. These go last, as a server that reads fields from one
	// is likely to crash. An array and null often get past a check that turns away the simpler values.
	notObjects := []string{
		random.RandomElementFromArray([]string{`"ping"`, fmt.Sprintf("%d", random.RandomInt(1, 1000)), "true"}),
		fmt.Sprintf(`[{"jsonrpc": "2.0", "id": %d, "method": "ping"}]`, newID()),
		"null",
	}
	for _, line := range notObjects {
		requests = append(requests, invalidRequest{description: fmt.Sprintf("that isn't a JSON object (%s)", line), line: line})
	}

	return requests
}
