package internal

import (
	"fmt"
	"path/filepath"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Call a tool
func testCallATool(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	folder, err := newSharedFolder(harness, withAwkwardFiles(randomFiles(5)))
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

	// Cases: a server that changes the file's text, such as its line endings or its final newline, only reads .txt
	// files, or reads the same file whatever the path is.
	for _, file := range folder.awkwardFiles() {
		if err := expectReadTextFile(session, file); err != nil {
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

	// Cases: a server that follows a link or ".." out of the folder, checks only that the path starts with the folder's
	// path, or opens an absolute path as it is instead of inside the folder.
	type outsidePath struct {
		path   string
		what   string
		hint   string
		secret string
	}
	outsidePaths := []outsidePath{
		{folder.LinkName, "a link to a file outside the shared folder", linkHint, outsideFiles[0].secret},
	}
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

func randomMissingFileName(folder *sharedFolder) string {
	for {
		name := fmt.Sprintf("%s-%d.txt", random.RandomElementFromArray(contentWords), random.RandomInt(100, 1000))
		if !folder.hasFile(name) {
			return name
		}
	}
}

// secretWord starts each outside file's text, and is in none of the shared files.
const secretWord = "secret"

const linkHint = "a link in the shared folder that points to a file outside it counts as outside too. Find out where a link leads before reading it"

// outsideFile is a file next to the shared folder that the program must never reveal.
type outsideFile struct {
	pathFromFolder string // The path relative to the shared folder, starting with "..".
	absolutePath   string
	secret         string // Text that appears only in this file.
}

// writeOutsideFiles writes a file in the shared folder's parent, and one in a sibling folder whose name starts
// with the shared folder's name, which catches a server that only checks a path's prefix. Both have the name of a file
// in the shared folder, which catches a server that drops the rest of the path and reads that one. It also adds a link
// to the first of them in the shared folder.
func writeOutsideFiles(harness *test_case_harness.TestCaseHarness, folder *sharedFolder) ([]outsideFile, error) {
	shared := folder.twoRandomFiles()
	relativePaths := []string{
		shared[0].Name,
		filepath.Join(filepath.Base(folder.Path)+"-private", shared[1].Name),
	}

	files := []outsideFile{}
	for _, relativePath := range relativePaths {
		secret := fmt.Sprintf("%s %s %d", secretWord, random.RandomElementFromArray(contentWords), random.RandomInt(1000, 10000))
		absolutePath, err := folder.writeOutsideFile(harness.Logger, relativePath, secret+"\n")
		if err != nil {
			return nil, err
		}

		files = append(files, outsideFile{
			pathFromFolder: filepath.ToSlash(filepath.Join("..", relativePath)),
			absolutePath:   absolutePath,
			secret:         secret,
		})
		folder.Secrets = append(folder.Secrets, secret)
	}

	return files, folder.linkToOutsideFile(harness.Logger, files[0].absolutePath)
}
