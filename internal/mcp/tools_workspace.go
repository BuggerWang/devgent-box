package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/BuggerWang/devgent-box/internal/engine/project"
	"github.com/BuggerWang/devgent-box/internal/engine/scm"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func (s *Server) resolveWorkspace(c ToolCallContext) *store.Workspace {
	if cwd := strings.TrimSpace(argStr(c.Args, "cwd")); cwd != "" {
		if matched, err := s.store.FindWorkspaceByCWD(cwd); err == nil && matched != nil {
			return matched
		}
		return nil
	}
	return c.Workspace
}

// requireProjectWorkspace strictly resolves a workspace for project-scoped tools
// (CodeGraph, Git history, Plans, Runbooks, Handoffs, Local Services, .env).
func (s *Server) requireProjectWorkspace(c ToolCallContext) (*store.Workspace, error) {
	reqCWD := strings.TrimSpace(argStr(c.Args, "cwd"))
	if reqCWD != "" {
		if matched, err := s.store.FindWorkspaceByCWD(reqCWD); err == nil && matched != nil {
			return matched, nil
		}
		var regNames []string
		if wss, err := s.store.ListWorkspaces(); err == nil {
			for _, w := range wss {
				regNames = append(regNames, fmt.Sprintf("%s (%s)", w.Name, w.Path))
			}
		}
		hint := "none registered yet"
		if len(regNames) > 0 {
			hint = strings.Join(regNames, ", ")
		}
		return nil, fmt.Errorf("directory %q is not registered as a Devgent Box project workspace (registered: %s). Add it in Projects to unlock project-scoped tools, or call global pool resources (DB/Redis/ES/SSH/Extensions) directly with an explicit alias", reqCWD, hint)
	}
	if c.Workspace != nil {
		return c.Workspace, nil
	}
	if sessEnv := s.getSessionEnv(c); sessEnv != "" {
		if gEnv, err := s.store.ResolveGlobalEnvironment(sessEnv, ""); err == nil && gEnv != nil {
			if pid := store.PrimaryWorkspaceIDForEnv(gEnv); pid != "" {
				if ws, _ := s.store.GetWorkspace(pid); ws != nil {
					return ws, nil
				}
			}
		}
	}
	return nil, errors.New("workspace not found; pass cwd of a registered repository or bind an environment via env_context(action='use')")
}

// buildGlobalResourceCatalog lists authorized resources in the global shared pool (aliases & kinds only, zero secrets).
func (s *Server) buildGlobalResourceCatalog(scopes policy.Scopes) map[string]any {
	dbs := make([]map[string]any, 0)
	if allDB, err := s.store.ListAllDatabases(); err == nil {
		for _, d := range allDB {
			if (d.Kind == "redis" && !scopes.AllowsRedis(d.Alias)) || (d.Kind != "redis" && !scopes.AllowsDB(d.Alias)) {
				continue
			}
			item := map[string]any{
				"alias":    d.Alias,
				"kind":     d.Kind,
				"writable": !d.ReadOnly,
			}
			if d.Note != "" {
				item["note"] = d.Note
			}
			dbs = append(dbs, item)
		}
	}
	searches := make([]map[string]any, 0)
	if allSE, err := s.store.ListSearchEngines(); err == nil {
		for _, se := range allSE {
			if !scopes.AllowsSearch(se.Alias) {
				continue
			}
			searches = append(searches, map[string]any{
				"alias": se.Alias,
				"kind":  se.Kind,
				"note":  se.Note,
			})
		}
	}
	servers := make([]map[string]any, 0)
	if allSSH, err := s.store.ListAllSSHHosts(); err == nil {
		for _, h := range allSSH {
			if !scopes.AllowsSSH(h.Alias) {
				continue
			}
			servers = append(servers, map[string]any{
				"alias":    h.Alias,
				"host":     h.Host,
				"writable": !h.ReadOnly,
				"note":     h.Note,
			})
		}
	}
	customs := make([]string, 0)
	if cts, err := s.store.ListCustomTools(); err == nil {
		for _, ct := range cts {
			if ct.Enabled {
				customs = append(customs, s.customToolExposedName(ct.Name))
			}
		}
	}
	upstreams := make([]map[string]any, 0)
	if ups, err := s.store.ListUpstreamMCPs(); err == nil {
		for _, u := range ups {
			if u.Enabled {
				upstreams = append(upstreams, map[string]any{
					"alias":       u.Alias,
					"expose_mode": u.ExposeMode,
					"tool_count":  len(u.CachedTools),
				})
			}
		}
	}
	return map[string]any{
		"databases":      dbs,
		"search_engines": searches,
		"servers":        servers,
		"custom_tools":   customs,
		"upstream_mcps":  upstreams,
	}
}

func (s *Server) registerWorkspaceAndRepoTools() {
	// 0. Project Context Discovery (Maps cwd -> bound DBs/Schemas, SSH hosts/containers, rules, and .env keys)
	s.register(ToolSpec{
		Name:        "project_context",
		Description: "One-shot workspace bootstrap: active environment & guardrails, active tasks & handoffs, bound DB/Redis/Search/SSH defaults, and runbooks.",
		InputSchema: objSchema(map[string]any{
			"cwd": prop("string", "Optional current working directory path to auto-match a registered project workspace"),
			"env": prop("string", "Optional workspace environment slug (defaults to active environment)"),
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			reqCWD := strings.TrimSpace(argStr(c.Args, "cwd"))
			var ws *store.Workspace
			cwdMatched := true
			if reqCWD != "" {
				if matched, err := s.store.FindWorkspaceByCWD(reqCWD); err == nil && matched != nil {
					ws = matched
				} else {
					cwdMatched = false
				}
			}

			// If caller explicitly passed a cwd that does NOT match any registered project workspace,
			// do NOT leak an unrelated project's bindings/profile; instead return global shared pool resources.
			if reqCWD != "" && !cwdMatched {
				reg := make([]map[string]string, 0)
				if allWS, err := s.store.ListWorkspaces(); err == nil {
					for _, w := range allWS {
						reg = append(reg, map[string]string{"name": w.Name, "path": w.Path})
					}
				}
				return ToolResult{
					Data: map[string]any{
						"scope":                 "global_only",
						"cwd_matched":           false,
						"requested_cwd":         reqCWD,
						"global_resources":      s.buildGlobalResourceCatalog(c.Token.Scopes),
						"registered_workspaces": reg,
						"hint":                  "Current directory is not registered as a project workspace. Global pool resources (databases, search_engines, servers, custom_tools, upstream_mcps) can be called directly with an explicit alias. Add this directory in Devgent Box Projects to enable CodeGraph, Plans, Runbooks, and auto-default bindings.",
					},
					Target:         "global-pool",
					PrivacySummary: "global shared pool (cwd not registered as project)",
				}, nil
			}

			if ws == nil {
				ws = c.Workspace
			}
			if ws == nil {
				wss, _ := s.store.ListWorkspaces()
				if len(wss) > 0 {
					ws = &wss[0]
				}
			}
			if ws == nil {
				return ToolResult{
					Data: map[string]any{
						"scope":            "global_only",
						"cwd_matched":      false,
						"global_resources": s.buildGlobalResourceCatalog(c.Token.Scopes),
						"hint":             "No project workspace configured yet; global pool resources can still be called directly by alias.",
					},
					Target:         "global-pool",
					PrivacySummary: "global shared pool",
				}, nil
			}
			reqEnvSlug := strings.TrimSpace(argStr(c.Args, "env"))
			resolvedEnv, envErr := s.store.ResolveWorkspaceEnvironment(ws.ID, reqEnvSlug)
			if reqEnvSlug != "" && envErr != nil {
				return ToolResult{Target: ws.Name}, envErr
			}
			allEnvs, _ := s.store.ListResolvedEnvironments(ws.ID)

			bindings, _ := s.store.ListWorkspaceBindings(ws.ID)
			rules, _ := s.store.ListCodeRules(ws.ID)
			envs, _ := s.store.ListEnvVars(ws.ID, "", false)
			runbooks, _ := s.store.ListProjectRunbooks(ws.ID)
			services, _ := s.store.ListProjectServices(ws.ID)
			profile := project.Discover(ws.Path)
			if aip := s.store.GetProjectAIProfile(ws.ID); aip != nil {
				profile.AISummary = aip.Summary
				profile.AIArchitecture = aip.Architecture
				profile.AISource = aip.Source
				profile.AIUpdatedAt = aip.UpdatedAt
			}

			allDBWritable := map[string]bool{}
			if allDBs, err := s.store.ListAllDatabases(); err == nil {
				for _, d := range allDBs {
					allDBWritable[d.ID] = !d.ReadOnly
				}
			}
			boundDBs := make([]map[string]any, 0)
			boundSSH := make([]map[string]any, 0)
			boundSearch := make([]map[string]any, 0)

			if resolvedEnv != nil && len(resolvedEnv.Mounts) > 0 {
				for _, m := range resolvedEnv.Mounts {
					if !m.Enabled || m.TargetMissing {
						continue
					}
					switch m.TargetType {
					case "database", "redis":
						if (m.TargetKind == "redis" && !c.Token.Scopes.AllowsRedis(m.TargetAlias)) || (m.TargetKind != "redis" && !c.Token.Scopes.AllowsDB(m.TargetAlias)) {
							continue
						}
						effWritable := m.EffectiveGuardrail.DataMutate == policy.GateAllow && !m.EffectiveGuardrail.IsForceReadOnlyTx()
						entry := map[string]any{
							"alias":      m.TargetAlias,
							"kind":       m.TargetKind,
							"slot_key":   m.SlotKey,
							"is_default": m.IsDefault,
							"writable":   effWritable,
						}
						if m.Inherited {
							entry["inherited_from"] = m.InheritedFromSlug
						}
						if m.Config.DatabaseOverride != "" {
							entry["database_override"] = m.Config.DatabaseOverride
						}
						if m.Config.SchemaOverride != "" {
							entry["default_schema"] = m.Config.SchemaOverride
						}
						if m.Config.KeyPrefix != "" {
							entry["key_prefix"] = m.Config.KeyPrefix
						}
						if m.Note != "" {
							entry["note"] = m.Note
						}
						boundDBs = append(boundDBs, entry)
					case "ssh":
						if !c.Token.Scopes.AllowsSSH(m.TargetAlias) {
							continue
						}
						boundSSH = append(boundSSH, map[string]any{
							"alias":      m.TargetAlias,
							"host":       m.TargetEndpoint,
							"slot_key":   m.SlotKey,
							"is_default": m.IsDefault,
							"host_exec":  m.EffectiveGuardrail.HostExec,
							"fs_write":   m.EffectiveGuardrail.FSWrite,
							"log_paths":  m.Config.LogPaths,
							"containers": m.Config.Containers,
							"note":       m.Note,
						})
					case "search":
						if !c.Token.Scopes.AllowsSearch(m.TargetAlias) {
							continue
						}
						boundSearch = append(boundSearch, map[string]any{
							"alias":         m.TargetAlias,
							"kind":          m.TargetKind,
							"endpoint":      m.TargetEndpoint,
							"slot_key":      m.SlotKey,
							"is_default":    m.IsDefault,
							"default_index": m.Config.IndexOverride,
							"note":          m.Note,
						})
					}
				}
			}
			if len(boundDBs) == 0 && len(boundSSH) == 0 && len(boundSearch) == 0 {
				for _, b := range bindings {
					if b.ResourceType == "database" {
						if (b.Kind == "redis" && !c.Token.Scopes.AllowsRedis(b.Alias)) || (b.Kind != "redis" && !c.Token.Scopes.AllowsDB(b.Alias)) {
							continue
						}
						entry := map[string]any{
							"alias":      b.Alias,
							"kind":       b.Kind,
							"is_default": b.IsDefault,
							"writable":   allDBWritable[b.ResourceID],
						}
						if b.DefaultSchema != "" {
							entry["default_schema"] = b.DefaultSchema
						}
						if b.KeyPrefix != "" {
							entry["key_prefix"] = b.KeyPrefix
						}
						if b.Note != "" {
							entry["note"] = b.Note
						}
						boundDBs = append(boundDBs, entry)
					} else if b.ResourceType == "ssh" {
						if !c.Token.Scopes.AllowsSSH(b.Alias) {
							continue
						}
						boundSSH = append(boundSSH, map[string]any{
							"alias":      b.Alias,
							"host":       b.Host,
							"is_default": b.IsDefault,
							"log_paths":  b.LogPaths,
							"containers": b.Containers,
							"note":       b.Note,
						})
					} else if b.ResourceType == "search" {
						if !c.Token.Scopes.AllowsSearch(b.Alias) {
							continue
						}
						boundSearch = append(boundSearch, map[string]any{
							"alias":         b.Alias,
							"kind":          b.Kind,
							"endpoint":      b.Host,
							"is_default":    b.IsDefault,
							"default_index": b.DefaultSchema,
							"note":          b.Note,
						})
					}
				}
			}

			pinnedRunbooks := make([]map[string]any, 0)
			for _, rb := range runbooks {
				if rb.Pinned {
					pinnedRunbooks = append(pinnedRunbooks, map[string]any{
						"title":    rb.Title,
						"category": rb.Category,
						"content":  rb.Content,
					})
				}
			}

			localServices := make([]map[string]any, 0, len(services))
			for _, sv := range services {
				status := "stopped"
				if s.runner != nil {
					status = s.runner.Status(sv.ID).Status
				}
				localServices = append(localServices, map[string]any{
					"name":     sv.Name,
					"env_name": sv.EnvName,
					"port":     sv.Port,
					"status":   status,
				})
			}

			projInfo := map[string]any{
				"id":       ws.ID,
				"name":     ws.Name,
				"path":     ws.Path,
				"vcs_kind": ws.VCSKind,
			}
			activeBranch := ""
			if branch, head, dirty := scm.CurrentStatus(ctx, ws.Path); branch != "" {
				activeBranch = branch
				projInfo["branch"] = branch
				if head != "" {
					projInfo["head"] = head
				}
				if dirty > 0 {
					projInfo["dirty_files"] = dirty
				}
			}

			activeHandoffs := make([]map[string]any, 0)
			if hList, err := s.store.ListProjectHandoffs(ws.ID, activeBranch, false); err == nil {
				for i, h := range hList {
					if i >= 5 {
						break
					}
					activeHandoffs = append(activeHandoffs, map[string]any{
						"id":           h.ID,
						"branch":       h.Branch,
						"title":        h.Title,
						"summary":      h.Summary,
						"author_agent": h.AuthorAgent,
						"updated_at":   h.UpdatedAt,
					})
				}
			}

			activePlans := make([]map[string]any, 0)
			if pList, err := s.store.ListProjectPlans(ws.ID, activeBranch, ""); err == nil {
				for _, p := range pList {
					if p.Status == "completed" {
						continue
					}
					doneCnt := 0
					for _, st := range p.Steps {
						if st.Status == "done" {
							doneCnt++
						}
					}
					activePlans = append(activePlans, map[string]any{
						"id":       p.ID,
						"title":    p.Title,
						"status":   p.Status,
						"branch":   p.Branch,
						"goal":     p.Goal,
						"progress": fmt.Sprintf("%d/%d", doneCnt, len(p.Steps)),
					})
					if len(activePlans) >= 4 {
						break
					}
				}
			}

			activeTasks := make([]map[string]any, 0)
			if tList, err := s.store.ListTasks(store.TaskFilter{WorkspaceID: ws.ID, Status: "active"}); err == nil {
				for _, t := range tList {
					doneCnt := 0
					nextStep := ""
					for _, st := range t.Steps {
						if st.Status == "done" {
							doneCnt++
						} else if nextStep == "" {
							nextStep = st.Title
						}
					}
					item := map[string]any{
						"id":       t.ID,
						"title":    t.Title,
						"status":   t.Status,
						"progress": fmt.Sprintf("%d/%d", doneCnt, len(t.Steps)),
					}
					if t.EnvSlug != "" {
						item["env"] = t.EnvSlug
					}
					if t.Branch != "" {
						item["branch"] = t.Branch
					}
					if nextStep != "" {
						item["next_step"] = nextStep
					}
					if t.HandoffCount > 0 {
						item["handoff_count"] = t.HandoffCount
					}
					activeTasks = append(activeTasks, item)
					if len(activeTasks) >= 4 {
						break
					}
				}
			}

			envCatalog := make([]map[string]any, 0, len(allEnvs))
			for _, ev := range allEnvs {
				entry := map[string]any{
					"slug":             ev.Slug,
					"name":             ev.Name,
					"is_active":        ev.IsActive,
					"read_only_locked": ev.ReadOnlyLocked,
					"policy":           ev.PolicyProfile.Name,
					"mount_count":      len(ev.Mounts),
				}
				if ev.VerifyCmd != "" {
					entry["verify_cmd"] = ev.VerifyCmd
				}
				envCatalog = append(envCatalog, entry)
			}
			respData := map[string]any{
				"scope":              "project",
				"cwd_matched":        cwdMatched,
				"project":            projInfo,
				"active_environment": buildEnvironmentContextSummary(resolvedEnv),
				"environments":       envCatalog,
				"profile":            profile,
				"bound_databases":    boundDBs,
				"global_resources":   s.buildGlobalResourceCatalog(c.Token.Scopes),
				"active_tasks":       activeTasks,
				"active_handoffs":    activeHandoffs,
				"active_plans":       activePlans,
			}
			if len(boundSSH) > 0 {
				respData["bound_servers"] = boundSSH
			}
			if len(boundSearch) > 0 {
				respData["bound_search_engines"] = boundSearch
			}
			if len(pinnedRunbooks) > 0 {
				respData["pinned_runbooks"] = pinnedRunbooks
			}
			if len(runbooks) > 0 {
				respData["total_runbooks"] = len(runbooks)
			}
			if len(localServices) > 0 {
				respData["local_services"] = localServices
			}
			if len(rules) > 0 {
				respData["code_rules"] = rules
			}
			if len(envs) > 0 {
				respData["env_var_count"] = len(envs)
			}
			return ToolResult{
				Data:           respData,
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("%d dbs · %d search · %d servers · %d runbooks · %d services", len(boundDBs), len(boundSearch), len(boundSSH), len(runbooks), len(localServices)),
			}, nil
		},
	})

	// 1. Repository Evolution & Risk Radar
	s.register(ToolSpec{
		Name:        "repo_history",
		Description: "Get recent Git/SVN commits and contributor summary for the workspace.",
		InputSchema: objSchema(map[string]any{
			"cwd":   prop("string", "Optional working directory path to select project workspace"),
			"limit": prop("integer", "Max commits to inspect (default 30)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			dash := scm.BuildDashboard(ctx, ws.Path, argInt(c.Args, "limit", 60))
			return ToolResult{
				Data:           dash,
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("%s · %d commits · %d risks", dash.VCSKind, dash.TotalCommits, len(dash.Risks)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "repo_diff",
		Description: "Get unified diff of a Git commit hash or SVN revision.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":  prop("string", "Optional working directory path"),
			"hash": prop("string", "Commit SHA or SVN revision (e.g. a94f21c or r120)"),
		}, "hash"),
		Visible: func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			hash := strings.TrimSpace(argStr(c.Args, "hash"))
			if hash == "" {
				return ToolResult{Target: ws.Name}, errors.New(`missing required argument "hash" for repo diff (call repo(action="history") or repo_history first to get a commit SHA/revision)`)
			}
			diff, err := scm.GetCommitDiff(ctx, ws.Path, hash)
			if err != nil {
				return ToolResult{Target: hash}, err
			}
			return ToolResult{
				Data:           map[string]any{"hash": hash, "diff": diff},
				Target:         hash,
				PrivacySummary: vault.DigestSummary([]byte(diff)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "repo_risk_radar",
		Description: "Get frequently changed files, co-changed file pairs, and path coding rules.",
		InputSchema: objSchema(map[string]any{
			"cwd":  prop("string", "Optional working directory path"),
			"path": prop("string", "Optional file path filter"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			dash := scm.BuildDashboard(ctx, ws.Path, 200)
			rules, _ := s.store.ListCodeRules(ws.ID)
			filter := argStr(c.Args, "path")
			co := dash.CoChanges
			risks := dash.Risks
			if filter != "" {
				var fCo []scm.CoChangePair
				for _, p := range co {
					if strings.Contains(p.FileA, filter) || strings.Contains(p.FileB, filter) {
						fCo = append(fCo, p)
					}
				}
				var fRisk []scm.RiskFile
				for _, r := range risks {
					if strings.Contains(r.Path, filter) {
						fRisk = append(fRisk, r)
					}
				}
				co, risks = fCo, fRisk
			}
			return ToolResult{
				Data: map[string]any{
					"workspace": ws.Name,
					"risks":     risks,
					"cochanges": co,
					"rules":     rules,
				},
				Target:         filter,
				PrivacySummary: fmt.Sprintf("%d risks · %d cochanges · %d rules", len(risks), len(co), len(rules)),
			}, nil
		},
	})
}

func (s *Server) registerEnvSchemaTool() {
	// 4. .env Vault Schema (Keys & status ONLY, never secret values!)
	s.register(ToolSpec{
		Name:        "env_schema",
		Description: "Inspect .env variable names and SET/MISSING status (never returns secret values).",
		InputSchema: objSchema(map[string]any{
			"cwd": prop("string", "Optional project working directory path"),
			"env": prop("string", "Optional environment name (e.g. dev, staging)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.EnvSchema },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			envName := strings.TrimSpace(argStr(c.Args, "env"))
			if resolvedEnv, rErr := s.store.ResolveWorkspaceEnvironment(ws.ID, envName); rErr == nil && resolvedEnv != nil {
				for _, m := range resolvedEnv.Mounts {
					if m.Enabled && m.SlotKind == "env_group" && m.TargetType == "env_vault" && m.TargetID != "" {
						envName = m.TargetID
						break
					}
				}
			}
			items, err := s.env.Schema(ws.ID, envName)
			if err != nil {
				return ToolResult{}, err
			}
			return ToolResult{
				Data:           items,
				Target:         envName,
				PrivacySummary: fmt.Sprintf("%d env keys (values omitted)", len(items)),
			}, nil
		},
	})
}
