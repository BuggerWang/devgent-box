package memory

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	maxJSONLLineBytes = 4 * 1024 * 1024 // 4 MiB line cap for safety
	maxTurnChars      = 12000           // Cap individual stored turn to avoid giant blobs
)

// DefaultCollectors returns the built-in read-only collectors across 12 local AI Agents & archives,
// powered by 3 reusable storage drivers (JSONL, JSON/Markdown directory, Read-Only SQLite).
func DefaultCollectors() []SessionCollector {
	home, _ := os.UserHomeDir()
	cfgDir, _ := os.UserConfigDir()

	codexRoot := filepath.Join(home, ".codex", "sessions")
	if custom := strings.TrimSpace(os.Getenv("CODEX_HOME")); custom != "" {
		codexRoot = filepath.Join(custom, "sessions")
	}

	return []SessionCollector{
		// --- Family 1: Streaming JSONL Collectors (7 Agents via 1 shared driver) ---
		newJSONLCollector("antigravity", "Antigravity", []string{filepath.Join(home, ".gemini", "antigravity", "brain")}, detectAntigravityFiles, parseAntigravityLine),
		newJSONLCollector("codex", "Codex", []string{codexRoot}, nil, parseCodexLine),
		newJSONLCollector("claude_code", "Claude Code", []string{filepath.Join(home, ".claude", "projects")}, nil, parseClaudeStyleLine),
		newJSONLCollector("pi", "Pi CLI", []string{filepath.Join(home, ".pi", "agent", "sessions")}, nil, parsePiLine),
		newJSONLCollector("workbuddy", "WorkBuddy", []string{filepath.Join(home, ".workbuddy", "projects")}, nil, parseClaudeStyleLine),
		newJSONLCollector("deepseek_harness", "DeepSeek Harness", []string{filepath.Join(home, ".dsh", "sessions")}, nil, parseGenericJSONLLine),
		newJSONLCollector("qwen_code", "Qwen Code", []string{filepath.Join(home, ".qwen", "projects"), filepath.Join(home, ".qwenworkcn")}, nil, parseClaudeStyleLine),

		// --- Family 2: Structured JSON Directory Collectors (3 Agents) ---
		&geminiCLICollector{roots: []string{filepath.Join(home, ".gemini", "tmp")}},
		&clineFamilyCollector{roots: detectClineRoots(home, cfgDir)},
		&openCodeCollector{roots: []string{filepath.Join(home, ".local", "share", "opencode", "storage")}},

		// --- Family 3: Read-Only SQLite IDE Collectors ---
		&cursorSQLiteCollector{roots: detectCursorRoots(home, cfgDir)},

		// --- Family 4: Markdown Archive & Trae CN / Export Drop-in ---
		&markdownArchiveCollector{roots: []string{
			filepath.Join(home, ".devgent-box", "memory-imports"),
			filepath.Join(home, ".trae-cn", "memodock"),
		}},
	}
}

// ============================================================================
// Driver 1: Reusable Streaming JSONL Collector (7 Agents share this engine!)
// ============================================================================

type jsonlLineParser func(row map[string]any, sess *ParsedSession, idx *int)

type jsonlCollector struct {
	id       string
	name     string
	roots    []string
	detector func(roots []string) []string
	parse    jsonlLineParser
}

func newJSONLCollector(id, name string, roots []string, detector func([]string) []string, parse jsonlLineParser) *jsonlCollector {
	return &jsonlCollector{id: id, name: name, roots: roots, detector: detector, parse: parse}
}

func (c *jsonlCollector) ClientID() string   { return c.id }
func (c *jsonlCollector) DisplayName() string { return c.name }
func (c *jsonlCollector) DriverKind() string { return "jsonl" }
func (c *jsonlCollector) Roots() []string    { return c.roots }

func (c *jsonlCollector) DetectFiles() []string {
	if c.detector != nil {
		return c.detector(c.roots)
	}
	var out []string
	for _, r := range c.roots {
		out = append(out, walkFilesByExt(r, ".jsonl")...)
	}
	return out
}

func (c *jsonlCollector) ParseFile(path string, fromOffset int64, startIndex int) ([]ParsedSession, int64, error) {
	extID := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if c.id == "antigravity" {
		extID = filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(path))))
	}
	sess := ParsedSession{
		ExternalID: extID,
		Client:     c.id,
	}
	idx := startIndex
	nextOff, err := readJSONLLines(path, fromOffset, func(line []byte) {
		var row map[string]any
		if json.Unmarshal(line, &row) != nil {
			return
		}
		c.parse(row, &sess, &idx)
	})
	if len(sess.Turns) == 0 && sess.Title == "" && sess.WorkDir == "" {
		return nil, nextOff, err
	}
	return []ParsedSession{sess}, nextOff, err
}

func detectAntigravityFiles(roots []string) []string {
	var out []string
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, d := range entries {
			if !d.IsDir() {
				continue
			}
			logsDir := filepath.Join(root, d.Name(), ".system_generated", "logs")
			for _, name := range []string{"transcript.jsonl", "transcript_full.jsonl"} {
				p := filepath.Join(logsDir, name)
				if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
					out = append(out, p)
					break
				}
			}
		}
	}
	return out
}

func parseAntigravityLine(row map[string]any, sess *ParsedSession, idx *int) {
	typ, _ := row["type"].(string)
	role := ""
	switch typ {
	case "USER_INPUT":
		role = "user"
	case "PLANNER_RESPONSE":
		role = "assistant"
	default:
		return
	}
	txt := sanitizeTurn(extractText(row["content"]))
	if txt == "" {
		return
	}
	ts := parseTimeFlex(row["created_at"])
	appendTurn(sess, idx, role, txt, ts)
}

func parseClaudeStyleLine(row map[string]any, sess *ParsedSession, idx *int) {
	if sid, _ := row["sessionId"].(string); sid != "" {
		sess.ExternalID = sid
	}
	if cwd, _ := row["cwd"].(string); cwd != "" && sess.WorkDir == "" {
		sess.WorkDir = cwd
	}
	typ, _ := row["type"].(string)
	if typ == "ai-title" {
		if t, _ := row["aiTitle"].(string); strings.TrimSpace(t) != "" {
			sess.Title = strings.TrimSpace(t)
		}
		return
	}
	if typ != "user" && typ != "assistant" {
		// Support generic role field (e.g. Qwen / WorkBuddy variants)
		if r, _ := row["role"].(string); r == "user" || r == "assistant" {
			typ = r
		} else {
			return
		}
	}
	if meta, _ := row["isMeta"].(bool); meta {
		return
	}
	if side, _ := row["isSidechain"].(bool); side {
		return
	}
	var rawContent any
	if msg, _ := row["message"].(map[string]any); msg != nil {
		rawContent = msg["content"]
	} else {
		rawContent = row["content"]
	}
	txt := sanitizeTurn(extractText(rawContent))
	if txt == "" {
		return
	}
	ts := parseTimeFlex(row["timestamp"])
	appendTurn(sess, idx, typ, txt, ts)
}

func parseCodexLine(row map[string]any, sess *ParsedSession, idx *int) {
	typ, _ := row["type"].(string)
	payload, _ := row["payload"].(map[string]any)
	if payload == nil {
		return
	}
	ts := parseTimeFlex(row["timestamp"])
	switch typ {
	case "session_meta":
		if id, _ := payload["id"].(string); id != "" {
			sess.ExternalID = id
		}
		if cwd, _ := payload["cwd"].(string); cwd != "" {
			sess.WorkDir = cwd
		}
	case "turn_context":
		if cwd, _ := payload["cwd"].(string); cwd != "" && sess.WorkDir == "" {
			sess.WorkDir = cwd
		}
	case "response_item":
		if pType, _ := payload["type"].(string); pType != "message" {
			return
		}
		role, _ := payload["role"].(string)
		if role != "user" && role != "assistant" {
			return
		}
		txt := sanitizeTurn(extractText(payload["content"]))
		if txt == "" {
			return
		}
		appendTurn(sess, idx, role, txt, ts)
	}
}

func parsePiLine(row map[string]any, sess *ParsedSession, idx *int) {
	typ, _ := row["type"].(string)
	switch typ {
	case "session":
		if id, _ := row["id"].(string); id != "" {
			sess.ExternalID = id
		}
		if cwd, _ := row["cwd"].(string); cwd != "" {
			sess.WorkDir = cwd
		}
	case "message":
		msg, _ := row["message"].(map[string]any)
		if msg == nil {
			return
		}
		role, _ := msg["role"].(string)
		if role != "user" && role != "assistant" {
			return
		}
		txt := sanitizeTurn(extractText(msg["content"]))
		if txt == "" {
			return
		}
		ts := parseTimeFlex(msg["timestamp"])
		if ts.IsZero() {
			ts = parseTimeFlex(row["timestamp"])
		}
		appendTurn(sess, idx, role, txt, ts)
	}
}

func parseGenericJSONLLine(row map[string]any, sess *ParsedSession, idx *int) {
	if id, _ := row["session_id"].(string); id != "" {
		sess.ExternalID = id
	}
	if cwd, _ := row["cwd"].(string); cwd != "" && sess.WorkDir == "" {
		sess.WorkDir = cwd
	}
	if title, _ := row["title"].(string); title != "" && sess.Title == "" {
		sess.Title = title
	}
	role, _ := row["role"].(string)
	rawContent := row["content"]
	if msg, _ := row["message"].(map[string]any); msg != nil {
		if role == "" {
			role, _ = msg["role"].(string)
		}
		if rawContent == nil {
			rawContent = msg["content"]
		}
	}
	role = normalizeRole(role)
	if role == "" {
		return
	}
	txt := sanitizeTurn(extractText(rawContent))
	if txt == "" {
		return
	}
	ts := parseTimeFlex(row["timestamp"])
	if ts.IsZero() {
		ts = parseTimeFlex(row["created_at"])
	}
	appendTurn(sess, idx, role, txt, ts)
}

// ============================================================================
// Driver 2: Structured JSON Directory Collectors (Gemini CLI, Cline/Roo, OpenCode)
// ============================================================================

type geminiCLICollector struct{ roots []string }

func (c *geminiCLICollector) ClientID() string   { return "gemini_cli" }
func (c *geminiCLICollector) DisplayName() string { return "Gemini CLI" }
func (c *geminiCLICollector) DriverKind() string { return "json" }
func (c *geminiCLICollector) Roots() []string    { return c.roots }
func (c *geminiCLICollector) DetectFiles() []string {
	var out []string
	for _, r := range c.roots {
		m, _ := filepath.Glob(filepath.Join(r, "*", "chats", "*.json"))
		out = append(out, m...)
	}
	return out
}

func (c *geminiCLICollector) ParseFile(path string, _ int64, _ int) ([]ParsedSession, int64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	var doc struct {
		SessionID   string `json:"sessionId"`
		LastUpdated string `json:"lastUpdated"`
		Messages    []struct {
			Type      string `json:"type"`
			Content   any    `json:"content"`
			Timestamp string `json:"timestamp"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, int64(len(raw)), err
	}
	extID := strings.TrimSpace(doc.SessionID)
	if extID == "" {
		extID = strings.TrimSuffix(filepath.Base(path), ".json")
	}
	sess := ParsedSession{
		ExternalID: extID,
		Client:     c.ClientID(),
		UpdatedAt:  parseTimeFlex(doc.LastUpdated),
	}
	idx := 0
	for _, m := range doc.Messages {
		role := normalizeRole(m.Type)
		if role == "" {
			continue
		}
		txt := sanitizeTurn(extractText(m.Content))
		if txt == "" {
			continue
		}
		appendTurn(&sess, &idx, role, txt, parseTimeFlex(m.Timestamp))
	}
	if len(sess.Turns) == 0 {
		return nil, int64(len(raw)), nil
	}
	return []ParsedSession{sess}, int64(len(raw)), nil
}

// Cline / Roo Code / Kilo Code (VS Code & Cursor extension storage: tasks/*/api_conversation_history.json)
func detectClineRoots(home, cfgDir string) []string {
	extIDs := []string{"saoudrizwan.claude-dev", "rooveterinaryinc.roo-cline", "kilocode.kilo-code"}
	editorBases := []string{
		filepath.Join(cfgDir, "Code", "User", "globalStorage"),
		filepath.Join(cfgDir, "Cursor", "User", "globalStorage"),
		filepath.Join(cfgDir, "Windsurf", "User", "globalStorage"),
		filepath.Join(home, ".vscode-server", "data", "User", "globalStorage"),
	}
	var roots []string
	seen := map[string]bool{}
	for _, base := range editorBases {
		for _, ext := range extIDs {
			p := filepath.Join(base, ext, "tasks")
			if !seen[p] {
				seen[p] = true
				roots = append(roots, p)
			}
		}
	}
	return roots
}

type clineFamilyCollector struct{ roots []string }

func (c *clineFamilyCollector) ClientID() string   { return "cline" }
func (c *clineFamilyCollector) DisplayName() string { return "Cline / Roo" }
func (c *clineFamilyCollector) DriverKind() string { return "json" }
func (c *clineFamilyCollector) Roots() []string    { return c.roots }
func (c *clineFamilyCollector) DetectFiles() []string {
	var out []string
	for _, r := range c.roots {
		m, _ := filepath.Glob(filepath.Join(r, "*", "api_conversation_history.json"))
		out = append(out, m...)
	}
	return out
}

func (c *clineFamilyCollector) ParseFile(path string, _ int64, _ int) ([]ParsedSession, int64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	var msgs []struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
		Ts      any    `json:"ts"`
	}
	if err := json.Unmarshal(raw, &msgs); err != nil {
		return nil, int64(len(raw)), err
	}
	taskDir := filepath.Dir(path)
	st, _ := os.Stat(path)
	upd := time.Now().UTC()
	if st != nil {
		upd = st.ModTime().UTC()
	}
	sess := ParsedSession{
		ExternalID: filepath.Base(taskDir),
		Client:     c.ClientID(),
		UpdatedAt:  upd,
	}
	idx := 0
	for _, m := range msgs {
		role := normalizeRole(m.Role)
		if role == "" {
			continue
		}
		txt := sanitizeTurn(extractText(m.Content))
		if txt == "" {
			continue
		}
		appendTurn(&sess, &idx, role, txt, parseTimeFlex(m.Ts))
	}
	if len(sess.Turns) == 0 {
		return nil, int64(len(raw)), nil
	}
	return []ParsedSession{sess}, int64(len(raw)), nil
}

// OpenCode (~/.local/share/opencode/storage/session/*/*.json + message/<sid>/*.json + part/<mid>/*.json)
type openCodeCollector struct{ roots []string }

func (c *openCodeCollector) ClientID() string   { return "opencode" }
func (c *openCodeCollector) DisplayName() string { return "OpenCode" }
func (c *openCodeCollector) DriverKind() string { return "json" }
func (c *openCodeCollector) Roots() []string    { return c.roots }
func (c *openCodeCollector) DetectFiles() []string {
	var out []string
	for _, r := range c.roots {
		out = append(out, walkFilesByExt(filepath.Join(r, "session"), ".json")...)
	}
	return out
}

func (c *openCodeCollector) ParseFile(path string, _ int64, _ int) ([]ParsedSession, int64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	var meta struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Directory string `json:"directory"`
		Time      struct {
			Updated float64 `json:"updated"`
			Created float64 `json:"created"`
		} `json:"time"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil || strings.TrimSpace(meta.ID) == "" {
		return nil, int64(len(raw)), err
	}
	// Derive storage root from .../storage/session/<proj>/<id>.json
	storageRoot := filepath.Dir(filepath.Dir(filepath.Dir(path)))
	msgFiles := walkFilesByExt(filepath.Join(storageRoot, "message", meta.ID), ".json")
	type ocMsg struct {
		ID   string
		Role string
		Ts   time.Time
		Text string
	}
	var collected []ocMsg
	for _, mf := range msgFiles {
		mb, mErr := os.ReadFile(mf)
		if mErr != nil {
			continue
		}
		var mDoc struct {
			ID   string `json:"id"`
			Role string `json:"role"`
			Time struct {
				Created float64 `json:"created"`
			} `json:"time"`
		}
		if json.Unmarshal(mb, &mDoc) != nil {
			continue
		}
		role := normalizeRole(mDoc.Role)
		if role == "" || mDoc.ID == "" {
			continue
		}
		partFiles := walkFilesByExt(filepath.Join(storageRoot, "part", mDoc.ID), ".json")
		sort.Strings(partFiles)
		var parts []string
		for _, pf := range partFiles {
			pb, pErr := os.ReadFile(pf)
			if pErr != nil {
				continue
			}
			var pDoc map[string]any
			if json.Unmarshal(pb, &pDoc) == nil {
				if pType, _ := pDoc["type"].(string); pType == "text" || pType == "" {
					if txt, _ := pDoc["text"].(string); strings.TrimSpace(txt) != "" {
						parts = append(parts, strings.TrimSpace(txt))
					}
				}
			}
		}
		txt := sanitizeTurn(strings.Join(parts, "\n"))
		if txt == "" {
			continue
		}
		collected = append(collected, ocMsg{ID: mDoc.ID, Role: role, Ts: parseTimeFlex(mDoc.Time.Created), Text: txt})
	}
	sort.Slice(collected, func(i, j int) bool {
		if !collected[i].Ts.Equal(collected[j].Ts) {
			return collected[i].Ts.Before(collected[j].Ts)
		}
		return collected[i].ID < collected[j].ID
	})
	sess := ParsedSession{
		ExternalID: meta.ID,
		Client:     c.ClientID(),
		Title:      strings.TrimSpace(meta.Title),
		WorkDir:    strings.TrimSpace(meta.Directory),
		UpdatedAt:  parseTimeFlex(meta.Time.Updated),
	}
	idx := 0
	for _, m := range collected {
		appendTurn(&sess, &idx, m.Role, m.Text, m.Ts)
	}
	if len(sess.Turns) == 0 {
		return nil, int64(len(raw)), nil
	}
	return []ParsedSession{sess}, int64(len(raw)), nil
}

// ============================================================================
// Driver 3: Read-Only SQLite IDE Collector (Cursor workspaceStorage state.vscdb)
// ============================================================================

func detectCursorRoots(home, cfgDir string) []string {
	candidates := []string{
		filepath.Join(cfgDir, "Cursor", "User", "workspaceStorage"),
		filepath.Join(home, ".config", "Cursor", "User", "workspaceStorage"),
	}
	var out []string
	seen := map[string]bool{}
	for _, c := range candidates {
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

type cursorSQLiteCollector struct{ roots []string }

func (c *cursorSQLiteCollector) ClientID() string   { return "cursor" }
func (c *cursorSQLiteCollector) DisplayName() string { return "Cursor" }
func (c *cursorSQLiteCollector) DriverKind() string { return "sqlite" }
func (c *cursorSQLiteCollector) Roots() []string    { return c.roots }
func (c *cursorSQLiteCollector) DetectFiles() []string {
	var out []string
	for _, r := range c.roots {
		m, _ := filepath.Glob(filepath.Join(r, "*", "state.vscdb"))
		out = append(out, m...)
	}
	return out
}

func (c *cursorSQLiteCollector) ParseFile(path string, _ int64, _ int) ([]ParsedSession, int64, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	workDir := readVSCodeWorkspaceFolder(filepath.Join(filepath.Dir(path), "workspace.json"))
	wsHash := filepath.Base(filepath.Dir(path))

	// Strict read-only mode so we never lock or touch Cursor's live IDE state database.
	dsn := "file:" + path + "?mode=ro&_pragma=busy_timeout(2000)&_pragma=query_only(true)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, st.Size(), err
	}
	defer db.Close()

	var sessions []ParsedSession
	for _, key := range []string{
		"workbench.panel.aichat.view.aichat.chatdata",
		"composer.composerData",
	} {
		var raw string
		if qErr := db.QueryRow(`SELECT value FROM ItemTable WHERE key = ?`, key).Scan(&raw); qErr != nil || strings.TrimSpace(raw) == "" {
			continue
		}
		parsed := parseCursorItemJSON(wsHash, workDir, st.ModTime().UTC(), []byte(raw))
		sessions = append(sessions, parsed...)
	}
	return sessions, st.Size(), nil
}

func readVSCodeWorkspaceFolder(workspaceJSONPath string) string {
	b, err := os.ReadFile(workspaceJSONPath)
	if err != nil {
		return ""
	}
	var doc struct {
		Folder string `json:"folder"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.Folder == "" {
		return ""
	}
	u, err := url.Parse(doc.Folder)
	if err != nil || u.Scheme != "file" {
		return doc.Folder
	}
	p := u.Path
	if runtime.GOOS == "windows" && strings.HasPrefix(p, "/") && len(p) > 2 && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

func parseCursorItemJSON(wsHash, workDir string, fallbackTime time.Time, raw []byte) []ParsedSession {
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return nil
	}
	var list []any
	for _, listKey := range []string{"tabs", "allComposers", "composers"} {
		if arr, ok := root[listKey].([]any); ok && len(arr) > 0 {
			list = append(list, arr...)
		}
	}
	var out []ParsedSession
	for i, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		extID, _ := obj["tabId"].(string)
		if extID == "" {
			extID, _ = obj["composerId"].(string)
		}
		if extID == "" {
			extID = wsHash + "-" + string(rune('a'+i%26))
		}
		title, _ := obj["chatTitle"].(string)
		if title == "" {
			title, _ = obj["name"].(string)
		}
		ts := parseTimeFlex(obj["lastSendTime"])
		if ts.IsZero() {
			ts = parseTimeFlex(obj["lastUpdatedAt"])
		}
		if ts.IsZero() {
			ts = fallbackTime
		}

		var bubbles []any
		for _, bk := range []string{"bubbles", "conversation", "messages"} {
			if arr, ok := obj[bk].([]any); ok && len(arr) > 0 {
				bubbles = arr
				break
			}
		}
		sess := ParsedSession{
			ExternalID: extID,
			Client:     "cursor",
			Title:      strings.TrimSpace(title),
			WorkDir:    workDir,
			UpdatedAt:  ts,
		}
		idx := 0
		for _, b := range bubbles {
			bm, ok := b.(map[string]any)
			if !ok {
				continue
			}
			role := ""
			if rt, ok := bm["type"].(string); ok {
				role = normalizeRole(rt)
			} else if rtNum, ok := bm["type"].(float64); ok {
				if int(rtNum) == 1 {
					role = "user"
				} else if int(rtNum) == 2 {
					role = "assistant"
				}
			}
			if role == "" {
				if rStr, ok := bm["role"].(string); ok {
					role = normalizeRole(rStr)
				}
			}
			if role == "" {
				continue
			}
			rawTxt := bm["text"]
			if rawTxt == nil {
				rawTxt = bm["rawText"]
			}
			if rawTxt == nil {
				rawTxt = bm["content"]
			}
			txt := sanitizeTurn(extractText(rawTxt))
			if txt == "" {
				continue
			}
			appendTurn(&sess, &idx, role, txt, parseTimeFlex(bm["timestamp"]))
		}
		if len(sess.Turns) > 0 {
			out = append(out, sess)
		}
	}
	return out
}

// ============================================================================
// Driver 4: Markdown Archive & Export Drop-in (Trae CN / Web AI Exports)
// ============================================================================

type markdownArchiveCollector struct{ roots []string }

func (c *markdownArchiveCollector) ClientID() string   { return "markdown_import" }
func (c *markdownArchiveCollector) DisplayName() string { return "Markdown / 归档" }
func (c *markdownArchiveCollector) DriverKind() string { return "markdown" }
func (c *markdownArchiveCollector) Roots() []string    { return c.roots }
func (c *markdownArchiveCollector) DetectFiles() []string {
	var out []string
	for _, r := range c.roots {
		out = append(out, walkFilesByExt(r, ".md")...)
		out = append(out, walkFilesByExt(r, ".markdown")...)
	}
	return out
}

func (c *markdownArchiveCollector) ParseFile(path string, _ int64, _ int) ([]ParsedSession, int64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	st, _ := os.Stat(path)
	upd := time.Now().UTC()
	if st != nil {
		upd = st.ModTime().UTC()
	}
	turns := parseMarkdownTurns(string(raw))
	if len(turns) == 0 {
		return nil, int64(len(raw)), nil
	}
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	sess := ParsedSession{
		ExternalID: path,
		Client:     c.ClientID(),
		Title:      title,
		UpdatedAt:  upd,
		Turns:      turns,
	}
	return []ParsedSession{sess}, int64(len(raw)), nil
}

// parseMarkdownTurns splits exported chat Markdown by common role headings
// (e.g. "## User", "### Assistant", "**You**:", "用户：", "AI：").
func parseMarkdownTurns(raw string) []RawTurn {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var turns []RawTurn
	curRole := ""
	var buf []string
	now := time.Now().UTC()

	flush := func() {
		txt := sanitizeTurn(strings.Join(buf, "\n"))
		buf = nil
		if txt == "" {
			return
		}
		role := curRole
		if role == "" {
			role = "user"
		}
		turns = append(turns, RawTurn{Index: len(turns), Role: role, Content: txt, Timestamp: now})
	}

	detectHeadingRole := func(line string) (string, string) {
		trimmed := strings.TrimSpace(line)
		clean := strings.TrimLeft(trimmed, "#*>- ")
		low := strings.ToLower(clean)
		userPrefixes := []string{"user:", "user：", "you:", "you：", "human:", "用户:", "用户：", "我:", "我：", "提问:"}
		asstPrefixes := []string{"assistant:", "assistant：", "ai:", "ai：", "chatgpt:", "claude:", "gemini:", "deepseek:", "model:", "助手:", "助手：", "回答:"}
		for _, p := range userPrefixes {
			if strings.HasPrefix(low, p) {
				return "user", strings.TrimSpace(clean[len(p):])
			}
		}
		for _, p := range asstPrefixes {
			if strings.HasPrefix(low, p) {
				return "assistant", strings.TrimSpace(clean[len(p):])
			}
		}
		if strings.HasPrefix(trimmed, "#") {
			exact := strings.Trim(low, "*:` ")
			if exact == "user" || exact == "you" || exact == "human" || exact == "用户" {
				return "user", ""
			}
			if exact == "assistant" || exact == "ai" || exact == "model" || exact == "claude" || exact == "chatgpt" || exact == "gemini" || exact == "deepseek" || exact == "助手" {
				return "assistant", ""
			}
		}
		return "", ""
	}

	for _, line := range lines {
		if r, rest := detectHeadingRole(line); r != "" {
			flush()
			curRole = r
			if rest != "" {
				buf = append(buf, rest)
			}
			continue
		}
		buf = append(buf, line)
	}
	flush()
	return turns
}

// ============================================================================
// Shared Streaming, Normalization & Text Helpers
// ============================================================================

func appendTurn(sess *ParsedSession, idx *int, role, txt string, ts time.Time) {
	if ts.After(sess.UpdatedAt) {
		sess.UpdatedAt = ts
	}
	sess.Turns = append(sess.Turns, RawTurn{Index: *idx, Role: role, Content: txt, Timestamp: ts})
	*idx++
}

func normalizeRole(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "user", "human":
		return "user"
	case "assistant", "ai", "model", "gemini":
		return "assistant"
	default:
		return ""
	}
}

func readJSONLLines(path string, fromOffset int64, fn func(line []byte)) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return fromOffset, err
	}
	defer f.Close()

	if fromOffset > 0 {
		if _, err := f.Seek(fromOffset, io.SeekStart); err != nil {
			return fromOffset, err
		}
	}

	reader := bufio.NewReaderSize(f, 64*1024)
	offset := fromOffset
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			if line[len(line)-1] == '\n' {
				offset += int64(len(line))
				trimmed := bytes.TrimSpace(line)
				if len(trimmed) > 0 && len(trimmed) <= maxJSONLLineBytes {
					fn(trimmed)
				}
			} else if err == io.EOF {
				trimmed := bytes.TrimSpace(line)
				if len(trimmed) > 0 && len(trimmed) <= maxJSONLLineBytes && json.Valid(trimmed) {
					offset += int64(len(line))
					fn(trimmed)
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return offset, err
		}
	}
	return offset, nil
}

func extractText(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			switch elem := item.(type) {
			case string:
				if s := strings.TrimSpace(elem); s != "" {
					parts = append(parts, s)
				}
			case map[string]any:
				typ, _ := elem["type"].(string)
				if typ == "tool_use" || typ == "tool_result" || typ == "thinking" || typ == "image" || typ == "input_image" {
					continue
				}
				if txt, ok := elem["text"].(string); ok && strings.TrimSpace(txt) != "" {
					parts = append(parts, strings.TrimSpace(txt))
				} else if txt, ok := elem["content"].(string); ok && strings.TrimSpace(txt) != "" {
					parts = append(parts, strings.TrimSpace(txt))
				}
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		if txt, ok := v["text"].(string); ok {
			return txt
		}
		if c, ok := v["content"]; ok {
			return extractText(c)
		}
	}
	return ""
}

func sanitizeTurn(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "<environment_context>") || strings.HasPrefix(s, "<SYSTEM_MESSAGE>") || strings.HasPrefix(s, "<CONTEXT_SUMMARY>") {
		return ""
	}
	if strings.HasPrefix(s, "# AGENTS.md instructions") || strings.HasPrefix(s, "<permissions instructions>") {
		return ""
	}
	if i := strings.Index(s, "<USER_REQUEST>"); i >= 0 {
		rest := s[i+len("<USER_REQUEST>"):]
		if j := strings.Index(rest, "</USER_REQUEST>"); j >= 0 {
			s = strings.TrimSpace(rest[:j])
		}
	}
	r := []rune(s)
	if len(r) > maxTurnChars {
		s = string(r[:maxTurnChars]) + "\n…(truncated)"
	}
	return strings.TrimSpace(s)
}

func parseTimeFlex(v any) time.Time {
	switch t := v.(type) {
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, strings.TrimSpace(t)); err == nil {
				return parsed.UTC()
			}
		}
	case float64:
		if t > 1e12 {
			return time.UnixMilli(int64(t)).UTC()
		}
		if t > 1e9 {
			return time.Unix(int64(t), 0).UTC()
		}
	}
	return time.Time{}
}

func walkFilesByExt(root, ext string) []string {
	var out []string
	if root == "" {
		return out
	}
	if _, err := os.Stat(root); err != nil {
		return out
	}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ext) {
			out = append(out, p)
		}
		return nil
	})
	return out
}
