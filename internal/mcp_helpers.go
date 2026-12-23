package internal

import (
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
func expectToolText(response *rpcResponse, call string, folder *sharedFolder) (string, error) {
	result, err := response.expectResult("tools/call " + call)
	if err != nil {
		return "", err
	}

	if _, err := result.object(); err != nil {
		return "", err
	}

	if isError := result.get("isError"); isError.present && isError.value != false {
		return "", fmt.Errorf("Expected %s to succeed, but the result has \"isError\": %s with text %q\nHint: paths are relative to the shared folder, the folder passed as your program's first argument (%s), not to the working directory", call, compactJSON(isError.value), toolResultText(result), folder.Path)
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
		return "", fmt.Errorf("Expected a tool error for %s: a result with \"isError\": true. Got a JSON-RPC error with code %s instead\nHint: when a tool fails or gets bad arguments, the server reports it in the result, so the model can read it and try again", what, describeErrorCode(response.errorCode))
	}

	result := response.result
	if _, err := result.object(); err != nil {
		return "", err
	}

	if isError := result.get("isError"); isError.value != true {
		return "", fmt.Errorf("Expected a tool error for %s: a result with \"isError\": true. Got %s for %s", what, isError.describe(), isError.path)
	}

	if _, err := result.get("content").array(); err != nil {
		return "", err
	}

	return toolResultText(result), nil
}

// expectNoLeak checks that a response doesn't contain text the server must not reveal.
func expectNoLeak(response *rpcResponse, secret string, what string) error {
	if strings.Contains(response.raw, secret) {
		return fmt.Errorf("Expected the response to %s not to reveal the file, but it contains %q, which is in the file", what, secret)
	}

	return nil
}

func (s *mcpSession) expectPing() error {
	response, err := s.request("ping", nil)
	if err != nil {
		return err
	}

	result, err := response.expectResult("ping")
	if err != nil {
		return err
	}

	return result.equals(map[string]any{})
}
