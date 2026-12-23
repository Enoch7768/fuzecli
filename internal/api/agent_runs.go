package api

import (
	"net/http"
	"strings"

	"github.com/Enoch7768/fuzecli/internal/platform"
)

func (s *Server) agentRuns(w http.ResponseWriter,r *http.Request) {
	if r.Method!=http.MethodGet && r.Method!=http.MethodDelete { writeError(w,http.StatusMethodNotAllowed,"method not allowed");return }
	if s==nil||s.service==nil||s.service.App==nil||s.service.App.Store==nil {writeError(w,http.StatusServiceUnavailable,"workspace is not initialized");return}
	store := s.getAgentRunStore()
	if store == nil {
		writeError(w, http.StatusServiceUnavailable, "durable agent run storage is unavailable")
		return
	}
	id:=strings.TrimSpace(r.URL.Query().Get("id"))
	if r.Method==http.MethodDelete {
		if id=="" { writeError(w,http.StatusBadRequest,"agent run id is required");return }
		s.agentRunsMu.Lock()
		run,ok:=store.Get(id)
		if !ok {
			s.agentRunsMu.Unlock()
			writeError(w,http.StatusNotFound,"agent run not found")
			return
		}
		if run.Status!=platform.AgentRunRunning {
			s.agentRunsMu.Unlock()
			writeError(w,http.StatusConflict,"agent run is not active")
			return
		}
		cancel:=s.agentRunCancels[id]
		if cancel==nil {
			s.agentRunsMu.Unlock()
			writeError(w,http.StatusConflict,"agent run cannot be cancelled because it is no longer attached to this server process")
			return
		}
		cancel()
		s.agentRunsMu.Unlock()
		writeJSON(w,http.StatusAccepted,map[string]any{"ok":true,"run_id":id,"status":"cancellation_requested"})
		return
	}
	if id!="" {
		run,ok:=store.Get(id);if !ok {writeError(w,http.StatusNotFound,"agent run not found");return}
		writeJSON(w,http.StatusOK,run);return
	}
	writeJSON(w,http.StatusOK,store.List())
}
