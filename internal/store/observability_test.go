package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestToolObservabilityHeatmapsAndDrilldown(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ws, err := st.CreateWorkspace(Workspace{Name: "obs-demo", Path: dir, VCSKind: "none"})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	samples := []AuditLog{
		{
			Timestamp:     now.Add(-2 * time.Hour).Format(time.RFC3339),
			TokenName:     "auto-claude",
			ClientName:    "Claude Code",
			WorkspaceID:   ws.ID,
			ToolName:      "db_query",
			Target:        "pg-main",
			Status:        "allow",
			LatencyMs:     85,
			ResponseBytes: 12000,
			EstTokens:     3000,
			SavedTokens:   1500,
		},
		{
			Timestamp:     now.Add(-1 * time.Hour).Format(time.RFC3339),
			TokenName:     "auto-claude",
			ClientName:    "Claude Code",
			WorkspaceID:   ws.ID,
			ToolName:      "code_search",
			Target:        "obs-demo",
			Status:        "allow",
			LatencyMs:     12,
			ResponseBytes: 800,
			EstTokens:     200,
			SavedTokens:   0,
		},
		{
			Timestamp:     now.Add(-30 * time.Minute).Format(time.RFC3339),
			TokenName:     "auto-cursor",
			ClientName:    "Cursor",
			WorkspaceID:   ws.ID,
			ToolName:      "ext_figma__get_design_context",
			Target:        "figma/get_design_context",
			Status:        "allow",
			LatencyMs:     1400,
			ResponseBytes: 20000,
			EstTokens:     5000,
			SavedTokens:   2000,
		},
		{
			Timestamp:     now.Add(-10 * time.Minute).Format(time.RFC3339),
			TokenName:     "auto-cursor",
			ClientName:    "Cursor",
			WorkspaceID:   ws.ID,
			ToolName:      "db_query",
			Target:        "pg-main",
			Status:        "deny",
			LatencyMs:     4,
			ResponseBytes: 80,
			EstTokens:     20,
			SavedTokens:   0,
		},
	}
	for _, s := range samples {
		if _, err := st.InsertAudit(s); err != nil {
			t.Fatal(err)
		}
	}

	rep, err := st.GetToolObservability(ws.ID, "24h")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.TotalCalls != 4 || rep.Summary.TotalTokens != 8220 || rep.Summary.TotalSavedTokens != 3500 {
		t.Fatalf("unexpected summary: %+v", rep.Summary)
	}
	if len(rep.Calendar84d) < 78 || len(rep.Calendar84d) > 84 {
		t.Fatalf("unexpected calendar length: %d", len(rep.Calendar84d))
	}
	if len(rep.MatrixTime.Columns) != 24 || len(rep.MatrixTime.Rows) != 3 {
		t.Fatalf("unexpected time matrix shape: cols=%d rows=%d", len(rep.MatrixTime.Columns), len(rep.MatrixTime.Rows))
	}
	if len(rep.MatrixAgent.Rows) != 2 || len(rep.MatrixAgent.Columns) != 3 {
		t.Fatalf("unexpected agent matrix shape: rows=%d cols=%d", len(rep.MatrixAgent.Rows), len(rep.MatrixAgent.Columns))
	}
	if len(rep.Tools) != 3 || rep.Tools[0].ToolName != "ext_figma__get_design_context" || rep.Tools[0].Source != "upstream" {
		t.Fatalf("expected figma upstream tool ranked #1 by tokens, got %+v", rep.Tools)
	}
	if len(rep.Sources) != 3 {
		t.Fatalf("expected 3 source groups, got %+v", rep.Sources)
	}

	// Verify filtered drill-down by tool & client & today's local date
	todayLocal := time.Now().Local().Format("2006-01-02")
	filtered, err := st.ListAuditsFiltered(ws.ID, "db_query", "Cursor", todayLocal, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].Status != "deny" {
		t.Fatalf("expected 1 filtered deny audit for Cursor db_query today, got %+v", filtered)
	}
}

func TestAutoTokenDeduplicationAndRotation(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ws, err := st.CreateWorkspace(Workspace{Name: "tok-demo", Path: dir, VCSKind: "none"})
	if err != nil {
		t.Fatal(err)
	}

	t1, _, err := st.CreateToken("auto-antigravity", ws.ID, policy.Scopes{RepoRead: true})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	t2, _, err := st.CreateToken("auto-antigravity", ws.ID, policy.Scopes{RepoRead: true})
	if err != nil {
		t.Fatal(err)
	}
	// Manual token with same name prefix NOT starting with auto- must stay untouched
	if _, _, err := st.CreateToken("manual-dev", ws.ID, policy.Scopes{RepoRead: true}); err != nil {
		t.Fatal(err)
	}

	removed, err := st.DeduplicateAutoTokens()
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("expected 1 duplicate auto token removed, got %d", removed)
	}
	list, err := st.ListTokens(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 remaining tokens (newest auto + manual), got %d", len(list))
	}
	for _, tk := range list {
		if tk.ID == t1.ID {
			t.Fatalf("stale auto token %s should have been removed", t1.ID)
		}
	}
	// Rotating / unlinking removes exact name cleanly
	if err := st.DeleteTokensByNameExcept("auto-antigravity", ""); err != nil {
		t.Fatal(err)
	}
	list2, _ := st.ListTokens(ws.ID)
	if len(list2) != 1 || list2[0].Name != "manual-dev" || list2[0].ID == t2.ID {
		t.Fatalf("expected only manual-dev left after unlink cleanup, got %+v", list2)
	}
}

func TestAuditPayloadPreviewAndTieredCompaction(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	oldTS := time.Now().UTC().AddDate(0, 0, -40).Format(time.RFC3339)
	recentTS := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)

	if _, err := st.InsertAudit(AuditLog{
		Timestamp:       oldTS,
		TokenName:       "auto-ag",
		ClientName:      "antigravity",
		WorkspaceID:     "ws_1",
		ToolName:        "db_query",
		Target:          "pg-dev",
		Status:          "allow",
		LatencyMs:       45,
		EstTokens:       500,
		PrivacySummary:  "old query",
		ArgsPreview:     `{"sql":"SELECT 1"}`,
		ResponsePreview: `{"rows":[[1]]}`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertAudit(AuditLog{
		Timestamp:       recentTS,
		TokenName:       "auto-ag",
		ClientName:      "antigravity",
		WorkspaceID:     "ws_1",
		ToolName:        "db_query",
		Target:          "pg-dev",
		Status:          "allow",
		LatencyMs:       30,
		EstTokens:       300,
		PrivacySummary:  "recent query",
		ArgsPreview:     `{"sql":"SELECT 2"}`,
		ResponsePreview: `{"rows":[[2]]}`,
	}); err != nil {
		t.Fatal(err)
	}

	before, err := st.GetAuditStorageStats()
	if err != nil {
		t.Fatal(err)
	}
	if before.TotalRows != 2 || before.RowsWithPayload != 2 || before.PayloadBytes <= 0 {
		t.Fatalf("unexpected storage stats before compact: %+v", before)
	}

	// Clear payloads older than 14 days while preserving metadata rows
	cleared, freed, err := st.CompactAuditPayloads(14, true)
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 1 || freed <= 0 {
		t.Fatalf("expected 1 cleared row & positive freed bytes, got cleared=%d freed=%d", cleared, freed)
	}

	after, err := st.GetAuditStorageStats()
	if err != nil {
		t.Fatal(err)
	}
	if after.TotalRows != 2 || after.RowsWithPayload != 1 {
		t.Fatalf("expected 2 metadata rows preserved and 1 recent payload remaining, got %+v", after)
	}
}
