package dbconn

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

// TunnelDialer abstracts SSH jump-host tunneling (Dependency Inversion).
type TunnelDialer interface {
	DialContext(ctx context.Context, tunnelHostID, network, addr string) (net.Conn, error)
}

// MetadataCache abstracts persistent L1/L2 schema & table metadata caching (Dependency Inversion).
type MetadataCache interface {
	GetDBMetadataCache(dbID, cacheKey string) (payloadJSON string, syncedAt string, ok bool)
	SetDBMetadataCache(dbID, cacheKey, payloadJSON string) (syncedAt string, err error)
	ClearDBMetadataCache(dbID string) error
}

type TestResult struct {
	OK          bool   `json:"ok"`
	LatencyMs   int64  `json:"latency_ms"`
	Version     string `json:"version,omitempty"`
	SchemaCount int    `json:"schema_count,omitempty"`
	Error       string `json:"error,omitempty"`
}

type DatabaseListResult struct {
	Databases       []string `json:"databases"`
	TotalDatabases  int      `json:"total_databases"`
	MatchedCount    int      `json:"matched_count"`
	Truncated       bool     `json:"truncated"`
	DefaultDatabase string   `json:"default_database"`
	CachedAt        string   `json:"cached_at"`
	FromCache       bool     `json:"from_cache"`
}

type SchemaListResult struct {
	Database      string   `json:"database,omitempty"`
	Schemas       []string `json:"schemas"`
	TotalSchemas  int      `json:"total_schemas"`
	MatchedCount  int      `json:"matched_count"`
	Truncated     bool     `json:"truncated"`
	DefaultSchema string   `json:"default_schema"`
	CachedAt      string   `json:"cached_at"`
	FromCache     bool     `json:"from_cache"`
}

type TableInfo struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	Rows   int64  `json:"rows"`
}

type TableListResult struct {
	Database  string      `json:"database,omitempty"`
	Schema    string      `json:"schema"`
	Tables    []TableInfo `json:"tables"`
	CachedAt  string      `json:"cached_at"`
	FromCache bool        `json:"from_cache"`
}

type CacheStats struct {
	Hits   int64 `json:"hits"`
	Misses int64 `json:"misses"`
}

type ColumnInfo struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	PrimaryKey bool   `json:"primary_key"`
	DefaultVal string `json:"default_val,omitempty"`
	Comment    string `json:"comment,omitempty"`
}

type QueryResult struct {
	Database    string   `json:"database,omitempty"`
	Schema      string   `json:"schema,omitempty"`
	Columns     []string `json:"columns"`
	Rows        [][]any  `json:"rows"`
	RowCount    int      `json:"row_count"`
	DurationMs  int64    `json:"duration_ms"`
	MaskedCols  []string `json:"masked_cols"`
	ExecutedSQL string   `json:"executed_sql"`
}

type StatementExecResult struct {
	Index        int      `json:"index"`
	RowsAffected int64    `json:"rows_affected"`
	LastInsertID int64    `json:"last_insert_id,omitempty"`
	Columns      []string `json:"columns,omitempty"`
	Rows         [][]any  `json:"rows,omitempty"`
	ExecutedSQL  string   `json:"executed_sql"`
}

type ExecResult struct {
	Database     string                `json:"database,omitempty"`
	Schema       string                `json:"schema,omitempty"`
	RowsAffected int64                 `json:"rows_affected"`
	LastInsertID int64                 `json:"last_insert_id,omitempty"`
	Columns      []string              `json:"columns,omitempty"`
	Rows         [][]any               `json:"rows,omitempty"`
	Statements   []StatementExecResult `json:"statements,omitempty"`
	Committed    bool                  `json:"committed,omitempty"`
	DurationMs   int64                 `json:"duration_ms"`
	ExecutedSQL  string                `json:"executed_sql,omitempty"`
}

type DBMetricPoint struct {
	Timestamp     string  `json:"ts"`
	ActiveConns   int     `json:"active_conns"`
	MaxConns      int     `json:"max_conns"`
	CacheHitRatio float64 `json:"cache_hit_ratio"`
	QPS           float64 `json:"qps"`
	SizeMB        float64 `json:"size_mb"`
	RawTxCount    int64   `json:"-"`
}

type SlowQuery struct {
	PID        string `json:"pid"`
	State      string `json:"state"`
	DurationMs int64  `json:"duration_ms"`
	Query      string `json:"query"`
}

type DBMetricsResponse struct {
	Current     DBMetricPoint   `json:"current"`
	History     []DBMetricPoint `json:"history"`
	SlowQueries []SlowQuery     `json:"slow_queries"`
}

type RedisMetricPoint struct {
	Timestamp     string           `json:"ts"`
	UsedMemoryMB  float64          `json:"used_memory_mb"`
	HitRatio      float64          `json:"hit_ratio"`
	OpsPerSec     int64            `json:"ops_per_sec"`
	Connected     int64            `json:"connected_clients"`
	TotalKeys     int64            `json:"total_keys"`
	EvictedKeys   int64            `json:"evicted_keys"`
	UptimeSeconds int64            `json:"uptime_seconds"`
	DBKeyCounts   map[string]int64 `json:"db_key_counts,omitempty"`
}

type RedisMetricsResponse struct {
	Current RedisMetricPoint   `json:"current"`
	History []RedisMetricPoint `json:"history"`
}

type RedisKeyEntry struct {
	Key    string `json:"key"`
	Type   string `json:"type"`
	TTLSec int64  `json:"ttl_sec"`
	Size   int64  `json:"size"`
	Value  string `json:"value,omitempty"`
}

type RedisScanResult struct {
	Cursor    uint64          `json:"cursor"`
	DBIndex   int             `json:"db_index"`
	TotalKeys int64           `json:"total_keys"`
	Keys      []RedisKeyEntry `json:"keys"`
}

type RedisHashField struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

type RedisZSetItem struct {
	Member string  `json:"member"`
	Score  float64 `json:"score"`
}

type RedisKeyDetail struct {
	Key       string           `json:"key"`
	Type      string           `json:"type"`
	TTLSec    int64            `json:"ttl_sec"`
	Size      int64            `json:"size"`
	Value     string           `json:"value,omitempty"`
	Items     []string         `json:"items,omitempty"`
	Fields    []RedisHashField `json:"fields,omitempty"`
	ZSetItems []RedisZSetItem  `json:"zset_items,omitempty"`
	Masked    bool             `json:"masked,omitempty"`
	Truncated bool             `json:"truncated,omitempty"`
}

// SQLDriver is the strategy interface implemented by PostgreSQL, MySQL, and SQLite.
type SQLDriver interface {
	Ping(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (string, error)
	ListDatabases(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error)
	ListSchemas(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error)
	ListTables(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string) ([]TableInfo, error)
	DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, table string) ([]ColumnInfo, error)
	QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (QueryResult, error)
	ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string, safeSQLs []string) (ExecResult, error)
	Explain(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeSQL string) (string, error)
	Metrics(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (DBMetricPoint, []SlowQuery, error)
}

type qpsSample struct {
	txCount int64
	at      time.Time
}

type cachedDBMetric struct {
	resp DBMetricsResponse
	at   time.Time
}

type cachedRedisMetric struct {
	resp RedisMetricsResponse
	at   time.Time
}

type Manager struct {
	dialer          TunnelDialer
	ephemeral       *vault.EphemeralStore
	cache           MetadataCache
	pools           *connPoolHub
	drivers         map[string]SQLDriver
	mu              sync.Mutex
	dbHist          map[string]*telemetry.RingBuffer[DBMetricPoint]
	prevQPS         map[string]qpsSample
	redisHist       map[string]*telemetry.RingBuffer[RedisMetricPoint]
	dbMetricLast    map[string]cachedDBMetric
	redisMetricLast map[string]cachedRedisMetric
	cacheHits       atomic.Int64
	cacheMisses     atomic.Int64
}

func NewManager(dialer TunnelDialer, eph *vault.EphemeralStore) *Manager {
	if eph == nil {
		eph = vault.NewEphemeralStore()
	}
	pools := newConnPoolHub()
	return &Manager{
		dialer:    dialer,
		ephemeral: eph,
		pools:     pools,
		drivers: map[string]SQLDriver{
			"postgres":   postgresDriver{pools: pools},
			"mysql":      mysqlDriver{pools: pools},
			"sqlite":     sqliteDriver{},
			"clickhouse": clickhouseDriver{pools: pools},
			"mssql":      mssqlDriver{pools: pools},
			"oracle":     oracleDriver{pools: pools},
			"mongodb":    mongoDriver{pools: pools},
		},
		dbHist:          make(map[string]*telemetry.RingBuffer[DBMetricPoint]),
		prevQPS:         make(map[string]qpsSample),
		redisHist:       make(map[string]*telemetry.RingBuffer[RedisMetricPoint]),
		dbMetricLast:    make(map[string]cachedDBMetric),
		redisMetricLast: make(map[string]cachedRedisMetric),
	}
}

func (m *Manager) Close() {
	if m.pools != nil {
		m.pools.Close()
	}
}

func (m *Manager) InvalidateDB(dbID string) {
	if m.pools != nil {
		m.pools.InvalidateDB(dbID)
	}
	if dbID == "" {
		return
	}
	m.mu.Lock()
	prefix := dbID + ":"
	for k := range m.dbMetricLast {
		if k == dbID || strings.HasPrefix(k, prefix) {
			delete(m.dbMetricLast, k)
		}
	}
	delete(m.redisMetricLast, dbID)
	m.mu.Unlock()
}

// InvalidateByTunnelHosts closes all pooled DB/Redis/Mongo sockets dialed via any of hostIDs.
func (m *Manager) InvalidateByTunnelHosts(hostIDs []string) {
	if m.pools == nil || len(hostIDs) == 0 {
		return
	}
	evictedDBs := m.pools.InvalidateByTunnelHosts(hostIDs)
	if len(evictedDBs) == 0 {
		return
	}
	m.mu.Lock()
	for _, dbID := range evictedDBs {
		prefix := dbID + ":"
		for k := range m.dbMetricLast {
			if k == dbID || strings.HasPrefix(k, prefix) {
				delete(m.dbMetricLast, k)
			}
		}
		delete(m.redisMetricLast, dbID)
	}
	m.mu.Unlock()
}

func (m *Manager) SetCache(c MetadataCache) {
	m.cache = c
}

func (m *Manager) CacheStats() CacheStats {
	return CacheStats{
		Hits:   m.cacheHits.Load(),
		Misses: m.cacheMisses.Load(),
	}
}

func (m *Manager) effectiveConfig(cfg *store.DatabaseConfig) *store.DatabaseConfig {
	cp := *cfg
	if cfg.ID != "" {
		if tmp, ok := m.ephemeral.Get(cfg.ID); ok && tmp != "" {
			cp.Password = tmp
		}
	}
	return &cp
}

// WithDatabase returns a shallow copy of cfg targeting a different database on the same server.
// Validates database identifier safety and resets stale PostgreSQL DefaultSchema when switching DBs.
func WithDatabase(cfg *store.DatabaseConfig, database string) (*store.DatabaseConfig, error) {
	if cfg == nil {
		return nil, fmt.Errorf("database config is nil")
	}
	target := strings.TrimSpace(database)
	if target == "" || strings.EqualFold(target, strings.TrimSpace(cfg.DBName)) {
		cp := *cfg
		return &cp, nil
	}
	if err := policy.ValidateSchemaName(target, cfg.AllowedSchemas); err != nil {
		return nil, fmt.Errorf("invalid or disallowed database %q: %w", target, err)
	}
	cp := *cfg
	cp.DBName = target
	if cp.Kind == "postgres" && cp.DefaultSchema != "" && !strings.EqualFold(cp.DefaultSchema, "public") {
		cp.DefaultSchema = "public"
	}
	if cp.Kind == "mssql" && cp.DefaultSchema != "" && !strings.EqualFold(cp.DefaultSchema, "dbo") {
		cp.DefaultSchema = "dbo"
	}
	return &cp, nil
}

// DefaultDatabaseFor returns the configured default database name.
func DefaultDatabaseFor(cfg *store.DatabaseConfig) string {
	if s := strings.TrimSpace(cfg.DBName); s != "" {
		return s
	}
	switch cfg.Kind {
	case "postgres":
		return "postgres"
	case "clickhouse":
		return "default"
	case "mssql":
		return "master"
	case "oracle":
		return "ORCL"
	case "mongodb":
		return "test"
	case "sqlite":
		return "main"
	default:
		return ""
	}
}

// DefaultSchemaFor returns the configured default schema or engine convention.
func DefaultSchemaFor(cfg *store.DatabaseConfig) string {
	if cfg.Kind == "mongodb" {
		// In MongoDB, DefaultSchema optionally stores authSource while DBName is the active database
		if s := strings.TrimSpace(cfg.DBName); s != "" {
			return s
		}
		return "test"
	}
	if s := strings.TrimSpace(cfg.DefaultSchema); s != "" {
		return s
	}
	switch cfg.Kind {
	case "postgres":
		return "public"
	case "mssql":
		return "dbo"
	case "oracle":
		return strings.ToUpper(strings.TrimSpace(cfg.Username))
	case "clickhouse":
		if s := strings.TrimSpace(cfg.DBName); s != "" {
			return s
		}
		return "default"
	case "mysql":
		return strings.TrimSpace(cfg.DBName)
	case "sqlite":
		return "main"
	default:
		return ""
	}
}

// ResolveEffectiveSchema picks the target schema and validates it against identifier rules & allowed_schemas.
func ResolveEffectiveSchema(cfg *store.DatabaseConfig, requested string) (string, error) {
	target := strings.TrimSpace(requested)
	if target == "" {
		target = DefaultSchemaFor(cfg)
	}
	if target == "" {
		return "", nil
	}
	if (cfg.Kind == "postgres" && strings.EqualFold(target, "public")) ||
		(cfg.Kind == "mssql" && strings.EqualFold(target, "dbo")) {
		return target, nil
	}
	if err := policy.ValidateSchemaName(target, cfg.AllowedSchemas); err != nil {
		return "", err
	}
	return target, nil
}

func (m *Manager) TestConnection(ctx context.Context, cfg *store.DatabaseConfig) TestResult {
	start := time.Now()
	eff := m.effectiveConfig(cfg)
	if eff.Kind == "redis" {
		ver, err := pingRedis(ctx, m.pools, eff, m.dialer)
		if err != nil {
			return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
		}
		return TestResult{OK: true, LatencyMs: time.Since(start).Milliseconds(), Version: ver}
	}
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return TestResult{OK: false, Error: fmt.Sprintf("unsupported database kind %q", eff.Kind)}
	}
	ver, err := drv.Ping(ctx, eff, m.dialer)
	if err != nil {
		return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
	}
	res := TestResult{OK: true, LatencyMs: time.Since(start).Milliseconds(), Version: ver}
	// Warm L1 database & schema directory cache immediately when testing a saved SQL connection
	if eff.ID != "" && m.cache != nil {
		if dbs, dErr := m.ListDatabases(ctx, eff, "", 1, true); dErr == nil && dbs.TotalDatabases > 0 {
			res.SchemaCount = dbs.TotalDatabases
		} else if list, sErr := m.ListSchemas(ctx, eff, "", 1, true); sErr == nil {
			res.SchemaCount = list.TotalSchemas
		}
	}
	return res
}

// ListDatabases returns L1 cached databases on the SQL server (e.g. pg_database in PostgreSQL)
// with instant local prefix/substring filtering so 2,000+ tenant databases incur zero DB load on search.
func (m *Manager) ListDatabases(ctx context.Context, cfg *store.DatabaseConfig, search string, limit int, refresh bool) (DatabaseListResult, error) {
	eff := m.effectiveConfig(cfg)
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return DatabaseListResult{}, fmt.Errorf("database kind %q does not support SQL databases", eff.Kind)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	var rawDBs []string
	var cachedAt string
	fromCache := false

	if !refresh && eff.ID != "" && m.cache != nil {
		if payload, ts, hit := m.cache.GetDBMetadataCache(eff.ID, "databases"); hit {
			if err := json.Unmarshal([]byte(payload), &rawDBs); err == nil {
				cachedAt = ts
				fromCache = true
				m.cacheHits.Add(1)
			}
		}
	}

	if !fromCache {
		m.cacheMisses.Add(1)
		fetched, err := drv.ListDatabases(ctx, eff, m.dialer)
		if err != nil {
			return DatabaseListResult{}, err
		}
		rawDBs = fetched
		if eff.ID != "" && m.cache != nil {
			if b, err := json.Marshal(rawDBs); err == nil {
				if ts, err := m.cache.SetDBMetadataCache(eff.ID, "databases", string(b)); err == nil {
					cachedAt = ts
				}
			}
		}
		if cachedAt == "" {
			cachedAt = time.Now().UTC().Format(time.RFC3339)
		}
	}

	allowed := policy.FilterAllowedSchemas(rawDBs, eff.AllowedSchemas)
	defDB := DefaultDatabaseFor(eff)

	q := strings.ToLower(strings.TrimSpace(search))
	var matched []string
	if q == "" {
		matched = make([]string, 0, len(allowed))
		hasDefault := false
		for _, dbName := range allowed {
			if defDB != "" && strings.EqualFold(dbName, defDB) {
				hasDefault = true
				continue
			}
			matched = append(matched, dbName)
		}
		if hasDefault {
			matched = append([]string{defDB}, matched...)
		}
	} else {
		prefixHits := make([]string, 0, 32)
		subHits := make([]string, 0, 32)
		for _, dbName := range allowed {
			low := strings.ToLower(dbName)
			if strings.HasPrefix(low, q) {
				prefixHits = append(prefixHits, dbName)
			} else if strings.Contains(low, q) {
				subHits = append(subHits, dbName)
			}
		}
		matched = append(prefixHits, subHits...)
	}

	matchedCount := len(matched)
	truncated := matchedCount > limit
	if truncated {
		matched = matched[:limit]
	}

	return DatabaseListResult{
		Databases:       matched,
		TotalDatabases:  len(allowed),
		MatchedCount:    matchedCount,
		Truncated:       truncated,
		DefaultDatabase: defDB,
		CachedAt:        cachedAt,
		FromCache:       fromCache,
	}, nil
}

// ListSchemas returns L1 cached schemas inside eff.DBName with fast local search and pagination.
func (m *Manager) ListSchemas(ctx context.Context, cfg *store.DatabaseConfig, search string, limit int, refresh bool) (SchemaListResult, error) {
	eff := m.effectiveConfig(cfg)
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return SchemaListResult{}, fmt.Errorf("database kind %q does not support SQL schemas", eff.Kind)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	var rawSchemas []string
	var cachedAt string
	fromCache := false
	cacheKey := "schemas:" + DefaultDatabaseFor(eff)

	if !refresh && eff.ID != "" && m.cache != nil {
		if payload, ts, hit := m.cache.GetDBMetadataCache(eff.ID, cacheKey); hit {
			if err := json.Unmarshal([]byte(payload), &rawSchemas); err == nil {
				cachedAt = ts
				fromCache = true
				m.cacheHits.Add(1)
			}
		}
	}

	if !fromCache {
		m.cacheMisses.Add(1)
		fetched, err := drv.ListSchemas(ctx, eff, m.dialer)
		if err != nil {
			return SchemaListResult{}, err
		}
		rawSchemas = fetched
		if eff.ID != "" && m.cache != nil {
			if b, err := json.Marshal(rawSchemas); err == nil {
				if ts, err := m.cache.SetDBMetadataCache(eff.ID, cacheKey, string(b)); err == nil {
					cachedAt = ts
				}
			}
		}
		if cachedAt == "" {
			cachedAt = time.Now().UTC().Format(time.RFC3339)
		}
	}

	allowed := rawSchemas
	if eff.Kind != "postgres" && eff.Kind != "mssql" {
		allowed = policy.FilterAllowedSchemas(rawSchemas, eff.AllowedSchemas)
	}
	defSchema := DefaultSchemaFor(eff)
	if len(allowed) > 0 {
		foundDef := false
		for _, s := range allowed {
			if strings.EqualFold(s, defSchema) {
				foundDef = true
				break
			}
		}
		if !foundDef {
			defSchema = allowed[0]
		}
	}

	q := strings.ToLower(strings.TrimSpace(search))
	var matched []string
	if q == "" {
		// Pin default schema to top for convenience
		matched = make([]string, 0, len(allowed))
		hasDefault := false
		for _, s := range allowed {
			if defSchema != "" && strings.EqualFold(s, defSchema) {
				hasDefault = true
				continue
			}
			matched = append(matched, s)
		}
		if hasDefault {
			matched = append([]string{defSchema}, matched...)
		}
	} else {
		prefixHits := make([]string, 0, 32)
		subHits := make([]string, 0, 32)
		for _, s := range allowed {
			low := strings.ToLower(s)
			if strings.HasPrefix(low, q) {
				prefixHits = append(prefixHits, s)
			} else if strings.Contains(low, q) {
				subHits = append(subHits, s)
			}
		}
		matched = append(prefixHits, subHits...)
	}

	matchedCount := len(matched)
	truncated := matchedCount > limit
	if truncated {
		matched = matched[:limit]
	}

	return SchemaListResult{
		Database:      DefaultDatabaseFor(eff),
		Schemas:       matched,
		TotalSchemas:  len(allowed),
		MatchedCount:  matchedCount,
		Truncated:     truncated,
		DefaultSchema: defSchema,
		CachedAt:      cachedAt,
		FromCache:     fromCache,
	}, nil
}

// ListTablesCached returns L2 cached tables for a specific (database, schema) (lazy-loaded).
func (m *Manager) ListTablesCached(ctx context.Context, cfg *store.DatabaseConfig, schema string, refresh bool) (TableListResult, error) {
	eff := m.effectiveConfig(cfg)
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return TableListResult{}, fmt.Errorf("database kind %q does not support SQL tables", eff.Kind)
	}
	targetSchema, err := ResolveEffectiveSchema(eff, schema)
	if err != nil {
		return TableListResult{}, err
	}

	dbKey := DefaultDatabaseFor(eff)
	cacheKey := "tables:" + dbKey + ":" + targetSchema
	if !refresh && eff.ID != "" && m.cache != nil {
		if payload, ts, hit := m.cache.GetDBMetadataCache(eff.ID, cacheKey); hit {
			var tables []TableInfo
			if err := json.Unmarshal([]byte(payload), &tables); err == nil {
				m.cacheHits.Add(1)
				return TableListResult{
					Database:  dbKey,
					Schema:    targetSchema,
					Tables:    tables,
					CachedAt:  ts,
					FromCache: true,
				}, nil
			}
		}
	}

	m.cacheMisses.Add(1)
	tables, err := drv.ListTables(ctx, eff, m.dialer, targetSchema)
	if err != nil {
		return TableListResult{}, err
	}
	cachedAt := time.Now().UTC().Format(time.RFC3339)
	if eff.ID != "" && m.cache != nil {
		if b, err := json.Marshal(tables); err == nil {
			if ts, err := m.cache.SetDBMetadataCache(eff.ID, cacheKey, string(b)); err == nil {
				cachedAt = ts
			}
		}
	}
	return TableListResult{
		Database:  dbKey,
		Schema:    targetSchema,
		Tables:    tables,
		CachedAt:  cachedAt,
		FromCache: false,
	}, nil
}

func (m *Manager) ListTables(ctx context.Context, cfg *store.DatabaseConfig, schema string) ([]TableInfo, error) {
	res, err := m.ListTablesCached(ctx, cfg, schema, false)
	if err != nil {
		return nil, err
	}
	return res.Tables, nil
}

func (m *Manager) DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, schema, table string) ([]ColumnInfo, error) {
	eff := m.effectiveConfig(cfg)
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return nil, fmt.Errorf("database kind %q does not support SQL schema description", eff.Kind)
	}
	// If table already specifies schema.table, validate that schema prefix too
	effectiveSchema := schema
	cleanTable := table
	if s, t, hasDot := strings.Cut(table, "."); hasDot {
		effectiveSchema = s
		cleanTable = t
	}
	targetSchema, err := ResolveEffectiveSchema(eff, effectiveSchema)
	if err != nil {
		return nil, err
	}
	return drv.DescribeTable(ctx, eff, m.dialer, targetSchema, cleanTable)
}

func (m *Manager) QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, schema, rawSQL string) (QueryResult, error) {
	eff := m.effectiveConfig(cfg)
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return QueryResult{}, fmt.Errorf("database kind %q does not support SQL queries", eff.Kind)
	}
	targetSchema, err := ResolveEffectiveSchema(eff, schema)
	if err != nil {
		return QueryResult{}, err
	}
	safeSQL, err := policy.ValidateReadOnlySQLForKind(eff.Kind, rawSQL, eff.MaxRows)
	if err != nil {
		return QueryResult{}, err
	}
	timeout := time.Duration(eff.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	releaseSlot, err := m.pools.acquireSlot(qctx, eff.ID)
	if err != nil {
		return QueryResult{}, err
	}
	defer releaseSlot()

	res, err := drv.QueryReadOnly(qctx, eff, m.dialer, targetSchema, safeSQL)
	if err != nil {
		return QueryResult{}, err
	}
	res.Database = DefaultDatabaseFor(eff)
	res.Schema = targetSchema
	applyColumnMask(&res, eff.MaskedColumns)
	return res, nil
}

// ExecuteWrite runs a single guardrail-checked write SQL statement (INSERT/UPDATE/DELETE/DDL)
// ONLY when the target database explicitly has ReadOnly == false (user enabled write toggle).
func (m *Manager) ExecuteWrite(ctx context.Context, cfg *store.DatabaseConfig, schema, rawSQL string) (ExecResult, error) {
	return m.ExecuteWriteBatch(ctx, cfg, schema, []string{rawSQL})
}

func batchFailure(index int, cause, rollbackErr error) error {
	if rollbackErr != nil {
		return fmt.Errorf("statement #%d failed: %w (rollback failed: %v; outcome unknown, verify before retrying)", index, cause, rollbackErr)
	}
	return fmt.Errorf("statement #%d failed (transaction rolled back): %w", index, cause)
}

const maxAtomicBatchStatements = 50

// ExecuteWriteBatch runs one or more guardrail-checked write SQL statements inside a single
// ACID transaction (all-or-nothing rollback on any failure) ONLY when ReadOnly == false.
func (m *Manager) ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, schema string, rawSQLs []string) (ExecResult, error) {
	eff := m.effectiveConfig(cfg)
	if eff.ReadOnly {
		return ExecResult{}, fmt.Errorf("database %q is read-only; enable「允许写入」in Devgent Box Data settings to execute write SQL", eff.Alias)
	}
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return ExecResult{}, fmt.Errorf("database kind %q does not support SQL writes", eff.Kind)
	}
	targetSchema, err := ResolveEffectiveSchema(eff, schema)
	if err != nil {
		return ExecResult{}, err
	}
	if len(rawSQLs) == 0 {
		return ExecResult{}, fmt.Errorf("SQL statement list is empty")
	}
	if len(rawSQLs) > maxAtomicBatchStatements {
		return ExecResult{}, fmt.Errorf("too many statements in one transaction (%d > max %d)", len(rawSQLs), maxAtomicBatchStatements)
	}
	safeSQLs := make([]string, 0, len(rawSQLs))
	for i, raw := range rawSQLs {
		cleaned, vErr := policy.ValidateWriteQueryForKind(eff.Kind, raw, len(rawSQLs))
		if vErr != nil {
			if len(rawSQLs) == 1 {
				return ExecResult{}, vErr
			}
			return ExecResult{}, fmt.Errorf("statement #%d blocked: %w", i+1, vErr)
		}
		safeSQLs = append(safeSQLs, cleaned)
	}

	timeout := time.Duration(eff.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	releaseSlot, err := m.pools.acquireSlot(qctx, eff.ID)
	if err != nil {
		return ExecResult{}, err
	}
	defer releaseSlot()

	res, err := drv.ExecuteWriteBatch(qctx, eff, m.dialer, targetSchema, safeSQLs)
	if err != nil {
		return ExecResult{}, err
	}
	res.Database = DefaultDatabaseFor(eff)
	res.Schema = targetSchema
	if len(safeSQLs) == 1 {
		res.ExecutedSQL = safeSQLs[0]
	}
	return res, nil
}

func (m *Manager) Explain(ctx context.Context, cfg *store.DatabaseConfig, schema, rawSQL string) (string, error) {
	eff := m.effectiveConfig(cfg)
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return "", fmt.Errorf("database kind %q does not support EXPLAIN", eff.Kind)
	}
	targetSchema, err := ResolveEffectiveSchema(eff, schema)
	if err != nil {
		return "", err
	}
	safeSQL, err := policy.ValidateReadOnlySQLForKind(eff.Kind, rawSQL, eff.MaxRows)
	if err != nil {
		return "", err
	}
	qctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return drv.Explain(qctx, eff, m.dialer, targetSchema, safeSQL)
}

func (m *Manager) GetDBMetricsCached(ctx context.Context, cfg *store.DatabaseConfig, maxAge time.Duration) (DBMetricsResponse, error) {
	if maxAge > 0 && cfg != nil && cfg.ID != "" {
		key := cfg.ID + ":" + DefaultDatabaseFor(cfg)
		m.mu.Lock()
		cached, ok := m.dbMetricLast[key]
		m.mu.Unlock()
		if ok && time.Since(cached.at) < maxAge {
			return cached.resp, nil
		}
	}
	return m.GetDBMetrics(ctx, cfg)
}

func (m *Manager) GetDBMetrics(ctx context.Context, cfg *store.DatabaseConfig) (DBMetricsResponse, error) {
	eff := m.effectiveConfig(cfg)
	drv, ok := m.drivers[eff.Kind]
	if !ok {
		return DBMetricsResponse{}, fmt.Errorf("unsupported SQL kind %q", eff.Kind)
	}
	pt, slow, err := drv.Metrics(ctx, eff, m.dialer)
	if err != nil {
		return DBMetricsResponse{}, err
	}

	// Real delta-based QPS computation
	now := time.Now()
	key := eff.ID + ":" + DefaultDatabaseFor(eff)
	m.mu.Lock()
	if prev, ok := m.prevQPS[eff.ID]; ok && pt.RawTxCount >= prev.txCount {
		dt := now.Sub(prev.at).Seconds()
		if dt >= 0.5 {
			pt.QPS = float64(int((float64(pt.RawTxCount-prev.txCount)/dt)*10)) / 10
		}
	}
	m.prevQPS[eff.ID] = qpsSample{txCount: pt.RawTxCount, at: now}
	buf, exists := m.dbHist[eff.ID]
	if !exists {
		buf = telemetry.NewRingBuffer[DBMetricPoint](36)
		m.dbHist[eff.ID] = buf
	}
	m.mu.Unlock()
	buf.Push(pt)
	if slow == nil {
		slow = []SlowQuery{}
	}
	out := DBMetricsResponse{Current: pt, History: buf.Snapshot(), SlowQueries: slow}
	if eff.ID != "" {
		m.mu.Lock()
		m.dbMetricLast[key] = cachedDBMetric{resp: out, at: now}
		m.mu.Unlock()
	}
	return out, nil
}

func (m *Manager) GetRedisMetricsCached(ctx context.Context, cfg *store.DatabaseConfig, maxAge time.Duration) (RedisMetricsResponse, error) {
	if maxAge > 0 && cfg != nil && cfg.ID != "" {
		m.mu.Lock()
		cached, ok := m.redisMetricLast[cfg.ID]
		m.mu.Unlock()
		if ok && time.Since(cached.at) < maxAge {
			return cached.resp, nil
		}
	}
	return m.GetRedisMetrics(ctx, cfg)
}

func (m *Manager) GetRedisMetrics(ctx context.Context, cfg *store.DatabaseConfig) (RedisMetricsResponse, error) {
	eff := m.effectiveConfig(cfg)
	pt, err := collectRedisMetrics(ctx, m.pools, eff, m.dialer)
	if err != nil {
		return RedisMetricsResponse{}, err
	}
	m.mu.Lock()
	buf, exists := m.redisHist[eff.ID]
	if !exists {
		buf = telemetry.NewRingBuffer[RedisMetricPoint](36)
		m.redisHist[eff.ID] = buf
	}
	m.mu.Unlock()
	buf.Push(pt)
	out := RedisMetricsResponse{Current: pt, History: buf.Snapshot()}
	if eff.ID != "" {
		m.mu.Lock()
		m.redisMetricLast[eff.ID] = cachedRedisMetric{resp: out, at: time.Now()}
		m.mu.Unlock()
	}
	return out, nil
}

func (m *Manager) RedisScan(ctx context.Context, cfg *store.DatabaseConfig, pattern string, cursor uint64, count int64) (RedisScanResult, error) {
	return m.RedisScanWithPreview(ctx, cfg, pattern, cursor, count, true)
}

func (m *Manager) RedisScanWithPreview(ctx context.Context, cfg *store.DatabaseConfig, pattern string, cursor uint64, count int64, preview bool) (RedisScanResult, error) {
	eff := m.effectiveConfig(cfg)
	releaseSlot, err := m.pools.acquireSlot(ctx, eff.ID)
	if err != nil {
		return RedisScanResult{}, err
	}
	defer releaseSlot()
	return scanRedisKeys(ctx, m.pools, eff, m.dialer, pattern, cursor, count, preview)
}

func (m *Manager) RedisGetKey(ctx context.Context, cfg *store.DatabaseConfig, key string) (RedisKeyDetail, error) {
	eff := m.effectiveConfig(cfg)
	releaseSlot, err := m.pools.acquireSlot(ctx, eff.ID)
	if err != nil {
		return RedisKeyDetail{}, err
	}
	defer releaseSlot()
	return getRedisKeyDetail(ctx, m.pools, eff, m.dialer, key)
}

func applyColumnMask(res *QueryResult, maskedCols []string) {
	if len(res.Columns) == 0 {
		res.MaskedCols = []string{}
		return
	}
	maskSet := map[string]struct{}{}
	for _, c := range maskedCols {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" {
			maskSet[c] = struct{}{}
		}
	}
	hitIdx := map[int]bool{}
	hitNames := []string{}
	for i, col := range res.Columns {
		_, explicit := maskSet[strings.ToLower(col)]
		if explicit || policy.IsDefaultSensitiveColumn(col) {
			hitIdx[i] = true
			hitNames = append(hitNames, col)
		}
	}
	for r := range res.Rows {
		for i := range res.Rows[r] {
			if hitIdx[i] {
				if res.Rows[r][i] != nil {
					res.Rows[r][i] = "••••"
				}
				continue
			}
			// Outbound secret redaction on non-masked string cells
			if s, ok := res.Rows[r][i].(string); ok && len(s) >= 12 {
				if red, n := policy.RedactSecrets(s); n > 0 {
					res.Rows[r][i] = red
				}
			}
		}
	}
	res.MaskedCols = hitNames
}

func normalizeValue(v any) any {
	switch x := v.(type) {
	case [16]byte:
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", x[0:4], x[4:6], x[6:8], x[8:10], x[10:16])
	case []byte:
		return string(x)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	default:
		return x
	}
}
