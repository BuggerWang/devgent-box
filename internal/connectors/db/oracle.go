package dbconn

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/store"
)

type oracleDriver struct {
	pools *connPoolHub
}

func (d oracleDriver) Ping(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (string, error) {
	db, release, err := d.pools.getOracle(cfg, dialer)
	if err != nil {
		return "", err
	}
	defer release()
	var banner string
	if err := db.QueryRowContext(ctx, "SELECT BANNER FROM V$VERSION WHERE ROWNUM = 1").Scan(&banner); err != nil {
		// Fallback for restricted privileges without V$VERSION read access
		var one int
		if err2 := db.QueryRowContext(ctx, "SELECT 1 FROM DUAL").Scan(&one); err2 != nil {
			return "", err
		}
		return "Oracle Database", nil
	}
	return banner, nil
}

func (d oracleDriver) ListDatabases(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	svc := DefaultDatabaseFor(cfg)
	return []string{svc}, nil
}

func (d oracleDriver) ListSchemas(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	db, release, err := d.pools.getOracle(cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT USERNAME
		FROM ALL_USERS
		WHERE USERNAME NOT IN ('SYS', 'SYSTEM', 'OUTLN', 'DBSNMP', 'APPQOSSYS', 'WMSYS', 'XDB', 'CTXSYS', 'MDSYS', 'ORDSYS')
		ORDER BY USERNAME ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0, 32)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			out = append(out, name)
		}
	}
	return out, rows.Err()
}

func (d oracleDriver) ListTables(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string) ([]TableInfo, error) {
	owner := strings.ToUpper(strings.TrimSpace(schema))
	if owner == "" {
		owner = strings.ToUpper(strings.TrimSpace(cfg.Username))
	}
	db, release, err := d.pools.getOracle(cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT OWNER, TABLE_NAME, NVL(NUM_ROWS, 0)
		FROM ALL_TABLES
		WHERE OWNER = :1 AND ROWNUM <= 500
		ORDER BY NVL(NUM_ROWS, 0) DESC, TABLE_NAME ASC
	`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TableInfo, 0)
	for rows.Next() {
		var t TableInfo
		if err := rows.Scan(&t.Schema, &t.Name, &t.Rows); err == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func (d oracleDriver) DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, table string) ([]ColumnInfo, error) {
	owner := strings.ToUpper(strings.TrimSpace(schema))
	tableName := strings.ToUpper(strings.TrimSpace(table))
	if s, t, ok := strings.Cut(tableName, "."); ok {
		owner, tableName = s, t
	}
	if owner == "" {
		owner = strings.ToUpper(strings.TrimSpace(cfg.Username))
	}
	db, release, err := d.pools.getOracle(cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT
			c.COLUMN_NAME,
			c.DATA_TYPE || CASE
				WHEN c.DATA_TYPE IN ('VARCHAR2', 'NVARCHAR2', 'CHAR', 'NCHAR') THEN '(' || c.CHAR_LENGTH || ')'
				WHEN c.DATA_PRECISION IS NOT NULL THEN '(' || c.DATA_PRECISION || NVL2(c.DATA_SCALE, ',' || c.DATA_SCALE, '') || ')'
				ELSE ''
			END AS col_type,
			c.NULLABLE,
			CASE WHEN pk.COLUMN_NAME IS NOT NULL THEN 1 ELSE 0 END AS is_pk,
			NVL(cm.COMMENTS, '')
		FROM ALL_TAB_COLUMNS c
		LEFT JOIN ALL_COL_COMMENTS cm
			ON c.OWNER = cm.OWNER AND c.TABLE_NAME = cm.TABLE_NAME AND c.COLUMN_NAME = cm.COLUMN_NAME
		LEFT JOIN (
			SELECT cols.OWNER, cols.TABLE_NAME, cols.COLUMN_NAME
			FROM ALL_CONSTRAINTS cons
			INNER JOIN ALL_CONS_COLUMNS cols
				ON cons.OWNER = cols.OWNER AND cons.CONSTRAINT_NAME = cols.CONSTRAINT_NAME
			WHERE cons.CONSTRAINT_TYPE = 'P'
		) pk ON c.OWNER = pk.OWNER AND c.TABLE_NAME = pk.TABLE_NAME AND c.COLUMN_NAME = pk.COLUMN_NAME
		WHERE c.OWNER = :1 AND c.TABLE_NAME = :2
		ORDER BY c.COLUMN_ID ASC
	`, owner, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ColumnInfo, 0)
	for rows.Next() {
		var c ColumnInfo
		var nullable string
		var isPK int
		if err := rows.Scan(&c.Name, &c.Type, &nullable, &isPK, &c.Comment); err == nil {
			c.Nullable = strings.EqualFold(nullable, "Y")
			c.PrimaryKey = isPK == 1
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

func (d oracleDriver) QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (QueryResult, error) {
	start := time.Now()
	db, release, err := d.pools.getOracle(cfg, dialer)
	if err != nil {
		return QueryResult{}, err
	}
	defer release()

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		// Some Oracle configs reject explicit READ ONLY tx on non-privileged sessions; fallback to plain query
		rows, qErr := db.QueryContext(ctx, safeSQL)
		if qErr != nil {
			return QueryResult{}, qErr
		}
		defer rows.Close()
		return scanSQLRows(rows, cfg.MaxRows, start, safeSQL)
	}
	defer tx.Rollback()

	if target := strings.ToUpper(strings.TrimSpace(schema)); target != "" {
		_, _ = tx.ExecContext(ctx, fmt.Sprintf(`ALTER SESSION SET CURRENT_SCHEMA = "%s"`, strings.ReplaceAll(target, `"`, ``)))
	}
	rows, err := tx.QueryContext(ctx, safeSQL)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()
	return scanSQLRows(rows, cfg.MaxRows, start, safeSQL)
}

func (d oracleDriver) ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string, safeSQLs []string) (ExecResult, error) {
	start := time.Now()
	db, release, err := d.pools.getOracle(cfg, dialer)
	if err != nil {
		return ExecResult{}, err
	}
	defer release()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ExecResult{}, fmt.Errorf("begin write tx: %w", err)
	}
	defer tx.Rollback()

	if target := strings.ToUpper(strings.TrimSpace(schema)); target != "" {
		_, _ = tx.ExecContext(ctx, fmt.Sprintf(`ALTER SESSION SET CURRENT_SCHEMA = "%s"`, strings.ReplaceAll(target, `"`, ``)))
	}

	var totalAffected int64
	steps := make([]StatementExecResult, 0, len(safeSQLs))
	for i, safeSQL := range safeSQLs {
		res, err := tx.ExecContext(ctx, safeSQL)
		if err != nil {
			if len(safeSQLs) > 1 {
				return ExecResult{}, batchFailure(i+1, err, tx.Rollback())
			}
			return ExecResult{}, err
		}
		affected, _ := res.RowsAffected()
		totalAffected += affected
		steps = append(steps, StatementExecResult{
			Index:        i + 1,
			RowsAffected: affected,
			ExecutedSQL:  safeSQL,
		})
	}
	if err := tx.Commit(); err != nil {
		return ExecResult{}, fmt.Errorf("commit outcome unknown, verify before retrying: %w", err)
	}
	out := ExecResult{
		RowsAffected: totalAffected,
		Committed:    true,
		DurationMs:   time.Since(start).Milliseconds(),
	}
	if len(steps) > 1 {
		out.Statements = steps
	}
	return out, nil
}

func (d oracleDriver) Explain(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (string, error) {
	db, release, err := d.pools.getOracle(cfg, dialer)
	if err != nil {
		return "", err
	}
	defer release()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	q := safeSQL
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "EXPLAIN") {
		q = "EXPLAIN PLAN FOR " + q
	}
	if _, err := tx.ExecContext(ctx, q); err != nil {
		return "", err
	}
	rows, err := tx.QueryContext(ctx, "SELECT PLAN_TABLE_OUTPUT FROM TABLE(DBMS_XPLAN.DISPLAY())")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var line string
		if rows.Scan(&line) == nil {
			b.WriteString(line + "\n")
		}
	}
	return b.String(), rows.Err()
}

func (d oracleDriver) Metrics(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (DBMetricPoint, []SlowQuery, error) {
	db, release, err := d.pools.getOracle(cfg, dialer)
	if err != nil {
		return DBMetricPoint{}, nil, err
	}
	defer release()

	pt := DBMetricPoint{Timestamp: time.Now().Format("15:04:05"), MaxConns: 300, CacheHitRatio: 99.0}
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM V$SESSION WHERE TYPE = 'USER'").Scan(&pt.ActiveConns)
	_ = db.QueryRowContext(ctx, "SELECT VALUE FROM V$SYSSTAT WHERE NAME = 'execute count'").Scan(&pt.RawTxCount)

	var sizeMB sql.NullFloat64
	_ = db.QueryRowContext(ctx, "SELECT ROUND(SUM(BYTES) / 1024 / 1024, 1) FROM USER_SEGMENTS").Scan(&sizeMB)
	if sizeMB.Valid {
		pt.SizeMB = sizeMB.Float64
	}
	return pt, []SlowQuery{}, nil
}
