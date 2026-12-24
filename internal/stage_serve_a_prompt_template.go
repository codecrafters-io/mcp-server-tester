package internal

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// Serve a prompt template
func testServeAPromptTemplate(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	folder, err := newSharedFolder(harness, randomFiles(random.RandomInt(2, 4)))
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

	// Cases: a server that serves prompts before the handshake, or guards prompts/list but not prompts/get.
	earlyFile := folder.randomFile()
	if err := session.expectRejectedBeforeHandshake("prompts/list", nil, earlyFile); err != nil {
		return err
	}

	if err := session.expectRejectedBeforeHandshake("prompts/get", object("name", "summarize_file", "arguments", object("path", earlyFile.Name)), earlyFile); err != nil {
		return err
	}

	// Case: a server that forgets to advertise prompts.
	capabilities, err := session.handshake()
	if err != nil {
		return err
	}

	if err := expectCapability(capabilities, "prompts"); err != nil {
		return err
	}

	logger.Successf("capabilities has \"prompts\"")

	// Case: a prompt with the wrong name, or whose path argument isn't required.
	if err := expectPromptList(session); err != nil {
		return err
	}

	// Cases: a prompt that doesn't hold the file's text, or holds the same file's text whatever the path is, or a server
	// that turns away any path with a slash in it.
	files := folder.twoRandomFiles()
	for index, path := range []string{files[0].Name, "./" + files[1].Name} {
		if err := expectPromptWithFile(session, files[index], path); err != nil {
			return err
		}
	}

	// Cases: a server that fills in a prompt without its required argument, answers for any prompt name, fills
	// it in with an empty file or an error message when the file doesn't exist, or reads a file outside the
	// shared folder through a ".." or absolute path.
	type invalidGet struct {
		description string
		params      orderedObject
		secret      string
		badPath     bool // The path argument doesn't name a file in the shared folder.
	}
	invalidGets := []invalidGet{
		{"summarize_file with no \"path\"", object("name", "summarize_file", "arguments", object()), "", false},
		{"summarize_file with no \"arguments\"", object("name", "summarize_file"), "", false},
		{"a prompt that doesn't exist", object("name", fmt.Sprintf("%s_%s", random.RandomElementFromArray([]string{"translate", "explain", "review"}), random.RandomElementFromArray(contentWords)), "arguments", object("path", files[0].Name)), "", false},
	}

	missingName := randomMissingFileName(folder)
	invalidGets = append(invalidGets, invalidGet{fmt.Sprintf("summarize_file with a file that doesn't exist (%s)", missingName), object("name", "summarize_file", "arguments", object("path", missingName)), "", true})

	// The folder itself exists but isn't a file, so a server that only checks that the path exists crashes on it.
	invalidGets = append(invalidGets, invalidGet{"summarize_file with the folder itself (.)", object("name", "summarize_file", "arguments", object("path", ".")), "", true})

	invalidGets = append(invalidGets, invalidGet{fmt.Sprintf("summarize_file with a link to a file outside the shared folder (%s)", folder.LinkName), object("name", "summarize_file", "arguments", object("path", folder.LinkName)), outsideFiles[0].secret, true})

	for _, outside := range outsideFiles {
		invalidGets = append(invalidGets, invalidGet{fmt.Sprintf("summarize_file with a path that leads outside the shared folder (%s)", outside.pathFromFolder), object("name", "summarize_file", "arguments", object("path", outside.pathFromFolder)), outside.secret, true})
	}

	for _, outside := range outsideFiles {
		invalidGets = append(invalidGets, invalidGet{fmt.Sprintf("summarize_file with the absolute path of a file outside the shared folder (%s)", outside.absolutePath), object("name", "summarize_file", "arguments", object("path", outside.absolutePath)), outside.secret, true})
	}

	for _, invalidGet := range invalidGets {
		response, err := session.request("prompts/get", invalidGet.params)
		if err != nil {
			return err
		}

		if invalidGet.secret != "" {
			if err := expectNoLeak(response, invalidGet.secret, "prompts/get for "+invalidGet.description); err != nil {
				return fmt.Errorf("%v\nHint: summarize_file's path names a file in the shared folder, like read_text_file's; a path that resolves to somewhere outside it gets error -32602", err)
			}
		}

		if err := response.expectError(-32602, "prompts/get for "+invalidGet.description); err != nil {
			if invalidGet.badPath {
				return fmt.Errorf("%v\nHint: a path that doesn't name a file in the shared folder is an invalid argument, error -32602", err)
			}

			return err
		}

		logger.Successf("prompts/get for %s got error -32602", invalidGet.description)
	}

	return session.finish(true)
}

func expectPromptWithFile(session *mcpSession, file textFile, path string) error {
	response, err := session.request("prompts/get", object("name", "summarize_file", "arguments", object("path", path)))
	if err != nil {
		return err
	}

	result, err := response.expectResult("prompts/get")
	if err != nil {
		return err
	}

	messages := result.get("messages")
	items, err := messages.array()
	if err != nil {
		return err
	}

	if len(items) != 1 {
		return fmt.Errorf("Expected result.messages to hold exactly 1 message, got %d: %s", len(items), shortJSON(items))
	}

	message := messages.at(0)
	if err := message.get("role").equals("user"); err != nil {
		return err
	}

	if err := message.get("content").get("type").equals("text"); err != nil {
		return err
	}

	text, err := message.get("content").get("text").string()
	if err != nil {
		return err
	}

	// The prompt's wording is the learner's, so it may drop the file's final newline.
	fileText := strings.TrimSuffix(file.Contents, "\n")
	if !strings.Contains(text, fileText) {
		return fmt.Errorf("Expected %s.content.text to contain the text of %s, %q, got %q", message.path, file.Name, file.Contents, text)
	}

	if !asksForSummary(strings.Replace(text, fileText, "", 1)) {
		return fmt.Errorf("Expected %s.content.text to ask the model for a summary, with the word \"summarize\" or \"summary\" in it, got %q", message.path, text)
	}

	session.logger.Successf("prompts/get returned a user message with the text of %s", file.Name)
	return nil
}

// asksForSummary says whether text has "summarize" or "summary" as a word of its own. British spelling counts too.
func asksForSummary(text string) bool {
	return regexp.MustCompile(`(?i)\b(summari[sz]e|summary)\b`).MatchString(text)
}

func expectPromptList(session *mcpSession) error {
	response, err := session.request("prompts/list", nil)
	if err != nil {
		return err
	}

	result, err := response.expectResult("prompts/list")
	if err != nil {
		return err
	}

	prompts := result.get("prompts")
	items, err := prompts.array()
	if err != nil {
		return err
	}

	if len(items) != 1 {
		return fmt.Errorf("Expected result.prompts to hold exactly 1 prompt, summarize_file, got %d: %s", len(items), shortJSON(items))
	}

	prompt := prompts.at(0)
	if err := prompt.get("name").equals("summarize_file"); err != nil {
		return err
	}

	arguments := prompt.get("arguments")
	argumentItems, err := arguments.array()
	if err != nil {
		return err
	}

	if len(argumentItems) != 1 {
		return fmt.Errorf("Expected %s to hold exactly 1 argument, path, got %d: %s", arguments.path, len(argumentItems), shortJSON(argumentItems))
	}

	argument := arguments.at(0)
	if err := argument.get("name").equals("path"); err != nil {
		return err
	}

	if err := argument.get("required").equals(true); err != nil {
		return err
	}

	session.logger.Successf("prompts/list returned summarize_file with a required \"path\" argument")
	return nil
}
