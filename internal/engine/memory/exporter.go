package memory

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ExportRequest configures exporting a Devgent Box session into a target CLI agent's native history directory.
type ExportRequest struct {
	SessionID string `json:"session_id"`
	Target    string `json:"target"`     // codex | claude_code
	WorkDir   string `json:"work_dir"`   // optional override; defaults to session work_dir
	MaxTurns  int    `json:"max_turns"`  // recent turns to export (default 24, max 120)
	MaxTokens int    `json:"max_tokens"` // approximate token budget (default 6000)
}

// ExportResult describes the generated native session artifact and exact CLI resume command.
type ExportResult struct {
	Target        string `json:"target"`
	TargetName    string `json:"target_name"`
	SessionID     string `json:"session_id"`
	FilePath      string `json:"file_path"`
	WorkDir       string `json:"work_dir"`
	ExportedTurns int    `json:"exported_turns"`
	TotalTurns    int    `json:"total_turns"`
	EstTokens     int    `json:"est_tokens"`
	ResumeCommand string `json:"resume_command"`
}

// ResumeBrief is a compact, token-budgeted cross-Agent continuation payload returned by memory(action="resume").
type ResumeBrief struct {
	SessionID      string        `json:"session_id"`
	ExternalID     string        `json:"external_id"`
	Client         string        `json:"client"`
	Title          string        `json:"title"`
	WorkDir        string        `json:"work_dir,omitempty"`
	TotalTurns     int           `json:"total_turns"`
	IncludedRange  string        `json:"included_range"`
	TokenBudget    int           `json:"token_budget"`
	EstTokens      int           `json:"est_tokens"`
	OriginalGoal   string        `json:"original_goal,omitempty"`
	Decisions      []MemoryEntry `json:"decisions,omitempty"`
	RecentTurns    []MessageRow  `json:"recent_turns"`
	ResumeMarkdown string        `json:"resume_markdown"`
}

// ExportPayload is the normalized, token-budgeted canonical bundle passed into each SessionExporter strategy.
type ExportPayload struct {
	SourceSession SessionSummary
	WorkDir       string
	Preamble      string
	Messages      []MessageRow
	EstTokens     int
}

// SessionExporter defines the Strategy interface for writing a canonical session into a target CLI's native format.
type SessionExporter interface {
	TargetID() string
	DisplayName() string
	Export(homeDir string, payload ExportPayload) (ExportResult, error)
}

var builtinExporters = map[string]SessionExporter{
	"codex":       codexExporter{},
	"claude_code": claudeCodeExporter{},
}

// SupportedExportTargets returns the registered native session export targets.
func SupportedExportTargets() []map[string]string {
	return []map[string]string{
		{"id": "codex", "name": "Codex"},
		{"id": "claude_code", "name": "Claude Code"},
	}
}

func estStrTokens(s string) int {
	return estTokens(len(s))
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max || max <= 0 {
		return s
	}
	return string(r[:max]) + "…"
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func normalizeSessionRef(raw string) string {
	s := strings.TrimSpace(raw)
	for _, prefix := range []string{"codex://threads/", "conversation://", "session://", "devgent://resume/", "devgent:resume "} {
		if strings.HasPrefix(strings.ToLower(s), prefix) {
			s = strings.TrimSpace(s[len(prefix):])
		}
	}
	return s
}

// ResolveSessionRef locates a session by internal ID, external UUID / prefix (including codex:// or conversation:// URIs),
// or — when ref is empty — picks the most recently updated session matching workspaceID / workDir / client.
func (e *Engine) ResolveSessionRef(ref, workspaceID, workDir, client string) (*SessionSummary, error) {
	clean := normalizeSessionRef(ref)
	client = strings.TrimSpace(client)

	if clean != "" {
		// 1. Exact internal ID or exact external_id match
		var s SessionSummary
		var star int
		err := e.db.QueryRow(`
			SELECT id, client, external_id, workspace_id, work_dir, title, msg_count, starred, updated_at
			FROM memory_sessions
			WHERE id = ? OR external_id = ?
			ORDER BY updated_at DESC LIMIT 1
		`, clean, clean).Scan(&s.ID, &s.Client, &s.ExternalID, &s.WorkspaceID, &s.WorkDir, &s.Title, &s.MsgCount, &star, &s.UpdatedAt)
		if err == nil {
			s.Starred = star != 0
			return &s, nil
		}
		// 2. Prefix / substring match on external_id or id (e.g. short UUID prefix 01a2a5c4)
		if len(clean) >= 6 {
			like := "%" + clean + "%"
			err = e.db.QueryRow(`
				SELECT id, client, external_id, workspace_id, work_dir, title, msg_count, starred, updated_at
				FROM memory_sessions
				WHERE id LIKE ? OR external_id LIKE ?
				ORDER BY updated_at DESC LIMIT 1
			`, like, like).Scan(&s.ID, &s.Client, &s.ExternalID, &s.WorkspaceID, &s.WorkDir, &s.Title, &s.MsgCount, &star, &s.UpdatedAt)
			if err == nil {
				s.Starred = star != 0
				return &s, nil
			}
		}
		return nil, fmt.Errorf("session %q not found", ref)
	}

	// No explicit ref: find the latest session matching workspaceID or workDir (and optional client)
	q := `SELECT id, client, external_id, workspace_id, work_dir, title, msg_count, starred, updated_at FROM memory_sessions WHERE msg_count > 0`
	var args []any
	if client != "" {
		q += ` AND client = ?`
		args = append(args, client)
	}
	if workspaceID != "" && workDir != "" {
		q += ` AND (workspace_id = ? OR work_dir = ?)`
		args = append(args, workspaceID, filepath.Clean(workDir))
	} else if workspaceID != "" {
		q += ` AND workspace_id = ?`
		args = append(args, workspaceID)
	} else if workDir != "" {
		q += ` AND work_dir = ?`
		args = append(args, filepath.Clean(workDir))
	}
	q += ` ORDER BY updated_at DESC LIMIT 1`

	var s SessionSummary
	var star int
	if err := e.db.QueryRow(q, args...).Scan(&s.ID, &s.Client, &s.ExternalID, &s.WorkspaceID, &s.WorkDir, &s.Title, &s.MsgCount, &star, &s.UpdatedAt); err != nil {
		return nil, errors.New("no matching recent session found (pass session_id or run memory sync)")
	}
	s.Starred = star != 0
	return &s, nil
}

// loadRecentTurnsChronological loads the latest `limit` messages of a session in ascending chronological order.
func (e *Engine) loadRecentTurnsChronological(sessionID string, limit int) (*SessionSummary, []MessageRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	sess, desc, err := e.GetSessionMessagesOrdered(sessionID, limit, 0, true)
	if err != nil || sess == nil {
		return sess, nil, err
	}
	for i, j := 0, len(desc)-1; i < j; i, j = i+1, j-1 {
		desc[i], desc[j] = desc[j], desc[i]
	}
	return sess, desc, nil
}

// BuildResumeBrief compiles a compact, token-budgeted continuation bundle for any Agent to seamlessly resume a session.
func (e *Engine) BuildResumeBrief(ref, workspaceID, workDir, client string, maxTokens int) (ResumeBrief, error) {
	if maxTokens <= 0 {
		maxTokens = 1800
	}
	if maxTokens > 12000 {
		maxTokens = 12000
	}

	sess, err := e.ResolveSessionRef(ref, workspaceID, workDir, client)
	if err != nil {
		// Best-effort incremental refresh in case the session was just created on disk
		syncCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = e.SyncNow(syncCtx)
		cancel()
		sess, err = e.ResolveSessionRef(ref, workspaceID, workDir, client)
		if err != nil {
			return ResumeBrief{}, err
		}
	}

	_, recent, err := e.loadRecentTurnsChronological(sess.ID, 16)
	if err != nil {
		return ResumeBrief{}, err
	}

	// Fetch the original first user turn if it is not already in the recent window
	origGoal := ""
	if len(recent) == 0 || recent[0].MsgIndex > 0 {
		_, firstMsgs, _ := e.GetSessionMessagesOrdered(sess.ID, 3, 0, false)
		for _, m := range firstMsgs {
			if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
				origGoal = truncateRunes(strings.TrimSpace(m.Content), 320)
				break
			}
		}
	}

	// Pull confirmed decisions scoped to this session's workspace
	var decisions []MemoryEntry
	targetWS := sess.WorkspaceID
	if targetWS == "" {
		targetWS = workspaceID
	}
	if targetWS != "" {
		entries, _ := e.ListEntries(targetWS, "confirmed", "", "", 6)
		decisions = entries
	}

	// Enforce hard token budget across recent turns (newest turns always preserved first)
	used := 180 + estStrTokens(origGoal)
	for _, d := range decisions {
		used += estStrTokens(d.Title) + estStrTokens(truncateRunes(d.Content, 160)) + 16
	}

	selected := make([]MessageRow, 0, len(recent))
	perTurnCharCap := 900
	if maxTokens <= 1000 {
		perTurnCharCap = 420
	}
	for i := len(recent) - 1; i >= 0; i-- {
		m := recent[i]
		m.Content = truncateRunes(strings.TrimSpace(m.Content), perTurnCharCap)
		cost := estStrTokens(m.Content) + 18
		if used+cost > maxTokens && len(selected) >= 2 {
			break
		}
		selected = append(selected, m)
		used += cost
	}
	for i, j := 0, len(selected)-1; i < j; i, j = i+1, j-1 {
		selected[i], selected[j] = selected[j], selected[i]
	}

	rng := "empty"
	if len(selected) > 0 {
		rng = fmt.Sprintf("#%d-#%d of %d", selected[0].MsgIndex, selected[len(selected)-1].MsgIndex, sess.MsgCount)
	}

	var md strings.Builder
	md.WriteString(fmt.Sprintf("## Cross-Agent Resume: %s\n", sess.Title))
	md.WriteString(fmt.Sprintf("- Source: `%s` · session `%s` (external `%s`) · range %s\n", sess.Client, sess.ID, sess.ExternalID, rng))
	if sess.WorkDir != "" {
		md.WriteString(fmt.Sprintf("- WorkDir: `%s`\n", sess.WorkDir))
	}
	if origGoal != "" {
		md.WriteString(fmt.Sprintf("\n### Original Goal\n%s\n", origGoal))
	}
	if len(decisions) > 0 {
		md.WriteString("\n### Confirmed Decisions\n")
		for _, d := range decisions {
			md.WriteString(fmt.Sprintf("- [%s] **%s**: %s\n", d.Kind, d.Title, truncateRunes(d.Content, 160)))
		}
	}
	if len(selected) > 0 {
		md.WriteString("\n### Recent Turns\n")
		for _, m := range selected {
			roleLabel := "User"
			if m.Role != "user" {
				roleLabel = "Assistant"
			}
			md.WriteString(fmt.Sprintf("\n**%s (#%d)**:\n%s\n", roleLabel, m.MsgIndex, m.Content))
		}
	}

	markdown := md.String()
	return ResumeBrief{
		SessionID:      sess.ID,
		ExternalID:     sess.ExternalID,
		Client:         sess.Client,
		Title:          sess.Title,
		WorkDir:        sess.WorkDir,
		TotalTurns:     sess.MsgCount,
		IncludedRange:  rng,
		TokenBudget:    maxTokens,
		EstTokens:      estStrTokens(markdown),
		OriginalGoal:   origGoal,
		Decisions:      decisions,
		RecentTurns:    selected,
		ResumeMarkdown: markdown,
	}, nil
}

// ExportSessionToAgent converts a Devgent Box session into a clean, token-budgeted native session file
// in the target CLI agent's local history directory (e.g. ~/.codex/sessions/ or ~/.claude/projects/).
func (e *Engine) ExportSessionToAgent(req ExportRequest) (ExportResult, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ExportResult{}, errors.New("cannot resolve user home directory")
	}
	return e.ExportSessionToAgentWithHome(home, req)
}

// ExportSessionToAgentWithHome allows deterministic testing against an isolated temp home directory.
func (e *Engine) ExportSessionToAgentWithHome(homeDir string, req ExportRequest) (ExportResult, error) {
	target := strings.ToLower(strings.TrimSpace(req.Target))
	exp, ok := builtinExporters[target]
	if !ok {
		return ExportResult{}, fmt.Errorf("unsupported export target %q (supported: codex, claude_code)", req.Target)
	}
	sess, err := e.ResolveSessionRef(req.SessionID, "", "", "")
	if err != nil {
		return ExportResult{}, err
	}

	workDir := strings.TrimSpace(req.WorkDir)
	if workDir == "" {
		workDir = strings.TrimSpace(sess.WorkDir)
	}
	if workDir == "" {
		workDir = homeDir
	}
	workDir = filepath.Clean(workDir)

	maxTurns := req.MaxTurns
	if maxTurns <= 0 {
		maxTurns = 24
	}
	if maxTurns > 120 {
		maxTurns = 120
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 6000
	}
	if maxTokens > 24000 {
		maxTokens = 24000
	}

	_, recent, err := e.loadRecentTurnsChronological(sess.ID, maxTurns)
	if err != nil {
		return ExportResult{}, err
	}
	if len(recent) == 0 {
		return ExportResult{}, errors.New("session has no messages to export")
	}

	// Build a crisp handoff preamble when earlier turns were omitted or confirmed decisions exist
	var pre strings.Builder
	pre.WriteString(fmt.Sprintf("[Imported from Devgent Box · source=%s · session=%s · title=%s]\n", sess.Client, sess.ID, sess.Title))
	if recent[0].MsgIndex > 0 {
		_, firstMsgs, _ := e.GetSessionMessagesOrdered(sess.ID, 2, 0, false)
		for _, fm := range firstMsgs {
			if fm.Role == "user" && strings.TrimSpace(fm.Content) != "" {
				pre.WriteString("Original goal: " + truncateRunes(strings.TrimSpace(fm.Content), 360) + "\n")
				break
			}
		}
		pre.WriteString(fmt.Sprintf("Showing latest %d of %d turns (#%d-#%d). Use Devgent Box memory(action=\"resume\", session_id=%q) if earlier details are needed.\n",
			len(recent), sess.MsgCount, recent[0].MsgIndex, recent[len(recent)-1].MsgIndex, sess.ID))
	}
	if sess.WorkspaceID != "" {
		if decs, _ := e.ListEntries(sess.WorkspaceID, "confirmed", "", "", 5); len(decs) > 0 {
			pre.WriteString("Confirmed decisions:\n")
			for _, d := range decs {
				pre.WriteString(fmt.Sprintf("- [%s] %s: %s\n", d.Kind, d.Title, truncateRunes(d.Content, 140)))
			}
		}
	}

	preamble := strings.TrimSpace(pre.String())
	used := estStrTokens(preamble)
	kept := make([]MessageRow, 0, len(recent))
	for i := len(recent) - 1; i >= 0; i-- {
		m := recent[i]
		m.Content = truncateRunes(strings.TrimSpace(m.Content), 2400)
		if m.Content == "" {
			continue
		}
		cost := estStrTokens(m.Content) + 20
		if used+cost > maxTokens && len(kept) >= 2 {
			break
		}
		kept = append(kept, m)
		used += cost
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}

	return exp.Export(homeDir, ExportPayload{
		SourceSession: *sess,
		WorkDir:       workDir,
		Preamble:      preamble,
		Messages:      kept,
		EstTokens:     used,
	})
}

func writeJSONLAtomic(targetPath string, records []any) error {
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	var buf strings.Builder
	for _, rec := range records {
		b, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	tmp := fmt.Sprintf("%s.tmp.%d", targetPath, os.Getpid())
	if err := os.WriteFile(tmp, []byte(buf.String()), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, targetPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func shellQuotePath(p string) string {
	if p == "" {
		return "."
	}
	if !strings.ContainsAny(p, " \t'\"$&|;<>()\\") {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// --- Strategy 1: Codex Native JSONL Exporter (~/.codex/sessions/YYYY/MM/DD/rollout-<ts>-<uuid>.jsonl) ---

type codexExporter struct{}

func (codexExporter) TargetID() string    { return "codex" }
func (codexExporter) DisplayName() string { return "Codex" }

func (c codexExporter) Export(homeDir string, p ExportPayload) (ExportResult, error) {
	now := time.Now().UTC()
	sid := newUUIDv4()
	tsISO := now.Format(time.RFC3339Nano)
	fileName := fmt.Sprintf("rollout-%s-%s.jsonl", now.Local().Format("2006-01-02T15-04-05"), sid)
	outPath := filepath.Join(homeDir, ".codex", "sessions", now.Local().Format("2006"), now.Local().Format("01"), now.Local().Format("02"), fileName)

	records := make([]any, 0, len(p.Messages)+3)
	records = append(records, map[string]any{
		"timestamp": tsISO,
		"type":      "session_meta",
		"payload": map[string]any{
			"id":          sid,
			"session_id":  sid,
			"timestamp":   tsISO,
			"cwd":         p.WorkDir,
			"originator":  "devgent-box",
			"cli_version": "0.1.0",
			"source":      "cli",
		},
	})

	emitMsg := func(role, text, ts string) {
		if ts == "" {
			ts = tsISO
		}
		contentType := "input_text"
		if role != "user" {
			role = "assistant"
			contentType = "output_text"
		}
		records = append(records, map[string]any{
			"timestamp": ts,
			"type":      "response_item",
			"payload": map[string]any{
				"type": "message",
				"role": role,
				"content": []map[string]any{
					{"type": contentType, "text": text},
				},
			},
		})
	}

	if p.Preamble != "" {
		emitMsg("user", p.Preamble, tsISO)
		emitMsg("assistant", "Understood. I have loaded the imported context from Devgent Box and am ready to continue.", tsISO)
	}
	for _, m := range p.Messages {
		emitMsg(m.Role, m.Content, m.Timestamp)
	}

	if err := writeJSONLAtomic(outPath, records); err != nil {
		return ExportResult{}, err
	}
	return ExportResult{
		Target:        c.TargetID(),
		TargetName:    c.DisplayName(),
		SessionID:     sid,
		FilePath:      outPath,
		WorkDir:       p.WorkDir,
		ExportedTurns: len(p.Messages),
		TotalTurns:    p.SourceSession.MsgCount,
		EstTokens:     p.EstTokens,
		ResumeCommand: fmt.Sprintf("cd %s && codex resume %s", shellQuotePath(p.WorkDir), sid),
	}, nil
}

// --- Strategy 2: Claude Code Native JSONL Exporter (~/.claude/projects/<encoded-cwd>/<uuid>.jsonl) ---

type claudeCodeExporter struct{}

func (claudeCodeExporter) TargetID() string    { return "claude_code" }
func (claudeCodeExporter) DisplayName() string { return "Claude Code" }

var claudeNonAlphaNumRx = regexp.MustCompile(`[^A-Za-z0-9-]`)

func encodeClaudeProjectDir(workDir string) string {
	clean := filepath.Clean(workDir)
	return claudeNonAlphaNumRx.ReplaceAllString(clean, "-")
}

func (c claudeCodeExporter) Export(homeDir string, p ExportPayload) (ExportResult, error) {
	now := time.Now().UTC()
	sid := newUUIDv4()
	tsISO := now.Format(time.RFC3339Nano)
	projDir := encodeClaudeProjectDir(p.WorkDir)
	outPath := filepath.Join(homeDir, ".claude", "projects", projDir, sid+".jsonl")

	records := make([]any, 0, len(p.Messages)+3)
	var parentUUID any = nil

	emit := func(role, text, ts string) {
		if ts == "" {
			ts = tsISO
		}
		msgUUID := newUUIDv4()
		if role == "user" {
			records = append(records, map[string]any{
				"parentUuid":  parentUUID,
				"isSidechain": false,
				"userType":    "external",
				"cwd":         p.WorkDir,
				"sessionId":   sid,
				"version":     "2.0.0",
				"type":        "user",
				"message": map[string]any{
					"role":    "user",
					"content": text,
				},
				"uuid":      msgUUID,
				"timestamp": ts,
			})
		} else {
			records = append(records, map[string]any{
				"parentUuid":  parentUUID,
				"isSidechain": false,
				"userType":    "external",
				"cwd":         p.WorkDir,
				"sessionId":   sid,
				"version":     "2.0.0",
				"type":        "assistant",
				"message": map[string]any{
					"role": "assistant",
					"content": []map[string]any{
						{"type": "text", "text": text},
					},
				},
				"uuid":      msgUUID,
				"timestamp": ts,
			})
		}
		parentUUID = msgUUID
	}

	if p.Preamble != "" {
		emit("user", p.Preamble, tsISO)
		emit("assistant", "Understood. I have loaded the imported context from Devgent Box and am ready to continue.", tsISO)
	}
	for _, m := range p.Messages {
		emit(m.Role, m.Content, m.Timestamp)
	}

	if err := writeJSONLAtomic(outPath, records); err != nil {
		return ExportResult{}, err
	}
	return ExportResult{
		Target:        c.TargetID(),
		TargetName:    c.DisplayName(),
		SessionID:     sid,
		FilePath:      outPath,
		WorkDir:       p.WorkDir,
		ExportedTurns: len(p.Messages),
		TotalTurns:    p.SourceSession.MsgCount,
		EstTokens:     p.EstTokens,
		ResumeCommand: fmt.Sprintf("cd %s && claude --resume %s", shellQuotePath(p.WorkDir), sid),
	}, nil
}
