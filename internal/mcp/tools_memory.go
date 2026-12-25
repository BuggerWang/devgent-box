package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/BuggerWang/devgent-box/internal/engine/memory"
)

func (s *Server) SetMemoryEngine(eng *memory.Engine) {
	s.memory = eng
}

func (s *Server) registerMemoryTools() {
	s.register(ToolSpec{
		Name:        "memory",
		Description: "Local cross-Agent memory & session continuation (Claude Code, Codex, Antigravity, Cursor, Pi, Gemini CLI). action: resume (token-budgeted continuation brief for any session_id / codex:// URI / cwd) | recall (confirmed decisions + FTS5 snippets) | propose (save decision/fact/rule) | handoff_draft | sessions.",
		InputSchema: objSchemaReq(map[string]any{
			"action":         prop("string", "resume | recall | propose | handoff_draft | sessions"),
			"query":          prop("string", "Search query or topic (for recall / sessions)"),
			"cwd":            prop("string", "Optional project directory to scope resume/recall/sessions"),
			"client":         prop("string", "Optional client filter: antigravity | codex | claude_code | cursor | pi | gemini_cli"),
			"token_budget":   prop("integer", "Max approximate tokens for resume/recall/handoff (default 1800 for resume, 1500 for recall)"),
			"process_id":     prop("string", "Optional dedup key (defaults to current MCP session ID to avoid repeating recalled items)"),
			"include_all":    prop("boolean", "Include proposed/to_verify entries in recall (default false)"),
			"title":          prop("string", "Short decision/memory title (for propose)"),
			"content":        prop("string", "Memory detail (for propose)"),
			"kind":           prop("string", "decision | fact | rule | open_question (for propose)"),
			"scope":          prop("string", "project | global (for propose)"),
			"source_session": prop("string", "Optional source session_id anchor (for propose)"),
			"source_msg_idx": prop("integer", "Optional source message index anchor (for propose)"),
			"supersedes_id":  prop("string", "Optional older memory ID replaced by this decision (for propose)"),
			"session_id":     prop("string", "Target session ID, external UUID/prefix, or codex://threads/... URI (for resume / handoff_draft)"),
			"from_idx":       prop("integer", "Start message index (for handoff_draft, default -1 = recent)"),
			"to_idx":         prop("integer", "End message index (for handoff_draft, default -1 = recent)"),
			"limit":          prop("integer", "Max sessions to return (for sessions, default 12)"),
		}, "action"),
		Annotations: &ToolAnnotations{
			Title:           "Cross-Agent Memory & Session Recall",
			ReadOnlyHint:    false,
			DestructiveHint: false,
			IdempotentHint:  false,
			OpenWorldHint:   false,
		},
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.memory == nil {
				return ToolResult{}, errors.New("memory engine is not initialized")
			}
			wsID := ""
			cwd := strings.TrimSpace(argStr(c.Args, "cwd"))
			if ws := s.resolveWorkspace(c); ws != nil {
				wsID = ws.ID
				if cwd == "" {
					cwd = ws.Path
				}
			}

			action := strings.ToLower(strings.TrimSpace(argStr(c.Args, "action")))
			switch action {
			case "resume", "continue":
				sid := strings.TrimSpace(argStr(c.Args, "session_id"))
				brief, err := s.memory.BuildResumeBrief(
					sid,
					wsID,
					cwd,
					argStr(c.Args, "client"),
					argInt(c.Args, "token_budget", 1800),
				)
				if err != nil {
					return ToolResult{}, err
				}
				return ToolResult{
					Data:           brief,
					Target:         "memory:resume:" + brief.SessionID,
					PrivacySummary: fmt.Sprintf("resume %s (%s · %s · ~%d tok)", brief.Client, brief.SessionID, brief.IncludedRange, brief.EstTokens),
				}, nil

			case "recall", "search", "get":
				q := strings.TrimSpace(argStr(c.Args, "query"))
				procID := strings.TrimSpace(argStr(c.Args, "process_id"))
				if procID == "" {
					procID = c.SessionID
				}
				incAll, _ := c.Args["include_all"].(bool)
				res, err := s.memory.Recall(memory.RecallRequest{
					Query:       q,
					WorkspaceID: wsID,
					WorkDir:     cwd,
					Client:      argStr(c.Args, "client"),
					TokenBudget: argInt(c.Args, "token_budget", 1500),
					ProcessID:   procID,
					IncludeAll:  incAll,
				})
				if err != nil {
					return ToolResult{}, err
				}
				return ToolResult{
					Data:           res,
					Target:         "memory:recall",
					PrivacySummary: fmt.Sprintf("recalled %d memories + %d snippets (skipped %d dup)", len(res.Memories), len(res.Snippets), res.SkippedDuplicates),
				}, nil

			case "propose", "save", "write":
				entry, err := s.memory.CreateEntry(memory.MemoryEntry{
					WorkspaceID:   wsID,
					Scope:         argStr(c.Args, "scope"),
					Kind:          argStr(c.Args, "kind"),
					Status:        "proposed",
					Title:         argStr(c.Args, "title"),
					Content:       argStr(c.Args, "content"),
					SourceSession: argStr(c.Args, "source_session"),
					SourceMsgIdx:  argInt(c.Args, "source_msg_idx", -1),
				}, argStr(c.Args, "supersedes_id"))
				if err != nil {
					return ToolResult{}, err
				}
				return ToolResult{
					Data:           entry,
					Target:         "memory:propose",
					PrivacySummary: fmt.Sprintf("proposed memory %s (%s)", entry.ID, entry.Kind),
				}, nil

			case "handoff_draft", "handoff":
				sid := strings.TrimSpace(argStr(c.Args, "session_id"))
				if sid == "" {
					return ToolResult{}, errors.New("session_id is required for handoff_draft")
				}
				draft, err := s.memory.BuildHandoffDraft(
					sid,
					argInt(c.Args, "from_idx", -1),
					argInt(c.Args, "to_idx", -1),
					argInt(c.Args, "token_budget", 1200),
				)
				if err != nil {
					return ToolResult{}, err
				}
				return ToolResult{
					Data:           draft,
					Target:         "memory:handoff",
					PrivacySummary: fmt.Sprintf("handoff draft %s (%d turns)", draft.Range, draft.TurnCount),
				}, nil

			case "sessions", "list":
				limit := argInt(c.Args, "limit", 12)
				list, err := s.memory.ListSessions(wsID, argStr(c.Args, "client"), argStr(c.Args, "query"), false, limit)
				if err != nil {
					return ToolResult{}, err
				}
				return ToolResult{
					Data: map[string]any{
						"count":    len(list),
						"sessions": list,
					},
					Target:         "memory:sessions",
					PrivacySummary: fmt.Sprintf("listed %d local sessions", len(list)),
				}, nil

			default:
				return ToolResult{}, fmt.Errorf("unsupported memory action %q (use resume|recall|propose|handoff_draft|sessions)", action)
			}
		},
	})
}
