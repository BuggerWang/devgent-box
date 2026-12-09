package dbconn

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/store"
	_ "modernc.org/sqlite"
)

type sqliteDriver struct{}

var safeSQLiteIdent = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

func openSQLiteRO(cfg *store.DatabaseConfig) (*sql.DB, error) {
	path := cfg.DBName
	if path == "" {
		path = cfg.Host
	}
	return sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=query_only(ON)&_pragma=busy_timeout(3000)")
}

func (sqliteDriver) Ping(ctx context.Context, cfg *store.DatabaseConfig, _ TunnelDialer) (string, error) {
	db, err := openSQLiteRO(cfg)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var ver string
	if err := db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&ver); err != nil {
		return "", err
	}
	return "SQLite " + ver, nil
}

func (sqliteDriver) ListDatabases(_ context.Context, _ *store.DatabaseConfig, _ TunnelDialer) ([]string, error) {
	return []string{"main"}, nil
}

func (sqliteDriver) ListSchemas(_ context.Context, _ *store.DatabaseConfig, _ TunnelDialer) ([]string, error) {
	return []string{"main"}, nil
}

func (sqliteDriver) ListTables(ctx context.Context, cfg *store.DatabaseConfig, _ TunnelDialer, _ string) ([]TableInfo, error) {
	db, err := openSQLiteRO(cfg)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TableInfo, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			out = append(out, TableInfo{Schema: "main", Name: name})
		}
	}
	return out, rows.Err()
}

func (sqliteDriver) DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, _ TunnelDialer, _, table string) ([]ColumnInfo, error) {
	if _, t, ok := strings.Cut(table, "."); ok {
		table = t
	}
	if !safeSQLiteIdent.MatchString(table) {
		return nil, fmt.Errorf("invalid sqlite table name %q", table)
	}
	db, err := openSQLiteRO(cfg)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info("%s")`, table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ColumnInfo, 0)
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			out = append(out, ColumnInfo{
				Name:       name,
				Type:       ctype,
				Nullable:   notnull == 0,
				PrimaryKey: pk > 0,
				DefaultVal: dflt.String,
			})
		}
	}
	return out, rows.Err()
}

func (sqliteDriver) QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, _ TunnelDialer, _, safeSQL string) (QueryResult, error) {
	start := time.Now()
	db, err := openSQLiteRO(cfg)
	if err != nil {
		return QueryResult{}, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, safeSQL)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()
	return scanSQLRows(rows, cfg.MaxRows, start, safeSQL)
}

func (sqliteDriver) ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, _ TunnelDialer, _ string, safeSQLs []string) (ExecResult, error) {
	start := time.Now()
	path := cfg.DBName
	if path == "" {
		path = cfg.Host
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return ExecResult{}, err
	}
	defer db.Close()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ExecResult{}, fmt.Errorf("begin write tx: %w", err)
	}
	defer tx.Rollback()

	var totalAffected int64
	steps := make([]StatementExecResult, 0, len(safeSQLs))
	for i, safeSQL := range safeSQLs {
		step := StatementExecResult{Index: i + 1, ExecutedSQL: safeSQL}
		if strings.Contains(strings.ToUpper(safeSQL), "RETURNING") {
			rows, err := tx.QueryContext(ctx, safeSQL)
			if err != nil {
				if len(safeSQLs) > 1 {
					return ExecResult{}, fmt.Errorf("statement #%d failed (rolled back all %d statements): %w", i+1, len(safeSQLs), err)
				}
				return ExecResult{}, err
			}
			qr, sErr := scanSQLRows(rows, 50, start, safeSQL)
			rows.Close()
			if sErr != nil {
				if len(safeSQLs) > 1 {
					return ExecResult{}, fmt.Errorf("statement #%d failed (rolled back all %d statements): %w", i+1, len(safeSQLs), sErr)
				}
				return ExecResult{}, sErr
			}
			step.Columns = qr.Columns
			step.Rows = qr.Rows
			step.RowsAffected = int64(qr.RowCount)
		} else {
			res, err := tx.ExecContext(ctx, safeSQL)
			if err != nil {
				if len(safeSQLs) > 1 {
					return ExecResult{}, fmt.Errorf("statement #%d failed (rolled back all %d statements): %w", i+1, len(safeSQLs), err)
				}
				return ExecResult{}, err
			}
			affected, _ := res.RowsAffected()
			lastID, _ := res.LastInsertId()
			step.RowsAffected = affected
			step.LastInsertID = lastID
		}
		totalAffected += step.RowsAffected
		steps = append(steps, step)
	}

	if err := tx.Commit(); err != nil {
		return ExecResult{}, fmt.Errorf("commit write tx: %w", err)
	}
	out := ExecResult{
		RowsAffected: totalAffected,
		Committed:    true,
		DurationMs:   time.Since(start).Milliseconds(),
	}
	if len(steps) == 1 {
		out.LastInsertID = steps[0].LastInsertID
		out.Columns = steps[0].Columns
		out.Rows = steps[0].Rows
	} else {
		out.Statements = steps
	}
	return out, nil
}

func (sqliteDriver) Explain(ctx context.Context, cfg *store.DatabaseConfig, _ TunnelDialer, _, safeSQL string) (string, error) {
	db, err := openSQLiteRO(cfg)
	if err != nil {
		return "", err
	}
	defer db.Close()
	q := safeSQL
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "EXPLAIN") {
		q = "EXPLAIN QUERY PLAN " + q
	}
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	res, err := scanSQLRows(rows, 50, time.Now(), q)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range res.Rows {
		parts := make([]string, len(r))
		for i, v := range r {
			parts[i] = fmt.Sprint(v)
		}
		b.WriteString(strings.Join(parts, " | ") + "\n")
	}
	return b.String(), nil
}

func (sqliteDriver) Metrics(ctx context.Context, cfg *store.DatabaseConfig, _ TunnelDialer) (DBMetricPoint, []SlowQuery, error) {
	path := cfg.DBName
	if path == "" {
		path = cfg.Host
	}
	var sizeMB float64
	if st, err := os.Stat(path); err == nil {
		sizeMB = float64(int((float64(st.Size())/(1024*1024))*10)) / 10
	}
	return DBMetricPoint{
		Timestamp:     time.Now().Format("15:04:05"),
		ActiveConns:   1,
		MaxConns:      1,
		CacheHitRatio: 100,
		QPS:           0,
		SizeMB:        sizeMB,
	}, []SlowQuery{}, nil
}
