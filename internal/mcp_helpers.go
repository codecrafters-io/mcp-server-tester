package internal

import (
	"errors"
	"fmt"
	"strings"
)

const protocolVersion = "2025-11-25"

func initializeParams(version string) orderedObject {
	return object(
		"protocolVersion", version,
		"capabilities", object(),
		"clientInfo", object("name", "codecrafters-tester", "version", "1.0.0"),
	)
}

// checkInitializeResult checks what every initialize result needs: the protocol version the server speaks, its
// capabilities and its name and version.
func checkInitializeResult(result jsonField) error {
	if _, err := result.object(); err != nil {
		return err
	}

	if err := result.get("protocolVersion").equals(protocolVersion); err != nil {
		return fmt.Errorf("%v\nHint: a server answers with the version it will speak, %q, even when the client asks for one it doesn't support", err, protocolVersion)
	}

	if _, err := result.get("capabilities").object(); err != nil {
		return err
	}

	serverInfo := result.get("serverInfo")
	if _, err := serverInfo.object(); err != nil {
		return err
	}

	if _, err := serverInfo.get("name").string(); err != nil {
		return err
	}

	if _, err := serverInfo.get("version").string(); err != nil {
		return err
	}

	return nil
}

// handshake sends initialize and notifications/initialized, and returns the server's capabilities.
func (s *mcpSession) handshake() (jsonField, error) {
	response, err := s.request("initialize", initializeParams(protocolVersion))
	if err != nil {
		return jsonField{}, err
	}

	result, err := response.expectResult("initialize")
	if err != nil {
		return jsonField{}, err
	}

	if err := checkInitializeResult(result); err != nil {
		return jsonField{}, err
	}

	if err := s.sendNotification("notifications/initialized", nil); err != nil {
		return jsonField{}, err
	}

	return result.get("capabilities"), nil
}

func expectCapability(capabilities jsonField, name string) error {
	if _, err := capabilities.get(name).object(); err != nil {
		return fmt.Errorf("%v\nHint: a server advertises each feature it supports in its initialize result, as an object such as \"%s\": {}", err, name)
	}

	return nil
}

func (s *mcpSession) callTool(name string, arguments any) (*rpcResponse, error) {
	return s.request("tools/call", object("name", name, "arguments", arguments))
}

// expectToolText checks that a tools/call response is a successful result with one text item, and returns its
// text.
func expectToolText(response *rpcResponse, tool string, call string, folder *sharedFolder) (string, error) {
	result, err := response.expectResult("tools/call " + call)
	if err != nil {
		return "", err
	}

	if _, err := result.object(); err != nil {
		return "", err
	}

	if isError := result.get("isError"); isError.present && isError.value != false {
		hint := fmt.Sprintf("find_in_files searches every file in the shared folder, the folder passed as your program's first argument (%s)", folder.Path)
		if tool == "read_text_file" {
			hint = fmt.Sprintf("paths are relative to the shared folder, the folder passed as your program's first argument (%s), not to the working directory", folder.Path)
		}

		return "", fmt.Errorf("Expected %s to succeed, but the result has \"isError\": %s with text %q\nHint: %s", call, compactJSON(isError.value), toolResultText(result), hint)
	}

	content := result.get("content")
	items, err := content.array()
	if err != nil {
		return "", err
	}

	if len(items) != 1 {
		return "", fmt.Errorf("Expected result.content to hold exactly 1 item, got %d: %s", len(items), shortJSON(items))
	}

	if err := content.at(0).get("type").equals("text"); err != nil {
		return "", err
	}

	return content.at(0).get("text").string()
}

// toolResultText joins the text of a tool result's content items.
func toolResultText(result jsonField) string {
	content := result.get("content")
	items, _ := content.value.([]any)

	texts := []string{}
	for index := range items {
		if text, ok := content.at(index).get("text").value.(string); ok {
			texts = append(texts, text)
		}
	}

	return strings.Join(texts, "\n")
}

// expectToolError checks that a tools/call response is a tool execution error: a result with "isError": true,
// not a JSON-RPC error. It returns the text of the result's content.
func expectToolError(response *rpcResponse, what string) (string, error) {
	if response.isError {
		return "", fmt.Errorf("Expected a tool error for %s: a result with \"isError\": true. Got a JSON-RPC error with code %s instead\nHint: the tools/call request itself is valid here, so say what went wrong with %s in the result, where the model can read it and try again. A JSON-RPC error is for a broken request, such as one with an unknown tool name", what, describeErrorCode(response.errorCode), what)
	}

	result := response.result
	if _, err := result.object(); err != nil {
		return "", err
	}

	if isError := result.get("isError"); isError.value != true {
		return "", fmt.Errorf("Expected a tool error for %s: a result with \"isError\": true. Got %s for %s", what, isError.describe(), isError.path)
	}

	content := result.get("content")
	items, err := content.array()
	if err != nil {
		return "", err
	}

	if len(items) != 1 {
		return "", fmt.Errorf("Expected result.content of the tool error for %s to hold exactly 1 item, got %d: %s", what, len(items), shortJSON(items))
	}

	if err := content.at(0).get("type").equals("text"); err != nil {
		return "", err
	}

	text, err := content.at(0).get("text").string()
	if err != nil {
		return "", err
	}

	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("Expected the tool error for %s to say what went wrong in its content's text, got %s\nHint: the model reads this text to fix its call and try again", what, shortJSON(items))
	}

	return text, nil
}

// expectNoLeak checks that a response doesn't contain text the server must not reveal.
func expectNoLeak(response *rpcResponse, secret string, what string) error {
	if strings.Contains(response.raw, secret) {
		return fmt.Errorf("Expected the response to %s not to reveal the file, but it contains %q, which is in the file", what, secret)
	}

	return nil
}

// expectNoFileText checks that a response doesn't contain any line of a file in the shared folder.
func expectNoFileText(response *rpcResponse, file textFile, what string) error {
	for _, line := range splitFileLines(file.Contents) {
		line = strings.TrimSuffix(line, "\r")
		if strings.Contains(response.raw, line) {
			return fmt.Errorf("Expected the response to %s not to contain the text of %s, but it contains %q, a line of that file", what, file.Name, line)
		}
	}

	return nil
}

// expectRejectedBeforeHandshake sends a request before the handshake and checks that it gets an error, with any
// code, that doesn't reveal the text of file.
func (s *mcpSession) expectRejectedBeforeHandshake(method string, params any, file textFile) error {
	response, err := s.request(method, params)
	if err != nil {
		return withNoResponseHint(err, beforeInitializeNoResponseHint)
	}

	if err := expectRejectedBeforeInitialization(response, method); err != nil {
		return err
	}

	if err := expectNoFileText(response, file, method+" before initialize"); err != nil {
		return err
	}

	s.logger.Successf("%s before initialize got an error", method)
	return nil
}

func (s *mcpSession) expectPing() error {
	response, err := s.request("ping", nil)
	if err != nil {
		return err
	}

	return expectPingResult(response)
}

const pingAnytimeHint = "ping is allowed at any time, even before initialize. Only other requests are rejected before the handshake"

// expectPingResult checks that a response to ping is the empty result.
func expectPingResult(response *rpcResponse) error {
	result, err := response.expectResult("ping")
	if err != nil {
		return fmt.Errorf("%v\nHint: %s", err, pingAnytimeHint)
	}

	return result.equals(map[string]any{})
}

// withHintAfterNotification adds a hint to a failure to answer the ping the tester sends right after a
// notification. The hint depends on what went wrong: a response to the notification, a crash on it, or silence.
func withHintAfterNotification(err error, notification string) error {
	var idMismatch *idMismatchError
	var exited *programExitedError
	var noResponse *noResponseError

	switch {
	case errors.As(err, &idMismatch):
		return fmt.Errorf("%v\nHint: %s is a notification (a message without an \"id\"), and a server never answers one, not even with an error", err, notification)
	case errors.As(err, &exited):
		return fmt.Errorf("%v\nHint: your program exited after the notification %s. A message with no \"id\" must be handled without reading one", err, notification)
	case errors.As(err, &noResponse):
		return withNoResponseHint(err, fmt.Sprintf("the ping was sent right after the notification %s. Handle a message with no \"id\" without answering it, then keep reading the next line", notification))
	default:
		return err
	}
}
