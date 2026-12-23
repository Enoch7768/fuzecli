package api

import (
	"net/http"
	"strings"

	"github.com/Enoch7768/fuzecli/internal/platform"
)

func (s *Server) agentRuns(w http.ResponseWriter,r *http.Request) {
	if r.Method!=http.MethodGet && r.Method!=http.MethodDelete { writeError(w,http.StatusMethodNotAllowed,"method not allowed");return }
	if s==nil||s.service==nil||s.service.App==nil||s.service.App.Store==nil {writeError(w,http.StatusServiceUnavailable,"workspace is not initialized");return}
	var store *platform.AgentRunStore
	if s.service.App.Platform!=nil {store=s.service.App.Platform.AgentRuns}
	if store==nil {store=platform.NewAgentRunStore(s.service.App.Store.Root)}
	id:=strings.TrimSpace(r.URL.Query().Get("id"))
	if r.Method==http.MethodDelete {
		if id=="" { writeError(w,http.StatusBadRequest,"agent run id is required");return }
		run,ok:=store.Get(id);if !ok {writeError(w,http.StatusNotFound,"agent run not found");return}
		if run.Status!=platform.AgentRunRunning {writeError(w,http.StatusConflict,"agent run is not active");return}
		s.agentRunsMu.Lock();cancel:=s.agentRunCancels[id];s.agentRunsMu.Unlock()
		if cancel==nil {writeError(w,http.StatusConflict,"agent run cannot be cancelled because it is no longer attached to this server process");return}
		cancel()
		writeJSON(w,http.StatusAccepted,map[string]any{"ok":true,"run_id":id,"status":"cancellation_requested"})
		return
	}
	if id!="" {
		run,ok:=store.Get(id);if !ok {writeError(w,http.StatusNotFound,"agent run not found");return}
		writeJSON(w,http.StatusOK,run);return
	}
	writeJSON(w,http.StatusOK,store.List())
}
