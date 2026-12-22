package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/engine/bundle"
	"github.com/BuggerWang/devgent-box/internal/engine/ports"
)

func (s *Server) registerStackRoutes() {
	s.mux.HandleFunc("POST /api/workspaces/{id}/services/start-all", s.handleStartWorkspaceStack)
	s.mux.HandleFunc("POST /api/workspaces/{id}/services/stop-all", s.handleStopWorkspaceStack)
	s.mux.HandleFunc("GET /api/ports", s.handleListPorts)
	s.mux.HandleFunc("POST /api/ports/{pid}/kill", s.handleKillPortPID)
	s.mux.HandleFunc("GET /api/workspaces/{id}/bundle", s.handleExportBundle)
	s.mux.HandleFunc("POST /api/workspaces/{id}/bundle/import", s.handleImportBundle)
}

func (s *Server) handleStartWorkspaceStack(w http.ResponseWriter, r *http.Request) {
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner manager unavailable")
		return
	}
	wsID := r.PathValue("id")
	var in struct {
		EnvID      string `json:"env_id"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	_ = decodeJSON(r, &in)
	svcs, err := s.store.ListProjectServices(wsID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	timeout := time.Duration(in.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	rep, err := s.runner.StartStack(r.Context(), svcs, in.EnvID, true, timeout)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleStopWorkspaceStack(w http.ResponseWriter, r *http.Request) {
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner manager unavailable")
		return
	}
	wsID := r.PathValue("id")
	svcs, err := s.store.ListProjectServices(wsID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	runtimes := s.runner.StopStack(svcs)
	writeJSON(w, http.StatusOK, map[string]any{
		"stopped":  len(runtimes),
		"runtimes": runtimes,
	})
}

func (s *Server) handleListPorts(w http.ResponseWriter, r *http.Request) {
	list, err := ports.ScanListening(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Enrich with configured project services so UI/AI immediately highlights conflicts or managed processes.
	managedByPort := map[int]string{}
	managedPIDs := map[int]string{}
	if wss, err := s.store.ListWorkspaces(); err == nil {
		for _, ws := range wss {
			svcs, _ := s.store.ListProjectServices(ws.ID)
			for _, sv := range svcs {
				if sv.Port > 0 {
					managedByPort[sv.Port] = sv.Name
				}
				if s.runner != nil {
					rt := s.runner.Status(sv.ID)
					if rt.Status == "running" && rt.PID > 0 {
						managedPIDs[rt.PID] = sv.Name
					}
				}
			}
		}
	}

	type enrichedPort struct {
		ports.ListeningPort
		ServiceName string `json:"service_name,omitempty"`
		Conflict    bool   `json:"conflict,omitempty"`
	}
	out := make([]enrichedPort, 0, len(list))
	for _, p := range list {
		item := enrichedPort{ListeningPort: p}
		if svcName, ok := managedPIDs[p.PID]; ok && p.PID > 0 {
			item.ServiceName = svcName
		} else if cfgSvc, ok := managedByPort[p.Port]; ok && !p.IsSelf {
			item.ServiceName = cfgSvc
			item.Conflict = true
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleKillPortPID(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(strings.TrimSpace(r.PathValue("pid")))
	if err != nil || pid <= 1 {
		writeErr(w, http.StatusBadRequest, "invalid pid")
		return
	}
	if err := ports.KillPID(pid); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pid": pid})
}

func (s *Server) handleExportBundle(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	envKey := strings.TrimSpace(r.URL.Query().Get("env"))
	b, err := bundle.Export(s.store, wsID, envKey)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleImportBundle(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "failed to read request body")
		return
	}
	// Accept either raw Bundle JSON directly or wrapped {"bundle": {...}} / {"raw": "..."}
	var wrapper struct {
		Bundle json.RawMessage `json:"bundle"`
		Raw    string          `json:"raw"`
	}
	payload := raw
	if json.Unmarshal(raw, &wrapper) == nil {
		if len(wrapper.Bundle) > 0 {
			payload = wrapper.Bundle
		} else if strings.TrimSpace(wrapper.Raw) != "" {
			payload = []byte(wrapper.Raw)
		}
	}
	rep, err := bundle.Import(s.store, wsID, payload)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
