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

// renderDynamicSkill combines the curated official decision-tree SKILL.md with a compact live inventory
// of the user's active exposure mode, configured resource aliases (names only, zero secrets),
// enabled custom HTTP/CLI tools, and upstream MCP servers.
func (s *Server) renderDynamicSkill() string {
	base := strings.TrimRight(skills.OfficialSkillMarkdown, "\n")
	if s.store == nil {
		return base + "\n"
	}

	// Build bilingual high-signal trigger keywords from real configured tools & assets
	// and inject them into YAML frontmatter description so Agents auto-trigger proactively!
	var triggers []string
	if cts, err := s.store.ListCustomTools(); err == nil {
		for _, ct := range cts {
			if !ct.Enabled {
				continue
			}
			if ct.Title != "" {
				triggers = append(triggers, fmt.Sprintf("%s(%s)", ct.Title, ct.Name))
			} else {
				triggers = append(triggers, ct.Name)
			}
		}
	}
	if dbs, err := s.store.ListDatabases(""); err == nil && len(dbs) > 0 {
		names := make([]string, 0, len(dbs))
		for i, d := range dbs {
			if i >= 4 {
				break
			}
			names = append(names, d.Alias)
		}
		triggers = append(triggers, "数据库("+strings.Join(names, "/")+")")
	}
	if ses, err := s.store.ListSearchEngines(); err == nil && len(ses) > 0 {
		triggers = append(triggers, "ES/Solr("+ses[0].Alias+")")
	}
	if hosts, err := s.store.ListSSHHosts(""); err == nil && len(hosts) > 0 {
		triggers = append(triggers, "服务器/Docker("+hosts[0].Alias+")")
	}

	if len(triggers) > 0 {
		if idx := strings.Index(base, "\ndescription:"); idx >= 0 {
			lineEnd := strings.IndexByte(base[idx+1:], '\n')
			if lineEnd > 0 {
				absEnd := idx + 1 + lineEnd
				cnSuffix := " 触发场景：代码图谱与规划、" + strings.Join(triggers, "、") + "。"
				base = base[:absEnd] + cnSuffix + base[absEnd:]
			}
		}
	}

	var extra strings.Builder
	mode := s.store.GetMCPExposureSettings().Mode
	extra.WriteString("\n\n## 4. Active Gateway Configuration\n\n")
	switch mode {
	case "compact":
		extra.WriteString("- **Exposure Mode**: `compact` (Domain-Aggregator mode). Use `project_context(cwd)` to bootstrap, `env_context` / `env_service` for environments & verification, `task_hub` for tasks & cross-Agent handoffs, `code_context_pack` / `code_search` / `code_graph` for code intelligence, unified domain roots `db(action=...)` / `search(action=...)` / `ops(action=...)` / `repo(action=...)`, `result_slice` for folded chunks, plus all enabled custom tools.\n")
	case "router":
		extra.WriteString("- **Exposure Mode**: `router` (Ultra-Lean 5-tool mode). Only `project_context`, `code_search`, `hub_search_tools`, `hub_call_tool`, and `result_slice` are exposed upfront. Always call `hub_search_tools(query)` first to fetch exact schemas for DB, Redis, Search, SSH, Docker, Git, Plan, or Extension tools, then execute via `hub_call_tool(tool, arguments)`.\n")
	case "full":
		extra.WriteString("- **Exposure Mode**: `full` (all authorized built-in and direct extension tools are exposed directly).\n")
	default:
		extra.WriteString("- **Exposure Mode**: `adaptive` (asset-aware pruning active—only tool groups backed by configured local assets are exposed).\n")
	}

	// Compact configured asset summary (aliases & kinds only — zero credentials)
	if dbs, err := s.store.ListDatabases(""); err == nil && len(dbs) > 0 {
		items := make([]string, 0, len(dbs))
		for _, d := range dbs {
			items = append(items, fmt.Sprintf("`%s` (%s)", d.Alias, d.Kind))
		}
		extra.WriteString("- **Databases / Redis**: " + strings.Join(items, ", ") + "\n")
	}
	if ses, err := s.store.ListSearchEngines(); err == nil && len(ses) > 0 {
		items := make([]string, 0, len(ses))
		for _, se := range ses {
			items = append(items, fmt.Sprintf("`%s` (%s)", se.Alias, se.Kind))
		}
		extra.WriteString("- **Search Clusters**: " + strings.Join(items, ", ") + "\n")
	}
	if hosts, err := s.store.ListSSHHosts(""); err == nil && len(hosts) > 0 {
		items := make([]string, 0, len(hosts))
		for _, h := range hosts {
			items = append(items, fmt.Sprintf("`%s`", h.Alias))
		}
		extra.WriteString("- **SSH / Docker Hosts**: " + strings.Join(items, ", ") + "\n")
	}

	// Enabled Custom HTTP/CLI Tools
	if cts, err := s.store.ListCustomTools(); err == nil {
		var enabled []store.CustomTool
		for _, ct := range cts {
			if ct.Enabled {
				enabled = append(enabled, ct)
			}
		}
		if len(enabled) > 0 {
			extra.WriteString("\n### Custom Tools\n")
			for _, ct := range enabled {
				desc := strings.TrimSpace(ct.Description)
				if desc == "" {
					desc = ct.Title
				}
				extra.WriteString(fmt.Sprintf("- `%s` (%s): %s\n", ct.Name, strings.ToUpper(ct.Kind), desc))
			}
		}
	}

	// Enabled Upstream MCP Servers
	if ups, err := s.store.ListUpstreamMCPs(); err == nil {
		var enabled []store.UpstreamMCP
		for _, u := range ups {
			if u.Enabled {
				enabled = append(enabled, u)
			}
		}
		if len(enabled) > 0 {
			extra.WriteString("\n### Connected External MCPs\n")
			for _, u := range enabled {
				modeHint := "direct (`ext_" + u.Alias + "__*`)"
				if u.ExposeMode == "lazy" {
					modeHint = "lazy (`ext_search_tools(alias=\"" + u.Alias + "\")` -> `ext_call_tool`)"
				}
				extra.WriteString(fmt.Sprintf("- `%s`: %d tools, %s\n", u.Alias, len(u.CachedTools), modeHint))
			}
		}
	}

	return base + extra.String()
}
