package dbconn

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/store"
)

func TestWithDatabaseMultiTenantSwitchingAndSafety(t *testing.T) {
	base := &store.DatabaseConfig{
		ID:            "pg-1",
		Alias:         "prod-pg",
		Kind:          "postgres",
		DBName:        "maxkb",
		DefaultSchema: "maxkb",
	}

	// Digit-prefixed tenant DB names (e.g. "14s", "536q6bsm") must be allowed and reset stale PG default_schema
	switched, err := WithDatabase(base, "14s")
	if err != nil {
		t.Fatalf("expected 14s to be allowed, got err: %v", err)
	}
	if switched.DBName != "14s" {
		t.Fatalf("expected DBName=14s, got %q", switched.DBName)
	}
	if switched.DefaultSchema != "public" {
		t.Fatalf("expected stale PG DefaultSchema reset to public, got %q", switched.DefaultSchema)
	}

	// Injection attempts must be rejected
	if _, err := WithDatabase(base, "14s; DROP DATABASE maxkb"); err == nil {
		t.Fatal("expected SQL injection database name to be rejected")
	}

	// Allowlist enforcement for tenant databases while still allowing public schema inside allowed DB
	restricted := &store.DatabaseConfig{
		ID:             "pg-2",
		Alias:          "tenant-pg",
		Kind:           "postgres",
		DBName:         "txdev",
		AllowedSchemas: []string{"txdev", "14s", "ah*"},
	}
	okDB, err := WithDatabase(restricted, "ahdx")
	if err != nil || okDB.DBName != "ahdx" {
		t.Fatalf("expected ahdx to match allowlist, got %v, %v", okDB, err)
	}
	if effSchema, err := ResolveEffectiveSchema(okDB, "public"); err != nil || effSchema != "public" {
		t.Fatalf("expected public schema allowed inside allowed PG db, got %q, %v", effSchema, err)
	}
	if _, err := WithDatabase(restricted, "billing_secret"); err == nil {
		t.Fatal("expected billing_secret to be rejected by allowlist")
	}
}

func TestNormalizeValueUUID(t *testing.T) {
	raw := [16]byte{188, 111, 152, 194, 177, 121, 17, 241, 156, 122, 250, 22, 63, 51, 226, 118}
	got, ok := normalizeValue(raw).(string)
	if !ok {
		t.Fatalf("expected string UUID, got %T", normalizeValue(raw))
	}
	want := "bc6f98c2-b179-11f1-9c7a-fa163f33e276"
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestMySQLBatchPreflight(t *testing.T) {
	m := NewManager(nil, nil)
	defer m.Close()
	cfg := &store.DatabaseConfig{Kind: "mysql"}
	for _, sql := range []string{"/* change */ ALTER TABLE t ADD a int", "CREATE TABLE t(a int)", "/*! CREATE */ INSERT INTO t VALUES (1)"} {
		_, err := m.ExecuteWriteBatch(context.Background(), cfg, "", []string{"INSERT INTO t VALUES (1)", sql})
		if err == nil || !strings.Contains(err.Error(), "statement #2 blocked") {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	cause := errors.New("duplicate")
	err := batchFailure(2, cause, errors.New("connection lost"))
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "outcome unknown") {
		t.Fatal(err)
	}
}

func TestMultiEngineDefaultsAndResolution(t *testing.T) {
	m := NewManager(nil, nil)
	defer m.Close()

	// All 7 non-Redis database drivers must be registered
	for _, kind := range []string{"postgres", "mysql", "sqlite", "clickhouse", "mssql", "oracle", "mongodb"} {
		if _, ok := m.drivers[kind]; !ok {
			t.Fatalf("expected driver %q to be registered in Manager", kind)
		}
	}

	cases := []struct {
		cfg        *store.DatabaseConfig
		wantDB     string
		wantSchema string
	}{
		{cfg: &store.DatabaseConfig{Kind: "clickhouse"}, wantDB: "default", wantSchema: "default"},
		{cfg: &store.DatabaseConfig{Kind: "mssql"}, wantDB: "master", wantSchema: "dbo"},
		{cfg: &store.DatabaseConfig{Kind: "oracle", Username: "hr"}, wantDB: "ORCL", wantSchema: "HR"},
		{cfg: &store.DatabaseConfig{Kind: "mongodb", DBName: "shop", DefaultSchema: "admin"}, wantDB: "shop", wantSchema: "shop"},
		{cfg: &store.DatabaseConfig{Kind: "mongodb"}, wantDB: "test", wantSchema: "test"},
	}
	for _, tc := range cases {
		if got := DefaultDatabaseFor(tc.cfg); got != tc.wantDB {
			t.Fatalf("%s DefaultDatabaseFor = %q, want %q", tc.cfg.Kind, got, tc.wantDB)
		}
		if got := DefaultSchemaFor(tc.cfg); got != tc.wantSchema {
			t.Fatalf("%s DefaultSchemaFor = %q, want %q", tc.cfg.Kind, got, tc.wantSchema)
		}
	}

	// SQL Server database switching resets stale schema back to dbo while respecting allowlist
	ms := &store.DatabaseConfig{
		ID:             "ms-1",
		Kind:           "mssql",
		DBName:         "master",
		DefaultSchema:  "sales",
		AllowedSchemas: []string{"app_*", "master"},
	}
	switched, err := WithDatabase(ms, "app_orders")
	if err != nil {
		t.Fatalf("expected mssql WithDatabase(app_orders) allowed, got %v", err)
	}
	if switched.DBName != "app_orders" || switched.DefaultSchema != "dbo" {
		t.Fatalf("expected DBName=app_orders & DefaultSchema=dbo, got %+v", switched)
	}
	if eff, err := ResolveEffectiveSchema(switched, "dbo"); err != nil || eff != "dbo" {
		t.Fatalf("expected dbo allowed inside mssql target DB, got %q (%v)", eff, err)
	}
	if _, err := WithDatabase(ms, "secret_hr"); err == nil {
		t.Fatal("expected mssql secret_hr rejected by allowlist")
	}
}
