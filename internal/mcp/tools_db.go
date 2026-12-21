package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func (s *Server) resolveDBTarget(c ToolCallContext, alias, schema string, wantRedis bool) (*store.DatabaseConfig, string, error) {
	ws := s.resolveWorkspace(c)
	var bindings []store.WorkspaceBinding
	if ws != nil {
		bindings, _ = s.store.ListWorkspaceBindings(ws.ID)
	}

	var cfg *store.DatabaseConfig
	var err error
	if alias == "" {
		// 1. Prefer project's default bound DB/Redis
		for _, b := range bindings {
			if b.ResourceType != "database" {
				continue
			}
			isRedis := b.Kind == "redis"
			if isRedis != wantRedis {
				continue
			}
			if b.IsDefault || cfg == nil {
				if cand, gErr := s.store.GetDatabaseWithSecret(b.ResourceID); gErr == nil && cand != nil {
					cfg = cand
					if schema == "" && b.DefaultSchema != "" {
						schema = b.DefaultSchema
					}
					if b.IsDefault {
						break
					}
				}
			}
		}
		// 2. If project has no binding, auto-select if global pool has exactly 1 matching resource
		if cfg == nil {
			all, _ := s.store.ListAllDatabases()
			var matches []store.DatabaseConfig
			for _, d := range all {
				if (d.Kind == "redis") == wantRedis {
					matches = append(matches, d)
				}
			}
			if len(matches) == 1 {
				cfg, _ = s.store.GetDatabaseWithSecret(matches[0].ID)
			}
		}
		if cfg == nil {
			if wantRedis {
				return nil, schema, errors.New("no Redis alias specified and no default Redis bound to this project; call project_context or db_schema first")
			}
			return nil, schema, errors.New("no database alias specified and no default database bound to this project; call project_context or db_schema first")
		}
	} else {
		cfg, err = s.store.GetDatabaseByAlias("", alias)
		if err != nil || cfg == nil {
			return nil, schema, fmt.Errorf("database %q not found", alias)
		}
		if (cfg.Kind == "redis") != wantRedis {
			return nil, schema, fmt.Errorf("resource %q has kind %q", alias, cfg.Kind)
		}
		// Inherit project's bound default_schema when caller omitted schema
		if schema == "" {
			for _, b := range bindings {
				if b.ResourceType == "database" && b.ResourceID == cfg.ID && b.DefaultSchema != "" {
					schema = b.DefaultSchema
					break
				}
			}
		}
	}
	return cfg, schema, nil
}

func activeDBScopePrefix(c ToolCallContext) string {
	envTag := strings.ToLower(strings.TrimSpace(argStr(c.Args, "env")))
	if sid := strings.TrimSpace(c.SessionID); sid != "" {
		return "sess:" + sid + ":env=" + envTag + ":"
	}
	if c.Token != nil && c.Token.ID != "" {
		return "tok:" + c.Token.ID + ":env=" + envTag + ":"
	}
	return ""
}

func (s *Server) getActiveDBSelection(c ToolCallContext, dbID string) (dbSelection, bool) {
	pfx := activeDBScopePrefix(c)
	if pfx == "" || dbID == "" {
		return dbSelection{}, false
	}
	s.sessMu.RLock()
	sel, ok := s.activeDB[pfx+dbID]
	s.sessMu.RUnlock()
	return sel, ok
}

func (s *Server) setActiveDBSelection(c ToolCallContext, dbID, database, schema string) {
	pfx := activeDBScopePrefix(c)
	if pfx == "" || dbID == "" {
		return
	}
	s.sessMu.Lock()
	s.activeDB[pfx+dbID] = dbSelection{Database: database, Schema: schema}
	s.sessMu.Unlock()
}

// resolveSQLRoute resolves the DB config via the active/requested Environment (applying mount overrides & lattice guardrails).
func (s *Server) resolveSQLRoute(c ToolCallContext, alias, database, schema string) (resolvedDBRoute, string, error) {
	route, err := s.resolveEnvDBRoute(c, alias, schema, false)
	if err != nil {
		return route, "", err
	}
	cfg := route.Config
	resolvedSchema := route.Schema
	effDB := strings.TrimSpace(database)
	if effDB == "" {
		if sel, ok := s.getActiveDBSelection(c, cfg.ID); ok {
			if sel.Database != "" {
				effDB = sel.Database
			}
			if strings.TrimSpace(schema) == "" && sel.Schema != "" {
				resolvedSchema = sel.Schema
			}
		}
	} else if strings.TrimSpace(schema) == "" && (cfg.Kind == "postgres" || cfg.Kind == "mssql") && !strings.EqualFold(effDB, strings.TrimSpace(cfg.DBName)) {
		// Switching PostgreSQL/SQL Server database without explicit schema defaults to public/dbo instead of stale bound schema
		if cfg.Kind == "mssql" {
			resolvedSchema = "dbo"
		} else {
			resolvedSchema = "public"
		}
	}

	// Smart PostgreSQL / SQL Server multi-DB binding fix: if project binding put a database name in default_schema
	// and caller omitted `database`, check L1 cached database catalog and auto-route database + default schema.
	defaultTwoLevelSchema := "public"
	if cfg.Kind == "mssql" {
		defaultTwoLevelSchema = "dbo"
	}
	if effDB == "" && (cfg.Kind == "postgres" || cfg.Kind == "mssql") && resolvedSchema != "" && !strings.EqualFold(resolvedSchema, defaultTwoLevelSchema) && s.store != nil {
		if payload, _, ok := s.store.GetDBMetadataCache(cfg.ID, "databases"); ok && payload != "" {
			var cachedDBs []string
			if json.Unmarshal([]byte(payload), &cachedDBs) == nil {
				for _, dbName := range cachedDBs {
					if strings.EqualFold(dbName, resolvedSchema) {
						effDB = dbName
						resolvedSchema = defaultTwoLevelSchema
						break
					}
				}
			}
		}
	}

	if effDB != "" {
		cfg, err = dbconn.WithDatabase(cfg, effDB)
		if err != nil {
			route.Config = cfg
			return route, resolvedSchema, err
		}
	}
	route.Config = cfg
	route.Schema = resolvedSchema
	return route, resolvedSchema, nil
}

func (s *Server) resolveSQLTarget(c ToolCallContext, alias, database, schema string) (*store.DatabaseConfig, string, error) {
	route, resolvedSchema, err := s.resolveSQLRoute(c, alias, database, schema)
	return route.Config, resolvedSchema, err
}

func formatSQLTarget(cfg *store.DatabaseConfig, schema string) string {
	t := cfg.Alias
	dbName := dbconn.DefaultDatabaseFor(cfg)
	if (cfg.Kind == "postgres" || cfg.Kind == "mssql") && dbName != "" {
		t += "/" + dbName
	}
	if schema != "" && !strings.EqualFold(schema, dbName) {
		t += "/" + schema
	}
	return t
}

func compactTables(tables []dbconn.TableInfo, search string, limit int) ([]map[string]any, int, bool) {
	q := strings.ToLower(strings.TrimSpace(search))
	filtered := make([]dbconn.TableInfo, 0, len(tables))
	for _, t := range tables {
		if q == "" || strings.Contains(strings.ToLower(t.Name), q) {
			filtered = append(filtered, t)
		}
	}
	total := len(filtered)
	truncated := total > limit
	if truncated {
		filtered = filtered[:limit]
	}
	out := make([]map[string]any, 0, len(filtered))
	for _, t := range filtered {
		item := map[string]any{"name": t.Name}
		if t.Rows > 0 {
			item["rows"] = t.Rows
		}
		out = append(out, item)
	}
	return out, total, truncated
}

func containsIgnoreCase(list []string, target string) bool {
	for _, s := range list {
		if strings.EqualFold(s, target) {
			return true
		}
	}
	return false
}

func (s *Server) registerDatabaseTools() {
	// 2. Database & Redis Tools (Token-efficient, supports PostgreSQL multi-database switching)
	s.register(ToolSpec{
		Name:        "db_schema",
		Description: "List authorized databases, filter cached tenant DBs/schemas locally, or list tables.",
		InputSchema: objSchema(map[string]any{
			"cwd":      prop("string", "Optional project directory for auto-selecting bound database"),
			"env":      prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":    prop("string", "Database alias. Omit to list all authorized data sources."),
			"database": prop("string", "Target database name (e.g. PostgreSQL tenant DB). Omit to use active/default database."),
			"schema":   prop("string", "Target schema name (or MySQL DB). Provide with/without database to list tables."),
			"search":   prop("string", "Keyword filter applied locally to cached databases/schemas/tables (saves tokens & DB load)."),
			"limit":    prop("integer", "Max items to return (default 30, max 100)."),
			"refresh":  prop("boolean", "Bypass local metadata cache and re-sync from server."),
		}),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 || len(sc.RedisAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			schema := argStr(c.Args, "schema")
			search := argStr(c.Args, "search")
			// Auto-route to the project's bound default DB & search tables when caller passes search (e.g. cwd + search="user")
			autoSearchTables := false
			if alias == "" && database == "" && schema == "" {
				if search != "" {
					if cfgAuto, schAuto, errAuto := s.resolveSQLTarget(c, "", "", ""); errAuto == nil && cfgAuto != nil {
						alias = cfgAuto.Alias
						if schAuto != "" {
							schema = schAuto
						} else {
							schema = dbconn.DefaultSchemaFor(cfgAuto)
						}
						autoSearchTables = true
					}
				}
			}
			if alias == "" && database == "" && schema == "" {
				all, err := s.store.ListDatabases(c.Token.WorkspaceID)
				if err != nil {
					return ToolResult{}, err
				}
				allowed := make([]map[string]any, 0)
				for _, d := range all {
					if (d.Kind == "redis" && c.Token.Scopes.AllowsRedis(d.Alias)) || (d.Kind != "redis" && c.Token.Scopes.AllowsDB(d.Alias)) {
						entry := map[string]any{
							"alias":            d.Alias,
							"kind":             d.Kind,
							"writable":         !d.ReadOnly,
							"default_database": dbconn.DefaultDatabaseFor(&d),
							"default_schema":   dbconn.DefaultSchemaFor(&d),
						}
						if sel, ok := s.getActiveDBSelection(c, d.ID); ok && sel.Database != "" {
							entry["active_database"] = sel.Database
						}
						if d.Note != "" {
							entry["note"] = d.Note
						}
						allowed = append(allowed, entry)
					}
				}
				return ToolResult{Data: allowed, Target: "all", PrivacySummary: fmt.Sprintf("%d sources", len(allowed))}, nil
			}

			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token is not authorized for database %q", cfg.Alias)
			}

			limit := argInt(c.Args, "limit", 30)
			if limit <= 0 {
				limit = 30
			}
			if limit > 100 {
				limit = 100
			}
			refresh := argBool(c.Args, "refresh", false)

			// When caller specifies database, schema, or auto-routed cwd+search, return compact L2 cached tables
			if database != "" || schema != "" || autoSearchTables {
				effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
				target := formatSQLTarget(cfg, effSchema)
				if sErr != nil {
					return ToolResult{Target: target, Denied: true, PrivacySummary: sErr.Error()}, sErr
				}
				tRes, err := s.db.ListTablesCached(ctx, cfg, effSchema, refresh)
				if err != nil {
					return ToolResult{Target: target}, err
				}
				compact, totalTables, truncated := compactTables(tRes.Tables, search, limit)
				cacheTag := "live"
				if tRes.FromCache {
					cacheTag = "cached"
				}
				payload := map[string]any{
					"alias":        cfg.Alias,
					"kind":         cfg.Kind,
					"database":     tRes.Database,
					"schema":       tRes.Schema,
					"tables":       compact,
					"total_tables": totalTables,
					"truncated":    truncated,
					"from_cache":   tRes.FromCache,
				}
				if cfg.Note != "" {
					payload["note"] = cfg.Note
				}
				if truncated {
					payload["hint"] = "Table list truncated; pass `search` to filter locally."
				}
				return ToolResult{
					Data:           payload,
					Target:         target,
					PrivacySummary: fmt.Sprintf("%d/%d tables (%s)", len(compact), totalTables, cacheTag),
				}, nil
			}

			// PostgreSQL / SQL Server catalog discovery: return L1 cached databases list (filtered locally by search)
			if cfg.Kind == "postgres" || cfg.Kind == "mssql" {
				dRes, err := s.db.ListDatabases(ctx, cfg, search, limit, refresh)
				if err != nil {
					return ToolResult{Target: cfg.Alias}, err
				}
				cacheTag := "live"
				if dRes.FromCache {
					cacheTag = "cached"
				}
				payload := map[string]any{
					"alias":            cfg.Alias,
					"kind":             cfg.Kind,
					"active_database":  dbconn.DefaultDatabaseFor(cfg),
					"default_database": dRes.DefaultDatabase,
					"databases":        dRes.Databases,
					"total_databases":  dRes.TotalDatabases,
					"matched_count":    dRes.MatchedCount,
					"truncated":        dRes.Truncated,
					"from_cache":       dRes.FromCache,
				}
				if cfg.Note != "" {
					payload["note"] = cfg.Note
				}
				if dRes.Truncated {
					payload["hint"] = "Pass `search` to filter cached databases locally, or call `db_switch` / pass `database` to inspect tables."
				}
				return ToolResult{
					Data:           payload,
					Target:         cfg.Alias,
					PrivacySummary: fmt.Sprintf("%d/%d dbs (%s)", len(dRes.Databases), dRes.TotalDatabases, cacheTag),
				}, nil
			}

			// MySQL / SQLite: return L1 cached schemas (= databases in MySQL)
			sRes, err := s.db.ListSchemas(ctx, cfg, search, limit, refresh)
			if err != nil {
				return ToolResult{Target: cfg.Alias}, err
			}
			cacheTag := "live"
			if sRes.FromCache {
				cacheTag = "cached"
			}
			payload := map[string]any{
				"alias":          cfg.Alias,
				"kind":           cfg.Kind,
				"default_schema": sRes.DefaultSchema,
				"schemas":        sRes.Schemas,
				"total_schemas":  sRes.TotalSchemas,
				"matched_count":  sRes.MatchedCount,
				"truncated":      sRes.Truncated,
				"from_cache":     sRes.FromCache,
			}
			if cfg.Note != "" {
				payload["note"] = cfg.Note
			}
			if sRes.Truncated {
				payload["hint"] = "Pass `search` to filter locally, or pass `schema` to list tables."
			}
			return ToolResult{
				Data:           payload,
				Target:         cfg.Alias,
				PrivacySummary: fmt.Sprintf("%d/%d schemas (%s)", len(sRes.Schemas), sRes.TotalSchemas, cacheTag),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_switch",
		Description: "Switch active database/schema for subsequent SQL tool calls on this server.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":      prop("string", "Optional project directory for auto-selecting bound database"),
			"env":      prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":    prop("string", "Optional database alias"),
			"database": prop("string", "Target database name to switch to"),
			"schema":   prop("string", "Optional schema inside the target database (defaults to public for PostgreSQL)"),
		}, "database"),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			schema := argStr(c.Args, "schema")
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			// Verify target database is reachable & warm its L1/L2 cache
			sRes, err := s.db.ListSchemas(ctx, cfg, "", 20, false)
			if err != nil {
				return ToolResult{Target: formatSQLTarget(cfg, resolvedSchema)}, err
			}
			effSchema := strings.TrimSpace(resolvedSchema)
			if effSchema == "" || (len(sRes.Schemas) > 0 && !containsIgnoreCase(sRes.Schemas, effSchema)) {
				effSchema = sRes.DefaultSchema
			}
			effDB := dbconn.DefaultDatabaseFor(cfg)
			s.setActiveDBSelection(c, cfg.ID, effDB, effSchema)

			topNames := make([]string, 0, 15)
			tableCount := 0
			if tRes, tErr := s.db.ListTablesCached(ctx, cfg, effSchema, false); tErr == nil {
				tableCount = len(tRes.Tables)
				for i := 0; i < len(tRes.Tables) && i < 15; i++ {
					topNames = append(topNames, tRes.Tables[i].Name)
				}
			}
			target := formatSQLTarget(cfg, effSchema)
			return ToolResult{
				Data: map[string]any{
					"alias":       cfg.Alias,
					"database":    effDB,
					"schema":      effSchema,
					"schemas":     sRes.Schemas,
					"table_count": tableCount,
					"top_tables":  topNames,
				},
				Target:         target,
				PrivacySummary: fmt.Sprintf("switched -> %s (%d tables)", effDB, tableCount),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_query",
		Description: "Run a read-only query (SQL for PG/MySQL/ClickHouse/MSSQL/Oracle/SQLite, or JSON/collection.find() for MongoDB) with automatic row limits and column masking.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":      prop("string", "Optional project directory for auto-selecting bound database"),
			"env":      prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":    prop("string", "Optional database alias"),
			"database": prop("string", "Optional target database name (overrides active/default database for this call)"),
			"schema":   prop("string", "Optional schema name"),
			"sql":      prop("string", "Read-only SQL statement (SELECT / WITH / EXPLAIN / SHOW) or MongoDB JSON / collection.find({...})"),
		}, "sql"),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			rawSQL := argStr(c.Args, "sql")
			schema := argStr(c.Args, "schema")
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
			target := formatSQLTarget(cfg, effSchema)
			if sErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked schema: " + sErr.Error()}, sErr
			}
			if _, vErr := policy.ValidateReadOnlySQLForKind(cfg.Kind, rawSQL, cfg.MaxRows); vErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked query: " + vErr.Error()}, vErr
			}
			res, err := s.db.QueryReadOnly(ctx, cfg, effSchema, rawSQL)
			if err != nil {
				errMsg := err.Error()
				if strings.Contains(strings.ToLower(errMsg), "does not exist") || strings.Contains(strings.ToLower(errMsg), "doesn't exist") {
					err = fmt.Errorf("%w [hint: queried database=%q schema=%q on %q; if targeting another tenant DB pass database=\"...\" or call db_schema(alias=%q, search=\"...\")]", err, dbconn.DefaultDatabaseFor(cfg), effSchema, cfg.Alias, cfg.Alias)
				}
				return ToolResult{Target: target}, err
			}
			summary := fmt.Sprintf("%d rows · %dms", res.RowCount, res.DurationMs)
			if len(res.MaskedCols) > 0 {
				summary += fmt.Sprintf(" · masked(%s)", strings.Join(res.MaskedCols, ","))
			}
			return ToolResult{Data: res, Target: target, PrivacySummary: summary}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_execute",
		Description: "Execute write SQL (or MongoDB write JSON op) on a writable DB. Multi-statement statements[] runs in an ACID transaction where supported (PG/MySQL/MSSQL/Oracle/SQLite). Confirm with user first.",
		InputSchema: objSchema(map[string]any{
			"cwd":        prop("string", "Optional project directory"),
			"env":        prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":      prop("string", "Optional database alias (omit for project default)"),
			"database":   prop("string", "Optional target database name"),
			"schema":     prop("string", "Optional schema name"),
			"sql":        prop("string", "Single write SQL statement (UPDATE/DELETE must include WHERE) or MongoDB write JSON op"),
			"statements": strArrayProp("Atomic tx SQL list (all-or-nothing, alternative to sql; not supported on ClickHouse/MongoDB)"),
		}),
		Annotations: writeHints("Execute Database Write SQL", true),
		Visible:     func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			rawSQL := argStr(c.Args, "sql")
			statements := argStrSlice(c.Args, "statements")
			schema := argStr(c.Args, "schema")
			if len(statements) == 0 && rawSQL != "" {
				statements = []string{rawSQL}
			}
			route, resolvedSchema, rErr := s.resolveSQLRoute(c, alias, database, schema)
			cfg := route.Config
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			if route.OrigReadOnly {
				err := fmt.Errorf("database %q is read-only; enable「允许写入」for this database in Devgent Box Data settings to permit writes", cfg.Alias)
				return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: "blocked: database readonly"}, err
			}
			if gErr := policy.CheckGate(route.Guardrail.DataMutate, "db_execute", route.EnvSlug); gErr != nil {
				return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: "blocked: env guardrail"}, gErr
			}
			if route.Guardrail.IsForceReadOnlyTx() {
				err := fmt.Errorf("guardrail enforces force_ro_tx in environment %q; write SQL is blocked", route.EnvSlug)
				return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: "blocked: force_ro_tx"}, err
			}
			effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
			target := formatSQLTarget(cfg, effSchema)
			if sErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked schema: " + sErr.Error()}, sErr
			}
			if len(statements) == 0 {
				err := fmt.Errorf("either sql or statements[] is required")
				return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked write SQL: empty"}, err
			}
			for i, stSQL := range statements {
				if _, vErr := policy.ValidateWriteQueryForKind(cfg.Kind, stSQL, len(statements)); vErr != nil {
					if len(statements) > 1 {
						vErr = fmt.Errorf("statement #%d blocked: %w", i+1, vErr)
					}
					return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked write query: " + vErr.Error()}, vErr
				}
			}
			res, err := s.db.ExecuteWriteBatch(ctx, cfg, effSchema, statements)
			if err != nil {
				errMsg := err.Error()
				if strings.Contains(strings.ToLower(errMsg), "does not exist") || strings.Contains(strings.ToLower(errMsg), "doesn't exist") {
					err = fmt.Errorf("%w [hint: executed on database=%q schema=%q on %q; pass database=\"...\" if targeting another tenant DB]", err, dbconn.DefaultDatabaseFor(cfg), effSchema, cfg.Alias)
				}
				return ToolResult{Target: target}, err
			}
			summary := fmt.Sprintf("WRITE · %d rows affected · %dms", res.RowsAffected, res.DurationMs)
			if len(statements) > 1 {
				summary = fmt.Sprintf("WRITE TX (%d stmts) · %d rows affected · %dms", len(statements), res.RowsAffected, res.DurationMs)
			}
			return ToolResult{Data: res, Target: target, PrivacySummary: summary}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_describe_table",
		Description: "Get columns, types, keys, and comments for a SQL table (or sampled fields for a MongoDB collection).",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":      prop("string", "Optional project directory"),
			"env":      prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":    prop("string", "Optional database alias"),
			"database": prop("string", "Optional target database name"),
			"schema":   prop("string", "Optional schema name"),
			"table":    prop("string", "Table name (or schema.table)"),
		}, "table"),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			table := argStr(c.Args, "table")
			schema := argStr(c.Args, "schema")
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
			target := formatSQLTarget(cfg, effSchema) + "." + table
			if sErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: sErr.Error()}, sErr
			}
			cols, err := s.db.DescribeTable(ctx, cfg, effSchema, table)
			if err != nil {
				return ToolResult{Target: target}, err
			}
			resp := map[string]any{"alias": cfg.Alias, "database": dbconn.DefaultDatabaseFor(cfg), "schema": effSchema, "table": table, "columns": cols}
			// Cross-asset linkage: attach compact code references when cwd matches an indexed workspace
			if s.codegraph != nil && c.Token != nil && c.Token.Scopes.RepoRead {
				if ws := s.resolveWorkspace(c); ws != nil {
					if err := s.codegraph.EnsureIndex(ctx, ws.ID, ws.Path, false); err == nil {
						if tr, tErr := s.codegraph.FindTableReferences(ctx, ws.ID, table, 6); tErr == nil && (tr.TotalMatches > 0 || len(tr.Constraints) > 0) {
							resp["code_impact"] = tr
						}
					}
				}
			}
			return ToolResult{
				Data:           resp,
				Target:         target,
				PrivacySummary: fmt.Sprintf("%d columns", len(cols)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_explain",
		Description: "Run read-only EXPLAIN plan for a SQL or MongoDB query.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":      prop("string", "Optional project directory"),
			"env":      prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":    prop("string", "Optional database alias"),
			"database": prop("string", "Optional target database name"),
			"schema":   prop("string", "Optional schema name"),
			"sql":      prop("string", "Read-only SQL statement to explain"),
		}, "sql"),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			rawSQL := argStr(c.Args, "sql")
			schema := argStr(c.Args, "schema")
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
			target := formatSQLTarget(cfg, effSchema)
			if sErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: sErr.Error()}, sErr
			}
			plan, err := s.db.Explain(ctx, cfg, effSchema, rawSQL)
			if err != nil {
				return ToolResult{Target: target}, err
			}
			return ToolResult{
				Data:           map[string]any{"alias": cfg.Alias, "database": dbconn.DefaultDatabaseFor(cfg), "schema": effSchema, "plan": plan},
				Target:         target,
				PrivacySummary: vault.DigestSummary([]byte(plan)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "redis_scan",
		Description: "Scan Redis keys safely via cursor SCAN (never KEYS *).",
		InputSchema: objSchema(map[string]any{
			"cwd":     prop("string", "Optional project directory"),
			"env":     prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"alias":   prop("string", "Optional Redis alias"),
			"pattern": prop("string", "Glob pattern (default *)"),
			"cursor":  prop("integer", "Scan cursor (default 0)"),
		}),
		Visible: func(sc policy.Scopes) bool { return len(sc.RedisAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			route, rErr := s.resolveEnvDBRoute(c, alias, "", true)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			cfg := route.Config
			if !c.Token.Scopes.AllowsRedis(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies redis %q", cfg.Alias)
			}
			pattern := strings.TrimSpace(argStr(c.Args, "pattern"))
			if (pattern == "" || pattern == "*") && route.KeyPrefix != "" {
				pattern = route.KeyPrefix + "*"
			}
			res, err := s.db.RedisScan(ctx, cfg, pattern, uint64(argInt(c.Args, "cursor", 0)), 30)
			if err != nil {
				return ToolResult{Target: cfg.Alias}, err
			}
			return ToolResult{
				Data:           res,
				Target:         cfg.Alias,
				PrivacySummary: fmt.Sprintf("scanned %d keys · next_cursor=%d", len(res.Keys), res.Cursor),
			}, nil
		},
	})
}
