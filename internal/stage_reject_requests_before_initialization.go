package internal

import (
	"fmt"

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

	// Case: a server that any notification initializes.
	if err := session.sendNotification("notifications/"+random.RandomElementFromArray(contentWords), nil); err != nil {
		return err
	}

	// Cases: a server that guards tools/list but not tools/call, or that a ping initializes.
	file := folder.randomFile()
	response, err = session.callTool("read_text_file", object("path", file.Name))
	if err != nil {
		return withNoResponseHint(err, beforeInitializeNoResponseHint)
	}

	if err := expectRejectedBeforeInitialization(response, "tools/call"); err != nil {
		return err
	}

	if err := expectNoFileText(response, file, "tools/call before initialize"); err != nil {
		return err
	}

	logger.Successf("tools/call before initialize got an error")

	// Case: a server that never lets the session start.
	if _, err := session.handshake(); err != nil {
		return err
	}

	if err := expectToolList(session); err != nil {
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
