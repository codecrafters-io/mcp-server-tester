package internal

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Validate tool arguments
func testValidateToolArguments(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	// One file holds a line with a number, which a server that turns the number into a string would find.
	number := random.RandomInt(1000, 10000)
	numberLine := fmt.Sprintf("%s %d %s", random.RandomElementFromArray(contentWords), number, random.RandomElementFromArray(contentWords))
	files := randomFiles(3)
	files[1] = withLineInserted(files[1], numberLine)

	// Another file is named after a second number, which a server that turns a number "path" into a string
	// would read.
	pathNumber := random.RandomInt(1000, 10000)
	for pathNumber == number {
		pathNumber = random.RandomInt(1000, 10000)
	}

	numberedFileLine := fmt.Sprintf("%s %s %s", random.RandomElementFromArray(contentWords), random.RandomElementFromArray(contentWords), random.RandomElementFromArray(contentWords))
	files = append(files, textFile{Name: fmt.Sprintf("%d", pathNumber), Contents: numberedFileLine + "\n"})

	folder, err := newSharedFolder(harness, files)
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

	// Case: a server that crashes, or answers with a protocol error, when a required argument is missing.
	response, err := session.callTool("read_text_file", object())
	if err != nil {
		return withCrashHint(err, "check the arguments against the tool's inputSchema before running the tool, and report a missing argument as a tool error")
	}

	if err := expectArgumentError(response, "read_text_file with no \"path\"", "path"); err != nil {
		return err
	}

	logger.Successf("A missing \"path\" gave a tool error that names it")

	// Case: a server that doesn't check types, and runs the tool with the number as a string.
	response, err = session.callTool("find_in_files", object("query", number))
	if err != nil {
		return withCrashHint(err, "check the arguments against the tool's inputSchema (query must be a string) before running the tool")
	}

	if strings.Contains(response.raw, numberLine) {
		return fmt.Errorf("Expected find_in_files not to run with a number as \"query\", but the result contains the line %q\nHint: check the arguments against the tool's inputSchema (query must be a string) before running the tool", numberLine)
	}

	if err := expectArgumentError(response, "find_in_files with a number as \"query\"", "query"); err != nil {
		return err
	}

	logger.Successf("A number as \"query\" gave a tool error that names it, without running the tool")

	// Case: a server that hard-codes which tool needs which argument, instead of reading each tool's schema.
	response, err = session.callTool("find_in_files", object())
	if err != nil {
		return withCrashHint(err, "check every tool's arguments against its inputSchema, including its required properties, before running the tool")
	}

	if err := expectArgumentError(response, "find_in_files with no \"query\"", "query"); err != nil {
		return err
	}

	logger.Successf("A missing \"query\" gave a tool error that names it")

	// Case: a server that checks types for one tool only, and runs read_text_file with the number as a path.
	response, err = session.callTool("read_text_file", object("path", pathNumber))
	if err != nil {
		return withCrashHint(err, "check every tool's arguments against its inputSchema (path must be a string) before running the tool")
	}

	if strings.Contains(response.raw, numberedFileLine) {
		return fmt.Errorf("Expected read_text_file not to run with a number as \"path\", but the result contains the text of the file %d\nHint: check the arguments against the tool's inputSchema (path must be a string) before running the tool", pathNumber)
	}

	if err := expectArgumentError(response, "read_text_file with a number as \"path\"", "path"); err != nil {
		return err
	}

	logger.Successf("A number as \"path\" gave a tool error that names it, without running the tool")

	// Cases: a server that only rejects numbers, or that takes null, true or false for a string.
	for _, call := range []struct{ tool, argument string }{{"find_in_files", "query"}, {"read_text_file", "path"}} {
		for _, wrongType := range []namedValue{randomArrayOrObject(), {"null", nil}, {"true", true}, {"false", false}} {
			what := fmt.Sprintf("%s with %s as %q", call.tool, wrongType.description, call.argument)
			response, err = session.callTool(call.tool, object(call.argument, wrongType.value))
			if err != nil {
				return withCrashHint(err, fmt.Sprintf("check the arguments against the tool's inputSchema (%s must be a string) before running the tool", call.argument))
			}

			if err := expectArgumentError(response, what, call.argument); err != nil {
				return err
			}

			logger.Successf("%s gave a tool error that names it", what)
		}
	}

	// Case: a server that treats the optional "arguments" field as required, and answers with -32602 instead of
	// treating a call without "arguments" like one with "arguments": {}.
	response, err = session.request("tools/call", object("name", "read_text_file"))
	if err != nil {
		return withCrashHint(err, "\"arguments\" is optional on tools/call; treat a call without it like \"arguments\": {}, then report the missing required argument as a tool error")
	}

	if response.isError {
		return fmt.Errorf("Expected a tool error for read_text_file with no \"arguments\": a result with \"isError\": true. Got a JSON-RPC error with code %s instead\nHint: \"arguments\" is optional on tools/call. Treat a call without it like \"arguments\": {}, so a missing required argument gets a tool error", describeErrorCode(response.errorCode))
	}

	if err := expectArgumentError(response, "read_text_file with no \"arguments\"", "path"); err != nil {
		return err
	}

	logger.Successf("tools/call with no \"arguments\" gave a tool error that names \"path\"")

	// Cases: calls that aren't valid tools/call requests at all. These are protocol errors, not tool errors.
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

// expectArgumentError checks for a tool error whose text names the field that's wrong.
func expectArgumentError(response *rpcResponse, what string, field string) error {
	text, err := expectToolError(response, what)
	if err != nil {
		return err
	}

	if !namesField(text, field) {
		return fmt.Errorf("Expected the tool error for %s to name the field %q, got %q\nHint: check the arguments against the tool's inputSchema before running the tool, and say which one is wrong", what, field, text)
	}

	return nil
}

// namesField says whether text has the field's name as a word of its own, in any letter case. An error from the
// language itself can hold it inside a longer one: Python's open() asks for "os.PathLike".
func namesField(text string, field string) bool {
	return regexp.MustCompile(`(?i)(^|[^a-z])` + regexp.QuoteMeta(field) + `([^a-z]|$)`).MatchString(text)
}

type namedValue struct {
	description string
	value       any
}

func randomArrayOrObject() namedValue {
	word := random.RandomElementFromArray(contentWords)
	return random.RandomElementFromArray([]namedValue{{"an array", []any{word}}, {"an object", object("text", word)}})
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

// withCrashHint adds a hint to a failure caused by the program exiting while it handled the request.
func withCrashHint(err error, hint string) error {
	var exited *programExitedError
	if errors.As(err, &exited) {
		return fmt.Errorf("%v\nHint: %s", err, hint)
	}

	return err
}
