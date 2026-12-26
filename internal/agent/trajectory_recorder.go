package agent

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Enoch7768/fuzecli/internal/provider"
)

const (
	trajectorySchemaVersion = "1.0"
	maxTrajectoryRecordBytes = 2 << 20
	maxTrajectoryFileBytes = 100 << 20
)

var (
	trajectorySecretAssignment = regexp.MustCompile(`(?i)((?:api[_-]?key|access[_-]?token|refresh[_-]?token|client[_-]?secret|password|passwd|authorization)\s*[:=]\s*["']?)[^"\s,;}]+`)
	trajectoryBearerSecret = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
	trajectoryTokenSecret = regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_-]{12,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|xox[baprs]-[A-Za-z0-9-]{10,})\b`)
)

var trajectoryAppendMu sync.Mutex

type TrajectoryRecorder struct {
	path          string
	runtimeCommit string
	registrySHA   string
	repo          string
}

type trajectoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type trajectoryToolCall struct {
	ProtocolVersion string          `json:"protocol_version"`
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Arguments       json.RawMessage `json:"arguments"`
	Step            int             `json:"step,omitempty"`
}

type trajectoryToolResult struct {
	ProtocolVersion string          `json:"protocol_version"`
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Status          string          `json:"status"`
	Result          json.RawMessage `json:"result,omitempty"`
	Error           string          `json:"error,omitempty"`
	Step            int             `json:"step,omitempty"`
}

type trajectoryEvent struct {
	Phase     string `json:"phase,omitempty"`
	Message   string `json:"message,omitempty"`
	Step      int    `json:"step,omitempty"`
	ToolCalls int    `json:"tool_calls,omitempty"`
}

type trajectoryRecord struct {
	TrajectoryID  string `json:"trajectory_id"`
	SchemaVersion string `json:"schema_version"`
	UserRequest   string `json:"user_request"`
	Task          map[string]any `json:"task"`
	Conversation  []trajectoryMessage `json:"conversation"`

	Execution struct {
		ToolCalls   []trajectoryToolCall   `json:"tool_calls"`
		ToolResults []trajectoryToolResult `json:"tool_results"`
		Events      []trajectoryEvent      `json:"events"`
		ApprovalState string               `json:"approval_state"`
	} `json:"execution"`

	Artifacts    []any          `json:"artifacts"`
	Verification map[string]any `json:"verification"`
	Recovery     map[string]any `json:"recovery"`

	Outcome struct {
		Status    string `json:"status"`
		Error     string `json:"error,omitempty"`
		Steps     int    `json:"steps"`
		ToolCalls int    `json:"tool_calls"`
	} `json:"outcome"`

	Provenance struct {
		CaptureSource   string `json:"capture_source"`
		ProtocolVersion string `json:"protocol_version"`
		RuntimeCommit   string `json:"runtime_commit"`
		RegistrySHA     string `json:"registry_sha"`
		Repo            string `json:"repo,omitempty"`
		CapturedAt      string `json:"captured_at"`
	} `json:"provenance"`
}

// NewTrajectoryRecorderFromEnv returns nil unless recording is explicitly
// enabled and both provenance fingerprints are supplied.
func NewTrajectoryRecorderFromEnv() *TrajectoryRecorder {
	dir := strings.TrimSpace(os.Getenv("FUZECLI_TRAJECTORY_DIR"))
	if dir == "" {
		return nil
	}
	commit := strings.TrimSpace(os.Getenv("FUZECLI_RUNTIME_COMMIT"))
	registrySHA := strings.TrimSpace(os.Getenv("FUZECLI_REGISTRY_SHA"))
	if commit == "" || registrySHA == "" {
		return nil
	}
	return &TrajectoryRecorder{
		path:          filepath.Join(dir, "trajectories.jsonl"),
		runtimeCommit: commit,
		registrySHA:   registrySHA,
		repo:          strings.TrimSpace(os.Getenv("FUZECLI_REPO")),
	}
}

func newTrajectoryID() string {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return fmt.Sprintf("run-%d", time.Now().UTC().UnixNano())
	}
	return hex.EncodeToString(id[:])
}

func redactTrajectoryContent(value string) string {
	raw := json.RawMessage([]byte(value))
	if json.Valid(raw) {
		if clean := redactTrajectoryJSON(raw); len(clean) > 0 {
			return string(clean)
		}
	}
	return redactTrajectoryText(value)
}

func redactTrajectoryText(value string) string {
	value = trajectorySecretAssignment.ReplaceAllString(value, "${1}[REDACTED]")
	value = trajectoryBearerSecret.ReplaceAllString(value, "Bearer [REDACTED]")
	value = trajectoryTokenSecret.ReplaceAllString(value, "[REDACTED_TOKEN]")
	return value
}

func redactTrajectoryJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return json.RawMessage(`" [UNPARSEABLE_REDACTED] "`)
	}
	var redact func(any) any
	redact = func(input any) any {
		switch typed := input.(type) {
		case map[string]any:
			output := make(map[string]any, len(typed))
			for key, child := range typed {
				lower := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
				if strings.Contains(lower, "password") ||
					strings.Contains(lower, "secret") ||
					strings.Contains(lower, "token") ||
					strings.Contains(lower, "api_key") ||
					strings.Contains(lower, "apikey") ||
					strings.Contains(lower, "authorization") ||
					strings.Contains(lower, "credential") ||
					strings.Contains(lower, "cookie") ||
					strings.Contains(lower, "private_key") {
					output[key] = "[REDACTED]"
				} else {
					output[key] = redact(child)
				}
			}
			return output
		case []any:
			output := make([]any, len(typed))
			for i, child := range typed {
				output[i] = redact(child)
			}
			return output
		case string:
			return redactTrajectoryText(typed)
		default:
			return input
		}
	}
	clean, err := json.Marshal(redact(value))
	if err != nil {
		return nil
	}
	return clean
}

func (r *TrajectoryRecorder) Begin(messages []provider.Message) *trajectoryRecord {
	if r == nil {
		return nil
	}
	record := &trajectoryRecord{
		TrajectoryID:  newTrajectoryID(),
		SchemaVersion: trajectorySchemaVersion,
		Task:          map[string]any{"kind": "fuzecli_agent_run"},
		Conversation:  make([]trajectoryMessage, 0, len(messages)+4),
		Artifacts:     []any{},
		Verification:  map[string]any{},
		Recovery:      map[string]any{},
	}
	record.Execution.ToolCalls = []trajectoryToolCall{}
	record.Execution.ToolResults = []trajectoryToolResult{}
	record.Execution.Events = []trajectoryEvent{}
	record.Execution.ApprovalState = "not_required"
	record.Provenance.CaptureSource = "runtime_capture"
	record.Provenance.ProtocolVersion = ToolProtocolVersion
	record.Provenance.RuntimeCommit = r.runtimeCommit
	record.Provenance.RegistrySHA = r.registrySHA
	record.Provenance.Repo = r.repo
	record.Provenance.CapturedAt = time.Now().UTC().Format(time.RFC3339Nano)

	// System prompts are intentionally excluded. They can contain private
	// workspace context and are not necessary to learn user-to-agent behavior.
	for _, message := range messages {
		if message.Role != "user" && message.Role != "assistant" {
			continue
		}
		clean := trajectoryMessage{Role: message.Role, Content: redactTrajectoryContent(message.Content)}
		record.Conversation = append(record.Conversation, clean)
		if message.Role == "user" {
			record.UserRequest = clean.Content
		}
	}
	return record
}

func (r *TrajectoryRecorder) AddEvent(record *trajectoryRecord, event AgentEvent) {
	if r == nil || record == nil {
		return
	}
	record.Execution.Events = append(record.Execution.Events, trajectoryEvent{
		Phase: event.Phase, Message: redactTrajectoryText(event.Message),
		Step: event.Step, ToolCalls: event.ToolCalls,
	})
}

func (r *TrajectoryRecorder) RecordModelResponse(record *trajectoryRecord, response AgentResponse, step int) {
	if r == nil || record == nil {
		return
	}
	// Only validated protocol envelopes are stored. Malformed model output and
	// free-form intermediate reasoning are deliberately not captured.
	encoded, err := json.Marshal(response)
	if err != nil {
		return
	}
	if response.Type == AgentResponseFinal {
		record.Conversation = append(record.Conversation, trajectoryMessage{
			Role: "assistant", Content: redactTrajectoryContent(response.Response),
		})
	} else {
		clean := redactTrajectoryJSON(encoded)
		record.Conversation = append(record.Conversation, trajectoryMessage{
			Role: "assistant", Content: string(clean),
		})
	}
	record.Execution.Events = append(record.Execution.Events, trajectoryEvent{
		Phase: "model_response", Message: "Validated model protocol response", Step: step,
	})
}

func (r *TrajectoryRecorder) RecordToolCall(record *trajectoryRecord, call ToolCall, step int) {
	if r == nil || record == nil {
		return
	}
	record.Execution.ToolCalls = append(record.Execution.ToolCalls, trajectoryToolCall{
		ProtocolVersion: ToolProtocolVersion,
		ID: call.ID, Name: call.Name,
		Arguments: redactTrajectoryJSON(call.Arguments), Step: step,
	})
}

func (r *TrajectoryRecorder) RecordToolResult(record *trajectoryRecord, result ToolResult, step int) {
	if r == nil || record == nil {
		return
	}
	status := "error"
	if result.Status == ToolResultSuccess {
		status = "ok"
	}
	record.Execution.ToolResults = append(record.Execution.ToolResults, trajectoryToolResult{
		ProtocolVersion: ToolProtocolVersion,
		ID: result.ToolCallID, Name: result.Name, Status: status,
		Result: redactTrajectoryJSON(result.Result),
		Error: redactTrajectoryText(result.Error), Step: step,
	})
	if strings.HasPrefix(result.Error, "tool authorization denied:") {
		record.Execution.ApprovalState = "denied"
	}
}

func (r *TrajectoryRecorder) RecordToolResultEnvelope(record *trajectoryRecord, envelope string) {
	if r == nil || record == nil {
		return
	}
	clean := redactTrajectoryJSON(json.RawMessage([]byte(envelope)))
	if len(clean) == 0 {
		record.Conversation = append(record.Conversation, trajectoryMessage{
			Role: "user", Content: redactTrajectoryText(envelope),
		})
		return
	}
	record.Conversation = append(record.Conversation, trajectoryMessage{
		Role: "user", Content: string(clean),
	})
}

func (r *TrajectoryRecorder) Finish(record *trajectoryRecord, result RunResult, runErr error) error {
	if r == nil || record == nil {
		return nil
	}
	record.Outcome.Steps = result.Steps
	record.Outcome.ToolCalls = result.ToolCalls
	switch {
	case runErr == nil:
		record.Outcome.Status = "completed"
		if record.Execution.ApprovalState != "denied" {
			record.Execution.ApprovalState = "approved_or_not_required"
		}
		// The validated final response was already captured by RecordModelResponse.
	case errors.Is(runErr, context.Canceled):
		record.Outcome.Status = "cancelled"
		record.Outcome.Error = redactTrajectoryText(runErr.Error())
	case errors.Is(runErr, context.DeadlineExceeded):
		record.Outcome.Status = "interrupted"
		record.Outcome.Error = redactTrajectoryText(runErr.Error())
	case strings.Contains(strings.ToLower(runErr.Error()), "tool approval required") ||
		strings.HasPrefix(strings.ToLower(runErr.Error()), "tool authorization denied:"):
		record.Outcome.Status = "blocked"
		record.Outcome.Error = redactTrajectoryText(runErr.Error())
		record.Execution.ApprovalState = "denied"
	default:
		record.Outcome.Status = "failed"
		record.Outcome.Error = redactTrajectoryText(runErr.Error())
	}
	return r.Append(record)
}

func (r *TrajectoryRecorder) Append(record *trajectoryRecord) error {
	if r == nil || record == nil {
		return nil
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode trajectory: %w", err)
	}
	if len(encoded) > maxTrajectoryRecordBytes {
		return fmt.Errorf("trajectory exceeds %d-byte record limit", maxTrajectoryRecordBytes)
	}

	trajectoryAppendMu.Lock()
	defer trajectoryAppendMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(r.path), 0700); err != nil {
		return err
	}
	info, err := os.Stat(r.path)
	if err == nil && info.Size()+int64(len(encoded)+1) > maxTrajectoryFileBytes {
		return fmt.Errorf("trajectory file reached %d-byte limit", maxTrajectoryFileBytes)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	file, err := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	defer file.Close()

	writer := bufio.NewWriter(file)
	if _, err := writer.Write(append(encoded, '\n')); err != nil {
		return err
	}
	return writer.Flush()
}
