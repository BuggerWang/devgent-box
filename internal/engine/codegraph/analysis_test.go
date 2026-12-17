package codegraph

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGraphIntelligenceSuite(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s (%v)", args, string(out), err)
		}
	}

	git("init", "-b", "main")
	write("go.mod", "module example.com/shop\n\ngo 1.24\n")
	write("internal/store/orders.go", `package store

type OrderRecord struct {
	ID string
}

func LoadOrderByID(id string) OrderRecord {
	_ = "SELECT id, amount FROM orders WHERE id = ?"
	return OrderRecord{ID: id}
}
`)
	write("internal/store/orders_test.go", `package store

import "testing"

func TestLoadOrderByID(t *testing.T) {
	_ = LoadOrderByID("1")
}
`)
	write("internal/service/checkout.go", `package service

import "example.com/shop/internal/store"

func ProcessCheckout(orderID string) string {
	rec := store.LoadOrderByID(orderID)
	return rec.ID
}
`)
	write("cmd/server/main.go", `package main

import "example.com/shop/internal/service"

func HandleCheckoutHTTP() {
	_ = service.ProcessCheckout("ord_1")
}
`)
	write("web/src/types/order.ts", `export interface OrderDTO {
  id: string;
}
`)
	write("migrations/001_orders.sql", `CREATE TABLE orders (id TEXT PRIMARY KEY, amount INT);`)

	git("add", ".")
	git("-c", "user.name=Dev", "-c", "user.email=dev@example.com", "commit", "-m", "initial commit")

	// Create 2 co-change commits modifying internal/store/orders.go and web/src/types/order.ts together
	// (no static import between Go and TS — tests hidden Git co-change fusion!)
	for i, suffix := range []string{"v2", "v3"} {
		write("internal/store/orders.go", `package store

type OrderRecord struct {
	ID string
	Tag string
}

func LoadOrderByID(id string) OrderRecord {
	_ = "SELECT id, amount FROM orders WHERE id = ?"
	return OrderRecord{ID: id, Tag: "`+suffix+`"}
}
`)
		write("web/src/types/order.ts", `export interface OrderDTO {
  id: string;
  tag: "`+suffix+`";
}
`)
		git("-c", "user.name=Dev", "-c", "user.email=dev@example.com", "commit", "-am", "sync order schema "+string(rune('1'+i)))
	}

	eng, db, err := OpenStandalone(filepath.Join(t.TempDir(), "cg.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := eng.IndexWorkspace(ctx, "ws", root, true); err != nil {
		t.Fatalf("IndexWorkspace: %v", err)
	}

	// 1. Explainable Search (why_matched, symbol_id, line_range, multi-token, suggested_keywords)
	sr, err := eng.SearchContext(ctx, "ws", "LoadOrderByID", "", "", 10)
	if err != nil || len(sr.Hits) == 0 {
		t.Fatalf("expected hits for LoadOrderByID, got %+v err=%v", sr, err)
	}
	top := sr.Hits[0]
	if top.SymbolID != "go://internal/store/orders.go#LoadOrderByID" {
		t.Fatalf("unexpected symbol_id: %q", top.SymbolID)
	}
	if !strings.HasPrefix(top.LineRange, "L") {
		t.Fatalf("expected line_range, got %q", top.LineRange)
	}
	if len(top.WhyMatched) == 0 || top.WhyMatched[0] != "exact_symbol_match" {
		t.Fatalf("expected exact_symbol_match in why_matched, got %v", top.WhyMatched)
	}
	if top.Confidence < 0.95 {
		t.Fatalf("expected high confidence for exact symbol, got %v", top.Confidence)
	}

	// Multi-token natural-language search
	mt, err := eng.SearchContext(ctx, "ws", "checkout process order", "", "", 10)
	if err != nil || len(mt.Hits) == 0 {
		t.Fatalf("expected multi-token hits, got %+v err=%v", mt, err)
	}

	// 2. FileDetail with numeric edge confidence & tiers
	det, err := eng.GetFileDetail("ws", "internal/store/orders.go")
	if err != nil || det == nil {
		t.Fatalf("GetFileDetail: %v", err)
	}
	if len(det.IncomingDetails) == 0 || det.IncomingDetails[0].Confidence <= 0 || det.IncomingDetails[0].Tier == "" {
		t.Fatalf("expected incoming_details with confidence/tier, got %+v", det.IncomingDetails)
	}

	// 3. TracePath (2-hop: cmd/server/main.go -> internal/service/checkout.go -> internal/store/orders.go)
	tp, err := eng.TracePath(ctx, "ws", "HandleCheckoutHTTP", "LoadOrderByID", 5)
	if err != nil {
		t.Fatalf("TracePath: %v", err)
	}
	if tp.Direction != "forward" || len(tp.Paths) == 0 || tp.Paths[0].Length != 2 {
		t.Fatalf("expected 2-hop forward path, got %+v", tp)
	}
	// Reverse direction detection
	tpRev, err := eng.TracePath(ctx, "ws", "internal/store/orders.go", "cmd/server/main.go", 5)
	if err != nil || tpRev.Direction != "reverse" || len(tpRev.Paths) == 0 {
		t.Fatalf("expected reverse path fallback, got %+v err=%v", tpRev, err)
	}

	// 4. Multi-hop Impact + Related Tests + Hidden Git Co-Change + Risk Score
	imp, err := eng.AnalyzeImpact(ctx, "ws", root, "internal/store/orders.go", 3)
	if err != nil || imp == nil {
		t.Fatalf("AnalyzeImpact: %v", err)
	}
	if imp.DirectCallers < 1 || imp.IndirectCallers < 1 {
		t.Fatalf("expected both direct and indirect callers, got direct=%d indirect=%d impacted=%+v", imp.DirectCallers, imp.IndirectCallers, imp.ImpactedFiles)
	}
	if len(imp.RelatedTests) == 0 || imp.RelatedTests[0] != "internal/store/orders_test.go" {
		t.Fatalf("expected orders_test.go in related_tests, got %v", imp.RelatedTests)
	}
	foundCoChange := false
	for _, cc := range imp.CoChangedFiles {
		if cc.Path == "web/src/types/order.ts" && !cc.StaticEdge && cc.Count >= 2 {
			foundCoChange = true
		}
	}
	if !foundCoChange {
		t.Fatalf("expected hidden Git co-change web/src/types/order.ts, got %+v", imp.CoChangedFiles)
	}
	if imp.RiskScore <= 0 || len(imp.RiskFactors) == 0 {
		t.Fatalf("expected risk score & factors, got score=%d factors=%v", imp.RiskScore, imp.RiskFactors)
	}

	// 5. Lightweight FRAS Constraints + Live Drift Detection (`stale`)
	saved, err := eng.SaveConstraint(ctx, ConstraintItem{
		WorkspaceID: "ws",
		Target:      "internal/store/orders.go",
		TargetType:  "file",
		Summary:     "订单表仓储层",
		Constraints: "禁止拼接原始 SQL；所有查询必须带租户过滤",
		APIContract: "LoadOrderByID(id) -> OrderRecord",
		Author:      "test",
	})
	if err != nil || saved.Stale {
		t.Fatalf("SaveConstraint failed: %+v err=%v", saved, err)
	}
	// Modify file + bump mtime + reindex -> constraint must flip to stale=true
	time.Sleep(15 * time.Millisecond)
	write("internal/store/orders.go", `package store

type OrderRecord struct {
	ID string
	Tag string
	Updated bool
}

func LoadOrderByID(id string) OrderRecord {
	_ = "SELECT id, amount FROM orders WHERE id = ?"
	return OrderRecord{ID: id, Tag: "v4", Updated: true}
}
`)
	if _, err := eng.IndexWorkspace(ctx, "ws", root, false); err != nil {
		t.Fatalf("reindex after edit: %v", err)
	}
	cs, err := eng.ListConstraints(ctx, "ws", "internal/store/orders.go")
	if err != nil || len(cs) != 1 || !cs[0].Stale {
		t.Fatalf("expected constraint to become stale after file edit, got %+v err=%v", cs, err)
	}

	// 6. Database Table <-> Code Linkage
	tbl, err := eng.FindTableReferences(ctx, "ws", "public.orders", 10)
	if err != nil {
		t.Fatalf("FindTableReferences: %v", err)
	}
	if tbl.Normalized != "orders" || tbl.TotalMatches < 2 {
		t.Fatalf("expected >=2 code references to orders table, got %+v", tbl)
	}
	roles := map[string]bool{}
	for _, ref := range tbl.References {
		roles[ref.Role] = true
	}
	if !roles["sql_query"] || !roles["migration"] {
		t.Fatalf("expected sql_query and migration roles for orders table, got %+v", tbl.References)
	}

	// 7. Token-Aware CodeContextPack (lightweight vs snippets)
	litePack, err := eng.BuildContextPack(ctx, "ws", root, ContextPackRequest{
		Query:           "LoadOrderByID checkout",
		TokenBudget:     4000,
		IncludeSnippets: false,
		IncludeTests:    true,
		IncludeHistory:  true,
		ExternalRules:   []ExternalRule{{ScopeGlob: "internal/store/**", Content: "所有 SQL 必须参数化"}},
	})
	if err != nil {
		t.Fatalf("BuildContextPack lightweight: %v", err)
	}
	if litePack.Mode != "lightweight" || len(litePack.Entries) == 0 {
		t.Fatalf("unexpected lightweight pack: %+v", litePack)
	}
	if len(litePack.Entries[0].Snippets) != 0 {
		t.Fatalf("lightweight mode should not inline source snippets")
	}
	if litePack.StaleConstraints < 1 || len(litePack.MatchedRules) == 0 {
		t.Fatalf("expected stale constraint count & matched external rule, got stale=%d rules=%+v", litePack.StaleConstraints, litePack.MatchedRules)
	}

	snipPack, err := eng.BuildContextPack(ctx, "ws", root, ContextPackRequest{
		Query:           "LoadOrderByID",
		TokenBudget:     3000,
		IncludeSnippets: true,
		IncludeTests:    true,
	})
	if err != nil {
		t.Fatalf("BuildContextPack snippets: %v", err)
	}
	if snipPack.Mode != "snippets" || len(snipPack.Entries) == 0 || len(snipPack.Entries[0].Snippets) == 0 {
		t.Fatalf("expected code snippets in snippets mode, got %+v", snipPack)
	}
}
