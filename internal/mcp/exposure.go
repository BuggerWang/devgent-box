package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	extconn "github.com/BuggerWang/devgent-box/internal/connectors/ext"
	"github.com/BuggerWang/devgent-box/internal/kernel"
	"github.com/BuggerWang/devgent-box/internal/policy"
)

type assetAvailability struct {
	HasSQL            bool
	HasWritableSQL    bool
	HasRedis          bool
	HasSearch         bool
	HasSSH            bool
	HasWritableSSH    bool
	HasServices       bool
	HasVerifyCmd      bool
	HasEnv            bool
	HasCustomTools    bool
	HasLazyUpstream   bool
	HasDirectUpstream bool
}

// ExposureSummary reports exact tool counts, token budget, and active domains for the Web UI.
type ExposureSummary struct {
	Mode              string   `json:"mode"`
	ExposedCount      int      `json:"exposed_count"`
	TotalAvailable    int      `json:"total_available"`
	PrunedCount       int      `json:"pruned_count"`
	EstSchemaTokens   int      `json:"est_schema_tokens"`
	FullSchemaTokens  int      `json:"full_schema_tokens"`
	SavedSchemaTokens int      `json:"saved_schema_tokens"`
	ActiveDomains     []string          `json:"active_domains"`
	ExposedTools      []string          `json:"exposed_tools"`
	DisabledModules   []kernel.ModuleID `json:"disabled_modules,omitempty"`
}

func (s *Server) isModuleEnabled(id kernel.ModuleID) bool {
	return s.modules == nil || s.modules.IsEnabled(id)
}

func (s *Server) isToolModuleEnabled(name string) bool {
	return s.modules == nil || s.modules.IsToolEnabled(name)
}

func (s *Server) detectAssets() assetAvailability {
	var a assetAvailability
	if s.store == nil {
		return a
	}
	if dbs, err := s.store.ListDatabases(""); err == nil {
		for _, db := range dbs {
			if strings.EqualFold(db.Kind, "redis") {
				a.HasRedis = true
			} else {
				a.HasSQL = true
				if !db.ReadOnly {
					a.HasWritableSQL = true
				}
			}
		}
	}
	if se, err := s.store.ListSearchEngines(); err == nil && len(se) > 0 {
		a.HasSearch = true
	}
	if hosts, err := s.store.ListSSHHosts(""); err == nil && len(hosts) > 0 {
		a.HasSSH = true
		for _, h := range hosts {
			if !h.ReadOnly {
				a.HasWritableSSH = true
				break
			}
		}
	}
	a.HasServices = s.store.CountProjectServices() > 0
	if envs, err := s.store.ListAllResolvedEnvironments(); err == nil {
		for _, ev := range envs {
			if strings.TrimSpace(ev.VerifyCmd) != "" || strings.TrimSpace(ev.HealthURL) != "" {
				a.HasVerifyCmd = true
				break
			}
		}
	}
	a.HasEnv = s.store.CountEnvVars() > 0

	if cts, err := s.store.ListCustomTools(); err == nil {
		for _, ct := range cts {
			if ct.Enabled {
				a.HasCustomTools = true
				break
			}
		}
	}
	if ups, err := s.store.ListUpstreamMCPs(); err == nil {
		for _, u := range ups {
			if !u.Enabled {
				continue
			}
			if u.ExposeMode == "lazy" {
				a.HasLazyUpstream = true
			} else if u.ExposeMode == "direct" && len(u.CachedTools) > 0 {
				a.HasDirectUpstream = true
			}
		}
	}
	return a
}

// toolDomain classifies every built-in tool for asset pruning, kit filtering, and hub_search_tools.
func toolDomain(name string) string {
	switch name {
	case "project_context", "env_context", "env_service", "task_hub", "env_compare", "result_slice", "project_runbooks", "project_handoff", "project_plan", "project_save_analysis":
		return "core"
	case "code_search", "code_graph", "code_context_pack", "repo_history", "repo_diff", "repo_risk_radar":
		return "code"
	case "db_schema", "db_switch", "db_query", "db_describe_table", "db_explain":
		return "sql"
	case "db_execute":
		return "sql_write"
	case "redis_scan":
		return "redis"
	case "search_list_indices", "search_mapping", "search_query":
		return "search"
	case "ssh_hosts", "ssh_metrics", "ssh_exec", "ssh_job_status", "ssh_list_dir", "ssh_read_file", "ssh_download", "docker_ps", "docker_logs":
		return "ops"
	case "ssh_upload", "ssh_write_file":
		return "ops_write"
	case "project_service_logs":
		return "services"
	case "env_schema":
		return "env"
	case "ext_search_tools", "ext_call_tool":
		return "ext"
	case "hub_search_tools", "hub_call_tool":
		return "router"
	case "memory":
		return "memory"
	case "db", "search", "ops", "repo":
		return "domain"
	default:
		return "other"
	}
}

func matchesKit(domain, kit string) bool {
	k := strings.ToLower(strings.TrimSpace(kit))
	if k == "" || k == "all" {
		return true
	}
	if domain == "core" || domain == "router" {
		return true
	}
	switch k {
	case "code":
		return domain == "code"
	case "data":
		return domain == "sql" || domain == "sql_write" || domain == "redis" || domain == "search"
	case "ops":
		return domain == "ops" || domain == "ops_write" || domain == "services" || domain == "env"
	default:
		return true
	}
}

func assetAllowsDomain(domain string, a assetAvailability) bool {
	switch domain {
	case "sql":
		return a.HasSQL
	case "sql_write":
		return a.HasWritableSQL
	case "redis":
		return a.HasRedis
	case "search":
		return a.HasSearch
	case "ops":
		return a.HasSSH
	case "ops_write":
		return a.HasWritableSSH
	case "services":
		return a.HasServices
	case "env":
		return a.HasEnv
	case "ext":
		return a.HasLazyUpstream
	default:
		return true
	}
}

func annotationsForSpec(spec ToolSpec) *ToolAnnotations {
	if spec.Annotations != nil {
		return spec.Annotations
	}
	switch spec.Name {
	case "db_execute", "ssh_exec", "ssh_upload", "ssh_write_file":
		return writeHints(spec.Name, true)
	case "project_plan", "project_handoff", "task_hub", "env_service", "project_save_analysis", "db_switch":
		return writeHints(spec.Name, false)
	case "hub_call_tool", "ext_call_tool":
		return &ToolAnnotations{Title: spec.Name, ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: false, OpenWorldHint: true}
	default:
		return readOnlyHints(spec.Name)
	}
}

func formatMCPTool(spec ToolSpec) map[string]any {
	return map[string]any{
		"name":        spec.Name,
		"description": spec.Description,
		"inputSchema": spec.InputSchema,
		"annotations": annotationsForSpec(spec),
	}
}

func (s *Server) currentExposureMode() string {
	if s.store == nil {
		return "adaptive"
	}
	return s.store.GetMCPExposureSettings().Mode
}

// listAllCandidateTools collects every tool permitted by token scopes (built-in + custom + direct upstream),
// excluding router-only meta tools. Used by both "full" mode and ExposureSummary baseline.
func (s *Server) listAllCandidateTools(scopes policy.Scopes, kit string, applyAssetPruning, applyModuleGate bool) []map[string]any {
	assets := s.detectAssets()
	list := make([]map[string]any, 0, len(s.order)+8)

	for _, name := range s.order {
		domain := toolDomain(name)
		if domain == "router" || domain == "domain" {
			continue
		}
		if domain == "memory" && s.memory == nil {
			continue
		}
		if applyModuleGate && !s.isToolModuleEnabled(name) {
			continue
		}
		if domain == "ext" && !assets.HasLazyUpstream {
			continue
		}
		if !matchesKit(domain, kit) {
			continue
		}
		if applyAssetPruning && !assetAllowsDomain(domain, assets) {
			continue
		}
		spec := s.tools[name]
		if spec.Visible == nil || spec.Visible(scopes) {
			list = append(list, formatMCPTool(spec))
		}
	}

	if s.store == nil || s.ext == nil || (kit != "" && kit != "all") {
		return list
	}

	// Enabled Custom Declarative Tools
	if customs, err := s.store.ListCustomTools(); err == nil {
		for _, ct := range customs {
			if !ct.Enabled {
				continue
			}
			desc := strings.TrimSpace(ct.Description)
			if desc == "" {
				desc = ct.Title
			}
			if desc == "" {
				desc = fmt.Sprintf("Custom %s tool %s", strings.ToUpper(ct.Kind), ct.Name)
			}
			ann := readOnlyHints(ct.Title)
			if !ct.ReadOnly {
				ann = writeHints(ct.Title, true)
			}
			list = append(list, map[string]any{
				"name":        s.customToolExposedName(ct.Name),
				"description": desc,
				"inputSchema": extconn.BuildCustomToolSchema(ct),
				"annotations": ann,
			})
		}
	}

	// Enabled Direct Upstream MCP Tools (served from SQLite L1 cache — zero startup latency)
	if ups, err := s.store.ListUpstreamMCPs(); err == nil {
		for _, u := range ups {
			if !u.Enabled || u.ExposeMode != "direct" {
				continue
			}
			for _, t := range u.CachedTools {
				if t.Disabled || strings.TrimSpace(t.Name) == "" {
					continue
				}
				schema := t.InputSchema
				if schema == nil {
					schema = objSchema(map[string]any{})
				}
				desc := strings.TrimSpace(t.Description)
				if desc == "" {
					desc = fmt.Sprintf("[%s] %s", u.Alias, t.Name)
				} else {
					desc = fmt.Sprintf("[%s] %s", u.Alias, desc)
				}
				list = append(list, map[string]any{
					"name":        extconn.QualifiedUpstreamToolName(u.Alias, t.Name),
					"description": desc,
					"inputSchema": schema,
					"annotations": &ToolAnnotations{Title: t.Name, ReadOnlyHint: false, DestructiveHint: false, OpenWorldHint: true},
				})
			}
		}
	}

	return list
}

// listVisibleToolsFor builds the deterministic tools/list payload according to the configured exposure strategy:
//   - "compact"  : Domain-Aggregator (~9-10 intuitive roots + all user custom tools direct, zero double-hop)
//   - "router"   : Ultra-lean 5-tool constant footprint (project_context, code_search, hub_search_tools, hub_call_tool, result_slice)
//   - "adaptive" : Asset-aware pruning (hides DB/Redis/Search/SSH/Docker/Service/Env/Write tools when unconfigured)
//   - "full"     : All scope-permitted tools
func (s *Server) listVisibleToolsFor(scopes policy.Scopes, kit string) []map[string]any {
	mode := s.currentExposureMode()
	if mode == "router" {
		coreNames := []string{"project_context"}
		if s.isModuleEnabled(kernel.ModuleCode) {
			coreNames = append(coreNames, "code_search")
		}
		coreNames = append(coreNames, "hub_search_tools", "hub_call_tool", "result_slice")
		out := make([]map[string]any, 0, len(coreNames))
		for _, name := range coreNames {
			spec, ok := s.tools[name]
			if !ok {
				continue
			}
			if spec.Visible == nil || spec.Visible(scopes) {
				out = append(out, formatMCPTool(spec))
			}
		}
		return out
	}

	if mode == "compact" && (kit == "" || kit == "all") {
		assets := s.detectAssets()
		compactNames := []string{"project_context"}
		if s.memory != nil && s.isModuleEnabled(kernel.ModuleMemory) {
			compactNames = append(compactNames, "memory")
		}
		if s.isModuleEnabled(kernel.ModuleWorkflow) {
			compactNames = append(compactNames, "env_context", "task_hub")
		}
		if s.isModuleEnabled(kernel.ModuleCode) {
			compactNames = append(compactNames, "code_search", "code_graph", "code_context_pack", "repo")
		}
		compactNames = append(compactNames, "result_slice")
		if s.isModuleEnabled(kernel.ModuleRuntime) && (assets.HasServices || assets.HasVerifyCmd) {
			compactNames = append(compactNames, "env_service")
		}
		if s.isModuleEnabled(kernel.ModuleData) && (assets.HasSQL || assets.HasRedis) {
			compactNames = append(compactNames, "db")
		}
		if s.isModuleEnabled(kernel.ModuleData) && assets.HasSearch {
			compactNames = append(compactNames, "search")
		}
		if (s.isModuleEnabled(kernel.ModuleOps) && assets.HasSSH) || (s.isModuleEnabled(kernel.ModuleRuntime) && assets.HasServices) {
			compactNames = append(compactNames, "ops")
		}
		if s.isModuleEnabled(kernel.ModuleWorkflow) && assets.HasEnv {
			compactNames = append(compactNames, "env_schema", "env_compare")
		}
		if assets.HasLazyUpstream {
			compactNames = append(compactNames, "ext_search_tools", "ext_call_tool")
		}
		out := make([]map[string]any, 0, len(compactNames)+8)
		for _, name := range compactNames {
			spec, ok := s.tools[name]
			if !ok {
				continue
			}
			if spec.Visible == nil || spec.Visible(scopes) {
				entry := formatMCPTool(spec)
				// Dynamically align `db` annotations & description with actual DB write-toggle state:
				// when ALL databases are read-only, advertise readOnlyHint=true and hide `execute`.
				if name == "db" && !assets.HasWritableSQL {
					entry["description"] = "Pre-authenticated database & Redis read-only tool (5s timeout, auto row cap). Pass alias directly (no project_context needed). action: schema | switch | describe | query | explain | redis_scan."
					entry["annotations"] = readOnlyHints("Database & Redis (Read-Only)")
				}
				if name == "ops" {
					if assets.HasWritableSSH || !scopes.SSHReadOnly {
						entry["annotations"] = writeHints("Server, Docker & File Ops", true)
					} else {
						entry["description"] = "Pre-authenticated SSH, Docker & SFTP read-only diagnostics. Pass host directly (no project_context needed). action: hosts | metrics | docker_ps | docker_logs | list_dir | read_file | download | exec | job_status | service_logs."
						entry["annotations"] = readOnlyHints("Server, Docker & Service Diagnostics")
					}
				}
				out = append(out, entry)
			}
		}
		// Always expose enabled custom tools (e.g. zentao_read_task) & direct upstreams directly in compact mode!
		if s.store != nil && s.ext != nil {
			if customs, err := s.store.ListCustomTools(); err == nil {
				for _, ct := range customs {
					if !ct.Enabled {
						continue
					}
					desc := strings.TrimSpace(ct.Description)
					if desc == "" {
						desc = ct.Title
					}
					ann := readOnlyHints(ct.Title)
					if !ct.ReadOnly {
						ann = writeHints(ct.Title, true)
					}
					out = append(out, map[string]any{
						"name":        s.customToolExposedName(ct.Name),
						"description": desc,
						"inputSchema": extconn.BuildCustomToolSchema(ct),
						"annotations": ann,
					})
				}
			}
			if ups, err := s.store.ListUpstreamMCPs(); err == nil {
				for _, u := range ups {
					if !u.Enabled || u.ExposeMode != "direct" {
						continue
					}
					for _, t := range u.CachedTools {
						if t.Disabled || strings.TrimSpace(t.Name) == "" {
							continue
						}
						schema := t.InputSchema
						if schema == nil {
							schema = objSchema(map[string]any{})
						}
						out = append(out, map[string]any{
							"name":        extconn.QualifiedUpstreamToolName(u.Alias, t.Name),
							"description": fmt.Sprintf("[%s] %s", u.Alias, strings.TrimSpace(t.Description)),
							"inputSchema": schema,
							"annotations": &ToolAnnotations{Title: t.Name, ReadOnlyHint: false, DestructiveHint: false, OpenWorldHint: true},
						})
					}
				}
			}
		}
		return out
	}

	return s.listAllCandidateTools(scopes, kit, mode == "adaptive", true)
}

func formatAliasList(names []string, limit int) string {
	if len(names) == 0 {
		return ""
	}
	if limit <= 0 || len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s +%d", strings.Join(names[:limit], ", "), len(names)-limit)
}

// BuildInitializeInstructions compiles a compact, mode-aware MCP `instructions` prompt
// tailored to enabled modules, scope-authorized ready assets, and active exposure mode (~75-110 tokens).
// Follows positive-affordance routing: advertises pre-authenticated ready assets and puts
// direct single-step calls ahead of conditional repository bootstrap.
func (s *Server) BuildInitializeInstructions(scopes policy.Scopes, kit string) string {
	mode := s.currentExposureMode()
	assets := s.detectAssets()

	var ready []string
	var sqlAliases, redisAliases, searchAliases, sshAliases, toolNames, upstreamAliases []string

	if s.store != nil {
		if s.isModuleEnabled(kernel.ModuleData) && (len(scopes.DBAliases) > 0 || len(scopes.RedisAliases) > 0) {
			if dbs, err := s.store.ListDatabases(""); err == nil {
				for _, d := range dbs {
					if strings.EqualFold(d.Kind, "redis") {
						if scopes.AllowsRedis(d.Alias) {
							redisAliases = append(redisAliases, d.Alias)
						}
					} else if scopes.AllowsDB(d.Alias) {
						sqlAliases = append(sqlAliases, d.Alias)
					}
				}
			}
		}
		if s.isModuleEnabled(kernel.ModuleData) && len(scopes.SearchAliases) > 0 {
			if ses, err := s.store.ListSearchEngines(); err == nil {
				for _, se := range ses {
					if scopes.AllowsSearch(se.Alias) {
						searchAliases = append(searchAliases, se.Alias)
					}
				}
			}
		}
		if s.isModuleEnabled(kernel.ModuleOps) && len(scopes.SSHAliases) > 0 {
			if hosts, err := s.store.ListSSHHosts(""); err == nil {
				for _, h := range hosts {
					if scopes.AllowsSSH(h.Alias) {
						sshAliases = append(sshAliases, h.Alias)
					}
				}
			}
		}
		if cts, err := s.store.ListCustomTools(); err == nil {
			for _, ct := range cts {
				if ct.Enabled {
					toolNames = append(toolNames, s.customToolExposedName(ct.Name))
				}
			}
		}
		if ups, err := s.store.ListUpstreamMCPs(); err == nil {
			for _, u := range ups {
				if u.Enabled {
					upstreamAliases = append(upstreamAliases, u.Alias)
				}
			}
		}
	}

	if len(sqlAliases) > 0 {
		ready = append(ready, "SQL("+formatAliasList(sqlAliases, 6)+")")
	}
	if len(redisAliases) > 0 {
		ready = append(ready, "Redis("+formatAliasList(redisAliases, 4)+")")
	}
	if len(searchAliases) > 0 {
		ready = append(ready, "Search("+formatAliasList(searchAliases, 4)+")")
	}
	if len(sshAliases) > 0 {
		ready = append(ready, "SSH("+formatAliasList(sshAliases, 4)+")")
	}
	if len(toolNames) > 0 {
		ready = append(ready, "Tools("+formatAliasList(toolNames, 4)+")")
	}
	if len(upstreamAliases) > 0 {
		ready = append(ready, "MCP("+formatAliasList(upstreamAliases, 4)+")")
	}
	if s.isModuleEnabled(kernel.ModuleCode) {
		ready = append(ready, "CodeGraph")
	}
	if s.memory != nil && s.isModuleEnabled(kernel.ModuleMemory) {
		ready = append(ready, "Memory")
	}
	if s.isModuleEnabled(kernel.ModuleRuntime) && assets.HasServices {
		ready = append(ready, "Services")
	}
	if len(ready) == 0 {
		ready = []string{"Core Gateway"}
	}

	var b strings.Builder
	b.WriteString("Devgent Box: pre-authenticated local gateway")
	if kit != "" && kit != "all" {
		b.WriteString(" (kit=" + kit + ")")
	}
	b.WriteString(".\nReady: ")
	b.WriteString(strings.Join(ready, " | "))
	b.WriteString(".\nRouting:\n")

	hasDirectAssets := len(sqlAliases) > 0 || len(redisAliases) > 0 || len(searchAliases) > 0 || len(sshAliases) > 0 || len(toolNames) > 0 || (s.memory != nil && s.isModuleEnabled(kernel.ModuleMemory))

	switch mode {
	case "router":
		b.WriteString("- Router mode: call hub_search_tools(query) to load exact schemas for listed assets/tools, then execute via hub_call_tool(tool, arguments).\n")
		if hasDirectAssets {
			b.WriteString("- Known asset: pass alias directly once schema is loaded—already authenticated, skip project_context.\n")
		}
	case "compact":
		if hasDirectAssets {
			b.WriteString("- Known asset: call db / search / ops / memory or custom tools directly with alias—already authenticated, no local scripts or project_context needed.\n")
		}
	default: // adaptive | full
		if hasDirectAssets {
			b.WriteString("- Known asset: call db_* / redis_scan / search_* / ssh_* / memory or custom tools directly with alias—already authenticated, no local scripts or project_context needed.\n")
		}
	}

	if s.isModuleEnabled(kernel.ModuleWorkflow) || s.isModuleEnabled(kernel.ModuleCode) {
		if s.isModuleEnabled(kernel.ModuleWorkflow) {
			b.WriteString("- Unfamiliar repo: call project_context(cwd) once only when bound env/defaults/tasks are unknown; switch via env_context(action=\"use\").\n")
		} else {
			b.WriteString("- Unfamiliar repo: call project_context(cwd) once only when repo defaults are unknown.\n")
		}
	}

	if mode != "router" {
		var flows []string
		if s.isModuleEnabled(kernel.ModuleCode) {
			flows = append(flows, "code_context_pack / code_graph for impact")
		}
		if s.isModuleEnabled(kernel.ModuleRuntime) && (assets.HasServices || assets.HasVerifyCmd) {
			flows = append(flows, "env_service for logs/verify")
		}
		if s.isModuleEnabled(kernel.ModuleWorkflow) {
			flows = append(flows, "task_hub for handoff")
		}
		if assets.HasLazyUpstream {
			flows = append(flows, "ext_search_tools -> ext_call_tool for lazy MCPs")
		}
		if len(flows) > 0 {
			b.WriteString("- Workflows: ")
			b.WriteString(strings.Join(flows, "; "))
			b.WriteString(".\n")
		}
	}

	b.WriteString("- Folded output (folded:true): inspect targeted lines via result_slice(chunk_id, grep) instead of re-querying.")
	return b.String()
}

// ExposureSummary computes real-time tool exposure counts & estimated schema tokens for the Web UI.
func (s *Server) ExposureSummary(scopes policy.Scopes, kit string) ExposureSummary {
	mode := s.currentExposureMode()
	fullList := s.listAllCandidateTools(scopes, kit, false, false)
	activeList := s.listVisibleToolsFor(scopes, kit)

	fullBytes, _ := json.Marshal(fullList)
	activeBytes, _ := json.Marshal(activeList)

	fullTok := estimateTokens(len(fullBytes))
	activeTok := estimateTokens(len(activeBytes))
	savedTok := fullTok - activeTok
	if savedTok < 0 {
		savedTok = 0
	}

	assets := s.detectAssets()
	activeDomains := []string{}
	if s.memory != nil && s.isModuleEnabled(kernel.ModuleMemory) {
		activeDomains = append(activeDomains, "跨 Agent 记忆")
	}
	if s.isModuleEnabled(kernel.ModuleCode) {
		activeDomains = append(activeDomains, "代码图谱")
	}
	if s.isModuleEnabled(kernel.ModuleWorkflow) {
		activeDomains = append(activeDomains, "多环境", "任务与交接")
	}
	if s.isModuleEnabled(kernel.ModuleData) && assets.HasSQL {
		activeDomains = append(activeDomains, "SQL 数据库")
	}
	if s.isModuleEnabled(kernel.ModuleData) && assets.HasRedis {
		activeDomains = append(activeDomains, "Redis")
	}
	if s.isModuleEnabled(kernel.ModuleData) && assets.HasSearch {
		activeDomains = append(activeDomains, "ES/Solr")
	}
	if s.isModuleEnabled(kernel.ModuleOps) && assets.HasSSH {
		activeDomains = append(activeDomains, "SSH/Docker")
	}
	if s.isModuleEnabled(kernel.ModuleRuntime) && assets.HasServices {
		activeDomains = append(activeDomains, "本地服务日志")
	}
	if s.isModuleEnabled(kernel.ModuleWorkflow) && assets.HasEnv {
		activeDomains = append(activeDomains, ".env 密钥结构")
	}
	if assets.HasCustomTools || assets.HasDirectUpstream || assets.HasLazyUpstream {
		activeDomains = append(activeDomains, "扩展工具")
	}
	if len(activeDomains) == 0 {
		activeDomains = append(activeDomains, "核心网关")
	}

	names := make([]string, 0, len(activeList))
	for _, t := range activeList {
		if n, _ := t["name"].(string); n != "" {
			names = append(names, n)
		}
	}

	pruned := len(fullList) - len(activeList)
	if pruned < 0 {
		pruned = 0
	}

	var disabledMods []kernel.ModuleID
	if s.modules != nil {
		disabledMods = s.modules.Snapshot().Disabled
	}

	return ExposureSummary{
		Mode:              mode,
		ExposedCount:      len(activeList),
		TotalAvailable:    len(fullList),
		PrunedCount:       pruned,
		EstSchemaTokens:   activeTok,
		FullSchemaTokens:  fullTok,
		SavedSchemaTokens: savedTok,
		ActiveDomains:     activeDomains,
		ExposedTools:      names,
		DisabledModules:   disabledMods,
	}
}

// registerRouterMetaTools registers the unified ultra-lean router tools (hub_search_tools & hub_call_tool)
// that allow Agents in Router mode to discover and execute ANY built-in, custom, or external MCP tool on demand.
func (s *Server) registerRouterMetaTools() {
	s.register(ToolSpec{
		Name:        "hub_search_tools",
		Description: "Discover schemas of Devgent Box built-in, custom, and external MCP tools by keyword or category (code|sql|redis|search|ops|core|ext). Call hub_call_tool to execute.",
		InputSchema: objSchema(map[string]any{
			"query":    prop("string", "Keyword matching tool name, capability, or alias (empty returns top tools)"),
			"category": prop("string", "Optional domain filter: core | code | sql | redis | search | ops | services | env | ext"),
			"limit":    prop("integer", "Max tools to return (default 6, max 20)"),
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			q := strings.ToLower(strings.TrimSpace(argStr(c.Args, "query")))
			cat := strings.ToLower(strings.TrimSpace(argStr(c.Args, "category")))
			limit := argInt(c.Args, "limit", 6)
			if limit <= 0 {
				limit = 6
			}
			if limit > 20 {
				limit = 20
			}

			assets := s.detectAssets()
			matches := make([]map[string]any, 0, limit)
			directRouterTools := map[string]bool{
				"project_context":  true,
				"code_search":      true,
				"hub_search_tools": true,
				"hub_call_tool":    true,
				"result_slice":     true,
			}

			matchText := func(fields ...string) bool {
				if q == "" {
					return true
				}
				tokens := strings.Fields(q)
				joined := strings.ToLower(strings.Join(fields, " "))
				for _, tok := range tokens {
					if !strings.Contains(joined, tok) {
						return false
					}
				}
				return true
			}

			// 1. Built-in tools (skip already-direct router tools, disabled modules, and compact domain wrappers unless queried directly)
			for _, name := range s.order {
				dom := toolDomain(name)
				if dom == "router" || dom == "ext" || dom == "domain" {
					continue
				}
				if dom == "memory" && s.memory == nil {
					continue
				}
				if !s.isToolModuleEnabled(name) {
					continue
				}
				if directRouterTools[name] && q != name {
					continue
				}
				if cat != "" && dom != cat {
					continue
				}
				if q == "" && cat == "" && !assetAllowsDomain(dom, assets) {
					continue
				}
				spec := s.tools[name]
				if spec.Visible != nil && !spec.Visible(c.Token.Scopes) {
					continue
				}
				if !matchText(spec.Name, dom, spec.Description) {
					continue
				}
				briefMode, _ := c.Args["brief"].(bool)
				entry := map[string]any{
					"name":        spec.Name,
					"category":    dom,
					"signature":   CompactToolSignature(spec.Name, spec.InputSchema),
					"description": spec.Description,
				}
				if !briefMode {
					entry["inputSchema"] = spec.InputSchema
				}
				if IsCodingHarnessClient(c.ClientName) && (spec.Name == "repo_diff" || spec.Name == "repo_history") {
					entry["host_overlap"] = true
				}
				matches = append(matches, entry)
				if len(matches) >= limit {
					break
				}
			}

			// 2. Enabled Custom Tools & Upstream MCP Tools
			if len(matches) < limit && s.store != nil && (cat == "" || cat == "ext") {
				if customs, err := s.store.ListCustomTools(); err == nil {
					for _, ct := range customs {
						if !ct.Enabled || len(matches) >= limit {
							continue
						}
						expName := s.customToolExposedName(ct.Name)
						if !matchText(expName, ct.Title, ct.Description, ct.Kind) {
							continue
						}
						matches = append(matches, map[string]any{
							"name":        expName,
							"category":    "ext",
							"description": ct.Description,
							"inputSchema": extconn.BuildCustomToolSchema(ct),
						})
					}
				}
				if ups, err := s.store.ListUpstreamMCPs(); err == nil {
					for _, u := range ups {
						if !u.Enabled || len(matches) >= limit {
							continue
						}
						for _, t := range u.CachedTools {
							if t.Disabled || len(matches) >= limit {
								continue
							}
							qName := extconn.QualifiedUpstreamToolName(u.Alias, t.Name)
							if !matchText(u.Alias, t.Name, qName, t.Description) {
								continue
							}
							matches = append(matches, map[string]any{
								"name":        qName,
								"category":    "ext",
								"description": fmt.Sprintf("[%s] %s", u.Alias, t.Description),
								"inputSchema": t.InputSchema,
							})
						}
					}
				}
			}

			return ToolResult{
				Data: map[string]any{
					"count": len(matches),
					"tools": matches,
				},
				Target:         "hub-router",
				PrivacySummary: fmt.Sprintf("matched %d tool schemas", len(matches)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "hub_call_tool",
		Description: "Invoke any Devgent Box built-in, custom, or external MCP tool discovered via hub_search_tools, with full policy checks, vault auth, and payload folding.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"tool":      prop("string", "Exact tool name returned by hub_search_tools"),
				"arguments": map[string]any{"type": "object", "description": "JSON arguments object for the target tool"},
			},
			"required": []string{"tool"},
		},
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			targetName := strings.TrimSpace(argStr(c.Args, "tool"))
			if targetName == "" {
				return ToolResult{}, errors.New("tool name is required")
			}
			if targetName == "hub_call_tool" {
				return ToolResult{}, errors.New("recursive hub_call_tool invocation is not allowed")
			}
			subArgs, _ := c.Args["arguments"].(map[string]any)
			if subArgs == nil {
				subArgs = map[string]any{}
			}

			if !s.isToolModuleEnabled(targetName) {
				return ToolResult{Denied: true}, fmt.Errorf("module %q is disabled; enable it in Settings -> Modules to use %q", kernel.ModuleForTool(targetName), targetName)
			}

			// Standard resolution already covers built-in, custom HTTP/CLI, and all enabled upstream MCP tools
			if spec, ok := s.resolveToolSpec(targetName); ok {
				if spec.Visible != nil && !spec.Visible(c.Token.Scopes) {
					return ToolResult{}, fmt.Errorf("token scope does not permit tool %q", targetName)
				}
				return spec.Handle(ctx, ToolCallContext{
					Token:      c.Token,
					Workspace:  c.Workspace,
					Args:       subArgs,
					ClientName: c.ClientName,
					SessionID:  c.SessionID,
				})
			}

			return ToolResult{}, fmt.Errorf("unknown tool %q (call hub_search_tools to find exact names)", targetName)
		},
	})
}
