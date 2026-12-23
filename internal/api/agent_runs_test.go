package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Enoch7768/fuzecli/internal/app"
	"github.com/Enoch7768/fuzecli/internal/platform"
	"github.com/Enoch7768/fuzecli/internal/workspace"
)

func TestAgentRunsEndpointCancelsOnlyActiveRun(t *testing.T) {
	root:=t.TempDir()
	store,err:=workspace.Open(root);if err!=nil {t.Fatal(err)};defer store.Close()
	manager:=platform.NewManager(root)
	run,err:=manager.AgentRuns.Start("provider","model");if err!=nil {t.Fatal(err)}
	ctx,cancel:=context.WithCancel(context.Background())
	server:=NewServer(NewService(&app.App{Store:store,Platform:manager}),"test-token")
	server.agentRunCancels[run.ID]=cancel
	req:=httptest.NewRequest(http.MethodDelete,"/v1/agent/runs?id="+run.ID,nil)
	rec:=httptest.NewRecorder()
	server.agentRuns(rec,req)
	if rec.Code!=http.StatusAccepted {t.Fatalf("cancel status = %d, body=%s",rec.Code,rec.Body.String())}
	if ctx.Err()!=context.Canceled {t.Fatal("active run context was not cancelled")}
}

func TestAgentRunsEndpointRejectsMissingAndFinishedCancellation(t *testing.T) {
	root:=t.TempDir()
	store,err:=workspace.Open(root);if err!=nil {t.Fatal(err)};defer store.Close()
	manager:=platform.NewManager(root)
	server:=NewServer(NewService(&app.App{Store:store,Platform:manager}),"test-token")
	req:=httptest.NewRequest(http.MethodDelete,"/v1/agent/runs",nil)
	rec:=httptest.NewRecorder();server.agentRuns(rec,req)
	if rec.Code!=http.StatusBadRequest {t.Fatalf("missing id status = %d",rec.Code)}
	run,err:=manager.AgentRuns.Start("provider","model");if err!=nil {t.Fatal(err)}
	if err=manager.AgentRuns.Finish(run.ID,platform.AgentRunSucceeded,1,0,nil);err!=nil {t.Fatal(err)}
	req=httptest.NewRequest(http.MethodDelete,"/v1/agent/runs?id="+run.ID,nil)
	rec=httptest.NewRecorder();server.agentRuns(rec,req)
	if rec.Code!=http.StatusConflict {t.Fatalf("finished run cancellation status = %d",rec.Code)}
}

func TestAgentRunFallbackStoreIsSharedByServer(t *testing.T) {
	root := t.TempDir()
	store, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	server := NewServer(NewService(&app.App{Store: store}), "test-token")
	first := server.getAgentRunStore()
	second := server.getAgentRunStore()
	if first == nil || first != second {
		t.Fatal("fallback agent run store was not shared by the server")
	}
	run, err := first.Start("provider", "model")
	if err != nil {
		t.Fatal(err)
	}
	loaded, ok := second.Get(run.ID)
	if !ok || loaded.Status != platform.AgentRunRunning {
		t.Fatalf("shared fallback store did not retain active run: %+v, found=%v", loaded, ok)
	}
}
