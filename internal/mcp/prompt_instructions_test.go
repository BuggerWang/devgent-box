package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	sshconn "github.com/BuggerWang/devgent-box/internal/connectors/ssh"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func TestBuildInitializeInstructions_AllExposureModes(t *testing.T) {
	srv, st, _ := openPhase2TestServer(t)
	if _, err := st.CreateDatabase(store.DatabaseConfig{
		Alias:    "闻道开发",
		Kind:     "postgres",
		Host:     "127.0.0.1",
		Port:     5432,
		ReadOnly: false,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateDatabase(store.DatabaseConfig{
		Alias:    "开发redis",
		Kind:     "redis",
		Host:     "127.0.0.1",
		Port:     6379,
		ReadOnly: true,
	}); err != nil {
		t.Fatal(err)
	}

	scopes := policy.Scopes{
		RepoRead:     true,
		DBAliases:    []string{"*"},
		RedisAliases: []string{"*"},
	}

	cases := []struct {
		mode        string
		mustContain []string
		mustNotHave []string
	}{
		{
			mode:        "compact",
			mustContain: []string{"SQL(闻道开发)", "Redis(开发redis)", "project_context needed", "db / search / ops"},
			mustNotHave: []string{"1. Start with project_context", "NEVER", "hub_search_tools"},
		},
		{
			mode:        "router",
			mustContain: []string{"SQL(闻道开发)", "hub_search_tools", "hub_call_tool", "skip project_context"},
			mustNotHave: []string{"1. Start with project_context", "NEVER"},
		},
		{
			mode:        "adaptive",
			mustContain: []string{"SQL(闻道开发)", "db_* / redis_scan", "project_context needed"},
			mustNotHave: []string{"1. Start with project_context", "NEVER", "hub_search_tools"},
		},
		{
			mode:        "full",
			mustContain: []string{"SQL(闻道开发)", "db_* / redis_scan", "result_slice"},
			mustNotHave: []string{"1. Start with project_context", "NEVER"},
		},
	}

	for _, tc := range cases {
		if _, err := st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: tc.mode}); err != nil {
			t.Fatalf("save mode %s: %v", tc.mode, err)
		}
		instr := srv.BuildInitializeInstructions(scopes, "")
		for _, want := range tc.mustContain {
			if !strings.Contains(instr, want) {
				t.Errorf("mode=%s instructions missing %q:\n%s", tc.mode, want, instr)
			}
		}
		for _, forbid := range tc.mustNotHave {
			if strings.Contains(instr, forbid) {
				t.Errorf("mode=%s instructions unexpectedly contained %q:\n%s", tc.mode, forbid, instr)
			}
		}
	}
}

func TestEnrichSelfHealingError_SyntaxVsReadOnly(t *testing.T) {
	syntaxErr := errors.New("statement #1 blocked: only INSERT / UPDATE / DELETE / REPLACE / MERGE / CREATE / ALTER statements are allowed in db_execute (use db_query for SELECT)")
	out := EnrichSelfHealingError("db_execute", nil, syntaxErr, true)
	if strings.Contains(out, "active environment or connector guardrails") {
		t.Fatalf("syntax rejection must not emit misleading environment guardrail hint: %s", out)
	}
	if !strings.Contains(out, "db_query") {
		t.Fatalf("expected actionable query hint, got: %s", out)
	}

	roErr := errors.New("database \"超星云1\" is read-only")
	roOut := EnrichSelfHealingError("db_execute", nil, roErr, true)
	if !strings.Contains(roOut, "active environment or connector guardrails") {
		t.Fatalf("expected read-only guardrail hint, got: %s", roOut)
	}
}

func TestRepoDiffRequiresHashAndProjectHostMetricsFocus(t *testing.T) {
	srv, _, ws := openPhase2TestServer(t)
	res := srv.InvokePlayground(context.Background(), ws.ID, "repo_diff", map[string]any{})
	if res.OK || !strings.Contains(res.Error, `missing required argument "hash"`) {
		t.Fatalf("expected clear missing hash error, got ok=%v err=%q", res.OK, res.Error)
	}

	sample := sshconn.HostMetricPoint{
		Timestamp:   "2026-12-25T01:00:00Z",
		Hostname:    "prod-1",
		CPUPercent:  35.5,
		MemPercent:  62.0,
		DiskPercent: 78.2,
		Disks:       []sshconn.DiskMount{{Mount: "/"}},
		Ports:       []sshconn.ListeningPort{{Port: "5432", Process: "postgres"}},
		TopProcs:    []sshconn.ProcessEntry{{Command: "postgres", RSSMB: 512}},
	}
	projected, ok := projectHostMetrics(sample, "disk,ports").(map[string]any)
	if !ok {
		t.Fatalf("expected projected map, got %T", projected)
	}
	if _, hasDisks := projected["disks"]; !hasDisks {
		t.Fatalf("expected disks in focused metrics: %#v", projected)
	}
	if _, hasPorts := projected["ports"]; !hasPorts {
		t.Fatalf("expected ports in focused metrics: %#v", projected)
	}
	if _, hasProcs := projected["top_procs"]; hasProcs {
		t.Fatalf("did not expect top_procs when focus=disk,ports: %#v", projected)
	}
}

func TestResolveCallEnvironment_NoCrossWorkspaceLeak(t *testing.T) {
	srv, st, ws1 := openPhase2TestServer(t)
	ws2Dir := t.TempDir()
	ws2, err := st.CreateWorkspace(store.Workspace{Name: "other-repo", Path: ws2Dir})
	if err != nil {
		t.Fatal(err)
	}
	// Create an active environment bound exclusively to ws1
	if _, err := st.CreateEnvironment(store.Environment{
		WorkspaceID: ws1.ID,
		Slug:        "ws1-dev",
		Name:        "WS1 Dev",
		IsActive:    true,
	}); err != nil {
		t.Fatal(err)
	}
	// Calling env_context(get) with cwd=ws2Dir must NOT leak ws1-dev!
	resolvedWS, resolvedEnv, err := srv.resolveCallEnvironment(ToolCallContext{
		Workspace: &ws2,
		Args:      map[string]any{"cwd": ws2Dir},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resolvedWS == nil || resolvedWS.ID != ws2.ID {
		t.Fatalf("expected ws2, got %+v", resolvedWS)
	}
	if resolvedEnv != nil {
		t.Fatalf("expected nil environment for unbound ws2, leaked foreign env: %+v", resolvedEnv)
	}
}
