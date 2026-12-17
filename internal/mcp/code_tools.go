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
			refresh, _ := c.Args["reindex"].(bool)
			if err := s.codegraph.EnsureIndex(ctx, ws.ID, ws.Path, refresh); err != nil {
				return ToolResult{Target: ws.Name}, err
			}
			res, err := s.codegraph.SearchContext(ctx,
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

	// 2. Local CodeGraph Architecture, Path Tracing, Multi-Hop Impact, Table Linkage & Constraints
	s.register(ToolSpec{
		Name:        "code_graph",
		Description: "Local CodeGraph analyzer. action: overview (default) | file (when path set) | trace_path (source->target) | impact (multi-hop callers + Git co-change + tests + risk) | table_impact (DB table->code refs) | constraints | save_constraint | delete_constraint.",
		InputSchema: objSchema(map[string]any{
			"cwd":          prop("string", "Optional working directory path to match project"),
			"action":       prop("string", "overview | file | trace_path | impact | table_impact | constraints | save_constraint | delete_constraint"),
			"path":         prop("string", "Relative file path (for file / impact)"),
			"source":       prop("string", "Source file path or symbol name (for trace_path)"),
			"target":       prop("string", "Target file path, symbol, module, or table (for trace_path / impact / constraints / save_constraint)"),
			"target_type":  prop("string", "file | module | table (for save_constraint, default file)"),
			"table":        prop("string", "Database table name (for table_impact)"),
			"summary":      prop("string", "Concise responsibility summary (F, for save_constraint)"),
			"constraints":  prop("string", "Non-obvious invariants/redlines that must not be broken (S, for save_constraint)"),
			"api_contract": prop("string", "Public API or contract notes (A, for save_constraint)"),
			"id":           prop("string", "Constraint ID (for delete_constraint)"),
			"max_depth":    prop("integer", "Max hop depth (default 5 for trace_path, 3 for impact)"),
			"limit":        prop("integer", "Max matches (for table_impact, default 20)"),
			"refresh":      prop("boolean", "Trigger incremental AST re-index before querying"),
		}),
		Annotations: readOnlyHints("Local CodeGraph & Impact Analyzer"),
		Visible:     func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.codegraph == nil {
				return ToolResult{}, errors.New("codegraph engine unavailable")
			}
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			refresh, _ := c.Args["refresh"].(bool)
			if err := s.codegraph.EnsureIndex(ctx, ws.ID, ws.Path, refresh); err != nil {
				return ToolResult{Target: ws.Name}, err
			}
			action := strings.ToLower(strings.TrimSpace(argStr(c.Args, "action")))
			relPath := argStr(c.Args, "path")
			if action == "" {
				if relPath != "" {
					action = "file"
				} else {
					action = "overview"
				}
			}

			switch action {
			case "file":
				if relPath == "" {
					relPath = argStr(c.Args, "target")
				}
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
					PrivacySummary: fmt.Sprintf("%s · %d symbols · %d imports · %d callers · %d constraints", det.Language, len(det.Symbols), len(det.Imports), len(det.ImportedBy), len(det.Constraints)),
				}, nil

			case "trace_path", "trace", "path":
				src := argStr(c.Args, "source")
				if src == "" {
					src = relPath
				}
				dst := argStr(c.Args, "target")
				tp, err := s.codegraph.TracePath(ctx, ws.ID, src, dst, argInt(c.Args, "max_depth", 5))
				if err != nil {
					return ToolResult{Target: ws.Name}, err
				}
				return ToolResult{
					Data:           tp,
					Target:         fmt.Sprintf("%s -> %s", src, dst),
					PrivacySummary: fmt.Sprintf("%s · %d path(s)", tp.Direction, len(tp.Paths)),
				}, nil

			case "impact", "blast_radius":
				target := argStr(c.Args, "target")
				if target == "" {
					target = relPath
				}
				if target == "" {
					return ToolResult{Target: ws.Name}, errors.New("path or target is required for action=impact")
				}
				imp, err := s.codegraph.AnalyzeImpact(ctx, ws.ID, ws.Path, target, argInt(c.Args, "max_depth", 3))
				if err != nil {
					return ToolResult{Target: target}, err
				}
				if imp == nil {
					return ToolResult{Target: target}, fmt.Errorf("target %q not found in code index", target)
				}
				return ToolResult{
					Data:           imp,
					Target:         imp.ResolvedPath,
					PrivacySummary: fmt.Sprintf("risk=%s(%d) · %d direct / %d indirect · %d tests · %d co-changes", imp.RiskLevel, imp.RiskScore, imp.DirectCallers, imp.IndirectCallers, len(imp.RelatedTests), len(imp.CoChangedFiles)),
				}, nil

			case "table_impact", "table":
				table := argStr(c.Args, "table")
				if table == "" {
					table = argStr(c.Args, "target")
				}
				if table == "" {
					return ToolResult{Target: ws.Name}, errors.New("table is required for action=table_impact")
				}
				tr, err := s.codegraph.FindTableReferences(ctx, ws.ID, table, argInt(c.Args, "limit", 20))
				if err != nil {
					return ToolResult{Target: table}, err
				}
				return ToolResult{
					Data:           tr,
					Target:         tr.Normalized,
					PrivacySummary: fmt.Sprintf("%d code refs · %d tests · %d constraints", tr.TotalMatches, len(tr.RelatedTests), len(tr.Constraints)),
				}, nil

			case "constraints", "list_constraints":
				target := argStr(c.Args, "target")
				if target == "" {
					target = relPath
				}
				list, err := s.codegraph.ListConstraints(ctx, ws.ID, target)
				if err != nil {
					return ToolResult{Target: ws.Name}, err
				}
				stale := 0
				for _, item := range list {
					if item.Stale {
						stale++
					}
				}
				return ToolResult{
					Data:           map[string]any{"workspace": ws.Name, "constraints": list, "stale_count": stale},
					Target:         ws.Name,
					PrivacySummary: fmt.Sprintf("%d constraints (%d stale)", len(list), stale),
				}, nil

			case "save_constraint":
				target := argStr(c.Args, "target")
				if target == "" {
					target = relPath
				}
				author := c.ClientName
				if author == "" && c.Token != nil {
					author = c.Token.Name
				}
				saved, err := s.codegraph.SaveConstraint(ctx, codegraph.ConstraintItem{
					ID:          argStr(c.Args, "id"),
					WorkspaceID: ws.ID,
					Target:      target,
					TargetType:  argStr(c.Args, "target_type"),
					Summary:     argStr(c.Args, "summary"),
					Constraints: argStr(c.Args, "constraints"),
					APIContract: argStr(c.Args, "api_contract"),
					Author:      author,
				})
				if err != nil {
					return ToolResult{Target: target}, err
				}
				return ToolResult{
					Data:           saved,
					Target:         saved.Target,
					PrivacySummary: fmt.Sprintf("saved %s constraint for %s", saved.TargetType, saved.Target),
				}, nil

			case "delete_constraint":
				id := argStr(c.Args, "id")
				if id == "" {
					return ToolResult{Target: ws.Name}, errors.New("id is required for action=delete_constraint")
				}
				if err := s.codegraph.DeleteConstraint(ctx, ws.ID, id); err != nil {
					return ToolResult{Target: id}, err
				}
				return ToolResult{
					Data:           map[string]any{"deleted": id},
					Target:         id,
					PrivacySummary: "deleted constraint " + id,
				}, nil

			default:
				ov, err := s.codegraph.GetOverview(ws.ID)
				if err != nil {
					return ToolResult{Target: ws.Name}, err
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
			}
		},
	})

	// 2b. Token-Budgeted Local Fast-Context Pack (hybrid search + line ranges + paths + tests + co-changes + constraints)
	s.register(ToolSpec{
		Name:        "code_context_pack",
		Description: "Build a token-budgeted local code context pack (fast-context lightweight line ranges by default, or include_snippets=true for bounded source excerpts) combining hits, why_matched, call path, tests, Git co-changes, and redline constraints.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":              prop("string", "Optional working directory path to match project"),
			"query":            prop("string", "Natural-language task, symbol, or table query"),
			"focus_files":      strArrayProp("Optional known relative file paths to anchor the pack"),
			"language":         prop("string", "Optional language filter"),
			"path_prefix":      prop("string", "Optional directory prefix filter"),
			"token_budget":     prop("integer", "Token budget cap (default 4000, max 24000)"),
			"include_snippets": prop("boolean", "Default false (lightweight paths + line ranges + symbols); set true to inline bounded code excerpts"),
			"include_tests":    prop("boolean", "Include related test files (default true)"),
			"include_history":  prop("boolean", "Include Git co-change partners (default true)"),
			"max_files":        prop("integer", "Max prioritized files (default 8, max 20)"),
			"reindex":          prop("boolean", "Force incremental re-index before building pack"),
		}, "query"),
		Annotations: readOnlyHints("Token-Budgeted Code Context Pack"),
		Visible:     func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.codegraph == nil {
				return ToolResult{}, errors.New("codegraph engine unavailable")
			}
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			refresh, _ := c.Args["reindex"].(bool)
			if err := s.codegraph.EnsureIndex(ctx, ws.ID, ws.Path, refresh); err != nil {
				return ToolResult{Target: ws.Name}, err
			}
			var focus []string
			if rawF, ok := c.Args["focus_files"].([]any); ok {
				for _, x := range rawF {
					if fp, ok := x.(string); ok && strings.TrimSpace(fp) != "" {
						focus = append(focus, fp)
					}
				}
			}
			includeSnippets, _ := c.Args["include_snippets"].(bool)
			includeTests := true
			if v, ok := c.Args["include_tests"].(bool); ok {
				includeTests = v
			}
			includeHistory := true
			if v, ok := c.Args["include_history"].(bool); ok {
				includeHistory = v
			}
			var extRules []codegraph.ExternalRule
			if s.store != nil {
				if rules, err := s.store.ListCodeRules(ws.ID); err == nil {
					for _, r := range rules {
						extRules = append(extRules, codegraph.ExternalRule{ScopeGlob: r.ScopeGlob, Content: r.Content})
					}
				}
			}
			pack, err := s.codegraph.BuildContextPack(ctx, ws.ID, ws.Path, codegraph.ContextPackRequest{
				Query:           argStr(c.Args, "query"),
				FocusFiles:      focus,
				Language:        argStr(c.Args, "language"),
				PathPrefix:      argStr(c.Args, "path_prefix"),
				TokenBudget:     argInt(c.Args, "token_budget", 4000),
				IncludeSnippets: includeSnippets,
				IncludeTests:    includeTests,
				IncludeHistory:  includeHistory,
				MaxFiles:        argInt(c.Args, "max_files", 8),
				ExternalRules:   extRules,
			})
			if err != nil {
				return ToolResult{Target: ws.Name}, err
			}
			return ToolResult{
				Data:           pack,
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("%s · %d files · ~%d/%d tok · %d tests", pack.Mode, len(pack.Entries), pack.EstimatedTokens, pack.TokenBudget, len(pack.RelatedTests)),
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
