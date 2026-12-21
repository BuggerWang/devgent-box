package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/engine/toolchain"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) registerEnvAndTaskV2Routes() {
	// First-class global Environments (decoupled from single workspace)
	s.mux.HandleFunc("GET /api/environments", s.handleListGlobalEnvironments)
	s.mux.HandleFunc("POST /api/environments", s.handleCreateGlobalEnvironment)
	s.mux.HandleFunc("POST /api/environments/{envId}/check", s.handleCheckEnvironmentHealth)
	s.mux.HandleFunc("POST /api/environments/{envId}/readonly-lock", s.handleSetEnvironmentReadOnlyLock)
	s.mux.HandleFunc("POST /api/environments/{envId}/branch", s.handleCreateBranchEnvironment)
	s.mux.HandleFunc("POST /api/environments/{envId}/verify", s.handleRunEnvironmentVerify)
	s.mux.HandleFunc("GET /api/environments/{envId}/reference-tokens", s.handleGetEnvironmentReferenceTokens)
	s.mux.HandleFunc("PATCH /api/environment-mounts/{mountId}/access", s.handleSetMountAccessMode)

	// First-class unified Tasks & Handoff Checkpoints
	s.mux.HandleFunc("GET /api/tasks", s.handleListTasks)
	s.mux.HandleFunc("GET /api/tasks/checkpoints", s.handleListCheckpoints)
	s.mux.HandleFunc("POST /api/tasks/checkpoints", s.handleAppendCheckpoint)
	s.mux.HandleFunc("PATCH /api/tasks/checkpoints/{cid}", s.handleUpdateCheckpointStatus)
	s.mux.HandleFunc("DELETE /api/tasks/checkpoints/{cid}", s.handleDeleteCheckpoint)
	s.mux.HandleFunc("GET /api/tasks/{id}", s.handleGetTask)
	s.mux.HandleFunc("POST /api/tasks", s.handleCreateTask)
	s.mux.HandleFunc("PUT /api/tasks/{id}", s.handleUpdateTask)
	s.mux.HandleFunc("DELETE /api/tasks/{id}", s.handleDeleteTask)
	s.mux.HandleFunc("PATCH /api/tasks/{id}/steps/{stepId}", s.handlePatchTaskStep)
	s.mux.HandleFunc("POST /api/tasks/{id}/checkpoints", s.handleAppendTaskCheckpoint)
}

func (s *Server) handleListGlobalEnvironments(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListAllResolvedEnvironments()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateGlobalEnvironment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID     string   `json:"workspace_id"`
		RepoIDs         []string `json:"repo_ids"`
		Slug            string   `json:"slug"`
		Name            string   `json:"name"`
		BaseEnvID       string   `json:"base_env_id"`
		PolicyProfileID string   `json:"policy_profile_id"`
		ReadOnlyLocked  bool     `json:"read_only_locked"`
		VerifyCmd       string   `json:"verify_cmd"`
		HealthURL       string   `json:"health_url"`
		Activate        bool     `json:"activate"`
		Note            string   `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.store.CreateEnvironment(store.Environment{
		WorkspaceID:     strings.TrimSpace(req.WorkspaceID),
		Slug:            req.Slug,
		Name:            req.Name,
		BaseEnvID:       req.BaseEnvID,
		PolicyProfileID: req.PolicyProfileID,
		ReadOnlyLocked:  req.ReadOnlyLocked,
		VerifyCmd:       req.VerifyCmd,
		HealthURL:       req.HealthURL,
		IsActive:        req.Activate,
		Note:            req.Note,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	for idx, rid := range req.RepoIDs {
		rid = strings.TrimSpace(rid)
		if rid == "" {
			continue
		}
		slotKey := fmt.Sprintf("repo-%d", idx+1)
		if idx == 0 {
			slotKey = "primary-repo"
		}
		if ws, _ := s.store.GetWorkspace(rid); ws != nil && ws.Name != "" {
			slotKey = strings.ToLower(strings.ReplaceAll(ws.Name, " ", "-"))
		}
		_, _ = s.store.UpsertEnvironmentMount(store.EnvironmentMount{
			EnvID:      created.ID,
			SlotKind:   "code_repo",
			SlotKey:    slotKey,
			TargetType: "workspace",
			TargetID:   rid,
			IsDefault:  idx == 0,
			Enabled:    true,
		})
	}
	// Ensure an env_vault slot is mounted so variables work out of the box
	_, _ = s.store.UpsertEnvironmentMount(store.EnvironmentMount{
		EnvID:      created.ID,
		SlotKind:   "env_group",
		SlotKey:    "primary-env",
		TargetType: "env_vault",
		TargetID:   created.Slug,
		IsDefault:  true,
		Enabled:    true,
	})
	res, _ := s.store.ResolveGlobalEnvironment(created.ID, created.WorkspaceID)
	if res != nil {
		created = res
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleCheckEnvironmentHealth(w http.ResponseWriter, r *http.Request) {
	rep, err := s.store.CheckEnvironmentHealth(r.Context(), r.PathValue("envId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleSetEnvironmentReadOnlyLock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Locked bool `json:"locked"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.store.SetEnvironmentReadOnlyLock(r.PathValue("envId"), req.Locked)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCreateBranchEnvironment(w http.ResponseWriter, r *http.Request) {
	var req store.BranchEnvironmentParams
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.store.CreateBranchEnvironment(r.PathValue("envId"), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleSetMountAccessMode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.store.SetMountAccessMode(r.PathValue("mountId"), req.Mode)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetEnvironmentReferenceTokens(w http.ResponseWriter, r *http.Request) {
	env, err := s.store.ResolveGlobalEnvironment(r.PathValue("envId"), "")
	if err != nil || env == nil {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}
	tokens := s.store.BuildEnvironmentReferenceTokens(env)
	writeJSON(w, http.StatusOK, map[string]any{
		"env_id":   env.ID,
		"env_slug": env.Slug,
		"tokens":   tokens,
	})
}

func (s *Server) handleRunEnvironmentVerify(w http.ResponseWriter, r *http.Request) {
	env, err := s.store.ResolveGlobalEnvironment(r.PathValue("envId"), "")
	if err != nil || env == nil {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}
	var req struct {
		Command string `json:"command"`
	}
	_ = decodeJSON(r, &req)
	cmdStr := strings.TrimSpace(req.Command)
	if cmdStr == "" {
		cmdStr = strings.TrimSpace(env.VerifyCmd)
	}
	primaryWSID := store.PrimaryWorkspaceIDForEnv(env)
	workDir := ""
	if primaryWSID != "" {
		if ws, _ := s.store.GetWorkspace(primaryWSID); ws != nil {
			workDir = ws.Path
		}
	}

	out := map[string]any{
		"env_id":   env.ID,
		"env_slug": env.Slug,
		"ok":       true,
	}
	t0 := time.Now()

	if cmdStr != "" {
		if workDir == "" {
			writeErr(w, http.StatusBadRequest, "验证命令需要至少挂载一个代码库目录")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		var tcSpecs []toolchain.Spec
		var envGroups []string
		for _, m := range env.Mounts {
			if !m.Enabled {
				continue
			}
			if m.SlotKind == "toolchain" && m.TargetType == "toolchain" {
				if tc, _ := s.store.GetToolchain(m.TargetID); tc != nil {
					tcSpecs = append(tcSpecs, tc.ToSpec())
				}
			}
			if m.SlotKind == "env_group" && m.TargetType == "env_vault" && m.TargetID != "" {
				envGroups = append(envGroups, m.TargetID)
			}
		}
		childEnv := toolchain.ApplyToolchainsToEnv(nil, tcSpecs)
		if primaryWSID != "" {
			for _, grp := range envGroups {
				evs, _ := s.store.ListEnvVars(primaryWSID, grp, true)
				raw := map[string]string{}
				for _, ev := range evs {
					raw[ev.VarKey] = ev.Value
				}
				raw = s.store.ExpandEnvironmentVariableMap(raw, env, true)
				for k, v := range raw {
					childEnv = append(childEnv, fmt.Sprintf("%s=%s", k, v))
				}
			}
		}
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "cmd", "/C", cmdStr)
		} else {
			cmd = exec.CommandContext(ctx, "sh", "-c", cmdStr)
		}
		cmd.Dir = workDir
		cmd.Env = childEnv
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		runErr := cmd.Run()
		exitCode := 0
		if runErr != nil {
			out["ok"] = false
			if ee, ok := runErr.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else {
				exitCode = -1
			}
		}
		text := buf.String()
		if len(text) > 12000 {
			text = text[:6000] + "\n... [output truncated] ...\n" + text[len(text)-6000:]
		}
		out["command"] = cmdStr
		out["exit_code"] = exitCode
		out["output"] = text
	}

	if strings.TrimSpace(env.HealthURL) != "" {
		client := &http.Client{Timeout: 3 * time.Second}
		resp, hErr := client.Get(strings.TrimSpace(env.HealthURL))
		if hErr != nil {
			out["ok"] = false
			out["health_error"] = hErr.Error()
		} else {
			_ = resp.Body.Close()
			out["health_status"] = resp.StatusCode
			if resp.StatusCode >= 400 {
				out["ok"] = false
			}
		}
	}
	out["duration_ms"] = time.Since(t0).Milliseconds()
	writeJSON(w, http.StatusOK, out)
}

// --- Tasks & Handoff Checkpoints Handlers ---

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := s.store.ListTasks(store.TaskFilter{
		WorkspaceID: q.Get("workspace_id"),
		EnvID:       q.Get("env_id"),
		Status:      q.Get("status"),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.GetTask(r.PathValue("id"))
	if err != nil || t == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var body store.TaskRecord
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.UpsertTask(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	var body store.TaskRecord
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.ID = r.PathValue("id")
	saved, err := s.store.UpsertTask(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteProjectPlan(id); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handlePatchTaskStep(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, err := s.store.UpdateProjectPlanStep(r.PathValue("id"), r.PathValue("stepId"), req.Status, req.Note)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	t, _ := s.store.GetTask(r.PathValue("id"))
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleListCheckpoints(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	inc := q.Get("include_resolved") != "0"
	items, err := s.store.ListCheckpoints(q.Get("plan_id"), q.Get("workspace_id"), q.Get("env_id"), inc)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleAppendCheckpoint(w http.ResponseWriter, r *http.Request) {
	var body store.TaskCheckpoint
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.AppendCheckpoint(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleAppendTaskCheckpoint(w http.ResponseWriter, r *http.Request) {
	var body store.TaskCheckpoint
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.PlanID = r.PathValue("id")
	saved, err := s.store.AppendCheckpoint(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdateCheckpointStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpdateCheckpointStatus(r.PathValue("cid"), req.Status); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteCheckpoint(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteCheckpoint(r.PathValue("cid")); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
