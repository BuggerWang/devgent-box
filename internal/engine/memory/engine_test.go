package memory

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIncrementalSyncHybridSearchAndRecallDedup(t *testing.T) {
	tmp := t.TempDir()
	codexDir := filepath.Join(tmp, "codex", "2026", "12")
	claudeDir := filepath.Join(tmp, "claude", "proj")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	codexFile := filepath.Join(codexDir, "rollout-1.jsonl")
	codexLines := strings.Join([]string{
		`{"type":"session_meta","timestamp":"2026-12-22T01:00:00Z","payload":{"id":"codex-sess-1","cwd":"/work/devgent-box"}}`,
		`{"type":"response_item","timestamp":"2026-12-22T01:00:02Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"How should we implement ring buffer eviction for logs?"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-22T01:00:05Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Use a dual-bounded RingBuffer capped by 3000 lines and 2MiB memory."}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(codexFile, []byte(codexLines), 0o600); err != nil {
		t.Fatal(err)
	}

	claudeFile := filepath.Join(claudeDir, "cc-1.jsonl")
	claudeLines := strings.Join([]string{
		`{"type":"ai-title","sessionId":"cc-sess-1","aiTitle":"数据库查询缓存优化"}`,
		`{"type":"user","sessionId":"cc-sess-1","cwd":"/work/devgent-box","timestamp":"2026-12-22T02:00:00Z","message":{"role":"user","content":"数据库表点击后需要做 LRU 缓存避免重复查询"}}`,
		`{"type":"assistant","sessionId":"cc-sess-1","cwd":"/work/devgent-box","timestamp":"2026-12-22T02:00:04Z","message":{"role":"assistant","content":[{"type":"text","text":"已抽取共享 LRUCache，点击左侧表秒切零抖动。"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(claudeFile, []byte(claudeLines), 0o600); err != nil {
		t.Fatal(err)
	}

	eng, db, err := OpenStandalone(
		filepath.Join(tmp, "memory.db"),
		newJSONLCollector("codex", "Codex", []string{filepath.Join(tmp, "codex")}, nil, parseCodexLine),
		newJSONLCollector("claude_code", "Claude Code", []string{filepath.Join(tmp, "claude")}, nil, parseClaudeStyleLine),
	)
	if err != nil {
		t.Fatalf("OpenStandalone: %v", err)
	}
	defer db.Close()

	eng.SetWorkspaceMatcher(func(workDir string) string {
		if strings.HasPrefix(workDir, "/work/devgent-box") {
			return "ws_devgent"
		}
		return ""
	})

	// 1. Initial sync indexes both files.
	rep1, err := eng.SyncNow(context.Background())
	if err != nil {
		t.Fatalf("SyncNow 1: %v", err)
	}
	if rep1.UpdatedFiles != 2 || rep1.NewTurns != 4 {
		t.Fatalf("unexpected sync report 1: %+v", rep1)
	}

	// 2. Unchanged re-sync skips both files in O(1).
	rep2, err := eng.SyncNow(context.Background())
	if err != nil {
		t.Fatalf("SyncNow 2: %v", err)
	}
	if rep2.SkippedFiles != 2 || rep2.UpdatedFiles != 0 {
		t.Fatalf("expected 2 skipped files on unchanged sync, got %+v", rep2)
	}

	// 3. Append a new line -> incremental byte-offset sync parses only the new turn.
	f, err := os.OpenFile(codexFile, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"response_item","timestamp":"2026-12-22T01:01:00Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Great, also add GBK fallback decoding."}]}}` + "\n")
	_ = f.Close()

	rep3, err := eng.SyncNow(context.Background())
	if err != nil {
		t.Fatalf("SyncNow 3: %v", err)
	}
	if rep3.UpdatedFiles != 1 || rep3.NewTurns != 1 {
		t.Fatalf("expected 1 incremental turn, got %+v", rep3)
	}

	// 4. Hybrid search: English FTS5 + Chinese CJK substring both hit accurately.
	enHits, err := eng.SearchMessages("RingBuffer", "ws_devgent", "", 10)
	if err != nil || len(enHits) == 0 {
		t.Fatalf("expected English FTS5 hit, err=%v hits=%+v", err, enHits)
	}
	zhHits, err := eng.SearchMessages("缓存避免重复查询", "ws_devgent", "", 10)
	if err != nil || len(zhHits) == 0 {
		t.Fatalf("expected CJK hybrid hit, err=%v hits=%+v", err, zhHits)
	}

	// 5. Curated memory + supersede chain + processId recall deduplication.
	oldMem, err := eng.CreateEntry(MemoryEntry{
		WorkspaceID:   "ws_devgent",
		Kind:          "decision",
		Status:        "confirmed",
		Title:         "Old RingBuffer limit",
		Content:       "Cap at 1000 lines",
		SourceSession: enHits[0].SessionID,
		SourceMsgIdx:  enHits[0].MsgIndex,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	newMem, err := eng.CreateEntry(MemoryEntry{
		WorkspaceID:   "ws_devgent",
		Kind:          "decision",
		Status:        "confirmed",
		Title:         "RingBuffer dual limit",
		Content:       "Cap at 3000 lines and 2MiB",
		SourceSession: enHits[0].SessionID,
		SourceMsgIdx:  enHits[0].MsgIndex,
	}, oldMem.ID)
	if err != nil {
		t.Fatal(err)
	}

	r1, err := eng.Recall(RecallRequest{
		Query:       "RingBuffer",
		WorkspaceID: "ws_devgent",
		ProcessID:   "proc-alpha",
		TokenBudget: 1500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r1.Memories) != 1 || r1.Memories[0].ID != newMem.ID {
		t.Fatalf("expected only non-superseded newMem in recall, got %+v", r1.Memories)
	}
	if len(r1.Snippets) == 0 {
		t.Fatal("expected FTS5 snippets in first recall")
	}

	// Second identical recall with same processId skips already-returned items!
	r2, err := eng.Recall(RecallRequest{
		Query:       "RingBuffer",
		WorkspaceID: "ws_devgent",
		ProcessID:   "proc-alpha",
		TokenBudget: 1500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r2.Memories) != 0 || len(r2.Snippets) != 0 || r2.SkippedDuplicates == 0 {
		t.Fatalf("expected processId recall dedup to suppress duplicates, got %+v", r2)
	}

	// 6. Handoff draft generation works with provenance anchors.
	draft, err := eng.BuildHandoffDraft(enHits[0].SessionID, 0, 2, 1000)
	if err != nil {
		t.Fatalf("BuildHandoffDraft: %v", err)
	}
	if !strings.Contains(draft.Markdown, "Cross-Agent Handoff") || !strings.Contains(draft.Markdown, enHits[0].SessionID+"#") {
		t.Fatalf("unexpected handoff draft markdown: %s", draft.Markdown)
	}
}

func TestMultiDriverCollectorsCursorOpenCodeClineMarkdown(t *testing.T) {
	tmp := t.TempDir()

	// 1. Cursor read-only state.vscdb fixture
	cursorWsDir := filepath.Join(tmp, "cursor", "ws_hash_1")
	if err := os.MkdirAll(cursorWsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(cursorWsDir, "workspace.json"), []byte(`{"folder":"file:///work/demo-app"}`), 0o600)
	vscdbPath := filepath.Join(cursorWsDir, "state.vscdb")
	vscdb, err := sql.Open("sqlite", "file:"+vscdbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = vscdb.Exec(`CREATE TABLE ItemTable (key TEXT PRIMARY KEY, value TEXT);`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = vscdb.Exec(`INSERT INTO ItemTable(key, value) VALUES (?, ?)`,
		"workbench.panel.aichat.view.aichat.chatdata",
		`{"tabs":[{"tabId":"cur-tab-1","chatTitle":"Cursor Auth Refactor","bubbles":[{"type":"user","text":"Switch JWT signing to Ed25519"},{"type":"ai","text":"Updated auth middleware to Ed25519 keys."}]}]}`,
	)
	_ = vscdb.Close()
	if err != nil {
		t.Fatal(err)
	}

	// 2. Cline / Roo Code task JSON fixture
	clineTaskDir := filepath.Join(tmp, "cline", "task-101")
	_ = os.MkdirAll(clineTaskDir, 0o755)
	_ = os.WriteFile(filepath.Join(clineTaskDir, "api_conversation_history.json"), []byte(`[
		{"role":"user","content":[{"type":"text","text":"Optimize Postgres connection pooling"}]},
		{"role":"assistant","content":[{"type":"text","text":"Set MaxOpenConns=16 and ConnMaxIdleTime=2m"}]}
	]`), 0o600)

	// 3. OpenCode session/message/part fixture
	ocRoot := filepath.Join(tmp, "opencode")
	_ = os.MkdirAll(filepath.Join(ocRoot, "session", "proj1"), 0o755)
	_ = os.MkdirAll(filepath.Join(ocRoot, "message", "oc-s1"), 0o755)
	_ = os.MkdirAll(filepath.Join(ocRoot, "part", "m1"), 0o755)
	_ = os.MkdirAll(filepath.Join(ocRoot, "part", "m2"), 0o755)
	_ = os.WriteFile(filepath.Join(ocRoot, "session", "proj1", "oc-s1.json"), []byte(`{"id":"oc-s1","title":"OpenCode K8s Probe","directory":"/work/demo-app","time":{"updated":1766365200000}}`), 0o600)
	_ = os.WriteFile(filepath.Join(ocRoot, "message", "oc-s1", "m1.json"), []byte(`{"id":"m1","role":"user","time":{"created":1766365100000}}`), 0o600)
	_ = os.WriteFile(filepath.Join(ocRoot, "message", "oc-s1", "m2.json"), []byte(`{"id":"m2","role":"assistant","time":{"created":1766365150000}}`), 0o600)
	_ = os.WriteFile(filepath.Join(ocRoot, "part", "m1", "p1.json"), []byte(`{"type":"text","text":"Add readiness probe to runner"}`), 0o600)
	_ = os.WriteFile(filepath.Join(ocRoot, "part", "m2", "p1.json"), []byte(`{"type":"text","text":"Added TCP/HTTP/LogRegex probes."}`), 0o600)

	// 4. Markdown archive fixture (Trae CN / Web AI export)
	mdDir := filepath.Join(tmp, "md")
	_ = os.MkdirAll(mdDir, 0o755)
	_ = os.WriteFile(filepath.Join(mdDir, "chatgpt-pricing.md"), []byte("## User\n算一下方案二的预算\n\n## Assistant\n方案二月成本约 1200 元，支持弹性扩容。\n"), 0o600)

	eng, db, err := OpenStandalone(
		filepath.Join(tmp, "memory.db"),
		&cursorSQLiteCollector{roots: []string{filepath.Join(tmp, "cursor")}},
		&clineFamilyCollector{roots: []string{filepath.Join(tmp, "cline")}},
		&openCodeCollector{roots: []string{ocRoot}},
		&markdownArchiveCollector{roots: []string{mdDir}},
	)
	if err != nil {
		t.Fatalf("OpenStandalone: %v", err)
	}
	defer db.Close()

	rep, err := eng.SyncNow(context.Background())
	if err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	if rep.UpdatedFiles != 4 || rep.NewTurns != 8 {
		t.Fatalf("expected 4 files & 8 turns across 4 drivers, got %+v", rep)
	}

	// Verify ad-hoc web conversation import works too.
	impSess, n, err := eng.ImportConversation("chatgpt", "活动预算测算", "", "用户：按刚才方案二算成本\n助手：总计 8500 元含税。")
	if err != nil || n != 2 || impSess.ID == "" {
		t.Fatalf("ImportConversation failed: sess=%+v n=%d err=%v", impSess, n, err)
	}

	stats := eng.Stats()
	if stats.TotalSessions != 5 || len(stats.Sources) != 4 {
		t.Fatalf("unexpected multi-driver stats: %+v", stats)
	}
	for _, src := range stats.Sources {
		if !src.Detected || src.SessionCount != 1 {
			t.Fatalf("expected source %s detected with 1 session, got %+v", src.ID, src)
		}
	}

	// Verify searchable across all drivers.
	if hits, _ := eng.SearchMessages("Ed25519", "", "cursor", 5); len(hits) != 2 {
		t.Fatalf("expected 2 Cursor hits, got %+v", hits)
	}
	if hits, _ := eng.SearchMessages("MaxOpenConns", "", "cline", 5); len(hits) != 1 {
		t.Fatalf("expected Cline hit, got %+v", hits)
	}
	if hits, _ := eng.SearchMessages("LogRegex", "", "opencode", 5); len(hits) != 1 {
		t.Fatalf("expected OpenCode hit, got %+v", hits)
	}
	if hits, _ := eng.SearchMessages("8500", "", "chatgpt", 5); len(hits) != 1 {
		t.Fatalf("expected imported ChatGPT hit, got %+v", hits)
	}
}
