package extconn

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/store"
)

func TestCustomHTTPToolAndRedaction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret-key-99" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":     r.URL.Query().Get("id"),
			"title":  "Fix DB switch",
			"secret": "sk-proj-1234567890abcdefghijklmnop",
		})
	}))
	defer srv.Close()

	mgr := NewManager(nil)
	tool := &store.CustomTool{
		Name:        "ticket_get",
		Kind:        "http",
		ReadOnly:    true,
		HTTPMethod:  "GET",
		HTTPURL:     srv.URL + "/api/ticket?id={{id}}",
		HTTPHeaders: map[string]string{"X-API-Key": "secret-key-99"},
		Params: []store.CustomToolParam{
			{Name: "id", Type: "string", Required: true},
		},
	}

	res, err := mgr.InvokeCustomTool(context.Background(), tool, map[string]any{"id": "T-42"}, "")
	if err != nil {
		t.Fatalf("InvokeCustomTool failed: %v", err)
	}
	if res.StatusCode != 200 {
		t.Fatalf("expected 200, got %d", res.StatusCode)
	}
	m, ok := res.Output.(map[string]any)
	if !ok || m["id"] != "T-42" {
		t.Fatalf("unexpected output: %#v", res.Output)
	}
	if strings.Contains(m["secret"].(string), "1234567890") {
		t.Fatalf("expected secret to be redacted, got %v", m["secret"])
	}
}

func TestCustomCLIToolSafeArgs(t *testing.T) {
	mgr := NewManager(nil)
	tool := &store.CustomTool{
		Name:       "echo_arg",
		Kind:       "cli",
		CLICommand: `printf '{"val":"%s","env":"%s"}' {{msg}} "$DGB_ARG_MSG"`,
		Params: []store.CustomToolParam{
			{Name: "msg", Type: "string", Required: true},
		},
	}
	res, err := mgr.InvokeCustomTool(context.Background(), tool, map[string]any{"msg": "hello-devgent"}, "")
	if err != nil {
		t.Fatalf("CLI tool failed: %v", err)
	}
	m, ok := res.Output.(map[string]any)
	if !ok || m["val"] != "hello-devgent" || m["env"] != "hello-devgent" {
		t.Fatalf("unexpected CLI output: %#v", res.Output)
	}
}

func TestUpstreamMCPHTTPClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Mcp-Session-Id", "mock-sess-1")
		switch req.Method {
		case "initialize":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"protocolVersion": "2025-03-26"},
			})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"tools": []map[string]any{
						{"name": "ping_tool", "description": "Ping mock upstream"},
					},
				},
			})
		case "tools/call":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": `{"pong":true}`},
					},
				},
			})
		}
	}))
	defer srv.Close()

	mgr := NewManager(nil)
	cfg := &store.UpstreamMCP{
		Alias:     "mock",
		Transport: "http",
		URL:       srv.URL,
		TimeoutMs: 5000,
	}
	tools, err := mgr.SyncUpstreamMCP(context.Background(), cfg)
	if err != nil {
		t.Fatalf("SyncUpstreamMCP failed: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "ping_tool" {
		t.Fatalf("unexpected synced tools: %+v", tools)
	}
	out, err := mgr.CallUpstreamTool(context.Background(), cfg, "ping_tool", map[string]any{"x": 1})
	if err != nil {
		t.Fatalf("CallUpstreamTool failed: %v", err)
	}
	if m, ok := out.Content.(map[string]any); !ok || m["pong"] != true {
		t.Fatalf("unexpected upstream call output: %#v", out.Content)
	}
}
