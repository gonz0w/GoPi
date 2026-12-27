package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

type AgentOutputRequest struct {
	CheckReport json.RawMessage
	Name        string
	Schema      map[string]any
	Repair      bool
}

type agentOutputKey struct{}

func WithAgentOutput(ctx context.Context, request AgentOutputRequest) context.Context {
	return context.WithValue(ctx, agentOutputKey{}, request)
}

func AgentOutputFromContext(ctx context.Context) (AgentOutputRequest, bool) {
	request, ok := ctx.Value(agentOutputKey{}).(AgentOutputRequest)
	return request, ok
}

func parseStructuredOutput(text string, schema map[string]any) (State, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("response is empty")
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("response is not one JSON value: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("response contains more than one JSON value")
		}
		return nil, fmt.Errorf("response contains invalid trailing content: %w", err)
	}
	if err := validateSchema("$", value, schema); err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("response root must be an object")
	}
	return State(object), nil
}

func repairOutputPrompt(original, invalid string, validationErr error) string {
	const maxInvalidOutput = 16 << 10
	if len(invalid) > maxInvalidOutput {
		invalid = invalid[:maxInvalidOutput] + "\n[truncated]"
	}
	return original + "\n\nYour previous response did not satisfy the required JSON schema. " +
		"Do not repeat the work or call tools. Return only a corrected JSON object.\n\n" +
		"Validation error: " + validationErr.Error() + "\n\nInvalid response:\n" + invalid
}

func validateSchema(path string, value any, schema map[string]any) error {
	if expected, ok := schema["type"].(string); ok && !matchesJSONType(expected, value) {
		return fmt.Errorf("%s must be %s", path, expected)
	}
	if enum, ok := asSlice(schema["enum"]); ok {
		matched := false
		for _, candidate := range enum {
			if reflect.DeepEqual(candidate, value) || fmt.Sprint(candidate) == fmt.Sprint(value) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s is not an allowed value", path)
		}
	}
	switch typed := value.(type) {
	case map[string]any:
		properties, _ := schema["properties"].(map[string]any)
		if required, ok := asSlice(schema["required"]); ok {
			for _, item := range required {
				name := fmt.Sprint(item)
				if _, exists := typed[name]; !exists {
					return fmt.Errorf("%s.%s is required", path, name)
				}
			}
		}
		allowAdditional, _ := schema["additionalProperties"].(bool)
		for name, child := range typed {
			raw, known := properties[name]
			if !known {
				if !allowAdditional {
					return fmt.Errorf("%s.%s is not allowed", path, name)
				}
				continue
			}
			childSchema, ok := raw.(map[string]any)
			if ok {
				if err := validateSchema(path+"."+name, child, childSchema); err != nil {
					return err
				}
			}
		}
	case []any:
		if minimum, ok := asInt(schema["minItems"]); ok && len(typed) < minimum {
			return fmt.Errorf("%s must contain at least %d items", path, minimum)
		}
		if itemSchema, ok := schema["items"].(map[string]any); ok {
			for index, child := range typed {
				if err := validateSchema(fmt.Sprintf("%s[%d]", path, index), child, itemSchema); err != nil {
					return err
				}
			}
		}
	case string:
		if minimum, ok := asInt(schema["minLength"]); ok && len(typed) < minimum {
			return fmt.Errorf("%s must contain at least %d characters", path, minimum)
		}
	}
	return nil
}

func matchesJSONType(expected string, value any) bool {
	switch expected {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "integer":
		number, ok := value.(json.Number)
		if !ok {
			return false
		}
		_, err := number.Int64()
		return err == nil
	case "number":
		_, ok := value.(json.Number)
		return ok
	case "null":
		return value == nil
	default:
		return true
	}
}

func asSlice(value any) ([]any, bool) {
	switch typed := value.(type) {
	case []any:
		return typed, true
	case []string:
		out := make([]any, len(typed))
		for index := range typed {
			out[index] = typed[index]
		}
		return out, true
	default:
		return nil, false
	}
}

func asInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), typed == float64(int(typed))
	default:
		return 0, false
	}
}
