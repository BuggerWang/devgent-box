package dbconn

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/BuggerWang/devgent-box/internal/store"
)

type postgresDriver struct {
	pools *connPoolHub
}

func (d postgresDriver) Ping(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (string, error) {
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return "", err
	}
	defer release()
	var ver string
	if err := pool.QueryRow(ctx, "SHOW server_version").Scan(&ver); err != nil {
		return "", err
	}
	return "PostgreSQL " + ver, nil
}

func (d postgresDriver) ListDatabases(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := pool.Query(ctx, `
		SELECT datname
		FROM pg_catalog.pg_database
		WHERE datistemplate = false
		  AND datallowconn = true
		ORDER BY (datname = current_database()) DESC, datname ASC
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

func (d postgresDriver) ListSchemas(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()
	rows, err := pool.Query(ctx, `
		SELECT nspname
		FROM pg_catalog.pg_namespace
		WHERE nspname NOT LIKE 'pg_%'
		  AND nspname <> 'information_schema'
		ORDER BY (nspname = 'public') DESC, nspname ASC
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

func (d postgresDriver) ListTables(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string) ([]TableInfo, error) {
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()
	if strings.TrimSpace(schema) == "" {
		schema = "public"
	}
	rows, err := pool.Query(ctx, `
		SELECT n.nspname, c.relname, COALESCE(s.n_live_tup, 0)
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_catalog.pg_stat_user_tables s ON s.relid = c.oid
		WHERE n.nspname = $1
		  AND c.relkind IN ('r', 'p', 'v', 'm')
		ORDER BY COALESCE(s.n_live_tup, 0) DESC, c.relname ASC
		LIMIT 500
	`, schema)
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

func (d postgresDriver) DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, table string) ([]ColumnInfo, error) {
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()

	schemaName, tableName := strings.TrimSpace(schema), table
	if schemaName == "" {
		schemaName = "public"
	}
	if s, t, ok := strings.Cut(table, "."); ok {
		schemaName, tableName = s, t
	}
	rows, err := pool.Query(ctx, `
		SELECT
			c.column_name,
			c.data_type,
			c.is_nullable = 'YES',
			COALESCE(c.column_default, ''),
			EXISTS (
				SELECT 1 FROM information_schema.table_constraints tc
				JOIN information_schema.key_column_usage kcu
					ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
				WHERE tc.constraint_type = 'PRIMARY KEY'
					AND tc.table_schema = c.table_schema
					AND tc.table_name = c.table_name
					AND kcu.column_name = c.column_name
			),
			COALESCE(pgd.description, '')
		FROM information_schema.columns c
		LEFT JOIN pg_catalog.pg_statio_all_tables st
			ON st.schemaname = c.table_schema AND st.relname = c.table_name
		LEFT JOIN pg_catalog.pg_description pgd
			ON pgd.objoid = st.relid AND pgd.objsubid = c.ordinal_position
		WHERE c.table_schema = $1 AND c.table_name = $2
		ORDER BY c.ordinal_position
	`, schemaName, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ColumnInfo, 0)
	for rows.Next() {
		var col ColumnInfo
		if err := rows.Scan(&col.Name, &col.Type, &col.Nullable, &col.DefaultVal, &col.PrimaryKey, &col.Comment); err == nil {
			out = append(out, col)
		}
	}
	return out, rows.Err()
}

func (d postgresDriver) QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (QueryResult, error) {
	start := time.Now()
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return QueryResult{}, err
	}
	defer release()

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return QueryResult{}, fmt.Errorf("begin read-only tx: %w", err)
	}
	defer tx.Rollback(ctx)

	timeoutMs := cfg.TimeoutMs
	if timeoutMs <= 0 || timeoutMs > 30000 {
		timeoutMs = 5000
	}
	// Server-side statement_timeout ensures runaway queries terminate inside PostgreSQL immediately
	_, _ = tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", timeoutMs))

	if s := strings.TrimSpace(schema); s != "" {
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+pgx.Identifier{s}.Sanitize()); err != nil {
			return QueryResult{}, fmt.Errorf("switch schema %q: %w", s, err)
		}
	}

	rows, err := tx.Query(ctx, safeSQL)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()

	fds := rows.FieldDescriptions()
	cols := make([]string, len(fds))
	for i, fd := range fds {
		cols[i] = fd.Name
	}
	resultRows := make([][]any, 0)
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return QueryResult{}, err
		}
		norm := make([]any, len(vals))
		for i, v := range vals {
			norm[i] = normalizeValue(v)
		}
		resultRows = append(resultRows, norm)
		if cfg.MaxRows > 0 && len(resultRows) >= cfg.MaxRows {
			break
		}
	}
	return QueryResult{
		Columns:     cols,
		Rows:        resultRows,
		RowCount:    len(resultRows),
		DurationMs:  time.Since(start).Milliseconds(),
		ExecutedSQL: safeSQL,
	}, rows.Err()
}

func (d postgresDriver) ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string, safeSQLs []string) (ExecResult, error) {
	start := time.Now()
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return ExecResult{}, err
	}
	defer release()

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite})
	if err != nil {
		return ExecResult{}, fmt.Errorf("begin write tx: %w", err)
	}
	defer tx.Rollback(ctx)

	timeoutMs := cfg.TimeoutMs
	if timeoutMs <= 0 || timeoutMs > 30000 {
		timeoutMs = 10000
	}
	_, _ = tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", timeoutMs))
	if s := strings.TrimSpace(schema); s != "" {
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+pgx.Identifier{s}.Sanitize()); err != nil {
			return ExecResult{}, fmt.Errorf("switch schema %q: %w", s, err)
		}
	}

	var totalAffected int64
	steps := make([]StatementExecResult, 0, len(safeSQLs))
	for i, safeSQL := range safeSQLs {
		step := StatementExecResult{Index: i + 1, ExecutedSQL: safeSQL}
		if strings.Contains(strings.ToUpper(safeSQL), "RETURNING") {
			rows, err := tx.Query(ctx, safeSQL)
			if err != nil {
				if len(safeSQLs) > 1 {
					return ExecResult{}, fmt.Errorf("statement #%d failed (rolled back all %d statements): %w", i+1, len(safeSQLs), err)
				}
				return ExecResult{}, err
			}
			fds := rows.FieldDescriptions()
			cols := make([]string, len(fds))
			for j, fd := range fds {
				cols[j] = fd.Name
			}
			resRows := make([][]any, 0)
			for rows.Next() {
				vals, err := rows.Values()
				if err != nil {
					rows.Close()
					if len(safeSQLs) > 1 {
						return ExecResult{}, fmt.Errorf("statement #%d scan failed (rolled back all %d statements): %w", i+1, len(safeSQLs), err)
					}
					return ExecResult{}, err
				}
				norm := make([]any, len(vals))
				for j, v := range vals {
					norm[j] = normalizeValue(v)
				}
				resRows = append(resRows, norm)
				if len(resRows) >= 50 {
					break
				}
			}
			tag := rows.CommandTag()
			rErr := rows.Err()
			rows.Close()
			if rErr != nil {
				if len(safeSQLs) > 1 {
					return ExecResult{}, fmt.Errorf("statement #%d failed (rolled back all %d statements): %w", i+1, len(safeSQLs), rErr)
				}
				return ExecResult{}, rErr
			}
			step.Columns = cols
			step.Rows = resRows
			step.RowsAffected = tag.RowsAffected()
		} else {
			tag, err := tx.Exec(ctx, safeSQL)
			if err != nil {
				if len(safeSQLs) > 1 {
					return ExecResult{}, fmt.Errorf("statement #%d failed (rolled back all %d statements): %w", i+1, len(safeSQLs), err)
				}
				return ExecResult{}, err
			}
			step.RowsAffected = tag.RowsAffected()
		}
		totalAffected += step.RowsAffected
		steps = append(steps, step)
	}

	if err := tx.Commit(ctx); err != nil {
		return ExecResult{}, fmt.Errorf("commit write tx: %w", err)
	}

	out := ExecResult{
		RowsAffected: totalAffected,
		Committed:    true,
		DurationMs:   time.Since(start).Milliseconds(),
	}
	if len(steps) == 1 {
		out.Columns = steps[0].Columns
		out.Rows = steps[0].Rows
	} else {
		out.Statements = steps
	}
	return out, nil
}

func (d postgresDriver) Explain(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (string, error) {
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return "", err
	}
	defer release()
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	_, _ = tx.Exec(ctx, "SET LOCAL statement_timeout = '8000ms'")
	if s := strings.TrimSpace(schema); s != "" {
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+pgx.Identifier{s}.Sanitize()); err != nil {
			return "", fmt.Errorf("switch schema %q: %w", s, err)
		}
	}

	q := safeSQL
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "EXPLAIN") {
		q = "EXPLAIN " + q
	}
	rows, err := tx.Query(ctx, q)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err == nil {
			b.WriteString(line + "\n")
		}
	}
	return b.String(), rows.Err()
}

func (d postgresDriver) Metrics(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (DBMetricPoint, []SlowQuery, error) {
	pool, release, err := d.pools.getPG(ctx, cfg, dialer)
	if err != nil {
		return DBMetricPoint{}, nil, err
	}
	defer release()

	pt := DBMetricPoint{Timestamp: time.Now().Format("15:04:05"), MaxConns: 100}
	var blksHit, blksRead, xactCommit, xactRollback, sizeBytes int64
	_ = pool.QueryRow(ctx, `
		SELECT
			COALESCE(numbackends, 0),
			COALESCE(blks_hit, 0),
			COALESCE(blks_read, 0),
			COALESCE(xact_commit, 0),
			COALESCE(xact_rollback, 0),
			pg_database_size(current_database())
		FROM pg_stat_database
		WHERE datname = current_database()
	`).Scan(&pt.ActiveConns, &blksHit, &blksRead, &xactCommit, &xactRollback, &sizeBytes)
	_ = pool.QueryRow(ctx, `SELECT current_setting('max_connections')::int`).Scan(&pt.MaxConns)

	if blksHit+blksRead > 0 {
		pt.CacheHitRatio = float64(int((float64(blksHit)/float64(blksHit+blksRead))*1000)) / 10
	} else {
		pt.CacheHitRatio = 100
	}
	pt.SizeMB = float64(int((float64(sizeBytes)/(1024*1024))*10)) / 10
	pt.RawTxCount = xactCommit + xactRollback

	slow := make([]SlowQuery, 0)
	rows, err := pool.Query(ctx, `
		SELECT pid::text, COALESCE(state, ''), COALESCE(EXTRACT(EPOCH FROM (now() - query_start))*1000, 0)::bigint, LEFT(COALESCE(query, ''), 180)
		FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND state = 'active'
		ORDER BY query_start ASC
		LIMIT 10
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var sq SlowQuery
			if err := rows.Scan(&sq.PID, &sq.State, &sq.DurationMs, &sq.Query); err == nil {
				slow = append(slow, sq)
			}
		}
	}
	return pt, slow, nil
}
