package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/agentlink"
	"github.com/BuggerWang/devgent-box/internal/config"
	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	extconn "github.com/BuggerWang/devgent-box/internal/connectors/ext"
	searchconn "github.com/BuggerWang/devgent-box/internal/connectors/search"
	sshconn "github.com/BuggerWang/devgent-box/internal/connectors/ssh"
	"github.com/BuggerWang/devgent-box/internal/engine/codegraph"
	"github.com/BuggerWang/devgent-box/internal/engine/envvault"
	"github.com/BuggerWang/devgent-box/internal/engine/memory"
	"github.com/BuggerWang/devgent-box/internal/engine/runner"
	"github.com/BuggerWang/devgent-box/internal/engine/scm"
	"github.com/BuggerWang/devgent-box/internal/mcp"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

type Server struct {
	store       *store.Store
	vault       *vault.Vault
	ephemeral   *vault.EphemeralStore
	ssh         *sshconn.Manager
	db          *dbconn.Manager
	search      *searchconn.Manager
	ext         *extconn.Manager
	codegraph   *codegraph.Engine
	memory      *memory.Engine
	runner      *runner.Manager
	env         *envvault.Service
	bus         *telemetry.Bus
	mcpServer   *mcp.Server
	linker      *agentlink.Linker
	staticFS    fs.FS
	mux         *http.ServeMux
	allowRemote bool
}

func (s *Server) SetAllowRemote(v bool) {
	s.allowRemote = v
}

func NewServer(st *store.Store, v *vault.Vault, eph *vault.EphemeralStore, sshMgr *sshconn.Manager, dbMgr *dbconn.Manager, envSvc *envvault.Service, bus *telemetry.Bus, mcpSrv *mcp.Server, staticFS fs.FS) *Server {
	if eph == nil {
		eph = vault.NewEphemeralStore()
	}
	s := &Server{
		store:     st,
		vault:     v,
		ephemeral: eph,
		ssh:       sshMgr,
		db:        dbMgr,
		env:       envSvc,
		bus:       bus,
		mcpServer: mcpSrv,
		linker:    agentlink.NewDefaultLinker(),
		staticFS:  staticFS,
		mux:       http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func isAllowedLocalOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func isAllowedLocalHost(hostHeader string) bool {
	if hostHeader == "" {
		return true
	}
	h := strings.ToLower(strings.TrimSpace(hostHeader))
	// Strip port safely (handle IPv6 [::1]:7420)
	if strings.HasPrefix(h, "[") {
		if idx := strings.Index(h, "]"); idx > 0 {
			h = h[1:idx]
		}
	} else if idx := strings.LastIndex(h, ":"); idx > 0 {
		h = h[:idx]
	}
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Guard against DNS Rebinding attacks targeting local management APIs
		if !s.allowRemote && (strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp") && !isAllowedLocalHost(r.Host) {
			writeErr(w, http.StatusForbidden, "non-local Host header denied (DNS rebinding guard)")
			return
		}
		// Cap HTTP request body to 4MB to prevent memory exhaustion
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !isAllowedLocalOrigin(origin) {
				// Reject cross-origin browser requests from external websites (CSRF / DNS rebinding guard)
				if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" {
					writeErr(w, http.StatusForbidden, "cross-origin access denied")
					return
				}
			} else {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Mcp-Session-Id, Mcp-Protocol-Version")
				w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	// MCP Streamable HTTP endpoint
	s.mux.Handle("/mcp", s.mcpServer)

	// Health, Overview & Analytics
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/overview", s.handleOverview)
	s.mux.HandleFunc("GET /api/analytics", s.handleAnalytics)
	s.mux.HandleFunc("GET /api/events", s.handleSSE)

	// Workspaces & Project Bindings
	s.mux.HandleFunc("GET /api/workspaces", s.handleListWorkspaces)
	s.mux.HandleFunc("POST /api/workspaces", s.handleCreateWorkspace)
	s.mux.HandleFunc("PATCH /api/workspaces/{id}/codegraph", s.handleUpdateCodeGraph)
	s.mux.HandleFunc("DELETE /api/workspaces/{id}", s.handleDeleteWorkspace)
	s.mux.HandleFunc("GET /api/workspaces/{id}/bindings", s.handleListWorkspaceBindings)
	s.mux.HandleFunc("POST /api/workspaces/{id}/bindings", s.handleUpsertWorkspaceBinding)
	s.mux.HandleFunc("DELETE /api/bindings/{id}", s.handleDeleteWorkspaceBinding)

	// Git / SVN Evolution & Code Rules
	s.mux.HandleFunc("GET /api/workspaces/{id}/scm", s.handleSCMDashboard)
	s.mux.HandleFunc("GET /api/workspaces/{id}/scm/diff", s.handleSCMDiff)
	s.mux.HandleFunc("GET /api/workspaces/{id}/scm/branches", s.handleSCMBranches)
	s.mux.HandleFunc("POST /api/workspaces/{id}/scm/checkout", s.handleSCMCheckout)
	s.mux.HandleFunc("GET /api/workspaces/{id}/rules", s.handleListRules)
	s.mux.HandleFunc("POST /api/workspaces/{id}/rules", s.handleCreateRule)
	s.mux.HandleFunc("DELETE /api/rules/{id}", s.handleDeleteRule)

	// Global Shared Databases & Redis Pool (plus legacy workspace-prefixed aliases)
	s.mux.HandleFunc("GET /api/databases", s.handleListDatabases)
	s.mux.HandleFunc("POST /api/databases", s.handleCreateDatabase)
	s.mux.HandleFunc("GET /api/workspaces/{id}/databases", s.handleListDatabases)
	s.mux.HandleFunc("POST /api/workspaces/{id}/databases", s.handleCreateDatabase)
	s.mux.HandleFunc("PUT /api/databases/{id}", s.handleUpdateDatabase)
	s.mux.HandleFunc("POST /api/databases/test", s.handleTestUnsavedDatabase)
	s.mux.HandleFunc("POST /api/databases/{id}/test", s.handleTestSavedDatabase)
	s.mux.HandleFunc("GET /api/databases/{id}/metrics", s.handleDatabaseMetrics)
	s.mux.HandleFunc("GET /api/databases/{id}/databases", s.handleDatabaseCatalogs)
	s.mux.HandleFunc("GET /api/databases/{id}/schemas", s.handleDatabaseSchemas)
	s.mux.HandleFunc("GET /api/databases/{id}/tables", s.handleDatabaseTables)
	s.mux.HandleFunc("GET /api/databases/{id}/tables/{table}", s.handleDatabaseDescribeTable)
	s.mux.HandleFunc("POST /api/databases/{id}/query", s.handleDatabaseQuery)
	s.mux.HandleFunc("POST /api/databases/{id}/explain", s.handleDatabaseExplain)
	s.mux.HandleFunc("GET /api/databases/{id}/redis/scan", s.handleRedisScan)
	s.mux.HandleFunc("GET /api/databases/{id}/redis/key", s.handleRedisKeyDetail)
	s.mux.HandleFunc("PATCH /api/databases/{id}/note", s.handleUpdateDatabaseNote)
	s.mux.HandleFunc("DELETE /api/databases/{id}", s.handleDeleteDatabase)

	// Global Shared SSH Servers, Monitoring, Docker, SFTP & Web PTY
	s.mux.HandleFunc("GET /api/servers", s.handleListServers)
	s.mux.HandleFunc("POST /api/servers", s.handleCreateServer)
	s.mux.HandleFunc("GET /api/workspaces/{id}/servers", s.handleListServers)
	s.mux.HandleFunc("POST /api/workspaces/{id}/servers", s.handleCreateServer)
	s.mux.HandleFunc("PUT /api/servers/{id}", s.handleUpdateServer)
	s.mux.HandleFunc("GET /api/servers/import-ssh-config", s.handleImportSSHConfig)
	s.mux.HandleFunc("POST /api/servers/test", s.handleTestUnsavedServer)
	s.mux.HandleFunc("POST /api/servers/{id}/test", s.handleTestSavedServer)
	s.mux.HandleFunc("GET /api/servers/{id}/metrics", s.handleServerMetrics)
	s.mux.HandleFunc("GET /api/servers/{id}/docker", s.handleServerDockerPS)
	s.mux.HandleFunc("GET /api/servers/{id}/docker/{container}/logs", s.handleServerDockerLogs)
	s.mux.HandleFunc("GET /api/servers/{id}/sftp", s.handleServerSFTPList)
	s.mux.HandleFunc("GET /api/servers/{id}/sftp/read", s.handleServerSFTPRead)
	s.mux.HandleFunc("PATCH /api/servers/{id}/meta", s.handleUpdateServerMeta)
	s.mux.HandleFunc("DELETE /api/servers/{id}", s.handleDeleteServer)
	s.mux.HandleFunc("GET /api/servers/{id}/pty", s.handleSSHPTY)

	// Ephemeral Bastion Credentials (In-Memory TTL Only)
	s.mux.HandleFunc("GET /api/ephemeral/{id}", s.handleGetEphemeral)
	s.mux.HandleFunc("POST /api/ephemeral/{id}", s.handleSetEphemeral)
	s.mux.HandleFunc("DELETE /api/ephemeral/{id}", s.handleDeleteEphemeral)

	// .env & Secrets Vault
	s.mux.HandleFunc("GET /api/workspaces/{id}/env", s.handleListEnv)
	s.mux.HandleFunc("POST /api/workspaces/{id}/env", s.handleUpsertEnv)
	s.mux.HandleFunc("POST /api/workspaces/{id}/env/import", s.handleImportEnv)
	s.mux.HandleFunc("GET /api/workspaces/{id}/env/diff", s.handleDiffEnv)
	s.mux.HandleFunc("GET /api/workspaces/{id}/env/example", s.handleExportEnvExample)
	s.mux.HandleFunc("DELETE /api/env/{id}", s.handleDeleteEnv)

	// Tokens, Agent Auto-Linker, Skill Export & Audit
	s.mux.HandleFunc("GET /api/workspaces/{id}/tokens", s.handleListTokens)
	s.mux.HandleFunc("POST /api/workspaces/{id}/tokens", s.handleCreateToken)
	s.mux.HandleFunc("POST /api/tokens/{id}/revoke", s.handleRevokeToken)
	s.mux.HandleFunc("DELETE /api/tokens/{id}", s.handleDeleteToken)
	s.mux.HandleFunc("GET /api/agents/clients", s.handleListAgentClients)
	s.mux.HandleFunc("GET /api/agents/runtime", s.handleListRuntimeAgents)
	s.mux.HandleFunc("POST /api/agents/link", s.handleLinkAgentClient)
	s.mux.HandleFunc("POST /api/agents/unlink", s.handleUnlinkAgentClient)
	s.mux.HandleFunc("GET /api/audits", s.handleListAudits)
	s.mux.HandleFunc("GET /api/skill", s.handleGetSkill)

	// Extension routes: Local FS Picker, Elasticsearch/Solr, Project Profile, Runbooks, Local Runner
	s.registerExtensionRoutes()
	s.registerMemoryRoutes()
	s.registerStackRoutes()

	// Embedded SPA Frontend
	s.mux.Handle("/", s.handleSPA())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"vault_mode": s.vault.Mode(),
		"version":    config.Version,
	})
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if wsID == "global" {
		wsID = ""
	}
	stats, _ := s.store.GetAuditStats(wsID)
	audits, _ := s.store.ListAudits(wsID, 30)
	dbs, _ := s.store.ListDatabases(wsID)
	hosts, _ := s.store.ListSSHHosts(wsID)
	searchEngines, _ := s.store.ListSearchEngines()
	workspaces, _ := s.store.ListWorkspaces()
	envs, _ := s.store.ListEnvVars(wsID, "", false)
	tokens, _ := s.store.ListTokens(wsID)

	sqlCount, redisCount := 0, 0
	for _, d := range dbs {
		if d.Kind == "redis" {
			redisCount++
		} else {
			sqlCount++
		}
	}
	activeTokens := 0
	for _, t := range tokens {
		if !t.Revoked {
			activeTokens++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"audit_stats": stats,
		"recent_logs": audits,
		"counts": map[string]int{
			"sql":           sqlCount,
			"redis":         redisCount,
			"search":        len(searchEngines),
			"ssh":           len(hosts),
			"workspaces":    len(workspaces),
			"env_vars":      len(envs),
			"active_tokens": activeTokens,
		},
		"vault_mode": s.vault.Mode(),
	})
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, cancel := s.bus.Subscribe(32)
	defer cancel()

	_, _ = fmt.Fprint(w, "event: ready\ndata: {\"ok\":true}\n\n")
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			b, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(b))
			flusher.Flush()
		}
	}
}

// --- Workspaces ---

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListWorkspaces()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	var in store.Workspace
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.Path = strings.TrimSpace(in.Path)
	if in.Path == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	if in.Name == "" {
		in.Name = filepath.Base(in.Path)
	}
	in.VCSKind = scm.DetectVCS(in.Path)
	created, err := s.store.CreateWorkspace(in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateCodeGraph(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Mode    string `json:"codegraph_mode"`
		Runtime string `json:"codegraph_runtime"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.Mode != "builtin" && in.Mode != "external" {
		in.Mode = "builtin"
	}
	if err := s.store.UpdateWorkspaceCodeGraph(r.PathValue("id"), in.Mode, in.Runtime); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "codegraph_mode": in.Mode})
}

func (s *Server) handleDeleteWorkspace(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteWorkspace(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListWorkspaceBindings(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListWorkspaceBindings(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleUpsertWorkspaceBinding(w http.ResponseWriter, r *http.Request) {
	var in store.WorkspaceBinding
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.WorkspaceID = r.PathValue("id")
	if (in.ResourceType != "database" && in.ResourceType != "ssh" && in.ResourceType != "search") || strings.TrimSpace(in.ResourceID) == "" {
		writeErr(w, http.StatusBadRequest, "resource_type (database|ssh|search) and resource_id are required")
		return
	}
	saved, err := s.store.UpsertWorkspaceBinding(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteWorkspaceBinding(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteWorkspaceBinding(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- SCM & Rules ---

func (s *Server) handleSCMDashboard(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	dash := scm.BuildDashboard(r.Context(), ws.Path, 200)
	writeJSON(w, http.StatusOK, dash)
}

func (s *Server) handleSCMDiff(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	hash := r.URL.Query().Get("hash")
	diff, err := scm.GetCommitDiff(r.Context(), ws.Path, hash)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"hash": hash, "diff": diff})
}

func (s *Server) handleSCMBranches(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	res := scm.ListBranches(r.Context(), ws.Path)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSCMCheckout(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var in struct {
		Branch string `json:"branch"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	res, err := scm.CheckoutBranch(r.Context(), ws.Path, in.Branch)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListCodeRules(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Server) handleCreateRule(w http.ResponseWriter, r *http.Request) {
	var in store.CodeRule
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.WorkspaceID = r.PathValue("id")
	if strings.TrimSpace(in.ScopeGlob) == "" || strings.TrimSpace(in.Content) == "" {
		writeErr(w, http.StatusBadRequest, "scope_glob and content are required")
		return
	}
	created, err := s.store.CreateCodeRule(in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	_ = s.store.DeleteCodeRule(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Databases & Redis ---

func (s *Server) handleListDatabases(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAllDatabases()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateDatabase(w http.ResponseWriter, r *http.Request) {
	var in store.DatabaseConfig
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.WorkspaceID = "global"
	if strings.TrimSpace(in.Alias) == "" || strings.TrimSpace(in.Kind) == "" {
		writeErr(w, http.StatusBadRequest, "alias and kind are required")
		return
	}
	if existing, _ := s.store.GetDatabaseByAlias("", in.Alias); existing != nil {
		writeErr(w, http.StatusConflict, fmt.Sprintf("database alias %q already exists", in.Alias))
		return
	}
	created, err := s.store.CreateDatabase(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Pre-warm L1 schema directory cache asynchronously for SQL engines
	if created.Kind != "redis" {
		id := created.ID
		go func() {
			if full, err := s.store.GetDatabaseWithSecret(id); err == nil && full != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				_, _ = s.db.ListSchemas(ctx, full, "", 1, true)
			}
		}()
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateDatabase(w http.ResponseWriter, r *http.Request) {
	var in store.DatabaseConfig
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.ID = r.PathValue("id")
	if strings.TrimSpace(in.Alias) == "" || strings.TrimSpace(in.Kind) == "" {
		writeErr(w, http.StatusBadRequest, "alias and kind are required")
		return
	}
	updated, err := s.store.UpdateDatabase(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.invalidateDatabaseAndNotify(updated.ID)
	if updated.Kind != "redis" {
		id := updated.ID
		go func() {
			if full, err := s.store.GetDatabaseWithSecret(id); err == nil && full != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				_, _ = s.db.ListSchemas(ctx, full, "", 1, true)
			}
		}()
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDatabaseCatalogs(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "database not found")
		return
	}
	search := r.URL.Query().Get("search")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 80
	}
	refresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
	res, err := s.db.ListDatabases(r.Context(), cfg, search, limit, refresh)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDatabaseSchemas(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "database not found")
		return
	}
	if targetDB := r.URL.Query().Get("database"); targetDB != "" {
		cfg, err = dbconn.WithDatabase(cfg, targetDB)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	search := r.URL.Query().Get("search")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 60
	}
	refresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
	res, err := s.db.ListSchemas(r.Context(), cfg, search, limit, refresh)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDatabaseDescribeTable(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "database not found")
		return
	}
	if targetDB := r.URL.Query().Get("database"); targetDB != "" {
		cfg, err = dbconn.WithDatabase(cfg, targetDB)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	schema := r.URL.Query().Get("schema")
	cols, err := s.db.DescribeTable(r.Context(), cfg, schema, r.PathValue("table"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cols)
}

func (s *Server) handleDatabaseExplain(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "database not found")
		return
	}
	var in struct {
		SQL      string `json:"sql"`
		Database string `json:"database"`
		Schema   string `json:"schema"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.Database != "" {
		cfg, err = dbconn.WithDatabase(cfg, in.Database)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	plan, err := s.db.Explain(r.Context(), cfg, in.Schema, in.SQL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"plan": plan})
}

func (s *Server) handleTestUnsavedDatabase(w http.ResponseWriter, r *http.Request) {
	var in store.DatabaseConfig
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.ID != "" {
		if in.Password == "" && !in.ClearPassword {
			if existing, err := s.store.GetDatabaseWithSecret(in.ID); err == nil && existing != nil {
				in.Password = existing.Password
			}
		}
		// Always test with a clean ephemeral connection so unsaved edits never reuse or pollute pooled handles
		in.ID = ""
	}
	writeJSON(w, http.StatusOK, s.db.TestConnection(r.Context(), &in))
}

func (s *Server) handleTestSavedDatabase(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "database not found")
		return
	}
	writeJSON(w, http.StatusOK, s.db.TestConnection(r.Context(), cfg))
}

func (s *Server) handleDatabaseMetrics(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "database not found")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
	if cfg.Kind == "redis" {
		var res dbconn.RedisMetricsResponse
		if refresh {
			res, err = s.db.GetRedisMetrics(r.Context(), cfg)
		} else {
			res, err = s.db.GetRedisMetricsCached(r.Context(), cfg, 12*time.Second)
		}
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}
	if targetDB := r.URL.Query().Get("database"); targetDB != "" {
		cfg, err = dbconn.WithDatabase(cfg, targetDB)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	var res dbconn.DBMetricsResponse
	if refresh {
		res, err = s.db.GetDBMetrics(r.Context(), cfg)
	} else {
		res, err = s.db.GetDBMetricsCached(r.Context(), cfg, 12*time.Second)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDatabaseTables(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "database not found")
		return
	}
	if targetDB := r.URL.Query().Get("database"); targetDB != "" {
		cfg, err = dbconn.WithDatabase(cfg, targetDB)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	schema := r.URL.Query().Get("schema")
	refresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
	res, err := s.db.ListTablesCached(r.Context(), cfg, schema, refresh)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDatabaseQuery(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil {
		writeErr(w, http.StatusNotFound, "database not found")
		return
	}
	var in struct {
		SQL      string `json:"sql"`
		Database string `json:"database"`
		Schema   string `json:"schema"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.Database != "" {
		cfg, err = dbconn.WithDatabase(cfg, in.Database)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	res, err := s.db.QueryReadOnly(r.Context(), cfg, in.Schema, in.SQL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRedisScan(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil || cfg.Kind != "redis" {
		writeErr(w, http.StatusNotFound, "redis instance not found")
		return
	}
	if dbParam := strings.TrimSpace(r.URL.Query().Get("db")); dbParam != "" {
		if n, err := strconv.Atoi(dbParam); err == nil && n >= 0 && n <= 15 {
			cp := *cfg
			cp.DBName = strconv.Itoa(n)
			cfg = &cp
		}
	}
	pattern := r.URL.Query().Get("pattern")
	cursor, _ := strconv.ParseUint(r.URL.Query().Get("cursor"), 10, 64)
	count, _ := strconv.ParseInt(r.URL.Query().Get("count"), 10, 64)
	if count <= 0 || count > 200 {
		count = 60
	}
	res, err := s.db.RedisScanWithPreview(r.Context(), cfg, pattern, cursor, count, r.URL.Query().Get("preview") != "false")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRedisKeyDetail(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDatabaseWithSecret(r.PathValue("id"))
	if err != nil || cfg == nil || cfg.Kind != "redis" {
		writeErr(w, http.StatusNotFound, "redis instance not found")
		return
	}
	if dbParam := strings.TrimSpace(r.URL.Query().Get("db")); dbParam != "" {
		if n, err := strconv.Atoi(dbParam); err == nil && n >= 0 && n <= 15 {
			cp := *cfg
			cp.DBName = strconv.Itoa(n)
			cfg = &cp
		}
	}
	key := r.URL.Query().Get("key")
	if key == "" {
		writeErr(w, http.StatusBadRequest, "key is required")
		return
	}
	detail, err := s.db.RedisGetKey(r.Context(), cfg, key)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleUpdateDatabaseNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note          string   `json:"note"`
		MaskedColumns []string `json:"masked_columns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.store.UpdateDatabaseNote(r.PathValue("id"), in.Note, in.MaskedColumns); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteDatabase(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	_ = s.store.DeleteDatabase(id)
	s.invalidateDatabaseAndNotify(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- SSH Servers & Docker ---

func (s *Server) handleListServers(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAllSSHHosts()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	in := store.SSHHost{ReadOnly: true}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.WorkspaceID = "global"
	if existing, _ := s.store.GetSSHHostByAlias("", in.Alias); existing != nil {
		writeErr(w, http.StatusConflict, fmt.Sprintf("SSH alias %q already exists", in.Alias))
		return
	}
	if strings.TrimSpace(in.Alias) == "" || strings.TrimSpace(in.Host) == "" || strings.TrimSpace(in.Username) == "" {
		writeErr(w, http.StatusBadRequest, "alias, host, and username are required")
		return
	}
	created, err := s.store.CreateSSHHost(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateServer(w http.ResponseWriter, r *http.Request) {
	in := store.SSHHost{ReadOnly: true}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.ID = r.PathValue("id")
	if strings.TrimSpace(in.Alias) == "" || strings.TrimSpace(in.Host) == "" || strings.TrimSpace(in.Username) == "" {
		writeErr(w, http.StatusBadRequest, "alias, host, and username are required")
		return
	}
	updated, err := s.store.UpdateSSHHost(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.invalidateServerCascadeAndNotify(in.ID)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleGetEphemeral(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.ephemeral.Status(r.PathValue("id")))
}

func (s *Server) handleSetEphemeral(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Secret     string `json:"secret"`
		TTLMinutes int    `json:"ttl_minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if strings.TrimSpace(in.Secret) == "" {
		writeErr(w, http.StatusBadRequest, "secret is required")
		return
	}
	if in.TTLMinutes <= 0 || in.TTLMinutes > 1440 {
		in.TTLMinutes = 240
	}
	id := r.PathValue("id")
	st := s.ephemeral.Set(id, in.Secret, time.Duration(in.TTLMinutes)*time.Minute)
	s.invalidateEphemeralCascade(id)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleDeleteEphemeral(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.ephemeral.Delete(id)
	s.invalidateEphemeralCascade(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleImportSSHConfig(w http.ResponseWriter, r *http.Request) {
	hosts, err := sshconn.ParseLocalSSHConfig()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hosts)
}

func (s *Server) handleTestUnsavedServer(w http.ResponseWriter, r *http.Request) {
	var in store.SSHHost
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	writeJSON(w, http.StatusOK, s.ssh.TestConnection(r.Context(), &in))
}

func (s *Server) handleTestSavedServer(w http.ResponseWriter, r *http.Request) {
	h, err := s.store.GetSSHHostWithSecret(r.PathValue("id"))
	if err != nil || h == nil {
		writeErr(w, http.StatusNotFound, "server not found")
		return
	}
	res := s.ssh.TestConnection(r.Context(), h)
	if res.OK && res.Fingerprint != "" && h.Fingerprint == "" {
		_ = s.store.UpdateSSHHostMeta(h.ID, res.Fingerprint, h.Note, nil)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleServerMetrics(w http.ResponseWriter, r *http.Request) {
	h, err := s.store.GetSSHHostWithSecret(r.PathValue("id"))
	if err != nil || h == nil {
		writeErr(w, http.StatusNotFound, "server not found")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
	var res sshconn.HostMetricsResponse
	if refresh {
		res, err = s.ssh.CollectMetrics(r.Context(), h)
	} else {
		res, err = s.ssh.CollectMetricsCached(r.Context(), h, 12*time.Second)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleServerDockerPS(w http.ResponseWriter, r *http.Request) {
	h, err := s.store.GetSSHHostWithSecret(r.PathValue("id"))
	if err != nil || h == nil {
		writeErr(w, http.StatusNotFound, "server not found")
		return
	}
	list, err := s.ssh.ListDockerContainers(r.Context(), h)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleServerDockerLogs(w http.ResponseWriter, r *http.Request) {
	h, err := s.store.GetSSHHostWithSecret(r.PathValue("id"))
	if err != nil || h == nil {
		writeErr(w, http.StatusNotFound, "server not found")
		return
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	logs, err := s.ssh.DockerLogs(r.Context(), h, r.PathValue("container"), tail)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": logs})
}

func (s *Server) handleServerSFTPList(w http.ResponseWriter, r *http.Request) {
	h, err := s.store.GetSSHHostWithSecret(r.PathValue("id"))
	if err != nil || h == nil {
		writeErr(w, http.StatusNotFound, "server not found")
		return
	}
	dir := r.URL.Query().Get("path")
	if r.URL.Query().Get("dirs_only") == "1" {
		if dir == "" {
			if len(h.AllowedRoots) > 0 {
				dir = h.AllowedRoots[0]
			} else {
				dir = "/"
			}
		}
		cleanDir, entries, err := s.ssh.SFTPListDirs(r.Context(), h, dir)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": cleanDir, "entries": entries})
		return
	}
	if dir == "" {
		if len(h.AllowedRoots) > 0 {
			dir = h.AllowedRoots[0]
		} else {
			dir = "/"
		}
	}
	entries, err := s.ssh.SFTPList(r.Context(), h, dir)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": dir, "entries": entries})
}

func (s *Server) handleServerSFTPRead(w http.ResponseWriter, r *http.Request) {
	h, err := s.store.GetSSHHostWithSecret(r.PathValue("id"))
	if err != nil || h == nil {
		writeErr(w, http.StatusNotFound, "server not found")
		return
	}
	rpath := r.URL.Query().Get("path")
	data, trunc, err := s.ssh.SFTPReadFile(r.Context(), h, rpath, 128*1024)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": rpath, "truncated": trunc, "content": string(data)})
}

func (s *Server) handleUpdateServerMeta(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Fingerprint  string   `json:"fingerprint"`
		Note         string   `json:"note"`
		AllowedRoots []string `json:"allowed_roots"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.store.UpdateSSHHostMeta(id, in.Fingerprint, in.Note, in.AllowedRoots); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.invalidateServerCascadeAndNotify(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// Capture cascade host set before deleting the row so child JumpHostID links are still visible
	var affected []string
	if s.ssh != nil {
		affected = s.ssh.InvalidateHostCascade(id)
	}
	_ = s.store.DeleteSSHHost(id)
	if s.db != nil && len(affected) > 0 {
		s.db.InvalidateByTunnelHosts(affected)
	}
	if s.search != nil && len(affected) > 0 {
		s.search.InvalidateByTunnelHosts(affected)
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- .env Vault ---

func (s *Server) handleListEnv(w http.ResponseWriter, r *http.Request) {
	envName := r.URL.Query().Get("env")
	list, err := s.store.ListEnvVars(r.PathValue("id"), envName, false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleUpsertEnv(w http.ResponseWriter, r *http.Request) {
	var in store.EnvVar
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.WorkspaceID = r.PathValue("id")
	if strings.TrimSpace(in.EnvName) == "" || strings.TrimSpace(in.VarKey) == "" {
		writeErr(w, http.StatusBadRequest, "env_name and var_key are required")
		return
	}
	saved, err := s.store.UpsertEnvVar(in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleImportEnv(w http.ResponseWriter, r *http.Request) {
	var in struct {
		EnvName string `json:"env_name"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.EnvName == "" {
		in.EnvName = "dev"
	}
	n, err := s.env.ImportDotEnv(r.PathValue("id"), in.EnvName, in.Content)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": n, "env_name": in.EnvName})
}

func (s *Server) handleDiffEnv(w http.ResponseWriter, r *http.Request) {
	a := r.URL.Query().Get("a")
	b := r.URL.Query().Get("b")
	if a == "" {
		a = "dev"
	}
	if b == "" {
		b = "staging"
	}
	diff, err := s.env.Diff(r.PathValue("id"), a, b)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleExportEnvExample(w http.ResponseWriter, r *http.Request) {
	envName := r.URL.Query().Get("env")
	if envName == "" {
		envName = "dev"
	}
	txt, err := s.env.ExportExample(r.PathValue("id"), envName)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"content": txt})
}

func (s *Server) handleDeleteEnv(w http.ResponseWriter, r *http.Request) {
	_ = s.store.DeleteEnvVar(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Tokens, Audits & Official Skill ---

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListTokens(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string        `json:"name"`
		Scopes policy.Scopes `json:"scopes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeErr(w, http.StatusBadRequest, "token name is required")
		return
	}
	rec, raw, err := s.store.CreateToken(in.Name, r.PathValue("id"), in.Scopes)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"record": rec, "raw_token": raw})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RevokeToken(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteToken(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListAudits(w http.ResponseWriter, r *http.Request) {
	wsID := r.URL.Query().Get("workspace_id")
	toolName := r.URL.Query().Get("tool")
	clientName := r.URL.Query().Get("client")
	datePrefix := r.URL.Query().Get("date")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.store.ListAuditsFiltered(wsID, toolName, clientName, datePrefix, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetSkill(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"filename": "SKILL.md",
		"content":  s.renderDynamicSkill(),
	})
}

// --- Analytics & Agent Auto-Linker ---

func (s *Server) handleAnalytics(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if wsID == "global" {
		wsID = ""
	}
	rangeKey := r.URL.Query().Get("range")
	analytics, err := s.store.GetAuditAnalytics(wsID, rangeKey)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	cacheStats := s.db.CacheStats()
	writeJSON(w, http.StatusOK, map[string]any{
		"analytics":   analytics,
		"cache_stats": cacheStats,
	})
}

func (s *Server) customAgentSpecs() []agentlink.CustomSpec {
	rows, _ := s.store.ListCustomAgentClients()
	out := make([]agentlink.CustomSpec, 0, len(rows))
	for _, r := range rows {
		out = append(out, agentlink.CustomSpec{
			ID:          r.ID,
			Name:        r.Name,
			Format:      r.Format,
			ConfigPath:  r.ConfigPath,
			RootKey:     r.RootKey,
			URLField:    r.URLField,
			TypeValue:   r.TypeValue,
			SkillPath:   r.SkillPath,
			EnabledFlag: r.EnabledFlag,
		})
	}
	return out
}

func (s *Server) handleListAgentClients(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.linker.DetectAllWithCustom(s.customAgentSpecs()))
}

func (s *Server) handleListRuntimeAgents(w http.ResponseWriter, r *http.Request) {
	wsID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if wsID == "global" {
		wsID = ""
	}
	live := s.mcpServer.ActiveSessions(wsID)
	hist, _ := s.store.ListHistoricalAgents(wsID)

	merged := map[string]store.AgentRuntimeSummary{}
	order := make([]string, 0)
	addOrMerge := func(item store.AgentRuntimeSummary, preferLive bool) {
		key := strings.ToLower(item.ClientName + "|" + item.TokenName)
		if existing, ok := merged[key]; ok {
			if preferLive {
				existing.Online = existing.Online || item.Online
				if item.ClientVersion != "" {
					existing.ClientVersion = item.ClientVersion
				}
				if item.LastSeenAt > existing.LastSeenAt {
					existing.LastSeenAt = item.LastSeenAt
					if item.LastTool != "" {
						existing.LastTool = item.LastTool
						existing.LastTarget = item.LastTarget
					}
				}
				if item.Calls > existing.Calls {
					existing.Calls = item.Calls
					existing.DenyCalls = item.DenyCalls
					existing.EstTokens = item.EstTokens
				}
			} else {
				// Historical audit totals enrich newly connected live session
				if item.Calls > existing.Calls {
					existing.Calls = item.Calls
					existing.DenyCalls = item.DenyCalls
					existing.EstTokens = item.EstTokens
				}
				if existing.LastTool == "" && item.LastTool != "" {
					existing.LastTool = item.LastTool
					existing.LastTarget = item.LastTarget
				}
			}
			merged[key] = existing
			return
		}
		merged[key] = item
		order = append(order, key)
	}

	for _, l := range live {
		addOrMerge(l, true)
	}
	for _, h := range hist {
		addOrMerge(h, false)
	}
	out := make([]store.AgentRuntimeSummary, 0, len(order))
	for _, k := range order {
		out = append(out, merged[k])
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleLinkAgentClient(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID    string `json:"client_id"`
		WorkspaceID string `json:"workspace_id"`
		RawToken    string `json:"raw_token"`
		MCPURL      string `json:"mcp_url"`
		SyncSkill   bool   `json:"sync_skill"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if strings.TrimSpace(in.ClientID) == "" {
		writeErr(w, http.StatusBadRequest, "client_id is required")
		return
	}
	mcpURL := strings.TrimSpace(in.MCPURL)
	if mcpURL == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		mcpURL = fmt.Sprintf("%s://%s/mcp", scheme, r.Host)
	}

	rawToken := strings.TrimSpace(in.RawToken)
	var issuedRecord *store.TokenRecord
	if rawToken == "" {
		wsID := strings.TrimSpace(in.WorkspaceID)
		if wsID == "" {
			wss, _ := s.store.ListWorkspaces()
			if len(wss) > 0 {
				wsID = wss[0].ID
			} else {
				wsID = "global"
			}
		}
		rec, raw, err := s.store.CreateToken("auto-"+in.ClientID, wsID, policy.Scopes{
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
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		rawToken = raw
		issuedRecord = &rec
	}

	status, err := s.linker.LinkWithSkill(in.ClientID, mcpURL, rawToken, in.SyncSkill, s.renderDynamicSkill(), s.customAgentSpecs())
	if err != nil {
		if issuedRecord != nil {
			_ = s.store.DeleteToken(issuedRecord.ID)
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Replace any previous auto-<client> tokens so updating config never piles up duplicate tokens.
	if issuedRecord != nil {
		_ = s.store.DeleteTokensByNameExcept(issuedRecord.Name, issuedRecord.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"client":       status,
		"issued_token": issuedRecord,
	})
}

func (s *Server) handleUnlinkAgentClient(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID    string `json:"client_id"`
		RemoveSkill bool   `json:"remove_skill"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	status, err := s.linker.UnlinkWithCustom(in.ClientID, in.RemoveSkill, s.customAgentSpecs())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Clean up auto-issued token(s) for the unlinked client so stale credentials don't linger.
	_ = s.store.DeleteTokensByNameExcept("auto-"+strings.TrimSpace(in.ClientID), "")
	writeJSON(w, http.StatusOK, map[string]any{"client": status})
}

// --- Embedded SPA ---

func (s *Server) handleSPA() http.Handler {
	if s.staticFS == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "UI assets not embedded", http.StatusNotFound)
		})
	}
	fileServer := http.FileServer(http.FS(s.staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" {
			clean = "index.html"
		}
		if f, err := s.staticFS.Open(clean); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		// Fallback to index.html for client-side routes
		index, err := fs.ReadFile(s.staticFS, "index.html")
		if err != nil {
			http.Error(w, "frontend bundle not built yet (run `make build`)", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
