package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/security"
)

func TestFuzeCLIToolRegistryWiresAllDefinitions(t *testing.T) {
	root:=t.TempDir()
	if err:=os.WriteFile(filepath.Join(root,"hello.txt"),[]byte("hello FuzeCLI\nsecond line\n"),0600);err!=nil{t.Fatal(err)}
	registry,err:=NewFuzeCLIToolRegistry(ToolRuntime{Root:root})
	if err!=nil{t.Fatal(err)}
	if got:=len(registry.Definitions());got!=91{t.Fatalf("registered %d tools, want 91 across all tool tiers",got)}
	read:=registry.Execute(context.Background(),ToolCall{ID:"read-1",Name:"workspace.read_file",Arguments:json.RawMessage(`{"path":"hello.txt","start_line":2}`)},nil)
	if read.Status!=ToolResultSuccess{t.Fatalf("read failed: %s",read.Error)}
	if !strings.Contains(string(read.Result), "second line"){t.Fatalf("read result missing requested line: %s",read.Result)}
	list:=registry.Execute(context.Background(),ToolCall{ID:"list-1",Name:"workspace.list_files",Arguments:json.RawMessage(`{}`)},nil)
	if list.Status!=ToolResultSuccess||!strings.Contains(string(list.Result),"hello.txt"){t.Fatalf("list failed: %#v",list)}
}

func TestFuzeCLIToolRegistryRequiresApprovalForMutations(t *testing.T) {
	root:=t.TempDir()
	registry,err:=NewFuzeCLIToolRegistry(ToolRuntime{Root:root})
	if err!=nil{t.Fatal(err)}
	call:=ToolCall{ID:"edit-1",Name:"workspace.apply_edits",Arguments:json.RawMessage(`{"files":[{"path":"new.txt","action":"create","content":"safe"}],"verify":false}`)}
	denied:=registry.Execute(context.Background(),call,nil)
	if denied.Status!=ToolResultError||!strings.Contains(denied.Error,"approval"){t.Fatalf("mutation without approval was not denied: %#v",denied)}
	allowed:=registry.Execute(context.Background(),call,func(context.Context,ToolDefinition,json.RawMessage)error{return nil})
	if allowed.Status!=ToolResultSuccess{t.Fatalf("approved edit failed: %s",allowed.Error)}
	data,err:=os.ReadFile(filepath.Join(root,"new.txt"));if err!=nil{t.Fatal(err)}
	if string(data)!="safe"{t.Fatalf("unexpected written content %q",data)}
}

func TestFuzeCLIToolRegistryRejectsTraversalAndInternalPaths(t *testing.T) {
	root:=t.TempDir()
	registry,err:=NewFuzeCLIToolRegistry(ToolRuntime{Root:root});if err!=nil{t.Fatal(err)}
	for _,path:=range []string{"../outside.txt",".aicli/session.db",".git/config"} {
		call:=ToolCall{ID:"read-bad",Name:"workspace.read_file",Arguments:json.RawMessage(`{"path":`+jsonString(path)+`}`)}
		got:=registry.Execute(context.Background(),call,nil)
		if got.Status!=ToolResultError{t.Errorf("protected path %q was not rejected: %#v",path,got)}
	}
}


func TestDeleteRequiresExactAuthorizedToolCall(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "dist.txt")
	if err := os.WriteFile(target, []byte("generated output"), 0600); err != nil { t.Fatal(err) }
	registry, err := NewFuzeCLIToolRegistry(ToolRuntime{Root: root})
	if err != nil { t.Fatal(err) }
	call := ToolCall{ID: "delete-1", Name: "workspace.apply_edits", Arguments: json.RawMessage(`{"files":[{"path":"dist.txt","action":"delete"}],"verify":false}`)}
	denied := registry.Execute(context.Background(), call, nil)
	if denied.Status != ToolResultError { t.Fatalf("delete without approval unexpectedly succeeded: %#v", denied) }
	if _, err := os.Stat(target); err != nil { t.Fatalf("file was removed without approval: %v", err) }
	approved := registry.Execute(context.Background(), call, func(context.Context, ToolDefinition, json.RawMessage) error { return nil })
	if approved.Status != ToolResultSuccess { t.Fatalf("approved delete failed: %s", approved.Error) }
	if _, err := os.Stat(target); !os.IsNotExist(err) { t.Fatalf("approved delete did not remove file, stat err=%v", err) }
}

func TestAgentToolCapabilitiesEnableAllThreeTierPrerequisites(t *testing.T) {
	capabilities := AgentToolCapabilities()
	for _, capability := range []security.Capability{security.ReadWorkspace, security.WriteWorkspace, security.RunTests, security.RunBuild, security.RunGit, security.NetworkAccess, security.InstallDependency} {
		if !capabilities.Allows(capability) {
			t.Errorf("agent tool capability %q should be enabled", capability)
		}
	}
	if capabilities.Allows(security.DeleteFile) {
		t.Fatal("delete capability must remain request-scoped and require explicit path approval")
	}
}


func TestCheckpointRejectsEmptyTaskID(t *testing.T) {
	_, err := (ToolRuntime{Root: t.TempDir()}).checkpoint(map[string]any{"task_id": ""})
	if err == nil || !strings.Contains(err.Error(), "non-empty") {
		t.Fatalf("empty checkpoint task ID should be rejected, got %v", err)
	}
}

func TestCheckpointDoesNotFollowPredictableTemporarySymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks may require elevated privileges on Windows")
	}
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("keep-secret"), 0600); err != nil { t.Fatal(err) }
	dir := filepath.Join(root, ".aicli", "checkpoints")
	if err := os.MkdirAll(dir, 0700); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(dir, "task-1.json.tmp")); err != nil { t.Skipf("symlink unavailable: %v", err) }
	result, err := (ToolRuntime{Root: root}).checkpoint(map[string]any{"task_id":"task-1", "summary":"safe checkpoint"})
	if err != nil { t.Fatal(err) }
	if result == nil { t.Fatal("expected checkpoint result") }
	data, err := os.ReadFile(outside)
	if err != nil { t.Fatal(err) }
	if string(data) != "keep-secret" { t.Fatalf("outside symlink target changed: %q", data) }
	data, err = os.ReadFile(filepath.Join(dir, "task-1.json"))
	if err != nil { t.Fatal(err) }
	if !strings.Contains(string(data), "safe checkpoint") { t.Fatalf("checkpoint content missing: %s", data) }
}
