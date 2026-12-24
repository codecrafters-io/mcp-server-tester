package internal

import (
	"fmt"

	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Complete the initialize handshake
func testCompleteTheInitializeHandshake(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	// Case: the handshake a client like Claude Desktop starts with.
	folder, err := newEmptySharedFolder(harness)
	if err != nil {
		return err
	}

	session, err := startSession(harness, folder)
	if err != nil {
		return err
	}

	if err := expectInitializeResult(session, protocolVersion); err != nil {
		return err
	}

	logger.Successf("initialize result is valid")

	// Case: a server that answers notifications/initialized.
	if err := session.sendNotification("notifications/initialized", nil); err != nil {
		return err
	}

	if err := session.expectPing(); err != nil {
		return withHintAfterNotification(err, "notifications/initialized")
	}

	logger.Successf("notifications/initialized got no response")

	if err := session.finish(true); err != nil {
		return err
	}

	// Cases: a server that echoes whatever version the client asks for, or any version that isn't too old. MCP never
	// had a revision with either date.
	for _, unsupportedVersion := range []string{"1900-01-01", "2025-12-31"} {
		logger.Infof("Starting a new session, asking for a protocol version the server doesn't support")
		session, err = startSession(harness, folder)
		if err != nil {
			return err
		}

		if err := expectInitializeResult(session, unsupportedVersion); err != nil {
			return err
		}

		logger.Successf("The server answered with the version it supports, %q", protocolVersion)

		if err := session.finish(true); err != nil {
			return err
		}
	}

	return nil
}

func expectInitializeResult(session *mcpSession, requestedVersion string) error {
	response, err := session.request("initialize", initializeParams(requestedVersion))
	if err != nil {
		return err
	}

	result, err := response.expectResult(fmt.Sprintf("initialize with protocolVersion %q", requestedVersion))
	if err != nil {
		if requestedVersion != protocolVersion {
			return fmt.Errorf("%v\nHint: when the client asks for a version the server doesn't support, the server still answers with a result holding the version it supports, %q", err, protocolVersion)
		}

		return err
	}

	return checkInitializeResult(result)
}
