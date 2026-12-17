package dbconn

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/BuggerWang/devgent-box/internal/store"
)

type clickhouseDriver struct {
	pools *connPoolHub
}

func (d clickhouseDriver) Ping(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (string, error) {
	db, release, err := d.pools.getClickHouse(cfg, dialer, "")
	if err != nil {
		return "", err
	}
	defer release()
	var ver string
	if err := db.QueryRowContext(ctx, "SELECT version()").Scan(&ver); err != nil {
		return "", err
	}
	return "ClickHouse " + ver, nil
}

func (d clickhouseDriver) ListDatabases(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	return d.ListSchemas(ctx, cfg, dialer)
}

func (d clickhouseDriver) ListSchemas(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	db, release, err := d.pools.getClickHouse(cfg, dialer, "")
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT name
		FROM system.databases
		WHERE name NOT IN ('system', 'INFORMATION_SCHEMA', 'information_schema')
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

func (d clickhouseDriver) ListTables(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string) ([]TableInfo, error) {
	targetDB := strings.TrimSpace(schema)
	if targetDB == "" {
		targetDB = DefaultDatabaseFor(cfg)
	}
	db, release, err := d.pools.getClickHouse(cfg, dialer, targetDB)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT database, name, toInt64(coalesce(total_rows, 0))
		FROM system.tables
		WHERE database = ? AND is_temporary = 0
		ORDER BY coalesce(total_rows, 0) DESC, name ASC
		LIMIT 500
	`, targetDB)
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

func (d clickhouseDriver) DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, table string) ([]ColumnInfo, error) {
	targetDB := strings.TrimSpace(schema)
	tableName := table
	if s, t, ok := strings.Cut(table, "."); ok {
		targetDB, tableName = s, t
	}
	if targetDB == "" {
		targetDB = DefaultDatabaseFor(cfg)
	}
	db, release, err := d.pools.getClickHouse(cfg, dialer, targetDB)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := db.QueryContext(ctx, `
		SELECT name, type, is_in_primary_key, default_expression, comment
		FROM system.columns
		WHERE database = ? AND table = ?
		ORDER BY position ASC
	`, targetDB, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ColumnInfo, 0)
	for rows.Next() {
		var c ColumnInfo
		var isPK uint8
		if err := rows.Scan(&c.Name, &c.Type, &isPK, &c.DefaultVal, &c.Comment); err == nil {
			c.PrimaryKey = isPK > 0
			c.Nullable = strings.HasPrefix(c.Type, "Nullable(")
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

func (d clickhouseDriver) QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (QueryResult, error) {
	start := time.Now()
	db, release, err := d.pools.getClickHouse(cfg, dialer, schema)
	if err != nil {
		return QueryResult{}, err
	}
	defer release()

	timeoutSec := cfg.TimeoutMs / 1000
	if timeoutSec <= 0 || timeoutSec > 30 {
		timeoutSec = 5
	}
	roCtx := clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{
		"readonly":           1,
		"max_execution_time": timeoutSec,
	}))

	rows, err := db.QueryContext(roCtx, safeSQL)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()
	return scanSQLRows(rows, cfg.MaxRows, start, safeSQL)
}

func (d clickhouseDriver) ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string, safeSQLs []string) (ExecResult, error) {
	if len(safeSQLs) > 1 {
		return ExecResult{}, fmt.Errorf("ClickHouse does not support multi-statement rollback transactions; execute 1 statement per call")
	}
	start := time.Now()
	db, release, err := d.pools.getClickHouse(cfg, dialer, schema)
	if err != nil {
		return ExecResult{}, err
	}
	defer release()

	res, err := db.ExecContext(ctx, safeSQLs[0])
	if err != nil {
		return ExecResult{}, err
	}
	affected, _ := res.RowsAffected()
	return ExecResult{
		RowsAffected: affected,
		Committed:    true,
		DurationMs:   time.Since(start).Milliseconds(),
		ExecutedSQL:  safeSQLs[0],
	}, nil
}

func (d clickhouseDriver) Explain(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (string, error) {
	db, release, err := d.pools.getClickHouse(cfg, dialer, schema)
	if err != nil {
		return "", err
	}
	defer release()

	q := safeSQL
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "EXPLAIN") {
		q = "EXPLAIN PLAN " + q
	}
	roCtx := clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"readonly": 1}))
	rows, err := db.QueryContext(roCtx, q)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	res, err := scanSQLRows(rows, 100, time.Now(), q)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range res.Rows {
		parts := make([]string, len(r))
		for i, v := range r {
			parts[i] = fmt.Sprint(v)
		}
		b.WriteString(strings.Join(parts, " ") + "\n")
	}
	return b.String(), nil
}

func (d clickhouseDriver) Metrics(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (DBMetricPoint, []SlowQuery, error) {
	db, release, err := d.pools.getClickHouse(cfg, dialer, "")
	if err != nil {
		return DBMetricPoint{}, nil, err
	}
	defer release()

	pt := DBMetricPoint{Timestamp: time.Now().Format("15:04:05"), MaxConns: 100, CacheHitRatio: 100}
	var active int64
	if err := db.QueryRowContext(ctx, `SELECT toInt64(coalesce(sum(value), 0)) FROM system.metrics WHERE metric IN ('Query', 'TCPConnection', 'HTTPConnection')`).Scan(&active); err == nil {
		pt.ActiveConns = int(active)
	}
	_ = db.QueryRowContext(ctx, `SELECT toInt64(coalesce(sum(value), 0)) FROM system.events WHERE event = 'Query'`).Scan(&pt.RawTxCount)

	targetDB := DefaultDatabaseFor(cfg)
	var sizeMB sql.NullFloat64
	_ = db.QueryRowContext(ctx, `SELECT round(sum(bytes_on_disk) / 1024 / 1024, 1) FROM system.parts WHERE database = ? AND active = 1`, targetDB).Scan(&sizeMB)
	if sizeMB.Valid {
		pt.SizeMB = sizeMB.Float64
	}

	var slows []SlowQuery
	srows, err := db.QueryContext(ctx, `
		SELECT query_id, toInt64(elapsed * 1000) AS dur_ms, query
		FROM system.processes
		WHERE is_cancelled = 0 AND elapsed >= 0.5
		ORDER BY elapsed DESC
		LIMIT 10
	`)
	if err == nil {
		defer srows.Close()
		for srows.Next() {
			var sq SlowQuery
			sq.State = "running"
			if srows.Scan(&sq.PID, &sq.DurationMs, &sq.Query) == nil {
				slows = append(slows, sq)
			}
		}
	}
	return pt, slows, nil
}
