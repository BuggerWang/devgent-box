package store

import (
	"path/filepath"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestStoreCRUDAndEncryption(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	st, err := Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ws, err := st.CreateWorkspace(Workspace{Name: "demo", Path: "/tmp/demo", VCSKind: "git"})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}

	dbCfg, err := st.CreateDatabase(DatabaseConfig{
		WorkspaceID: ws.ID,
		Alias:       "staging-pg",
		Kind:        "postgres",
		Host:        "127.0.0.1",
		Port:        5432,
		Username:    "ro",
		Password:    "top-secret-pw",
		ReadOnly:    true,
	})
	if err != nil {
		t.Fatalf("create db: %v", err)
	}
	if dbCfg.Password != "" || !dbCfg.HasSecret {
		t.Fatalf("expected password scrubbed and HasSecret=true")
	}
	full, err := st.GetDatabaseWithSecret(dbCfg.ID)
	if err != nil || full.Password != "top-secret-pw" {
		t.Fatalf("expected decrypted secret, err=%v got=%q", err, full.Password)
	}

	// Token auth & revoke
	rec, raw, err := st.CreateToken("claude-ro", ws.ID, policy.Scopes{RepoRead: true, DBAliases: []string{"*"}, DBReadOnly: true})
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	authed, err := st.AuthenticateToken(raw)
	if err != nil || authed == nil || authed.ID != rec.ID {
		t.Fatalf("token auth failed: %v", err)
	}
	if err := st.RevokeToken(rec.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	authed2, _ := st.AuthenticateToken(raw)
	if authed2 != nil {
		t.Fatalf("expected revoked token rejected")
	}

	// Metadata cache & analytics verification
	if _, err := st.SetDBMetadataCache(dbCfg.ID, "schemas", `["public","tenant_a","tenant_b"]`); err != nil {
		t.Fatalf("set cache: %v", err)
	}
	if payload, syncedAt, ok := st.GetDBMetadataCache(dbCfg.ID, "schemas"); !ok || syncedAt == "" || payload == "" {
		t.Fatalf("expected metadata cache hit")
	}
	_, _ = st.InsertAudit(AuditLog{TokenName: "claude-ro", WorkspaceID: ws.ID, ToolName: "db_query", Target: "staging-pg/tenant_a", Status: "allow", LatencyMs: 42, PrivacySummary: "12 rows · 42ms · masked(phone)"})
	_, _ = st.InsertAudit(AuditLog{TokenName: "claude-ro", WorkspaceID: ws.ID, ToolName: "db_query", Target: "staging-pg/tenant_b", Status: "deny", LatencyMs: 5, PrivacySummary: "blocked SQL"})
	_, _ = st.InsertAudit(AuditLog{TokenName: "cursor-ro", WorkspaceID: ws.ID, ToolName: "ssh_metrics", Target: "prod-app", Status: "allow", LatencyMs: 120, PrivacySummary: "cpu 12%"})

	ana, err := st.GetAuditAnalytics(ws.ID, "24h")
	if err != nil {
		t.Fatalf("analytics failed: %v", err)
	}
	if ana.TotalCalls != 3 || ana.AllowCalls != 2 || ana.DenyCalls != 1 || ana.MaskedHits != 1 || len(ana.Buckets) != 24 {
		t.Fatalf("unexpected analytics summary: %+v", ana)
	}
	if len(ana.TopTools) < 2 || ana.TopTools[0].ToolName != "db_query" || ana.TopTools[0].Count != 2 {
		t.Fatalf("unexpected top tools: %+v", ana.TopTools)
	}
}
