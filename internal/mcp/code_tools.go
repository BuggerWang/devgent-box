package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/BuggerWang/devgent-box/internal/engine/codegraph"
	"github.com/BuggerWang/devgent-box/internal/engine/scm"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) SetCodeGraphEngine(cg *codegraph.Engine) {
	s.codegraph = cg
}

func (s *Server) registerCodeAndPlanTools() {
	// 1. Local Multi-Language Tree-sitter + FTS5 Code Search (local fast-context)
	s.register(ToolSpec{
		Name:        "code_search",
		Description: "Search symbols and code snippets across languages via local Tree-sitter AST + FTS5.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"cwd":         prop("string", "Optional working directory path to match project"),
				"query":       prop("string", "Symbol name, identifier, or keyword to search"),
				"language":    prop("string", "Optional language filter (e.g. go, typescript, python, java, vue, rust)"),
				"path_prefix": prop("string", "Optional directory prefix filter (e.g. internal/api or web/src)"),
				"limit":       prop("integer", "Max hits to return (default 20, cap 50)"),
				"reindex":     prop("boolean", "Force incremental re-index before searching"),
			},
			"required": []string{"query"},
		},
		Visible: func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.codegraph == nil {
				return ToolResult{}, errors.New("codegraph engine unavailable")
			}
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			// Auto-index on first query or when requested
			ov, _ := s.codegraph.GetOverview(ws.ID)
			forceReindex, _ := c.Args["reindex"].(bool)
			if ov.IndexedFiles == 0 || forceReindex {
				if _, err := s.codegraph.IndexWorkspace(ctx, ws.ID, ws.Path, false); err != nil {
					return ToolResult{Target: ws.Name}, err
				}
			}
			res, err := s.codegraph.Search(
				ws.ID,
				argStr(c.Args, "query"),
				argStr(c.Args, "language"),
				argStr(c.Args, "path_prefix"),
				argInt(c.Args, "limit", 20),
			)
			if err != nil {
				return ToolResult{Target: ws.Name}, err
			}
			return ToolResult{
				Data:           res,
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("%d hits for %q", len(res.Hits), res.Query),
			}, nil
		},
	})

	// 2. Local CodeGraph Architecture & File Impact Inspector
	s.register(ToolSpec{
		Name:        "code_graph",
		Description: "Get module architecture & top hubs (omit path) or file symbols, imports, and callers (pass path).",
		InputSchema: objSchema(map[string]any{
			"cwd":     prop("string", "Optional working directory path to match project"),
			"path":    prop("string", "Optional relative file path to inspect symbols and upstream/downstream dependencies"),
			"refresh": prop("boolean", "Trigger incremental AST re-index before querying"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.codegraph == nil {
				return ToolResult{}, errors.New("codegraph engine unavailable")
			}
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			refresh, _ := c.Args["refresh"].(bool)
			ov, _ := s.codegraph.GetOverview(ws.ID)
			if ov.IndexedFiles == 0 || refresh {
				var err error
				ov, err = s.codegraph.IndexWorkspace(ctx, ws.ID, ws.Path, false)
				if err != nil {
					return ToolResult{Target: ws.Name}, err
				}
			}
			relPath := argStr(c.Args, "path")
			if relPath != "" {
				det, err := s.codegraph.GetFileDetail(ws.ID, relPath)
				if err != nil {
					return ToolResult{Target: relPath}, err
				}
				if det == nil {
					return ToolResult{Target: relPath}, fmt.Errorf("file %q not found in code index (try refresh=true)", relPath)
				}
				return ToolResult{
					Data:           det,
					Target:         relPath,
					PrivacySummary: fmt.Sprintf("%s · %d symbols · %d imports · %d callers", det.Language, len(det.Symbols), len(det.Imports), len(det.ImportedBy)),
				}, nil
			}
			// Return token-lean architecture summary
			if len(ov.TopHubs) > 12 {
				ov.TopHubs = ov.TopHubs[:12]
			}
			if len(ov.Modules) > 20 {
				ov.Modules = ov.Modules[:20]
			}
			return ToolResult{
				Data:           ov,
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("%d files · %d symbols · %d edges · %d modules", ov.IndexedFiles, ov.TotalSymbols, ov.TotalEdges, len(ov.Modules)),
			}, nil
		},
	})

	// 3. Structured Feature Implementation Plans (Spec-Driven AI Workflow)
	s.register(ToolSpec{
		Name:        "project_plan",
		Description: "List, read, save, or update step status on project implementation plans.",
		InputSchema: objSchema(map[string]any{
			"cwd":           prop("string", "Optional working directory path to match project"),
			"action":        prop("string", "Action: list (default), get, save, update_step"),
			"id":            prop("string", "Plan ID (for get, save-update, or update_step)"),
			"title":         prop("string", "Plan title (required for action=save)"),
			"branch":        prop("string", "Optional Git branch (auto-detected if omitted)"),
			"status":        prop("string", "Plan status (draft|approved|in_progress|completed) or step status (pending|in_progress|done|skipped)"),
			"goal":          prop("string", "Concise goal & scope"),
			"design_md":     prop("string", "Implementation design notes (Markdown)"),
			"acceptance_md": prop("string", "Acceptance criteria (Markdown)"),
			"target_files":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Planned files to create or edit"},
			"steps": map[string]any{
				"type":        "array",
				"description": "Ordered implementation steps [{title, status?, note?}]",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":     prop("string", "Optional step ID"),
						"title":  prop("string", "Step title"),
						"status": prop("string", "pending | in_progress | done | skipped"),
						"note":   prop("string", "Optional progress note"),
					},
				},
			},
			"step_id": prop("string", "Step ID or exact step title (for action=update_step)"),
			"note":    prop("string", "Optional step progress note (for action=update_step)"),
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			action := strings.ToLower(argStr(c.Args, "action"))
			if action == "" {
				action = "list"
			}
			activeBranch, _, _ := scm.CurrentStatus(ctx, ws.Path)

			switch action {
			case "get":
				id := argStr(c.Args, "id")
				if id == "" {
					return ToolResult{Target: ws.Name}, errors.New("id is required for action=get")
				}
				p, err := s.store.GetProjectPlan(id)
				if err != nil || p == nil {
					return ToolResult{Target: id}, fmt.Errorf("plan %q not found", id)
				}
				return ToolResult{
					Data:           p,
					Target:         p.Title,
					PrivacySummary: fmt.Sprintf("plan %s (%d steps)", p.Status, len(p.Steps)),
				}, nil

			case "save":
				title := argStr(c.Args, "title")
				if title == "" {
					return ToolResult{Target: ws.Name}, errors.New("title is required for action=save")
				}
				branch := argStr(c.Args, "branch")
				if branch == "" {
					branch = activeBranch
				}
				var targetFiles []string
				if rawTF, ok := c.Args["target_files"].([]any); ok {
					for _, x := range rawTF {
						if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
							targetFiles = append(targetFiles, strings.TrimSpace(s))
						}
					}
				}
				var steps []store.PlanStep
				if rawSteps, ok := c.Args["steps"].([]any); ok {
					for _, x := range rawSteps {
						if m, ok := x.(map[string]any); ok {
							stTitle := argStr(m, "title")
							if stTitle == "" {
								continue
							}
							steps = append(steps, store.PlanStep{
								ID:     argStr(m, "id"),
								Title:  stTitle,
								Status: argStr(m, "status"),
								Note:   argStr(m, "note"),
							})
						}
					}
				}
				author := c.ClientName
				if author == "" && c.Token != nil {
					author = c.Token.Name
				}
				saved, err := s.store.UpsertProjectPlan(store.ProjectPlan{
					ID:           argStr(c.Args, "id"),
					WorkspaceID:  ws.ID,
					Title:        title,
					Branch:       branch,
					Status:       argStr(c.Args, "status"),
					Goal:         argStr(c.Args, "goal"),
					DesignMD:     argStr(c.Args, "design_md"),
					TargetFiles:  targetFiles,
					Steps:        steps,
					AcceptanceMD: argStr(c.Args, "acceptance_md"),
					Author:       author,
				})
				if err != nil {
					return ToolResult{Target: ws.Name}, err
				}
				return ToolResult{
					Data:           saved,
					Target:         saved.Title,
					PrivacySummary: fmt.Sprintf("saved plan %q (%d steps)", saved.Title, len(saved.Steps)),
				}, nil

			case "update_step":
				id := argStr(c.Args, "id")
				stepID := argStr(c.Args, "step_id")
				status := argStr(c.Args, "status")
				if id == "" || stepID == "" || status == "" {
					return ToolResult{Target: ws.Name}, errors.New("id, step_id, and status are required for action=update_step")
				}
				updated, err := s.store.UpdateProjectPlanStep(id, stepID, status, argStr(c.Args, "note"))
				if err != nil {
					return ToolResult{Target: id}, err
				}
				return ToolResult{
					Data:           updated,
					Target:         updated.Title,
					PrivacySummary: fmt.Sprintf("step -> %s (plan %s)", status, updated.Status),
				}, nil

			default: // list
				branch := argStr(c.Args, "branch")
				if branch == "*" {
					branch = ""
				}
				plans, err := s.store.ListProjectPlans(ws.ID, branch, argStr(c.Args, "status"))
				if err != nil {
					return ToolResult{Target: ws.Name}, err
				}
				return ToolResult{
					Data: map[string]any{
						"project": ws.Name,
						"branch":  activeBranch,
						"count":   len(plans),
						"plans":   plans,
					},
					Target:         ws.Name,
					PrivacySummary: fmt.Sprintf("%d plans", len(plans)),
				}, nil
			}
		},
	})
}
