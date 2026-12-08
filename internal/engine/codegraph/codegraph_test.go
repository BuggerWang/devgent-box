package codegraph

import (
	"context"
	"os"
	"path/filepath"
	"testing"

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
