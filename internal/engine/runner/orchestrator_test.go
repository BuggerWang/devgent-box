package runner

import (
	"testing"

	"github.com/BuggerWang/devgent-box/internal/kit"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func TestTopoLayersAndCycleDetection(t *testing.T) {
	svcs := []store.ProjectService{
		{ID: "svc_web", Name: "web", DependsOn: []string{"api"}},
		{ID: "svc_api", Name: "api", DependsOn: []string{"db", "redis"}},
		{ID: "svc_db", Name: "db"},
		{ID: "svc_redis", Name: "redis"},
	}

	waves, err := TopoLayers(svcs)
	if err != nil {
		t.Fatalf("TopoLayers failed: %v", err)
	}
	if len(waves) != 3 {
		t.Fatalf("expected 3 waves, got %d", len(waves))
	}
	if len(waves[0]) != 2 || waves[1][0].Name != "api" || waves[2][0].Name != "web" {
		t.Fatalf("unexpected wave layout: %+v", waves)
	}

	// Cycle detection
	cyclic := []store.ProjectService{
		{ID: "a", Name: "a", DependsOn: []string{"b"}},
		{ID: "b", Name: "b", DependsOn: []string{"a"}},
	}
	if _, err := TopoLayers(cyclic); err == nil {
		t.Fatal("expected cycle error")
	}
}

func TestClassifyLogAndAIErrorClusters(t *testing.T) {
	// Uvicorn writes INFO to stderr; must NOT be misclassified as error.
	if lvl, _ := classifyLogLine("stderr", "INFO:     Uvicorn running on http://127.0.0.1:8000"); lvl != "info" {
		t.Fatalf("expected info for stderr INFO log, got %q", lvl)
	}
	lvl, tid := classifyLogLine("stderr", `ERROR: failed to query user trace_id=abc123456`)
	if lvl != "error" || tid != "abc123456" {
		t.Fatalf("expected error+trace_id, got lvl=%q tid=%q", lvl, tid)
	}

	mgr := NewManager(nil)
	inst := &procInstance{
		service: store.ProjectService{ID: "svc_1", Name: "api"},
		status:  "running",
		logs:    kit.NewRingBuffer[LogLine](100, 64*1024, func(l LogLine) int { return len(l.Text) }),
	}
	inst.appendLog("stdout", "INFO: booting api server")
	inst.appendLog("stderr", "ERROR: connection refused to postgres port 5432 trace_id=req_1001")
	inst.appendLog("stdout", "INFO: retrying query")
	inst.appendLog("stderr", "ERROR: connection refused to postgres port 5432 trace_id=req_1002")
	mgr.procs["svc_1"] = inst

	rep := mgr.ErrorClusters("svc_1", 1, 5)
	if rep.ErrorLines != 2 || len(rep.Clusters) != 1 || rep.Clusters[0].Count != 2 {
		t.Fatalf("expected 2 errors collapsed into 1 cluster, got %+v", rep)
	}
	if len(rep.Clusters[0].Context) < 2 {
		t.Fatalf("expected +/- context lines, got %+v", rep.Clusters[0].Context)
	}
}
