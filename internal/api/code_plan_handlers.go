package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/engine/codegraph"
	"github.com/BuggerWang/devgent-box/internal/engine/scm"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) SetCodeGraphEngine(cg *codegraph.Engine) {
	s.codegraph = cg
}

func (s *Server) registerCodeAndPlanRoutes() {
	// Pure-Go Tree-sitter CodeGraph & Local fast-context Search
	s.mux.HandleFunc("POST /api/workspaces/{id}/codegraph/index", s.handleCodeGraphIndex)
	s.mux.HandleFunc("GET /api/workspaces/{id}/codegraph/overview", s.handleCodeGraphOverview)
	s.mux.HandleFunc("GET /api/workspaces/{id}/codegraph/files", s.handleCodeGraphFiles)
	s.mux.HandleFunc("GET /api/workspaces/{id}/codegraph/search", s.handleCodeGraphSearch)
	s.mux.HandleFunc("GET /api/workspaces/{id}/codegraph/file", s.handleCodeGraphFile)
	s.mux.HandleFunc("GET /api/workspaces/{id}/codegraph/trace", s.handleCodeGraphTrace)
	s.mux.HandleFunc("GET /api/workspaces/{id}/codegraph/impact", s.handleCodeGraphImpact)
	s.mux.HandleFunc("GET /api/workspaces/{id}/codegraph/table-impact", s.handleCodeGraphTableImpact)
	s.mux.HandleFunc("POST /api/workspaces/{id}/codegraph/context-pack", s.handleCodeGraphContextPack)
	s.mux.HandleFunc("GET /api/workspaces/{id}/codegraph/constraints", s.handleCodeGraphListConstraints)
	s.mux.HandleFunc("POST /api/workspaces/{id}/codegraph/constraints", s.handleCodeGraphSaveConstraint)
	s.mux.HandleFunc("DELETE /api/workspaces/{id}/codegraph/constraints/{cid}", s.handleCodeGraphDeleteConstraint)

	// Structured Diff, Working Tree Diff, Branch Compare & File History
	s.mux.HandleFunc("GET /api/workspaces/{id}/scm/diff-structured", s.handleSCMStructuredDiff)
	s.mux.HandleFunc("GET /api/workspaces/{id}/scm/working-diff", s.handleSCMWorkingDiff)
	s.mux.HandleFunc("GET /api/workspaces/{id}/scm/compare", s.handleSCMCompareBranches)
	s.mux.HandleFunc("GET /api/workspaces/{id}/scm/file-history", s.handleSCMFileHistory)

	// Feature Implementation Plans
	s.mux.HandleFunc("GET /api/workspaces/{id}/plans", s.handleListPlans)
	s.mux.HandleFunc("POST /api/workspaces/{id}/plans", s.handleUpsertPlan)
	s.mux.HandleFunc("PATCH /api/plans/{id}/steps/{stepId}", s.handleUpdatePlanStep)
	s.mux.HandleFunc("DELETE /api/plans/{id}", s.handleDeletePlan)
	s.mux.HandleFunc("POST /api/workspaces/{id}/plans/generate", s.handleGenerateAIPlan)

	// MCP Exposure Strategy & Dynamic Skill Sync
	s.registerExposureRoutes()
}

func (s *Server) handleCodeGraphIndex(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	force := r.URL.Query().Get("force") == "1"
	ov, err := s.codegraph.IndexWorkspace(r.Context(), ws.ID, ws.Path, force)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleCodeGraphOverview(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if r.URL.Query().Get("auto") != "0" {
		if err := s.codegraph.EnsureIndex(r.Context(), ws.ID, ws.Path, false); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	ov, err := s.codegraph.GetOverview(ws.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleCodeGraphFiles(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if r.URL.Query().Get("auto") != "0" {
		if err := s.codegraph.EnsureIndex(r.Context(), ws.ID, ws.Path, false); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	cat, err := s.codegraph.GetFileCatalog(ws.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cat)
}

func (s *Server) handleCodeGraphSearch(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 25
	}
	if err := s.codegraph.EnsureIndex(r.Context(), ws.ID, ws.Path, false); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := s.codegraph.SearchContext(r.Context(),
		ws.ID,
		r.URL.Query().Get("q"),
		r.URL.Query().Get("lang"),
		r.URL.Query().Get("path"),
		limit,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCodeGraphFile(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if err := s.codegraph.EnsureIndex(r.Context(), ws.ID, ws.Path, false); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	det, err := s.codegraph.GetFileDetail(ws.ID, r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if det == nil {
		writeErr(w, http.StatusNotFound, "file not indexed")
		return
	}
	writeJSON(w, http.StatusOK, det)
}

func (s *Server) handleCodeGraphTrace(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if err := s.codegraph.EnsureIndex(r.Context(), ws.ID, ws.Path, false); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	depth, _ := strconv.Atoi(r.URL.Query().Get("depth"))
	res, err := s.codegraph.TracePath(r.Context(), ws.ID, r.URL.Query().Get("source"), r.URL.Query().Get("target"), depth)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCodeGraphImpact(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if err := s.codegraph.EnsureIndex(r.Context(), ws.ID, ws.Path, false); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if target == "" {
		target = strings.TrimSpace(r.URL.Query().Get("path"))
	}
	depth, _ := strconv.Atoi(r.URL.Query().Get("depth"))
	res, err := s.codegraph.AnalyzeImpact(r.Context(), ws.ID, ws.Path, target, depth)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if res == nil {
		writeErr(w, http.StatusNotFound, "target not found in code index")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCodeGraphTableImpact(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if err := s.codegraph.EnsureIndex(r.Context(), ws.ID, ws.Path, false); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	res, err := s.codegraph.FindTableReferences(r.Context(), ws.ID, r.URL.Query().Get("table"), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCodeGraphContextPack(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var req codegraph.ContextPackRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if strings.TrimSpace(req.Query) == "" && len(req.FocusFiles) == 0 {
		writeErr(w, http.StatusBadRequest, "query or focus_files is required")
		return
	}
	if err := s.codegraph.EnsureIndex(r.Context(), ws.ID, ws.Path, false); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rules, err := s.store.ListCodeRules(ws.ID); err == nil {
		for _, rule := range rules {
			req.ExternalRules = append(req.ExternalRules, codegraph.ExternalRule{
				ScopeGlob: rule.ScopeGlob,
				Content:   rule.Content,
			})
		}
	}
	res, err := s.codegraph.BuildContextPack(r.Context(), ws.ID, ws.Path, req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCodeGraphListConstraints(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	list, err := s.codegraph.ListConstraints(r.Context(), ws.ID, r.URL.Query().Get("target"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCodeGraphSaveConstraint(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var in codegraph.ConstraintItem
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.WorkspaceID = ws.ID
	if strings.TrimSpace(in.Author) == "" {
		in.Author = "控制台"
	}
	saved, err := s.codegraph.SaveConstraint(r.Context(), in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleCodeGraphDeleteConstraint(w http.ResponseWriter, r *http.Request) {
	if s.codegraph == nil {
		writeErr(w, http.StatusServiceUnavailable, "codegraph engine unavailable")
		return
	}
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if err := s.codegraph.DeleteConstraint(r.Context(), ws.ID, r.PathValue("cid")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": r.PathValue("cid")})
}

// --- Structured SCM Diff, Working Tree, Branch Compare & File History ---

func (s *Server) handleSCMStructuredDiff(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	sd, err := scm.GetStructuredCommitDiff(r.Context(), ws.Path, r.URL.Query().Get("hash"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sd)
}

func (s *Server) handleSCMWorkingDiff(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	sd, err := scm.GetWorkingTreeDiff(r.Context(), ws.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sd)
}

func (s *Server) handleSCMCompareBranches(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	base := strings.TrimSpace(r.URL.Query().Get("base"))
	head := strings.TrimSpace(r.URL.Query().Get("head"))
	res, err := scm.CompareBranches(r.Context(), ws.Path, base, head)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSCMFileHistory(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	commits, err := scm.GetFileHistory(r.Context(), ws.Path, r.URL.Query().Get("path"), limit)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, commits)
}

// --- Feature Implementation Plans ---

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListProjectPlans(
		r.PathValue("id"),
		r.URL.Query().Get("branch"),
		r.URL.Query().Get("status"),
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleUpsertPlan(w http.ResponseWriter, r *http.Request) {
	var in store.ProjectPlan
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	in.WorkspaceID = r.PathValue("id")
	if strings.TrimSpace(in.Title) == "" {
		writeErr(w, http.StatusBadRequest, "title is required")
		return
	}
	if strings.TrimSpace(in.Author) == "" {
		in.Author = "手动"
	}
	saved, err := s.store.UpsertProjectPlan(in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleUpdatePlanStep(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	updated, err := s.store.UpdateProjectPlanStep(r.PathValue("id"), r.PathValue("stepId"), in.Status, in.Note)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteProjectPlan(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGenerateAIPlan(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var in struct {
		Requirement string `json:"requirement"`
		Branch      string `json:"branch"`
	}
	if err := decodeJSON(r, &in); err != nil || strings.TrimSpace(in.Requirement) == "" {
		writeErr(w, http.StatusBadRequest, "requirement is required")
		return
	}

	aiCfg := s.store.GetAISettings(true)
	baseURL := aiCfg.BaseURL
	model := aiCfg.Model
	apiKey := aiCfg.APIKey
	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		writeErr(w, http.StatusBadRequest, "请先在项目「画像 → AI 配置」中设置 OpenAI 兼容接口")
		return
	}

	// Enrich prompt with real CodeGraph module topology & top hub files
	var ctxBuilder strings.Builder
	ctxBuilder.WriteString(fmt.Sprintf("Project: %s\n", ws.Name))
	if s.codegraph != nil {
		ov, _ := s.codegraph.GetOverview(ws.ID)
		if ov.IndexedFiles == 0 {
			ov, _ = s.codegraph.IndexWorkspace(r.Context(), ws.ID, ws.Path, false)
		}
		if len(ov.Modules) > 0 {
			ctxBuilder.WriteString("Modules:\n")
			for i, m := range ov.Modules {
				if i >= 12 {
					break
				}
				ctxBuilder.WriteString(fmt.Sprintf("- %s (%d files, deps: %s)\n", m.Name, m.Files, strings.Join(m.DependsOn, ",")))
			}
		}
		if len(ov.TopHubs) > 0 {
			ctxBuilder.WriteString("Key Hub Files:\n")
			for i, h := range ov.TopHubs {
				if i >= 10 {
					break
				}
				ctxBuilder.WriteString(fmt.Sprintf("- %s (%s, %d symbols)\n", h.Path, h.Language, h.SymbolCount))
			}
		}
	}

	reqBody := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{
				"role": "system",
				"content": `You are a principal software architect. Return ONLY valid JSON (no markdown fences) with this exact shape:
{"title":"short title","goal":"concise goal","design_md":"architecture & key changes in markdown","target_files":["path/a","path/b"],"steps":[{"title":"imperative step 1"},{"title":"imperative step 2"}],"acceptance_md":"concrete verification checklist in markdown"}`,
			},
			{
				"role":    "user",
				"content": fmt.Sprintf("Context:\n%s\nRequirement:\n%s", ctxBuilder.String(), strings.TrimSpace(in.Requirement)),
			},
		},
		"temperature": 0.2,
	}
	b, _ := json.Marshal(reqBody)
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode >= 400 {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("AI API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))))
		return
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &completion); err != nil || len(completion.Choices) == 0 {
		writeErr(w, http.StatusBadGateway, "invalid AI response payload")
		return
	}
	txt := strings.TrimSpace(completion.Choices[0].Message.Content)
	txt = strings.TrimPrefix(txt, "```json")
	txt = strings.TrimPrefix(txt, "```")
	txt = strings.TrimSuffix(txt, "```")
	txt = strings.TrimSpace(txt)

	var gen struct {
		Title        string           `json:"title"`
		Goal         string           `json:"goal"`
		DesignMD     string           `json:"design_md"`
		TargetFiles  []string         `json:"target_files"`
		Steps        []store.PlanStep `json:"steps"`
		AcceptanceMD string           `json:"acceptance_md"`
	}
	if err := json.Unmarshal([]byte(txt), &gen); err != nil {
		writeErr(w, http.StatusBadGateway, "failed to parse AI plan JSON: "+err.Error())
		return
	}
	if gen.Title == "" {
		gen.Title = strings.TrimSpace(in.Requirement)
		if len(gen.Title) > 48 {
			gen.Title = gen.Title[:48]
		}
	}
	branch := strings.TrimSpace(in.Branch)
	if branch == "" {
		branch, _, _ = scm.CurrentStatus(r.Context(), ws.Path)
	}
	saved, err := s.store.UpsertProjectPlan(store.ProjectPlan{
		WorkspaceID:  ws.ID,
		Title:        gen.Title,
		Branch:       branch,
		Status:       "draft",
		Goal:         gen.Goal,
		DesignMD:     gen.DesignMD,
		TargetFiles:  gen.TargetFiles,
		Steps:        gen.Steps,
		AcceptanceMD: gen.AcceptanceMD,
		Author:       "AI · " + model,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}
