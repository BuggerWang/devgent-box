package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	sshconn "github.com/BuggerWang/devgent-box/internal/connectors/ssh"
	"github.com/BuggerWang/devgent-box/internal/engine/envvault"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestMCPDynamicScopeAndEnvSchemaSafety(t *testing.T) {
	dir := t.TempDir()
	v, _ := vault.Open(dir, "")
	st, _ := store.Open(filepath.Join(dir, "hub.db"), v)
	defer st.Close()

	ws, _ := st.CreateWorkspace(store.Workspace{Name: "test-repo", Path: dir})
	envSvc := envvault.New(st)
	_, _ = envSvc.ImportDotEnv(ws.ID, "staging", "APP_PORT=8080\nJWT_SECRET=ultra-secret-value\n")

	sshMgr := sshconn.NewManager(st, nil)
	dbMgr := dbconn.NewManager(sshMgr, nil)
	bus := telemetry.NewBus()
	srv := NewServer(st, sshMgr, dbMgr, envSvc, bus)

	// Token with ONLY env_schema (no SSH/DB/Repo)
	_, rawTok, err := st.CreateToken("env-only", ws.ID, policy.Scopes{EnvSchema: true})
	if err != nil {
		t.Fatalf("create token: %v", err)
	}

	// 1. tools/list should ONLY expose env_schema
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "Bearer "+rawTok)
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `"env_schema"`) || strings.Contains(rr.Body.String(), `"ssh_exec"`) {
		t.Fatalf("unexpected tools/list output: %s", rr.Body.String())
	}

	// 2. tools/call env_schema must NEVER leak plaintext secret
	callBody := map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]any{"name": "env_schema", "arguments": map[string]any{"env": "staging"}},
	}
	b, _ := json.Marshal(callBody)
	req2 := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(b))
	req2.Header.Set("Authorization", "Bearer "+rawTok)
	rr2 := httptest.NewRecorder()
	srv.ServeHTTP(rr2, req2)
	if strings.Contains(rr2.Body.String(), "ultra-secret-value") {
		t.Fatalf("SECRET LEAKED in env_schema response: %s", rr2.Body.String())
	}
	if !strings.Contains(rr2.Body.String(), "JWT_SECRET") {
		t.Fatalf("expected JWT_SECRET key present, got %s", rr2.Body.String())
	}

	// 3. Audit log should be recorded
	audits, _ := st.ListAudits(ws.ID, 10)
	if len(audits) != 1 || audits[0].ToolName != "env_schema" || audits[0].Status != "allow" {
		t.Fatalf("unexpected audit log: %+v", audits)
	}
}

func TestStreamableHTTPHandshakeCompliance(t *testing.T) {
	dir := t.TempDir()
	v, _ := vault.Open(dir, "")
	st, _ := store.Open(filepath.Join(dir, "hub.db"), v)
	defer st.Close()
	ws, _ := st.CreateWorkspace(store.Workspace{Name: "repo", Path: dir})
	_, rawTok, _ := st.CreateToken("codex", ws.ID, policy.Scopes{RepoRead: true})

	sshMgr := sshconn.NewManager(st, nil)
	dbMgr := dbconn.NewManager(sshMgr, nil)
	srv := NewServer(st, sshMgr, dbMgr, envvault.New(st), telemetry.NewBus())

	// 1. initialize returns 200 + Mcp-Session-Id + echoed protocolVersion
	initReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"codex","version":"0.40.0"}}}`))
	initReq.Header.Set("Authorization", "Bearer "+rawTok)
	initRR := httptest.NewRecorder()
	srv.ServeHTTP(initRR, initReq)
	if initRR.Code != http.StatusOK {
		t.Fatalf("initialize expected 200, got %d", initRR.Code)
	}
	sid := initRR.Header().Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatal("expected Mcp-Session-Id header")
	}
	if !strings.Contains(initRR.Body.String(), `"2025-06-18"`) {
		t.Fatalf("expected echoed protocolVersion, got %s", initRR.Body.String())
	}

	// 2. notifications/initialized MUST return 202 Accepted with empty body (required by Codex rmcp)
	notifReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	notifReq.Header.Set("Authorization", "Bearer "+rawTok)
	notifReq.Header.Set("Mcp-Session-Id", sid)
	notifRR := httptest.NewRecorder()
	srv.ServeHTTP(notifRR, notifReq)
	if notifRR.Code != http.StatusAccepted || notifRR.Body.Len() != 0 {
		t.Fatalf("notifications/initialized expected 202 empty body, got %d body=%q", notifRR.Code, notifRR.Body.String())
	}

	// 3. resources/list & resources/templates/list return clean empty lists
	for _, method := range []string{"resources/list", "resources/templates/list", "prompts/list"} {
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"`+method+`"}`))
		r.Header.Set("Authorization", "Bearer "+rawTok)
		r.Header.Set("Mcp-Session-Id", sid)
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, r)
		if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `"error"`) {
			t.Fatalf("%s failed: %d %s", method, rr.Code, rr.Body.String())
		}
	}

	// 4. Session-isolated activeDB: two concurrent sessions sharing one token must not clobber each other
	ctxA := ToolCallContext{Token: &store.TokenRecord{ID: "tok_shared"}, SessionID: sid}
	ctxB := ToolCallContext{Token: &store.TokenRecord{ID: "tok_shared"}, SessionID: "sess_second"}
	srv.setActiveDBSelection(ctxA, "db_1", "analytics_a", "public")
	srv.setActiveDBSelection(ctxB, "db_1", "billing_b", "tenant_b")
	if selA, ok := srv.getActiveDBSelection(ctxA, "db_1"); !ok || selA.Database != "analytics_a" {
		t.Fatalf("expected isolated session A selection analytics_a, got %+v", selA)
	}
	if selB, ok := srv.getActiveDBSelection(ctxB, "db_1"); !ok || selB.Database != "billing_b" {
		t.Fatalf("expected isolated session B selection billing_b, got %+v", selB)
	}

	// 5. GET /mcp SSE notification stream delivers notifications/tools/list_changed
	sseCtx, sseCancel := context.WithCancel(context.Background())
	sseReq := httptest.NewRequest(http.MethodGet, "/mcp", nil).WithContext(sseCtx)
	sseReq.Header.Set("Authorization", "Bearer "+rawTok)
	sseReq.Header.Set("Mcp-Session-Id", sid)
	sseRR := httptest.NewRecorder()
	doneSSE := make(chan struct{})
	go func() {
		srv.ServeHTTP(sseRR, sseReq)
		close(doneSSE)
	}()
	// Wait briefly for subscription registration, broadcast notification, then close stream
	for i := 0; i < 50; i++ {
		srv.notifMu.RLock()
		n := len(srv.notifSubs)
		srv.notifMu.RUnlock()
		if n > 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	srv.NotifyToolsChanged()
	sseCancel()
	<-doneSSE
	if !strings.Contains(sseRR.Body.String(), "notifications/tools/list_changed") {
		t.Fatalf("expected notifications/tools/list_changed over GET /mcp SSE, got %q", sseRR.Body.String())
	}

	// 6. DELETE /mcp terminates session with 204 and purges session-scoped activeDB
	delReq := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
	delReq.Header.Set("Authorization", "Bearer "+rawTok)
	delReq.Header.Set("Mcp-Session-Id", sid)
	delRR := httptest.NewRecorder()
	srv.ServeHTTP(delRR, delReq)
	if delRR.Code != http.StatusNoContent {
		t.Fatalf("DELETE /mcp expected 204, got %d", delRR.Code)
	}
	if _, ok := srv.getActiveDBSelection(ctxA, "db_1"); ok {
		t.Fatal("expected session A activeDB selection evicted after DELETE /mcp")
	}
	if selB, ok := srv.getActiveDBSelection(ctxB, "db_1"); !ok || selB.Database != "billing_b" {
		t.Fatalf("expected session B activeDB untouched after session A teardown, got %+v", selB)
	}
}
