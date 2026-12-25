package memory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const recallDedupTTL = 2 * time.Hour

// WorkspaceMatcher maps a local directory path to a Devgent Box workspace ID.
type WorkspaceMatcher func(workDir string) string

// Engine manages standalone memory.db (SQLite WAL + FTS5), read-only collectors, and recall deduplication.
type Engine struct {
	db         *sql.DB
	collectors []SessionCollector
	matchWS    WorkspaceMatcher

	syncMu   sync.Mutex
	lastSync *SyncReport

	dedupMu    sync.Mutex
	recallSeen map[string]map[string]time.Time
}

// OpenStandalone opens (or initializes) an isolated SQLite WAL + FTS5 memory store.
func OpenStandalone(dbPath string, collectors ...SessionCollector) (*Engine, *sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	if len(collectors) == 0 {
		collectors = DefaultCollectors()
	}
	eng := &Engine{
		db:         db,
		collectors: collectors,
		recallSeen: make(map[string]map[string]time.Time),
	}
	if err := eng.migrate(); err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return eng, db, nil
}

// SetWorkspaceMatcher configures automatic session work_dir -> workspace_id association.
func (e *Engine) SetWorkspaceMatcher(fn WorkspaceMatcher) {
	e.syncMu.Lock()
	e.matchWS = fn
	e.syncMu.Unlock()
}

func (e *Engine) migrate() error {
	const ddl = `
CREATE TABLE IF NOT EXISTS memory_sync_cursors (
	path       TEXT PRIMARY KEY,
	client     TEXT NOT NULL,
	mtime_ns   INTEGER NOT NULL,
	file_size  INTEGER NOT NULL DEFAULT 0,
	byte_off   INTEGER NOT NULL DEFAULT 0,
	msg_count  INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS memory_sessions (
	id           TEXT PRIMARY KEY,
	client       TEXT NOT NULL,
	external_id  TEXT NOT NULL,
	workspace_id TEXT NOT NULL DEFAULT '',
	work_dir     TEXT NOT NULL DEFAULT '',
	title        TEXT NOT NULL DEFAULT '',
	msg_count    INTEGER NOT NULL DEFAULT 0,
	starred      INTEGER NOT NULL DEFAULT 0,
	updated_at   TEXT NOT NULL,
	UNIQUE(client, external_id)
);
CREATE INDEX IF NOT EXISTS idx_memory_sessions_ws_upd ON memory_sessions(workspace_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_memory_sessions_client_upd ON memory_sessions(client, updated_at DESC);

CREATE TABLE IF NOT EXISTS memory_messages (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL,
	msg_index  INTEGER NOT NULL,
	role       TEXT NOT NULL,
	content    TEXT NOT NULL,
	ts         TEXT NOT NULL,
	UNIQUE(session_id, msg_index)
);
CREATE INDEX IF NOT EXISTS idx_memory_messages_session ON memory_messages(session_id, msg_index);

CREATE VIRTUAL TABLE IF NOT EXISTS memory_messages_fts USING fts5(
	content,
	content='memory_messages',
	content_rowid='id',
	tokenize='unicode61'
);

CREATE TRIGGER IF NOT EXISTS memory_messages_ai AFTER INSERT ON memory_messages BEGIN
	INSERT INTO memory_messages_fts(rowid, content) VALUES (new.id, new.content);
END;
CREATE TRIGGER IF NOT EXISTS memory_messages_ad AFTER DELETE ON memory_messages BEGIN
	INSERT INTO memory_messages_fts(memory_messages_fts, rowid, content) VALUES('delete', old.id, old.content);
END;
CREATE TRIGGER IF NOT EXISTS memory_messages_au AFTER UPDATE ON memory_messages BEGIN
	INSERT INTO memory_messages_fts(memory_messages_fts, rowid, content) VALUES('delete', old.id, old.content);
	INSERT INTO memory_messages_fts(rowid, content) VALUES (new.id, new.content);
END;

CREATE TABLE IF NOT EXISTS memory_entries (
	id             TEXT PRIMARY KEY,
	workspace_id   TEXT NOT NULL DEFAULT '',
	scope          TEXT NOT NULL DEFAULT 'project',
	kind           TEXT NOT NULL DEFAULT 'decision',
	status         TEXT NOT NULL DEFAULT 'confirmed',
	title          TEXT NOT NULL,
	content        TEXT NOT NULL,
	source_session TEXT NOT NULL DEFAULT '',
	source_msg_idx INTEGER NOT NULL DEFAULT -1,
	superseded_by  TEXT NOT NULL DEFAULT '',
	updated_at     TEXT NOT NULL,
	created_at     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_memory_entries_ws_status ON memory_entries(workspace_id, status, updated_at DESC);
`
	_, err := e.db.Exec(ddl)
	return err
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func stableSessionID(client, externalID string) string {
	sum := sha256.Sum256([]byte(client + ":" + externalID))
	return "ses_" + hex.EncodeToString(sum[:8])
}

func estTokens(chars int) int {
	if chars <= 0 {
		return 0
	}
	t := (chars + 3) / 4
	if t < 1 {
		return 1
	}
	return t
}

// StartBackgroundSync launches a low-overhead periodic incremental collector loop.
func (e *Engine) StartBackgroundSync(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 45 * time.Second
	}
	go func() {
		// Short startup delay so HTTP/MCP startup stays instantaneous.
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		_, _ = e.SyncNow(ctx)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = e.SyncNow(ctx)
			}
		}
	}()
}

// SyncNow incrementally scans all configured local Agent collectors.
func (e *Engine) SyncNow(ctx context.Context) (SyncReport, error) {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()

	start := time.Now()
	report := SyncReport{
		ByClient:       make(map[string]int),
		CollectorCount: len(e.collectors),
	}

	for _, col := range e.collectors {
		if ctx.Err() != nil {
			break
		}
		files := col.DetectFiles()
		for _, path := range files {
			if ctx.Err() != nil {
				break
			}
			st, err := os.Stat(path)
			if err != nil || st.IsDir() || st.Size() == 0 {
				continue
			}
			report.ScannedFiles++

			mtimeNs := st.ModTime().UnixNano()
			fileSize := st.Size()
			var prevMtime, prevSize, prevOff int64
			var prevMsgCount int
			err = e.db.QueryRow(
				`SELECT mtime_ns, file_size, byte_off, msg_count FROM memory_sync_cursors WHERE path = ?`,
				path,
			).Scan(&prevMtime, &prevSize, &prevOff, &prevMsgCount)

			if err == nil && prevMtime == mtimeNs && prevSize == fileSize {
				report.SkippedFiles++
				continue
			}

			// File shrunk or rewritten from scratch -> reset offset cleanly.
			fromOff := prevOff
			startIdx := prevMsgCount
			if err != nil || fileSize < prevOff || prevOff < 0 {
				fromOff = 0
				startIdx = 0
			}

			parsedList, nextOff, pErr := col.ParseFile(path, fromOff, startIdx)
			if pErr != nil {
				report.FailedFiles++
				if len(report.Errors) < 10 {
					report.Errors = append(report.Errors, fmt.Sprintf("%s (%s): %v", col.ClientID(), filepath.Base(path), pErr))
				}
				continue
			}

			newTurns := 0
			lastIdx := startIdx
			for i := range parsedList {
				parsed := &parsedList[i]
				if len(parsed.Turns) == 0 && parsed.Title == "" && parsed.WorkDir == "" {
					continue
				}
				n, uErr := e.upsertParsedSession(parsed, fromOff == 0)
				if uErr != nil {
					report.FailedFiles++
					if len(report.Errors) < 10 {
						report.Errors = append(report.Errors, fmt.Sprintf("%s upsert (%s): %v", col.ClientID(), filepath.Base(path), uErr))
					}
					continue
				}
				newTurns += n
				if len(parsed.Turns) > 0 {
					if endIdx := parsed.Turns[len(parsed.Turns)-1].Index + 1; endIdx > lastIdx {
						lastIdx = endIdx
					}
				}
			}

			totalMsgs := startIdx + newTurns
			if lastIdx > totalMsgs {
				totalMsgs = lastIdx
			}

			_, _ = e.db.Exec(`
				INSERT INTO memory_sync_cursors(path, client, mtime_ns, file_size, byte_off, msg_count, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(path) DO UPDATE SET
					mtime_ns = excluded.mtime_ns,
					file_size = excluded.file_size,
					byte_off = excluded.byte_off,
					msg_count = excluded.msg_count,
					updated_at = excluded.updated_at
			`, path, col.ClientID(), mtimeNs, fileSize, nextOff, totalMsgs, nowISO())

			report.UpdatedFiles++
			report.NewTurns += newTurns
			report.ByClient[col.ClientID()] += newTurns
		}
	}

	report.DurationMs = time.Since(start).Milliseconds()
	report.LastSyncedAt = nowISO()
	cp := report
	e.lastSync = &cp
	return report, nil
}

func (e *Engine) upsertParsedSession(p *ParsedSession, fullRewrite bool) (int, error) {
	if p == nil || strings.TrimSpace(p.ExternalID) == "" {
		return 0, nil
	}
	sid := stableSessionID(p.Client, p.ExternalID)
	wsID := ""
	if p.WorkDir != "" && e.matchWS != nil {
		wsID = e.matchWS(p.WorkDir)
	}
	updAt := p.UpdatedAt
	if updAt.IsZero() {
		updAt = time.Now().UTC()
	}
	updStr := updAt.UTC().Format(time.RFC3339)

	tx, err := e.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingTitle, existingWorkDir, existingWS string
	_ = tx.QueryRow(`SELECT title, work_dir, workspace_id FROM memory_sessions WHERE id = ?`, sid).Scan(&existingTitle, &existingWorkDir, &existingWS)

	title := strings.TrimSpace(p.Title)
	if title == "" {
		title = existingTitle
	}
	if title == "" {
		for _, t := range p.Turns {
			if t.Role == "user" && strings.TrimSpace(t.Content) != "" {
				title = truncateTitle(t.Content, 72)
				break
			}
		}
	}
	if title == "" {
		title = fmt.Sprintf("%s · %s", p.Client, shortID(p.ExternalID))
	}

	workDir := strings.TrimSpace(p.WorkDir)
	if workDir == "" {
		workDir = existingWorkDir
	}
	if wsID == "" {
		wsID = existingWS
	}

	_, err = tx.Exec(`
		INSERT INTO memory_sessions(id, client, external_id, workspace_id, work_dir, title, msg_count, starred, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, 0, ?)
		ON CONFLICT(client, external_id) DO UPDATE SET
			workspace_id = CASE WHEN excluded.workspace_id != '' THEN excluded.workspace_id ELSE memory_sessions.workspace_id END,
			work_dir = CASE WHEN excluded.work_dir != '' THEN excluded.work_dir ELSE memory_sessions.work_dir END,
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE memory_sessions.title END,
			updated_at = CASE WHEN excluded.updated_at > memory_sessions.updated_at THEN excluded.updated_at ELSE memory_sessions.updated_at END
	`, sid, p.Client, p.ExternalID, wsID, workDir, title, updStr)
	if err != nil {
		return 0, err
	}

	if fullRewrite && len(p.Turns) > 0 {
		// Keep upsert idempotent on full re-parse without losing messages unless replaced.
	}

	inserted := 0
	stmt, err := tx.Prepare(`
		INSERT INTO memory_messages(session_id, msg_index, role, content, ts)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(session_id, msg_index) DO UPDATE SET
			content = excluded.content,
			ts = excluded.ts
		WHERE memory_messages.content != excluded.content
	`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for _, t := range p.Turns {
		txt := strings.TrimSpace(t.Content)
		if txt == "" {
			continue
		}
		ts := t.Timestamp
		if ts.IsZero() {
			ts = updAt
		}
		res, eExec := stmt.Exec(sid, t.Index, t.Role, txt, ts.UTC().Format(time.RFC3339))
		if eExec == nil {
			if aff, _ := res.RowsAffected(); aff > 0 {
				inserted++
			}
		}
	}

	_, _ = tx.Exec(`
		UPDATE memory_sessions
		SET msg_count = (SELECT COUNT(1) FROM memory_messages WHERE session_id = ?)
		WHERE id = ?
	`, sid, sid)

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

// ListSessions lists captured conversations with optional workspace, client, search, or starred filter.
func (e *Engine) ListSessions(workspaceID, client, query string, starredOnly bool, limit int) ([]SessionSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	var where []string
	var args []any
	where = append(where, "s.msg_count > 0")
	if ws := strings.TrimSpace(workspaceID); ws != "" && ws != "all" {
		where = append(where, "s.workspace_id = ?")
		args = append(args, ws)
	}
	if cl := strings.TrimSpace(client); cl != "" && cl != "all" {
		where = append(where, "s.client = ?")
		args = append(args, cl)
	}
	if starredOnly {
		where = append(where, "s.starred = 1")
	}
	if q := strings.TrimSpace(query); q != "" {
		like := "%" + q + "%"
		where = append(where, `(s.title LIKE ? OR s.work_dir LIKE ? OR EXISTS (SELECT 1 FROM memory_messages m WHERE m.session_id = s.id AND m.content LIKE ?))`)
		args = append(args, like, like, like)
	}

	sqlStr := `
		SELECT s.id, s.client, s.external_id, s.workspace_id, s.work_dir, s.title, s.msg_count, s.starred, s.updated_at,
		       COALESCE((SELECT substr(m.content, 1, 140) FROM memory_messages m WHERE m.session_id = s.id AND m.role = 'user' ORDER BY m.msg_index ASC LIMIT 1), '')
		FROM memory_sessions s
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY s.starred DESC, s.updated_at DESC
		LIMIT ?`
	args = append(args, limit)

	rows, err := e.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SessionSummary, 0, 24)
	for rows.Next() {
		var it SessionSummary
		var star int
		if err := rows.Scan(&it.ID, &it.Client, &it.ExternalID, &it.WorkspaceID, &it.WorkDir, &it.Title, &it.MsgCount, &star, &it.UpdatedAt, &it.Preview); err != nil {
			continue
		}
		it.Starred = star != 0
		it.Preview = compactOneLine(it.Preview, 120)
		out = append(out, it)
	}
	return out, nil
}

// GetSessionMessages loads a session header plus its messages in ascending turn order.
func (e *Engine) GetSessionMessages(sessionID string, limit, offset int) (*SessionSummary, []MessageRow, error) {
	return e.GetSessionMessagesOrdered(sessionID, limit, offset, false)
}

// GetSessionMessagesOrdered loads a session header plus its messages, ordered newest-first when newestFirst is true.
func (e *Engine) GetSessionMessagesOrdered(sessionID string, limit, offset int, newestFirst bool) (*SessionSummary, []MessageRow, error) {
	var s SessionSummary
	var star int
	err := e.db.QueryRow(`
		SELECT id, client, external_id, workspace_id, work_dir, title, msg_count, starred, updated_at
		FROM memory_sessions WHERE id = ?
	`, sessionID).Scan(&s.ID, &s.Client, &s.ExternalID, &s.WorkspaceID, &s.WorkDir, &s.Title, &s.MsgCount, &star, &s.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	s.Starred = star != 0

	if limit <= 0 || limit > 400 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	orderSQL := "ASC"
	if newestFirst {
		orderSQL = "DESC"
	}
	rows, err := e.db.Query(`
		SELECT id, session_id, msg_index, role, content, ts
		FROM memory_messages
		WHERE session_id = ?
		ORDER BY msg_index `+orderSQL+`
		LIMIT ? OFFSET ?
	`, sessionID, limit, offset)
	if err != nil {
		return &s, nil, err
	}
	defer rows.Close()

	msgs := make([]MessageRow, 0, 32)
	for rows.Next() {
		var m MessageRow
		if err := rows.Scan(&m.ID, &m.SessionID, &m.MsgIndex, &m.Role, &m.Content, &m.Timestamp); err == nil {
			msgs = append(msgs, m)
		}
	}
	return &s, msgs, nil
}

// ToggleSessionStar marks/unmarks a conversation as starred.
func (e *Engine) ToggleSessionStar(sessionID string, starred bool) error {
	val := 0
	if starred {
		val = 1
	}
	_, err := e.db.Exec(`UPDATE memory_sessions SET starred = ? WHERE id = ?`, val, sessionID)
	return err
}

// SearchMessages executes hybrid FTS5 (BM25 ranked) + CJK/substring fallback search across captured messages.
func (e *Engine) SearchMessages(query, workspaceID, client string, limit int) ([]SearchHit, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchHit{}, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 15
	}

	hits := make([]SearchHit, 0, limit)
	seen := make(map[string]bool, limit)

	// 1. Fast FTS5 path (great for English / code identifiers / space-separated terms).
	if ftsQuery := buildFTSQuery(q); ftsQuery != "" {
		var where []string
		var args []any
		where = append(where, "memory_messages_fts MATCH ?")
		args = append(args, ftsQuery)
		if ws := strings.TrimSpace(workspaceID); ws != "" && ws != "all" {
			where = append(where, "s.workspace_id = ?")
			args = append(args, ws)
		}
		if cl := strings.TrimSpace(client); cl != "" && cl != "all" {
			where = append(where, "s.client = ?")
			args = append(args, cl)
		}
		args = append(args, limit)
		rows, err := e.db.Query(`
			SELECT s.id, s.title, s.client, s.workspace_id, s.work_dir,
			       m.msg_index, m.role,
			       snippet(memory_messages_fts, 0, '[[', ']]', '…', 28),
			       m.ts
			FROM memory_messages_fts
			JOIN memory_messages m ON m.id = memory_messages_fts.rowid
			JOIN memory_sessions s ON s.id = m.session_id
			WHERE `+strings.Join(where, " AND ")+`
			ORDER BY bm25(memory_messages_fts), s.updated_at DESC
			LIMIT ?`, args...)
		if err == nil {
			for rows.Next() {
				var h SearchHit
				if rows.Scan(&h.SessionID, &h.SessionTitle, &h.Client, &h.WorkspaceID, &h.WorkDir, &h.MsgIndex, &h.Role, &h.Snippet, &h.Timestamp) == nil {
					h.Anchor = fmt.Sprintf("%s#%d", h.SessionID, h.MsgIndex)
					if !seen[h.Anchor] {
						seen[h.Anchor] = true
						hits = append(hits, h)
					}
				}
			}
			rows.Close()
		}
	}

	// 2. CJK / exact substring supplement when FTS5 has room left.
	if len(hits) < limit && (containsCJK(q) || len(hits) == 0) {
		tokens := strings.Fields(q)
		if len(tokens) == 0 {
			tokens = []string{q}
		}
		var where []string
		var args []any
		for _, tok := range tokens {
			if tok == "" {
				continue
			}
			where = append(where, "m.content LIKE ?")
			args = append(args, "%"+tok+"%")
		}
		if ws := strings.TrimSpace(workspaceID); ws != "" && ws != "all" {
			where = append(where, "s.workspace_id = ?")
			args = append(args, ws)
		}
		if cl := strings.TrimSpace(client); cl != "" && cl != "all" {
			where = append(where, "s.client = ?")
			args = append(args, cl)
		}
		args = append(args, limit*2)
		rows, err := e.db.Query(`
			SELECT s.id, s.title, s.client, s.workspace_id, s.work_dir,
			       m.msg_index, m.role, m.content, m.ts
			FROM memory_messages m
			JOIN memory_sessions s ON s.id = m.session_id
			WHERE `+strings.Join(where, " AND ")+`
			ORDER BY s.updated_at DESC, m.msg_index DESC
			LIMIT ?`, args...)
		if err == nil {
			for rows.Next() && len(hits) < limit {
				var h SearchHit
				var raw string
				if rows.Scan(&h.SessionID, &h.SessionTitle, &h.Client, &h.WorkspaceID, &h.WorkDir, &h.MsgIndex, &h.Role, &raw, &h.Timestamp) == nil {
					h.Anchor = fmt.Sprintf("%s#%d", h.SessionID, h.MsgIndex)
					if seen[h.Anchor] {
						continue
					}
					h.Snippet = extractMatchSnippet(raw, tokens[0], 180)
					seen[h.Anchor] = true
					hits = append(hits, h)
				}
			}
			rows.Close()
		}
	}

	return hits, nil
}

// --- Curated, Traceable Memory Entries ---

func normalizeMemoryKind(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "decision", "fact", "rule", "open_question":
		return strings.ToLower(strings.TrimSpace(k))
	default:
		return "decision"
	}
}

func normalizeMemoryStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "proposed", "confirmed", "to_verify", "superseded":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "confirmed"
	}
}

func normalizeMemoryScope(sc string) string {
	if strings.EqualFold(strings.TrimSpace(sc), "global") {
		return "global"
	}
	return "project"
}

// CreateEntry persists a new confirmed or proposed memory entry with optional provenance & supersede chain.
func (e *Engine) CreateEntry(in MemoryEntry, supersedesID string) (MemoryEntry, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Content = strings.TrimSpace(in.Content)
	if in.Title == "" && in.Content != "" {
		in.Title = truncateTitle(in.Content, 64)
	}
	if in.Title == "" || in.Content == "" {
		return MemoryEntry{}, errors.New("title and content are required")
	}
	if in.ID == "" {
		in.ID = "mem_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	}
	in.Scope = normalizeMemoryScope(in.Scope)
	in.Kind = normalizeMemoryKind(in.Kind)
	in.Status = normalizeMemoryStatus(in.Status)
	now := nowISO()
	in.UpdatedAt = now
	in.CreatedAt = now

	_, err := e.db.Exec(`
		INSERT INTO memory_entries(id, workspace_id, scope, kind, status, title, content, source_session, source_msg_idx, superseded_by, updated_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?)
	`, in.ID, in.WorkspaceID, in.Scope, in.Kind, in.Status, in.Title, in.Content, in.SourceSession, in.SourceMsgIdx, in.UpdatedAt, in.CreatedAt)
	if err != nil {
		return MemoryEntry{}, err
	}

	if oldID := strings.TrimSpace(supersedesID); oldID != "" && oldID != in.ID {
		_, _ = e.db.Exec(`
			UPDATE memory_entries SET status = 'superseded', superseded_by = ?, updated_at = ?
			WHERE id = ?
		`, in.ID, now, oldID)
	}
	return in, nil
}

// UpdateEntry edits status, title, content, kind, or scope of a memory entry.
func (e *Engine) UpdateEntry(id string, patch MemoryEntry) (MemoryEntry, error) {
	var cur MemoryEntry
	err := e.db.QueryRow(`
		SELECT id, workspace_id, scope, kind, status, title, content, source_session, source_msg_idx, superseded_by, updated_at, created_at
		FROM memory_entries WHERE id = ?
	`, id).Scan(&cur.ID, &cur.WorkspaceID, &cur.Scope, &cur.Kind, &cur.Status, &cur.Title, &cur.Content, &cur.SourceSession, &cur.SourceMsgIdx, &cur.SupersededBy, &cur.UpdatedAt, &cur.CreatedAt)
	if err != nil {
		return MemoryEntry{}, err
	}
	if strings.TrimSpace(patch.Title) != "" {
		cur.Title = strings.TrimSpace(patch.Title)
	}
	if strings.TrimSpace(patch.Content) != "" {
		cur.Content = strings.TrimSpace(patch.Content)
	}
	if strings.TrimSpace(patch.Kind) != "" {
		cur.Kind = normalizeMemoryKind(patch.Kind)
	}
	if strings.TrimSpace(patch.Status) != "" {
		cur.Status = normalizeMemoryStatus(patch.Status)
	}
	if strings.TrimSpace(patch.Scope) != "" {
		cur.Scope = normalizeMemoryScope(patch.Scope)
	}
	cur.UpdatedAt = nowISO()

	_, err = e.db.Exec(`
		UPDATE memory_entries
		SET scope = ?, kind = ?, status = ?, title = ?, content = ?, updated_at = ?
		WHERE id = ?
	`, cur.Scope, cur.Kind, cur.Status, cur.Title, cur.Content, cur.UpdatedAt, cur.ID)
	return cur, err
}

// DeleteEntry permanently deletes a memory entry.
func (e *Engine) DeleteEntry(id string) error {
	_, err := e.db.Exec(`DELETE FROM memory_entries WHERE id = ?`, id)
	return err
}

// ListEntries lists memory entries filtered by workspace, status, kind, or keyword.
func (e *Engine) ListEntries(workspaceID, status, kind, query string, limit int) ([]MemoryEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var where []string
	var args []any
	if ws := strings.TrimSpace(workspaceID); ws != "" && ws != "all" {
		where = append(where, "(workspace_id = ? OR scope = 'global')")
		args = append(args, ws)
	}
	if st := strings.TrimSpace(status); st != "" && st != "all" {
		where = append(where, "status = ?")
		args = append(args, st)
	}
	if kd := strings.TrimSpace(kind); kd != "" && kd != "all" {
		where = append(where, "kind = ?")
		args = append(args, kd)
	}
	if q := strings.TrimSpace(query); q != "" {
		like := "%" + q + "%"
		where = append(where, "(title LIKE ? OR content LIKE ?)")
		args = append(args, like, like)
	}
	qSQL := `
		SELECT id, workspace_id, scope, kind, status, title, content, source_session, source_msg_idx, superseded_by, updated_at, created_at
		FROM memory_entries`
	if len(where) > 0 {
		qSQL += " WHERE " + strings.Join(where, " AND ")
	}
	qSQL += ` ORDER BY CASE status WHEN 'proposed' THEN 0 WHEN 'confirmed' THEN 1 WHEN 'to_verify' THEN 2 ELSE 3 END, updated_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := e.db.Query(qSQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MemoryEntry, 0, 16)
	for rows.Next() {
		var m MemoryEntry
		if rows.Scan(&m.ID, &m.WorkspaceID, &m.Scope, &m.Kind, &m.Status, &m.Title, &m.Content, &m.SourceSession, &m.SourceMsgIdx, &m.SupersededBy, &m.UpdatedAt, &m.CreatedAt) == nil {
			out = append(out, m)
		}
	}
	return out, nil
}

// Recall returns token-budgeted confirmed memories + FTS5 conversation snippets,
// skipping items already returned for the same processId (MemoDock-style anti-bloat recall).
func (e *Engine) Recall(req RecallRequest) (RecallResult, error) {
	budget := req.TokenBudget
	if budget <= 0 {
		budget = 1500
	}
	if budget > 8000 {
		budget = 8000
	}
	wsID := strings.TrimSpace(req.WorkspaceID)
	if wsID == "" && req.WorkDir != "" && e.matchWS != nil {
		wsID = e.matchWS(req.WorkDir)
	}

	res := RecallResult{
		Query:       strings.TrimSpace(req.Query),
		Memories:    make([]MemoryEntry, 0, 8),
		Snippets:    make([]SearchHit, 0, 8),
		TokenBudget: budget,
	}

	usedTok := 0
	procID := strings.TrimSpace(req.ProcessID)

	// 1. Confirmed (non-superseded) memories always take top priority.
	statusFilter := "confirmed"
	if req.IncludeAll {
		statusFilter = "all"
	}
	entries, err := e.ListEntries(wsID, statusFilter, "all", req.Query, 20)
	if err == nil {
		// If query was specific and matched 0 entries, still include top 5 pinned/confirmed project decisions.
		if len(entries) == 0 && strings.TrimSpace(req.Query) != "" {
			entries, _ = e.ListEntries(wsID, "confirmed", "all", "", 5)
		}
		for _, m := range entries {
			if m.Status == "superseded" {
				continue
			}
			key := "entry:" + m.ID
			if procID != "" && e.isRecallSeen(procID, key) {
				res.SkippedDuplicates++
				continue
			}
			cost := estTokens(len(m.Title) + len(m.Content) + 40)
			if usedTok+cost > budget && len(res.Memories) > 0 {
				break
			}
			res.Memories = append(res.Memories, m)
			usedTok += cost
			if procID != "" {
				e.markRecallSeen(procID, key)
			}
		}
	}

	// 2. Fill remaining token budget with FTS5 / hybrid session snippets.
	if strings.TrimSpace(req.Query) != "" && usedTok < budget {
		hits, sErr := e.SearchMessages(req.Query, wsID, req.Client, 16)
		if sErr == nil {
			for _, h := range hits {
				key := "msg:" + h.Anchor
				if procID != "" && e.isRecallSeen(procID, key) {
					res.SkippedDuplicates++
					continue
				}
				cost := estTokens(len(h.SessionTitle) + len(h.Snippet) + 48)
				if usedTok+cost > budget && (len(res.Snippets) > 0 || len(res.Memories) > 0) {
					break
				}
				res.Snippets = append(res.Snippets, h)
				usedTok += cost
				if procID != "" {
					e.markRecallSeen(procID, key)
				}
			}
		}
	}

	res.EstTokens = usedTok
	return res, nil
}

// BuildHandoffDraft generates a compact, provenance-linked cross-Agent handoff brief from a session range.
func (e *Engine) BuildHandoffDraft(sessionID string, fromIdx, toIdx, maxTokens int) (HandoffDraft, error) {
	if maxTokens <= 0 {
		maxTokens = 1200
	}

	var sess *SessionSummary
	var selected []MessageRow
	var err error
	if fromIdx >= 0 && toIdx >= fromIdx {
		var msgs []MessageRow
		sess, msgs, err = e.GetSessionMessagesOrdered(sessionID, toIdx-fromIdx+1, fromIdx, false)
		if err != nil {
			return HandoffDraft{}, err
		}
		if sess == nil {
			return HandoffDraft{}, fmt.Errorf("session %q not found", sessionID)
		}
		for _, m := range msgs {
			if m.MsgIndex >= fromIdx && m.MsgIndex <= toIdx {
				selected = append(selected, m)
			}
		}
	} else {
		// Default: actual latest 12 turns (handles 800+ turn sessions without truncating at #400).
		sess, selected, err = e.loadRecentTurnsChronological(sessionID, 12)
		if err != nil {
			return HandoffDraft{}, err
		}
		if sess == nil {
			return HandoffDraft{}, fmt.Errorf("session %q not found", sessionID)
		}
	}

	var linkedMem []MemoryEntry
	if rows, qErr := e.db.Query(`
		SELECT id, workspace_id, scope, kind, status, title, content, source_session, source_msg_idx, superseded_by, updated_at, created_at
		FROM memory_entries
		WHERE (source_session = ? OR (workspace_id != '' AND workspace_id = ? AND status = 'confirmed'))
		  AND status != 'superseded'
		ORDER BY updated_at DESC LIMIT 8
	`, sess.ID, sess.WorkspaceID); qErr == nil {
		for rows.Next() {
			var m MemoryEntry
			if rows.Scan(&m.ID, &m.WorkspaceID, &m.Scope, &m.Kind, &m.Status, &m.Title, &m.Content, &m.SourceSession, &m.SourceMsgIdx, &m.SupersededBy, &m.UpdatedAt, &m.CreatedAt) == nil {
				linkedMem = append(linkedMem, m)
			}
		}
		rows.Close()
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("## Cross-Agent Handoff: %s\n", sess.Title))
	b.WriteString(fmt.Sprintf("- Source: `%s` (%s)", sess.ID, sess.Client))
	if sess.WorkDir != "" {
		b.WriteString(fmt.Sprintf(" · WorkDir: `%s`", sess.WorkDir))
	}
	b.WriteString("\n")

	if len(linkedMem) > 0 {
		b.WriteString("\n### Confirmed Decisions & Context\n")
		for _, m := range linkedMem {
			anchor := ""
			if m.SourceSession != "" && m.SourceMsgIdx >= 0 {
				anchor = fmt.Sprintf(" `[%s#%d]`", m.SourceSession, m.SourceMsgIdx)
			}
			b.WriteString(fmt.Sprintf("- **%s** (%s): %s%s\n", m.Title, m.Kind, compactOneLine(m.Content, 240), anchor))
		}
	}

	rangeLabel := "empty"
	if len(selected) > 0 {
		rangeLabel = fmt.Sprintf("#%d-#%d", selected[0].MsgIndex, selected[len(selected)-1].MsgIndex)
		b.WriteString(fmt.Sprintf("\n### Key Conversation Excerpts (%s)\n", rangeLabel))
		budgetChars := maxTokens * 4
		for _, m := range selected {
			if b.Len() >= budgetChars {
				b.WriteString("\n_(truncated to fit token budget)_\n")
				break
			}
			roleTag := "User"
			if m.Role == "assistant" {
				roleTag = "Assistant"
			}
			b.WriteString(fmt.Sprintf("- `[%s#%d]` **%s**: %s\n", sess.ID, m.MsgIndex, roleTag, compactOneLine(m.Content, 320)))
		}
	}

	md := b.String()
	return HandoffDraft{
		SessionID:    sess.ID,
		SessionTitle: sess.Title,
		Client:       sess.Client,
		WorkspaceID:  sess.WorkspaceID,
		WorkDir:      sess.WorkDir,
		Range:        rangeLabel,
		TurnCount:    len(selected),
		Memories:     linkedMem,
		Markdown:     md,
		EstTokens:    estTokens(len(md)),
	}, nil
}

// ImportConversation imports an ad-hoc Markdown or plain-text conversation (e.g. from ChatGPT/Claude/DeepSeek web)
// directly into the local memory store so it becomes searchable and recallable via MCP.
func (e *Engine) ImportConversation(client, title, workDir, rawContent string) (SessionSummary, int, error) {
	raw := strings.TrimSpace(rawContent)
	if raw == "" {
		return SessionSummary{}, 0, errors.New("content is required")
	}
	cl := strings.ToLower(strings.TrimSpace(client))
	if cl == "" {
		cl = "markdown_import"
	}
	turns := parseMarkdownTurns(raw)
	if len(turns) == 0 {
		turns = []RawTurn{{Index: 0, Role: "user", Content: sanitizeTurn(raw), Timestamp: time.Now().UTC()}}
	}
	extID := "imp_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	p := &ParsedSession{
		ExternalID: extID,
		Client:     cl,
		Title:      strings.TrimSpace(title),
		WorkDir:    strings.TrimSpace(workDir),
		UpdatedAt:  time.Now().UTC(),
		Turns:      turns,
	}
	n, err := e.upsertParsedSession(p, true)
	if err != nil {
		return SessionSummary{}, 0, err
	}
	sid := stableSessionID(cl, extID)
	sess, _, err := e.GetSessionMessages(sid, 1, 0)
	if err != nil || sess == nil {
		return SessionSummary{ID: sid, Client: cl, Title: p.Title, MsgCount: n}, n, err
	}
	return *sess, n, nil
}

// Sources inspects all registered collectors and returns live detection & session counts.
func (e *Engine) Sources() []SourceStatus {
	counts := make(map[string]int)
	if rows, err := e.db.Query(`SELECT client, COUNT(1) FROM memory_sessions WHERE msg_count > 0 GROUP BY client`); err == nil {
		for rows.Next() {
			var cl string
			var cnt int
			if rows.Scan(&cl, &cnt) == nil {
				counts[cl] = cnt
			}
		}
		rows.Close()
	}

	out := make([]SourceStatus, 0, len(e.collectors))
	for _, col := range e.collectors {
		roots := col.Roots()
		detected := false
		for _, r := range roots {
			if r != "" {
				if _, err := os.Stat(r); err == nil {
					detected = true
					break
				}
			}
		}
		files := col.DetectFiles()
		if len(files) > 0 {
			detected = true
		}
		out = append(out, SourceStatus{
			ID:           col.ClientID(),
			Name:         col.DisplayName(),
			Driver:       col.DriverKind(),
			Roots:        roots,
			Detected:     detected,
			FilesFound:   len(files),
			SessionCount: counts[col.ClientID()],
		})
	}
	return out
}

// Stats returns aggregate counts across sessions, messages, and curated memory entries.
func (e *Engine) Stats() Stats {
	st := Stats{ByClient: make(map[string]int)}
	_ = e.db.QueryRow(`SELECT COUNT(1) FROM memory_sessions WHERE msg_count > 0`).Scan(&st.TotalSessions)
	_ = e.db.QueryRow(`SELECT COUNT(1) FROM memory_messages`).Scan(&st.TotalMessages)
	_ = e.db.QueryRow(`SELECT COUNT(1) FROM memory_entries WHERE status = 'confirmed'`).Scan(&st.ConfirmedCount)
	_ = e.db.QueryRow(`SELECT COUNT(1) FROM memory_entries WHERE status = 'proposed'`).Scan(&st.ProposedCount)
	if rows, err := e.db.Query(`SELECT client, COUNT(1) FROM memory_sessions WHERE msg_count > 0 GROUP BY client`); err == nil {
		for rows.Next() {
			var cl string
			var cnt int
			if rows.Scan(&cl, &cnt) == nil {
				st.ByClient[cl] = cnt
			}
		}
		rows.Close()
	}
	st.Sources = e.Sources()
	e.syncMu.Lock()
	if e.lastSync != nil {
		cp := *e.lastSync
		st.LastSync = &cp
	}
	e.syncMu.Unlock()
	return st
}

func (e *Engine) isRecallSeen(procID, key string) bool {
	e.dedupMu.Lock()
	defer e.dedupMu.Unlock()
	bucket, ok := e.recallSeen[procID]
	if !ok {
		return false
	}
	ts, exists := bucket[key]
	if !exists {
		return false
	}
	if time.Since(ts) > recallDedupTTL {
		delete(bucket, key)
		return false
	}
	return true
}

func (e *Engine) markRecallSeen(procID, key string) {
	e.dedupMu.Lock()
	defer e.dedupMu.Unlock()
	now := time.Now()
	// Lazy reap old process buckets.
	if len(e.recallSeen) > 64 {
		for pid, b := range e.recallSeen {
			stale := true
			for _, ts := range b {
				if now.Sub(ts) <= recallDedupTTL {
					stale = false
					break
				}
			}
			if stale {
				delete(e.recallSeen, pid)
			}
		}
	}
	bucket, ok := e.recallSeen[procID]
	if !ok {
		bucket = make(map[string]time.Time)
		e.recallSeen[procID] = bucket
	}
	bucket[key] = now
}

// --- Text & Query Helpers ---

func buildFTSQuery(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		clean := strings.TrimFunc(f, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
		})
		if clean == "" {
			continue
		}
		// Quote safely for FTS5 MATCH syntax and allow prefix match on >=3 ASCII chars.
		escaped := strings.ReplaceAll(clean, `"`, `""`)
		if !containsCJK(clean) && len(clean) >= 3 {
			parts = append(parts, `"`+escaped+`"*`)
		} else {
			parts = append(parts, `"`+escaped+`"`)
		}
	}
	return strings.Join(parts, " ")
}

func containsCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

func extractMatchSnippet(content, token string, maxRunes int) string {
	clean := compactOneLine(content, 0)
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	low := strings.ToLower(clean)
	idx := strings.Index(low, strings.ToLower(token))
	if idx < 0 {
		return string(runes[:maxRunes]) + "…"
	}
	// Convert byte offset to rune offset safely.
	runePos := len([]rune(clean[:idx]))
	start := runePos - maxRunes/3
	if start < 0 {
		start = 0
	}
	end := start + maxRunes
	if end > len(runes) {
		end = len(runes)
	}
	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	suffix := ""
	if end < len(runes) {
		suffix = "…"
	}
	return prefix + string(runes[start:end]) + suffix
}

func compactOneLine(s string, maxRunes int) string {
	flat := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if maxRunes <= 0 {
		return flat
	}
	r := []rune(flat)
	if len(r) <= maxRunes {
		return flat
	}
	return string(r[:maxRunes]) + "…"
}

func truncateTitle(s string, maxRunes int) string {
	return compactOneLine(s, maxRunes)
}

func shortID(s string) string {
	if len(s) <= 8 {
		return s
	}
	return s[:8]
}
