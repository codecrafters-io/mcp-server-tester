package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// decodeJSON parses exactly one JSON value. Numbers are kept as json.Number so that IDs and other integers
// round-trip exactly.
func decodeJSON(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}

	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("found more data after the first JSON value")
	}

	return value, nil
}

// mustDecodeJSON is for values the tester builds itself.
func mustDecodeJSON(text string) any {
	value, err := decodeJSON(text)
	if err != nil {
		panic(fmt.Sprintf("tester bug: invalid JSON %q: %v", text, err))
	}

	return value
}

// compactJSON renders a value as compact JSON, with object keys sorted.
func compactJSON(value any) string {
	buffer := &bytes.Buffer{}
	encoder := json.NewEncoder(buffer)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(value); err != nil {
		return fmt.Sprintf("%v", value)
	}

	return strings.TrimSuffix(buffer.String(), "\n")
}

// shortJSON is compactJSON, truncated for use in error messages.
func shortJSON(value any) string {
	return truncate(compactJSON(value), 300)
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}

	return text[:limit] + fmt.Sprintf("... (%d more bytes)", len(text)-limit)
}

func jsonTypeName(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case json.Number, float64, int:
		return "a number"
	case string:
		return "a string"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	default:
		return fmt.Sprintf("%T", value)
	}
}

// firstJSONDifference compares two decoded JSON values and describes the first place they differ, or returns ""
// if they're equal. Numbers are compared by value, so 1 and 1.0 are equal.
func firstJSONDifference(path string, expected any, actual any) string {
	switch expectedValue := expected.(type) {
	case map[string]any:
		actualValue, ok := actual.(map[string]any)
		if !ok {
			return fmt.Sprintf("%s: expected an object, got %s: %s", path, jsonTypeName(actual), shortJSON(actual))
		}

		for _, key := range sortedKeys(expectedValue) {
			actualField, present := actualValue[key]
			if !present {
				return fmt.Sprintf("%s.%s: expected %s, but it's missing", path, key, shortJSON(expectedValue[key]))
			}

			if difference := firstJSONDifference(path+"."+key, expectedValue[key], actualField); difference != "" {
				return difference
			}
		}

		for _, key := range sortedKeys(actualValue) {
			if _, present := expectedValue[key]; !present {
				return fmt.Sprintf("%s.%s: expected no such key, got %s", path, key, shortJSON(actualValue[key]))
			}
		}

		return ""
	case []any:
		actualValue, ok := actual.([]any)
		if !ok {
			return fmt.Sprintf("%s: expected an array, got %s: %s", path, jsonTypeName(actual), shortJSON(actual))
		}

		for index := range expectedValue {
			itemPath := fmt.Sprintf("%s[%d]", path, index)
			if index >= len(actualValue) {
				return fmt.Sprintf("%s: expected %s, but the array has only %d item(s)", itemPath, shortJSON(expectedValue[index]), len(actualValue))
			}

			if difference := firstJSONDifference(itemPath, expectedValue[index], actualValue[index]); difference != "" {
				return difference
			}
		}

		if len(actualValue) > len(expectedValue) {
			return fmt.Sprintf("%s[%d]: expected the array to end, got %s", path, len(expectedValue), shortJSON(actualValue[len(expectedValue)]))
		}

		return ""
	case json.Number:
		actualValue, ok := actual.(json.Number)
		if !ok || !numbersEqual(expectedValue, actualValue) {
			return fmt.Sprintf("%s: expected %s, got %s", path, shortJSON(expected), shortJSON(actual))
		}

		return ""
	default:
		if expected != actual {
			return fmt.Sprintf("%s: expected %s, got %s", path, shortJSON(expected), shortJSON(actual))
		}

		return ""
	}
}

func numbersEqual(a json.Number, b json.Number) bool {
	if a == b {
		return true
	}

	aFloat, aErr := strconv.ParseFloat(string(a), 64)
	bFloat, bErr := strconv.ParseFloat(string(b), 64)

	return aErr == nil && bErr == nil && aFloat == bFloat
}

func sortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}

	sort.Strings(keys)
	return keys
}

// jsonField is a value inside a message, with the path that leads to it, so that every check can say where it
// looked.
type jsonField struct {
	path    string
	value   any
	present bool
}

func rootField(path string, value any) jsonField {
	return jsonField{path: path, value: value, present: true}
}

func (f jsonField) get(key string) jsonField {
	child := jsonField{path: f.path + "." + key}

	if object, ok := f.value.(map[string]any); ok {
		child.value, child.present = object[key]
	}

	return child
}

func (f jsonField) at(index int) jsonField {
	child := jsonField{path: fmt.Sprintf("%s[%d]", f.path, index)}

	if array, ok := f.value.([]any); ok && index < len(array) {
		child.value = array[index]
		child.present = true
	}

	return child
}

func (f jsonField) describe() string {
	if !f.present {
		return "nothing (it's missing)"
	}

	if _, isString := f.value.(string); isString {
		return fmt.Sprintf("a string: %s", shortJSON(f.value))
	}

	return fmt.Sprintf("%s: %s", jsonTypeName(f.value), shortJSON(f.value))
}

func (f jsonField) object() (map[string]any, error) {
	if object, ok := f.value.(map[string]any); ok && f.present {
		return object, nil
	}

	return nil, fmt.Errorf("Expected %s to be an object, got %s", f.path, f.describe())
}

func (f jsonField) array() ([]any, error) {
	if array, ok := f.value.([]any); ok && f.present {
		return array, nil
	}

	return nil, fmt.Errorf("Expected %s to be an array, got %s", f.path, f.describe())
}

func (f jsonField) string() (string, error) {
	if text, ok := f.value.(string); ok && f.present {
		return text, nil
	}

	return "", fmt.Errorf("Expected %s to be a string, got %s", f.path, f.describe())
}

// nonBlankString is for text that has to tell someone something.
func (f jsonField) nonBlankString() (string, error) {
	text, err := f.string()
	if err == nil && strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("Expected %s to say something, got %q", f.path, text)
	}

	return text, err
}

func (f jsonField) integer() (int64, error) {
	if number, ok := f.value.(json.Number); ok && f.present {
		if integer, err := number.Int64(); err == nil {
			return integer, nil
		}
	}

	return 0, fmt.Errorf("Expected %s to be an integer, got %s", f.path, f.describe())
}

func (f jsonField) equals(expected any) error {
	if !f.present {
		return fmt.Errorf("Expected %s to be %s, but it's missing", f.path, shortJSON(expected))
	}

	if difference := firstJSONDifference(f.path, expected, f.value); difference != "" {
		return fmt.Errorf("Expected %s to be %s, got %s\nFirst difference: %s", f.path, shortJSON(expected), shortJSON(f.value), difference)
	}

	return nil
}

// orderedObject marshals as a JSON object with its keys in the order given, so that the messages the tester logs
// read naturally ("jsonrpc", then "id", then "method").
type orderedObject []keyValue

type keyValue struct {
	key   string
	value any
}

func object(keysAndValues ...any) orderedObject {
	if len(keysAndValues)%2 != 0 {
		panic("tester bug: object() needs key-value pairs")
	}

	result := orderedObject{}
	for i := 0; i < len(keysAndValues); i += 2 {
		result = append(result, keyValue{key: keysAndValues[i].(string), value: keysAndValues[i+1]})
	}

	return result
}

func (o orderedObject) MarshalJSON() ([]byte, error) {
	buffer := &bytes.Buffer{}
	buffer.WriteByte('{')

	for index, pair := range o {
		if index > 0 {
			buffer.WriteByte(',')
		}

		key, err := json.Marshal(pair.key)
		if err != nil {
			return nil, err
		}

		value, err := marshalWithoutEscaping(pair.value)
		if err != nil {
			return nil, err
		}

		buffer.Write(key)
		buffer.WriteByte(':')
		buffer.Write(value)
	}

	buffer.WriteByte('}')
	return buffer.Bytes(), nil
}

func marshalWithoutEscaping(value any) ([]byte, error) {
	buffer := &bytes.Buffer{}
	encoder := json.NewEncoder(buffer)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(value); err != nil {
		return nil, err
	}

	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}
