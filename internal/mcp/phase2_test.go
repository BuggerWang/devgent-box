package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	"github.com/BuggerWang/devgent-box/internal/engine/codegraph"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func openPhase2TestServer(t *testing.T) (*Server, *store.Store, store.Workspace) {
	t.Helper()
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(store.Workspace{
		Name:    "demo-app",
		Path:    dir,
		VCSKind: "none",
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(st, nil, nil, nil, nil)
	return srv, st, ws
}

func TestPayloadFoldingAndResultSlice(t *testing.T) {
	srv, _, ws := openPhase2TestServer(t)

	// Build a ~16KB synthetic payload
	var sb strings.Builder
	for i := 1; i <= 300; i++ {
		if i == 188 {
			sb.WriteString("line 188: ERROR timeout connecting to huu-edu database\n")
		} else {
			sb.WriteString("line info payload padding 0123456789abcdef0123456789abcdef0123456789\n")
		}
	}
	raw := []byte(sb.String())

	finalText, folded, chunkID, saved := srv.maybeFoldPayload(playgroundToken(ws.ID), "docker_logs", "app-api", raw)
	if chunkID == "" || folded == nil || saved <= 0 {
		t.Fatalf("expected folding to trigger: chunkID=%q saved=%d", chunkID, saved)
	}
	if len(finalText) >= len(raw) {
		t.Fatalf("expected folded payload to be smaller than raw (%d >= %d)", len(finalText), len(raw))
	}

	// Slice with grep via Playground
	res := srv.InvokePlayground(context.Background(), ws.ID, "result_slice", map[string]any{
		"chunk_id": chunkID,
		"grep":     "huu-edu",
	})
	if !res.OK {
		t.Fatalf("result_slice failed: %s", res.Error)
	}
	m, ok := res.Data.(map[string]any)
	if !ok || m["matched_lines"].(int) != 1 {
		t.Fatalf("expected 1 matched line, got %#v", res.Data)
	}
	if !strings.Contains(m["content"].(string), "L188:") {
		t.Fatalf("expected L188 match, got %q", m["content"])
	}
}

func TestProjectHandoffLifecycleAndContextInjection(t *testing.T) {
	srv, _, ws := openPhase2TestServer(t)
	ctx := context.Background()

	// 1. Save a handoff note
	saveRes := srv.InvokePlayground(ctx, ws.ID, "project_handoff", map[string]any{
		"action":  "save",
		"title":   "Investigate huu-edu prompt latency",
		"summary": "Found missing index on application.name; next: verify query plan on dev DB.",
	})
	if !saveRes.OK {
		t.Fatalf("save handoff failed: %s", saveRes.Error)
	}
	saved, ok := saveRes.Data.(store.ProjectHandoff)
	if !ok || saved.ID == "" {
		t.Fatalf("unexpected saved handoff: %#v", saveRes.Data)
	}

	// 2. Verify project_context injects active_handoffs automatically
	pcRes := srv.InvokePlayground(ctx, ws.ID, "project_context", map[string]any{})
	if !pcRes.OK {
		t.Fatalf("project_context failed: %s", pcRes.Error)
	}
	pcMap := pcRes.Data.(map[string]any)
	active, _ := pcMap["active_handoffs"].([]map[string]any)
	if len(active) != 1 || active[0]["title"] != "Investigate huu-edu prompt latency" {
		t.Fatalf("expected active_handoffs in project_context, got %#v", pcMap["active_handoffs"])
	}

	// 3. Resolve handoff -> should disappear from active_handoffs
	resRes := srv.InvokePlayground(ctx, ws.ID, "project_handoff", map[string]any{
		"action": "resolve",
		"id":     saved.ID,
	})
	if !resRes.OK {
		t.Fatalf("resolve handoff failed: %s", resRes.Error)
	}
	pcRes2 := srv.InvokePlayground(ctx, ws.ID, "project_context", map[string]any{})
	active2, _ := pcRes2.Data.(map[string]any)["active_handoffs"].([]map[string]any)
	if len(active2) != 0 {
		t.Fatalf("expected 0 active_handoffs after resolve, got %d", len(active2))
	}
}

func TestCodeGraphAndProjectPlanTools(t *testing.T) {
	srv, st, ws := openPhase2TestServer(t)
	cg, err := codegraph.NewEngine(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	srv.SetCodeGraphEngine(cg)

	// Write a tiny sample file into ws.Path
	if err := os.MkdirAll(filepath.Join(ws.Path, "internal/billing"), 0o755); err != nil {
		t.Fatal(err)
	}
	sampleGo := `package billing

func CalculateInvoiceTotal(amount int) int {
	return amount * 100
}
`
	if err := os.WriteFile(filepath.Join(ws.Path, "internal/billing/calc.go"), []byte(sampleGo), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Test code_search (auto-indexes workspace)
	searchRes := srv.InvokePlayground(ctx, ws.ID, "code_search", map[string]any{
		"query": "CalculateInvoiceTotal",
	})
	if !searchRes.OK {
		t.Fatalf("code_search failed: %s", searchRes.Error)
	}
	sr, ok := searchRes.Data.(codegraph.SearchResult)
	if !ok || len(sr.Hits) == 0 || sr.Hits[0].Path != "internal/billing/calc.go" {
		t.Fatalf("unexpected code_search hits: %#v", searchRes.Data)
	}

	// 2. Test code_graph overview & file detail
	graphRes := srv.InvokePlayground(ctx, ws.ID, "code_graph", map[string]any{
		"path": "internal/billing/calc.go",
	})
	if !graphRes.OK {
		t.Fatalf("code_graph failed: %s", graphRes.Error)
	}
	detail, ok := graphRes.Data.(*codegraph.FileDetail)
	if !ok || detail == nil || detail.Path != "internal/billing/calc.go" || len(detail.Symbols) == 0 {
		t.Fatalf("unexpected code_graph detail: %#v", graphRes.Data)
	}

	// 3. Test project_plan save -> project_context injection -> update_step -> completed
	planSave := srv.InvokePlayground(ctx, ws.ID, "project_plan", map[string]any{
		"action":       "save",
		"title":        "Invoice Tax Support",
		"goal":         "Add VAT calculation to billing engine",
		"status":       "in_progress",
		"target_files": []any{"internal/billing/calc.go"},
		"steps": []any{
			map[string]any{"id": "s1", "title": "Update CalculateInvoiceTotal", "status": "pending"},
			map[string]any{"id": "s2", "title": "Add unit tests", "status": "pending"},
		},
	})
	if !planSave.OK {
		t.Fatalf("project_plan save failed: %s", planSave.Error)
	}
	savedPlan, ok := planSave.Data.(store.ProjectPlan)
	if !ok || savedPlan.ID == "" || len(savedPlan.Steps) != 2 {
		t.Fatalf("unexpected saved plan: %#v", planSave.Data)
	}

	pcRes := srv.InvokePlayground(ctx, ws.ID, "project_context", map[string]any{})
	if !pcRes.OK {
		t.Fatalf("project_context failed: %s", pcRes.Error)
	}
	pcMap := pcRes.Data.(map[string]any)
	plans, _ := pcMap["active_plans"].([]map[string]any)
	if len(plans) != 1 || plans[0]["title"] != "Invoice Tax Support" {
		t.Fatalf("expected active_plans in project_context, got %#v", pcMap["active_plans"])
	}

	upd1 := srv.InvokePlayground(ctx, ws.ID, "project_plan", map[string]any{
		"action":  "update_step",
		"id":      savedPlan.ID,
		"step_id": "s1",
		"status":  "done",
		"note":    "done in calc.go",
	})
	if !upd1.OK {
		t.Fatalf("update_step s1 failed: %s", upd1.Error)
	}
	upd2 := srv.InvokePlayground(ctx, ws.ID, "project_plan", map[string]any{
		"action":  "update_step",
		"id":      savedPlan.ID,
		"step_id": "s2",
		"status":  "done",
	})
	if !upd2.OK {
		t.Fatalf("update_step s2 failed: %s", upd2.Error)
	}
	donePlan, ok := upd2.Data.(*store.ProjectPlan)
	if !ok || donePlan == nil || donePlan.Status != "completed" {
		t.Fatalf("expected auto-completed plan after all steps done, got %#v", upd2.Data)
	}
}

func TestExposureModesAssetPruningAndRouter(t *testing.T) {
	srv, st, ws := openPhase2TestServer(t)
	fullScopes := policy.Scopes{
		RepoRead:       true,
		DBAliases:      []string{"*"},
		DBReadOnly:     true,
		RedisAliases:   []string{"*"},
		SearchAliases:  []string{"*"},
		SearchReadOnly: true,
		SSHAliases:     []string{"*"},
		SSHReadOnly:    true,
		DockerRead:     true,
		EnvSchema:      true,
	}

	// 1. Default adaptive mode on empty asset pool prunes DB, Redis, Search, SSH, Docker, Services, Env
	sumAdaptive := srv.ExposureSummary(fullScopes, "")
	if sumAdaptive.Mode != "adaptive" {
		t.Fatalf("expected default mode adaptive, got %q", sumAdaptive.Mode)
	}
	if sumAdaptive.PrunedCount < 15 {
		t.Fatalf("expected >=15 tools pruned when no external assets configured, got %d (exposed=%d total=%d)",
			sumAdaptive.PrunedCount, sumAdaptive.ExposedCount, sumAdaptive.TotalAvailable)
	}
	if sumAdaptive.SavedSchemaTokens <= 0 {
		t.Fatalf("expected positive saved schema tokens in adaptive mode, got %d", sumAdaptive.SavedSchemaTokens)
	}

	// 2. Adding a read-only Postgres DB exposes the 5 read-only SQL tools (db_execute stays hidden)
	pgDB, err := st.CreateDatabase(store.DatabaseConfig{
		Alias:    "pg-dev",
		Kind:     "postgres",
		Host:     "127.0.0.1",
		Port:     5432,
		ReadOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sumWithDB := srv.ExposureSummary(fullScopes, "")
	if sumWithDB.ExposedCount != sumAdaptive.ExposedCount+5 {
		t.Fatalf("expected +5 read-only SQL tools after adding read-only Postgres, got %d -> %d", sumAdaptive.ExposedCount, sumWithDB.ExposedCount)
	}
	// Enabling allow_write (ReadOnly=false) dynamically exposes db_execute (+6 total)
	pgDB.ReadOnly = false
	if _, err := st.UpdateDatabase(pgDB); err != nil {
		t.Fatal(err)
	}
	sumWithWritableDB := srv.ExposureSummary(fullScopes, "")
	if sumWithWritableDB.ExposedCount != sumAdaptive.ExposedCount+6 {
		t.Fatalf("expected +6 SQL tools (including db_execute) after enabling write toggle, got %d -> %d", sumAdaptive.ExposedCount, sumWithWritableDB.ExposedCount)
	}

	// 3. Switch to Ultra-Lean Router mode -> constant 5 tools + hub_search_tools / hub_call_tool work
	if _, err := st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: "router"}); err != nil {
		t.Fatal(err)
	}
	sumRouter := srv.ExposureSummary(fullScopes, "")
	if sumRouter.ExposedCount != 5 {
		t.Fatalf("expected exactly 5 exposed tools in router mode, got %d (%v)", sumRouter.ExposedCount, sumRouter.ExposedTools)
	}
	if sumRouter.EstSchemaTokens >= sumRouter.FullSchemaTokens/2 {
		t.Fatalf("expected router mode to cut schema tokens >50%%: router=%d full=%d", sumRouter.EstSchemaTokens, sumRouter.FullSchemaTokens)
	}
	instr := srv.BuildInitializeInstructions(fullScopes, "")
	if !strings.Contains(instr, "hub_search_tools") || !strings.Contains(instr, "hub_call_tool") {
		t.Fatalf("expected router instructions to mention hub_search_tools & hub_call_tool, got: %s", instr)
	}

	// Invoke hub_search_tools & hub_call_tool via Playground
	ctx := context.Background()
	searchRes := srv.InvokePlayground(ctx, ws.ID, "hub_search_tools", map[string]any{"query": "plan"})
	if !searchRes.OK {
		t.Fatalf("hub_search_tools failed: %s", searchRes.Error)
	}
	callRes := srv.InvokePlayground(ctx, ws.ID, "hub_call_tool", map[string]any{
		"tool":      "project_plan",
		"arguments": map[string]any{"action": "list"},
	})
	if !callRes.OK {
		t.Fatalf("hub_call_tool(project_plan) failed: %s", callRes.Error)
	}

	// Verify hub_search_tools excludes already-direct router tools like project_context
	dbSearch := srv.InvokePlayground(ctx, ws.ID, "hub_search_tools", map[string]any{"query": "db"})
	if !dbSearch.OK {
		t.Fatalf("hub_search_tools(db) failed: %s", dbSearch.Error)
	}
	dbTools := dbSearch.Data.(map[string]any)["tools"].([]map[string]any)
	for _, item := range dbTools {
		if item["name"] == "project_context" {
			t.Fatalf("hub_search_tools should not return already-direct project_context")
		}
	}
}

func TestPublicPoolVsStrictWorkspaceCWDMatching(t *testing.T) {
	srv, st, ws := openPhase2TestServer(t)
	cg, err := codegraph.NewEngine(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	srv.SetCodeGraphEngine(cg)

	// Add a global DB to the public pool
	if _, err := st.CreateDatabase(store.DatabaseConfig{
		Alias: "shared-pg",
		Kind:  "postgres",
		Host:  "127.0.0.1",
		Port:  5432,
	}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	unregisteredDir := t.TempDir()

	// 1. project_context with unregistered cwd returns global_only + global_resources (does NOT leak unrelated project)
	pcUnreg := srv.InvokePlayground(ctx, ws.ID, "project_context", map[string]any{"cwd": unregisteredDir})
	if !pcUnreg.OK {
		t.Fatalf("project_context(unregistered) failed: %s", pcUnreg.Error)
	}
	m := pcUnreg.Data.(map[string]any)
	if m["scope"] != "global_only" || m["cwd_matched"] != false {
		t.Fatalf("expected scope=global_only & cwd_matched=false, got %#v", m)
	}
	glob := m["global_resources"].(map[string]any)
	dbs := glob["databases"].([]map[string]any)
	if len(dbs) != 1 || dbs[0]["alias"] != "shared-pg" {
		t.Fatalf("expected global_resources.databases to contain shared-pg, got %#v", dbs)
	}

	// 2. Project-scoped tool (code_search) with unregistered cwd refuses silent cross-project fallback
	csUnreg := srv.InvokePlayground(ctx, ws.ID, "code_search", map[string]any{
		"cwd":   unregisteredDir,
		"query": "anything",
	})
	if csUnreg.OK || !strings.Contains(csUnreg.Error, "not registered as a Devgent Box project workspace") {
		t.Fatalf("expected clear unregistered workspace error, got ok=%v err=%q", csUnreg.OK, csUnreg.Error)
	}

	// 3. Registered subdirectory auto-matches workspace!
	subDir := filepath.Join(ws.Path, "nested/subpkg")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pcMatch := srv.InvokePlayground(ctx, ws.ID, "project_context", map[string]any{"cwd": subDir})
	if !pcMatch.OK {
		t.Fatalf("project_context(subDir) failed: %s", pcMatch.Error)
	}
	mm := pcMatch.Data.(map[string]any)
	if mm["scope"] != "project" || mm["cwd_matched"] != true {
		t.Fatalf("expected scope=project & cwd_matched=true for registered subdir, got %#v", mm)
	}
}

func TestDBWriteToggleAndSQLiteExecute(t *testing.T) {
	// 1. SQL Write Policy Guardrails
	allowCases := []string{
		"INSERT INTO items (name) VALUES ('alpha')",
		"UPDATE items SET name = 'beta' WHERE id = 1",
		"DELETE FROM items WHERE id = 1",
		"CREATE TABLE IF NOT EXISTS notes (id INTEGER PRIMARY KEY, body TEXT)",
	}
	for _, q := range allowCases {
		if _, err := policy.ValidateWriteSQL(q); err != nil {
			t.Fatalf("ValidateWriteSQL should allow %q, got error: %v", q, err)
		}
	}
	denyCases := []string{
		"UPDATE items SET name = 'oops'",
		"DELETE FROM items",
		"DROP DATABASE prod",
		"TRUNCATE TABLE items",
		"INSERT INTO items VALUES (1); DELETE FROM items WHERE id = 1",
		"SELECT * FROM items",
	}
	for _, q := range denyCases {
		if _, err := policy.ValidateWriteSQL(q); err == nil {
			t.Fatalf("ValidateWriteSQL should block %q, but allowed it", q)
		}
	}

	// 2. End-to-end SQLite db_execute toggle enforcement
	dir := t.TempDir()
	sqlitePath := filepath.Join(dir, "app.db")
	rawDB, err := sql.Open("sqlite", sqlitePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	_ = rawDB.Close()

	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(store.Workspace{Name: "sql-app", Path: dir, VCSKind: "none"})
	if err != nil {
		t.Fatal(err)
	}
	dbMgr := dbconn.NewManager(nil, nil)
	srv := NewServer(st, nil, dbMgr, nil, nil)

	dbCfg, err := st.CreateDatabase(store.DatabaseConfig{
		Alias:    "local-sqlite",
		Kind:     "sqlite",
		DBName:   sqlitePath,
		ReadOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	// While ReadOnly=true, db_execute must refuse writes
	denied := srv.InvokePlayground(ctx, ws.ID, "db_execute", map[string]any{
		"alias": "local-sqlite",
		"sql":   "INSERT INTO items (name) VALUES ('blocked')",
	})
	if denied.OK || !strings.Contains(denied.Error, "read-only") {
		t.Fatalf("expected read-only denial when ReadOnly=true, got ok=%v err=%q", denied.OK, denied.Error)
	}

	// Flip ReadOnly=false (enable write toggle) -> INSERT & UPDATE succeed
	dbCfg.ReadOnly = false
	if _, err := st.UpdateDatabase(dbCfg); err != nil {
		t.Fatal(err)
	}
	ins := srv.InvokePlayground(ctx, ws.ID, "db_execute", map[string]any{
		"alias": "local-sqlite",
		"sql":   "INSERT INTO items (name) VALUES ('hello-devgent')",
	})
	if !ins.OK {
		t.Fatalf("db_execute INSERT failed after enabling write: %s", ins.Error)
	}

	// Test domain-aggregator `db` tool routing for both execute and query
	upd := srv.InvokePlayground(ctx, ws.ID, "db", map[string]any{
		"action": "execute",
		"alias":  "local-sqlite",
		"sql":    "UPDATE items SET name = 'updated-via-domain' WHERE id = 1",
	})
	if !upd.OK {
		t.Fatalf("db(action=execute) failed: %s", upd.Error)
	}
	qry := srv.InvokePlayground(ctx, ws.ID, "db", map[string]any{
		"action": "query",
		"alias":  "local-sqlite",
		"sql":    "SELECT id, name FROM items",
	})
	if !qry.OK {
		t.Fatalf("db(action=query) failed: %s", qry.Error)
	}
	qr := qry.Data.(dbconn.QueryResult)
	if len(qr.Rows) != 1 || qr.Rows[0][1] != "updated-via-domain" {
		t.Fatalf("unexpected query result after write: %#v", qr.Rows)
	}

	// 3. Atomic multi-statement transaction: commit all-or-nothing
	txOK := srv.InvokePlayground(ctx, ws.ID, "db", map[string]any{
		"action": "execute",
		"alias":  "local-sqlite",
		"statements": []any{
			"INSERT INTO items (name) VALUES ('tx-step-1')",
			"INSERT INTO items (name) VALUES ('tx-step-2')",
			"UPDATE items SET name = 'tx-step-2-updated' WHERE name = 'tx-step-2'",
		},
	})
	if !txOK.OK {
		t.Fatalf("atomic batch transaction failed: %s", txOK.Error)
	}
	txRes := txOK.Data.(dbconn.ExecResult)
	if !txRes.Committed || txRes.RowsAffected != 3 || len(txRes.Statements) != 3 {
		t.Fatalf("unexpected batch exec result: %+v", txRes)
	}

	// 4. Atomic multi-statement rollback: step 2 violates NOT NULL -> step 1 must roll back
	txFail := srv.InvokePlayground(ctx, ws.ID, "db_execute", map[string]any{
		"alias": "local-sqlite",
		"statements": []string{
			"INSERT INTO items (name) VALUES ('must-be-rolled-back')",
			"INSERT INTO items (name) VALUES (NULL)",
		},
	})
	if txFail.OK || !strings.Contains(txFail.Error, "rolled back") {
		t.Fatalf("expected rollback error on failing batch tx, got ok=%v err=%q", txFail.OK, txFail.Error)
	}
	checkRollback := srv.InvokePlayground(ctx, ws.ID, "db", map[string]any{
		"action": "query",
		"alias":  "local-sqlite",
		"sql":    "SELECT name FROM items WHERE name = 'must-be-rolled-back'",
	})
	if !checkRollback.OK {
		t.Fatalf("rollback check query failed: %s", checkRollback.Error)
	}
	if len(checkRollback.Data.(dbconn.QueryResult).Rows) != 0 {
		t.Fatalf("expected rolled-back row to be absent, got %#v", checkRollback.Data.(dbconn.QueryResult).Rows)
	}

	// 5. Policy guardrail blocks entire batch before execution if any statement is unsafe
	txUnsafe := srv.InvokePlayground(ctx, ws.ID, "db_execute", map[string]any{
		"alias": "local-sqlite",
		"statements": []string{
			"INSERT INTO items (name) VALUES ('should-never-run')",
			"DELETE FROM items",
		},
	})
	if txUnsafe.OK || !strings.Contains(txUnsafe.Error, "WHERE") {
		t.Fatalf("expected unsafe batch to be blocked by WHERE guardrail, got ok=%v err=%q", txUnsafe.OK, txUnsafe.Error)
	}
	checkUnsafe := srv.InvokePlayground(ctx, ws.ID, "db", map[string]any{
		"action": "query",
		"alias":  "local-sqlite",
		"sql":    "SELECT name FROM items WHERE name = 'should-never-run'",
	})
	if len(checkUnsafe.Data.(dbconn.QueryResult).Rows) != 0 {
		t.Fatalf("expected step 1 not to run when step 2 fails policy, got %#v", checkUnsafe.Data.(dbconn.QueryResult).Rows)
	}
}

func TestCompactModeAnnotationsAndPrompts(t *testing.T) {
	srv, st, _ := openPhase2TestServer(t)
	if _, err := st.CreateDatabase(store.DatabaseConfig{
		Alias:    "pg-main",
		Kind:     "postgres",
		Host:     "127.0.0.1",
		Port:     5432,
		ReadOnly: false,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: "compact"}); err != nil {
		t.Fatal(err)
	}

	fullScopes := policy.Scopes{
		RepoRead:       true,
		DBAliases:      []string{"*"},
		DBReadOnly:     true,
		RedisAliases:   []string{"*"},
		SearchAliases:  []string{"*"},
		SearchReadOnly: true,
		SSHAliases:     []string{"*"},
		SSHReadOnly:    true,
		DockerRead:     true,
		EnvSchema:      true,
	}

	visible := srv.listVisibleToolsFor(fullScopes, "")
	seen := map[string]map[string]any{}
	for _, item := range visible {
		name, _ := item["name"].(string)
		seen[name] = item
		ann, ok := item["annotations"].(*ToolAnnotations)
		if !ok || ann == nil {
			t.Fatalf("tool %q missing native MCP annotations: %#v", name, item)
		}
		if ann.Title == "" {
			t.Fatalf("tool %q has empty annotations.title", name)
		}
	}
	for _, mustHave := range []string{"project_context", "code_search", "db", "repo"} {
		if _, ok := seen[mustHave]; !ok {
			t.Fatalf("expected compact mode to expose %q, visible=%v", mustHave, seen)
		}
	}
	// Domain aggregator db should NOT be read-only when writable DB exists, whereas repo is read-only
	if ann := seen["repo"]["annotations"].(*ToolAnnotations); !ann.ReadOnlyHint {
		t.Fatalf("expected repo tool to have readOnlyHint=true, got %#v", ann)
	}

	prompts := srv.listMCPPrompts()
	if len(prompts) < 2 {
		t.Fatalf("expected at least 2 built-in MCP prompts, got %d", len(prompts))
	}
	rawParams, _ := json.Marshal(map[string]any{
		"name":      "dev-with-plan",
		"arguments": map[string]string{"goal": "optimize SQL", "cwd": "/tmp/app"},
	})
	pr, rpcErr := srv.handlePromptsGet(rpcRequest{Params: rawParams})
	if rpcErr != nil {
		t.Fatalf("handlePromptsGet(dev-with-plan) failed: %v", rpcErr)
	}
	if pr["messages"] == nil {
		t.Fatalf("expected prompt messages, got %#v", pr)
	}
}

func TestCompactJSONTabularAndObjectFolding(t *testing.T) {
	srv, st, ws := openPhase2TestServer(t)
	ctx := context.Background()

	// 1. Single-line compact JSON SQL table (~50KB) must fold cleanly into table mode
	//    and support exact row grep + column projection WITHOUT dumping the whole payload.
	rows := make([][]any, 0, 300)
	for i := 0; i < 300; i++ {
		path := "general_task/chat"
		if i%30 == 0 {
			path = "combine/summary"
		}
		rows = append(rows, []any{
			i + 1,
			path,
			1000 + i,
			strings.Repeat("payload_meta_padding_", 6),
		})
	}
	tableCompact, err := json.Marshal(map[string]any{
		"database": "njt",
		"schema":   "public",
		"columns":  []string{"id", "path", "total_tokens", "meta"},
		"rows":     rows,
	})
	if err != nil {
		t.Fatal(err)
	}
	finalText, foldedObj, chunkID, savedTok := srv.maybeFoldPayload(playgroundToken(ws.ID), "db_query", "njt", tableCompact)
	if chunkID == "" || savedTok <= 0 {
		t.Fatalf("expected tabular payload (%d bytes) to fold, got chunkID=%q saved=%d", len(tableCompact), chunkID, savedTok)
	}
	if len(finalText) > 2600 {
		t.Fatalf("expected lean folded preview (<2.6KB), got %d bytes", len(finalText))
	}
	env := foldedObj.(map[string]any)
	if env["mode"] != "table" || env["total_rows"] != 300 {
		t.Fatalf("expected mode=table total_rows=300, got %#v", env)
	}

	// Slice with grep + columns projection + limit=3 -> must stay tiny (< 1KB)
	sl := srv.InvokePlayground(ctx, ws.ID, "result_slice", map[string]any{
		"chunk_id": chunkID,
		"grep":     "combine/summary",
		"columns":  "id,path",
		"limit":    3,
	})
	if !sl.OK {
		t.Fatalf("result_slice(table) failed: %s", sl.Error)
	}
	slBytes, _ := json.Marshal(sl.Data)
	if len(slBytes) > 1024 {
		t.Fatalf("expected compact projected slice (<1KB), got %d bytes: %s", len(slBytes), string(slBytes))
	}
	slMap := sl.Data.(map[string]any)
	if slMap["returned_rows"] != 3 || slMap["matched_rows"] != 10 {
		t.Fatalf("expected returned_rows=3 matched_rows=10, got %#v", slMap)
	}

	// 2. Single-line compact JSON object (like code_graph) must expand to multi-line inside chunk cache
	hubs := make([]map[string]any, 0, 120)
	for i := 0; i < 120; i++ {
		hubs = append(hubs, map[string]any{
			"path":      "apps/module/file_" + string(rune('a'+i%26)) + ".py",
			"in_degree": i * 3,
			"marker":    "hub_item_" + strings.Repeat("x", 40),
		})
	}
	objCompact, _ := json.Marshal(map[string]any{"top_hubs": hubs})
	_, objEnvAny, objChunkID, _ := srv.maybeFoldPayload(playgroundToken(ws.ID), "code_graph", "maxkb", objCompact)
	if objChunkID == "" {
		t.Fatalf("expected compact JSON object (%d bytes) to fold", len(objCompact))
	}
	objEnv := objEnvAny.(map[string]any)
	if lines, _ := objEnv["total_lines"].(int); lines < 100 {
		t.Fatalf("expected single-line JSON object to expand to >100 lines for slicing, got %d", lines)
	}
	slObj := srv.InvokePlayground(ctx, ws.ID, "result_slice", map[string]any{
		"chunk_id": objChunkID,
		"grep":     "file_c.py",
		"limit":    3,
	})
	if !slObj.OK {
		t.Fatalf("result_slice(object) failed: %s", slObj.Error)
	}
	slObjBytes, _ := json.Marshal(slObj.Data)
	if len(slObjBytes) > 1500 {
		t.Fatalf("expected compact object slice (<1.5KB), got %d bytes", len(slObjBytes))
	}

	// 3. Dynamic db annotation in compact mode: readOnlyHint=true when all DBs are read-only
	if _, err := st.CreateDatabase(store.DatabaseConfig{
		Alias:    "ro-pg",
		Kind:     "postgres",
		Host:     "127.0.0.1",
		Port:     5432,
		ReadOnly: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: "compact"}); err != nil {
		t.Fatal(err)
	}
	vis := srv.listVisibleToolsFor(policy.Scopes{DBAliases: []string{"*"}, DBReadOnly: true}, "")
	for _, it := range vis {
		if it["name"] == "db" {
			ann := it["annotations"].(*ToolAnnotations)
			if !ann.ReadOnlyHint || ann.DestructiveHint {
				t.Fatalf("expected db readOnlyHint=true when all DBs are read-only, got %#v", ann)
			}
			desc, _ := it["description"].(string)
			if strings.Contains(desc, "execute") {
				t.Fatalf("expected db description to hide execute when all DBs are read-only, got %q", desc)
			}
		}
	}
}

func TestSSHOpsFileToolsAndWriteToggle(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ws, err := st.CreateWorkspace(store.Workspace{Name: "ops-app", Path: dir, VCSKind: "none"})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(st, nil, nil, nil, nil)

	host, err := st.CreateSSHHost(store.SSHHost{
		WorkspaceID:  "global",
		Alias:        "staging-1",
		Host:         "10.0.0.8",
		Port:         22,
		Username:     "deploy",
		ReadOnly:     true,
		AllowedRoots: []string{"/srv", "/var/log"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !host.ReadOnly {
		t.Fatal("expected created SSHHost to preserve ReadOnly=true")
	}

	scopes := policy.Scopes{SSHAliases: []string{"*"}, SSHReadOnly: true, DockerRead: true}

	// 1. Compact mode with read-only host: ops advertises readOnlyHint=true and hides upload/write_file
	_, _ = st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: "compact"})
	visRO := srv.listVisibleToolsFor(scopes, "")
	for _, it := range visRO {
		if it["name"] == "ops" {
			ann := it["annotations"].(*ToolAnnotations)
			if !ann.ReadOnlyHint || ann.DestructiveHint {
				t.Fatalf("expected ops readOnlyHint=true when all SSH hosts are read-only, got %#v", ann)
			}
			desc, _ := it["description"].(string)
			if strings.Contains(desc, "upload") || strings.Contains(desc, "write_file") {
				t.Fatalf("expected ops description to hide upload/write_file when read-only, got %q", desc)
			}
		}
	}

	// 2. Adaptive mode prunes ssh_upload / ssh_write_file when all hosts are read-only
	_, _ = st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: "adaptive"})
	sumRO := srv.ExposureSummary(scopes, "")
	for _, name := range sumRO.ExposedTools {
		if name == "ssh_upload" || name == "ssh_write_file" {
			t.Fatalf("adaptive mode should prune %q when all SSH hosts are read-only", name)
		}
	}

	// 3. Read-only host rejects ssh_upload & ssh_write_file via MCP
	ctx := context.Background()
	upDenied := srv.InvokePlayground(ctx, ws.ID, "ops", map[string]any{
		"action":     "upload",
		"host":       "staging-1",
		"local_path": "/tmp/app.jar",
		"path":       "/srv/app.jar",
	})
	if upDenied.OK || !strings.Contains(upDenied.Error, "read-only") {
		t.Fatalf("expected read-only denial for ops(upload), got ok=%v err=%q", upDenied.OK, upDenied.Error)
	}
	wrDenied := srv.InvokePlayground(ctx, ws.ID, "ssh_write_file", map[string]any{
		"host":    "staging-1",
		"path":    "/srv/app.yml",
		"content": "port: 8080\n",
	})
	if wrDenied.OK || !strings.Contains(wrDenied.Error, "read-only") {
		t.Fatalf("expected read-only denial for ssh_write_file, got ok=%v err=%q", wrDenied.OK, wrDenied.Error)
	}

	// 4. Enable ReadOnly=false on host -> adaptive exposes ssh_upload/ssh_write_file, compact ops switches to writeHints
	host.ReadOnly = false
	if _, err := st.UpdateSSHHost(host); err != nil {
		t.Fatal(err)
	}
	sumRW := srv.ExposureSummary(scopes, "")
	hasUpload, hasWrite := false, false
	for _, name := range sumRW.ExposedTools {
		if name == "ssh_upload" {
			hasUpload = true
		}
		if name == "ssh_write_file" {
			hasWrite = true
		}
	}
	if !hasUpload || !hasWrite {
		t.Fatalf("expected adaptive mode to expose ssh_upload & ssh_write_file after enabling write, got %v", sumRW.ExposedTools)
	}

	_, _ = st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: "compact"})
	visRW := srv.listVisibleToolsFor(scopes, "")
	for _, it := range visRW {
		if it["name"] == "ops" {
			ann := it["annotations"].(*ToolAnnotations)
			if ann.ReadOnlyHint || !ann.DestructiveHint {
				t.Fatalf("expected ops destructiveHint=true when writable SSH host exists, got %#v", ann)
			}
		}
	}

	// 5. Even on a writable host, sensitive files & sandbox escapes are blocked before dialing SSH
	badLocal := srv.InvokePlayground(ctx, ws.ID, "ops", map[string]any{
		"action":     "upload",
		"host":       "staging-1",
		"local_path": "~/.ssh/id_rsa",
		"path":       "/srv/id_rsa",
	})
	if badLocal.OK || !strings.Contains(badLocal.Error, "blocked") {
		t.Fatalf("expected sensitive local upload blocked, got ok=%v err=%q", badLocal.OK, badLocal.Error)
	}
	badRemote := srv.InvokePlayground(ctx, ws.ID, "ops", map[string]any{
		"action":  "write_file",
		"host":    "staging-1",
		"path":    "/etc/nginx/nginx.conf",
		"content": "worker_processes 1;",
	})
	if badRemote.OK || !strings.Contains(badRemote.Error, "allowedRoots") {
		t.Fatalf("expected out-of-sandbox remote write blocked, got ok=%v err=%q", badRemote.OK, badRemote.Error)
	}
	badDownload := srv.InvokePlayground(ctx, ws.ID, "ops", map[string]any{
		"action":     "download",
		"host":       "staging-1",
		"path":       "/srv/.env",
		"local_path": "/tmp/leaked.env",
	})
	if badDownload.OK || !strings.Contains(badDownload.Error, "zero-plaintext") {
		t.Fatalf("expected sensitive remote download blocked, got ok=%v err=%q", badDownload.OK, badDownload.Error)
	}
}

func TestSliceRequiresOriginalAuthorization(t *testing.T) {
	srv, _, ws := openPhase2TestServer(t)
	token := playgroundToken(ws.ID)
	token.ID = "client-a"
	_, _, id, _ := srv.maybeFoldPayload(token, "db_query", "demo", []byte(strings.Repeat("row\n", 3000)))
	read := func(want bool) {
		t.Helper()
		_, err := srv.tools["result_slice"].Handle(context.Background(), ToolCallContext{
			Token: token, Args: map[string]any{"chunk_id": id},
		})
		if (err == nil) != want {
			t.Fatalf("want access %v, got %v", want, err)
		}
	}
	read(true)
	token.Revoked = true
	read(false)
	token.Revoked = false
	token.ID = "client-b"
	read(false)
	token.ID = "client-a"
	token.WorkspaceID = "other"
	read(false)
	token.WorkspaceID = ws.ID
	token.Scopes.DBAliases[0] = "other"
	read(false)
	token.Scopes.DBAliases[0] = "*"
	read(true)
	srv.chunks.items[id].CreatedAt = time.Now().Add(-payloadChunkTTL)
	read(false)
}

func TestCodeGraphIntelligenceMCPTools(t *testing.T) {
	srv, st, ws := openPhase2TestServer(t)
	cg, err := codegraph.NewEngine(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	srv.SetCodeGraphEngine(cg)
	ctx := context.Background()

	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(ws.Path, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/app\n\ngo 1.24\n")
	write("internal/repo/users.go", "package repo\nfunc FindUserByEmail(email string) string {\n\t_ = \"SELECT id FROM users WHERE email = ?\"\n\treturn email\n}\n")
	write("internal/api/login.go", "package api\nimport \"example.com/app/internal/repo\"\nfunc HandleLogin(email string) string {\n\treturn repo.FindUserByEmail(email)\n}\n")

	// Verify compact mode exposes code_context_pack
	if _, err := st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: "compact"}); err != nil {
		t.Fatal(err)
	}
	visible := srv.listVisibleToolsFor(policy.Scopes{RepoRead: true}, "")
	foundPack := false
	for _, item := range visible {
		if item["name"] == "code_context_pack" {
			foundPack = true
			break
		}
	}
	if !foundPack {
		t.Fatalf("expected compact exposure to include code_context_pack")
	}

	// Save a lightweight constraint via code_graph
	saveRes := srv.InvokePlayground(ctx, ws.ID, "code_graph", map[string]any{
		"action":      "save_constraint",
		"target":      "internal/repo/users.go",
		"target_type": "file",
		"summary":     "用户仓储层",
		"constraints": "禁止返回密码哈希字段",
	})
	if !saveRes.OK {
		t.Fatalf("save_constraint failed: %s", saveRes.Error)
	}

	// Trace path via code_graph
	traceRes := srv.InvokePlayground(ctx, ws.ID, "code_graph", map[string]any{
		"action": "trace_path",
		"source": "HandleLogin",
		"target": "FindUserByEmail",
	})
	if !traceRes.OK || !strings.Contains(traceRes.PrivacySummary, "forward") {
		t.Fatalf("trace_path failed: ok=%v summary=%q err=%q", traceRes.OK, traceRes.PrivacySummary, traceRes.Error)
	}

	// Impact analysis via code_graph
	impRes := srv.InvokePlayground(ctx, ws.ID, "code_graph", map[string]any{
		"action": "impact",
		"path":   "internal/repo/users.go",
	})
	if !impRes.OK || !strings.Contains(impRes.PrivacySummary, "risk=") {
		t.Fatalf("impact failed: ok=%v summary=%q err=%q", impRes.OK, impRes.PrivacySummary, impRes.Error)
	}

	// Table impact via code_graph
	tblRes := srv.InvokePlayground(ctx, ws.ID, "code_graph", map[string]any{
		"action": "table_impact",
		"table":  "users",
	})
	if !tblRes.OK || !strings.Contains(tblRes.PrivacySummary, "code refs") {
		t.Fatalf("table_impact failed: ok=%v summary=%q err=%q", tblRes.OK, tblRes.PrivacySummary, tblRes.Error)
	}

	// Code context pack (lightweight default)
	packRes := srv.InvokePlayground(ctx, ws.ID, "code_context_pack", map[string]any{
		"query":        "FindUserByEmail login",
		"token_budget": 4000,
	})
	if !packRes.OK || !strings.Contains(packRes.PrivacySummary, "lightweight") {
		t.Fatalf("code_context_pack failed: ok=%v summary=%q err=%q", packRes.OK, packRes.PrivacySummary, packRes.Error)
	}
}
