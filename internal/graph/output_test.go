package graph

import (
	"context"
	"strings"
	"testing"
)

func TestStructuredAgentOutputRepairsWithoutTools(t *testing.T) {
	graph, err := Parse([]byte(`
name: structured
nodes:
  plan:
    type: agent
    agent: planner
    prompt: plan
    output:
      name: phase_plan
      repair_attempts: 1
      schema:
        type: object
        additionalProperties: false
        required: [phase_input]
        properties:
          phase_input:
            type: object
            additionalProperties: false
            required: [title]
            properties:
              title:
                type: string
                minLength: 1
edges:
  - from: START
    to: plan
  - from: plan
    to: END
`))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	executor := &Executor{Agents: func(ctx context.Context, _, prompt string) (string, error) {
		calls++
		request, ok := AgentOutputFromContext(ctx)
		if string(request.CheckReport) != `{"all_pass":true}` || strings.Contains(prompt, "all_pass") {
			t.Fatal("report must travel separately from prompt")
		}
		if !ok || request.Name != "phase_plan" {
			t.Fatalf("output request = %+v, present=%t", request, ok)
		}
		if calls == 1 {
			if request.Repair {
				t.Fatal("initial request marked as repair")
			}
			return `commentary {"phase_input":{"title":"ready"}}`, nil
		}
		if !request.Repair || !strings.Contains(prompt, "Do not repeat the work or call tools") {
			t.Fatalf("repair request = %+v, prompt=%q", request, prompt)
		}
		return `{"phase_input":{"title":"ready"}}`, nil
	}}
	state, err := executor.Run(context.Background(), graph, State{"check_report": map[string]bool{"all_pass": true}}, "run", "session", "")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || state.Get("phase_input.title") != "ready" {
		t.Fatalf("calls=%d state=%+v", calls, state)
	}
}

func TestStructuredAgentOutputRejectsUnknownFields(t *testing.T) {
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           map[string]any{"result": map[string]any{"type": "string"}},
		"required":             []any{"result"},
	}
	if _, err := parseStructuredOutput(`{"result":"ok","extra":true}`, schema); err == nil {
		t.Fatal("expected unknown field error")
	}
}

func TestStructuredAgentOutputRejectsTrailingContent(t *testing.T) {
	schema := map[string]any{"type": "object", "additionalProperties": true}
	for _, text := range []string{`{"result":"ok"} trailing`, `{"result":"ok"} {"second":true}`} {
		if _, err := parseStructuredOutput(text, schema); err == nil {
			t.Fatalf("expected trailing content error for %q", text)
		}
	}
}

func TestOutputSpecRequiresSchema(t *testing.T) {
	_, err := Parse([]byte(`
name: invalid-output
nodes:
  agent:
    type: agent
    agent: worker
    output:
      name: result
edges:
  - from: START
    to: agent
  - from: agent
    to: END
`))
	if err == nil {
		t.Fatal("expected output schema validation error")
	}
}
