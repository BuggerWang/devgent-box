package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/BuggerWang/devgent-box/internal/policy"
)

// registerDomainAggregatorTools registers the 4 intuitive Domain-Root tools used in `compact` exposure mode
// (collapsing 20+ granular SQL/Search/SSH/Docker/Git tools into 4 clear domain roots while keeping
// project_context, code_search, code_graph, project_plan, project_handoff, result_slice, and all
// user custom tools directly exposed — best balance of proactive discovery and minimal token footprint).
func (s *Server) registerDomainAggregatorTools() {
	delegate := func(ctx context.Context, c ToolCallContext, targetTool string) (ToolResult, error) {
		spec, ok := s.tools[targetTool]
		if !ok {
			return ToolResult{}, fmt.Errorf("internal tool %q unavailable", targetTool)
		}
		if spec.Visible != nil && !spec.Visible(c.Token.Scopes) {
			return ToolResult{Denied: true}, fmt.Errorf("token scope denies %q", targetTool)
		}
		return spec.Handle(ctx, c)
	}

	s.register(ToolSpec{
		Name:        "db",
		Description: "Pre-authenticated database & Redis tool (5s timeout, auto row cap). Pass alias directly (no project_context needed). action: schema | switch | describe | query | explain | execute (writable DBs) | redis_scan.",
		InputSchema: objSchemaReq(map[string]any{
			"action":     prop("string", "schema | switch | describe | query | explain | execute | redis_scan"),
			"cwd":        prop("string", "Optional project directory for default bound DB"),
			"env":        prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":      prop("string", "Optional database/Redis alias"),
			"database":   prop("string", "Optional target database name"),
			"schema":     prop("string", "Optional schema name"),
			"table":      prop("string", "Table or MongoDB collection name (for describe)"),
			"sql":        prop("string", "SQL query/write script (single or tx batch for execute) or MongoDB JSON"),
			"statements": strArrayProp("Atomic tx SQL list (PG/MySQL/MSSQL/Oracle/SQLite; auto-wrapped in transaction)."),
			"search":     prop("string", "Keyword filter (for schema; auto-searches bound default DB tables when cwd is set)"),
			"pattern":    prop("string", "Key glob pattern (for redis_scan)"),
		}, "action"),
		Annotations: writeHints("Database & Redis Gateway", true),
		Visible:     func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 || len(sc.RedisAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			switch strings.ToLower(strings.TrimSpace(argStr(c.Args, "action"))) {
			case "schema", "list", "tables":
				return delegate(ctx, c, "db_schema")
			case "switch":
				return delegate(ctx, c, "db_switch")
			case "describe", "desc":
				return delegate(ctx, c, "db_describe_table")
			case "query", "select":
				return delegate(ctx, c, "db_query")
			case "explain":
				return delegate(ctx, c, "db_explain")
			case "execute", "exec", "write":
				return delegate(ctx, c, "db_execute")
			case "redis_scan", "redis":
				return delegate(ctx, c, "redis_scan")
			default:
				return ToolResult{}, fmt.Errorf("unsupported db action %q (use schema|switch|describe|query|explain|execute|redis_scan)", argStr(c.Args, "action"))
			}
		},
	})

	s.register(ToolSpec{
		Name:        "search",
		Description: "Pre-authenticated Elasticsearch / Solr read-only tool. Pass alias directly (no project_context needed). action: indices | mapping | query.",
		InputSchema: objSchemaReq(map[string]any{
			"action": prop("string", "indices | mapping | query"),
			"cwd":    prop("string", "Optional project directory"),
			"env":    prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":  prop("string", "Optional search cluster alias"),
			"index":  prop("string", "Index or Solr core name"),
			"search": prop("string", "Optional substring filter for index/core names (for indices)"),
			"query":  prop("string", "Search query string or JSON DSL"),
			"size":   prop("integer", "Max hits (default 20)"),
			"limit":  prop("integer", "Max indices to return for action=indices (default 20)"),
		}, "action"),
		Annotations: readOnlyHints("Search Engine (ES/Solr)"),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SearchAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			switch strings.ToLower(strings.TrimSpace(argStr(c.Args, "action"))) {
			case "indices", "list":
				return delegate(ctx, c, "search_list_indices")
			case "mapping", "schema":
				return delegate(ctx, c, "search_mapping")
			case "query", "search":
				return delegate(ctx, c, "search_query")
			default:
				return ToolResult{}, fmt.Errorf("unsupported search action %q (use indices|mapping|query)", argStr(c.Args, "action"))
			}
		},
	})

	s.register(ToolSpec{
		Name:        "ops",
		Description: "Pre-authenticated SSH, Docker & SFTP tool. Pass host directly (no project_context needed). action: hosts | metrics | docker_ps | docker_logs | list_dir | read_file | download | upload | write_file | exec | job_status | service_logs.",
		InputSchema: objSchemaReq(map[string]any{
			"action":     prop("string", "hosts | metrics | docker_ps | docker_logs | list_dir | read_file | download | upload | write_file | exec | job_status | service_logs"),
			"cwd":        prop("string", "Optional project directory"),
			"env":        prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"host":       prop("string", "Optional SSH host alias"),
			"focus":      prop("string", "Optional metrics slices (for metrics): summary|cpu|memory|disk|network|procs|ports"),
			"container":  prop("string", "Docker container name (for docker_logs)"),
			"path":       prop("string", "Remote file or directory path inside allowedRoots"),
			"local_path": prop("string", "Local file path for zero-token SFTP upload/download"),
			"content":    prop("string", "UTF-8 file content (for write_file)"),
			"overwrite":  prop("boolean", "Overwrite existing file (default true)"),
			"backup":     prop("boolean", "Save .bak before overwriting (default true for write_file)"),
			"command":    prop("string", "Shell command (for exec)"),
			"service":    prop("string", "Local dev service name (for service_logs)"),
			"lines":      prop("integer", "Tail lines"),
		}, "action"),
		Annotations: readOnlyHints("Server, Docker & Service Diagnostics"),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 || sc.DockerRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			switch strings.ToLower(strings.TrimSpace(argStr(c.Args, "action"))) {
			case "hosts":
				return delegate(ctx, c, "ssh_hosts")
			case "metrics":
				return delegate(ctx, c, "ssh_metrics")
			case "docker_ps", "ps":
				return delegate(ctx, c, "docker_ps")
			case "docker_logs", "logs":
				return delegate(ctx, c, "docker_logs")
			case "list_dir", "ls", "dir":
				return delegate(ctx, c, "ssh_list_dir")
			case "read_file", "read":
				return delegate(ctx, c, "ssh_read_file")
			case "download", "get":
				return delegate(ctx, c, "ssh_download")
			case "upload", "put":
				return delegate(ctx, c, "ssh_upload")
			case "write_file", "write":
				return delegate(ctx, c, "ssh_write_file")
			case "exec":
				return delegate(ctx, c, "ssh_exec")
			case "job_status":
				return delegate(ctx, c, "ssh_job_status")
			case "service_logs", "local_logs":
				return delegate(ctx, c, "project_service_logs")
			default:
				return ToolResult{}, fmt.Errorf("unsupported ops action %q (use hosts|metrics|docker_ps|docker_logs|list_dir|read_file|download|upload|write_file|exec|job_status|service_logs)", argStr(c.Args, "action"))
			}
		},
	})

	s.register(ToolSpec{
		Name:        "repo",
		Description: "Unified Git/SVN repository history tool. action: history | diff | hotspots.",
		InputSchema: objSchemaReq(map[string]any{
			"action": prop("string", "history | diff | hotspots"),
			"cwd":    prop("string", "Project directory path"),
			"hash":   prop("string", "Commit SHA or SVN revision (for diff)"),
			"path":   prop("string", "Optional file path filter (for hotspots)"),
			"limit":  prop("integer", "Max commits (for history)"),
		}, "action"),
		Annotations: readOnlyHints("Repository History & Insights"),
		Visible:     func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			switch strings.ToLower(strings.TrimSpace(argStr(c.Args, "action"))) {
			case "history", "log":
				return delegate(ctx, c, "repo_history")
			case "diff":
				return delegate(ctx, c, "repo_diff")
			case "hotspots", "risk":
				return delegate(ctx, c, "repo_risk_radar")
			default:
				return ToolResult{}, fmt.Errorf("unsupported repo action %q (use history|diff|hotspots)", argStr(c.Args, "action"))
			}
		},
	})
}

// --- Native MCP Prompts (Zero idle token cost; surfaced as slash templates in Claude Code / Cursor / Antigravity) ---

func (s *Server) listMCPPrompts() []map[string]any {
	prompts := []map[string]any{
		{
			"name":        "dev-with-plan",
			"description": "Load project context, active plans, and CodeGraph before implementing a feature step-by-step.",
			"arguments": []map[string]any{
				{"name": "cwd", "description": "Current repository working directory", "required": true},
				{"name": "goal", "description": "Feature or bugfix goal", "required": false},
			},
		},
		{
			"name":        "db-troubleshoot",
			"description": "Inspect bound database schemas, tables, and read-only query results safely via Devgent Box.",
			"arguments": []map[string]any{
				{"name": "cwd", "description": "Current repository working directory", "required": false},
				{"name": "question", "description": "Data or SQL issue to investigate", "required": true},
			},
		},
	}

	// Dynamically add ZenTao workflow prompt if the user configured a zentao custom tool
	if s.store != nil {
		if cts, err := s.store.ListCustomTools(); err == nil {
			for _, ct := range cts {
				if ct.Enabled && strings.Contains(strings.ToLower(ct.Name), "zentao") {
					prompts = append(prompts, map[string]any{
						"name":        "zentao-to-plan",
						"description": "Read a ZenTao task/story via " + ct.Name + ", inspect impacted modules via CodeGraph, and create an implementation plan.",
						"arguments": []map[string]any{
							{"name": "target", "description": "ZenTao URL or numeric task/story ID", "required": true},
							{"name": "cwd", "description": "Current repository working directory", "required": true},
						},
					})
					break
				}
			}
		}
	}
	return prompts
}

func (s *Server) handlePromptsGet(req rpcRequest) (map[string]any, *rpcError) {
	var params struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid prompts/get params"}
	}
	cwd := strings.TrimSpace(params.Arguments["cwd"])
	switch params.Name {
	case "dev-with-plan":
		goal := strings.TrimSpace(params.Arguments["goal"])
		txt := fmt.Sprintf("Working directory: %s\nGoal: %s\n\nFollow Devgent Box workflow:\n1. Call project_context(cwd=%q) to inspect bound defaults, active_plans, and active_handoffs.\n2. Call code_context_pack(cwd=%q, query=%q) and code_graph(cwd=%q, action=\"impact\", path=...) to inspect symbols, blast radius, Git co-changes, tests, and redline constraints.\n3. Follow or save a structured plan via project_plan, checking off each step as you finish.", cwd, goal, cwd, cwd, goal, cwd)
		return map[string]any{
			"description": "Spec-driven development using Devgent Box context, CodeGraph, and plans",
			"messages":    []map[string]any{{"role": "user", "content": map[string]any{"type": "text", "text": txt}}},
		}, nil
	case "db-troubleshoot":
		q := strings.TrimSpace(params.Arguments["question"])
		var txt string
		if cwd != "" {
			txt = fmt.Sprintf("Investigate via Devgent Box: %s\n1. If target alias is known, call db directly (skip project_context); otherwise call project_context(cwd=%q) to inspect bound DB defaults.\n2. Use db(action=\"schema\"|\"describe\") before querying.\n3. Confirm with the user before any write via db(action=\"execute\").", q, cwd)
		} else {
			txt = fmt.Sprintf("Investigate via Devgent Box: %s\n1. Call db(action=\"schema\"|\"describe\"|\"query\") directly with the target alias.\n2. Confirm with the user before any write via db(action=\"execute\").", q)
		}
		return map[string]any{
			"description": "Database investigation via Devgent Box",
			"messages":    []map[string]any{{"role": "user", "content": map[string]any{"type": "text", "text": txt}}},
		}, nil
	case "zentao-to-plan":
		target := strings.TrimSpace(params.Arguments["target"])
		txt := fmt.Sprintf("1. Call zentao_read_task(target=%q) to fetch the task, acceptance criteria, and linked story.\n2. Call project_context(cwd=%q) and code_context_pack(cwd=%q, query=...) / code_graph(action=\"impact\") to map requirements onto the codebase.\n3. Save a concrete step-by-step plan via project_plan(cwd=%q, action=\"save\", ...) before coding.", target, cwd, cwd, cwd)
		return map[string]any{
			"description": "Read ZenTao requirement and map to implementation plan",
			"messages":    []map[string]any{{"role": "user", "content": map[string]any{"type": "text", "text": txt}}},
		}, nil
	default:
		return nil, &rpcError{Code: -32602, Message: fmt.Sprintf("unknown prompt %q", params.Name)}
	}
}
