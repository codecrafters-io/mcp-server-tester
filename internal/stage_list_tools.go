package internal

import (
	"fmt"

	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// The two tools every server lists, and the string argument each one requires.
var toolArguments = map[string]string{
	"read_text_file": "path",
	"find_in_files":  "query",
}

// List tools
func testListTools(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	folder, err := newEmptySharedFolder(harness)
	if err != nil {
		return err
	}

	session, err := startSession(harness, folder)
	if err != nil {
		return err
	}

	// Case: a server that forgets to advertise tools.
	capabilities, err := session.handshake()
	if err != nil {
		return err
	}

	if err := expectCapability(capabilities, "tools"); err != nil {
		return err
	}

	logger.Successf("capabilities has \"tools\"")

	// Cases: tools with the wrong names, or schemas that don't require their argument. The second request catches a
	// server that refuses params it has no use for.
	for _, params := range []any{nil, object()} {
		if err := expectToolList(session, params); err != nil {
			return err
		}
	}

	return session.finish(true)
}

// expectToolList sends tools/list and checks the two tools and their input schemas.
func expectToolList(session *mcpSession, params any) error {
	response, err := session.request("tools/list", params)
	if err != nil {
		return err
	}

	result, err := response.expectResult("tools/list")
	if err != nil {
		return err
	}

	tools := result.get("tools")
	items, err := tools.array()
	if err != nil {
		return err
	}

	if len(items) != len(toolArguments) {
		return fmt.Errorf("Expected result.tools to hold exactly 2 tools, read_text_file and find_in_files, got %d: %s", len(items), shortJSON(items))
	}

	seen := map[string]bool{}
	for index := range items {
		tool := tools.at(index)
		if _, err := tool.object(); err != nil {
			return err
		}

		name, err := tool.get("name").string()
		if err != nil {
			return err
		}

		argument, known := toolArguments[name]
		if !known {
			return fmt.Errorf("Expected %s.name to be \"read_text_file\" or \"find_in_files\", got %q", tool.path, name)
		}

		if seen[name] {
			return fmt.Errorf("Expected each tool once, but %s is listed twice", name)
		}

		seen[name] = true

		if _, err := tool.get("description").nonBlankString(); err != nil {
			return err
		}

		if err := expectRequiredStringProperty(tool.get("inputSchema"), argument); err != nil {
			return fmt.Errorf("%v\nHint: %s's inputSchema should be {\"type\": \"object\", \"properties\": {\"%s\": {\"type\": \"string\"}}, \"required\": [\"%s\"]}", err, name, argument, argument)
		}
	}

	session.logger.Successf("tools/list returned read_text_file and find_in_files with valid input schemas")
	return nil
}

func expectRequiredStringProperty(schema jsonField, property string) error {
	if _, err := schema.object(); err != nil {
		return err
	}

	if err := schema.get("type").equals("object"); err != nil {
		return err
	}

	properties, err := schema.get("properties").object()
	if err != nil {
		return err
	}

	if err := schema.get("properties").get(property).get("type").equals("string"); err != nil {
		return err
	}

	if len(properties) != 1 {
		return fmt.Errorf("Expected %s to hold %q and nothing else, got %s", schema.get("properties").path, property, shortJSON(properties))
	}

	required := schema.get("required")
	items, err := required.array()
	if err != nil {
		return err
	}

	// A second required argument would mean no call the description allows matches the schema.
	if len(items) != 1 || items[0] != property {
		return fmt.Errorf("Expected %s to hold %q and nothing else, got %s", required.path, property, shortJSON(items))
	}

	return nil
}
