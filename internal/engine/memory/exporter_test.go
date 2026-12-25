package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openExporterTestEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	eng, db, err := OpenStandalone(filepath.Join(t.TempDir(), "mem.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	now := time.Now().UTC().Format(time.RFC3339)
	workDir := "/home/dev/project/devgent-box"
	sid := "ses_test_agy_001"
	extID := "c3c94b30-8ca5-4bd9-a226-51e19171833e"
	if _, err := db.Exec(`
		INSERT INTO memory_sessions(id, client, external_id, workspace_id, work_dir, title, msg_count, starred, updated_at)
		VALUES(?, 'antigravity', ?, 'ws_1', ?, 'Architecture & MCP tuning', 4, 0, ?)
	`, sid, extID, workDir, now); err != nil {
		t.Fatal(err)
	}
	msgs := []struct {
		role string
		text string
	}{
		{"user", "Help me optimize Devgent Box MCP prompts for Codex and Claude Code."},
		{"assistant", "We should compile initialize.instructions dynamically by exposure mode and ready assets."},
		{"user", "Also support exporting sessions directly into Codex and Claude Code history."},
		{"assistant", "Implemented SessionExporter strategy for both Codex and Claude Code JSONL formats."},
	}
	for i, m := range msgs {
		if _, err := db.Exec(`
			INSERT INTO memory_messages(session_id, msg_index, role, content, ts)
			VALUES(?, ?, ?, ?, ?)
		`, sid, i, m.role, m.text, now); err != nil {
			t.Fatal(err)
		}
	}
	return eng, sid
}

func TestResolveSessionRef_AndBuildResumeBrief(t *testing.T) {
	eng, sid := openExporterTestEngine(t)

	// 1. Resolve via codex:// URI prefix / UUID prefix
	for _, ref := range []string{
		sid,
		"c3c94b30-8ca5-4bd9-a226-51e19171833e",
		"conversation://c3c94b30-8ca5-4bd9-a226-51e19171833e",
		"c3c94b30",
	} {
		sess, err := eng.ResolveSessionRef(ref, "", "", "")
		if err != nil || sess == nil || sess.ID != sid {
			t.Fatalf("ResolveSessionRef(%q) failed: sess=%+v err=%v", ref, sess, err)
		}
	}

	// 2. Auto-resolve latest session by workDir when ref is empty
	brief, err := eng.BuildResumeBrief("", "", "/home/dev/project/devgent-box", "", 1200)
	if err != nil {
		t.Fatalf("BuildResumeBrief failed: %v", err)
	}
	if brief.SessionID != sid || len(brief.RecentTurns) != 4 {
		t.Fatalf("unexpected resume brief: id=%s turns=%d", brief.SessionID, len(brief.RecentTurns))
	}
	if !strings.Contains(brief.ResumeMarkdown, "Cross-Agent Resume") {
		t.Fatalf("expected resume markdown header, got: %s", brief.ResumeMarkdown)
	}
}

func TestExportSessionToCodexAndClaudeCode(t *testing.T) {
	eng, sid := openExporterTestEngine(t)
	fakeHome := t.TempDir()

	// 1. Export to Codex
	cdx, err := eng.ExportSessionToAgentWithHome(fakeHome, ExportRequest{
		SessionID: sid,
		Target:    "codex",
		WorkDir:   "/home/dev/project/devgent-box",
	})
	if err != nil {
		t.Fatalf("Codex export failed: %v", err)
	}
	if !strings.Contains(cdx.FilePath, filepath.Join(".codex", "sessions")) || !strings.HasSuffix(cdx.FilePath, ".jsonl") {
		t.Fatalf("unexpected Codex path: %s", cdx.FilePath)
	}
	if !strings.Contains(cdx.ResumeCommand, "codex resume "+cdx.SessionID) {
		t.Fatalf("unexpected Codex resume command: %s", cdx.ResumeCommand)
	}
	rawCdx, err := os.ReadFile(cdx.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	linesCdx := strings.Split(strings.TrimSpace(string(rawCdx)), "\n")
	if len(linesCdx) < 5 {
		t.Fatalf("expected session_meta + messages in Codex JSONL, got %d lines", len(linesCdx))
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(linesCdx[0]), &meta); err != nil || meta["type"] != "session_meta" {
		t.Fatalf("invalid Codex session_meta line: %s err=%v", linesCdx[0], err)
	}

	// 2. Export to Claude Code
	cc, err := eng.ExportSessionToAgentWithHome(fakeHome, ExportRequest{
		SessionID: sid,
		Target:    "claude_code",
		WorkDir:   "/home/dev/project/devgent-box",
	})
	if err != nil {
		t.Fatalf("Claude Code export failed: %v", err)
	}
	if !strings.Contains(cc.FilePath, filepath.Join(".claude", "projects", "-home-dev-project-devgent-box")) {
		t.Fatalf("unexpected Claude Code path: %s", cc.FilePath)
	}
	if !strings.Contains(cc.ResumeCommand, "claude --resume "+cc.SessionID) {
		t.Fatalf("unexpected Claude Code resume command: %s", cc.ResumeCommand)
	}
	rawCC, err := os.ReadFile(cc.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	linesCC := strings.Split(strings.TrimSpace(string(rawCC)), "\n")
	if len(linesCC) < 4 {
		t.Fatalf("expected user/assistant messages in Claude JSONL, got %d lines", len(linesCC))
	}
	var firstCC, secondCC map[string]any
	if err := json.Unmarshal([]byte(linesCC[0]), &firstCC); err != nil || firstCC["parentUuid"] != nil {
		t.Fatalf("first Claude record should have parentUuid=null: %s", linesCC[0])
	}
	if err := json.Unmarshal([]byte(linesCC[1]), &secondCC); err != nil || secondCC["parentUuid"] != firstCC["uuid"] {
		t.Fatalf("second Claude record should chain parentUuid to first uuid: %s", linesCC[1])
	}
}
