package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	sshconn "github.com/BuggerWang/devgent-box/internal/connectors/ssh"
	"github.com/BuggerWang/devgent-box/internal/engine/envvault"
	"github.com/BuggerWang/devgent-box/internal/kernel"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestModuleGatePrunesToolsAndBlocksCalls(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatalf("vault.Open: %v", err)
	}
	st, err := store.Open(filepath.Join(dir, "test.db"), v)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	_, _ = st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: "full"})
	ws, err := st.CreateWorkspace(store.Workspace{Name: "demo", Path: dir})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	_, rawTok, err := st.CreateToken("test-tok", ws.ID, policy.Scopes{
		RepoRead:     true,
		DBAliases:    []string{"*"},
		DBReadOnly:   true,
		RedisAliases: []string{"*"},
		SSHAliases:   []string{"*"},
		SSHReadOnly:  true,
		DockerRead:   true,
		EnvSchema:    true,
	})
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}

	sshMgr := sshconn.NewManager(st, nil)
	dbMgr := dbconn.NewManager(sshMgr, nil)
	srv := NewServer(st, sshMgr, dbMgr, envvault.New(st), telemetry.NewBus())
	defer srv.Close()

	rpcCall := func(method string, params any) map[string]any {
		body, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  method,
			"params":  params,
		})
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+rawTok)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("method %s status=%d body=%s", method, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode rpc response: %v", err)
		}
		return out
	}

	hasTool := func(name string) bool {
		resp := rpcCall("tools/list", map[string]any{})
		res := resp["result"].(map[string]any)
		tools := res["tools"].([]any)
		for _, item := range tools {
			if m, ok := item.(map[string]any); ok && m["name"] == name {
				return true
			}
		}
		return false
	}

	if !hasTool("db_query") || !hasTool("code_graph") {
		t.Fatal("expected db_query and code_graph to be exposed in fullstack default")
	}

	// Switch to developer profile: data & ops must vanish from tools/list, while code_graph remains.
	srv.Modules().ApplyProfile("developer")
	if hasTool("db_query") || hasTool("ssh_hosts") {
		t.Fatal("expected db_query and ssh_hosts to be hidden when data/ops modules are disabled")
	}
	if !hasTool("code_graph") {
		t.Fatal("expected code_graph to remain exposed in developer profile")
	}

	// Direct invocation of disabled module tool must be denied cleanly by the module gate.
	callResp := rpcCall("tools/call", map[string]any{
		"name":      "db_query",
		"arguments": map[string]any{"sql": "SELECT 1"},
	})
	callRes := callResp["result"].(map[string]any)
	if isErr, _ := callRes["isError"].(bool); !isErr {
		t.Fatalf("expected module gate error on db_query, got %+v", callRes)
	}
	content := callRes["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(content, `Module "data" is disabled`) {
		t.Fatalf("unexpected module gate error message: %q", content)
	}

	// Router proxy invocation (hub_call_tool) must also enforce the module gate.
	proxyResp := rpcCall("tools/call", map[string]any{
		"name": "hub_call_tool",
		"arguments": map[string]any{
			"tool":      "db_query",
			"arguments": map[string]any{"sql": "SELECT 1"},
		},
	})
	proxyRes := proxyResp["result"].(map[string]any)
	if isErr, _ := proxyRes["isError"].(bool); !isErr {
		t.Fatalf("expected module gate error on hub_call_tool -> db_query, got %+v", proxyRes)
	}

	// Re-enabling data restores db_query immediately.
	srv.Modules().SetEnabled(kernel.ModuleData, true)
	if !hasTool("db_query") {
		t.Fatal("expected db_query to reappear after re-enabling data module")
	}
}
