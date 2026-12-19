package agent

import (
 "context"
 "database/sql"
 "net/http"
 "net/http/httptest"
 "encoding/json"
 "go/ast"
 "go/parser"
 "go/token"
 "strconv"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
 "github.com/Enoch7768/fuzecli/internal/security"
)

func TestFuzeCLIToolDefinitions(t *testing.T) {
 defs := FuzeCLIToolDefinitions()
 if len(defs) != 91 { t.Fatalf("want 91 tools across Tiers 1–3 and research/personalization, got %d", len(defs)) }
 for _, d := range defs {
  if !json.Valid(d.InputSchema) { t.Errorf("%s has invalid schema", d.Name) }
  var s map[string]any
  if err := json.Unmarshal(d.InputSchema, &s); err != nil { t.Fatal(err) }
  if s["type"] != "object" || s["additionalProperties"] != false { t.Errorf("%s is not strict", d.Name) }
 }
}
func toolDef(name string) ToolDefinition { for _, d := range FuzeCLIToolDefinitions() { if d.Name == name { return d } }; return ToolDefinition{} }
func TestToolSchemaRejectsInvalidArguments(t *testing.T) {
 d := toolDef("workspace.read_file")
 for _, raw := range []string{`{}`, `{"path":"a.go","extra":true}`, `{"path":""}`, `{"path":"a.go","start_line":0}`, `[]`} {
  if err := ValidateToolArguments(d, json.RawMessage(raw)); err == nil { t.Errorf("accepted invalid arguments %s", raw) }
 }
 if err := ValidateToolArguments(d, json.RawMessage(`{"path":"a.go","start_line":2,"end_line":4}`)); err != nil { t.Fatal(err) }
}
func TestToolSchemaEditConditionalRules(t *testing.T) {
 d := toolDef("workspace.apply_edits")
 cases := []struct{raw, want string}{
  {`{"files":[{"path":"a.txt","action":"create"}]}`, "content is required"},
  {`{"files":[{"path":"a.txt","action":"delete","content":""}]}`, "content must be absent"},
  {`{"files":[{"path":"a.txt","action":"modify","content":""}]}`, ""},
 }
 for _, tc := range cases {
  err := ValidateToolArguments(d, json.RawMessage(tc.raw))
  if tc.want == "" && err != nil { t.Errorf("valid edit rejected: %v", err) }
  if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) { t.Errorf("wanted %q, got %v", tc.want, err) }
 }
}
func TestToolRegistryValidatesSchemaBeforeHandler(t *testing.T) {
 r := NewToolRegistry()
 d := toolDef("workspace.read_file")
 called := false
 if err := r.Register(d, func(context.Context,json.RawMessage)(any,error){ called=true; return map[string]bool{"ok":true},nil }); err != nil { t.Fatal(err) }
 got := r.Execute(context.Background(), ToolCall{ID:"bad",Name:d.Name,Arguments:json.RawMessage(`{"path":"a.txt","unexpected":true}`)}, nil)
 if got.Status != ToolResultError || called { t.Fatalf("invalid call reached handler: %#v", got) }
 got = r.Execute(context.Background(), ToolCall{ID:"good",Name:d.Name,Arguments:json.RawMessage(`{"path":"a.txt"}`)}, nil)
 if got.Status != ToolResultSuccess || !called { t.Fatalf("valid call failed: %#v", got) }
}


func TestFuzeAICompatibilityNormalization(t *testing.T) {
	cases := []struct {
		name string
		raw string
		want string
	}{
		{"workspace.search_code", `{"query":"TODO","limit":20}`, `"max_results":20`},
		{"workspace.apply_edits", `{"operation":"prepare_create","path":"tmp/test.txt","content":"hello"}`, `"dry_run":true`},
		{"project.health", `{"checks":["runtime","git_status"]}`, `"include_runtimes":true`},
		{"verify.run", `{"checks":[{"name":"Timeout test","timeout_seconds":60,"run":false}]}`, `"checks":["test"]`},
		{"git.status", `{"untracked_files":true}`, `"include_untracked":true`},
		{"git.commit", `{"message":"test","expected_head":"abc123","commit":false}`, `"dry_run":true`},
		{"github.repositories", `{"page":1,"per_page":30}`, `"action":"list"`},
		{"github.branches", `{"repository":"owner/repo"}`, `"action":"list"`},
		{"github.sync", `{"operation":"prepare_pull","base_branch":"main","remote":"origin","sync":false}`, `"dry_run":true`},
		{"github.pull_requests", `{"repository":"owner/repo","state":"all"}`, `"action":"list"`},
		{"github.issues", `{"repository":"owner/repo","state":"all"}`, `"action":"list"`},
		{"context.get", `{"key":"recent","limit":5}`, `"scope":"recent_history"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			def := toolDef(tc.name)
			if err := ValidateToolArguments(def, json.RawMessage(tc.raw)); err != nil {
				t.Fatalf("compatible arguments rejected: %v", err)
			}
			normalized, err := normalizeToolArguments(tc.name, json.RawMessage(tc.raw))
			if err != nil { t.Fatal(err) }
			if !strings.Contains(string(normalized), tc.want) {
				t.Fatalf("normalized arguments %s do not contain %s", normalized, tc.want)
			}
		})
	}
}

func TestFuzeAIDryRunsDoNotMutateOrExecute(t *testing.T) {
	root := t.TempDir()
	registry, err := NewFuzeCLIToolRegistry(ToolRuntime{Root: root})
	if err != nil { t.Fatal(err) }

	edit := registry.Execute(context.Background(), ToolCall{
		ID: "preview-edit", Name: "workspace.apply_edits",
		Arguments: json.RawMessage(`{"operation":"prepare_create","path":"preview.txt","content":"must not be written"}`),
	}, nil)
	if edit.Status != ToolResultSuccess { t.Fatalf("edit preview failed: %s", edit.Error) }
	if _, err := os.Stat(filepath.Join(root, "preview.txt")); !os.IsNotExist(err) {
		t.Fatalf("dry-run unexpectedly created a file; stat error=%v", err)
	}

	verifyResult := registry.Execute(context.Background(), ToolCall{
		ID: "preview-verify", Name: "verify.run",
		Arguments: json.RawMessage(`{"checks":[{"name":"Timeout test","timeout_seconds":60,"run":false} ]}`),
	}, nil)
	if verifyResult.Status != ToolResultSuccess { t.Fatalf("verification preview failed: %s", verifyResult.Error) }
	var verifyPayload map[string]any
	if err := json.Unmarshal(verifyResult.Result, &verifyPayload); err != nil { t.Fatal(err) }
	if verifyPayload["executed"] != false { t.Fatalf("verification dry-run claims execution: %s", verifyResult.Result) }

	syncResult := registry.Execute(context.Background(), ToolCall{
		ID: "preview-sync", Name: "github.sync",
		Arguments: json.RawMessage(`{"operation":"prepare_pull","base_branch":"main","remote":"origin","sync":false}`),
	}, nil)
	if syncResult.Status != ToolResultSuccess { t.Fatalf("sync preview should not need GitHub auth: %s", syncResult.Error) }
}


func TestTier1ToolNamesArePresent(t *testing.T) {
	want := []string{
		"workspace.read_files","workspace.find_references","workspace.apply_patch","workspace.file_info","workspace.tree","workspace.rename",
		"terminal.run_parallel","terminal.process","terminal.output","environment.inspect","test.list","test.run","debug.analyze",
		"git.log","git.show","git.branch","git.stash","web.search","web.open","github.search_code","github.read_file","http.request",
		"database.inspect","database.schema","database.query",
	}
	seen := map[string]bool{}
	for _, d := range FuzeCLIToolDefinitions() { seen[d.Name] = true }
	for _, name := range want { if !seen[name] { t.Errorf("missing Tier 1 tool %q", name) } }
	if len(want) != 25 { t.Fatalf("test fixture error: expected 25 Tier 1 names, got %d", len(want)) }
}

func TestTier1ReadOnlyWorkspaceTools(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root, "src", "auth.go"), []byte("package src\n\nfunc authenticateUser() bool { return true }\n"), 0644); err != nil { t.Fatal(err) }
	registry, err := NewFuzeCLIToolRegistry(ToolRuntime{Root: root})
	if err != nil { t.Fatal(err) }
	calls := []ToolCall{
		{ID:"read-many", Name:"workspace.read_files", Arguments:json.RawMessage(`{"files":[{"path":"src/auth.go"}]}`)},
		{ID:"references", Name:"workspace.find_references", Arguments:json.RawMessage(`{"symbol":"authenticateUser","max_results":10}`)},
		{ID:"file-info", Name:"workspace.file_info", Arguments:json.RawMessage(`{"path":"src/auth.go"}`)},
		{ID:"tree", Name:"workspace.tree", Arguments:json.RawMessage(`{"path":".","max_depth":4,"max_entries":100}`)},
		{ID:"debug", Name:"debug.analyze", Arguments:json.RawMessage(`{"error":"Connection refused","max_suggestions":5}`)},
		{ID:"test-list", Name:"test.list", Arguments:json.RawMessage(`{"max_results":20}`)},
		{ID:"patch-preview", Name:"workspace.apply_patch", Arguments:json.RawMessage(`{"path":"src/auth.go","old_text":"return true","new_text":"return false","dry_run":true}`)},
		{ID:"rename-preview", Name:"workspace.rename", Arguments:json.RawMessage(`{"source":"src/auth.go","destination":"src/auth2.go","dry_run":true}`)},
	}
	for _, call := range calls {
		t.Run(call.Name, func(t *testing.T) {
			result := registry.Execute(context.Background(), call, nil)
			if result.Status != ToolResultSuccess { t.Fatalf("tool failed: %s", result.Error) }
		})
	}
	data, err := os.ReadFile(filepath.Join(root, "src", "auth.go"))
	if err != nil { t.Fatal(err) }
	if !strings.Contains(string(data), "return true") { t.Fatal("dry-run changed the source file") }
}

func TestTier1ReadOnlyDatabaseQuery(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "app.sqlite")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil { t.Fatal(err) }
	if _, err = db.Exec("CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT)"); err != nil { t.Fatal(err) }
	if _, err = db.Exec("INSERT INTO users(name) VALUES('Ada')"); err != nil { t.Fatal(err) }
	if _, err = db.Exec("CREATE TABLE orders(id INTEGER PRIMARY KEY, user_id INTEGER, FOREIGN KEY(user_id) REFERENCES users(id))"); err != nil { t.Fatal(err) }
	if _, err = db.Exec("CREATE INDEX idx_users_name ON users(name)"); err != nil { t.Fatal(err) }
	if err = db.Close(); err != nil { t.Fatal(err) }
	registry, err := NewFuzeCLIToolRegistry(ToolRuntime{Root: root})
	if err != nil { t.Fatal(err) }
	result := registry.Execute(context.Background(), ToolCall{ID:"query",Name:"database.query",Arguments:json.RawMessage(`{"path":"app.sqlite","query":"SELECT id, name FROM users","max_rows":10}`)}, nil)
	if result.Status != ToolResultSuccess { t.Fatalf("read-only query failed: %s", result.Error) }
	blocked := registry.Execute(context.Background(), ToolCall{ID:"write",Name:"database.query",Arguments:json.RawMessage(`{"path":"app.sqlite","query":"DELETE FROM users"}`)}, nil)
	if blocked.Status != ToolResultError { t.Fatal("write query was not rejected") }
	var got map[string]any
	if err := json.Unmarshal(result.Result, &got); err != nil { t.Fatal(err) }
	if got["row_count"] != float64(1) { t.Fatalf("unexpected result: %s", result.Result) }
	schemaResult := registry.Execute(context.Background(), ToolCall{ID:"schema",Name:"database.schema",Arguments:json.RawMessage(`{"path":"app.sqlite"}`)}, nil)
	if schemaResult.Status != ToolResultSuccess { t.Fatalf("schema inspection failed: %s", schemaResult.Error) }
	if !strings.Contains(string(schemaResult.Result), `"foreign_keys"`) || !strings.Contains(string(schemaResult.Result), `"idx_users_name"`) { t.Fatalf("schema result is missing foreign keys or index metadata: %s", schemaResult.Result) }
}

func TestTier1HTTPRequestIsBoundedAndRedactsSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "session=private")
		_, _ = w.Write([]byte(`{"status":"ok","api_key":"secret-value"}`))
	}))
	defer server.Close()
	registry, err := NewFuzeCLIToolRegistry(ToolRuntime{Root:t.TempDir()})
	if err != nil { t.Fatal(err) }
	result := registry.Execute(context.Background(), ToolCall{ID:"http",Name:"http.request",Arguments:json.RawMessage(`{"method":"GET","url":"`+server.URL+`","timeout_seconds":3}`)}, nil)
	if result.Status != ToolResultSuccess { t.Fatalf("local HTTP request failed: %s", result.Error) }
	if strings.Contains(string(result.Result), "secret-value") { t.Fatalf("response secret was not redacted: %s", result.Result) }
	if strings.Contains(string(result.Result), "Set-Cookie") { t.Fatalf("sensitive response header leaked: %s", result.Result) }
}

func TestTier1ReadToolsRespectCapabilities(t *testing.T) {
	root := t.TempDir()
	registry, err := NewFuzeCLIToolRegistry(ToolRuntime{Root:root, Capabilities:security.CapabilitySet{security.RunBuild:true}})
	if err != nil { t.Fatal(err) }
	calls := []ToolCall{
		{ID:"read-many",Name:"workspace.read_files",Arguments:json.RawMessage(`{"files":[{"path":"README.md"}]}`)},
		{ID:"db-inspect",Name:"database.inspect",Arguments:json.RawMessage(`{}`)},
		{ID:"git-log",Name:"git.log",Arguments:json.RawMessage(`{}`)},
		{ID:"web-search",Name:"web.search",Arguments:json.RawMessage(`{"query":"Go documentation"}`)},
	}
	for _, call := range calls {
		result := registry.Execute(context.Background(), call, nil)
		if result.Status != ToolResultError { t.Errorf("%s should be denied without its capability", call.Name) }
		if strings.Contains(result.Error, "handler not implemented") { t.Errorf("%s did not dispatch to a handler: %s", call.Name, result.Error) }
	}
}

func TestTier1PatchAndRenameRequireApprovalAndApply(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root,"src"),0755); err != nil { t.Fatal(err) }
	file := filepath.Join(root,"src","main.txt")
	if err := os.WriteFile(file,[]byte("before value\n"),0644); err != nil { t.Fatal(err) }
	registry, err := NewFuzeCLIToolRegistry(ToolRuntime{Root:root})
	if err != nil { t.Fatal(err) }
	patch := ToolCall{ID:"patch",Name:"workspace.apply_patch",Arguments:json.RawMessage(`{"path":"src/main.txt","old_text":"before value","new_text":"after value"}`)}
	denied := registry.Execute(context.Background(),patch,nil)
	if denied.Status != ToolResultError || !strings.Contains(denied.Error,"approval") { t.Fatalf("patch should require approval: %#v",denied) }
	data, err := os.ReadFile(file); if err != nil { t.Fatal(err) }
	if string(data)!="before value\n" { t.Fatal("unapproved patch changed the file") }
	approve := func(context.Context, ToolDefinition, json.RawMessage) error { return nil }
	applied := registry.Execute(context.Background(),patch,approve)
	if applied.Status != ToolResultSuccess { t.Fatalf("approved patch failed: %s",applied.Error) }
	data, err = os.ReadFile(file); if err != nil { t.Fatal(err) }
	if string(data)!="after value\n" { t.Fatalf("patch content mismatch: %q",data) }
	rename := ToolCall{ID:"rename",Name:"workspace.rename",Arguments:json.RawMessage(`{"source":"src/main.txt","destination":"src/renamed.txt"}`)}
	renamed := registry.Execute(context.Background(),rename,approve)
	if renamed.Status != ToolResultSuccess { t.Fatalf("approved rename failed: %s",renamed.Error) }
	if _,err=os.Stat(filepath.Join(root,"src","main.txt")); !os.IsNotExist(err) { t.Fatalf("rename left source in place, err=%v",err) }
	if _,err=os.Stat(filepath.Join(root,"src","renamed.txt")); err != nil { t.Fatalf("rename destination missing: %v",err) }
}

func TestEveryDefinedToolHasRuntimeDispatch(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "tool_runtime.go", nil, 0)
	if err != nil { t.Fatalf("parse runtime dispatcher: %v", err) }
	var execute *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "execute" { execute = fn; break }
	}
	if execute == nil { t.Fatal("ToolRuntime.execute was not found") }
	dispatched := map[string]bool{}
	ast.Inspect(execute.Body, func(node ast.Node) bool {
		sw, ok := node.(*ast.SwitchStmt)
		if !ok { return true }
		tag, ok := sw.Tag.(*ast.Ident)
		if !ok || tag.Name != "name" { return true }
		for _, stmt := range sw.Body.List {
			clause, ok := stmt.(*ast.CaseClause)
			if !ok { continue }
			for _, expr := range clause.List {
				lit, ok := expr.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING { continue }
				name, err := strconv.Unquote(lit.Value)
				if err == nil { dispatched[name] = true }
			}
		}
		return true
	})
	for _, def := range FuzeCLIToolDefinitions() {
		if !dispatched[def.Name] { t.Errorf("tool %q is defined but has no ToolRuntime.execute dispatch", def.Name) }
	}
}

func TestWindowsShimCommandLineQuotesArgumentsAndRejectsInjection(t *testing.T) {
	line, err := windowsShimCommandLine(`C:\Program Files\nodejs\npm.cmd`, []string{"install", "foo bar"})
	if err != nil { t.Fatal(err) }
	want := `""C:\Program Files\nodejs\npm.cmd" "install" "foo bar""`
	if line != want { t.Fatalf("unexpected Windows command line:\n got: %s\nwant: %s", line, want) }
	if _, err := windowsShimCommandLine(`C:\nodejs\npm.cmd`, []string{"install", "safe&whoami"}); err == nil {
		t.Fatal("shell metacharacters must be rejected before invoking a Windows command shim")
	}
}

func TestSchemaValidatorEnforcesMaxProperties(t *testing.T) {
	spec := map[string]any{
		"type": "object",
		"maxProperties": float64(2),
		"properties": map[string]any{
			"a": map[string]any{"type": "string"},
			"b": map[string]any{"type": "string"},
			"c": map[string]any{"type": "string"},
		},
		"additionalProperties": false,
	}
	if err := validateSchemaValue("$", map[string]any{"a":"1","b":"2"}, spec); err != nil {
		t.Fatalf("object at maxProperties should pass: %v", err)
	}
	if err := validateSchemaValue("$", map[string]any{"a":"1","b":"2","c":"3"}, spec); err == nil || !strings.Contains(err.Error(), "at most 2") {
		t.Fatalf("object above maxProperties should fail, got %v", err)
	}
}

func TestPersistentStateMutationsRequireApproval(t *testing.T) {
	cases := []struct{name, args string; want bool}{
		{"memory.remember", `{"content":"x","kind":"fact","scope":"global"}`, true},
		{"memory.update", `{"memory_id":"m1","confidence":0.8}`, true},
		{"memory.forget", `{"memory_ids":["m1"],"confirm":true,"dry_run":false}`, true},
		{"memory.forget", `{"memory_ids":["m1"],"dry_run":true}`, false},
		{"profile.update", `{"preferred_name":"Ada"}`, true},
		{"profile.reset", `{"fields":["preferred_name"],"dry_run":false,"confirm":true}`, true},
		{"feedback.record", `{"rating":1,"target":"response"}`, true},
	}
	for _, tc := range cases {
		got, _ := RequiresToolApproval(tc.name, json.RawMessage(tc.args))
		if got != tc.want { t.Errorf("%s approval=%v, want %v", tc.name, got, tc.want) }
	}
}

func TestMemoryRecallHonorsRecencyDays(t *testing.T) {
	root := t.TempDir()
	rt := ToolRuntime{Root: root}
	now := time.Now().UTC()
	state := tier4State{
		Memories: []map[string]any{
			{"memory_id":"recent","content":"Go provider reliability","kind":"fact","scope":"project","confidence":0.9,"status":"active","created_at":now.Add(-24*time.Hour).Format(time.RFC3339)},
			{"memory_id":"old","content":"Go provider reliability","kind":"fact","scope":"project","confidence":0.9,"status":"active","created_at":now.Add(-90*24*time.Hour).Format(time.RFC3339)},
		},
		Profile: map[string]any{},
		Feedback: []map[string]any{},
	}
	if err := rt.saveTier4State(state); err != nil { t.Fatal(err) }
	got, err := rt.tier4Recall(map[string]any{"query":"Go provider reliability","recency_days":float64(30),"limit":10})
	if err != nil { t.Fatal(err) }
	result, ok := got.(map[string]any); if !ok { t.Fatalf("unexpected result type %T", got) }
	memories, ok := result["memories"].([]map[string]any); if !ok { t.Fatalf("unexpected memories type %T", result["memories"]) }
	if len(memories) != 1 || memories[0]["memory_id"] != "recent" {
		t.Fatalf("recency filter returned unexpected memories: %#v", memories)
	}
}

func TestToolApprovalPolicyMatchesSchemaDefaults(t *testing.T) {
	cases := []struct {
		name string
		args string
		want bool
	}{
		{"verify.run", `{"checks":["test"]}`, true},
		{"verify.run", `{"checks":["test"],"dry_run":true}`, false},
		{"memory.forget", `{}`, false},
		{"memory.forget", `{"memory_ids":["mem-1"],"dry_run":false,"confirm":true}`, true},
		{"memory.forget", `{"memory_ids":["mem-1"],"dry_run":true}`, false},
		{"profile.reset", `{}`, false},
		{"profile.reset", `{"fields":["locale"],"dry_run":false,"confirm":true}`, true},
		{"profile.reset", `{"fields":["locale"],"dry_run":true}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/"+tc.args, func(t *testing.T) {
			requires, _ := toolRequiresApproval(tc.name, json.RawMessage(tc.args))
			if requires != tc.want {
				t.Fatalf("toolRequiresApproval(%s, %s) = %v, want %v", tc.name, tc.args, requires, tc.want)
			}
		})
	}
}
