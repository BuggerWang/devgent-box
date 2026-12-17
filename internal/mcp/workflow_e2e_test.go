package mcp

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	"github.com/BuggerWang/devgent-box/internal/engine/codegraph"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
	_ "modernc.org/sqlite"
)

func TestFullMultiAgentEndToEndWorkflow(t *testing.T) {
	dir := t.TempDir()
	repoDir := filepath.Join(dir, "shop-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Seed a real SQLite application database (`orders` table)
	appDBPath := filepath.Join(dir, "app.sqlite")
	appDB, err := sql.Open("sqlite", appDBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := appDB.Exec(`
		CREATE TABLE orders (id TEXT PRIMARY KEY, customer_phone TEXT, status TEXT, total_cents INTEGER);
		INSERT INTO orders(id, customer_phone, status, total_cents) VALUES
			('ord_101', '13812345678', 'paid', 9900),
			('ord_102', '13987654321', 'pending', 4500);
	`); err != nil {
		_ = appDB.Close()
		t.Fatal(err)
	}
	_ = appDB.Close()

	// 2. Seed repository source code referencing `orders`
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("go.mod", "module example.com/shop\n\ngo 1.24\n")
	mustWrite("internal/repo/orders.go", `package repo

func QueryPaidOrders() string {
	return "SELECT id, status, total_cents FROM orders WHERE status = 'paid'"
}
`)
	mustWrite("internal/api/handler.go", `package api

import "example.com/shop/internal/repo"

func ServeOrdersEndpoint() string {
	return repo.QueryPaidOrders()
}
`)

	// 3. Open Vault + Store + CodeGraph + DB Manager + MCP HTTP Server
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ws, err := st.CreateWorkspace(store.Workspace{
		Name:    "shop-repo",
		Path:    repoDir,
		VCSKind: "none",
	})
	if err != nil {
		t.Fatal(err)
	}

	dbCfg, err := st.CreateDatabase(store.DatabaseConfig{
		WorkspaceID:   ws.ID,
		Alias:         "shop-sqlite",
		Kind:          "sqlite",
		DBName:        appDBPath,
		ReadOnly:      true,
		MaskedColumns: []string{"customer_phone"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWorkspaceBinding(store.WorkspaceBinding{
		WorkspaceID:  ws.ID,
		ResourceType: "database",
		ResourceID:   dbCfg.ID,
		IsDefault:    true,
	}); err != nil {
		t.Fatal(err)
	}

	cg, cgDB, err := codegraph.OpenStandalone(filepath.Join(dir, "codegraph.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cgDB.Close()

	dbMgr := dbconn.NewManager(nil, vault.NewEphemeralStore())
	srv := NewServer(st, nil, dbMgr, nil, nil)
	srv.SetCodeGraphEngine(cg)

	// Issue two separate Agent tokens (Claude Code vs Codex)
	scopes := policy.Scopes{
		RepoRead:   true,
		DBAliases:  []string{"shop-sqlite"},
		DBReadOnly: true,
	}
	_, rawTokA, err := st.CreateToken("claude-code-token", ws.ID, scopes)
	if err != nil {
		t.Fatal(err)
	}
	_, rawTokB, err := st.CreateToken("codex-token", ws.ID, scopes)
	if err != nil {
		t.Fatal(err)
	}

	callRPC := func(rawToken, sessionID, method string, params any) (int, map[string]any, string) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  method,
			"params":  params,
		})
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if rawToken != "" {
			req.Header.Set("Authorization", "Bearer "+rawToken)
		}
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out, rec.Header().Get("Mcp-Session-Id")
	}

	callTool := func(rawToken, sessionID, toolName string, args map[string]any) string {
		t.Helper()
		code, resp, _ := callRPC(rawToken, sessionID, "tools/call", map[string]any{
			"name":      toolName,
			"arguments": args,
		})
		if code != http.StatusOK {
			t.Fatalf("tools/call %s HTTP %d: %v", toolName, code, resp)
		}
		if rpcErr, ok := resp["error"]; ok && rpcErr != nil {
			t.Fatalf("tools/call %s RPC error: %v", toolName, rpcErr)
		}
		resMap, _ := resp["result"].(map[string]any)
		if isErr, _ := resMap["isError"].(bool); isErr {
			t.Fatalf("tools/call %s returned tool error: %v", toolName, resMap)
		}
		content, _ := resMap["content"].([]any)
		if len(content) == 0 {
			t.Fatalf("tools/call %s returned empty content", toolName)
		}
		first, _ := content[0].(map[string]any)
		txt, _ := first["text"].(string)
		return txt
	}

	// Step A: Verify invalid credential fails with 401
	badCode, _, _ := callRPC("lh_tok_invalid_credential", "", "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"clientInfo":      map[string]any{"name": "claude-code", "version": "1.0"},
	})
	if badCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid token, got %d", badCode)
	}

	// Step B: Agent A initializes session & loads project_context
	initCode, _, sessA := callRPC(rawTokA, "", "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"clientInfo":      map[string]any{"name": "claude-code", "version": "1.2.0"},
	})
	if initCode != http.StatusOK || sessA == "" {
		t.Fatalf("Agent A initialize failed: code=%d sess=%q", initCode, sessA)
	}

	ctxTxt := callTool(rawTokA, sessA, "project_context", map[string]any{"cwd": repoDir})
	if !strings.Contains(ctxTxt, "shop-sqlite") {
		t.Fatalf("expected project_context to include bound default DB shop-sqlite, got %s", ctxTxt)
	}

	// Step C: Agent A packs code context & checks blast radius
	packTxt := callTool(rawTokA, sessA, "code_context_pack", map[string]any{
		"cwd":   repoDir,
		"query": "QueryPaidOrders ServeOrdersEndpoint",
	})
	if !strings.Contains(packTxt, "internal/repo/orders.go") || !strings.Contains(packTxt, "lightweight") {
		t.Fatalf("unexpected code_context_pack output: %s", packTxt)
	}

	impTxt := callTool(rawTokA, sessA, "code_graph", map[string]any{
		"cwd":    repoDir,
		"action": "impact",
		"path":   "internal/repo/orders.go",
	})
	if !strings.Contains(impTxt, "internal/api/handler.go") {
		t.Fatalf("expected impact to detect caller internal/api/handler.go, got %s", impTxt)
	}

	// Step D: Agent A inspects `orders` table (verifying automatic code_impact linkage) & queries masked data
	descTxt := callTool(rawTokA, sessA, "db", map[string]any{
		"action": "describe",
		"cwd":    repoDir,
		"table":  "orders",
	})
	if !strings.Contains(descTxt, "code_impact") || !strings.Contains(descTxt, "internal/repo/orders.go") {
		t.Fatalf("expected db describe to auto-attach code_impact for orders table, got %s", descTxt)
	}

	qTxt := callTool(rawTokA, sessA, "db", map[string]any{
		"action": "query",
		"cwd":    repoDir,
		"sql":    "SELECT id, customer_phone, status FROM orders ORDER BY id",
	})
	if !strings.Contains(qTxt, "ord_101") || strings.Contains(qTxt, "13812345678") {
		t.Fatalf("expected ord_101 returned with customer_phone masked, got %s", qTxt)
	}

	// Step E: Agent A saves implementation plan & cross-Agent handoff
	planTxt := callTool(rawTokA, sessA, "project_plan", map[string]any{
		"cwd":    repoDir,
		"action": "save",
		"title":  "优化订单查询索引",
		"status": "in_progress",
		"steps": []map[string]any{
			{"id": "s1", "title": "核对 orders 表与仓储层引用", "status": "done"},
			{"id": "s2", "title": "补充复合索引并回归测试", "status": "pending"},
		},
	})
	var savedPlan store.ProjectPlan
	if err := json.Unmarshal([]byte(planTxt), &savedPlan); err != nil || savedPlan.ID == "" {
		t.Fatalf("failed to decode saved plan: err=%v raw=%s", err, planTxt)
	}

	_ = callTool(rawTokA, sessA, "project_handoff", map[string]any{
		"cwd":     repoDir,
		"action":  "save",
		"title":   "订单查询索引交接",
		"summary": "已确认 internal/repo/orders.go 按 status 过滤，下一步补索引",
	})

	// Step F: Agent B (Codex) connects independently, sees Agent A's active plan & handoff, and completes step s2
	_, _, sessB := callRPC(rawTokB, "", "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"clientInfo":      map[string]any{"name": "codex", "version": "0.9.0"},
	})
	ctxBTxt := callTool(rawTokB, sessB, "project_context", map[string]any{"cwd": repoDir})
	if !strings.Contains(ctxBTxt, "优化订单查询索引") || !strings.Contains(ctxBTxt, "订单查询索引交接") {
		t.Fatalf("expected Agent B project_context to surface Agent A plan & handoff, got %s", ctxBTxt)
	}

	updTxt := callTool(rawTokB, sessB, "project_plan", map[string]any{
		"cwd":     repoDir,
		"action":  "update_step",
		"id":      savedPlan.ID,
		"step_id": "s2",
		"status":  "done",
		"note":    "Codex 已完成验证",
	})
	if !strings.Contains(updTxt, "Codex 已完成验证") {
		t.Fatalf("expected Agent B step update to persist, got %s", updTxt)
	}
}
