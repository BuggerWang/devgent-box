package dbconn

import (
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
