package api

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/agent"
)

func TestCollectAppliedWorkspaceFilesKeepsPartialSuccess(t *testing.T) {
	results:=[]agent.ToolResult{
		{
			ProtocolVersion:agent.ToolProtocolVersion,
			ToolCallID:"apply-1",
			Name:"workspace.apply_edits",
			Status:agent.ToolResultSuccess,
			Result:json.RawMessage(`{"applied":true,"changed":["src/main.go","README.md"]}`),
		},
		{
			ProtocolVersion:agent.ToolProtocolVersion,
			ToolCallID:"apply-2",
			Name:"workspace.apply_edits",
			Status:agent.ToolResultSuccess,
			Result:json.RawMessage(`{"applied":true,"changed":["src/main.go","go.mod"]}`),
		},
		{
			ProtocolVersion:agent.ToolProtocolVersion,
			ToolCallID:"apply-3",
			Name:"workspace.apply_edits",
			Status:agent.ToolResultError,
			Error:"verification failed",
		},
	}
	got:=collectAppliedWorkspaceFiles(results)
	want:=[]string{"src/main.go","README.md","go.mod"}
	if !reflect.DeepEqual(got,want) {t.Fatalf("changed files = %#v, want %#v",got,want)}
}
