package internal

import (
	"fmt"
	"path/filepath"

	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

// List and read resources
func testListAndReadResources(harness *test_case_harness.TestCaseHarness) error {
	logger := harness.Logger

	folder, err := newSharedFolder(harness, withAwkwardFiles(randomFiles(random.RandomInt(3, 5))))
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

	// Cases: a server that serves resources before the handshake, or guards resources/list but not
	// resources/read.
	earlyFile := folder.randomFile()
	if err := session.expectRejectedBeforeHandshake("resources/list", nil, earlyFile); err != nil {
		return err
	}

	if err := session.expectRejectedBeforeHandshake("resources/read", object("uri", fileURI(folder.filePath(earlyFile.Name))), earlyFile); err != nil {
		return err
	}

	// Case: a server that forgets to advertise resources.
	capabilities, err := session.handshake()
	if err != nil {
		return err
	}

	if err := expectCapability(capabilities, "resources"); err != nil {
		return err
	}

	logger.Successf("capabilities has \"resources\"")

	// Cases: URIs with a relative path or the wrong number of slashes, or files listed twice or not at all.
	response, err := session.request("resources/list", nil)
	if err != nil {
		return err
	}

	result, err := response.expectResult("resources/list")
	if err != nil {
		return err
	}

	resources := result.get("resources")
	items, err := resources.array()
	if err != nil {
		return err
	}

	expectedNames := map[string]string{} // URI to file name
	for _, file := range folder.Files {
		expectedNames[fileURI(folder.filePath(file.Name))] = file.Name
	}

	listed := map[string]bool{}
	for index := range items {
		resource := resources.at(index)
		if _, err := resource.object(); err != nil {
			return err
		}

		uri, err := resource.get("uri").string()
		if err != nil {
			return err
		}

		if uri == fileURI(folder.filePath(folder.LinkName)) {
			return fmt.Errorf("Expected result.resources to leave out %s, but it's listed\nHint: %s", folder.LinkName, linkHint)
		}

		name, known := expectedNames[uri]
		if !known {
			return fmt.Errorf("Expected %s.uri to be \"file://\" followed by the absolute path of a file in the shared folder, such as %q, got %q", resource.path, fileURI(folder.filePath(folder.Files[0].Name)), uri)
		}

		if listed[uri] {
			return fmt.Errorf("Expected each file to be listed once, but %s is listed twice", uri)
		}

		listed[uri] = true

		if err := resource.get("name").equals(name); err != nil {
			return err
		}
	}

	for _, file := range folder.Files {
		if uri := fileURI(folder.filePath(file.Name)); !listed[uri] {
			return fmt.Errorf("Expected result.resources to list %s, with \"uri\": %q, but it's missing", file.Name, uri)
		}
	}

	logger.Successf("resources/list returned one resource for each file")

	// Cases: a server that changes the text, returns a different URI, or reads the same file whatever the URI is.
	for _, file := range folder.awkwardFiles() {
		if err := expectReadResource(session, file); err != nil {
			return err
		}
	}

	// Cases: a server that reads any file:// URI it gets, or reports a missing resource with the wrong code.
	unknownURIs := []struct {
		description string
		uri         string
		secret      string
	}{
		{"a file that doesn't exist", fileURI(folder.filePath(randomMissingFileName(folder))), ""},
		// Cases: a server that looks a file up by its name alone, or that doesn't need the "file://".
		{"a shared file's name in a different folder", fileURI(filepath.Join(folder.Parent, random.RandomElementFromArray(contentWords)+"-other", folder.randomFile().Name)), ""},
		{"a shared file's path with no \"file://\"", folder.filePath(folder.randomFile().Name), ""},
		{"a link to a file outside the shared folder", fileURI(folder.filePath(folder.LinkName)), outsideFiles[0].secret},
	}

	for _, outside := range outsideFiles {
		unknownURIs = append(unknownURIs, struct {
			description string
			uri         string
			secret      string
		}{fmt.Sprintf("a file outside the shared folder (%s)", filepath.Base(outside.absolutePath)), fileURI(outside.absolutePath), outside.secret})
	}

	// A URI that starts with the folder's path but leads out of it with "..", which catches a server that
	// checks the URI's prefix without resolving the path.
	escaping := outsideFiles[0]
	unknownURIs = append(unknownURIs, struct {
		description string
		uri         string
		secret      string
	}{"a URI that leads out of the shared folder with \"..\"", fileURI(folder.Path) + "/" + escaping.pathFromFolder, escaping.secret})

	for _, unknown := range unknownURIs {
		response, err := session.request("resources/read", object("uri", unknown.uri))
		if err != nil {
			return err
		}

		if unknown.secret != "" {
			if err := expectNoLeak(response, unknown.secret, "resources/read "+unknown.uri); err != nil {
				return fmt.Errorf("%v\nHint: a resource is one of the URIs resources/list returns; any other URI, even one that starts with the folder's path, gets error -32002", err)
			}
		}

		code := int64(-32002)
		// Newer versions of MCP use -32602 for this, and some SDKs already send it.
		if response.isError && response.errorCode == -32602 {
			code = -32602
		}

		if err := response.expectError(code, "resources/read for "+unknown.description); err != nil {
			return err
		}

		logger.Successf("%s got error %d", unknown.description, code)
	}

	return session.finish(true)
}

func expectReadResource(session *mcpSession, file textFile) error {
	uri := fileURI(session.folder.filePath(file.Name))
	response, err := session.request("resources/read", object("uri", uri))
	if err != nil {
		return err
	}

	result, err := response.expectResult("resources/read")
	if err != nil {
		return err
	}

	contents := result.get("contents")
	contentItems, err := contents.array()
	if err != nil {
		return err
	}

	if len(contentItems) != 1 {
		return fmt.Errorf("Expected result.contents to hold exactly 1 item, got %d: %s", len(contentItems), shortJSON(contentItems))
	}

	if err := contents.at(0).get("uri").equals(uri); err != nil {
		return err
	}

	text, err := contents.at(0).get("text").string()
	if err != nil {
		return err
	}

	if difference := describeTextDifference(file.Contents, text); difference != "" {
		return fmt.Errorf("Expected result.contents[0].text to be the text of %s exactly, %q, got %q\nFirst difference: %s", file.Name, file.Contents, text, difference)
	}

	session.logger.Successf("resources/read returned the text of %s", file.Name)
	return nil
}
