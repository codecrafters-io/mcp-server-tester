package internal

import (
	"fmt"
	"strings"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Search the shared folder
func testSearchTheSharedFolder(harness *test_case_harness.TestCaseHarness) error {
	files, queries := randomFilesForSearch()
	folder, err := newSharedFolder(harness, files)
	if err != nil {
		return err
	}

	if _, err := writeOutsideFiles(harness, folder); err != nil {
		return err
	}

	session, err := startSession(harness, folder)
	if err != nil {
		return err
	}

	if _, err := session.handshake(); err != nil {
		return err
	}

	// Cases: a search that's case-insensitive, numbers lines from 0, skips empty lines when it counts, matches whole
	// words only, stops at a file's first match, lists files in the wrong order, only searches .txt files or reads the
	// query as a regular expression. The last query is only in the outside files, so it catches a search that follows
	// the link, or that reports a query with no match as an error.
	for _, query := range append(queries, secretWord) {
		if err := expectFindInFiles(session, query); err != nil {
			return err
		}
	}

	return session.finish(true)
}

func expectFindInFiles(session *mcpSession, query string) error {
	folder := session.folder
	call := fmt.Sprintf("find_in_files with query %q", query)
	response, err := session.callTool("find_in_files", object("query", query))
	if err != nil {
		return err
	}

	for _, secret := range folder.Secrets {
		if err := expectNoLeak(response, secret, call); err != nil {
			return fmt.Errorf("%v\nHint: %s", err, linkHint)
		}
	}

	expected := expectedFindInFilesOutput(folder.Files, query)
	text, err := expectToolText(response, "find_in_files", call, folder)
	if err != nil {
		if expected == "" {
			return fmt.Errorf("%v\nNo line contains %q. That isn't an error: the result still has one text item, and its text is empty", err, query)
		}

		return err
	}

	if expected == "" {
		if strings.TrimSuffix(text, "\n") != "" {
			return fmt.Errorf("Expected find_in_files to return an empty text, as no line contains %q, got %q", query, text)
		}

		session.logger.Successf("find_in_files returned an empty text for %q, which no line contains", query)
		return nil
	}

	if difference := describeTextDifference(expected, strings.TrimSuffix(text, "\n")); difference != "" {
		return fmt.Errorf("Expected find_in_files to return every line that contains %q (case-sensitive), as <file name>:<line number>:<line>, with files in name order and line numbers from 1:\n%s\nGot:\n%s\nFirst difference: %s", query, expected, text, difference)
	}

	session.logger.Successf("find_in_files returned every line that contains %q", query)
	return nil
}

// randomFilesForSearch makes files and two queries. The first matches lines in at least three files, twice in one of them
// and once inside a longer word, and another file has it capitalized, which a case-sensitive search doesn't match. The
// second is a number such as "3.5", and one file has "345", which matches it only as a regular expression. One file has
// an empty line. One that the first query matches has no extension and no newline at its end. The fifth file has "\r\n"
// line endings and no matches, as the stage doesn't say whether a matching line keeps its "\r".
func randomFilesForSearch() ([]textFile, []string) {
	files := randomFiles(5)
	query := random.RandomElementFromArray(contentWords)
	otherWords := []string{}
	for _, word := range contentWords {
		if !strings.Contains(word, query) && !strings.Contains(query, word) {
			otherWords = append(otherWords, word)
		}
	}

	indexes := random.ShuffleArray([]int{0, 1, 2, 3})
	files[indexes[0]] = withLineInserted(files[indexes[0]], fmt.Sprintf("%s %s %s", random.RandomElementFromArray(otherWords), query, random.RandomElementFromArray(otherWords)))
	files[indexes[0]] = withLineInserted(files[indexes[0]], fmt.Sprintf("%s %s", random.RandomElementFromArray(otherWords), query))
	files[indexes[1]] = withLineInserted(files[indexes[1]], fmt.Sprintf("%s %s%s", random.RandomElementFromArray(otherWords), query, random.RandomElementFromArray([]string{"s", "y", "wood", "field"})))
	files[indexes[3]] = withLineInserted(files[indexes[3]], fmt.Sprintf("%s %s", query, random.RandomElementFromArray(otherWords)))
	capitalized := strings.ToUpper(query[:1]) + query[1:]
	files[indexes[2]] = withLineInserted(files[indexes[2]], fmt.Sprintf("%s %s", capitalized, strings.Join(random.RandomElementsFromArray(otherWords, 3), " ")))

	whole, fraction := random.RandomInt(1, 10), random.RandomInt(1, 10)
	number := fmt.Sprintf("%d.%d", whole, fraction)
	files[indexes[1]] = withLineInserted(files[indexes[1]], fmt.Sprintf("%s %s", random.RandomElementFromArray(otherWords), number))
	files[indexes[3]] = withLineInserted(files[indexes[3]], fmt.Sprintf("%s %d%d%d", random.RandomElementFromArray(otherWords), whole, random.RandomInt(1, 10), fraction))

	// Right after the first line, so it comes before every line added above.
	lines := splitFileLines(files[indexes[0]].Contents)
	files[indexes[0]].Contents = strings.Join(append([]string{lines[0], ""}, lines[1:]...), "\n") + "\n"

	files[indexes[3]] = asBareFile(files[indexes[3]])

	withoutMatches := []string{}
	for range random.RandomInt(3, 6) {
		withoutMatches = append(withoutMatches, strings.Join(random.RandomElementsFromArray(otherWords, 3), " "))
	}
	files[4].Contents = strings.Join(withoutMatches, "\n") + "\n"
	files[4] = asWindowsText(files[4])

	return files, []string{query, number}
}

// withLineInserted adds a line after the file's first line, so line numbers matter.
func withLineInserted(file textFile, line string) textFile {
	lines := splitFileLines(file.Contents)
	position := random.RandomInt(1, len(lines)+1)
	lines = append(lines[:position], append([]string{line}, lines[position:]...)...)

	return textFile{Name: file.Name, Contents: strings.Join(lines, "\n") + "\n"}
}
