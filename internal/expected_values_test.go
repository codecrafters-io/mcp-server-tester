package internal

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/codecrafters-io/tester-utils/random"
)

func TestExpectedFindInFilesOutput(t *testing.T) {
	files := []textFile{
		{Name: "zebra.txt", Contents: "a cat\nno match\n"},
		{Name: "apple.txt", Contents: "first line\nconcatenate this\nCat in caps\nthe cat sat\n"},
		{Name: "mango.txt", Contents: "nothing here\n"},
	}

	// Files in name order, line numbers from 1, substring and case-sensitive matches.
	expected := "apple.txt:2:concatenate this\napple.txt:4:the cat sat\nzebra.txt:1:a cat"
	if actual := expectedFindInFilesOutput(files, "cat"); actual != expected {
		t.Errorf("Expected %q, got %q", expected, actual)
	}

	if actual := expectedFindInFilesOutput(files, "Cat"); actual != "apple.txt:3:Cat in caps" {
		t.Errorf("Expected a case-sensitive match, got %q", actual)
	}

	if actual := expectedFindInFilesOutput(files, "absent"); actual != "" {
		t.Errorf("Expected no matches, got %q", actual)
	}

	// The input order of files must not change: the caller still uses it.
	if files[0].Name != "zebra.txt" {
		t.Errorf("expectedFindInFilesOutput reordered its input")
	}
}

func TestSplitFileLines(t *testing.T) {
	cases := map[string][]string{
		"":               {},
		"one\n":          {"one"},
		"one\ntwo\n":     {"one", "two"},
		"one\ntwo":       {"one", "two"},
		"one\n\nthree\n": {"one", "", "three"},
	}

	for contents, expected := range cases {
		actual := splitFileLines(contents)
		if strings.Join(actual, "|") != strings.Join(expected, "|") || len(actual) != len(expected) {
			t.Errorf("splitFileLines(%q): expected %q, got %q", contents, expected, actual)
		}
	}
}

func TestFileURI(t *testing.T) {
	if actual := fileURI("/tmp/shared/notes.txt"); actual != "file:///tmp/shared/notes.txt" {
		t.Errorf("Expected file:///tmp/shared/notes.txt, got %q", actual)
	}

	defer func() {
		if recover() == nil {
			t.Errorf("Expected fileURI to reject a relative path")
		}
	}()

	fileURI("shared/notes.txt")
}

func TestWithLineInserted(t *testing.T) {
	random.Init()
	file := textFile{Name: "a.txt", Contents: "one\ntwo\nthree\n"}
	for i := 0; i < 20; i++ {
		lines := splitFileLines(withLineInserted(file, "new").Contents)
		if len(lines) != 4 || lines[0] != "one" || !strings.Contains(strings.Join(lines, "\n"), "new") {
			t.Fatalf("Expected the line after the first line, got %q", lines)
		}
	}
}

func TestDescribeTextDifference(t *testing.T) {
	cases := []struct {
		expected, actual, difference string
	}{
		{"same\n", "same\n", ""},
		{"a\nb\n", "a\nc\n", `line 2: expected "b", got "c"`},
		{"a\nb\n", "a\nb", `the file ends with a newline ("\n"), but your text doesn't. Return the file's contents unchanged`},
		{"a\nb\n", "a\nb\n\n", `your text ends with an extra newline ("\n") that isn't in the file. Return the file's contents unchanged`},
		{"a\nb\n", "a\n", `line 2: expected "b", got ""`},
		{"a\nb", "a\nb\nc", `line 3: expected the text to end after line 2, got "c"`},
		{"a\r\nb\r\n", "a\nb\n", `the file's lines end with "\r\n", but yours end with "\n". Read the file without converting its line endings`},
	}

	for _, c := range cases {
		if actual := describeTextDifference(c.expected, c.actual); actual != c.difference {
			t.Errorf("describeTextDifference(%q, %q): expected %q, got %q", c.expected, c.actual, c.difference, actual)
		}
	}
}

func TestFirstJSONDifference(t *testing.T) {
	cases := []struct {
		expected, actual, difference string
	}{
		{`{}`, `{}`, ""},
		{`{"a": [1, "x"]}`, `{"a": [1.0, "x"]}`, ""},
		{`{}`, `{"extra": 1}`, `result.extra: expected no such key, got 1`},
		{`{"a": 1}`, `{}`, `result.a: expected 1, but it's missing`},
		{`{"a": 1}`, `{"a": "1"}`, `result.a: expected 1, got "1"`},
		{`{"a": [1, 2]}`, `{"a": [1]}`, `result.a[1]: expected 2, but the array has only 1 item(s)`},
		{`{"a": [1]}`, `{"a": [1, 2]}`, `result.a[1]: expected the array to end, got 2`},
		{`{"a": true}`, `{"a": 1}`, `result.a: expected true, got 1`},
		{`{"a": null}`, `{"a": false}`, `result.a: expected null, got false`},
		{`{}`, `[]`, `result: expected an object, got an array: []`},
	}

	for _, c := range cases {
		actual := firstJSONDifference("result", mustDecodeJSON(c.expected), mustDecodeJSON(c.actual))
		if actual != c.difference {
			t.Errorf("firstJSONDifference(%s, %s): expected %q, got %q", c.expected, c.actual, c.difference, actual)
		}
	}
}

func TestDecodeJSONRejectsTrailingData(t *testing.T) {
	if _, err := decodeJSON(`{"a": 1} {"b": 2}`); err == nil {
		t.Errorf("Expected two JSON values on one line to be rejected")
	}

	if _, err := decodeJSON(`{"a": 1}  `); err != nil {
		t.Errorf("Expected trailing whitespace to be allowed, got %v", err)
	}
}

func TestOrderedObjectKeepsKeyOrder(t *testing.T) {
	encoded, err := marshalWithoutEscaping(requestMessage(7, "tools/call", object("name", "a<b", "arguments", object())))
	if err != nil {
		t.Fatal(err)
	}

	expected := `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"a<b","arguments":{}}}`
	if string(encoded) != expected {
		t.Errorf("Expected %s, got %s", expected, encoded)
	}
}

func TestExpectIDComparesTypes(t *testing.T) {
	response := &rpcResponse{id: rootField("id", mustDecodeJSON(`"42"`))}
	if response.expectID(42, "ping") == nil {
		t.Errorf("Expected the string id \"42\" not to match the integer id 42")
	}

	response = &rpcResponse{id: rootField("id", mustDecodeJSON(`42`))}
	if err := response.expectID(42, "ping"); err != nil {
		t.Errorf("Expected id 42 to match, got %v", err)
	}
}

func TestNamesField(t *testing.T) {
	for _, text := range []string{"Missing required argument: path", "'path' must be a string", "arguments.path: expected string", "Path is required", "invalid_path"} {
		if !namesField(text, "path") {
			t.Errorf("Expected %q to name path", text)
		}
	}

	for _, text := range []string{"join() argument must be str, bytes, or os.PathLike object, not 'int'", "Missing filepath", ""} {
		if namesField(text, "path") {
			t.Errorf("Expected %q not to name path", text)
		}
	}
}

func TestHintAfterNotificationDependsOnTheFailure(t *testing.T) {
	cases := []struct {
		err  error
		hint string
	}{
		{&idMismatchError{"wrong id"}, "a server never answers one"},
		{&programExitedError{"exited"}, "must be handled without reading one"},
		{&noResponseError{"silent", "general hint"}, "keep reading the next line"},
	}

	for _, c := range cases {
		got := withHintAfterNotification(c.err, "notifications/test").Error()
		if !strings.Contains(got, c.hint) {
			t.Errorf("Expected the hint for %T to contain %q, got %q", c.err, c.hint, got)
		}
	}

	other := fmt.Errorf("Expected a result for ping")
	if got := withHintAfterNotification(other, "notifications/test"); got != other {
		t.Errorf("Expected another failure to keep its message, got %q", got.Error())
	}
}

func TestNoResponseHintReplacesOnlyTheHint(t *testing.T) {
	err := withNoResponseHint(&noResponseError{"no response", "general hint"}, "specific hint")
	if err.Error() != "no response\nHint: specific hint" {
		t.Errorf("Expected the hint to be replaced, got %q", err.Error())
	}

	other := fmt.Errorf("stdout closed")
	if withNoResponseHint(other, "specific hint") != other {
		t.Errorf("Expected a failure that isn't a missing response to stay as it is")
	}
}

func TestRandomFilesForSearch(t *testing.T) {
	random.Init()

	for range 200 {
		files, queries := randomFilesForSearch()

		if matches := splitFileLines(expectedFindInFilesOutput(files, queries[0])); len(matches) < 5 {
			t.Fatalf("Expected at least 5 lines with %q, got %q", queries[0], matches)
		}

		if matches := splitFileLines(expectedFindInFilesOutput(files, queries[1])); len(matches) != 1 {
			t.Fatalf("Expected 1 line with %q, got %q", queries[1], matches)
		}

		if matches := expectedFindInFilesOutput(files, secretWord); matches != "" {
			t.Fatalf("Expected no line with %q, got %q", secretWord, matches)
		}

		for _, file := range (&sharedFolder{Files: files}).awkwardFiles() {
			if expectedFindInFilesOutput([]textFile{file}, queries[0]) == "" {
				t.Fatalf("Expected a match in the file with no extension and in the one with \"\\r\\n\", got none in %s", file.Name)
			}
		}

		asPattern, withEmptyLine, withoutNewline := 0, 0, 0
		for _, file := range files {
			asPattern += len(regexp.MustCompile(queries[1]).FindAllString(file.Contents, -1))
			withEmptyLine += strings.Count(file.Contents, "\n\n")
			if !strings.HasSuffix(file.Contents, "\n") {
				withoutNewline++
			}
		}

		if asPattern != 2 || withEmptyLine != 1 || withoutNewline != 1 {
			t.Fatalf("Expected 2 matches for the pattern %q, 1 empty line and 1 file with no final newline, got %d, %d and %d", queries[1], asPattern, withEmptyLine, withoutNewline)
		}
	}
}

func TestWithOptionalCarriageReturns(t *testing.T) {
	expected := "a.txt:1:one\r\nb.txt:2:two\nc.txt:3:three\r"
	for _, text := range []string{expected, "a.txt:1:one\nb.txt:2:two\nc.txt:3:three", "a.txt:1:one\nb.txt:2:two\nc.txt:3:three\r"} {
		if actual := withOptionalCarriageReturns(expected, text); actual != text {
			t.Errorf("Expected %q to be accepted, got %q to compare it with", text, actual)
		}
	}

	for _, text := range []string{"a.txt:1:one\r\nb.txt:2:two\r\nc.txt:3:three", "a.txt:1:one", ""} {
		if actual := withOptionalCarriageReturns(expected, text); actual == text {
			t.Errorf("Expected %q not to be accepted", text)
		}
	}
}

func TestWithAwkwardFiles(t *testing.T) {
	random.Init()

	for range 50 {
		folder := &sharedFolder{Files: withAwkwardFiles(randomFiles(3))}
		if awkward := folder.awkwardFiles(); awkward[0].Name == awkward[1].Name {
			t.Fatalf("Expected two different files, got %s twice", awkward[0].Name)
		}
	}
}

func TestAsksForSummary(t *testing.T) {
	for _, text := range []string{"Please summarize the file a.txt:", "Write a summary.", "Summarise this", "SUMMARY: "} {
		if !asksForSummary(text) {
			t.Errorf("Expected %q to ask for a summary", text)
		}
	}

	for _, text := range []string{"Summaryless notes. Copy them:", "Explain this file", ""} {
		if asksForSummary(text) {
			t.Errorf("Expected %q not to ask for a summary", text)
		}
	}
}
