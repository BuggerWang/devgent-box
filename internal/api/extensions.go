package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	searchconn "github.com/BuggerWang/devgent-box/internal/connectors/search"
	"github.com/BuggerWang/devgent-box/internal/engine/project"
	"github.com/BuggerWang/devgent-box/internal/engine/runner"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func decodeJSON(r *http.Request, dst any) error {
	return json.NewDecoder(r.Body).Decode(dst)
}

func (s *Server) SetSearchManager(sm *searchconn.Manager) {
	s.search = sm
}

func (s *Server) SetRunnerManager(rm *runner.Manager) {
	s.runner = rm
}

func (s *Server) registerExtensionRoutes() {
	// Local Host Filesystem Picker (safe directory browse + optional native OS picker)
	s.mux.HandleFunc("GET /api/fs/list", s.handleFSList)
	s.mux.HandleFunc("POST /api/fs/pick-dir", s.handleFSPickDir)
	s.mux.HandleFunc("POST /api/fs/pick-file", s.handleFSPickFile)

	// Global Shared Search Engines Pool (Elasticsearch / Solr)
	s.mux.HandleFunc("GET /api/search-engines", s.handleListSearchEngines)
	s.mux.HandleFunc("POST /api/search-engines", s.handleCreateSearchEngine)
	s.mux.HandleFunc("PUT /api/search-engines/{id}", s.handleUpdateSearchEngine)
	s.mux.HandleFunc("DELETE /api/search-engines/{id}", s.handleDeleteSearchEngine)
	s.mux.HandleFunc("POST /api/search-engines/test", s.handleTestUnsavedSearchEngine)
	s.mux.HandleFunc("POST /api/search-engines/{id}/test", s.handleTestSavedSearchEngine)
	s.mux.HandleFunc("GET /api/search-engines/{id}/indices", s.handleSearchListIndices)
	s.mux.HandleFunc("GET /api/search-engines/{id}/mapping", s.handleSearchGetMapping)
	s.mux.HandleFunc("POST /api/search-engines/{id}/query", s.handleSearchQuery)

	// Project Workspace Auto-Profile, AI Deep Analyze, Shared Runbooks & Local Service Runner
	s.mux.HandleFunc("GET /api/workspaces/{id}/profile", s.handleProjectProfile)
	s.mux.HandleFunc("POST /api/workspaces/{id}/ai-analyze", s.handleProjectAIAnalyze)
	s.mux.HandleFunc("GET /api/settings/ai", s.handleGetAISettings)
	s.mux.HandleFunc("PUT /api/settings/ai", s.handleSaveAISettings)
	s.mux.HandleFunc("POST /api/settings/ai/models", s.handleFetchAIModels)
	s.mux.HandleFunc("GET /api/workspaces/{id}/runbooks", s.handleListRunbooks)
	s.mux.HandleFunc("POST /api/workspaces/{id}/runbooks", s.handleUpsertRunbook)
	s.mux.HandleFunc("DELETE /api/runbooks/{id}", s.handleDeleteRunbook)

	s.mux.HandleFunc("GET /api/workspaces/{id}/services", s.handleListServices)
	s.mux.HandleFunc("POST /api/workspaces/{id}/services", s.handleUpsertService)
	s.mux.HandleFunc("DELETE /api/services/{id}", s.handleDeleteService)
	s.mux.HandleFunc("POST /api/services/{id}/start", s.handleStartService)
	s.mux.HandleFunc("POST /api/services/{id}/stop", s.handleStopService)
	s.mux.HandleFunc("GET /api/services/{id}/logs", s.handleServiceLogs)

	// Custom Local Agent Client Adapters & Batch Link
	s.mux.HandleFunc("POST /api/agents/custom", s.handleUpsertCustomAgent)
	s.mux.HandleFunc("DELETE /api/agents/custom/{id}", s.handleDeleteCustomAgent)
	s.mux.HandleFunc("POST /api/agents/link-all", s.handleLinkAllDetectedAgents)

	// Phase 1 Extensions: Upstream MCP, Custom HTTP/CLI Tools & Interactive Playground
	s.registerExtExtensionRoutes()

	// CodeGraph (Tree-sitter + FTS5), Structured SCM Diff & Feature Implementation Plans
	s.registerCodeAndPlanRoutes()

	// Orthogonal Multi-Environment Mounts, Guardrail Policy Profiles & Host Toolchains
	s.registerEnvironmentRoutes()
}

// --- Elasticsearch / Solr Handlers ---

func (s *Server) handleListSearchEngines(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListSearchEngines()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateSearchEngine(w http.ResponseWriter, r *http.Request) {
	var body store.SearchEngine
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.Alias = strings.TrimSpace(body.Alias)
	body.Endpoint = strings.TrimSpace(body.Endpoint)
	if body.Alias == "" || body.Endpoint == "" {
		writeErr(w, http.StatusBadRequest, "alias and endpoint are required")
		return
	}
	if body.Kind == "" {
		body.Kind = "elasticsearch"
	}
	if existing, _ := s.store.GetSearchEngineByAlias(body.Alias); existing != nil {
		writeErr(w, http.StatusConflict, "检索集群别名已存在，请换一个别名")
		return
	}
	created, err := s.store.CreateSearchEngine(body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateSearchEngine(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body store.SearchEngine
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.ID = id
	body.Alias = strings.TrimSpace(body.Alias)
	body.Endpoint = strings.TrimSpace(body.Endpoint)
	if body.Alias == "" || body.Endpoint == "" {
		writeErr(w, http.StatusBadRequest, "alias and endpoint are required")
		return
	}
	updated, err := s.store.UpdateSearchEngine(body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.search != nil {
		s.search.Invalidate(id)
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteSearchEngine(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteSearchEngine(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.search != nil {
		s.search.Invalidate(id)
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleTestUnsavedSearchEngine(w http.ResponseWriter, r *http.Request) {
	if s.search == nil {
		writeErr(w, http.StatusServiceUnavailable, "search manager unavailable")
		return
	}
	var body store.SearchEngine
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.ID != "" && body.Secret == "" {
		if existing, _ := s.store.GetSearchEngineWithSecret(body.ID); existing != nil {
			body.Secret = existing.Secret
		}
	}
	writeJSON(w, http.StatusOK, s.search.TestConnection(r.Context(), &body))
}

func (s *Server) handleTestSavedSearchEngine(w http.ResponseWriter, r *http.Request) {
	if s.search == nil {
		writeErr(w, http.StatusServiceUnavailable, "search manager unavailable")
		return
	}
	se, err := s.store.GetSearchEngineWithSecret(r.PathValue("id"))
	if err != nil || se == nil {
		writeErr(w, http.StatusNotFound, "search engine not found")
		return
	}
	writeJSON(w, http.StatusOK, s.search.TestConnection(r.Context(), se))
}

func (s *Server) handleSearchListIndices(w http.ResponseWriter, r *http.Request) {
	if s.search == nil {
		writeErr(w, http.StatusServiceUnavailable, "search manager unavailable")
		return
	}
	se, err := s.store.GetSearchEngineWithSecret(r.PathValue("id"))
	if err != nil || se == nil {
		writeErr(w, http.StatusNotFound, "search engine not found")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	items, err := s.search.ListIndices(r.Context(), se, q)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleSearchGetMapping(w http.ResponseWriter, r *http.Request) {
	if s.search == nil {
		writeErr(w, http.StatusServiceUnavailable, "search manager unavailable")
		return
	}
	se, err := s.store.GetSearchEngineWithSecret(r.PathValue("id"))
	if err != nil || se == nil {
		writeErr(w, http.StatusNotFound, "search engine not found")
		return
	}
	idx := strings.TrimSpace(r.URL.Query().Get("index"))
	res, err := s.search.GetMapping(r.Context(), se, idx)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSearchQuery(w http.ResponseWriter, r *http.Request) {
	if s.search == nil {
		writeErr(w, http.StatusServiceUnavailable, "search manager unavailable")
		return
	}
	se, err := s.store.GetSearchEngineWithSecret(r.PathValue("id"))
	if err != nil || se == nil {
		writeErr(w, http.StatusNotFound, "search engine not found")
		return
	}
	var params searchconn.QueryParams
	if err := decodeJSON(r, &params); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.search.Query(r.Context(), se, params)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Project Auto-Profile, Runbooks & Local Service Runner Handlers ---

func (s *Server) handleProjectProfile(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	prof := project.Discover(ws.Path)
	if aip := s.store.GetProjectAIProfile(ws.ID); aip != nil {
		prof.AISummary = aip.Summary
		prof.AIArchitecture = aip.Architecture
		prof.AISource = aip.Source
		prof.AIUpdatedAt = aip.UpdatedAt
	}
	writeJSON(w, http.StatusOK, prof)
}

func (s *Server) handleGetAISettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.GetAISettings(false))
}

func (s *Server) handleSaveAISettings(w http.ResponseWriter, r *http.Request) {
	var body store.AISettings
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SaveAISettings(body); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.store.GetAISettings(false))
}

func (s *Server) handleFetchAIModels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	saved := s.store.GetAISettings(true)
	savedBase := store.NormalizeAIBaseURL(saved.BaseURL)
	reqBase := store.NormalizeAIBaseURL(body.BaseURL)
	if reqBase == "" {
		reqBase = savedBase
	}
	if reqBase == "" {
		writeErr(w, http.StatusBadRequest, "请先填写 Base URL")
		return
	}

	apiKey := strings.TrimSpace(body.APIKey)
	// Security guard: only reuse Vault-stored API key when probing the exact saved endpoint
	if apiKey == "" && savedBase != "" && strings.EqualFold(reqBase, savedBase) {
		apiKey = saved.APIKey
	}

	models, err := project.FetchOpenAIModels(r.Context(), reqBase, apiKey)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	cached := false
	if savedBase != "" && strings.EqualFold(reqBase, savedBase) && len(models) > 0 {
		if err := s.store.SaveAIModels(models); err == nil {
			cached = true
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"models": models,
		"count":  len(models),
		"cached": cached,
	})
}

func (s *Server) handleProjectAIAnalyze(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	aiCfg := s.store.GetAISettings(true)
	res, err := project.AnalyzeWithOpenAI(r.Context(), aiCfg.BaseURL, aiCfg.APIKey, aiCfg.Model, ws.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _ = s.store.UpsertProjectAIProfile(store.ProjectAIProfile{
		WorkspaceID:  ws.ID,
		Summary:      res.Summary,
		Architecture: res.Architecture,
		Source:       "ai:" + aiCfg.Model,
	})
	addedServices := 0
	for _, sv := range res.Services {
		if strings.TrimSpace(sv.Name) == "" || strings.TrimSpace(sv.Command) == "" {
			continue
		}
		if _, err := s.store.UpsertProjectService(store.ProjectService{
			WorkspaceID: ws.ID,
			Name:        sv.Name,
			Command:     sv.Command,
			WorkDir:     sv.WorkDir,
			EnvName:     "dev",
			Port:        sv.Port,
			Note:        sv.Note,
		}); err == nil {
			addedServices++
		}
	}
	addedRunbooks := 0
	for _, rb := range res.Runbooks {
		if strings.TrimSpace(rb.Title) == "" || strings.TrimSpace(rb.Content) == "" {
			continue
		}
		if _, err := s.store.UpsertProjectRunbook(store.ProjectRunbook{
			WorkspaceID: ws.ID,
			Title:       rb.Title,
			Category:    rb.Category,
			Content:     rb.Content,
			Pinned:      true,
		}); err == nil {
			addedRunbooks++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"analysis":       res,
		"added_services": addedServices,
		"added_runbooks": addedRunbooks,
	})
}

func (s *Server) handleListRunbooks(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListProjectRunbooks(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleUpsertRunbook(w http.ResponseWriter, r *http.Request) {
	var body store.ProjectRunbook
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.WorkspaceID = r.PathValue("id")
	body.Title = strings.TrimSpace(body.Title)
	body.Content = strings.TrimSpace(body.Content)
	if body.Title == "" || body.Content == "" {
		writeErr(w, http.StatusBadRequest, "title and content are required")
		return
	}
	saved, err := s.store.UpsertProjectRunbook(body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteRunbook(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteProjectRunbook(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

type serviceWithRuntime struct {
	store.ProjectService
	Runtime runner.ServiceRuntime `json:"runtime"`
}

func (s *Server) handleListServices(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListProjectServices(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]serviceWithRuntime, 0, len(items))
	for _, sv := range items {
		rt := runner.ServiceRuntime{ServiceID: sv.ID, WorkspaceID: sv.WorkspaceID, Name: sv.Name, Status: "stopped"}
		if s.runner != nil {
			rt = s.runner.Status(sv.ID)
			rt.Name = sv.Name
			rt.WorkspaceID = sv.WorkspaceID
		}
		out = append(out, serviceWithRuntime{ProjectService: sv, Runtime: rt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpsertService(w http.ResponseWriter, r *http.Request) {
	var body store.ProjectService
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.WorkspaceID = r.PathValue("id")
	body.Name = strings.TrimSpace(body.Name)
	body.Command = strings.TrimSpace(body.Command)
	if body.Name == "" || body.Command == "" {
		writeErr(w, http.StatusBadRequest, "name and command are required")
		return
	}
	saved, err := s.store.UpsertProjectService(body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteService(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.runner != nil {
		_, _ = s.runner.Stop(id)
	}
	if err := s.store.DeleteProjectService(id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleStartService(w http.ResponseWriter, r *http.Request) {
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner manager unavailable")
		return
	}
	svc, err := s.store.GetProjectService(r.PathValue("id"))
	if err != nil || svc == nil {
		writeErr(w, http.StatusNotFound, "service not found")
		return
	}
	rt, err := s.runner.Start(*svc)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rt)
}

func (s *Server) handleStopService(w http.ResponseWriter, r *http.Request) {
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner manager unavailable")
		return
	}
	rt, err := s.runner.Stop(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rt)
}

func (s *Server) handleServiceLogs(w http.ResponseWriter, r *http.Request) {
	if s.runner == nil {
		writeJSON(w, http.StatusOK, map[string]any{"lines": []any{}})
		return
	}
	q := r.URL.Query()
	tail, _ := strconv.Atoi(q.Get("tail"))
	mode := strings.ToLower(strings.TrimSpace(q.Get("mode")))
	levelFilter := strings.ToLower(strings.TrimSpace(q.Get("level")))
	grep := strings.ToLower(strings.TrimSpace(q.Get("q")))
	id := r.PathValue("id")

	resp := map[string]any{
		"runtime": s.runner.Status(id),
	}
	if mode == "errors" {
		resp["error_report"] = s.runner.ErrorClusters(id, 3, 12)
		resp["lines"] = s.runner.Logs(id, 40)
		writeJSON(w, http.StatusOK, resp)
		return
	}
	lines := s.runner.Logs(id, tail)
	if levelFilter != "" || grep != "" {
		filtered := make([]runner.LogLine, 0, len(lines))
		for _, l := range lines {
			if levelFilter != "" && !strings.EqualFold(l.Level, levelFilter) {
				continue
			}
			if grep != "" && !strings.Contains(strings.ToLower(l.Text), grep) && !strings.Contains(strings.ToLower(l.TraceID), grep) {
				continue
			}
			filtered = append(filtered, l)
		}
		lines = filtered
	}
	resp["lines"] = lines
	writeJSON(w, http.StatusOK, resp)
}

// --- Custom Agent Client Adapters & Batch Link ---

func (s *Server) handleUpsertCustomAgent(w http.ResponseWriter, r *http.Request) {
	var body store.CustomAgentClient
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.ConfigPath = strings.TrimSpace(body.ConfigPath)
	if body.Name == "" || body.ConfigPath == "" {
		writeErr(w, http.StatusBadRequest, "name and config_path are required")
		return
	}
	saved, err := s.store.UpsertCustomAgentClient(body)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteCustomAgent(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteCustomAgentClient(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleLinkAllDetectedAgents(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkspaceID string `json:"workspace_id"`
		SyncSkill   bool   `json:"sync_skill"`
	}
	_ = decodeJSON(r, &in)

	wsID := strings.TrimSpace(in.WorkspaceID)
	if wsID == "" {
		if wss, _ := s.store.ListWorkspaces(); len(wss) > 0 {
			wsID = wss[0].ID
		}
	}
	if wsID == "" {
		writeErr(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	mcpURL := fmt.Sprintf("%s://%s/mcp", scheme, r.Host)

	customs := s.customAgentSpecs()
	clients := s.linker.DetectAllWithCustom(customs)

	linked := make([]string, 0)
	failed := make([]string, 0)
	for _, c := range clients {
		if !c.Detected || c.Linked {
			continue
		}
		rec, rawTok, err := s.store.CreateToken("auto-"+c.ID, wsID, policy.Scopes{
			RepoRead:       true,
			DBAliases:      []string{"*"},
			DBReadOnly:     true,
			RedisAliases:   []string{"*"},
			SearchAliases:  []string{"*"},
			SearchReadOnly: true,
			SSHAliases:     []string{"*"},
			SSHReadOnly:    true,
			DockerRead:     true,
			EnvSchema:      true,
		})
		if err != nil {
			failed = append(failed, c.Name+": "+err.Error())
			continue
		}
		if _, err := s.linker.LinkWithSkill(c.ID, mcpURL, rawTok, in.SyncSkill, s.renderDynamicSkill(), customs); err != nil {
			_ = s.store.DeleteToken(rec.ID)
			failed = append(failed, c.Name+": "+err.Error())
			continue
		}
		_ = s.store.DeleteTokensByNameExcept(rec.Name, rec.ID)
		linked = append(linked, c.Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"linked":  linked,
		"failed":  failed,
		"clients": s.linker.DetectAllWithCustom(customs),
	})
}
