package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestEncodeTOONColumnarSQL(t *testing.T) {
	rows := make([][]any, 0, 25)
	for i := 1; i <= 25; i++ {
		var titleZh any
		if i%2 == 0 {
			titleZh = ""
		} else {
			titleZh = nil
		}
		rows = append(rows, []any{
			150000 + i,
			"cx-fileid-23681149",
			8,
			"生态公平视域下额尔齐斯河流域生态补偿标准, 研究",
			titleZh,
			"针对这一难题，国际上往往从生态系统服务付费展开分析",
		})
	}
	payload := map[string]any{
		"database":    "njt",
		"schema":      "public",
		"row_count":   25,
		"duration_ms": 19,
		"columns":     []string{"id", "paper_id", "engine", "title", "title_zh", "summary"},
		"rows":        rows,
	}
	compact, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	toon, rev, used, saved := EncodeTOONPayload("db_query", nil, compact)
	if !used || saved <= 0 || len(rev) != 6 {
		t.Fatalf("expected TOON compression to engage: used=%v saved=%d rev=%q", used, saved, rev)
	}
	if !strings.Contains(toon, "rows[25]{id,paper_id,engine,title,title_zh,summary}:") {
		t.Fatalf("missing TOON table header:\n%s", toon)
	}
	// "-prefixed" strings like cx-fileid are safe unquoted, whereas "-leading" strings must be quoted per SPEC.md §7.
	if !strings.Contains(toon, ",null,") || !strings.Contains(toon, `,"",`) {
		t.Fatalf("expected lossless distinction between null and empty string:\n%s", toon)
	}
	rawOut, _, usedJSON, _ := EncodeTOONPayload("db_query", map[string]any{"format": "json"}, compact)
	if usedJSON || rawOut != string(compact) {
		t.Fatalf("expected format=json opt-out to preserve raw JSON")
	}
}

func TestEncodeTOONUniformObjectArrays(t *testing.T) {
	payload := map[string]any{
		"workspace": "devgent-box",
		"total":     6,
		"symbols": []map[string]any{
			{"name": "GetFileCatalog", "kind": "func", "path": "internal/engine/codegraph/catalog.go", "line": 42, "in_degree": 3},
			{"name": "handleToolCall", "kind": "method", "path": "internal/mcp/server.go", "line": 680, "in_degree": 5},
			{"name": "maybeFoldPayload", "kind": "method", "path": "internal/mcp/payload_guard.go", "line": 225, "in_degree": 2},
			{"name": "EncodeTOONPayload", "kind": "func", "path": "internal/mcp/toon.go", "line": 240, "in_degree": 2},
			{"name": "ListProjectPlans", "kind": "method", "path": "internal/store/plans.go", "line": 52, "in_degree": 4},
			{"name": "ResolveEnvRoute", "kind": "method", "path": "internal/mcp/env_routing.go", "line": 31, "in_degree": 7},
		},
	}
	compact, _ := json.Marshal(payload)
	toon, _, used, saved := EncodeTOONPayload("code_graph", nil, compact)
	if !used || saved < 80 {
		t.Fatalf("expected significant TOON savings on uniform object array, got used=%v saved=%d", used, saved)
	}
	if !strings.Contains(toon, "symbols[6]{") || !strings.Contains(toon, "workspace: devgent-box") {
		t.Fatalf("unexpected TOON structure:\n%s", toon)
	}

	_, _, usedPlan, _ := EncodeTOONPayload("project_plan", nil, compact)
	if usedPlan {
		t.Fatalf("project_plan must remain strict JSON for contract compatibility")
	}
}

func TestRevShortCircuitAndHints(t *testing.T) {
	sample := []byte(`{"workspace":"devgent-box","tables":["users","orders","audit_logs"]}`)
	rev1, sc1 := CheckRevShortCircuit("sess-1", "tok-1", "db_schema", map[string]any{"alias": "main"}, sample)
	if sc1 || len(rev1) != 6 {
		t.Fatalf("first call should not short-circuit: rev=%q sc=%v", rev1, sc1)
	}
	rev2, sc2 := CheckRevShortCircuit("sess-1", "tok-1", "db_schema", map[string]any{"alias": "main", "if_none_match": rev1}, sample)
	if !sc2 || rev2 != rev1 {
		t.Fatalf("expected if_none_match=%s to short-circuit, got sc=%v", rev1, sc2)
	}
	_, scLast := CheckRevShortCircuit("sess-1", "tok-1", "db_schema", map[string]any{"alias": "main", "if_none_match": "last"}, sample)
	if !scLast {
		t.Fatalf("expected if_none_match=last in same session to short-circuit")
	}
	mutated := []byte(`{"workspace":"devgent-box","tables":["users","orders","audit_logs","invoices"]}`)
	rev3, sc3 := CheckRevShortCircuit("sess-1", "tok-1", "db_schema", map[string]any{"alias": "main", "if_none_match": rev1}, mutated)
	if sc3 || rev3 == rev1 {
		t.Fatalf("mutated payload must return fresh data: rev3=%q sc3=%v", rev3, sc3)
	}
	hinted := EnrichSelfHealingError("db_execute", nil, errors.New("environment staging is read-only"), true)
	if !strings.Contains(hinted, "[HINT]") || !strings.Contains(hinted, `env="local"`) {
		t.Fatalf("expected self-healing hint, got: %s", hinted)
	}
	sig := CompactToolSignature("db_query", map[string]any{
		"required": []string{"sql"},
		"properties": map[string]any{
			"sql":   map[string]any{"type": "string"},
			"env":   map[string]any{"type": "string"},
			"alias": map[string]any{"type": "string"},
		},
	})
	if sig != "db_query(sql*, alias?, env?)" {
		t.Fatalf("unexpected compact signature: %s", sig)
	}
}

func TestEncodeTOONStrictV4SpecCompliance(t *testing.T) {
	payload := map[string]any{
		"workspace_name":  "maxkb",
		"active_plans":    []any{},
		"empty_nested":    map[string]any{},
		"command_hint":    "run <command> & check",
		"leading_zero_id": "05",
		"active_environment": map[string]any{
			"slug":              "local",
			"guardrail_summary": []string{"data_mutate:allow", "timeout:15000ms"},
			"effective_policy": map[string]any{
				"data_mutate": "allow",
				"max_rows":    500,
			},
		},
		// 1-item uniform primitive-valued object array -> SPEC.md §9.3 Tabular Form
		"environments": []map[string]any{
			{"slug": "local", "name": "本地开发", "is_active": true, "mount_count": 12},
		},
		// Non-uniform keys (work_dir missing on first element) -> SPEC.md §9.4 List Form (NO null fabrication)
		"scripts": []map[string]any{
			{"name": "python-main", "port": 8080, "command": "poetry run python main.py dev"},
			{"name": "apps", "port": 8000, "command": "python3 manage.py runserver 0.0.0.0:8000", "work_dir": "apps"},
		},
		// Array-containing objects -> SPEC.md §9.4 List Form (NO raw [] inside CSV cells)
		"bound_servers": []map[string]any{
			{
				"alias":      "闻道开发",
				"host":       "root@192.168.96.163:22",
				"containers": []string{},
				"log_paths":  []string{"/opt/deploy/ssp-maxkb/release/data/logs"},
			},
		},
		"databases": []map[string]any{
			{"alias": "闻道开发", "kind": "postgres", "writable": false},
			{"alias": "闻道线上", "kind": "postgres", "writable": true},
		},
	}
	raw, _ := json.Marshal(payload)
	toon, rev, ok, saved := EncodeTOONPayload("project_context", nil, raw)
	if !ok || rev == "" || saved <= 0 {
		t.Fatalf("expected strict TOON v4 encoding, got ok=%v rev=%q saved=%d", ok, rev, saved)
	}
	// 1. Empty array v4 syntax: `active_plans: []` and empty object `empty_nested:`
	if !strings.Contains(toon, "active_plans: []\n") || !strings.Contains(toon, "empty_nested:\n") {
		t.Fatalf("expected v4 empty array/object syntax:\n%s", toon)
	}
	// 2. Strings containing `:` or leading-zero numbers must be quoted; `<command> &` must NOT turn into \u003c
	if !strings.Contains(toon, `"data_mutate:allow","timeout:15000ms"`) || !strings.Contains(toon, `leading_zero_id: "05"`) {
		t.Fatalf("expected SPEC.md §7 quoting on colons and numeric-like strings:\n%s", toon)
	}
	if !strings.Contains(toon, "command_hint: run <command> & check") {
		t.Fatalf("expected < and & to remain unescaped:\n%s", toon)
	}
	// 3. Single-element uniform object array uses Tabular Form
	if !strings.Contains(toon, "environments[1]{") {
		t.Fatalf("expected 1-element uniform object array to use Tabular Form:\n%s", toon)
	}
	// 4. Non-uniform scripts array uses List Form and does NOT fabricate work_dir: null
	if !strings.Contains(toon, "scripts[2]:\n") || strings.Contains(toon, "main.py,null") {
		t.Fatalf("expected non-uniform scripts to use List Form without fabricating null:\n%s", toon)
	}
	// 5. bound_servers with nested slices uses List Form
	if !strings.Contains(toon, "bound_servers[1]:\n") || !strings.Contains(toon, `host: "root@192.168.96.163:22"`) || !strings.Contains(toon, "containers: []") {
		t.Fatalf("expected bound_servers with nested arrays to use List Form:\n%s", toon)
	}
}

func makeBenchSQLPayload(n int) []byte {
	rows := make([][]any, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, []any{
			150000 + i,
			"cx-fileid-23681149",
			8,
			"生态公平视域下额尔齐斯河流域生态补偿标准研究",
			"",
			"2026-12-17T03:12:33Z",
			true,
			"针对这一难题，国际上往往从生态系统服务付费展开分析",
		})
	}
	b, _ := json.Marshal(map[string]any{
		"database":    "njt",
		"schema":      "public",
		"row_count":   n,
		"duration_ms": 19,
		"columns":     []string{"id", "paper_id", "engine", "title", "title_zh", "created_at", "published", "summary"},
		"rows":        rows,
	})
	return b
}

func BenchmarkEncodeTOONProjectContext(b *testing.B) {
	payload := map[string]any{
		"workspace_name": "maxkb",
		"cwd":            "/home/luvletter/project/git_project/ssp/maxkb",
		"active_plans":   []any{},
		"active_environment": map[string]any{
			"slug":              "local",
			"env_groups":        []string{"dev"},
			"guardrail_summary": []string{"data_mutate:allow", "process:allow", "host_exec:allow", "fs_write:allow", "timeout:15000ms", "max_rows:500"},
			"effective_policy": map[string]any{
				"data_mutate": "allow", "process_lifecycle": "allow", "host_exec": "allow",
				"fs_write": "allow", "query_timeout_ms": 15000, "max_rows": 500, "force_ro_tx": false,
			},
		},
		"databases": []map[string]any{
			{"alias": "闻道开发", "kind": "postgres", "default_schema": "njt", "is_default": true, "writable": false},
			{"alias": "闻道线上", "kind": "postgres", "default_schema": "txdev", "is_default": false, "writable": true},
		},
		"servers": []map[string]any{
			{"alias": "闻道开发", "host": "192.168.96.163", "writable": true},
			{"alias": "dedirock-vps", "host": "69.12.72.231", "writable": true},
			{"alias": "129 sandbox", "host": "192.168.105.129", "writable": true},
			{"alias": "202new_api", "host": "192.168.96.202", "writable": true},
			{"alias": "multica/openalex", "host": "192.168.105.120", "writable": true},
		},
	}
	raw, _ := json.Marshal(payload)
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _, _ = EncodeTOONPayload("project_context", nil, raw)
	}
}

func BenchmarkEncodeTOONSQL50Rows(b *testing.B) {
	raw := makeBenchSQLPayload(50)
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _, _ = EncodeTOONPayload("db_query", nil, raw)
	}
}

func BenchmarkEncodeTOONSQL500Rows(b *testing.B) {
	raw := makeBenchSQLPayload(500)
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _, _ = EncodeTOONPayload("db_query", nil, raw)
	}
}

func TestLosslessFirstPipelineAndPrecisionEscapeHatch(t *testing.T) {
	srv, _, ws := openPhase2TestServer(t)
	tok := playgroundToken(ws.ID)

	// 1. Medium tabular payload (~10.5 KB raw JSON -> ~6.2 KB TOON) MUST NOT be folded prematurely.
	mediumPayload := makeBenchSQLPayload(50)
	if len(mediumPayload) <= payloadFoldThresholdBytes {
		t.Fatalf("expected raw JSON > 8KB, got %d", len(mediumPayload))
	}
	var mediumObj any
	_ = json.Unmarshal(mediumPayload, &mediumObj)
	wireMed := srv.finalizeToolPayload("sess-med", tok, "db_query", "njt", "50 rows", nil, mediumObj)
	if wireMed.Format != WireFormatTOON || wireMed.ChunkID != "" {
		t.Fatalf("expected lossless TOON without premature folding, got format=%s chunk=%s bytes=%d", wireMed.Format, wireMed.ChunkID, wireMed.ResponseBytes)
	}

	// 2. Sandwich log preview MUST surface both startup header lines AND trailing panic lines.
	logLines := make([]string, 220)
	logLines[0] = "BOOT: starting maxkb worker v2.4"
	for i := 1; i < 218; i++ {
		logLines[i] = "INFO: routine heartbeat processing batch padding 0123456789abcdef0123456789"
	}
	logLines[218] = "Traceback (most recent call last):"
	logLines[219] = "FATAL: connection refused on pg-primary:5432"
	fullLog := strings.Join(logLines, "\n")
	_, foldEnvAny, logChunkID, _ := srv.maybeFoldPayload(tok, "docker_logs", "maxkb-web", []byte(fullLog))
	if logChunkID == "" {
		t.Fatalf("expected 220-line log to fold")
	}
	preview, _ := foldEnvAny.(map[string]any)["preview"].(string)
	if !strings.Contains(preview, "BOOT: starting maxkb worker") || !strings.Contains(preview, "FATAL: connection refused on pg-primary:5432") {
		t.Fatalf("expected sandwich preview to contain both head boot and tail fatal line, got:\n%s", preview)
	}

	// 3. Large cell precision escape hatch: 6,200-byte cell is capped with explicit truncated_cells flag on multi-row browse,
	//    and recovered 100% byte-for-byte intact when full_content=true (or limit=1).
	exactLongDoc := "HEADER_START_" + strings.Repeat("知识库分段精准原文_ABCDEF_", 220) + "_EXACT_TAIL_END"
	bigRows := make([][]any, 0, 12)
	for i := 0; i < 12; i++ {
		bigRows = append(bigRows, []any{i + 1, exactLongDoc})
	}
	bigTable := map[string]any{
		"database": "njt",
		"columns":  []string{"id", "content"},
		"rows":     bigRows,
	}
	wireBig := srv.finalizeToolPayload("sess-big", tok, "db_query", "njt", "12 rows", nil, bigTable)
	if wireBig.Format != WireFormatFolded || wireBig.ChunkID == "" {
		t.Fatalf("expected ~75KB table to fold, got format=%s", wireBig.Format)
	}

	browseRes := srv.InvokePlayground(context.Background(), ws.ID, "result_slice", map[string]any{
		"chunk_id": wireBig.ChunkID,
		"limit":    5,
	})
	browseMap := browseRes.Data.(map[string]any)
	if tc, _ := browseMap["truncated_cells"].(int); tc == 0 || browseMap["precision_hint"] == nil {
		t.Fatalf("expected explicit truncated_cells and precision_hint on capped browse, got %#v", browseMap)
	}

	fullRes := srv.InvokePlayground(context.Background(), ws.ID, "result_slice", map[string]any{
		"chunk_id":     wireBig.ChunkID,
		"offset":       3,
		"limit":        1,
		"full_content": true,
	})
	if !fullRes.OK {
		t.Fatalf("result_slice(full_content=true) failed: %s", fullRes.Error)
	}
	fullMap := fullRes.Data.(map[string]any)
	if fullMap["truncated_cells"] != nil {
		t.Fatalf("expected zero truncation with full_content=true, got %#v", fullMap["truncated_cells"])
	}
	outRows := fullMap["rows"].([][]any)
	recovered, _ := outRows[0][1].(string)
	if recovered != exactLongDoc {
		t.Fatalf("precision loss! expected %d bytes ending with _EXACT_TAIL_END, got %d bytes", len(exactLongDoc), len(recovered))
	}
}
