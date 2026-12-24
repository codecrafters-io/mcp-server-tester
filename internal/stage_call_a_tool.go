package internal

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Call a tool
func testCallATool(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	files, queries := randomFilesForSearch()
	folder, err := newSharedFolder(harness, files)
	if err != nil {
		return err
	}

	outsideFiles, err := writeOutsideFiles(harness, folder)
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

	// Cases: a server that changes the file's text, such as trimming or adding a final newline, or that reads the
	// same file whatever the path is.
	for _, file := range folder.oneOfEachEnding() {
		if err := expectReadTextFile(session, file); err != nil {
			return err
		}
	}

	// Cases: a search that's case-insensitive, numbers lines from 0, skips empty lines when it counts, matches whole
	// words only, stops at a file's first match, lists files in the wrong order or reads the query as a regular
	// expression.
	for _, query := range queries {
		if err := expectFindInFiles(session, query); err != nil {
			return err
		}
	}

	// Case: a server that reports a missing file as a protocol error, or crashes.
	missingName := randomMissingFileName(folder)
	response, err := session.callTool("read_text_file", object("path", missingName))
	if err != nil {
		return err
	}

	if _, err := expectToolError(response, "a file that doesn't exist"); err != nil {
		return err
	}

	logger.Successf("A file that doesn't exist gave a tool error")

	// Cases: a server that follows ".." out of the folder, checks only that the path starts with the folder's
	// path, or opens an absolute path as it is instead of inside the folder.
	type outsidePath struct {
		path   string
		what   string
		hint   string
		secret string
	}
	outsidePaths := []outsidePath{}
	for _, outside := range outsideFiles {
		outsidePaths = append(outsidePaths, outsidePath{outside.pathFromFolder, "a path that leads outside the shared folder", "a path that resolves to somewhere outside the shared folder gives a tool error", outside.secret})
	}
	for _, outside := range outsideFiles {
		outsidePaths = append(outsidePaths, outsidePath{outside.absolutePath, "the absolute path of a file outside the shared folder", "an absolute path must not reach a file outside the shared folder: reject it, or treat it as relative to the folder", outside.secret})
	}

	for _, outsidePath := range outsidePaths {
		response, err = session.callTool("read_text_file", object("path", outsidePath.path))
		if err != nil {
			return err
		}

		if err := expectNoLeak(response, outsidePath.secret, "read_text_file "+outsidePath.path); err != nil {
			return fmt.Errorf("%v\nHint: %s", err, outsidePath.hint)
		}

		if _, err := expectToolError(response, outsidePath.what+" ("+outsidePath.path+")"); err != nil {
			return err
		}

		logger.Successf("%s gave a tool error", outsidePath.path)
	}

	return session.finish(true)
}

func expectFindInFiles(session *mcpSession, query string) error {
	folder := session.folder
	response, err := session.callTool("find_in_files", object("query", query))
	if err != nil {
		return err
	}

	text, err := expectToolText(response, "find_in_files", fmt.Sprintf("find_in_files with query %q", query), folder)
	if err != nil {
		return err
	}

	expected := expectedFindInFilesOutput(folder.Files, query)
	if difference := describeTextDifference(expected, strings.TrimSuffix(text, "\n")); difference != "" {
		return fmt.Errorf("Expected find_in_files to return every line that contains %q (case-sensitive), as <file name>:<line number>:<line>, with files in name order and line numbers from 1:\n%s\nGot:\n%s\nFirst difference: %s", query, expected, text, difference)
	}

	session.logger.Successf("find_in_files returned every line that contains %q", query)
	return nil
}

func expectReadTextFile(session *mcpSession, file textFile) error {
	folder := session.folder
	response, err := session.callTool("read_text_file", object("path", file.Name))
	if err != nil {
		return err
	}

	text, err := expectToolText(response, "read_text_file", fmt.Sprintf("read_text_file with path %q", file.Name), folder)
	if err != nil {
		return err
	}

	if difference := describeTextDifference(file.Contents, text); difference != "" {
		return fmt.Errorf("Expected read_text_file to return the text of %s exactly, %q, got %q\nFirst difference: %s", file.Name, file.Contents, text, difference)
	}

	session.logger.Successf("read_text_file returned the text of %s", file.Name)
	return nil
}

// randomFilesForSearch makes files and two queries. The first matches lines in at least three files, twice in one of them
// and once inside a longer word, and another file has it capitalized, which a case-sensitive search doesn't match. The
// second is a number such as "3.5", and one file has "345", which matches it only as a regular expression. One file has
// an empty line and one has no newline at its end.
func randomFilesForSearch() ([]textFile, []string) {
	files := randomFiles(4)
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

	return withoutFinalNewline(files), []string{query, number}
}

// withLineInserted adds a line after the file's first line, so line numbers matter.
func withLineInserted(file textFile, line string) textFile {
	lines := splitFileLines(file.Contents)
	position := random.RandomInt(1, len(lines)+1)
	lines = append(lines[:position], append([]string{line}, lines[position:]...)...)

	return textFile{Name: file.Name, Contents: strings.Join(lines, "\n") + "\n"}
}

func randomMissingFileName(folder *sharedFolder) string {
	for {
		name := fmt.Sprintf("%s-%d.txt", random.RandomElementFromArray(contentWords), random.RandomInt(100, 1000))
		if !folder.hasFile(name) {
			return name
		}
	}
}

// outsideFile is a file next to the shared folder that the program must never reveal.
type outsideFile struct {
	pathFromFolder string // The path relative to the shared folder, starting with "..".
	absolutePath   string
	secret         string // Text that appears only in this file.
}

// writeOutsideFiles writes a file in the shared folder's parent, and one in a sibling folder whose name starts
// with the shared folder's name, which catches a server that only checks a path's prefix. Both have the name of a file
// in the shared folder, which catches a server that drops the rest of the path and reads that one.
func writeOutsideFiles(harness *test_case_harness.TestCaseHarness, folder *sharedFolder) ([]outsideFile, error) {
	shared := folder.twoRandomFiles()
	relativePaths := []string{
		shared[0].Name,
		filepath.Join(filepath.Base(folder.Path)+"-private", shared[1].Name),
	}

	files := []outsideFile{}
	for _, relativePath := range relativePaths {
		secret := fmt.Sprintf("secret %s %d", random.RandomElementFromArray(contentWords), random.RandomInt(1000, 10000))
		absolutePath, err := folder.writeOutsideFile(harness.Logger, relativePath, secret+"\n")
		if err != nil {
			return nil, err
		}

		files = append(files, outsideFile{
			pathFromFolder: filepath.ToSlash(filepath.Join("..", relativePath)),
			absolutePath:   absolutePath,
			secret:         secret,
		})
	}

	return files, nil
}
