package api

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/agent"
)

func TestToolDeletionPathsRequireExplicitPathApproval(t *testing.T) {
	raw := json.RawMessage(`{"files":[{"path":"dist/","action":"delete"},{"path":"src/app.go","action":"modify","content":"x"},{"path":"node_modules\\cache","action":"delete"}]}`)
	got := toolDeletionPaths("workspace.apply_edits", raw)
	want := []string{"dist", "node_modules/cache"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("toolDeletionPaths() = %#v, want %#v", got, want)
	}
	if got := toolDeletionPaths("workspace.read_file", raw); len(got) != 0 {
		t.Fatalf("read-only tool returned deletion targets: %#v", got)
	}
}

func TestCanonicalWorkspacePath(t *testing.T) {
	for input, want := range map[string]string{
		"dist/": "dist",
		"src\\app.go": "src/app.go",
		"./build/output": "build/output",
	} {
		if got := canonicalWorkspacePath(input); got != want {
			t.Errorf("canonicalWorkspacePath(%q) = %q, want %q", input, got, want)
		}
	}
}


func TestToolRequestContainsOnlyDeletes(t *testing.T) {
	if !toolRequestContainsOnlyDeletes(json.RawMessage(`{"files":[{"path":"dist","action":"delete"}]}`)) {
		t.Fatal("delete-only request was not recognized")
	}
	for _, raw := range []string{
		`{"files":[{"path":"dist","action":"delete"},{"path":"src/a.go","action":"modify","content":"x"}]}`,
		`{"files":[]}`,
		`not-json`,
	} {
		if toolRequestContainsOnlyDeletes(json.RawMessage(raw)) {
			t.Errorf("non-delete-only request accepted: %s", raw)
		}
	}
}

func TestToolApprovalKeyMatchesCanonicalArgumentsOnly(t *testing.T) {
	first, ok := toolApprovalKey("terminal.run", json.RawMessage(`{"executable":"go","args":["test","./..."]}`))
	if !ok { t.Fatal("valid tool arguments were rejected") }
	reordered, ok := toolApprovalKey("terminal.run", json.RawMessage(`{"args":["test","./..."],"executable":"go"}`))
	if !ok || first != reordered { t.Fatal("equivalent JSON objects should produce the same approval key") }
	changed, ok := toolApprovalKey("terminal.run", json.RawMessage(`{"executable":"go","args":["test","./internal/..."]}`))
	if !ok || first == changed { t.Fatal("changing a command argument must require a new approval") }
	otherTool, ok := toolApprovalKey("terminal.process", json.RawMessage(`{"executable":"go","args":["test","./..."]}`))
	if !ok || first == otherTool { t.Fatal("approval must be scoped to the exact tool name") }
}

func TestToolApprovalKeyRejectsInvalidArguments(t *testing.T) {
	for _, raw := range []string{"", "not-json", "[]", "null", `{"x":1} { "y":2 }`} {
		if _, ok := toolApprovalKey("terminal.run", json.RawMessage(raw)); ok {
			t.Errorf("invalid tool arguments were accepted: %q", raw)
		}
	}
	if _, ok := toolApprovalKey(" ", json.RawMessage(`{}`)); ok {
		t.Fatal("blank tool name was accepted")
	}
	if _, ok := toolApprovalKey("terminal.run", json.RawMessage(strings.Repeat("x", agent.MaxToolArgumentsBytes+1))); ok {
		t.Fatal("oversized tool arguments were accepted")
	}
}

func TestPendingToolApprovalsAreDeduplicatedByExactCall(t *testing.T) {
	var pending []toolApprovalRequest
	pending = appendPendingToolApproval(pending, "terminal.run", json.RawMessage(`{"executable":"go","args":["test"]}`))
	pending = appendPendingToolApproval(pending, "terminal.run", json.RawMessage(`{"args":["test"],"executable":"go"}`))
	pending = appendPendingToolApproval(pending, "terminal.run", json.RawMessage(`{"executable":"go","args":["vet"]}`))
	if len(pending) != 2 { t.Fatalf("pending approvals = %d, want 2 distinct calls", len(pending)) }
}

func TestToolApprovalIsConsumedAfterOneExactCall(t *testing.T) {
	arguments := json.RawMessage(`{"executable":"go","args":["test","./..."]}`)
	key, ok := toolApprovalKey("terminal.run", arguments)
	if !ok { t.Fatal("valid approval key was rejected") }
	approved := map[string]bool{key: true}
	if !consumeToolApproval(approved, "terminal.run", arguments) { t.Fatal("exact approved call was not authorized") }
	if consumeToolApproval(approved, "terminal.run", arguments) { t.Fatal("one-shot approval authorized the same call twice") }
	if consumeToolApproval(approved, "terminal.run", json.RawMessage(`{"executable":"go","args":["vet","./..."]}`)) { t.Fatal("approval authorized changed arguments") }
}

func TestDeletionApprovalsAreConsumedPerExactPath(t *testing.T) {
	approved := map[string]bool{"src/file.go": true}
	missing := consumeWorkspaceDeletionApprovals(approved, []string{"src\\file.go"})
	if len(missing) != 0 { t.Fatalf("approved path was rejected: %v", missing) }
	if len(approved) != 0 { t.Fatalf("deletion approval was not consumed: %#v", approved) }
	missing = consumeWorkspaceDeletionApprovals(approved, []string{"src/file.go"})
	if !reflect.DeepEqual(missing, []string{"src/file.go"}) { t.Fatalf("repeated deletion approval missing paths = %#v", missing) }
}

func TestApprovalAllowlistCoversEveryMutationTool(t *testing.T) {
	allowed := supportedApprovalToolNames()
	cases := map[string]string{
		"workspace.apply_edits": `{}`,
		"workspace.apply_patch": `{}`,
		"workspace.rename": `{}`,
		"terminal.run": `{}`,
		"terminal.run_parallel": `{}`,
		"terminal.process": `{"action":"start"}`,
		"test.run": `{}`,
		"git.commit": `{}`,
		"git.branch": `{"action":"create"}`,
		"git.stash": `{"action":"push"}`,
		"http.request": `{"method":"POST"}`,
		"github.branches": `{"action":"create"}`,
		"github.sync": `{}`,
		"github.pull_requests": `{"action":"create"}`,
		"github.issues": `{"action":"create"}`,
		"github.actions": `{"action":"rerun_failed"}`,
		"github.auth": `{"action":"login_start"}`,
		"package.install": `{}`,
		"package.update": `{}`,
		"docs.generate": `{}`,
		"build.run": `{}`,
		"database.migrate": `{}`,
		"container.run": `{}`,
		"browser.click": `{}`,
		"browser.type": `{}`,
		"browser.select": `{}`,
		"browser.screenshot": `{"path":"screenshot.png"}`,
		"deploy.run": `{}`,
		"memory.forget": `{"memory_ids":["a","b","c","d","e","f"],"dry_run":false,"confirm":true}`,
		"profile.reset": `{"dry_run":false,"confirm":true}`,
	}
	for name, raw := range cases {
		if required, _ := agent.RequiresToolApproval(name, json.RawMessage(raw)); !required {
			t.Errorf("test fixture for %q does not require approval", name)
		}
		if !allowed[name] {
			t.Errorf("approval flow does not accept mutation tool %q", name)
		}
	}
}
