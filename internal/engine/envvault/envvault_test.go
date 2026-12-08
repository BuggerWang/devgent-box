package envvault

import (
	"path/filepath"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestParseAndDiffAndSchema(t *testing.T) {
	dir := t.TempDir()
	v, _ := vault.Open(dir, "")
	st, _ := store.Open(filepath.Join(dir, "hub.db"), v)
	defer st.Close()
	ws, _ := st.CreateWorkspace(store.Workspace{Name: "app", Path: dir})
	svc := New(st)

	n, err := svc.ImportDotEnv(ws.ID, "dev", `
# Service port
APP_PORT=8080
# Main DB
DATABASE_URL=postgres://user:pass@localhost/db
EXPORT_BATCH=2000
`)
	if err != nil || n != 3 {
		t.Fatalf("import dev failed: n=%d err=%v", n, err)
	}
	_, _ = svc.ImportDotEnv(ws.ID, "staging", "APP_PORT=8080\nDATABASE_URL=postgres://ro:secret@10.0.0.2/db\n")

	schema, err := svc.Schema(ws.ID, "dev")
	if err != nil || len(schema) != 3 {
		t.Fatalf("schema failed: %v", err)
	}
	var dbItem SchemaItem
	for _, it := range schema {
		if it.Key == "DATABASE_URL" {
			dbItem = it
		}
	}
	if !dbItem.IsSecret || dbItem.Status != "SET" {
		t.Fatalf("expected DATABASE_URL marked secret & SET, got %+v", dbItem)
	}

	diff, err := svc.Diff(ws.ID, "dev", "staging")
	if err != nil {
		t.Fatalf("diff failed: %v", err)
	}
	foundMissing := false
	for _, d := range diff {
		if d.Key == "EXPORT_BATCH" && d.Status == "missing_in_b" {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("expected EXPORT_BATCH missing_in_b, got %+v", diff)
	}
}
