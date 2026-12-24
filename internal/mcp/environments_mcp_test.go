package mcp

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	"github.com/BuggerWang/devgent-box/internal/engine/envvault"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestMCPEnvironmentRoutingGuardrailsAndCompare(t *testing.T) {
	dir := t.TempDir()
	devDBPath := filepath.Join(dir, "dev.db")
	stageDBPath := filepath.Join(dir, "stage.db")

	for _, p := range []string{devDBPath, stageDBPath} {
		raw, err := sql.Open("sqlite", p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(`CREATE TABLE orders (id INTEGER PRIMARY KEY AUTOINCREMENT, env_tag TEXT NOT NULL)`); err != nil {
			_ = raw.Close()
			t.Fatal(err)
		}
		_ = raw.Close()
	}

	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ws, err := st.CreateWorkspace(store.Workspace{Name: "order-svc", Path: dir, VCSKind: "none"})
	if err != nil {
		t.Fatal(err)
	}

	devDB, err := st.CreateDatabase(store.DatabaseConfig{
		Alias:    "sqlite-dev",
		Kind:     "sqlite",
		DBName:   devDBPath,
		ReadOnly: false, // writable asset
	})
	if err != nil {
		t.Fatal(err)
	}
	stageDB, err := st.CreateDatabase(store.DatabaseConfig{
		Alias:    "sqlite-stage",
		Kind:     "sqlite",
		DBName:   stageDBPath,
		ReadOnly: false, // writable asset in global pool, locked down via environment guardrail!
	})
	if err != nil {
		t.Fatal(err)
	}

	// Seed stageDB with 3 rows directly so we can test read-only querying + MaxRows guardrail cap
	rawStage, err := sql.Open("sqlite", stageDBPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = rawStage.Exec(`INSERT INTO orders(env_tag) VALUES ('stage-1'), ('stage-2'), ('stage-3')`)
	_ = rawStage.Close()

	// Create `local` environment and mount devDB as primary-db
	localEnv, err := st.CreateEnvironment(store.Environment{
		WorkspaceID:     ws.ID,
		Slug:            "local",
		Name:            "本地开发",
		PolicyProfileID: "pol_free_dev",
		IsActive:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertEnvironmentMount(store.EnvironmentMount{
		EnvID:      localEnv.ID,
		SlotKind:   "datastore",
		SlotKey:    "primary-db",
		TargetType: "database",
		TargetID:   devDB.ID,
		IsDefault:  true,
	}); err != nil {
		t.Fatal(err)
	}

	// Clone `local` -> `stage-hybrid` using `pol_hybrid_ro_db` (DataMutate=deny, ProcessLifecycle=allow)
	stageEnv, err := st.CloneEnvironment(ws.ID, localEnv.ID, store.CloneEnvironmentParams{
		Slug:            "stage-hybrid",
		Name:            "本地进程 + 预发只读库",
		Mode:            "inherit",
		PolicyProfileID: "pol_hybrid_ro_db",
		Activate:        false,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Override primary-db in `stage-hybrid` to point to `sqlite-stage` with MaxRows=2
	if _, err := st.UpsertEnvironmentMount(store.EnvironmentMount{
		EnvID:      stageEnv.ID,
		SlotKind:   "datastore",
		SlotKey:    "primary-db",
		TargetType: "database",
		TargetID:   stageDB.ID,
		IsDefault:  true,
		PolicyOverride: policy.GuardrailSpec{
			MaxRows: 2,
		},
	}); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(st, nil, dbconn.NewManager(nil, nil), envvault.New(st), nil)
	ctx := context.Background()

	// 1. Default `local` environment allows db_execute and routes to `sqlite-dev`
	wLocal := srv.InvokePlayground(ctx, ws.ID, "db_execute", map[string]any{
		"cwd": dir,
		"sql": "INSERT INTO orders (env_tag) VALUES ('from-local')",
	})
	if !wLocal.OK {
		t.Fatalf("expected db_execute allowed in local env, got err=%s", wLocal.Error)
	}

	// 2. Explicit `env="stage-hybrid"` routes to `sqlite-stage` AND blocks db_execute via lattice guardrail (even though sqlite-stage has ReadOnly=false!)
	wStage := srv.InvokePlayground(ctx, ws.ID, "db_execute", map[string]any{
		"cwd": dir,
		"env": "stage-hybrid",
		"sql": "INSERT INTO orders (env_tag) VALUES ('should-be-blocked')",
	})
	if wStage.OK || !strings.Contains(wStage.Error, "gate=deny") {
		t.Fatalf("expected guardrail gate=deny on stage-hybrid db_execute, got ok=%v err=%q", wStage.OK, wStage.Error)
	}

	// 3. Read-only db_query on `env="stage-hybrid"` succeeds, hits `sqlite-stage`, and enforces mount MaxRows=2
	qStage := srv.InvokePlayground(ctx, ws.ID, "db_query", map[string]any{
		"cwd": dir,
		"env": "stage-hybrid",
		"sql": "SELECT id, env_tag FROM orders ORDER BY id ASC",
	})
	if !qStage.OK {
		t.Fatalf("expected db_query allowed on stage-hybrid, got err=%s", qStage.Error)
	}
	qr := qStage.Data.(dbconn.QueryResult)
	if len(qr.Rows) != 2 || qr.Rows[0][1] != "stage-1" {
		t.Fatalf("expected MaxRows=2 rows from stage-hybrid, got %#v", qr.Rows)
	}

	// 4. Switching active environment to `stage-hybrid` makes omitted `env` enforce `stage-hybrid` automatically
	if _, err := st.ActivateEnvironment(stageEnv.ID); err != nil {
		t.Fatal(err)
	}
	wActiveStage := srv.InvokePlayground(ctx, ws.ID, "db", map[string]any{
		"action": "execute",
		"cwd":    dir,
		"sql":    "DELETE FROM orders WHERE id = 1",
	})
	if wActiveStage.OK || !strings.Contains(wActiveStage.Error, "gate=deny") {
		t.Fatalf("expected active stage-hybrid to block db(action=execute), got ok=%v err=%q", wActiveStage.OK, wActiveStage.Error)
	}

	// 5. `env_compare` reports policy and mount diffs cleanly
	cmpRes := srv.InvokePlayground(ctx, ws.ID, "env_compare", map[string]any{
		"cwd":   dir,
		"env_a": "local",
		"env_b": "stage-hybrid",
	})
	if !cmpRes.OK {
		t.Fatalf("env_compare failed: %s", cmpRes.Error)
	}
	cmp := cmpRes.Data.(*store.EnvironmentComparison)
	if len(cmp.PolicyDiffs) == 0 || len(cmp.MountDiffs) == 0 {
		t.Fatalf("expected policy & mount diffs in env_compare, got %+v", cmp)
	}
}
