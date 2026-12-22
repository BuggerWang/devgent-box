package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/engine/ports"
	"github.com/BuggerWang/devgent-box/internal/engine/toolchain"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) sessionEnvKey(c ToolCallContext) string {
	if strings.TrimSpace(c.SessionID) != "" {
		return "sess:" + strings.TrimSpace(c.SessionID)
	}
	if c.Token != nil && c.Token.ID != "" {
		return "tok:" + c.Token.ID
	}
	if strings.TrimSpace(c.ClientName) != "" {
		return "client:" + strings.TrimSpace(c.ClientName)
	}
	return "default"
}

func (s *Server) getSessionEnv(c ToolCallContext) string {
	s.sessMu.RLock()
	defer s.sessMu.RUnlock()
	if s.activeEnv == nil {
		return ""
	}
	return s.activeEnv[s.sessionEnvKey(c)]
}

func (s *Server) setSessionEnv(c ToolCallContext, envIDOrSlug string) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	if s.activeEnv == nil {
		s.activeEnv = make(map[string]string)
	}
	v := strings.TrimSpace(envIDOrSlug)
	if v == "" {
		delete(s.activeEnv, s.sessionEnvKey(c))
	} else {
		s.activeEnv[s.sessionEnvKey(c)] = v
	}
}

func (s *Server) registerEnvAndTaskV2Tools() {
	// 1. env_context: First-class session environment inspection, binding, health check & branching
	s.register(ToolSpec{
		Name:        "env_context",
		Description: "Inspect, bind, health-check, or branch dynamic full-stack development environments (repos, services, databases, search, logs, and variable wiring) for the current Agent session.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{
					"type":        "string",
					"enum":        []string{"get", "list", "use", "check", "branch"},
					"description": "get (active env blueprint), list (all environments), use (bind session to env or task), check (parallel connectivity & port probe), branch (create isolated branch environment).",
				},
				"env":           map[string]any{"type": "string", "description": "Environment slug or ID"},
				"task_id":       map[string]any{"type": "string", "description": "Optional task ID when action=use to auto-bind to the task's environment"},
				"branch_slug":   map[string]any{"type": "string", "description": "New branch environment slug when action=branch"},
				"git_branch":    map[string]any{"type": "string", "description": "Optional git branch override when action=branch"},
				"isolate_ports": map[string]any{"type": "boolean", "description": "Offset local service ports (+1) when action=branch"},
				"cwd":           map[string]any{"type": "string", "description": "Optional working directory hint"},
			},
		},
		Annotations: readOnlyHints("Environment Context"),
		Handle:      s.handleMCPEnvContext,
	})

	// 2. env_service: Closed-loop local service lifecycle, live logs, DAG orchestration & port radar
	s.register(ToolSpec{
		Name:        "env_service",
		Description: "Manage local services, DAG startup, AI error log slicing, port radar, and verification checks inside the active environment: status, logs (supports mode=errors deduplicated exception clusters & level filter), start/restart/stop, start_all/stop_all (topological DAG + readiness probes), ports (local listening port conflict radar), or verify.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{
					"type":        "string",
					"enum":        []string{"status", "logs", "start", "restart", "stop", "start_all", "stop_all", "ports", "verify"},
					"description": "status | logs | start | restart | stop | start_all (DAG wave launch + readiness probes) | stop_all (reverse DAG stop) | ports (local TCP listening radar) | verify.",
				},
				"service": map[string]any{"type": "string", "description": "Service name, slot_key, or ID (required for logs/start/restart/stop)"},
				"env":     map[string]any{"type": "string", "description": "Optional environment slug override"},
				"mode":    map[string]any{"type": "string", "description": "For action=logs: tail (default) | errors (token-saving deduplicated error clusters with +/-3 context lines)"},
				"level":   map[string]any{"type": "string", "description": "Optional log level filter: error | warn | info | debug"},
				"tail":    map[string]any{"type": "integer", "description": "Max log lines (default 80)"},
				"grep":    map[string]any{"type": "string", "description": "Optional case-insensitive filter on service logs or trace_id"},
				"command": map[string]any{"type": "string", "description": "Optional ad-hoc test command override when action=verify"},
				"cwd":     map[string]any{"type": "string", "description": "Optional working directory hint"},
			},
		},
		Annotations: writeHints("Environment Runtime & Verify", false),
		Handle:      s.handleMCPEnvService,
	})

	// 3. task_hub: Unified cross-repository Tasks & Agent Handoff Checkpoints
	s.register(ToolSpec{
		Name:        "task_hub",
		Description: "Unified engineering tasks & cross-Agent handoff timeline: list/get tasks, create/update steps, bind environments, and record structured handoff checkpoints across sessions.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{
					"type":        "string",
					"enum":        []string{"list", "get", "save", "step", "handoff"},
					"description": "list (tasks), get (task + handoff timeline), save (create/update task), step (update step status), handoff (append structured checkpoint).",
				},
				"task_id":       map[string]any{"type": "string", "description": "Task ID"},
				"env":           map[string]any{"type": "string", "description": "Environment slug or ID to filter or bind"},
				"status":        map[string]any{"type": "string", "description": "Status filter or target status"},
				"title":         map[string]any{"type": "string", "description": "Task or handoff checkpoint title"},
				"goal":          map[string]any{"type": "string", "description": "Task goal"},
				"summary":       map[string]any{"type": "string", "description": "Handoff findings, root cause, decisions & next step"},
				"step_id":       map[string]any{"type": "string", "description": "Step ID when action=step"},
				"verify_status": map[string]any{"type": "string", "description": "passed | failed when action=handoff"},
				"files":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Changed or key files"},
				"steps":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Step titles when creating a task"},
				"cwd":           map[string]any{"type": "string", "description": "Optional repository path"},
			},
		},
		Annotations: writeHints("Task & Handoff Hub", false),
		Handle:      s.handleMCPTaskHub,
	})
}

func (s *Server) formatEnvBlueprint(env *store.ResolvedEnvironment) map[string]any {
	repos := make([]map[string]any, 0)
	services := make([]map[string]any, 0)
	datastores := make([]map[string]any, 0)
	remote := make([]map[string]any, 0)

	for _, m := range env.Mounts {
		if !m.Enabled {
			continue
		}
		switch m.SlotKind {
		case "code_repo":
			repos = append(repos, map[string]any{
				"role":   m.SlotKey,
				"name":   m.TargetAlias,
				"path":   m.TargetEndpoint,
				"branch": m.Config.BranchOverride,
			})
		case "workload":
			if m.TargetType == "local_service" {
				item := map[string]any{
					"role":     m.SlotKey,
					"name":     m.TargetAlias,
					"endpoint": m.TargetEndpoint,
					"access":   m.AccessMode,
				}
				if s.runner != nil {
					rt := s.runner.Status(m.TargetID)
					item["status"] = rt.Status
					if rt.PID > 0 {
						item["pid"] = rt.PID
					}
				}
				services = append(services, item)
			} else if m.TargetType == "ssh" {
				remote = append(remote, map[string]any{
					"role":      m.SlotKey,
					"host":      m.TargetAlias,
					"access":    m.AccessMode,
					"log_paths": m.Config.LogPaths,
				})
			}
		case "datastore":
			datastores = append(datastores, map[string]any{
				"role":   m.SlotKey,
				"alias":  m.TargetAlias,
				"kind":   m.TargetKind,
				"access": m.AccessMode,
				"schema": m.Config.SchemaOverride,
				"index":  m.Config.IndexOverride,
				"prefix": m.Config.KeyPrefix,
				"locked": m.PoolLocked,
			})
		}
	}
	tasks, _ := s.store.ListTasks(store.TaskFilter{EnvID: env.ID, Status: "active"})
	taskLite := make([]map[string]any, 0, len(tasks))
	for _, t := range tasks {
		taskLite = append(taskLite, map[string]any{"id": t.ID, "title": t.Title, "status": t.Status})
	}
	return map[string]any{
		"id":               env.ID,
		"slug":             env.Slug,
		"name":             env.Name,
		"read_only_locked": env.ReadOnlyLocked,
		"verify_cmd":       env.VerifyCmd,
		"health_url":       env.HealthURL,
		"repos":            repos,
		"services":         services,
		"datastores":       datastores,
		"remote_hosts":     remote,
		"active_tasks":     taskLite,
	}
}

func (s *Server) handleMCPEnvContext(ctx context.Context, c ToolCallContext) (ToolResult, error) {
	action := strings.ToLower(strings.TrimSpace(argStr(c.Args, "action")))
	if action == "" {
		action = "get"
	}
	ws := s.resolveWorkspace(c)
	wsID := ""
	if ws != nil {
		wsID = ws.ID
	}

	switch action {
	case "list":
		all, err := s.store.ListAllResolvedEnvironments()
		if err != nil {
			return ToolResult{}, err
		}
		sessEnv := s.getSessionEnv(c)
		items := make([]map[string]any, 0, len(all))
		for _, e := range all {
			items = append(items, map[string]any{
				"id":               e.ID,
				"slug":             e.Slug,
				"name":             e.Name,
				"is_default":       e.IsActive,
				"session_bound":    sessEnv != "" && (strings.EqualFold(sessEnv, e.Slug) || sessEnv == e.ID),
				"read_only_locked": e.ReadOnlyLocked,
				"mount_count":      len(e.Mounts),
			})
		}
		return ToolResult{Data: map[string]any{"environments": items, "session_env": sessEnv}, Target: "environments", PrivacySummary: fmt.Sprintf("list %d environments", len(items))}, nil

	case "use":
		taskID := strings.TrimSpace(argStr(c.Args, "task_id"))
		envKey := strings.TrimSpace(argStr(c.Args, "env"))
		if taskID != "" && envKey == "" {
			if t, _ := s.store.GetTask(taskID); t != nil && t.EnvID != "" {
				envKey = t.EnvID
			}
		}
		if envKey == "" {
			s.setSessionEnv(c, "")
			return ToolResult{Data: map[string]any{"cleared": true}, Target: "env:default", PrivacySummary: "cleared session environment binding"}, nil
		}
		env, err := s.store.ResolveGlobalEnvironment(envKey, wsID)
		if err != nil || env == nil {
			return ToolResult{}, fmt.Errorf("environment %q not found", envKey)
		}
		s.setSessionEnv(c, env.ID)
		return ToolResult{
			Data:           map[string]any{"bound": true, "environment": s.formatEnvBlueprint(env)},
			Target:         "env:" + env.Slug,
			PrivacySummary: "session bound to env " + env.Slug,
		}, nil

	case "check":
		_, env, err := s.resolveCallEnvironment(c)
		if err != nil {
			return ToolResult{}, err
		}
		if env == nil {
			return ToolResult{}, errors.New("no active environment found")
		}
		rep, err := s.store.CheckEnvironmentHealth(ctx, env.ID)
		if err != nil {
			return ToolResult{}, err
		}
		return ToolResult{Data: rep, Target: "env:" + env.Slug, PrivacySummary: fmt.Sprintf("health check %s (%d/%d ok)", env.Slug, rep.ReadyCount, rep.TotalCount)}, nil

	case "branch":
		_, env, err := s.resolveCallEnvironment(c)
		if err != nil || env == nil {
			return ToolResult{}, errors.New("source environment not found")
		}
		bSlug := strings.TrimSpace(argStr(c.Args, "branch_slug"))
		if bSlug == "" {
			bSlug = fmt.Sprintf("%s-branch-%d", env.Slug, time.Now().Unix()%1000)
		}
		isoPorts := true
		if v, ok := c.Args["isolate_ports"].(bool); ok {
			isoPorts = v
		}
		br, err := s.store.CreateBranchEnvironment(env.ID, store.BranchEnvironmentParams{
			Slug:          bSlug,
			Name:          env.Name + " · " + bSlug,
			Branch:        argStr(c.Args, "git_branch"),
			IsolatePorts:  isoPorts,
			IsolatePrefix: true,
			CopyEnvVars:   true,
		})
		if err != nil {
			return ToolResult{}, err
		}
		s.setSessionEnv(c, br.ID)
		return ToolResult{Data: s.formatEnvBlueprint(br), Target: "env:" + br.Slug, PrivacySummary: "created & bound branch env " + br.Slug}, nil

	default: // "get"
		_, env, err := s.resolveCallEnvironment(c)
		if err != nil {
			return ToolResult{}, err
		}
		if env == nil {
			return ToolResult{Data: map[string]any{"environment": nil}, Target: "env:none", PrivacySummary: "no environment configured"}, nil
		}
		return ToolResult{Data: s.formatEnvBlueprint(env), Target: "env:" + env.Slug, PrivacySummary: "inspect env " + env.Slug}, nil
	}
}

func (s *Server) findServiceInEnv(env *store.ResolvedEnvironment, ws *store.Workspace, query string) (*store.ProjectService, error) {
	q := strings.TrimSpace(query)
	wsID := ""
	if ws != nil {
		wsID = ws.ID
	} else if env != nil {
		wsID = store.PrimaryWorkspaceIDForEnv(env)
	}
	candidates := make([]store.ProjectService, 0)
	if env != nil {
		for _, m := range env.Mounts {
			if m.Enabled && m.TargetType == "local_service" {
				if sv, _ := s.store.GetProjectService(m.TargetID); sv != nil {
					candidates = append(candidates, *sv)
					if strings.EqualFold(m.SlotKey, q) {
						return sv, nil
					}
				}
			}
		}
	}
	if wsID != "" && len(candidates) == 0 {
		candidates, _ = s.store.ListProjectServices(wsID)
	}
	if q == "" && len(candidates) == 1 {
		return &candidates[0], nil
	}
	for i := range candidates {
		if candidates[i].ID == q || strings.EqualFold(candidates[i].Name, q) {
			return &candidates[i], nil
		}
	}
	return nil, fmt.Errorf("service %q not found in active environment", q)
}

func (s *Server) handleMCPEnvService(ctx context.Context, c ToolCallContext) (ToolResult, error) {
	action := strings.ToLower(strings.TrimSpace(argStr(c.Args, "action")))
	if action == "" {
		action = "status"
	}
	ws, env, err := s.resolveCallEnvironment(c)
	if err != nil {
		return ToolResult{}, err
	}

	switch action {
	case "status":
		if env == nil {
			return ToolResult{}, errors.New("no active environment")
		}
		return ToolResult{Data: s.formatEnvBlueprint(env)["services"], Target: "env:" + env.Slug, PrivacySummary: "service status in " + env.Slug}, nil

	case "logs":
		if s.runner == nil {
			return ToolResult{}, errors.New("service runner unavailable")
		}
		sv, fErr := s.findServiceInEnv(env, ws, argStr(c.Args, "service"))
		if fErr != nil {
			return ToolResult{}, fErr
		}
		if strings.EqualFold(strings.TrimSpace(argStr(c.Args, "mode")), "errors") {
			rep := s.runner.ErrorClusters(sv.ID, 3, 10)
			return ToolResult{
				Data:           map[string]any{"service": sv.Name, "error_report": rep},
				Target:         "service:" + sv.Name,
				PrivacySummary: fmt.Sprintf("sliced %d error clusters from %d lines of %s", len(rep.Clusters), rep.TotalLogLines, sv.Name),
			}, nil
		}
		tail := argInt(c.Args, "tail", 80)
		lines := s.runner.Logs(sv.ID, tail)
		grep := strings.ToLower(strings.TrimSpace(argStr(c.Args, "grep")))
		level := strings.ToLower(strings.TrimSpace(argStr(c.Args, "level")))
		out := make([]string, 0, len(lines))
		for _, l := range lines {
			if level != "" && !strings.EqualFold(l.Level, level) {
				continue
			}
			if grep != "" && !strings.Contains(strings.ToLower(l.Text), grep) && !strings.Contains(strings.ToLower(l.TraceID), grep) {
				continue
			}
			lvlTag := strings.ToUpper(l.Level)
			if lvlTag == "" {
				lvlTag = strings.ToUpper(l.Stream)
			}
			out = append(out, fmt.Sprintf("%s [%s] %s", l.TS, lvlTag, l.Text))
		}
		return ToolResult{Data: map[string]any{"service": sv.Name, "lines": out}, Target: "service:" + sv.Name, PrivacySummary: fmt.Sprintf("read %d log lines of %s", len(out), sv.Name)}, nil

	case "start_all", "stop_all":
		if s.runner == nil {
			return ToolResult{}, errors.New("service runner unavailable")
		}
		if env != nil {
			if gErr := policy.CheckGate(env.EffectivePolicy.ProcessLifecycle, "process_lifecycle", env.Slug); gErr != nil {
				return ToolResult{Denied: true}, gErr
			}
		}
		wsID := ""
		if ws != nil {
			wsID = ws.ID
		} else if env != nil {
			wsID = store.PrimaryWorkspaceIDForEnv(env)
		}
		svcs, lErr := s.store.ListProjectServices(wsID)
		if lErr != nil || len(svcs) == 0 {
			return ToolResult{}, errors.New("no local services configured in workspace")
		}
		if action == "stop_all" {
			rts := s.runner.StopStack(svcs)
			return ToolResult{Data: map[string]any{"stopped": len(rts), "runtimes": rts}, Target: "stack:stop", PrivacySummary: fmt.Sprintf("stopped %d services", len(rts))}, nil
		}
		envID := ""
		if env != nil {
			envID = env.ID
		}
		rep, sErr := s.runner.StartStack(ctx, svcs, envID, false, 20*time.Second)
		if sErr != nil {
			return ToolResult{}, sErr
		}
		return ToolResult{Data: rep, Target: "stack:start", PrivacySummary: fmt.Sprintf("DAG started %d services in %d waves (ok=%v)", len(rep.Steps), rep.WaveCount, rep.OK)}, nil

	case "ports":
		list, pErr := ports.ScanListening(ctx)
		if pErr != nil {
			return ToolResult{}, pErr
		}
		return ToolResult{Data: map[string]any{"count": len(list), "ports": list}, Target: "local:ports", PrivacySummary: fmt.Sprintf("scanned %d listening TCP ports", len(list))}, nil

	case "start", "restart", "stop":
		if s.runner == nil {
			return ToolResult{}, errors.New("service runner unavailable")
		}
		sv, fErr := s.findServiceInEnv(env, ws, argStr(c.Args, "service"))
		if fErr != nil {
			return ToolResult{}, fErr
		}
		envKey := ""
		if env != nil {
			envKey = env.ID
			if gErr := policy.CheckGate(env.EffectivePolicy.ProcessLifecycle, "process_lifecycle", env.Slug); gErr != nil {
				return ToolResult{Denied: true}, gErr
			}
		}
		if action == "stop" || action == "restart" {
			_, _ = s.runner.Stop(sv.ID)
			if action == "stop" {
				return ToolResult{Data: map[string]any{"service": sv.Name, "status": "stopped"}, Target: "service:" + sv.Name, PrivacySummary: "stopped service " + sv.Name}, nil
			}
		}
		rt, sErr := s.runner.StartInEnv(*sv, envKey, false)
		if sErr != nil {
			return ToolResult{}, sErr
		}
		return ToolResult{Data: rt, Target: "service:" + sv.Name, PrivacySummary: action + " service " + sv.Name}, nil

	case "verify":
		if env == nil {
			return ToolResult{}, errors.New("no active environment for verify")
		}
		if gErr := policy.CheckGate(env.EffectivePolicy.ProcessLifecycle, "verify", env.Slug); gErr != nil {
			return ToolResult{Denied: true}, gErr
		}
		cmdStr := strings.TrimSpace(argStr(c.Args, "command"))
		if cmdStr == "" {
			cmdStr = strings.TrimSpace(env.VerifyCmd)
		}
		primaryWS := ws
		if primaryWS == nil {
			if pid := store.PrimaryWorkspaceIDForEnv(env); pid != "" {
				primaryWS, _ = s.store.GetWorkspace(pid)
			}
		}
		res := map[string]any{"env": env.Slug, "ok": true}
		t0 := time.Now()
		if cmdStr != "" {
			if primaryWS == nil {
				return ToolResult{}, errors.New("environment has no mounted code repository to run verify command")
			}
			vCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			var tcSpecs []toolchain.Spec
			for _, m := range env.Mounts {
				if m.Enabled && m.TargetType == "toolchain" {
					if tc, _ := s.store.GetToolchain(m.TargetID); tc != nil {
						tcSpecs = append(tcSpecs, tc.ToSpec())
					}
				}
			}
			childEnv := toolchain.ApplyToolchainsToEnv(nil, tcSpecs)
			var cmd *exec.Cmd
			if runtime.GOOS == "windows" {
				cmd = exec.CommandContext(vCtx, "cmd", "/C", cmdStr)
			} else {
				cmd = exec.CommandContext(vCtx, "sh", "-c", cmdStr)
			}
			cmd.Dir = primaryWS.Path
			cmd.Env = childEnv
			var buf bytes.Buffer
			cmd.Stdout = &buf
			cmd.Stderr = &buf
			if rErr := cmd.Run(); rErr != nil {
				res["ok"] = false
				if ee, ok := rErr.(*exec.ExitError); ok {
					res["exit_code"] = ee.ExitCode()
				} else {
					res["exit_code"] = -1
				}
			} else {
				res["exit_code"] = 0
			}
			outTxt := buf.String()
			if len(outTxt) > 6000 {
				outTxt = outTxt[:3000] + "\n... [truncated] ...\n" + outTxt[len(outTxt)-3000:]
			}
			res["command"] = cmdStr
			res["output"] = outTxt
		}
		if strings.TrimSpace(env.HealthURL) != "" {
			cl := &http.Client{Timeout: 3 * time.Second}
			if resp, hErr := cl.Get(strings.TrimSpace(env.HealthURL)); hErr != nil {
				res["ok"] = false
				res["health_error"] = hErr.Error()
			} else {
				_ = resp.Body.Close()
				res["health_status"] = resp.StatusCode
				if resp.StatusCode >= 400 {
					res["ok"] = false
				}
			}
		}
		res["duration_ms"] = time.Since(t0).Milliseconds()
		return ToolResult{Data: res, Target: "verify:" + env.Slug, PrivacySummary: fmt.Sprintf("verify in %s (ok=%v)", env.Slug, res["ok"])}, nil
	default:
		return ToolResult{}, fmt.Errorf("unsupported action %q", action)
	}
}

func (s *Server) handleMCPTaskHub(_ context.Context, c ToolCallContext) (ToolResult, error) {
	action := strings.ToLower(strings.TrimSpace(argStr(c.Args, "action")))
	if action == "" {
		action = "list"
	}
	ws, env, _ := s.resolveCallEnvironment(c)
	wsID := ""
	if ws != nil {
		wsID = ws.ID
	}
	envID := ""
	if env != nil {
		envID = env.ID
	}

	switch action {
	case "list":
		filterEnv := ""
		if rawEnv := strings.TrimSpace(argStr(c.Args, "env")); rawEnv != "" {
			if e, _ := s.store.ResolveGlobalEnvironment(rawEnv, wsID); e != nil {
				filterEnv = e.ID
			}
		}
		items, err := s.store.ListTasks(store.TaskFilter{
			WorkspaceID: wsID,
			EnvID:       filterEnv,
			Status:      argStr(c.Args, "status"),
		})
		if err != nil {
			return ToolResult{}, err
		}
		return ToolResult{Data: items, Target: "tasks", PrivacySummary: fmt.Sprintf("list %d tasks", len(items))}, nil

	case "get":
		id := strings.TrimSpace(argStr(c.Args, "task_id"))
		t, err := s.store.GetTask(id)
		if err != nil || t == nil {
			return ToolResult{}, errors.New("task not found")
		}
		return ToolResult{Data: t, Target: "task:" + t.ID, PrivacySummary: "get task " + t.Title}, nil

	case "save":
		steps := make([]store.PlanStep, 0)
		if rawSteps, ok := c.Args["steps"].([]any); ok {
			for _, rs := range rawSteps {
				if str, ok := rs.(string); ok && strings.TrimSpace(str) != "" {
					steps = append(steps, store.PlanStep{Title: strings.TrimSpace(str), Status: "pending"})
				}
			}
		}
		saved, err := s.store.UpsertTask(store.TaskRecord{
			ID:          argStr(c.Args, "task_id"),
			WorkspaceID: wsID,
			EnvID:       envID,
			Title:       argStr(c.Args, "title"),
			Goal:        argStr(c.Args, "goal"),
			Status:      argStr(c.Args, "status"),
			Author:      c.ClientName,
			Steps:       steps,
		})
		if err != nil {
			return ToolResult{}, err
		}
		return ToolResult{Data: saved, Target: "task:" + saved.ID, PrivacySummary: "saved task " + saved.Title}, nil

	case "step":
		tID := argStr(c.Args, "task_id")
		sID := argStr(c.Args, "step_id")
		st := argStr(c.Args, "status")
		if _, err := s.store.UpdateProjectPlanStep(tID, sID, st, argStr(c.Args, "summary")); err != nil {
			return ToolResult{}, err
		}
		t, _ := s.store.GetTask(tID)
		return ToolResult{Data: t, Target: "task:" + tID, PrivacySummary: "updated task step " + sID}, nil

	case "handoff":
		files := make([]string, 0)
		if rf, ok := c.Args["files"].([]any); ok {
			for _, x := range rf {
				if str, ok := x.(string); ok && strings.TrimSpace(str) != "" {
					files = append(files, strings.TrimSpace(str))
				}
			}
		}
		author := strings.TrimSpace(c.ClientName)
		if author == "" {
			author = "agent"
		}
		cp, err := s.store.AppendCheckpoint(store.TaskCheckpoint{
			PlanID:       argStr(c.Args, "task_id"),
			WorkspaceID:  wsID,
			EnvID:        envID,
			Title:        argStr(c.Args, "title"),
			Summary:      argStr(c.Args, "summary"),
			AuthorAgent:  author,
			Files:        files,
			VerifyStatus: argStr(c.Args, "verify_status"),
		})
		if err != nil {
			return ToolResult{}, err
		}
		return ToolResult{Data: cp, Target: "handoff:" + cp.ID, PrivacySummary: "recorded handoff checkpoint " + cp.Title}, nil
	default:
		return ToolResult{}, fmt.Errorf("unsupported action %q", action)
	}
}
