package api

import (
	"net/http"
	"strings"

	extconn "github.com/BuggerWang/devgent-box/internal/connectors/ext"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) SetExtManager(em *extconn.Manager) {
	s.ext = em
}

func (s *Server) registerExtExtensionRoutes() {
	// Upstream MCP Servers
	s.mux.HandleFunc("GET /api/ext/mcps", s.handleListUpstreamMCPs)
	s.mux.HandleFunc("POST /api/ext/mcps", s.handleCreateUpstreamMCP)
	s.mux.HandleFunc("PUT /api/ext/mcps/{id}", s.handleUpdateUpstreamMCP)
	s.mux.HandleFunc("DELETE /api/ext/mcps/{id}", s.handleDeleteUpstreamMCP)
	s.mux.HandleFunc("POST /api/ext/mcps/{id}/sync", s.handleSyncUpstreamMCP)

	// Custom Declarative HTTP / CLI Tools
	s.mux.HandleFunc("GET /api/ext/tools", s.handleListCustomTools)
	s.mux.HandleFunc("POST /api/ext/tools", s.handleCreateCustomTool)
	s.mux.HandleFunc("PUT /api/ext/tools/{id}", s.handleUpdateCustomTool)
	s.mux.HandleFunc("DELETE /api/ext/tools/{id}", s.handleDeleteCustomTool)
	s.mux.HandleFunc("POST /api/ext/tools/{id}/test", s.handleTestCustomTool)

	// Interactive MCP Tool Playground
	s.mux.HandleFunc("GET /api/playground/tools", s.handlePlaygroundTools)
	s.mux.HandleFunc("POST /api/playground/invoke", s.handlePlaygroundInvoke)

	// Cross-Agent Branch-Scoped Project Handoffs (Scratchpad)
	s.mux.HandleFunc("GET /api/workspaces/{id}/handoffs", s.handleListHandoffs)
	s.mux.HandleFunc("POST /api/workspaces/{id}/handoffs", s.handleUpsertHandoff)
	s.mux.HandleFunc("DELETE /api/handoffs/{id}", s.handleDeleteHandoff)
}

func (s *Server) handleListUpstreamMCPs(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListUpstreamMCPs()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type upstreamMCPReq struct {
	store.UpstreamMCP
	ReplaceHeaders bool `json:"replace_headers"`
	ReplaceEnv     bool `json:"replace_env"`
}

func (s *Server) handleCreateUpstreamMCP(w http.ResponseWriter, r *http.Request) {
	var in upstreamMCPReq
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.Alias = strings.TrimSpace(in.Alias)
	if in.Alias == "" {
		writeErr(w, http.StatusBadRequest, "alias is required")
		return
	}
	if in.Transport == "http" && strings.TrimSpace(in.URL) == "" {
		writeErr(w, http.StatusBadRequest, "url is required for HTTP transport")
		return
	}
	if in.Transport != "http" && strings.TrimSpace(in.Command) == "" {
		writeErr(w, http.StatusBadRequest, "command is required for stdio transport")
		return
	}
	created, err := s.store.CreateUpstreamMCP(in.UpstreamMCP)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateUpstreamMCP(w http.ResponseWriter, r *http.Request) {
	var in upstreamMCPReq
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.ID = r.PathValue("id")
	in.Alias = strings.TrimSpace(in.Alias)
	if in.Alias == "" {
		writeErr(w, http.StatusBadRequest, "alias is required")
		return
	}
	replaceH := in.ReplaceHeaders || len(in.Headers) > 0
	replaceE := in.ReplaceEnv || len(in.Env) > 0
	updated, err := s.store.UpdateUpstreamMCP(in.UpstreamMCP, replaceH, replaceE)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.ext != nil {
		s.ext.InvalidateUpstream(in.ID)
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteUpstreamMCP(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteUpstreamMCP(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.ext != nil {
		s.ext.InvalidateUpstream(id)
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSyncUpstreamMCP(w http.ResponseWriter, r *http.Request) {
	if s.ext == nil {
		writeErr(w, http.StatusServiceUnavailable, "extension manager unavailable")
		return
	}
	cfg, err := s.store.GetUpstreamMCPWithSecrets(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "upstream MCP not found")
		return
	}
	tools, err := s.ext.SyncUpstreamMCP(r.Context(), cfg)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	updated, _ := s.store.GetUpstreamMCPWithSecrets(cfg.ID)
	if updated != nil {
		updated.Headers = nil
		updated.Env = nil
		writeJSON(w, http.StatusOK, updated)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cached_tools": tools})
}

// --- Custom Tools ---

func (s *Server) handleListCustomTools(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListCustomTools()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type customToolReq struct {
	store.CustomTool
	ReplaceHeaders bool `json:"replace_headers"`
	ReplaceEnv     bool `json:"replace_env"`
}

func (s *Server) handleCreateCustomTool(w http.ResponseWriter, r *http.Request) {
	var in customToolReq
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.Name = extconn.SanitizeSegment(in.Name)
	if in.Name == "" || in.Name == "tool" && strings.TrimSpace(in.Title) == "" {
		writeErr(w, http.StatusBadRequest, "valid tool name is required")
		return
	}
	if in.Kind == "cli" && strings.TrimSpace(in.CLICommand) == "" {
		writeErr(w, http.StatusBadRequest, "cli_command is required")
		return
	}
	if in.Kind != "cli" && strings.TrimSpace(in.HTTPURL) == "" {
		writeErr(w, http.StatusBadRequest, "http_url is required")
		return
	}
	created, err := s.store.CreateCustomTool(in.CustomTool)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateCustomTool(w http.ResponseWriter, r *http.Request) {
	var in customToolReq
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.ID = r.PathValue("id")
	in.Name = extconn.SanitizeSegment(in.Name)
	replaceH := in.ReplaceHeaders || len(in.HTTPHeaders) > 0
	replaceE := in.ReplaceEnv || len(in.CLIEnv) > 0
	updated, err := s.store.UpdateCustomTool(in.CustomTool, replaceH, replaceE)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteCustomTool(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteCustomTool(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTestCustomTool(w http.ResponseWriter, r *http.Request) {
	if s.ext == nil {
		writeErr(w, http.StatusServiceUnavailable, "extension manager unavailable")
		return
	}
	tool, err := s.store.GetCustomToolWithSecrets(r.PathValue("id"))
	if err != nil || tool == nil {
		writeErr(w, http.StatusNotFound, "custom tool not found")
		return
	}
	var in struct {
		Args        map[string]any `json:"args"`
		WorkspaceID string         `json:"workspace_id"`
	}
	_ = decodeJSON(r, &in)
	wsPath := ""
	if in.WorkspaceID != "" {
		if ws, _ := s.store.GetWorkspace(in.WorkspaceID); ws != nil {
			wsPath = ws.Path
		}
	}
	res, runErr := s.ext.InvokeCustomTool(r.Context(), tool, in.Args, wsPath)
	if runErr != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": runErr.Error(), "result": res})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

// --- Interactive Tool Playground ---

func (s *Server) handlePlaygroundTools(w http.ResponseWriter, r *http.Request) {
	if s.mcpServer == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, s.mcpServer.ListPlaygroundTools())
}

func (s *Server) handlePlaygroundInvoke(w http.ResponseWriter, r *http.Request) {
	if s.mcpServer == nil {
		writeErr(w, http.StatusServiceUnavailable, "mcp server unavailable")
		return
	}
	var in struct {
		Tool        string         `json:"tool"`
		Args        map[string]any `json:"args"`
		WorkspaceID string         `json:"workspace_id"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if strings.TrimSpace(in.Tool) == "" {
		writeErr(w, http.StatusBadRequest, "tool is required")
		return
	}
	res := s.mcpServer.InvokePlayground(r.Context(), in.WorkspaceID, strings.TrimSpace(in.Tool), in.Args)
	writeJSON(w, http.StatusOK, res)
}

// --- Cross-Agent Project Handoff Scratchpad ---

func (s *Server) handleListHandoffs(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	branch := r.URL.Query().Get("branch")
	incRes := r.URL.Query().Get("all") == "1" || r.URL.Query().Get("include_resolved") == "1"
	items, err := s.store.ListProjectHandoffs(wsID, branch, incRes)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleUpsertHandoff(w http.ResponseWriter, r *http.Request) {
	var in store.ProjectHandoff
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.WorkspaceID = r.PathValue("id")
	if strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Summary) == "" {
		writeErr(w, http.StatusBadRequest, "title and summary are required")
		return
	}
	if strings.TrimSpace(in.AuthorAgent) == "" {
		in.AuthorAgent = "手动"
	}
	saved, err := s.store.UpsertProjectHandoff(in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteHandoff(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteProjectHandoff(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
