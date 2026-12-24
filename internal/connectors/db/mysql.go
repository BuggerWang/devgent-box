package dbconn

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/store"
)

type mysqlDriver struct {
	pools *connPoolHub
}

func (d mysqlDriver) Ping(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (string, error) {
	db, release, err := d.pools.getMySQL(cfg, dialer, "")
	if err != nil {
		return "", err
	}
	defer release()
	var ver string
	if err := db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&ver); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "invalid connection") {
			return "", fmt.Errorf("MySQL 握手阶段连接被远端断开 (invalid connection)：请确认 %s:%d 为 MySQL 端口且允许当前跳板机/出口 IP 访问", cfg.Host, cfg.Port)
		}
		return "", err
	}
	return "MySQL " + ver, nil
}

func (d mysqlDriver) ListDatabases(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	return d.ListSchemas(ctx, cfg, dialer)
}

func (d mysqlDriver) ListSchemas(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	db, release, err := d.pools.getMySQL(cfg, dialer, "")
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT SCHEMA_NAME
		FROM information_schema.SCHEMATA
		WHERE SCHEMA_NAME NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')
		ORDER BY SCHEMA_NAME ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0, 64)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			out = append(out, name)
		}
	}
	return out, rows.Err()
}

func (d mysqlDriver) ListTables(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string) ([]TableInfo, error) {
	targetSchema := strings.TrimSpace(schema)
	if targetSchema == "" {
		targetSchema = strings.TrimSpace(cfg.DBName)
	}
	db, release, err := d.pools.getMySQL(cfg, dialer, targetSchema)
	if err != nil {
		return nil, err
	}
	defer release()
	var rows *sql.Rows
	if targetSchema != "" {
		rows, err = db.QueryContext(ctx, `
			SELECT TABLE_SCHEMA, TABLE_NAME, COALESCE(TABLE_ROWS, 0)
			FROM information_schema.TABLES
			WHERE TABLE_SCHEMA = ?
			ORDER BY TABLE_ROWS DESC, TABLE_NAME ASC
			LIMIT 500
		`, targetSchema)
	} else {
		rows, err = db.QueryContext(ctx, `
			SELECT TABLE_SCHEMA, TABLE_NAME, COALESCE(TABLE_ROWS, 0)
			FROM information_schema.TABLES
			WHERE TABLE_SCHEMA = DATABASE()
			ORDER BY TABLE_ROWS DESC, TABLE_NAME ASC
			LIMIT 500
		`)
	}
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

func (d mysqlDriver) DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, table string) ([]ColumnInfo, error) {
	targetSchema := strings.TrimSpace(schema)
	tableName := table
	if s, t, ok := strings.Cut(table, "."); ok {
		targetSchema, tableName = s, t
	}
	if targetSchema == "" {
		targetSchema = strings.TrimSpace(cfg.DBName)
	}
	db, release, err := d.pools.getMySQL(cfg, dialer, targetSchema)
	if err != nil {
		return nil, err
	}
	defer release()
	var rows *sql.Rows
	if targetSchema != "" {
		rows, err = db.QueryContext(ctx, `
			SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE = 'YES', COLUMN_KEY = 'PRI', COALESCE(COLUMN_DEFAULT, ''), COALESCE(COLUMN_COMMENT, '')
			FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
			ORDER BY ORDINAL_POSITION
		`, targetSchema, tableName)
	} else {
		rows, err = db.QueryContext(ctx, `
			SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE = 'YES', COLUMN_KEY = 'PRI', COALESCE(COLUMN_DEFAULT, ''), COALESCE(COLUMN_COMMENT, '')
			FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?
			ORDER BY ORDINAL_POSITION
		`, tableName)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ColumnInfo, 0)
	for rows.Next() {
		var c ColumnInfo
		if err := rows.Scan(&c.Name, &c.Type, &c.Nullable, &c.PrimaryKey, &c.DefaultVal, &c.Comment); err == nil {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

func (d mysqlDriver) QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (QueryResult, error) {
	start := time.Now()
	db, release, err := d.pools.getMySQL(cfg, dialer, schema)
	if err != nil {
		return QueryResult{}, err
	}
	defer release()

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return QueryResult{}, fmt.Errorf("begin read-only tx: %w", err)
	}
	defer tx.Rollback()

	timeoutMs := cfg.TimeoutMs
	if timeoutMs <= 0 || timeoutMs > 30000 {
		timeoutMs = 5000
	}
	// Best-effort server-side execution cap on MySQL 5.7.8+ / 8.x
	_, _ = tx.ExecContext(ctx, fmt.Sprintf("SET SESSION max_execution_time = %d", timeoutMs))

	rows, err := tx.QueryContext(ctx, safeSQL)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()
	return scanSQLRows(rows, cfg.MaxRows, start, safeSQL)
}

func (d mysqlDriver) ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string, safeSQLs []string) (ExecResult, error) {
	start := time.Now()
	db, release, err := d.pools.getMySQL(cfg, dialer, schema)
	if err != nil {
		return ExecResult{}, err
	}
	defer release()

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: false})
	if err != nil {
		return ExecResult{}, fmt.Errorf("begin write tx: %w", err)
	}
	defer tx.Rollback()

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
		lastID, _ := res.LastInsertId()
		totalAffected += affected
		steps = append(steps, StatementExecResult{
			Index:        i + 1,
			RowsAffected: affected,
			LastInsertID: lastID,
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
	if len(steps) == 1 {
		out.LastInsertID = steps[0].LastInsertID
	} else {
		out.Statements = steps
	}
	return out, nil
}

func (d mysqlDriver) Explain(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (string, error) {
	db, release, err := d.pools.getMySQL(cfg, dialer, schema)
	if err != nil {
		return "", err
	}
	defer release()

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	q := safeSQL
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "EXPLAIN") {
		q = "EXPLAIN FORMAT=TRADITIONAL " + q
	}
	rows, err := tx.QueryContext(ctx, q)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	res, err := scanSQLRows(rows, 50, time.Now(), q)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(strings.Join(res.Columns, " | ") + "\n")
	for _, r := range res.Rows {
		parts := make([]string, len(r))
		for i, v := range r {
			parts[i] = fmt.Sprint(v)
		}
		b.WriteString(strings.Join(parts, " | ") + "\n")
	}
	return b.String(), nil
}

func (d mysqlDriver) Metrics(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (DBMetricPoint, []SlowQuery, error) {
	db, release, err := d.pools.getMySQL(cfg, dialer, "")
	if err != nil {
		return DBMetricPoint{}, nil, err
	}
	defer release()

	pt := DBMetricPoint{Timestamp: time.Now().Format("15:04:05"), MaxConns: 151, CacheHitRatio: 99.0}
	rows, err := db.QueryContext(ctx, `SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_connected','Questions','Innodb_buffer_pool_read_requests','Innodb_buffer_pool_reads')`)
	if err == nil {
		defer rows.Close()
		var reads, reqs float64
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err == nil {
				n, _ := strconv.ParseFloat(v, 64)
				switch k {
				case "Threads_connected":
					pt.ActiveConns = int(n)
				case "Questions":
					pt.RawTxCount = int64(n)
				case "Innodb_buffer_pool_read_requests":
					reqs = n
				case "Innodb_buffer_pool_reads":
					reads = n
				}
			}
		}
		if reqs > 0 {
			pt.CacheHitRatio = float64(int(((reqs-reads)/reqs)*1000)) / 10
		}
	}
	var sizeMB sql.NullFloat64
	_ = db.QueryRowContext(ctx, `SELECT ROUND(SUM(data_length + index_length) / 1024 / 1024, 1) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE()`).Scan(&sizeMB)
	if sizeMB.Valid {
		pt.SizeMB = sizeMB.Float64
	}
	return pt, []SlowQuery{}, nil
}

func scanSQLRows(rows *sql.Rows, maxRows int, start time.Time, safeSQL string) (QueryResult, error) {
	cols, err := rows.Columns()
	if err != nil {
		return QueryResult{}, err
	}
	outRows := make([][]any, 0)
	for rows.Next() {
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return QueryResult{}, err
		}
		norm := make([]any, len(cols))
		for i, v := range raw {
			norm[i] = normalizeValue(v)
		}
		outRows = append(outRows, norm)
		if maxRows > 0 && len(outRows) >= maxRows {
			break
		}
	}
	return QueryResult{
		Columns:     cols,
		Rows:        outRows,
		RowCount:    len(outRows),
		DurationMs:  time.Since(start).Milliseconds(),
		ExecutedSQL: safeSQL,
	}, rows.Err()
}
