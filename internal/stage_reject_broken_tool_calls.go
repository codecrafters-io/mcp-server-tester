package internal

import (
	"fmt"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Reject broken tool calls
func testRejectBrokenToolCalls(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	folder, err := newSharedFolder(harness, randomFiles(3))
	if err != nil {
		return err
	}

	session, err := startSession(harness, folder)
	if err != nil {
		return err
	}

	if _, err := session.handshake(); err != nil {
		return err
	}

	// Cases: a server that reports these as tool errors, or crashes on them. They aren't valid tools/call requests, so they
	// get a JSON-RPC error.
	invalidCalls := []invalidCall{
		{"an unknown tool", object("name", fmt.Sprintf("%s_%s", random.RandomElementFromArray([]string{"delete", "write", "move"}), random.RandomElementFromArray(contentWords)), "arguments", object())},
		{"no \"name\"", object("arguments", object("path", folder.randomFile().Name))},
		{"no \"params\"", nil},
		randomNonStringName(folder),
		{"\"arguments\" set to a string", object("name", "read_text_file", "arguments", folder.randomFile().Name)},
		randomNonObjectArguments(folder),
		{"\"arguments\" set to an empty array", object("name", "read_text_file", "arguments", []any{})},
		{"\"arguments\" set to null", object("name", "read_text_file", "arguments", nil)},
		randomFalsyArguments(),
	}

	for _, invalidCall := range invalidCalls {
		// A nil orderedObject isn't a nil any, so it has to be left out by hand.
		var params any
		if invalidCall.params != nil {
			params = invalidCall.params
		}

		response, err := session.request("tools/call", params)
		if err != nil {
			return withCrashHint(err, "check that \"name\" is a known tool and that \"arguments\", when present, is an object before reading anything from them, and answer with error -32602 if not")
		}

		if err := response.expectError(-32602, "tools/call with "+invalidCall.description); err != nil {
			return fmt.Errorf("%v\nHint: a call that names no known tool, or whose arguments (when present) aren't an object, isn't a valid tools/call request, so it gets a JSON-RPC error", err)
		}

		logger.Successf("tools/call with %s got error -32602", invalidCall.description)
	}

	// Case: a server whose checks turn away good calls too.
	if err := expectReadTextFile(session, folder.randomFile()); err != nil {
		return err
	}

	return session.finish(true)
}

// invalidCall is a tools/call request that isn't a valid one. No params means it's sent without them.
type invalidCall struct {
	description string
	params      orderedObject
}

// randomNonStringName is a call whose name isn't a string. Looking up an array or an object crashes in many languages,
// where looking up a number only finds nothing.
func randomNonStringName(folder *sharedFolder) invalidCall {
	arguments := object("path", folder.randomFile().Name)

	return random.RandomElementFromArray([]invalidCall{
		{"an array as \"name\"", object("name", []any{"read_text_file"}, "arguments", arguments)},
		{"an object as \"name\"", object("name", object("tool", "read_text_file"), "arguments", arguments)},
	})
}

// randomNonObjectArguments is a call whose arguments are JSON but neither an object nor a string, which catches a
// server that only rejects strings.
func randomNonObjectArguments(folder *sharedFolder) invalidCall {
	return random.RandomElementFromArray([]invalidCall{
		{"\"arguments\" set to an array", object("name", "read_text_file", "arguments", []any{folder.randomFile().Name})},
		{"\"arguments\" set to a number", object("name", "read_text_file", "arguments", random.RandomInt(1, 1000))},
		{"\"arguments\" set to true", object("name", "read_text_file", "arguments", true)},
	})
}

// randomFalsyArguments is a call whose arguments are a value many languages treat as if there were none, which catches a
// server that falls back to {} for it.
func randomFalsyArguments() invalidCall {
	return random.RandomElementFromArray([]invalidCall{
		{"\"arguments\" set to 0", object("name", "read_text_file", "arguments", 0)},
		{"\"arguments\" set to false", object("name", "read_text_file", "arguments", false)},
		{"\"arguments\" set to an empty string", object("name", "read_text_file", "arguments", "")},
	})
}
