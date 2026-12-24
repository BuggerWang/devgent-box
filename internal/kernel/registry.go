package kernel

import (
	"slices"
	"strings"
	"sync"
)

// ModuleID identifies a pluggable capability slice across UI navigation, REST APIs, and MCP tools.
type ModuleID string

const (
	ModuleCore     ModuleID = "core"
	ModuleMemory   ModuleID = "memory"
	ModuleCode     ModuleID = "code"
	ModuleWorkflow ModuleID = "workflow"
	ModuleRuntime  ModuleID = "runtime"
	ModuleData     ModuleID = "data"
	ModuleOps      ModuleID = "ops"
)

// ModuleMeta describes a single capability module in the microkernel catalog.
type ModuleMeta struct {
	ID          ModuleID   `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Required    bool       `json:"required,omitempty"`
	Requires    []ModuleID `json:"requires,omitempty"`
	Tabs        []string   `json:"tabs"`
	MCPDomains  []string   `json:"mcp_domains"`
	Enabled     bool       `json:"enabled"`
}

// ProfileSpec represents a one-click role preset that configures a curated set of modules.
type ProfileSpec struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Tagline     string     `json:"tagline"`
	Description string     `json:"description"`
	Modules     []ModuleID `json:"modules"`
}

// Snapshot is the serializable view of the current module configuration sent to the Web UI.
type Snapshot struct {
	Profile  string        `json:"profile"`
	Enabled  []ModuleID    `json:"enabled"`
	Disabled []ModuleID    `json:"disabled"`
	Modules  []ModuleMeta  `json:"modules"`
	Profiles []ProfileSpec `json:"profiles"`
}

var defaultCatalog = []ModuleMeta{
	{
		ID:          ModuleCore,
		Name:        "核心网关与扩展",
		Description: "总览监控、AI 客户端接入、MCP 路由代理与自定义扩展工具",
		Required:    true,
		Tabs:        []string{"overview", "extensions", "access"},
		MCPDomains:  []string{"core", "ext", "router"},
	},
	{
		ID:          ModuleMemory,
		Name:        "记忆与会话坞",
		Description: "跨 Agent 本地会话采集、FTS5 检索、可溯源长期记忆与接力草稿",
		Tabs:        []string{"memory"},
		MCPDomains:  []string{"memory"},
	},
	{
		ID:          ModuleCode,
		Name:        "代码库与图谱",
		Description: "多语言 AST 代码图谱、上下文打包、Git 变更与规则同步",
		Tabs:        []string{"projects"},
		MCPDomains:  []string{"code"},
	},
	{
		ID:          ModuleWorkflow,
		Name:        "任务与多环境",
		Description: "跨 Agent 任务交接、多环境装配与只读权限护栏",
		Tabs:        []string{"tasks", "environments"},
		MCPDomains:  []string{"workflow", "env"},
	},
	{
		ID:          ModuleRuntime,
		Name:        "本地服务编排",
		Description: "本地开发服务托管、多版本工具链隔离、服务日志与验证闭环",
		Requires:    []ModuleID{ModuleWorkflow},
		Tabs:        []string{},
		MCPDomains:  []string{"services"},
	},
	{
		ID:          ModuleData,
		Name:        "数据库与检索",
		Description: "主流 SQL 数据库、Redis 缓存与 Elasticsearch / Solr 检索",
		Tabs:        []string{"databases", "search"},
		MCPDomains:  []string{"sql", "sql_write", "redis", "search"},
	},
	{
		ID:          ModuleOps,
		Name:        "服务器与容器",
		Description: "SSH 主机诊断、Docker 容器日志、SFTP 沙箱与 Web 终端",
		Tabs:        []string{"servers"},
		MCPDomains:  []string{"ops", "ops_write"},
	},
}

var defaultProfiles = []ProfileSpec{
	{
		ID:          "assistant",
		Name:        "轻装 AI 中枢",
		Tagline:     "通用 / 极简模式",
		Description: "保留总览、跨 Agent 记忆坞、扩展与客户端接入，零研发基建干扰",
		Modules:     []ModuleID{ModuleCore, ModuleMemory},
	},
	{
		ID:          "developer",
		Name:        "独立开发",
		Tagline:     "代码与本地联调",
		Description: "开启记忆坞、代码图谱、多环境任务与本地服务，隐藏数据库与服务器",
		Modules:     []ModuleID{ModuleCore, ModuleMemory, ModuleCode, ModuleWorkflow, ModuleRuntime},
	},
	{
		ID:          "fullstack",
		Name:        "全栈基础设施",
		Tagline:     "完整能力矩阵",
		Description: "启用全部模块，包含记忆坞、主流数据库、ES/Solr 与 SSH/Docker 运维",
		Modules:     []ModuleID{ModuleCore, ModuleMemory, ModuleCode, ModuleWorkflow, ModuleRuntime, ModuleData, ModuleOps},
	},
}

// Registry is the single source of truth for enabled capability modules.
type Registry struct {
	mu      sync.RWMutex
	catalog []ModuleMeta
	byID    map[ModuleID]ModuleMeta
	enabled map[ModuleID]bool
	profile string
}

// NewRegistry builds a Registry with all modules enabled by default (fullstack) for zero-breakage compatibility.
func NewRegistry() *Registry {
	r := &Registry{
		catalog: make([]ModuleMeta, len(defaultCatalog)),
		byID:    make(map[ModuleID]ModuleMeta, len(defaultCatalog)),
		enabled: make(map[ModuleID]bool, len(defaultCatalog)),
		profile: "fullstack",
	}
	for i, m := range defaultCatalog {
		r.catalog[i] = m
		r.byID[m.ID] = m
		r.enabled[m.ID] = true
	}
	return r
}

// AllModuleIDs returns all registered module IDs in canonical catalog order.
func AllModuleIDs() []ModuleID {
	out := make([]ModuleID, len(defaultCatalog))
	for i, m := range defaultCatalog {
		out[i] = m.ID
	}
	return out
}

// ProfileByID looks up a built-in role preset by ID.
func ProfileByID(id string) (ProfileSpec, bool) {
	want := strings.ToLower(strings.TrimSpace(id))
	for _, p := range defaultProfiles {
		if p.ID == want {
			return p, true
		}
	}
	return ProfileSpec{}, false
}

// ApplyProfile switches enabled modules to a named preset (assistant | developer | fullstack).
func (r *Registry) ApplyProfile(profileID string) bool {
	p, ok := ProfileByID(profileID)
	if !ok {
		return false
	}
	r.Apply(p.Modules)
	return true
}

// Apply sets the active module set, enforcing required modules and transitive dependencies.
func (r *Registry) Apply(ids []ModuleID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.applyLocked(ids)
}

// ApplyStrings is a convenience wrapper for persisted string slices.
func (r *Registry) ApplyStrings(ids []string) {
	converted := make([]ModuleID, 0, len(ids))
	for _, raw := range ids {
		id := ModuleID(strings.ToLower(strings.TrimSpace(raw)))
		if id != "" {
			converted = append(converted, id)
		}
	}
	r.Apply(converted)
}

// SetEnabled enables or disables a single module with dependency safety:
// enabling pulls in missing prerequisites; disabling cascades to dependents.
func (r *Registry) SetEnabled(id ModuleID, on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	meta, ok := r.byID[id]
	if !ok || (meta.Required && !on) {
		return
	}
	next := make(map[ModuleID]bool, len(r.enabled))
	for k, v := range r.enabled {
		next[k] = v
	}
	next[id] = on
	if !on {
		// Cascade disable any module whose dependency chain includes id.
		changed := true
		for changed {
			changed = false
			for _, m := range r.catalog {
				if !next[m.ID] || m.Required {
					continue
				}
				for _, dep := range m.Requires {
					if !next[dep] {
						next[m.ID] = false
						changed = true
						break
					}
				}
			}
		}
	}
	ids := make([]ModuleID, 0, len(next))
	for _, m := range r.catalog {
		if next[m.ID] {
			ids = append(ids, m.ID)
		}
	}
	r.applyLocked(ids)
}

func (r *Registry) applyLocked(ids []ModuleID) {
	next := make(map[ModuleID]bool, len(r.catalog))
	for _, m := range r.catalog {
		if m.Required {
			next[m.ID] = true
		}
	}
	for _, id := range ids {
		if _, ok := r.byID[id]; ok {
			next[id] = true
		}
	}
	// Resolve transitive dependencies.
	changed := true
	for changed {
		changed = false
		for _, m := range r.catalog {
			if !next[m.ID] {
				continue
			}
			for _, dep := range m.Requires {
				if !next[dep] {
					next[dep] = true
					changed = true
				}
			}
		}
	}
	r.enabled = next
	r.profile = r.inferProfileLocked()
}

func (r *Registry) inferProfileLocked() string {
	for _, p := range defaultProfiles {
		if len(p.Modules) != r.countEnabledLocked() {
			continue
		}
		match := true
		for _, id := range p.Modules {
			if !r.enabled[id] {
				match = false
				break
			}
		}
		if match {
			return p.ID
		}
	}
	return "custom"
}

func (r *Registry) countEnabledLocked() int {
	n := 0
	for _, m := range r.catalog {
		if r.enabled[m.ID] {
			n++
		}
	}
	return n
}

// IsEnabled reports whether a module is currently enabled.
func (r *Registry) IsEnabled(id ModuleID) bool {
	if r == nil {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if m, ok := r.byID[id]; ok && m.Required {
		return true
	}
	return r.enabled[id]
}

// IsToolEnabled reports whether the module owning toolName is enabled.
func (r *Registry) IsToolEnabled(toolName string) bool {
	if r == nil {
		return true
	}
	return r.IsEnabled(ModuleForTool(toolName))
}

// ModuleForTool maps any built-in or extension MCP tool name to its owning ModuleID.
func ModuleForTool(toolName string) ModuleID {
	switch strings.TrimSpace(toolName) {
	case "project_context", "result_slice", "ext_search_tools", "ext_call_tool", "hub_search_tools", "hub_call_tool":
		return ModuleCore
	case "memory":
		return ModuleMemory
	case "code_search", "code_graph", "code_context_pack", "repo", "repo_history", "repo_diff", "repo_risk_radar", "project_runbooks", "project_save_analysis":
		return ModuleCode
	case "env_context", "env_compare", "env_schema", "task_hub", "project_plan", "project_handoff":
		return ModuleWorkflow
	case "env_service", "project_service_logs":
		return ModuleRuntime
	case "db", "db_schema", "db_switch", "db_query", "db_describe_table", "db_explain", "db_execute", "redis_scan",
		"search", "search_list_indices", "search_mapping", "search_query":
		return ModuleData
	case "ops", "ssh_hosts", "ssh_metrics", "ssh_exec", "ssh_job_status", "ssh_list_dir", "ssh_read_file", "ssh_download", "ssh_upload", "ssh_write_file",
		"docker_ps", "docker_logs":
		return ModuleOps
	default:
		// User-created custom tools and connected external MCP tools live in Core Extensions.
		return ModuleCore
	}
}

// Snapshot returns an immutable copy of current module state for API and UI consumption.
func (r *Registry) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	enabled := make([]ModuleID, 0, len(r.catalog))
	disabled := make([]ModuleID, 0, len(r.catalog))
	modules := make([]ModuleMeta, 0, len(r.catalog))
	for _, m := range r.catalog {
		on := r.enabled[m.ID] || m.Required
		cp := m
		cp.Enabled = on
		cp.Tabs = slices.Clone(m.Tabs)
		cp.Requires = slices.Clone(m.Requires)
		cp.MCPDomains = slices.Clone(m.MCPDomains)
		modules = append(modules, cp)
		if on {
			enabled = append(enabled, m.ID)
		} else {
			disabled = append(disabled, m.ID)
		}
	}

	profiles := make([]ProfileSpec, len(defaultProfiles))
	for i, p := range defaultProfiles {
		cp := p
		cp.Modules = slices.Clone(p.Modules)
		profiles[i] = cp
	}

	return Snapshot{
		Profile:  r.profile,
		Enabled:  enabled,
		Disabled: disabled,
		Modules:  modules,
		Profiles: profiles,
	}
}

// EnabledStrings returns the enabled module IDs as a string slice for persistence.
func (r *Registry) EnabledStrings() []string {
	snap := r.Snapshot()
	out := make([]string, len(snap.Enabled))
	for i, id := range snap.Enabled {
		out[i] = string(id)
	}
	return out
}
