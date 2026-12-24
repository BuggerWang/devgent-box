package mcp

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestMCPSessionScopedEnvironmentVerifyAndTaskHub(t *testing.T) {
	tmp := t.TempDir()
	v, err := vault.Open(filepath.Join(tmp, "vault.key"), "")
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	st, err := store.Open(filepath.Join(tmp, "store.db"), v)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ws, err := st.CreateWorkspace(store.Workspace{Name: "core-api", Path: tmp, VCSKind: "git"})
	if err != nil {
		t.Fatalf("create ws: %v", err)
	}

	envA, err := st.CreateEnvironment(store.Environment{
		Slug:      "local-dev",
		Name:      "本地开发",
		VerifyCmd: "echo verify-ok",
		IsActive:  true,
	})
	if err != nil {
		t.Fatalf("create envA: %v", err)
	}
	_, _ = st.UpsertEnvironmentMount(store.EnvironmentMount{
		EnvID:      envA.ID,
		SlotKind:   "code_repo",
		SlotKey:    "backend",
		TargetType: "workspace",
		TargetID:   ws.ID,
		IsDefault:  true,
		Enabled:    true,
	})

	_, err = st.CreateEnvironment(store.Environment{
		Slug:           "prod-diag",
		Name:           "生产诊断",
		ReadOnlyLocked: true,
	})
	if err != nil {
		t.Fatalf("create envB: %v", err)
	}

	srv := NewServer(st, nil, nil, nil, nil)
	ctx := context.Background()

	// Session 1 binds to prod-diag while Session 2 binds to local-dev (zero cross-session interference!)
	sess1 := ToolCallContext{SessionID: "sess-claude", ClientName: "Claude Code", Args: map[string]any{"action": "use", "env": "prod-diag"}}
	sess2 := ToolCallContext{SessionID: "sess-cursor", ClientName: "Cursor", Args: map[string]any{"action": "use", "env": "local-dev"}}

	if _, err := srv.handleMCPEnvContext(ctx, sess1); err != nil {
		t.Fatalf("sess1 bind failed: %v", err)
	}
	if _, err := srv.handleMCPEnvContext(ctx, sess2); err != nil {
		t.Fatalf("sess2 bind failed: %v", err)
	}

	// Verify must be blocked in read-only locked Session 1, and succeed in Session 2 without passing cwd!
	if _, err := srv.handleMCPEnvService(ctx, ToolCallContext{SessionID: "sess-claude", Args: map[string]any{"action": "verify"}}); err == nil {
		t.Fatalf("expected verify to be blocked in read-only locked prod-diag")
	}
	vRes, err := srv.handleMCPEnvService(ctx, ToolCallContext{SessionID: "sess-cursor", Args: map[string]any{"action": "verify"}})
	if err != nil {
		t.Fatalf("expected verify to succeed in local-dev: %v", err)
	}
	vMap := vRes.Data.(map[string]any)
	if vMap["ok"] != true {
		t.Fatalf("expected verify ok=true, got %#v", vMap)
	}

	// Task creation + handoff checkpoint automatically inherits Session 2's bound environment & primary workspace
	tRes, err := srv.handleMCPTaskHub(ctx, ToolCallContext{
		SessionID:  "sess-cursor",
		ClientName: "Cursor",
		Args: map[string]any{
			"action": "save",
			"title":  "修复检索超时",
			"goal":   "优化慢查询",
			"steps":  []any{"复现慢查询", "添加索引"},
		},
	})
	if err != nil {
		t.Fatalf("save task failed: %v", err)
	}
	savedTask := tRes.Data.(*store.TaskRecord)
	if savedTask.EnvSlug != "local-dev" || savedTask.WorkspaceID != ws.ID {
		t.Fatalf("expected task auto-bound to local-dev & core-api, got env=%s ws=%s", savedTask.EnvSlug, savedTask.WorkspaceID)
	}

	_, err = srv.handleMCPTaskHub(ctx, ToolCallContext{
		SessionID:  "sess-cursor",
		ClientName: "Cursor",
		Args: map[string]any{
			"action":        "handoff",
			"task_id":       savedTask.ID,
			"title":         "索引与单测已完成",
			"summary":       "P95 从 800ms 降至 12ms",
			"verify_status": "passed",
			"files":         []any{"internal/search/query.go"},
		},
	})
	if err != nil {
		t.Fatalf("handoff failed: %v", err)
	}
}
