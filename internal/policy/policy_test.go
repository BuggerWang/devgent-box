package policy

import (
	"strings"
	"testing"
)

func TestValidateReadOnlySQL(t *testing.T) {
	q, err := ValidateReadOnlySQL("SELECT id, name FROM orders WHERE status = 'PAID';", 100)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasSuffix(q, "LIMIT 100") {
		t.Fatalf("expected auto LIMIT 100, got %q", q)
	}
	if _, err := ValidateReadOnlySQL("PRAGMA table_info(orders)", 100); err != nil {
		t.Fatalf("expected read-only pragma allowed, got %v", err)
	}

	blocked := []string{
		"DELETE FROM orders WHERE id = 1",
		"SELECT 1; DROP TABLE orders",
		"UPDATE users SET role='admin'",
		"WITH x AS (DELETE FROM orders RETURNING *) SELECT * FROM x",
		"EXPLAIN ANALYZE SELECT * FROM orders",
		"SELECT pg_read_file('/etc/passwd')",
		"SELECT pg_sleep(10)",
		"PRAGMA writable_schema = ON",
		"SELECT * FROM users INTO OUTFILE '/tmp/x'",
	}
	for _, sql := range blocked {
		if _, err := ValidateReadOnlySQL(sql, 100); err == nil {
			t.Fatalf("expected blocked SQL for %q", sql)
		}
	}
}

func TestValidateSSHCommand(t *testing.T) {
	if err := ValidateSSHCommand("rm -rf /var/log/app", false, "denylist", nil); err == nil {
		t.Fatal("expected rm -rf to be blocked")
	}
	if err := ValidateSSHCommand("tail -n 50 /var/log/app.log | grep ERROR", true, "denylist", nil); err != nil {
		t.Fatalf("expected read-only pipeline allowed, got %v", err)
	}
	blockedRO := []string{
		"docker rm -f order-api",
		"docker inspect order-api",
		"env",
		"ls / && id",
		"ls /\nid",
		"find /tmp -exec rm {} \\;",
		"sed -i 's/a/b/g' /tmp/foo",
		"awk 'BEGIN{system(\"id\")}'",
		"cat /srv/app/.env",
	}
	for _, cmd := range blockedRO {
		if err := ValidateSSHCommand(cmd, true, "denylist", nil); err == nil {
			t.Fatalf("expected read-only command %q to be blocked", cmd)
		}
	}
}

func TestValidateAllowedPathAndSensitiveFiles(t *testing.T) {
	if _, err := ValidateSafeRemoteFile("/var/log/order/app.log", []string{"/var/log/order"}); err != nil {
		t.Fatalf("expected allowed path, got %v", err)
	}
	if _, err := ValidateSafeRemoteFile("/var/log/order/../../etc/passwd", []string{"/var/log/order"}); err == nil {
		t.Fatal("expected path traversal blocked")
	}
	for _, p := range []string{"/var/log/order/.env", "/var/log/order/.env.prod", "/var/log/order/server.pem", "/var/log/order/id_rsa"} {
		if _, err := ValidateSafeRemoteFile(p, []string{"/var/log/order"}); err == nil {
			t.Fatalf("expected sensitive file %q blocked", p)
		}
	}
	if _, err := ValidateSafeRemoteFile("/var/log/order/.env.example", []string{"/var/log/order"}); err != nil {
		t.Fatalf("expected .env.example allowed, got %v", err)
	}
}

func TestValidateSchemaAndSearchIndex(t *testing.T) {
	if err := ValidateSchemaName("tenant_acme_01", []string{"tenant_*", "public"}); err != nil {
		t.Fatalf("expected tenant_acme_01 allowed, got %v", err)
	}
	if err := ValidateSchemaName("billing_secret", []string{"tenant_*", "public"}); err == nil {
		t.Fatal("expected billing_secret blocked by allowlist")
	}
	if err := ValidateSearchIndex("orders-2026.*", []string{"orders-*"}); err != nil {
		t.Fatalf("expected orders-2026.* allowed, got %v", err)
	}
	if err := ValidateSearchIndex("../_cluster/settings", nil); err == nil {
		t.Fatal("expected traversal index blocked")
	}
	if err := ValidateESQueryDSL(`{"script_fields":{"x":{"script":"1+1"}}}`); err == nil {
		t.Fatal("expected script_fields blocked")
	}
}

func TestRedactSecrets(t *testing.T) {
	raw := "Connecting to postgres://admin:SuperSecret123@10.0.0.1:5432/prod with key sk-proj-1234567890abcdefghijklmnop"
	redacted, hits := RedactSecrets(raw)
	if hits < 2 {
		t.Fatalf("expected >=2 redactions, got %d (%q)", hits, redacted)
	}
	if strings.Contains(redacted, "SuperSecret123") || strings.Contains(redacted, "sk-proj-1234567890") {
		t.Fatalf("secrets leaked in redacted output: %q", redacted)
	}
}

func TestValidateSafeLocalPath(t *testing.T) {
	if _, err := ValidateSafeLocalPath("/tmp/app-release.tar.gz"); err != nil {
		t.Fatalf("expected /tmp/app-release.tar.gz allowed, got %v", err)
	}
	blocked := []string{
		"",
		"~/.ssh/id_rsa",
		"~/.ssh/config",
		"~/.devgent-box/master.key",
		"~/.devgent-box/hub.db",
		"/tmp/project/.env",
		"/tmp/project/.env.production",
		"/tmp/certs/server.pem",
		"/etc/shadow",
	}
	for _, p := range blocked {
		if _, err := ValidateSafeLocalPath(p); err == nil {
			t.Fatalf("expected local path %q to be blocked, but was allowed", p)
		}
	}
}
