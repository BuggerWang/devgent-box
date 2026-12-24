package policy

import "testing"

func TestNormalizeWriteSQLBatch_MigrationScript(t *testing.T) {
	script := `
-- Add psychology skills migration
BEGIN;

/* Insert category with semicolon inside string */
INSERT INTO skill_type (type_name, seq) VALUES ('心理学;测试', 100);

INSERT INTO skill (name, body) VALUES ('ddm', $$line1; line2$$);

-- Trailing comment
COMMIT;
`
	got := NormalizeWriteSQLBatch("postgres", script, nil)
	if len(got) != 2 {
		t.Fatalf("expected 2 executable statements, got %d: %#v", len(got), got)
	}
	for i, st := range got {
		if _, err := ValidateWriteQueryForKind("postgres", st, len(got)); err != nil {
			t.Fatalf("statement #%d should validate cleanly, got err=%v sql=%q", i+1, err, st)
		}
	}
}

func TestNormalizeWriteSQLBatch_StripsTxWrappersInArray(t *testing.T) {
	stmts := []string{
		"-- header comment",
		"BEGIN;",
		"INSERT INTO items (name) VALUES ('a');",
		"UPDATE items SET name = 'b' WHERE id = 1;",
		"COMMIT",
	}
	got := NormalizeWriteSQLBatch("mysql", "", stmts)
	if len(got) != 2 {
		t.Fatalf("expected 2 statements after stripping comments & BEGIN/COMMIT, got %d: %#v", len(got), got)
	}
}

func TestNormalizeWriteSQLBatch_NonTxDialectsPreserved(t *testing.T) {
	raw := "INSERT INTO t VALUES (1); INSERT INTO t VALUES (2);"
	got := NormalizeWriteSQLBatch("clickhouse", raw, nil)
	if len(got) != 1 || got[0] != raw {
		t.Fatalf("expected clickhouse raw string preserved for strict validation, got %#v", got)
	}
	if _, err := ValidateWriteQueryForKind("clickhouse", got[0], 1); err == nil {
		t.Fatalf("expected clickhouse multi-statement raw SQL to remain rejected")
	}
}
