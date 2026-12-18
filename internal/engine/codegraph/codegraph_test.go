package codegraph

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestMultiLanguageCodeGraphAndFTS5(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/demo\n\ngo 1.24\n")
	mustWrite("internal/auth/service.go", `package auth

type AuthService struct{}

func VerifySessionToken(token string) bool {
	return token != ""
}
`)
	mustWrite("cmd/api/main.go", `package main

import "example.com/demo/internal/auth"

func StartGateway() {
	_ = auth.VerifySessionToken("abc")
}
`)
	mustWrite("web/src/api/client.ts", `export interface UserProfile {
  id: string;
}
export function fetchUserProfile(id: string): Promise<UserProfile> {
  return fetch('/api/users/' + id).then(r => r.json());
}
`)
	mustWrite("web/src/pages/Dashboard.vue", `<template><div>hi</div></template>
<script setup lang="ts">
import { fetchUserProfile } from '../api/client';
export function loadDashboardData() {
  return fetchUserProfile('1');
}
</script>
`)
	mustWrite("scripts/sync_orders.py", `class OrderSynchronizer:
    def sync_daily_orders(self, tenant_id):
        return tenant_id
`)
	mustWrite("java/OrderController.java", `package com.acme.orders;
public class OrderController {
    public String getOrderById(String id) {
        return id;
    }
}
`)

	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	eng, err := NewEngine(st.DB())
	if err != nil {
		t.Fatalf("NewEngine failed: %v", err)
	}

	ov, err := eng.IndexWorkspace(context.Background(), "ws_1", dir, true)
	if err != nil {
		t.Fatalf("IndexWorkspace failed: %v", err)
	}
	if ov.IndexedFiles < 6 {
		t.Fatalf("expected at least 6 indexed files, got %d", ov.IndexedFiles)
	}
	if ov.TotalSymbols < 6 {
		t.Fatalf("expected multi-language symbols extracted, got %d", ov.TotalSymbols)
	}

	// Verify Go + TS + Vue + Python + Java symbols are searchable via local fast-context
	for _, q := range []string{"VerifySessionToken", "fetchUserProfile", "loadDashboardData", "sync_daily_orders", "OrderController"} {
		res, err := eng.Search("ws_1", q, "", "", 10)
		if err != nil {
			t.Fatalf("Search %q failed: %v", q, err)
		}
		if len(res.Hits) == 0 {
			t.Fatalf("expected hits for %q across multi-language repo, got 0", q)
		}
	}

	// Verify dependency edge from cmd/api/main.go -> internal/auth/service.go and Vue -> client.ts
	authDet, err := eng.GetFileDetail("ws_1", "internal/auth/service.go")
	if err != nil || authDet == nil {
		t.Fatalf("GetFileDetail failed: %v", err)
	}
	if len(authDet.ImportedBy) == 0 {
		t.Fatalf("expected internal/auth/service.go to be imported by cmd/api/main.go, got %+v", authDet)
	}

	clientDet, err := eng.GetFileDetail("ws_1", "web/src/api/client.ts")
	if err != nil || clientDet == nil || len(clientDet.ImportedBy) == 0 {
		t.Fatalf("expected web/src/api/client.ts to be imported by Dashboard.vue, got %+v", clientDet)
	}

	// Incremental re-index should skip unchanged files
	ov2, err := eng.IndexWorkspace(context.Background(), "ws_1", dir, false)
	if err != nil {
		t.Fatalf("incremental IndexWorkspace failed: %v", err)
	}
	if ov2.ReparsedFiles != 0 {
		t.Fatalf("expected 0 reparsed files on unchanged workspace, got %d", ov2.ReparsedFiles)
	}
}

// Cancel at a deterministic walk checkpoint, without racing the filesystem.
type cancelDuringScan struct {
	context.Context
	cancel context.CancelFunc
	checks atomic.Int32
}

func (c *cancelDuringScan) Err() error {
	if c.checks.Add(1) == 4 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestIndexWorkspacePreservesLastSnapshot(t *testing.T) {
	root := t.TempDir()
	eng, db, err := OpenStandalone(filepath.Join(t.TempDir(), "graph.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package demo\nfunc OriginalFunction() {}\n")
	write("b.go", "package demo\nfunc AnotherFunction() {}\n")
	if _, err := eng.IndexWorkspace(ctx, "ws", root, false); err != nil {
		t.Fatal(err)
	}
	write("a.go", "package demo\nfunc ReplacementFunction() {}\n")
	checkSnapshot := func() {
		t.Helper()
		ov, err := eng.GetOverview("ws")
		if err != nil || ov.IndexedFiles != 2 {
			t.Fatalf("expected two original files, got %d, err=%v", ov.IndexedFiles, err)
		}
		res, err := eng.Search("ws", "OriginalFunction", "", "", 5)
		if err != nil || len(res.Hits) == 0 {
			t.Fatalf("original symbol missing: %v", err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := eng.IndexWorkspace(canceled, "ws", root, false); err != context.Canceled {
		t.Errorf("canceled refresh: %v", err)
	}
	checkSnapshot()
	mid, stop := context.WithCancel(ctx)
	defer stop()
	if _, err := eng.IndexWorkspace(&cancelDuringScan{Context: mid, cancel: stop}, "ws", root, true); err != context.Canceled {
		t.Errorf("interrupted rebuild: %v", err)
	}
	checkSnapshot()
	if _, err := eng.IndexWorkspace(ctx, "ws", filepath.Join(root, "missing"), false); err == nil {
		t.Error("missing root accepted")
	}
	checkSnapshot()
	if _, err := db.Exec("CREATE TRIGGER fail_rank BEFORE UPDATE OF rank ON cg_files BEGIN SELECT RAISE(ABORT, 'rank failure'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.IndexWorkspace(ctx, "ws", root, false); err == nil {
		t.Error("rank error ignored")
	}
	checkSnapshot()
	if _, err := db.Exec("DROP TRIGGER fail_rank"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "b.go")); err != nil {
		t.Fatal(err)
	}
	ov, err := eng.IndexWorkspace(ctx, "ws", root, false)
	if err != nil || ov.IndexedFiles != 1 || ov.ReparsedFiles != 1 {
		t.Fatalf("recovery: %+v, err=%v", ov, err)
	}
	for query, want := range map[string]int{"OriginalFunction": 0, "AnotherFunction": 0, "ReplacementFunction": 1} {
		res, err := eng.Search("ws", query, "", "", 5)
		if err != nil || len(res.Hits) != want {
			t.Errorf("search %s: %d hits, want %d, err=%v", query, len(res.Hits), want, err)
		}
	}
}

func TestIndexFreshnessAndReadIsolation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", output, err)
		}
	}
	git("init", "-b", "main")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("module.go", "package demo\nfunc OnMain() {}\n")
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-m", "base")
	git("checkout", "-b", "feature")
	write("module.go", "package demo\nfunc OnFeature() {}\n")
	git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-am", "feature")
	write("empty.go", "")
	write("blob.go", "abc\x00def")
	write("ignored.txt", "skip")
	eng, db, err := OpenStandalone(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check := func(query string, refresh bool) SearchResult {
		t.Helper()
		if err := eng.EnsureIndex(ctx, "ws", root, refresh); err != nil {
			t.Fatal(err)
		}
		res, err := eng.Search("ws", query, "go", "module", 10)
		if err != nil || len(res.Hits) != 1 || res.Hits[0].Symbol != query {
			t.Fatalf("%+v %v", res, err)
		}
		return res
	}
	a := check("OnFeature", false)
	if a.Skipped["binary"] != 1 || a.Skipped["empty_or_special"] != 1 || a.Skipped["unsupported"] != 1 {
		t.Fatal(a.Skipped)
	}
	if check("OnFeature", false).CheckedAt != a.CheckedAt {
		t.Fatal("unexpected rescan")
	}
	git("checkout", "main")
	b := check("OnMain", false)
	if b.Revision == a.Revision {
		t.Fatal("old branch")
	}
	write("module.go", "package demo\nfunc UnsavedEdit() {}\n")
	check("UnsavedEdit", true)
	write("module.go", "package demo\nfunc LongerLocalEdit() {}\n")
	if _, err := db.Exec("UPDATE cg_status SET status=json_set(status,'$.checked_at','2000-01-01T00:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	check("LongerLocalEdit", false)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM cg_files"); err != nil {
		t.Fatal(err)
	}
	read, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	res, err := eng.SearchContext(read, "ws", "LongerLocalEdit", "", "", 5)
	if err != nil || len(res.Hits) == 0 || res.Hits[0].MatchType != "symbol" {
		t.Fatalf("uncommitted snapshot: %+v %v", res, err)
	}
	cancel()
	if _, err := eng.SearchContext(read, "ws", "LongerLocalEdit", "", "", 5); err != context.Canceled {
		t.Fatalf("cancel: %v", err)
	}
}

func TestIndexWorkspaceOver5000FileLimit(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	// Create 5,005 tiny markdown files across 25 subdirectories so walk + FTS5 completes rapidly
	const totalFiles = 5005
	for i := 0; i < totalFiles; i++ {
		sub := filepath.Join(root, "docs", string(rune('a'+(i%25))))
		if i < 25 {
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		fp := filepath.Join(sub, "note_"+itoaTest(i)+".md")
		if err := os.WriteFile(fp, []byte("# Note\nalpha_limit_probe\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	eng, db, err := OpenStandalone(filepath.Join(t.TempDir(), "limit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ov, err := eng.IndexWorkspace(ctx, "ws_limit", root, true)
	if err != nil {
		t.Fatalf("IndexWorkspace over limit failed: %v", err)
	}
	if ov.IndexedFiles != maxIndexedFiles || !ov.LimitReached || !ov.Truncated || ov.FileLimit != maxIndexedFiles {
		t.Fatalf("expected cap=%d truncated=true limit_reached=true, got %+v", maxIndexedFiles, ov)
	}

	sr, err := eng.Search("ws_limit", "alpha_limit_probe", "", "", 5)
	if err != nil {
		t.Fatalf("Search on truncated index failed: %v", err)
	}
	if !sr.Truncated || len(sr.Hits) == 0 {
		t.Fatalf("expected search result to report truncated=true with hits, got %+v", sr)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	pos := len(buf)
	for n > 0 {
		pos--
		buf[pos] = byte('0' + (n % 10))
		n /= 10
	}
	return string(buf[pos:])
}

func TestGetFileCatalog(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/cat\n\ngo 1.24\n")
	write("internal/core/store.go", "package core\nfunc LoadConfig() string { return \"ok\" }\n")
	write("cmd/app/main.go", "package main\nimport \"example.com/cat/internal/core\"\nfunc main() { _ = core.LoadConfig() }\n")

	eng, db, err := OpenStandalone(filepath.Join(t.TempDir(), "cat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := eng.IndexWorkspace(context.Background(), "ws_cat", dir, true); err != nil {
		t.Fatalf("IndexWorkspace failed: %v", err)
	}
	cat, err := eng.GetFileCatalog("ws_cat")
	if err != nil {
		t.Fatalf("GetFileCatalog failed: %v", err)
	}
	if cat.TotalFiles < 2 || len(cat.Files) != cat.TotalFiles {
		t.Fatalf("expected >=2 files in catalog, got %+v", cat)
	}
	if cat.TotalEdges == 0 || len(cat.Edges) == 0 {
		t.Fatalf("expected resolved edges in catalog, got %+v", cat)
	}
}
