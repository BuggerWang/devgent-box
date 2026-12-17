package dbconn

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/store"
)

type mssqlDriver struct {
	pools *connPoolHub
}

func (d mssqlDriver) Ping(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (string, error) {
	db, release, err := d.pools.getMSSQL(cfg, dialer, "")
	if err != nil {
		return "", err
	}
	defer release()
	var ver string
	if err := db.QueryRowContext(ctx, "SELECT CAST(SERVERPROPERTY('ProductVersion') AS NVARCHAR(128))").Scan(&ver); err != nil {
		return "", err
	}
	return "SQL Server " + ver, nil
}

func (d mssqlDriver) ListDatabases(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	db, release, err := d.pools.getMSSQL(cfg, dialer, "master")
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT name
		FROM sys.databases
		WHERE state = 0 AND name NOT IN ('tempdb', 'model', 'msdb')
		ORDER BY name ASC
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

func (d mssqlDriver) ListSchemas(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	db, release, err := d.pools.getMSSQL(cfg, dialer, cfg.DBName)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT SCHEMA_NAME
		FROM INFORMATION_SCHEMA.SCHEMATA
		WHERE SCHEMA_NAME NOT IN ('INFORMATION_SCHEMA', 'sys', 'guest', 'db_owner', 'db_accessadmin',
			'db_securityadmin', 'db_ddladmin', 'db_backupoperator', 'db_datareader', 'db_datawriter',
			'db_denydatareader', 'db_denydatawriter')
		ORDER BY SCHEMA_NAME ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0, 16)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			out = append(out, name)
		}
	}
	return out, rows.Err()
}

func (d mssqlDriver) ListTables(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string) ([]TableInfo, error) {
	targetSchema := strings.TrimSpace(schema)
	if targetSchema == "" {
		targetSchema = "dbo"
	}
	db, release, err := d.pools.getMSSQL(cfg, dialer, cfg.DBName)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT TOP (500)
			s.name AS schema_name,
			t.name AS table_name,
			COALESCE(SUM(p.rows), 0) AS row_cnt
		FROM sys.tables t
		INNER JOIN sys.schemas s ON t.schema_id = s.schema_id
		LEFT JOIN sys.partitions p ON t.object_id = p.object_id AND p.index_id IN (0, 1)
		WHERE s.name = @p1
		GROUP BY s.name, t.name
		ORDER BY row_cnt DESC, t.name ASC
	`, targetSchema)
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

func (d mssqlDriver) DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, table string) ([]ColumnInfo, error) {
	targetSchema := strings.TrimSpace(schema)
	tableName := table
	if s, t, ok := strings.Cut(table, "."); ok {
		targetSchema, tableName = s, t
	}
	if targetSchema == "" {
		targetSchema = "dbo"
	}
	db, release, err := d.pools.getMSSQL(cfg, dialer, cfg.DBName)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT
			c.COLUMN_NAME,
			c.DATA_TYPE + CASE
				WHEN c.CHARACTER_MAXIMUM_LENGTH IS NOT NULL AND c.CHARACTER_MAXIMUM_LENGTH > 0 THEN '(' + CAST(c.CHARACTER_MAXIMUM_LENGTH AS VARCHAR(16)) + ')'
				ELSE ''
			END AS col_type,
			CASE WHEN c.IS_NULLABLE = 'YES' THEN 1 ELSE 0 END AS is_null,
			CASE WHEN pk.COLUMN_NAME IS NOT NULL THEN 1 ELSE 0 END AS is_pk,
			COALESCE(c.COLUMN_DEFAULT, ''),
			COALESCE(CAST(ep.value AS NVARCHAR(512)), '')
		FROM INFORMATION_SCHEMA.COLUMNS c
		LEFT JOIN (
			SELECT ku.TABLE_SCHEMA, ku.TABLE_NAME, ku.COLUMN_NAME
			FROM INFORMATION_SCHEMA.TABLE_CONSTRAINTS tc
			INNER JOIN INFORMATION_SCHEMA.KEY_COLUMN_USAGE ku
				ON tc.CONSTRAINT_NAME = ku.CONSTRAINT_NAME AND tc.TABLE_SCHEMA = ku.TABLE_SCHEMA
			WHERE tc.CONSTRAINT_TYPE = 'PRIMARY KEY'
		) pk ON c.TABLE_SCHEMA = pk.TABLE_SCHEMA AND c.TABLE_NAME = pk.TABLE_NAME AND c.COLUMN_NAME = pk.COLUMN_NAME
		LEFT JOIN sys.schemas sc ON sc.name = c.TABLE_SCHEMA
		LEFT JOIN sys.tables tb ON tb.schema_id = sc.schema_id AND tb.name = c.TABLE_NAME
		LEFT JOIN sys.columns col ON col.object_id = tb.object_id AND col.name = c.COLUMN_NAME
		LEFT JOIN sys.extended_properties ep ON ep.major_id = tb.object_id AND ep.minor_id = col.column_id AND ep.name = 'MS_Description'
		WHERE c.TABLE_SCHEMA = @p1 AND c.TABLE_NAME = @p2
		ORDER BY c.ORDINAL_POSITION ASC
	`, targetSchema, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ColumnInfo, 0)
	for rows.Next() {
		var c ColumnInfo
		var isNull, isPK int
		if err := rows.Scan(&c.Name, &c.Type, &isNull, &isPK, &c.DefaultVal, &c.Comment); err == nil {
			c.Nullable = isNull == 1
			c.PrimaryKey = isPK == 1
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

func (d mssqlDriver) QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (QueryResult, error) {
	start := time.Now()
	db, release, err := d.pools.getMSSQL(cfg, dialer, cfg.DBName)
	if err != nil {
		return QueryResult{}, err
	}
	defer release()

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return QueryResult{}, fmt.Errorf("begin read-only tx: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, safeSQL)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()
	return scanSQLRows(rows, cfg.MaxRows, start, safeSQL)
}

func (d mssqlDriver) ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string, safeSQLs []string) (ExecResult, error) {
	start := time.Now()
	db, release, err := d.pools.getMSSQL(cfg, dialer, cfg.DBName)
	if err != nil {
		return ExecResult{}, err
	}
	defer release()

	tx, err := db.BeginTx(ctx, nil)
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

func (d mssqlDriver) Explain(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (string, error) {
	db, release, err := d.pools.getMSSQL(cfg, dialer, cfg.DBName)
	if err != nil {
		return "", err
	}
	defer release()

	conn, err := db.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SET SHOWPLAN_TEXT ON"); err != nil {
		return "", err
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "SET SHOWPLAN_TEXT OFF")
	}()

	rows, err := conn.QueryContext(ctx, safeSQL)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	res, err := scanSQLRows(rows, 80, time.Now(), safeSQL)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range res.Rows {
		for _, v := range r {
			b.WriteString(fmt.Sprint(v) + "\n")
		}
	}
	return b.String(), nil
}

func (d mssqlDriver) Metrics(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (DBMetricPoint, []SlowQuery, error) {
	db, release, err := d.pools.getMSSQL(cfg, dialer, cfg.DBName)
	if err != nil {
		return DBMetricPoint{}, nil, err
	}
	defer release()

	pt := DBMetricPoint{Timestamp: time.Now().Format("15:04:05"), MaxConns: 32767, CacheHitRatio: 99.0}
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys.dm_exec_sessions WHERE is_user_process = 1`).Scan(&pt.ActiveConns)
	_ = db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CAST(cntr_value AS BIGINT)), 0) FROM sys.dm_os_performance_counters WHERE counter_name LIKE 'Batch Requests/sec%'`).Scan(&pt.RawTxCount)

	var sizeMB sql.NullFloat64
	_ = db.QueryRowContext(ctx, `SELECT ROUND(SUM(CAST(size AS FLOAT)) * 8.0 / 1024.0, 1) FROM sys.database_files`).Scan(&sizeMB)
	if sizeMB.Valid {
		pt.SizeMB = sizeMB.Float64
	}
	return pt, []SlowQuery{}, nil
}
