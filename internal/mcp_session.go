package internal

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/codecrafters-io/tester-utils/logger"
	"github.com/codecrafters-io/tester-utils/random"
	"github.com/codecrafters-io/tester-utils/test_case_harness"
)

const (
	responseTimeout = 4 * time.Second
	exitTimeout     = 3 * time.Second
)

// mcpSession is one run of the learner's program: the tester plays an MCP client, writing one JSON-RPC message
// per line on the program's stdin and reading one per line from its stdout.
type mcpSession struct {
	logger  *logger.Logger
	process *serverProcess
	folder  *sharedFolder
	nextID  int

	// linesRead counts the lines read from stdout, so a timeout can tell a server that never wrote a line from
	// one that answered earlier messages but not this one.
	linesRead int
}

func startSession(harness *test_case_harness.TestCaseHarness, folder *sharedFolder) (*mcpSession, error) {
	executablePath := harness.Executable.Path
	harness.Logger.Infof("$ ./%s %s", filepath.Base(executablePath), folder.Path)

	programLogger := logger.GetLogger(true, "[your_program] ")
	process, err := startServerProcess(executablePath, harness.Executable.WorkingDir, []string{folder.Path}, programLogger.Plainln)
	if err != nil {
		return nil, fmt.Errorf("Couldn't start %s: %v", filepath.Base(executablePath), err)
	}

	harness.RegisterTeardownFunc(process.kill)

	return &mcpSession{
		logger:  harness.Logger,
		process: process,
		folder:  folder,
		nextID:  random.RandomInt(1, 50),
	}, nil
}

// newID returns a fresh request id. They go up by a random step, so a server can't predict them.
func (s *mcpSession) newID() int {
	s.nextID += random.RandomInt(1, 10)
	return s.nextID
}

func (s *mcpSession) sendLine(line string) error {
	s.logger.Infof("-> %s", truncate(line, 1000))

	if err := s.process.writeLine(line); err != nil {
		if exitCode, waitErr := s.process.waitForExit(time.Second); waitErr == nil {
			return fmt.Errorf("Couldn't send the message: your program exited with code %d", exitCode)
		}

		return fmt.Errorf("Couldn't send the message: your program closed its stdin")
	}

	return nil
}

func (s *mcpSession) sendMessage(message any) error {
	encoded, err := marshalWithoutEscaping(message)
	if err != nil {
		panic(fmt.Sprintf("tester bug: can't encode %v: %v", message, err))
	}

	return s.sendLine(string(encoded))
}

func requestMessage(id any, method string, params any) orderedObject {
	message := object("jsonrpc", "2.0", "id", id, "method", method)
	if params != nil {
		message = append(message, keyValue{"params", params})
	}

	return message
}

func (s *mcpSession) sendNotification(method string, params any) error {
	message := object("jsonrpc", "2.0", "method", method)
	if params != nil {
		message = append(message, keyValue{"params", params})
	}

	return s.sendMessage(message)
}

// readLine waits for the next line on stdout. It tells apart a program that crashed, one that never answered,
// and one that answered without ending the line.
func (s *mcpSession) readLine(waitingFor string) (string, error) {
	select {
	case line, open := <-s.process.lines:
		if !open {
			return "", s.stdoutClosedError(waitingFor)
		}

		s.logger.Infof("<- %s", truncate(line.text, 1000))
		s.linesRead++

		if !line.endsWithNewline {
			return "", fmt.Errorf("Expected %s on a line that ends with a newline, but stdout closed after %q", waitingFor, truncate(line.text, 200))
		}

		return line.text, nil
	case <-time.After(responseTimeout):
		if pending := s.process.pendingOutput(); pending != "" {
			return "", fmt.Errorf("Expected %s, but after %d seconds your program had only written %q with no newline after it\nHint: each message must end with \"\\n\"", waitingFor, int(responseTimeout.Seconds()), truncate(pending, 200))
		}

		message := fmt.Sprintf("Expected %s, but your program didn't write anything to stdout within %d seconds", waitingFor, int(responseTimeout.Seconds()))
		if s.linesRead > 0 {
			return "", &noResponseError{message, "your program answered earlier requests but not this one. Every request gets a response, even one for an unknown method or a malformed message (an error response); only notifications go unanswered"}
		}

		return "", &noResponseError{message, "write each message on one line ending in \"\\n\", and flush stdout after writing it. If your program does answer ping, check that it answers this request too: every request gets a response, even one it rejects (an error response)"}
	}
}

// noResponseError is a failure because the program wrote nothing while the tester waited for a response. Its
// hint is a general one; a stage that knows why a server might stay silent replaces it with withNoResponseHint.
type noResponseError struct {
	message string
	hint    string
}

func (e *noResponseError) Error() string {
	return e.message + "\nHint: " + e.hint
}

// withNoResponseHint replaces the hint of a noResponseError, and returns any other error as it is.
func withNoResponseHint(err error, hint string) error {
	var noResponse *noResponseError
	if errors.As(err, &noResponse) {
		return &noResponseError{noResponse.message, hint}
	}

	return err
}

// idMismatchError is a failure because a response doesn't carry the id of the request the tester expected it to
// answer. Most often it answers an earlier message that shouldn't have had one, such as a notification.
type idMismatchError struct {
	message string
}

func (e *idMismatchError) Error() string {
	return e.message
}

// programExitedError is a failure because the program exited (most often, it crashed) while the tester waited
// for a response. Stages use it to add a hint about the request that crashed it.
type programExitedError struct {
	message string
}

func (e *programExitedError) Error() string {
	return e.message
}

func (s *mcpSession) stdoutClosedError(waitingFor string) error {
	if exitCode, err := s.process.waitForExit(time.Second); err == nil {
		return &programExitedError{fmt.Sprintf("Expected %s, but your program exited with code %d before writing it", waitingFor, exitCode)}
	}

	return fmt.Errorf("Expected %s, but your program closed stdout", waitingFor)
}

// readMessage reads the next line, which must be one JSON object.
func (s *mcpSession) readMessage(waitingFor string) (map[string]any, string, error) {
	line, err := s.readLine(waitingFor)
	if err != nil {
		return nil, "", err
	}

	value, err := decodeJSON(line)
	if err != nil {
		return nil, line, fmt.Errorf("Expected %s, got a line that isn't valid JSON: %q (%v)\nHint: everything your program writes to stdout must be a JSON-RPC message. Write logs to stderr instead", waitingFor, truncate(line, 200), err)
	}

	message, ok := value.(map[string]any)
	if !ok {
		return nil, line, fmt.Errorf("Expected %s, which is a JSON object, got %s: %s", waitingFor, jsonTypeName(value), shortJSON(value))
	}

	return message, line, nil
}

// rpcResponse is a JSON-RPC response that has the right shape: "jsonrpc": "2.0", and either a result or an error
// with an integer code and a string message.
type rpcResponse struct {
	raw          string
	id           jsonField
	result       jsonField
	isError      bool
	errorCode    int64
	errorMessage string
}

func (s *mcpSession) readResponse(waitingFor string) (*rpcResponse, error) {
	message, raw, err := s.readMessage(waitingFor)
	if err != nil {
		return nil, err
	}

	root := rootField("response", message)

	if err := root.get("jsonrpc").equals("2.0"); err != nil {
		return nil, err
	}

	if _, hasMethod := message["method"]; hasMethod {
		return nil, fmt.Errorf("Expected %s, got a message with a \"method\", which makes it a request or a notification, not a response", waitingFor)
	}

	for _, key := range slices.Sorted(maps.Keys(message)) {
		if !slices.Contains([]string{"jsonrpc", "id", "result", "error"}, key) {
			return nil, fmt.Errorf("Expected %s to hold only \"jsonrpc\", \"id\", and either \"result\" or \"error\", but it also has %q\nHint: MCP clients can refuse a response that has any other field", waitingFor, key)
		}
	}

	response := &rpcResponse{raw: raw, id: root.get("id"), result: root.get("result")}
	errorField := root.get("error")

	switch {
	case response.result.present && errorField.present:
		return nil, fmt.Errorf("Expected a response with either a \"result\" or an \"error\", got one with both")
	case !response.result.present && !errorField.present:
		return nil, fmt.Errorf("Expected a response with a \"result\" or an \"error\", got one with neither")
	case errorField.present:
		response.isError = true
		if _, err := errorField.object(); err != nil {
			return nil, err
		}

		if response.errorCode, err = errorField.get("code").integer(); err != nil {
			return nil, err
		}

		if response.errorMessage, err = errorField.get("message").nonBlankString(); err != nil {
			return nil, err
		}
	}

	return response, nil
}

// expectID checks that a response carries the id of the request it answers.
func (r *rpcResponse) expectID(id any, method string) error {
	expected := mustDecodeJSON(compactJSON(id))

	if !r.id.present {
		return &idMismatchError{fmt.Sprintf("Expected the response to %s to have \"id\": %s, but it has no \"id\"", method, compactJSON(id))}
	}

	if firstJSONDifference("id", expected, r.id.value) != "" {
		return &idMismatchError{fmt.Sprintf("Expected the response to %s to have \"id\": %s, the id of the request, got \"id\": %s", method, compactJSON(id), compactJSON(r.id.value))}
	}

	return nil
}

// requestWithID sends a request and reads its response, which must carry the same id.
func (s *mcpSession) requestWithID(id any, method string, params any) (*rpcResponse, error) {
	if err := s.sendMessage(requestMessage(id, method, params)); err != nil {
		return nil, err
	}

	response, err := s.readResponse(fmt.Sprintf("a response to %s (id %s)", method, compactJSON(id)))
	if err != nil {
		return nil, err
	}

	if err := response.expectID(id, method); err != nil {
		return nil, err
	}

	return response, nil
}

func (s *mcpSession) request(method string, params any) (*rpcResponse, error) {
	return s.requestWithID(s.newID(), method, params)
}

var errorCodeNames = map[int64]string{
	-32700: "Parse error",
	-32600: "Invalid Request",
	-32601: "Method not found",
	-32602: "Invalid params",
	-32603: "Internal error",
	-32002: "Resource not found",
}

func describeErrorCode(code int64) string {
	if name, ok := errorCodeNames[code]; ok {
		return fmt.Sprintf("%d (%s)", code, name)
	}

	return fmt.Sprintf("%d", code)
}

// expectResult checks that a response is a result, not an error, and returns the result.
func (r *rpcResponse) expectResult(what string) (jsonField, error) {
	if r.isError {
		return jsonField{}, fmt.Errorf("Expected a result for %s, got an error with code %s and message %q", what, describeErrorCode(r.errorCode), r.errorMessage)
	}

	return r.result, nil
}

// expectError checks that a response is an error with the given code.
func (r *rpcResponse) expectError(code int64, what string) error {
	if !r.isError {
		return fmt.Errorf("Expected an error with code %s for %s, got a result: %s", describeErrorCode(code), what, shortJSON(r.result.value))
	}

	if r.errorCode != code {
		return fmt.Errorf("Expected an error with code %s for %s, got code %s", describeErrorCode(code), what, describeErrorCode(r.errorCode))
	}

	return nil
}

// finish closes the program's stdin, checks that it wrote nothing more, and, if requireExit is set, that it exited
// with code 0.
func (s *mcpSession) finish(requireExit bool) error {
	s.logger.Infof("Closing stdin")
	s.process.closeStdin()

	timeout := exitTimeout
	if !requireExit {
		timeout = 500 * time.Millisecond
	}

	exitCode, waitErr := s.process.waitForExit(timeout)

	if line, found := s.unreadLine(); found {
		s.logger.Infof("<- %s", truncate(line, 1000))
		return fmt.Errorf("Expected no more output after the last response, got %q\nHint: answer each request exactly once, never answer a notification, and write logs to stderr", truncate(line, 200))
	}

	if requireExit {
		if waitErr != nil {
			return fmt.Errorf("Expected your program to exit after stdin closed, but it was still running after %d seconds", int(exitTimeout.Seconds()))
		}

		if exitCode != 0 {
			return fmt.Errorf("Expected your program to exit with code 0 after stdin closed, got code %d", exitCode)
		}

		s.logger.Successf("Program exited with code 0")
	}

	s.process.kill()
	return nil
}

func (s *mcpSession) unreadLine() (string, bool) {
	select {
	case line, open := <-s.process.lines:
		return line.text, open
	default:
		if pending := s.process.pendingOutput(); pending != "" {
			return pending, true
		}

		return "", false
	}
}
