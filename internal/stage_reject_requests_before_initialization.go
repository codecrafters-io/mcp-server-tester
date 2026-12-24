package internal

import (
	"fmt"
	"strings"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Reject requests before initialization
func testRejectRequestsBeforeInitialization(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	folder, err := newSharedFolder(harness, randomFiles(random.RandomInt(2, 4)))
	if err != nil {
		return err
	}

	session, err := startSession(harness, folder)
	if err != nil {
		return err
	}

	// Case: a server that serves tools before the handshake.
	response, err := session.request("tools/list", nil)
	if err != nil {
		return withNoResponseHint(err, beforeInitializeNoResponseHint)
	}

	if err := expectRejectedBeforeInitialization(response, "tools/list"); err != nil {
		return err
	}

	logger.Successf("tools/list before initialize got an error")

	// Case: a server that rejects ping too.
	if err := session.expectPing(); err != nil {
		return err
	}

	logger.Successf("ping still works before initialization")

	// Case: a server that checks the session before checking that the method exists.
	method := randomUnknownMethod()
	response, err = session.request(method, nil)
	if err != nil {
		return withNoResponseHint(err, beforeInitializeNoResponseHint)
	}

	if err := response.expectError(-32601, "the unknown method "+method+" before initialize"); err != nil {
		return fmt.Errorf("%v\nHint: check that the method exists before checking whether the session is initialized", err)
	}

	logger.Successf("The unknown method got error -32601 before initialize")

	// Cases: a server that any notification initializes, or that notifications/initialized does before initialize.
	for _, notification := range []string{"notifications/" + random.RandomElementFromArray(contentWords), "notifications/initialized"} {
		if err := session.sendNotification(notification, nil); err != nil {
			return err
		}
	}

	// Cases: a server that guards tools/list but not tools/call, guards only one of the tools, or that a ping
	// initializes.
	file := folder.randomFile()
	earlyCalls := []struct {
		tool      string
		arguments orderedObject
	}{
		{"read_text_file", object("path", file.Name)},
		{"find_in_files", object("query", strings.Fields(file.Contents)[0])},
	}
	for _, call := range earlyCalls {
		what := "tools/call for " + call.tool
		response, err = session.callTool(call.tool, call.arguments)
		if err != nil {
			return withNoResponseHint(err, beforeInitializeNoResponseHint)
		}

		if err := expectRejectedBeforeInitialization(response, what); err != nil {
			return fmt.Errorf("%v. A notifications/initialized that comes before initialize doesn't start the session", err)
		}

		if err := expectNoFileText(response, file, what+" before initialize"); err != nil {
			return err
		}

		logger.Successf("%s before initialize got an error", what)
	}

	// Case: a server that never lets the session start.
	if _, err := session.handshake(); err != nil {
		return err
	}

	if err := expectToolList(session, nil); err != nil {
		return err
	}

	if err := expectReadTextFile(session, file); err != nil {
		return err
	}

	return session.finish(true)
}

const beforeInitializeNoResponseHint = "a request sent before initialize still gets a response: an error"

func expectRejectedBeforeInitialization(response *rpcResponse, method string) error {
	if !response.isError {
		return fmt.Errorf("Expected an error for %s sent before initialize, got a result: %s\nHint: until the handshake is done, answer every request except initialize and ping with an error", method, shortJSON(response.result.value))
	}

	return nil
}
