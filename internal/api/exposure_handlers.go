package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/BuggerWang/devgent-box/internal/kernel"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/skills"
)

func (s *Server) registerExposureRoutes() {
	s.mux.HandleFunc("GET /api/modules", s.handleGetModules)
	s.mux.HandleFunc("PUT /api/modules", s.handleUpdateModules)
	s.mux.HandleFunc("GET /api/mcp/exposure", s.handleGetMCPExposure)
	s.mux.HandleFunc("PUT /api/mcp/exposure", s.handleUpdateMCPExposure)
	s.mux.HandleFunc("POST /api/agents/sync-skills", s.handleSyncAllSkills)
	s.mux.HandleFunc("GET /api/analytics/tools", s.handleToolObservability)
	s.mux.HandleFunc("GET /api/audit/storage", s.handleGetAuditStorage)
	s.mux.HandleFunc("POST /api/audit/compact", s.handleCompactAuditPayloads)
	s.mux.HandleFunc("GET /api/workspaces/{id}/rules-sync", s.handleGetRulesSyncStatus)
	s.mux.HandleFunc("POST /api/workspaces/{id}/rules-sync", s.handleSyncWorkspaceRules)
	s.mux.HandleFunc("GET /api/agents/{id}/inventory", s.handleInspectClientInventory)
	s.mux.HandleFunc("POST /api/agents/{id}/mcp/toggle", s.handleToggleClientMCP)
	s.mux.HandleFunc("POST /api/agents/{id}/mcp/adopt", s.handleAdoptClientMCP)
}

func (s *Server) handleGetAuditStorage(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.GetAuditStorageStats()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleCompactAuditPayloads(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OlderThanDays int  `json:"older_than_days"`
		Vacuum        bool `json:"vacuum"`
	}
	_ = decodeJSON(r, &in)
	cleared, freed, err := s.store.CompactAuditPayloads(in.OlderThanDays, in.Vacuum)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	st, _ := s.store.GetAuditStorageStats()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"cleared_rows": cleared,
		"freed_bytes":  freed,
		"storage":      st,
	})
}

func (s *Server) handleToolObservability(w http.ResponseWriter, r *http.Request) {
	wsID := r.URL.Query().Get("workspace_id")
	rangeKey := r.URL.Query().Get("range")
	rep, err := s.store.GetToolObservability(wsID, rangeKey)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func defaultFullReadScopes() policy.Scopes {
	return policy.Scopes{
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
	}
}

func (s *Server) buildModulesPayload() map[string]any {
	reg := s.mcpServer.Modules()
	snap := reg.Snapshot()
	ms := s.store.GetModuleSettings()
	needsOnboarding := !ms.Configured && !s.store.HasConfiguredInfraAssets()
	return map[string]any{
		"profile":          snap.Profile,
		"enabled":          snap.Enabled,
		"disabled":         snap.Disabled,
		"modules":          snap.Modules,
		"profiles":         snap.Profiles,
		"configured":       ms.Configured,
		"needs_onboarding": needsOnboarding,
		"exposure":         s.mcpServer.ExposureSummary(defaultFullReadScopes(), ""),
	}
}

func (s *Server) handleGetModules(w http.ResponseWriter, r *http.Request) {
	if s.mcpServer == nil {
		writeErr(w, http.StatusServiceUnavailable, "mcp server unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.buildModulesPayload())
}

func (s *Server) handleUpdateModules(w http.ResponseWriter, r *http.Request) {
	if s.mcpServer == nil {
		writeErr(w, http.StatusServiceUnavailable, "mcp server unavailable")
		return
	}
	var in struct {
		Profile string   `json:"profile"`
		Enabled []string `json:"enabled"`
		Toggle  *struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		} `json:"toggle"`
		SyncSkills bool `json:"sync_skills"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	reg := s.mcpServer.Modules()
	switch {
	case in.Toggle != nil && strings.TrimSpace(in.Toggle.ID) != "":
		reg.SetEnabled(kernel.ModuleID(strings.ToLower(strings.TrimSpace(in.Toggle.ID))), in.Toggle.Enabled)
	case strings.TrimSpace(in.Profile) != "" && strings.ToLower(strings.TrimSpace(in.Profile)) != "custom":
		if !reg.ApplyProfile(in.Profile) {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("unknown module profile %q", in.Profile))
			return
		}
	case in.Enabled != nil:
		reg.ApplyStrings(in.Enabled)
	default:
		// Confirming current selection (e.g. dismissing first-run onboarding with current defaults).
	}

	snap := reg.Snapshot()
	if _, err := s.store.SaveModuleSettings(snap.Profile, reg.EnabledStrings()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var synced []string
	if in.SyncSkills && s.linker != nil {
		synced, _ = s.linker.SyncAllLinkedSkills(s.renderDynamicSkill(), s.customAgentSpecs())
	}
	s.notifyMCPCatalogChanged()

	resp := s.buildModulesPayload()
	resp["synced_skills"] = synced
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetMCPExposure(w http.ResponseWriter, r *http.Request) {
	if s.mcpServer == nil {
		writeErr(w, http.StatusServiceUnavailable, "mcp server unavailable")
		return
	}
	kit := r.URL.Query().Get("kit")
	summary := s.mcpServer.ExposureSummary(defaultFullReadScopes(), kit)
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleUpdateMCPExposure(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Mode       string `json:"mode"`
		SyncSkills bool   `json:"sync_skills"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if _, err := s.store.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: in.Mode}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var synced []string
	if in.SyncSkills && s.linker != nil {
		synced, _ = s.linker.SyncAllLinkedSkills(s.renderDynamicSkill(), s.customAgentSpecs())
	}
	s.notifyMCPCatalogChanged()
	summary := s.mcpServer.ExposureSummary(defaultFullReadScopes(), "")
	writeJSON(w, http.StatusOK, map[string]any{
		"exposure":      summary,
		"synced_skills": synced,
	})
}

func (s *Server) handleSyncAllSkills(w http.ResponseWriter, r *http.Request) {
	customs := s.customAgentSpecs()
	skillMD := s.renderDynamicSkill()
	synced, failed := s.linker.SyncAllLinkedSkills(skillMD, customs)
	writeJSON(w, http.StatusOK, map[string]any{
		"synced":  synced,
		"failed":  failed,
		"clients": s.linker.DetectAllWithCustom(customs),
		"content": skillMD,
	})
}

// renderDynamicSkill compiles a lean, mode-aware & module-aware SKILL.md tailored to the user's
// active exposure mode, enabled modules, and live configured assets (names only, zero secrets).
func (s *Server) renderDynamicSkill() string {
	if s.store == nil {
		return strings.TrimRight(skills.OfficialSkillMarkdown, "\n") + "\n"
	}

	modEnabled := func(id kernel.ModuleID) bool {
		if s.mcpServer == nil || s.mcpServer.Modules() == nil {
			return true
		}
		return s.mcpServer.Modules().IsEnabled(id)
	}

	mode := s.store.GetMCPExposureSettings().Mode
	if mode == "" {
		mode = "adaptive"
	}

	dbs, _ := s.store.ListDatabases("")
	ses, _ := s.store.ListSearchEngines()
	hosts, _ := s.store.ListSSHHosts("")
	allCustomTools, _ := s.store.ListCustomTools()
	allUpstreams, _ := s.store.ListUpstreamMCPs()

	var sqlDBs, redisDBs []store.DatabaseConfig
	hasWritableSQL := false
	for _, d := range dbs {
		if strings.EqualFold(d.Kind, "redis") {
			redisDBs = append(redisDBs, d)
		} else {
			sqlDBs = append(sqlDBs, d)
			if !d.ReadOnly {
				hasWritableSQL = true
			}
		}
	}

	var enabledTools []store.CustomTool
	for _, ct := range allCustomTools {
		if ct.Enabled {
			enabledTools = append(enabledTools, ct)
		}
	}
	var enabledUpstreams []store.UpstreamMCP
	hasLazyUpstream := false
	for _, u := range allUpstreams {
		if !u.Enabled {
			continue
		}
		enabledUpstreams = append(enabledUpstreams, u)
		if u.ExposeMode == "lazy" {
			hasLazyUpstream = true
		}
	}

	hasSQL := modEnabled(kernel.ModuleData) && len(sqlDBs) > 0
	hasRedis := modEnabled(kernel.ModuleData) && len(redisDBs) > 0
	hasSearch := modEnabled(kernel.ModuleData) && len(ses) > 0
	hasSSH := modEnabled(kernel.ModuleOps) && len(hosts) > 0
	hasServices := modEnabled(kernel.ModuleRuntime) && s.store.CountProjectServices() > 0
	hasEnvVars := modEnabled(kernel.ModuleWorkflow) && s.store.CountEnvVars() > 0
	hasCode := modEnabled(kernel.ModuleCode)
	hasWorkflow := modEnabled(kernel.ModuleWorkflow)
	hasMemory := modEnabled(kernel.ModuleMemory)

	joinLimited := func(items []string, sep string, limit int) string {
		if len(items) == 0 {
			return ""
		}
		if limit <= 0 || len(items) <= limit {
			return strings.Join(items, sep)
		}
		return fmt.Sprintf("%s%s+%d", strings.Join(items[:limit], sep), sep, len(items)-limit)
	}

	// --- Layer 1: High-signal bilingual frontmatter trigger index ---
	var triggers []string
	if hasCode {
		triggers = append(triggers, "代码图谱")
	}
	if hasMemory {
		triggers = append(triggers, "跨会话记忆")
	}
	if len(enabledTools) > 0 {
		tNames := make([]string, 0, len(enabledTools))
		for _, ct := range enabledTools {
			if ct.Title != "" {
				tNames = append(tNames, fmt.Sprintf("%s(%s)", ct.Title, ct.Name))
			} else {
				tNames = append(tNames, ct.Name)
			}
		}
		triggers = append(triggers, joinLimited(tNames, "、", 6))
	}
	if hasSQL || hasRedis {
		names := make([]string, 0, len(sqlDBs)+len(redisDBs))
		for _, d := range sqlDBs {
			names = append(names, d.Alias)
		}
		for _, d := range redisDBs {
			names = append(names, d.Alias)
		}
		triggers = append(triggers, "数据库("+joinLimited(names, "/", 10)+")")
	}
	if hasSearch {
		names := make([]string, 0, len(ses))
		for _, se := range ses {
			names = append(names, se.Alias)
		}
		triggers = append(triggers, "ES/Solr("+joinLimited(names, "/", 4)+")")
	}
	if hasSSH {
		names := make([]string, 0, len(hosts))
		for _, h := range hosts {
			names = append(names, h.Alias)
		}
		triggers = append(triggers, "服务器/Docker("+joinLimited(names, "/", 4)+")")
	}

	desc := "Pre-authenticated local gateway for configured databases, Redis, ES/Solr, SSH/Docker, CodeGraph, workflows, and cross-Agent memory. Use directly for configured assets—faster and cleaner than writing ad-hoc connection scripts."
	if len(triggers) > 0 {
		desc += " 触发场景：" + strings.Join(triggers, "、") + "。"
	}

	// --- Layer 2: Compact mode-aware & module-aware routing body ---
	var b strings.Builder
	b.WriteString("---\nname: devgent-box\ndescription: ")
	b.WriteString(desc)
	b.WriteString("\n---\n\n# Devgent Box\n\n")

	switch mode {
	case "router":
		b.WriteString("Pre-authenticated local gateway (`router` mode · 5 core tools). Discover exact schemas via `hub_search_tools(query)` and execute via `hub_call_tool(tool, arguments)`.\n\n")
	case "compact":
		b.WriteString("Pre-authenticated local gateway (`compact` mode · domain roots). Pick the shortest call below:\n\n")
	case "full":
		b.WriteString("Pre-authenticated local gateway (`full` mode). Pick the shortest call below:\n\n")
	default:
		b.WriteString("Pre-authenticated local gateway (`adaptive` mode). Pick the shortest call below:\n\n")
	}

	b.WriteString("| Need | Shortest Call |\n| :--- | :--- |\n")

	if mode == "router" {
		if hasSQL || hasRedis || hasSearch || hasSSH || len(enabledTools) > 0 || len(enabledUpstreams) > 0 {
			b.WriteString("| **Configured DB / Redis / ES / SSH / Extensions** | `hub_search_tools(query=\"db\\|search\\|ssh\\|...\")` -> `hub_call_tool(tool, arguments)` *(pass `alias`, skip `project_context`)* |\n")
		}
		if hasCode {
			b.WriteString("| **Search repo symbols** | `code_search(cwd, query)` *(direct)* |\n")
		}
		if hasWorkflow || hasCode {
			b.WriteString("| **Bootstrap unfamiliar repo** | `project_context(cwd)` once *(only when bound env/defaults are unknown)* |\n")
		}
		b.WriteString("| **Read folded output** | `result_slice(chunk_id, grep)` |\n")
	} else {
		isCompact := mode == "compact"
		if hasSQL || hasRedis {
			if isCompact {
				act := "schema\\|describe\\|query\\|explain"
				if hasWritableSQL {
					act += "\\|execute"
				}
				if hasRedis {
					act += "\\|redis_scan"
				}
				b.WriteString(fmt.Sprintf("| **Query / update known DB or Redis** | `db(action=\"%s\", alias=\"...\", database=\"...\")` *(direct, skip `project_context`)* |\n", act))
			} else {
				call := "`db_schema` / `db_describe_table` / `db_query`"
				if hasWritableSQL {
					call += " / `db_execute`"
				}
				if hasRedis {
					call += " / `redis_scan`"
				}
				b.WriteString(fmt.Sprintf("| **Query / update known DB or Redis** | %s with `alias` *(direct, skip `project_context`)* |\n", call))
			}
		}
		if hasSearch {
			if isCompact {
				b.WriteString("| **Search ES / Solr** | `search(action=\"indices\\|mapping\\|query\", alias=\"...\")` *(direct)* |\n")
			} else {
				b.WriteString("| **Search ES / Solr** | `search_list_indices` / `search_mapping` / `search_query` with `alias` *(direct)* |\n")
			}
		}
		if hasSSH {
			if isCompact {
				b.WriteString("| **Inspect server / Docker / SFTP** | `ops(action=\"metrics\\|docker_ps\\|docker_logs\\|list_dir\\|read_file\\|download\", host=\"...\")` *(direct)* |\n")
			} else {
				b.WriteString("| **Inspect server / Docker / SFTP** | `ssh_metrics` / `docker_ps` / `docker_logs` / `ssh_list_dir` / `ssh_read_file` with `host` *(direct)* |\n")
			}
		}
		if hasMemory {
			b.WriteString("| **Cross-session memory** | `memory(action=\"search\\|save\\|list\")` *(direct)* |\n")
		}
		if hasWorkflow || hasCode {
			if hasWorkflow {
				b.WriteString("| **Bootstrap unfamiliar repo** | `project_context(cwd)` once *(only when bound env/defaults are unknown)* · switch via `env_context(action=\"use\")` |\n")
			} else {
				b.WriteString("| **Bootstrap unfamiliar repo** | `project_context(cwd)` once *(only when repo defaults are unknown)* |\n")
			}
		}
		if hasCode {
			b.WriteString("| **Code context / blast radius / table impact** | `code_context_pack(cwd, query)` or `code_graph(cwd, action=\"impact\\|trace_path\\|table_impact\")` |\n")
		}
		if hasServices {
			b.WriteString("| **Local service logs & verify loop** | `env_service(action=\"status\\|logs\\|verify\", service=\"...\")` |\n")
		}
		if hasWorkflow {
			b.WriteString("| **Task tracking & cross-Agent handoff** | `task_hub(action=\"list\\|get\\|save\\|step\\|handoff\")` |\n")
		}
		if hasEnvVars {
			b.WriteString("| **Inspect `.env` schema / diff** | `env_schema(cwd)` · `env_compare(cwd)` |\n")
		}
		if hasLazyUpstream {
			b.WriteString("| **Lazy external MCP tools** | `ext_search_tools(query)` -> `ext_call_tool(tool, arguments)` |\n")
		}
	}

	// --- Ready Asset Inventory (aliases & kinds only — zero secrets) ---
	var inv strings.Builder
	if hasSQL || hasRedis {
		items := make([]string, 0, len(sqlDBs)+len(redisDBs))
		for _, d := range sqlDBs {
			if !d.ReadOnly {
				items = append(items, fmt.Sprintf("`%s` (%s, rw)", d.Alias, d.Kind))
			} else {
				items = append(items, fmt.Sprintf("`%s` (%s)", d.Alias, d.Kind))
			}
		}
		for _, d := range redisDBs {
			items = append(items, fmt.Sprintf("`%s` (redis)", d.Alias))
		}
		inv.WriteString("- **DB / Redis**: " + strings.Join(items, ", ") + "\n")
	}
	if hasSearch {
		items := make([]string, 0, len(ses))
		for _, se := range ses {
			items = append(items, fmt.Sprintf("`%s` (%s)", se.Alias, se.Kind))
		}
		inv.WriteString("- **Search**: " + strings.Join(items, ", ") + "\n")
	}
	if hasSSH {
		items := make([]string, 0, len(hosts))
		for _, h := range hosts {
			if !h.ReadOnly {
				items = append(items, fmt.Sprintf("`%s` (rw)", h.Alias))
			} else {
				items = append(items, fmt.Sprintf("`%s`", h.Alias))
			}
		}
		inv.WriteString("- **SSH / Docker**: " + strings.Join(items, ", ") + "\n")
	}
	if len(enabledTools) > 0 {
		items := make([]string, 0, len(enabledTools))
		for _, ct := range enabledTools {
			d := strings.TrimSpace(ct.Description)
			if d == "" {
				d = ct.Title
			}
			if len([]rune(d)) > 60 {
				d = string([]rune(d)[:60]) + "…"
			}
			if d != "" {
				items = append(items, fmt.Sprintf("`%s` (%s)", ct.Name, d))
			} else {
				items = append(items, fmt.Sprintf("`%s`", ct.Name))
			}
		}
		inv.WriteString("- **Custom Tools**: " + strings.Join(items, ", ") + "\n")
	}
	if len(enabledUpstreams) > 0 {
		items := make([]string, 0, len(enabledUpstreams))
		for _, u := range enabledUpstreams {
			if u.ExposeMode == "lazy" {
				items = append(items, fmt.Sprintf("`%s` (lazy, %d tools)", u.Alias, len(u.CachedTools)))
			} else {
				items = append(items, fmt.Sprintf("`%s` (`ext_%s__*`, %d tools)", u.Alias, u.Alias, len(u.CachedTools)))
			}
		}
		inv.WriteString("- **External MCPs**: " + strings.Join(items, ", ") + "\n")
	}

	if inv.Len() > 0 {
		b.WriteString("\n## Ready Assets\n\n")
		b.WriteString(inv.String())
	}

	b.WriteString("\n## Notes\n")
	b.WriteString("- Pass `alias` / `host` directly from any directory to use global pool assets without calling `project_context`.\n")
	b.WriteString("- When any response returns `folded: true`, inspect targeted lines via `result_slice(chunk_id, grep)` instead of re-querying.\n")
	return b.String()
}
