package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	searchconn "github.com/BuggerWang/devgent-box/internal/connectors/search"
	"github.com/BuggerWang/devgent-box/internal/engine/runner"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) SetSearchManager(sm *searchconn.Manager) {
	s.search = sm
}

func (s *Server) SetRunnerManager(rm *runner.Manager) {
	s.runner = rm
}

// resolveSearchTarget locates a SearchEngine (ES/Solr) and effective default index/core via explicit alias or project binding.
func (s *Server) resolveSearchTarget(c ToolCallContext) (*store.SearchEngine, string, error) {
	alias := argStr(c.Args, "alias")
	idx := argStr(c.Args, "index")
	ws := s.resolveWorkspace(c)

	var bindings []store.WorkspaceBinding
	if ws != nil {
		bindings, _ = s.store.ListWorkspaceBindings(ws.ID)
	}

	if alias == "" {
		for _, b := range bindings {
			if b.ResourceType == "search" && b.IsDefault {
				alias = b.Alias
				if idx == "" {
					idx = b.DefaultSchema
				}
				break
			}
		}
		if alias == "" {
			for _, b := range bindings {
				if b.ResourceType == "search" {
					alias = b.Alias
					if idx == "" {
						idx = b.DefaultSchema
					}
					break
				}
			}
		}
		if alias == "" {
			return nil, idx, errors.New("no search engine alias specified and no Elasticsearch/Solr bound to this project; call project_context or search_list_indices")
		}
	} else if idx == "" {
		for _, b := range bindings {
			if b.ResourceType == "search" && strings.EqualFold(b.Alias, alias) && b.DefaultSchema != "" {
				idx = b.DefaultSchema
				break
			}
		}
	}

	se, err := s.store.GetSearchEngineByAlias(alias)
	if err != nil || se == nil {
		return nil, idx, fmt.Errorf("search engine alias %q not found", alias)
	}
	if idx == "" {
		idx = se.DefaultIndex
	}
	return se, idx, nil
}

func (s *Server) registerExtensionTools() {
	// 15. Elasticsearch / Solr Indices & Cores Discovery
	s.register(ToolSpec{
		Name:        "search_list_indices",
		Description: "List Elasticsearch/Solr clusters or indices/cores (defaults to bound cluster; pass search & limit to keep output compact).",
		InputSchema: objSchema(map[string]any{
			"cwd":    prop("string", "Optional current working directory path for automatic project routing"),
			"env":    prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":  prop("string", "Optional search engine alias (omit to use project default or list all clusters)"),
			"search": prop("string", "Optional substring filter for index/core names"),
			"limit":  prop("integer", "Max indices to return (default 20, max 200)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.AllowsSearch("*") || len(sc.SearchAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.search == nil {
				return ToolResult{}, errors.New("search connector unavailable")
			}
			limit := argInt(c.Args, "limit", 20)
			if limit <= 0 {
				limit = 20
			}
			if limit > 200 {
				limit = 200
			}
			alias := argStr(c.Args, "alias")
			if alias == "" {
				// If project has a bound default search engine, list its indices; otherwise return all permitted clusters
				sRoute, err := s.resolveEnvSearchRoute(c)
				se := sRoute.Engine
				if err == nil && se != nil && c.Token.Scopes.AllowsSearch(se.Alias) {
					indices, iErr := s.search.ListIndices(ctx, se, argStr(c.Args, "search"))
					if iErr != nil {
						return ToolResult{Target: se.Alias}, iErr
					}
					total := len(indices)
					truncated := total > limit
					if truncated {
						indices = indices[:limit]
					}
					return ToolResult{
						Data:           map[string]any{"engine": se.Alias, "kind": se.Kind, "default_index": se.DefaultIndex, "total_indices": total, "truncated": truncated, "indices": indices},
						Target:         se.Alias,
						PrivacySummary: fmt.Sprintf("%s · %d/%d indices/cores", se.Kind, len(indices), total),
					}, nil
				}
				all, _ := s.store.ListSearchEngines()
				visible := make([]map[string]any, 0, len(all))
				for _, e := range all {
					if c.Token.Scopes.AllowsSearch(e.Alias) {
						visible = append(visible, map[string]any{
							"alias":         e.Alias,
							"kind":          e.Kind,
							"endpoint":      e.Endpoint,
							"default_index": e.DefaultIndex,
							"note":          e.Note,
						})
					}
				}
				return ToolResult{
					Data:           map[string]any{"engines": visible},
					Target:         "search-pool",
					PrivacySummary: fmt.Sprintf("%d search clusters", len(visible)),
				}, nil
			}
			sRoute, err := s.resolveEnvSearchRoute(c)
			se := sRoute.Engine
			if err != nil {
				return ToolResult{}, err
			}
			if !c.Token.Scopes.AllowsSearch(se.Alias) {
				return ToolResult{Target: se.Alias, Denied: true}, fmt.Errorf("token lacks permission for search engine %q", se.Alias)
			}
			indices, err := s.search.ListIndices(ctx, se, argStr(c.Args, "search"))
			if err != nil {
				return ToolResult{Target: se.Alias}, err
			}
			total := len(indices)
			truncated := total > limit
			if truncated {
				indices = indices[:limit]
			}
			return ToolResult{
				Data:           map[string]any{"engine": se.Alias, "kind": se.Kind, "total_indices": total, "truncated": truncated, "indices": indices},
				Target:         se.Alias,
				PrivacySummary: fmt.Sprintf("%s · %d/%d indices/cores", se.Kind, len(indices), total),
			}, nil
		},
	})

	// 16. Elasticsearch / Solr Mapping & Schema Inspector
	s.register(ToolSpec{
		Name:        "search_mapping",
		Description: "Get field mappings/schema of an Elasticsearch index or Solr core.",
		InputSchema: objSchema(map[string]any{
			"cwd":   prop("string", "Optional current working directory path for automatic project routing"),
			"env":   prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias": prop("string", "Optional search engine alias (omit to use project default)"),
			"index": prop("string", "Optional index or Solr core name (omit to use project bound default)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.AllowsSearch("*") || len(sc.SearchAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.search == nil {
				return ToolResult{}, errors.New("search connector unavailable")
			}
			sRoute, err := s.resolveEnvSearchRoute(c)
			se, idx := sRoute.Engine, sRoute.Index
			if err != nil {
				return ToolResult{}, err
			}
			if !c.Token.Scopes.AllowsSearch(se.Alias) {
				return ToolResult{Target: se.Alias, Denied: true}, fmt.Errorf("token lacks permission for search engine %q", se.Alias)
			}
			mp, err := s.search.GetMapping(ctx, se, idx)
			if err != nil {
				return ToolResult{Target: se.Alias + "/" + idx}, err
			}
			return ToolResult{
				Data:           mp,
				Target:         se.Alias + "/" + mp.Index,
				PrivacySummary: fmt.Sprintf("%d fields", len(mp.Fields)),
			}, nil
		},
	})

	// 17. Elasticsearch / Solr Read-Only Query with Auto Field Masking
	s.register(ToolSpec{
		Name:        "search_query",
		Description: "Run read-only search on Elasticsearch (DSL/query_string) or Solr with field masking.",
		InputSchema: objSchema(map[string]any{
			"cwd":    prop("string", "Optional current working directory path for automatic project routing"),
			"env":    prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":  prop("string", "Optional search engine alias (omit to use project bound default)"),
			"index":  prop("string", "Optional index or Solr core name (omit to use project bound default)"),
			"query":  prop("string", "Elasticsearch JSON DSL / query_string, or Solr q parameter (default *:*)"),
			"filter": prop("string", "Optional Solr fq filter query"),
			"fields": prop("string", "Optional comma-separated fields to return (_source / fl)"),
			"sort":   prop("string", "Optional Solr sort expression (e.g. 'created_at desc')"),
			"from":   prop("integer", "Optional pagination offset (ES from / Solr start, default 0)"),
			"size":   prop("integer", "Max hits to return (default 20, hard cap 100)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.AllowsSearch("*") || len(sc.SearchAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.search == nil {
				return ToolResult{}, errors.New("search connector unavailable")
			}
			sRoute, err := s.resolveEnvSearchRoute(c)
			se, idx := sRoute.Engine, sRoute.Index
			if err != nil {
				return ToolResult{}, err
			}
			if !c.Token.Scopes.AllowsSearch(se.Alias) {
				return ToolResult{Target: se.Alias, Denied: true}, fmt.Errorf("token lacks permission for search engine %q", se.Alias)
			}
			res, err := s.search.Query(ctx, se, searchconn.QueryParams{
				Index:  idx,
				Query:  argStr(c.Args, "query"),
				Filter: argStr(c.Args, "filter"),
				Fields: argStr(c.Args, "fields"),
				Sort:   argStr(c.Args, "sort"),
				From:   argInt(c.Args, "from", 0),
				Size:   argInt(c.Args, "size", 20),
			})
			if err != nil {
				return ToolResult{Target: se.Alias + "/" + idx, Denied: strings.Contains(strings.ToLower(err.Error()), "blocked") || strings.Contains(strings.ToLower(err.Error()), "permitted")}, err
			}
			summary := fmt.Sprintf("%d/%d hits · %dms", res.Returned, res.Total, res.DurationMs)
			if len(res.MaskedFields) > 0 {
				summary += fmt.Sprintf(" · masked %s", strings.Join(res.MaskedFields, ","))
			}
			return ToolResult{
				Data:           res,
				Target:         se.Alias + "/" + res.Index,
				PrivacySummary: summary,
			}, nil
		},
	})

	// 18. Cross-Agent Shared Project Runbooks
	s.register(ToolSpec{
		Name:        "project_runbooks",
		Description: "Read shared project runbooks, build commands, and guardrails.",
		InputSchema: objSchema(map[string]any{
			"cwd":      prop("string", "Optional current working directory path to match project"),
			"category": prop("string", "Optional category filter: build, debug, database, guardrail, architecture"),
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			items, err := s.store.ListProjectRunbooks(ws.ID)
			if err != nil {
				return ToolResult{}, err
			}
			cat := strings.ToLower(argStr(c.Args, "category"))
			if cat != "" {
				filtered := make([]store.ProjectRunbook, 0, len(items))
				for _, it := range items {
					if strings.ToLower(it.Category) == cat {
						filtered = append(filtered, it)
					}
				}
				items = filtered
			}
			return ToolResult{
				Data:           map[string]any{"project": ws.Name, "runbooks": items},
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("%d runbooks", len(items)),
			}, nil
		},
	})

	// 19. Local Managed Dev Service Status & Scrubbed Logs
	s.register(ToolSpec{
		Name:        "project_service_logs",
		Description: "Inspect Devgent Box managed local services and recent secret-scrubbed logs.",
		InputSchema: objSchema(map[string]any{
			"cwd":     prop("string", "Optional current working directory path to match project"),
			"env":     prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"service": prop("string", "Optional service name (omit to list all local services and their status)"),
			"lines":   prop("integer", "Number of recent log lines to return (default 120, max 300)"),
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			services, err := s.store.ListProjectServices(ws.ID)
			if err != nil {
				return ToolResult{}, err
			}
			svcName := argStr(c.Args, "service")
			tail := argInt(c.Args, "lines", 120)
			if tail > 300 {
				tail = 300
			}
			if _, resEnv, eErr := s.resolveCallEnvironment(c); eErr == nil && resEnv != nil && resEnv.EffectivePolicy.LogMaxLines > 0 && tail > resEnv.EffectivePolicy.LogMaxLines {
				tail = resEnv.EffectivePolicy.LogMaxLines
			}

			if svcName == "" {
				summaries := make([]map[string]any, 0, len(services))
				for _, sv := range services {
					rt := runner.ServiceRuntime{ServiceID: sv.ID, Name: sv.Name, Status: "stopped"}
					if s.runner != nil {
						rt = s.runner.Status(sv.ID)
					}
					summaries = append(summaries, map[string]any{
						"name":         sv.Name,
						"command":      sv.Command,
						"env_name":     sv.EnvName,
						"port":         sv.Port,
						"status":       rt.Status,
						"pid":          rt.PID,
						"exit_code":    rt.ExitCode,
						"env_injected": rt.EnvInjected,
						"log_lines":    rt.LogLines,
					})
				}
				return ToolResult{
					Data:           map[string]any{"project": ws.Name, "services": summaries},
					Target:         ws.Name,
					PrivacySummary: fmt.Sprintf("%d local services", len(summaries)),
				}, nil
			}

			var target *store.ProjectService
			for i := range services {
				if strings.EqualFold(services[i].Name, svcName) {
					target = &services[i]
					break
				}
			}
			if target == nil {
				return ToolResult{Target: svcName}, fmt.Errorf("local service %q not found in project %s", svcName, ws.Name)
			}
			rt := runner.ServiceRuntime{ServiceID: target.ID, Name: target.Name, Status: "stopped"}
			var lines []runner.LogLine
			if s.runner != nil {
				rt = s.runner.Status(target.ID)
				lines = s.runner.Logs(target.ID, tail)
			}
			return ToolResult{
				Data: map[string]any{
					"project": ws.Name,
					"service": target.Name,
					"runtime": rt,
					"lines":   lines,
				},
				Target:         ws.Name + "/" + target.Name,
				PrivacySummary: fmt.Sprintf("%s · %d log lines (secrets scrubbed)", rt.Status, len(lines)),
			}, nil
		},
	})

	// 20. Reverse MCP Writeback: let any connected Coding Agent persist project insights, services & Runbooks
	s.register(ToolSpec{
		Name:        "project_save_analysis",
		Description: "Save structured architecture summary, dev services, and runbooks to workspace.",
		InputSchema: objSchema(map[string]any{
			"cwd":          prop("string", "Optional current working directory path to match project"),
			"summary":      prop("string", "Concise project summary"),
			"architecture": prop("string", "Architecture and module topology overview"),
			"services": map[string]any{
				"type":        "array",
				"description": "Optional list of local dev services: [{name, command, work_dir, port, note}]",
			},
			"runbooks": map[string]any{
				"type":        "array",
				"description": "Optional list of shared Runbooks: [{title, category, content, pinned}]",
			},
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			summary := argStr(c.Args, "summary")
			arch := argStr(c.Args, "architecture")
			if summary != "" || arch != "" {
				_, _ = s.store.UpsertProjectAIProfile(store.ProjectAIProfile{
					WorkspaceID:  ws.ID,
					Summary:      summary,
					Architecture: arch,
					Source:       "agent:" + c.Token.Name,
				})
			}
			savedSvcs := 0
			if rawSvcs, ok := c.Args["services"].([]any); ok {
				for _, item := range rawSvcs {
					m, ok := item.(map[string]any)
					if !ok {
						continue
					}
					nm := argStr(m, "name")
					cmd := argStr(m, "command")
					if nm == "" || cmd == "" {
						continue
					}
					if _, err := s.store.UpsertProjectService(store.ProjectService{
						WorkspaceID: ws.ID,
						Name:        nm,
						Command:     cmd,
						WorkDir:     argStr(m, "work_dir"),
						EnvName:     "dev",
						Port:        argInt(m, "port", 0),
						Note:        argStr(m, "note"),
					}); err == nil {
						savedSvcs++
					}
				}
			}
			savedRBs := 0
			if rawRBs, ok := c.Args["runbooks"].([]any); ok {
				for _, item := range rawRBs {
					m, ok := item.(map[string]any)
					if !ok {
						continue
					}
					title := argStr(m, "title")
					content := argStr(m, "content")
					if title == "" || content == "" {
						continue
					}
					pinned := true
					if pv, exists := m["pinned"].(bool); exists {
						pinned = pv
					}
					if _, err := s.store.UpsertProjectRunbook(store.ProjectRunbook{
						WorkspaceID: ws.ID,
						Title:       title,
						Category:    argStr(m, "category"),
						Content:     content,
						Pinned:      pinned,
					}); err == nil {
						savedRBs++
					}
				}
			}
			return ToolResult{
				Data: map[string]any{
					"project":        ws.Name,
					"profile_saved":  summary != "" || arch != "",
					"saved_services": savedSvcs,
					"saved_runbooks": savedRBs,
				},
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("saved %d services · %d runbooks", savedSvcs, savedRBs),
			}, nil
		},
	})
}
