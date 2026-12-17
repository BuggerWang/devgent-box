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

func TestMultiDialectReadAndWriteValidation(t *testing.T) {
	// 1. SQL Server: injects TOP (N), respects DISTINCT, leaves CTE intact, blocks dangerous procs
	q, err := ValidateReadOnlySQLForKind("mssql", "SELECT id, name FROM orders;", 150)
	if err != nil {
		t.Fatalf("mssql select failed: %v", err)
	}
	if !strings.HasPrefix(q, "SELECT TOP (150) ") {
		t.Fatalf("expected mssql TOP (150) injection, got %q", q)
	}
	qDist, err := ValidateReadOnlySQLForKind("mssql", "SELECT DISTINCT status FROM orders", 50)
	if err != nil || !strings.HasPrefix(qDist, "SELECT DISTINCT TOP (50) ") {
		t.Fatalf("expected mssql DISTINCT TOP (50), got %q (%v)", qDist, err)
	}
	qCTE, err := ValidateReadOnlySQLForKind("mssql", "WITH recent AS (SELECT id FROM orders) SELECT * FROM recent", 50)
	if err != nil || strings.Contains(qCTE, "LIMIT ") {
		t.Fatalf("expected mssql CTE preserved without LIMIT, got %q (%v)", qCTE, err)
	}
	if _, err := ValidateReadOnlySQLForKind("mssql", "SELECT * FROM orders; EXEC xp_cmdshell 'whoami'", 50); err == nil {
		t.Fatal("expected mssql xp_cmdshell blocked")
	}

	// 2. Oracle: strips semicolon, never appends LIMIT, blocks UTL_FILE/UTL_HTTP
	qOra, err := ValidateReadOnlySQLForKind("oracle", "SELECT 1 FROM DUAL;", 100)
	if err != nil {
		t.Fatalf("oracle select failed: %v", err)
	}
	if strings.Contains(strings.ToUpper(qOra), "LIMIT") || strings.HasSuffix(qOra, ";") {
		t.Fatalf("expected oracle query without LIMIT or trailing semicolon, got %q", qOra)
	}
	if _, err := ValidateReadOnlySQLForKind("oracle", "SELECT UTL_HTTP.REQUEST('http://127.0.0.1') FROM DUAL", 100); err == nil {
		t.Fatal("expected oracle UTL_HTTP blocked")
	}

	// 3. ClickHouse: appends LIMIT unless FORMAT/SETTINGS present; blocks multi-statement tx batches
	qCH, err := ValidateReadOnlySQLForKind("clickhouse", "SELECT count() FROM events", 100)
	if err != nil || !strings.HasSuffix(qCH, "LIMIT 100") {
		t.Fatalf("expected clickhouse LIMIT 100, got %q (%v)", qCH, err)
	}
	qCHSettings, err := ValidateReadOnlySQLForKind("clickhouse", "SELECT * FROM events SETTINGS max_threads=2", 100)
	if err != nil || strings.HasSuffix(qCHSettings, "LIMIT 100") {
		t.Fatalf("expected clickhouse SETTINGS clause preserved without trailing LIMIT, got %q (%v)", qCHSettings, err)
	}
	if _, err := ValidateWriteQueryForKind("clickhouse", "INSERT INTO events VALUES (1)", 2); err == nil {
		t.Fatal("expected clickhouse multi-statement batch to be rejected")
	}

	// 4. MongoDB: supports JSON & shell shorthand, blocks $out/$merge/$where, requires filter on update/delete, blocks multi-op batches
	qMongoShell, err := ValidateReadOnlySQLForKind("mongodb", `db.users.find({"role": "admin"})`, 80)
	if err != nil || !strings.Contains(qMongoShell, `"collection":"users"`) {
		t.Fatalf("expected mongo shell shorthand normalized to JSON, got %q (%v)", qMongoShell, err)
	}
	for _, bad := range []string{
		`{"collection":"users","pipeline":[{"$match":{}},{"$out":"evil"}]}`,
		`{"collection":"users","pipeline":[{"$merge":{"into":"evil"}}]}`,
		`{"collection":"users","filter":{"$where":"sleep(5000)"}}`,
	} {
		if _, err := ValidateReadOnlySQLForKind("mongodb", bad, 50); err == nil {
			t.Fatalf("expected dangerous mongo query %q blocked", bad)
		}
	}
	if _, err := ValidateWriteQueryForKind("mongodb", `{"collection":"users","op":"deleteMany","filter":{}}`, 1); err == nil {
		t.Fatal("expected mongo deleteMany with empty filter blocked")
	}
	if _, err := ValidateWriteQueryForKind("mongodb", `{"collection":"users","op":"updateOne","filter":{"_id":"1"},"update":{"$set":{"ok":true}}}`, 1); err != nil {
		t.Fatalf("expected safe mongo updateOne allowed, got %v", err)
	}
	if _, err := ValidateWriteQueryForKind("mongodb", `{"collection":"users","op":"insertOne","document":{"a":1}}`, 2); err == nil {
		t.Fatal("expected mongo multi-statement batch rejected")
	}

	// 5. Redaction covers new DB URI schemes
	for _, uri := range []string{
		"clickhouse://default:SecretCH99@10.0.0.2:9000/default",
		"sqlserver://sa:SecretMS99@10.0.0.3:1433?database=app",
		"oracle://system:SecretOra99@10.0.0.4:1521/ORCL",
		"mongodb+srv://root:SecretMongo99@cluster.local/app?authSource=admin",
	} {
		red, hits := RedactSecrets(uri)
		if hits == 0 || strings.Contains(red, "Secret") {
			t.Fatalf("expected password redacted in %q, got %q (hits=%d)", uri, red, hits)
		}
	}
}
