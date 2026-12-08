package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/store"
)

const (
	devgentBlockStart = "<!-- devgent-box:start -->"
	devgentBlockEnd   = "<!-- devgent-box:end -->"
)

type ideRuleTargetSpec struct {
	ID          string
	Label       string
	RelPath     string
	Frontmatter string
}

var ideRuleTargetSpecs = []ideRuleTargetSpec{
	{ID: "agents_md", Label: "AGENTS.md (Codex / Antigravity / 通用)", RelPath: "AGENTS.md"},
	{ID: "claude_md", Label: "CLAUDE.md (Claude Code)", RelPath: "CLAUDE.md"},
	{
		ID:      "cursor_mdc",
		Label:   "Cursor Rules (.cursor/rules/devgent-box.mdc)",
		RelPath: filepath.Join(".cursor", "rules", "devgent-box.mdc"),
		Frontmatter: "---\n" +
			"description: Devgent Box project rules, bound resources & MCP tool routing\n" +
			"alwaysApply: true\n" +
			"---\n\n",
	},
	{ID: "windsurf", Label: "Windsurf (.windsurfrules)", RelPath: ".windsurfrules"},
}

type ideRuleTargetStatus struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	RelPath          string `json:"rel_path"`
	Exists           bool   `json:"exists"`
	ManagedByDevgent bool   `json:"managed_by_devgent"`
	UpdatedAt        string `json:"updated_at,omitempty"`
}

func (s *Server) buildProjectRuleBlock(ws *store.Workspace) string {
	var b strings.Builder
	b.WriteString(devgentBlockStart + "\n")
	b.WriteString(fmt.Sprintf("## Devgent Box · %s\n\n", ws.Name))
	b.WriteString("This repository is registered in **Devgent Box** (local MCP tool gateway). Follow these guidelines:\n")
	b.WriteString(fmt.Sprintf("- Call `project_context(cwd=%q)` once when starting a non-trivial task to load bound databases, active plans, and handoffs.\n", ws.Path))
	b.WriteString("- Prefer Devgent Box tools (`code_search`, `code_graph`, `db`/`db_query`, `search`, `ops`, `project_plan`) over raw shell inspection.\n")

	// Bound databases & SSH hosts
	if bindings, err := s.store.ListWorkspaceBindings(ws.ID); err == nil && len(bindings) > 0 {
		var dbItems, sshItems []string
		for _, bind := range bindings {
			switch bind.ResourceType {
			case "database":
				mode := "只读"
				if d, derr := s.store.GetDatabaseWithSecret(bind.ResourceID); derr == nil && d != nil && !d.ReadOnly {
					mode = "可写(写前需确认)"
				}
				tag := bind.Alias
				if bind.DefaultSchema != "" {
					tag += " / schema:" + bind.DefaultSchema
				}
				if bind.IsDefault {
					tag += " [默认]"
				}
				dbItems = append(dbItems, fmt.Sprintf("`%s` (%s)", tag, mode))
			case "ssh":
				tag := bind.Alias
				if bind.IsDefault {
					tag += " [默认]"
				}
				sshItems = append(sshItems, fmt.Sprintf("`%s`", tag))
			}
		}
		if len(dbItems) > 0 {
			b.WriteString("- Bound databases: " + strings.Join(dbItems, ", ") + "\n")
		}
		if len(sshItems) > 0 {
			b.WriteString("- Bound servers: " + strings.Join(sshItems, ", ") + "\n")
		}
	}

	// Enabled custom tools (e.g. zentao_read_task)
	if cts, err := s.store.ListCustomTools(); err == nil {
		var ctItems []string
		for _, ct := range cts {
			if ct.Enabled {
				desc := strings.TrimSpace(ct.Title)
				if desc == "" {
					desc = strings.TrimSpace(ct.Description)
				}
				if len(desc) > 64 {
					desc = desc[:64] + "…"
				}
				ctItems = append(ctItems, fmt.Sprintf("`%s` (%s)", ct.Name, desc))
			}
		}
		if len(ctItems) > 0 {
			b.WriteString("- Direct custom tools: " + strings.Join(ctItems, ", ") + "\n")
		}
	}

	// Project path-scoped coding rules
	if rules, err := s.store.ListCodeRules(ws.ID); err == nil && len(rules) > 0 {
		b.WriteString("\n### Project Coding Rules\n")
		for _, r := range rules {
			b.WriteString(fmt.Sprintf("- **`%s`**: %s\n", strings.TrimSpace(r.ScopeGlob), strings.TrimSpace(r.Content)))
		}
	}

	b.WriteString("\n" + devgentBlockEnd)
	return b.String()
}

func mergeMarkedBlock(existing, block, frontmatter string) string {
	sIdx := strings.Index(existing, devgentBlockStart)
	eIdx := strings.Index(existing, devgentBlockEnd)
	if sIdx >= 0 && eIdx > sIdx {
		before := existing[:sIdx]
		after := existing[eIdx+len(devgentBlockEnd):]
		return before + block + after
	}
	trimmed := strings.TrimRight(existing, "\r\n")
	if trimmed == "" {
		return frontmatter + block + "\n"
	}
	return trimmed + "\n\n" + block + "\n"
}

func (s *Server) handleGetRulesSyncStatus(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	targets := make([]ideRuleTargetStatus, 0, len(ideRuleTargetSpecs))
	for _, spec := range ideRuleTargetSpecs {
		fullPath := filepath.Join(ws.Path, spec.RelPath)
		st := ideRuleTargetStatus{
			ID:      spec.ID,
			Label:   spec.Label,
			RelPath: filepath.ToSlash(spec.RelPath),
		}
		if info, statErr := os.Stat(fullPath); statErr == nil && !info.IsDir() {
			st.Exists = true
			st.UpdatedAt = info.ModTime().UTC().Format(time.RFC3339)
			if raw, rerr := os.ReadFile(fullPath); rerr == nil {
				content := string(raw)
				st.ManagedByDevgent = strings.Contains(content, devgentBlockStart) && strings.Contains(content, devgentBlockEnd)
			}
		}
		targets = append(targets, st)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace_path":   ws.Path,
		"targets":          targets,
		"preview_markdown": s.buildProjectRuleBlock(ws),
	})
}

func (s *Server) handleSyncWorkspaceRules(w http.ResponseWriter, r *http.Request) {
	ws, err := s.store.GetWorkspace(r.PathValue("id"))
	if err != nil || ws == nil {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var in struct {
		Targets []string `json:"targets"`
	}
	if err := decodeJSON(r, &in); err != nil || len(in.Targets) == 0 {
		writeErr(w, http.StatusBadRequest, "select at least one target IDE file")
		return
	}
	wanted := map[string]bool{}
	for _, id := range in.Targets {
		wanted[id] = true
	}

	block := s.buildProjectRuleBlock(ws)
	synced := make([]string, 0, len(in.Targets))
	for _, spec := range ideRuleTargetSpecs {
		if !wanted[spec.ID] {
			continue
		}
		fullPath := filepath.Join(ws.Path, spec.RelPath)
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			writeErr(w, http.StatusInternalServerError, fmt.Sprintf("mkdir %s: %v", spec.RelPath, err))
			return
		}
		existing := ""
		if raw, rerr := os.ReadFile(fullPath); rerr == nil {
			existing = string(raw)
		}
		next := mergeMarkedBlock(existing, block, spec.Frontmatter)
		if err := os.WriteFile(fullPath, []byte(next), 0o644); err != nil {
			writeErr(w, http.StatusInternalServerError, fmt.Sprintf("write %s: %v", spec.RelPath, err))
			return
		}
		synced = append(synced, filepath.ToSlash(spec.RelPath))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"synced": synced,
	})
}
