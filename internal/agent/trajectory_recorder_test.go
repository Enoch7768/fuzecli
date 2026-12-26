package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/provider"
)

func TestTrajectoryRecorderRedactsAndPersistsProtocolEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trajectories.jsonl")
	recorder := &TrajectoryRecorder{
		path: path, runtimeCommit: "test-commit", registrySHA: "test-registry",
	}
	record := recorder.Begin([]provider.Message{
		{Role: "system", Content: "private system prompt"},
		{Role: "user", Content: "build this app with api_key=sk-abcdefghijklmnop"},
	})
	if len(record.Conversation) != 1 {
		t.Fatalf("system prompt should not be recorded; got %d messages", len(record.Conversation))
	}
	if strings.Contains(record.UserRequest, "sk-abcdefghijklmnop") || !strings.Contains(record.UserRequest, "[REDACTED]") {
		t.Fatalf("user request secret was not redacted: %q", record.UserRequest)
	}

	call := ToolCall{
		ID: "call_1", Name: "workspace.read_file",
		Arguments: json.RawMessage(`{"path":"README.md","access_token":"private-token-value"}`),
	}
	recorder.RecordToolCall(record, call, 1)
	result := ToolResult{
		ProtocolVersion: ToolProtocolVersion, ToolCallID: "call_1",
		Name: "workspace.read_file", Status: ToolResultSuccess,
		Result: json.RawMessage(`{"content":"Bearer abcdefghijklmnop","ok":true}`),
	}
	recorder.RecordToolResult(record, result, 1)
	recorder.RecordToolResultEnvelope(record, `{"protocol_version":"fuze-agent-v1","type":"tool_result","results":[{"id":"call_1","name":"workspace.read_file","status":"ok","result":{"credential":"top-secret-value","ok":true}}]}`)
	recorder.RecordModelResponse(record, AgentResponse{
		ProtocolVersion: ToolProtocolVersion, Type: AgentResponseFinal, Response: "Done.",
	}, 2)
	if err := recorder.Finish(record, RunResult{Response: "Done.", Steps: 2, ToolCalls: 1}, nil); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &saved); err != nil {
		t.Fatalf("invalid JSONL record: %v", err)
	}
	encoded := string(raw)
	for _, secret := range []string{"private-token-value", "abcdefghijklmnop", "top-secret-value"} {
		if strings.Contains(encoded, secret) {
			t.Fatalf("trajectory leaked secret %q: %s", secret, encoded)
		}
	}
	if !strings.Contains(encoded, "runtime_capture") || !strings.Contains(encoded, "test-registry") {
		t.Fatalf("missing runtime provenance: %s", encoded)
	}
	if record.Outcome.Status != "completed" || len(record.Execution.ToolCalls) != 1 || len(record.Execution.ToolResults) != 1 {
		t.Fatalf("incomplete execution evidence: %+v", record)
	}
	if record.Execution.ToolResults[0].Status != "ok" {
		t.Fatalf("expected model-facing ok status, got %q", record.Execution.ToolResults[0].Status)
	}
}

func TestTrajectoryRecorderDisabledWithoutExplicitOptIn(t *testing.T) {
	t.Setenv("FUZECLI_TRAJECTORY_DIR", "")
	t.Setenv("FUZECLI_RUNTIME_COMMIT", "commit")
	t.Setenv("FUZECLI_REGISTRY_SHA", "registry")
	if got := NewTrajectoryRecorderFromEnv(); got != nil {
		t.Fatal("recorder must be disabled when trajectory directory is not configured")
	}
	t.Setenv("FUZECLI_TRAJECTORY_DIR", t.TempDir())
	t.Setenv("FUZECLI_RUNTIME_COMMIT", "")
	if got := NewTrajectoryRecorderFromEnv(); got != nil {
		t.Fatal("recorder must be disabled when runtime provenance is missing")
	}
}

func TestTrajectoryRecorderClassifiesApprovalBlock(t *testing.T) {
	recorder := &TrajectoryRecorder{
		path: filepath.Join(t.TempDir(), "trajectories.jsonl"),
		runtimeCommit: "commit", registrySHA: "registry",
	}
	record := recorder.Begin([]provider.Message{{Role: "user", Content: "change a protected file"}})
	err := context.Canceled
	_ = err
	if finishErr := recorder.Finish(record, RunResult{}, &approvalBlockedError{}); finishErr != nil {
		t.Fatal(finishErr)
	}
	if record.Outcome.Status != "blocked" || record.Execution.ApprovalState != "denied" {
		t.Fatalf("approval block misclassified: outcome=%q approval=%q", record.Outcome.Status, record.Execution.ApprovalState)
	}
}

type approvalBlockedError struct{}

func (*approvalBlockedError) Error() string {
	return "tool approval required: tool authorization denied: explicit approval required"
}


func TestRunnerRecordsRealToolExecution(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trajectories.jsonl")
	recorder := &TrajectoryRecorder{path: path, runtimeCommit: "commit-sha", registrySHA: "registry-sha"}
	sender := &scriptedSender{responses: []string{
		`{"protocol_version":"fuze-agent-v1","type":"tool_call","tool_calls":[{"id":"call_real_1","name":"workspace.read_file","arguments":{"path":"README.md"}}]}`,
		`{"protocol_version":"fuze-agent-v1","type":"final","response":"I inspected README.md."}`,
	}}
	registry := NewToolRegistry()
	if err := registry.Register(testToolDefinition("workspace.read_file"), func(_ context.Context, args json.RawMessage) (any, error) {
		var input struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(args, &input); err != nil {
			return nil, err
		}
		return map[string]any{"path": input.Path, "content": "actual read result"}, nil
	}); err != nil {
		t.Fatal(err)
	}

	runner := Runner{Sender: sender, Tools: registry, MaxSteps: 3, Recorder: recorder}
	result, err := runner.Run(context.Background(), "test-provider", []provider.Message{
		{Role: "user", Content: "Please inspect the README."},
	}, provider.RequestOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.ToolCalls != 1 || result.Response != "I inspected README.md." {
		t.Fatalf("unexpected run result: %+v", result)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Conversation []trajectoryMessage `json:"conversation"`
		Execution struct {
			ToolCalls []trajectoryToolCall `json:"tool_calls"`
			ToolResults []trajectoryToolResult `json:"tool_results"`
		} `json:"execution"`
		Outcome struct {
			Status string `json:"status"`
			ToolCalls int `json:"tool_calls"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &saved); err != nil {
		t.Fatalf("decode trajectory: %v", err)
	}
	if len(saved.Execution.ToolCalls) != 1 || len(saved.Execution.ToolResults) != 1 {
		t.Fatalf("runtime tool evidence missing: %+v", saved.Execution)
	}
	if saved.Execution.ToolCalls[0].ID != "call_real_1" || saved.Execution.ToolResults[0].Status != "ok" {
		t.Fatalf("tool call/result linkage is invalid: %+v", saved.Execution)
	}
	if saved.Outcome.Status != "completed" || saved.Outcome.ToolCalls != 1 {
		t.Fatalf("wrong terminal outcome: %+v", saved.Outcome)
	}
	foundEnvelope := false
	for _, message := range saved.Conversation {
		if message.Role == "user" && strings.Contains(message.Content, `"type":"tool_result"`) {
			foundEnvelope = true
		}
	}
	if !foundEnvelope {
		t.Fatal("conversation is missing the actual fuze-agent-v1 tool_result envelope")
	}
}
