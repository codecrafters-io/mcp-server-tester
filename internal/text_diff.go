package internal

import (
	"fmt"
	"strings"
)

// describeTextDifference says where two texts first differ, line by line, or returns "" if they're equal.
func describeTextDifference(expected string, actual string) string {
	if expected == actual {
		return ""
	}

	if expected == actual+"\n" {
		return "the file ends with a newline (\"\\n\"), but your text doesn't. Return the file's contents unchanged"
	}

	if actual == expected+"\n" {
		return "your text ends with an extra newline (\"\\n\") that isn't in the file. Return the file's contents unchanged"
	}

	if actual == strings.ReplaceAll(expected, "\r\n", "\n") {
		return "the file's lines end with \"\\r\\n\", but yours end with \"\\n\". Read the file without converting its line endings"
	}

	expectedLines := strings.Split(expected, "\n")
	actualLines := strings.Split(actual, "\n")

	for index := 0; index < len(expectedLines) || index < len(actualLines); index++ {
		lineNumber := index + 1

		switch {
		case index >= len(actualLines):
			return fmt.Sprintf("line %d: expected %q, but the text ends after line %d", lineNumber, expectedLines[index], len(actualLines))
		case index >= len(expectedLines):
			return fmt.Sprintf("line %d: expected the text to end after line %d, got %q", lineNumber, len(expectedLines), actualLines[index])
		case expectedLines[index] != actualLines[index]:
			return fmt.Sprintf("line %d: expected %q, got %q", lineNumber, expectedLines[index], actualLines[index])
		}
	}

	return "" // Unreachable: equal line lists mean equal texts.
}
