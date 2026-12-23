package platform

import (
 "os"
 "path/filepath"
 "runtime"
 "strings"
 "testing"
)

func TestAgentRunStorePersistsLifecycleWithoutPromptOrToolPayloads(t *testing.T) {
	root:=t.TempDir()
	store:=NewAgentRunStore(root)
	run,err:=store.Start("provider","model")
	if err!=nil {t.Fatal(err)}
	if err=store.Progress(run.ID,"tool","Running workspace.apply_edits",2,1);err!=nil {t.Fatal(err)}
	if err=store.Finish(run.ID,AgentRunSucceeded,2,1,[]string{"main.go"});err!=nil {t.Fatal(err)}
	reopened:=NewAgentRunStore(root)
	got,ok:=reopened.Get(run.ID)
	if !ok||got.Status!=AgentRunSucceeded||got.Steps!=2||got.ToolCalls!=1||len(got.ChangedFiles)!=1 {t.Fatalf("persisted run mismatch: %+v",got)}
	data,err:=os.ReadFile(filepath.Join(root,".aicli","agent-runs.json"));if err!=nil {t.Fatal(err)}
	if string(data)=="" {t.Fatal("empty agent run journal")}
	for _,forbidden:=range []string{"prompt","arguments","tool_result","api_key"} {if strings.Contains(string(data),forbidden){t.Fatalf("journal unexpectedly contains %q",forbidden)}}
	if runtime.GOOS!="windows" {
		info,err:=os.Stat(filepath.Join(root,".aicli","agent-runs.json"));if err!=nil {t.Fatal(err)}
		if info.Mode().Perm()!=0600 {t.Fatalf("journal permissions = %o, want 600",info.Mode().Perm())}
	}
}

func TestAgentRunStoreMarksRunningRunsInterruptedOnRestart(t *testing.T) {
	root:=t.TempDir()
	store:=NewAgentRunStore(root)
	run,err:=store.Start("provider","model");if err!=nil {t.Fatal(err)}
	reopened:=NewAgentRunStore(root)
	got,ok:=reopened.Get(run.ID)
	if !ok||got.Status!=AgentRunInterrupted||got.Phase!="recovery" {t.Fatalf("run not recovered as interrupted: %+v",got)}
	if len(got.Progress)==0||!strings.Contains(got.Progress[len(got.Progress)-1],"not replayed"){t.Fatalf("missing safe-recovery explanation: %+v",got.Progress)}
}

func TestAgentRunStoreRejectsSymlinkState(t *testing.T) {
	root:=t.TempDir()
	dir:=filepath.Join(root,".aicli");if err:=os.MkdirAll(dir,0700);err!=nil {t.Fatal(err)}
	external:=filepath.Join(t.TempDir(),"runs.json");if err:=os.WriteFile(external,[]byte("[]"),0600);err!=nil {t.Fatal(err)}
	if err:=os.Symlink(external,filepath.Join(dir,"agent-runs.json"));err!=nil {t.Skipf("symlink creation unavailable: %v",err)}
	store:=NewAgentRunStore(root)
	if _,err:=store.Start("p","m");err==nil {t.Fatal("expected symlinked agent run state to be rejected")}
}

func TestAgentRunStoreFinishesCancelledRun(t *testing.T) {
	root:=t.TempDir()
	store:=NewAgentRunStore(root)
	run,err:=store.Start("provider","model");if err!=nil {t.Fatal(err)}
	if err=store.Finish(run.ID,AgentRunCancelled,2,1,[]string{"src/main.go"});err!=nil {t.Fatal(err)}
	got,ok:=store.Get(run.ID)
	if !ok||got.Status!=AgentRunCancelled||got.Phase!="cancelled" {t.Fatalf("cancelled run not persisted: %+v",got)}
}
