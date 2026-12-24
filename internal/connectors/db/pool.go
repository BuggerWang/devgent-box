package dbconn

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgxpool"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/redis/go-redis/v9"
	go_ora "github.com/sijms/go-ora/v2"
	"go.mongodb.org/mongo-driver/v2/mongo"
	mongoopts "go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/BuggerWang/devgent-box/internal/netutil"
	"github.com/BuggerWang/devgent-box/internal/store"
)

const (
	dbPoolIdleTTL       = 5 * time.Minute
	dbMaxConcPerTarget  = 6
	dbMaxPoolsPerTarget = 12
)

// Concurrency-safe global dial router for go-sql-driver/mysql (registered once in init).
type mysqlRoute struct {
	realAddr string
	tunnelID string
	proxyURL string
	dialer   TunnelDialer
}

var mysqlRoutes sync.Map // key -> mysqlRoute

func init() {
	mysql.RegisterDialContext("loreline_routed", func(ctx context.Context, routeKey string) (net.Conn, error) {
		v, ok := mysqlRoutes.Load(routeKey)
		if !ok {
			return nil, fmt.Errorf("mysql route %q expired or unregistered", routeKey)
		}
		rt := v.(mysqlRoute)
		if rt.tunnelID != "" && rt.dialer != nil {
			return rt.dialer.DialContext(ctx, rt.tunnelID, "tcp", rt.realAddr)
		}
		if rt.proxyURL != "" {
			return netutil.DialViaProxy(ctx, rt.proxyURL, "tcp", rt.realAddr)
		}
		d := net.Dialer{Timeout: 8 * time.Second}
		return d.DialContext(ctx, "tcp", rt.realAddr)
	})
}

type pooledPG struct {
	pool     *pgxpool.Pool
	dbID     string
	tunnelID string
	lastUsed time.Time
}

type pooledMySQL struct {
	db       *sql.DB
	dbID     string
	tunnelID string
	routeKey string
	lastUsed time.Time
}

type pooledRedis struct {
	client   *redis.Client
	dbID     string
	tunnelID string
	lastUsed time.Time
}

type pooledSQL struct {
	db       *sql.DB
	dbID     string
	tunnelID string
	lastUsed time.Time
}

type pooledMongo struct {
	client   *mongo.Client
	dbID     string
	tunnelID string
	lastUsed time.Time
}

// routedNetDialer routes TCP connections through SSH jump-host tunnels or SOCKS5/HTTP proxies,
// satisfying mssql.HostDialer, go-ora DialerContext, and MongoDB ContextDialer simultaneously.
type routedNetDialer struct {
	tunnelID string
	proxyURL string
	dialer   TunnelDialer
}

func (r routedNetDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if r.tunnelID != "" && r.dialer != nil {
		return r.dialer.DialContext(ctx, r.tunnelID, network, addr)
	}
	if r.proxyURL != "" {
		return netutil.DialViaProxy(ctx, r.proxyURL, network, addr)
	}
	d := net.Dialer{Timeout: 8 * time.Second}
	return d.DialContext(ctx, network, addr)
}

func (r routedNetDialer) HostName() string {
	h, _ := os.Hostname()
	if h == "" {
		return "devgent-box"
	}
	return h
}

type connPoolHub struct {
	mu         sync.Mutex
	pg         map[string]*pooledPG
	mysql      map[string]*pooledMySQL
	sqlGeneric map[string]*pooledSQL
	mongo      map[string]*pooledMongo
	redis      map[string]*pooledRedis
	sems       map[string]chan struct{}
	stopCh     chan struct{}
}

func newConnPoolHub() *connPoolHub {
	h := &connPoolHub{
		pg:         make(map[string]*pooledPG),
		mysql:      make(map[string]*pooledMySQL),
		sqlGeneric: make(map[string]*pooledSQL),
		mongo:      make(map[string]*pooledMongo),
		redis:      make(map[string]*pooledRedis),
		sems:       make(map[string]chan struct{}),
		stopCh:     make(chan struct{}),
	}
	go h.reapLoop()
	return h
}

func (h *connPoolHub) Close() {
	select {
	case <-h.stopCh:
	default:
		close(h.stopCh)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, e := range h.pg {
		e.pool.Close()
		delete(h.pg, k)
	}
	for k, e := range h.mysql {
		_ = e.db.Close()
		if e.routeKey != "" {
			mysqlRoutes.Delete(e.routeKey)
		}
		delete(h.mysql, k)
	}
	for k, e := range h.redis {
		_ = e.client.Close()
		delete(h.redis, k)
	}
	for k, e := range h.sqlGeneric {
		_ = e.db.Close()
		delete(h.sqlGeneric, k)
	}
	for k, e := range h.mongo {
		_ = e.client.Disconnect(context.Background())
		delete(h.mongo, k)
	}
}

func (h *connPoolHub) reapLoop() {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-h.stopCh:
			return
		case <-ticker.C:
			now := time.Now()
			h.mu.Lock()
			for k, e := range h.pg {
				if now.Sub(e.lastUsed) > dbPoolIdleTTL {
					e.pool.Close()
					delete(h.pg, k)
				}
			}
			for k, e := range h.mysql {
				if now.Sub(e.lastUsed) > dbPoolIdleTTL {
					_ = e.db.Close()
					if e.routeKey != "" {
						mysqlRoutes.Delete(e.routeKey)
					}
					delete(h.mysql, k)
				}
			}
			for k, e := range h.redis {
				if now.Sub(e.lastUsed) > dbPoolIdleTTL {
					_ = e.client.Close()
					delete(h.redis, k)
				}
			}
			for k, e := range h.sqlGeneric {
				if now.Sub(e.lastUsed) > dbPoolIdleTTL {
					_ = e.db.Close()
					delete(h.sqlGeneric, k)
				}
			}
			for k, e := range h.mongo {
				if now.Sub(e.lastUsed) > dbPoolIdleTTL {
					_ = e.client.Disconnect(context.Background())
					delete(h.mongo, k)
				}
			}
			h.mu.Unlock()
		}
	}
}

func (h *connPoolHub) InvalidateDB(dbID string) {
	if dbID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, e := range h.pg {
		if e.dbID == dbID {
			e.pool.Close()
			delete(h.pg, k)
		}
	}
	for k, e := range h.mysql {
		if e.dbID == dbID {
			_ = e.db.Close()
			if e.routeKey != "" {
				mysqlRoutes.Delete(e.routeKey)
			}
			delete(h.mysql, k)
		}
	}
	for k, e := range h.redis {
		if e.dbID == dbID {
			_ = e.client.Close()
			delete(h.redis, k)
		}
	}
	for k, e := range h.sqlGeneric {
		if e.dbID == dbID {
			_ = e.db.Close()
			delete(h.sqlGeneric, k)
		}
	}
	for k, e := range h.mongo {
		if e.dbID == dbID {
			_ = e.client.Disconnect(context.Background())
			delete(h.mongo, k)
		}
	}
}

func (h *connPoolHub) InvalidateByTunnelHosts(hostIDs []string) []string {
	if len(hostIDs) == 0 {
		return nil
	}
	targets := make(map[string]bool, len(hostIDs))
	for _, id := range hostIDs {
		if id != "" {
			targets[id] = true
		}
	}
	if len(targets) == 0 {
		return nil
	}

	eMP := make(map[string]bool)
	h.mu.Lock()
	for k, e := range h.pg {
		if targets[e.tunnelID] {
			eMP[e.dbID] = true
			e.pool.Close()
			delete(h.pg, k)
		}
	}
	for k, e := range h.mysql {
		if targets[e.tunnelID] {
			eMP[e.dbID] = true
			_ = e.db.Close()
			if e.routeKey != "" {
				mysqlRoutes.Delete(e.routeKey)
			}
			delete(h.mysql, k)
		}
	}
	for k, e := range h.redis {
		if targets[e.tunnelID] {
			eMP[e.dbID] = true
			_ = e.client.Close()
			delete(h.redis, k)
		}
	}
	for k, e := range h.sqlGeneric {
		if targets[e.tunnelID] {
			eMP[e.dbID] = true
			_ = e.db.Close()
			delete(h.sqlGeneric, k)
		}
	}
	for k, e := range h.mongo {
		if targets[e.tunnelID] {
			eMP[e.dbID] = true
			_ = e.client.Disconnect(context.Background())
			delete(h.mongo, k)
		}
	}
	h.mu.Unlock()

	out := make([]string, 0, len(eMP))
	for dbID := range eMP {
		out = append(out, dbID)
	}
	return out
}

func (h *connPoolHub) acquireSlot(ctx context.Context, key string) (func(), error) {
	if key == "" {
		key = "ephemeral"
	}
	h.mu.Lock()
	sem, ok := h.sems[key]
	if !ok {
		sem = make(chan struct{}, dbMaxConcPerTarget)
		h.sems[key] = sem
	}
	h.mu.Unlock()

	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("database concurrency limit reached for %s: %w", key, ctx.Err())
	}
}

func dbSig(cfg *store.DatabaseConfig, extra string) string {
	sum := sha256.New()
	_, _ = fmt.Fprintf(sum, "%s|%s|%s|%d|%s|%s|%s|%s|%s|%s",
		cfg.ID, cfg.Kind, cfg.Host, cfg.Port, cfg.Username, cfg.Password, cfg.DBName, cfg.TunnelHostID, cfg.ProxyURL, extra)
	return hex.EncodeToString(sum.Sum(nil))[:20]
}

func (h *connPoolHub) getPG(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (*pgxpool.Pool, func(), error) {
	sig := dbSig(cfg, "")
	if cfg.ID != "" {
		h.mu.Lock()
		if e, ok := h.pg[sig]; ok {
			e.lastUsed = time.Now()
			p := e.pool
			h.mu.Unlock()
			return p, func() {}, nil
		}
		h.mu.Unlock()
	}

	port := cfg.Port
	if port <= 0 {
		port = 5432
	}
	targetDB := strings.TrimSpace(cfg.DBName)
	if targetDB == "" {
		targetDB = "postgres"
	}
	poolCfg, err := pgxpool.ParseConfig(fmt.Sprintf("host=%s port=%d user=%s sslmode=prefer",
		cfg.Host, port, cfg.Username))
	if err != nil {
		return nil, nil, err
	}
	poolCfg.ConnConfig.Database = targetDB
	poolCfg.ConnConfig.Password = cfg.Password
	poolCfg.ConnConfig.ConnectTimeout = 8 * time.Second
	poolCfg.MaxConns = 3
	poolCfg.MinConns = 0
	poolCfg.MaxConnIdleTime = 2 * time.Minute
	poolCfg.MaxConnLifetime = 15 * time.Minute

	if cfg.TunnelHostID != "" && dialer != nil {
		tunnelID := cfg.TunnelHostID
		poolCfg.ConnConfig.DialFunc = func(dctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(dctx, tunnelID, network, addr)
		}
	} else if cfg.ProxyURL != "" {
		pURL := cfg.ProxyURL
		poolCfg.ConnConfig.DialFunc = func(dctx context.Context, network, addr string) (net.Conn, error) {
			return netutil.DialViaProxy(dctx, pURL, network, addr)
		}
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, nil, err
	}
	if cfg.ID == "" {
		return pool, func() { pool.Close() }, nil
	}

	var evicted []*pgxpool.Pool
	h.mu.Lock()
	if existing, ok := h.pg[sig]; ok {
		existing.lastUsed = time.Now()
		h.mu.Unlock()
		pool.Close()
		return existing.pool, func() {}, nil
	}
	// Enforce bounded LRU pool cap per database config ID to protect server max_connections
	for {
		count := 0
		var oldestKey string
		var oldestTime time.Time
		for k, e := range h.pg {
			if e.dbID == cfg.ID {
				count++
				if oldestKey == "" || e.lastUsed.Before(oldestTime) {
					oldestKey = k
					oldestTime = e.lastUsed
				}
			}
		}
		if count < dbMaxPoolsPerTarget || oldestKey == "" {
			break
		}
		evicted = append(evicted, h.pg[oldestKey].pool)
		delete(h.pg, oldestKey)
	}
	h.pg[sig] = &pooledPG{pool: pool, dbID: cfg.ID, tunnelID: cfg.TunnelHostID, lastUsed: time.Now()}
	h.mu.Unlock()

	for _, ep := range evicted {
		ep.Close()
	}
	return pool, func() {}, nil
}

func (h *connPoolHub) getMySQL(cfg *store.DatabaseConfig, dialer TunnelDialer, schema string) (*sql.DB, func(), error) {
	effSchema := strings.TrimSpace(schema)
	if effSchema == "" {
		effSchema = strings.TrimSpace(cfg.DBName)
	}
	sig := dbSig(cfg, effSchema)
	if cfg.ID != "" {
		h.mu.Lock()
		if e, ok := h.mysql[sig]; ok {
			e.lastUsed = time.Now()
			db := e.db
			h.mu.Unlock()
			return db, func() {}, nil
		}
		h.mu.Unlock()
	}

	port := cfg.Port
	if port <= 0 {
		port = 3306
	}
	realAddr := net.JoinHostPort(cfg.Host, strconv.Itoa(port))

	mc := mysql.NewConfig()
	mc.User = cfg.Username
	mc.Passwd = cfg.Password
	mc.DBName = effSchema
	mc.TLSConfig = "preferred"
	mc.Timeout = 8 * time.Second
	mc.ReadTimeout = 12 * time.Second
	mc.WriteTimeout = 10 * time.Second
	mc.ParseTime = true

	var routeKey string
	if (cfg.TunnelHostID != "" && dialer != nil) || cfg.ProxyURL != "" {
		routeKey = sig
		mysqlRoutes.Store(routeKey, mysqlRoute{
			realAddr: realAddr,
			tunnelID: cfg.TunnelHostID,
			proxyURL: cfg.ProxyURL,
			dialer:   dialer,
		})
		mc.Net = "loreline_routed"
		mc.Addr = routeKey
	} else {
		mc.Net = "tcp"
		mc.Addr = realAddr
	}

	db, err := sql.Open("mysql", mc.FormatDSN())
	if err != nil {
		if routeKey != "" {
			mysqlRoutes.Delete(routeKey)
		}
		return nil, nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(3 * time.Minute)
	db.SetConnMaxLifetime(15 * time.Minute)

	if cfg.ID == "" {
		return db, func() {
			_ = db.Close()
			if routeKey != "" {
				mysqlRoutes.Delete(routeKey)
			}
		}, nil
	}

	var evicted []*pooledMySQL
	h.mu.Lock()
	if existing, ok := h.mysql[sig]; ok {
		existing.lastUsed = time.Now()
		h.mu.Unlock()
		_ = db.Close()
		return existing.db, func() {}, nil
	}
	for {
		count := 0
		var oldestKey string
		var oldestTime time.Time
		for k, e := range h.mysql {
			if e.dbID == cfg.ID {
				count++
				if oldestKey == "" || e.lastUsed.Before(oldestTime) {
					oldestKey = k
					oldestTime = e.lastUsed
				}
			}
		}
		if count < dbMaxPoolsPerTarget || oldestKey == "" {
			break
		}
		evicted = append(evicted, h.mysql[oldestKey])
		delete(h.mysql, oldestKey)
	}
	h.mysql[sig] = &pooledMySQL{db: db, dbID: cfg.ID, tunnelID: cfg.TunnelHostID, routeKey: routeKey, lastUsed: time.Now()}
	h.mu.Unlock()

	for _, em := range evicted {
		_ = em.db.Close()
		if em.routeKey != "" {
			mysqlRoutes.Delete(em.routeKey)
		}
	}
	return db, func() {}, nil
}

func (h *connPoolHub) getRedis(cfg *store.DatabaseConfig, dialer TunnelDialer) (*redis.Client, func()) {
	sig := dbSig(cfg, "")
	if cfg.ID != "" {
		h.mu.Lock()
		if e, ok := h.redis[sig]; ok {
			e.lastUsed = time.Now()
			c := e.client
			h.mu.Unlock()
			return c, func() {}
		}
		h.mu.Unlock()
	}

	port := cfg.Port
	if port <= 0 {
		port = 6379
	}
	dbIdx := 0
	if cfg.DBName != "" {
		dbIdx, _ = strconv.Atoi(cfg.DBName)
	}
	redisUser := ""
	if cfg.Password != "" {
		redisUser = strings.TrimSpace(cfg.Username)
	}
	opts := &redis.Options{
		Addr:            net.JoinHostPort(cfg.Host, strconv.Itoa(port)),
		Username:        redisUser,
		Password:        cfg.Password,
		DB:              dbIdx,
		Protocol:        2,
		DisableIdentity: true,
		DialTimeout:     8 * time.Second,
		ReadTimeout:     6 * time.Second,
		WriteTimeout:    6 * time.Second,
		PoolSize:        4,
		MinIdleConns:    0,
		ConnMaxIdleTime: 3 * time.Minute,
	}
	if cfg.TunnelHostID != "" && dialer != nil {
		tunnelID := cfg.TunnelHostID
		opts.Dialer = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, tunnelID, network, addr)
		}
	} else if cfg.ProxyURL != "" {
		pURL := cfg.ProxyURL
		opts.Dialer = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return netutil.DialViaProxy(ctx, pURL, network, addr)
		}
	}
	rdb := redis.NewClient(opts)
	if cfg.ID == "" {
		return rdb, func() { _ = rdb.Close() }
	}

	var evicted []*redis.Client
	h.mu.Lock()
	if existing, ok := h.redis[sig]; ok {
		existing.lastUsed = time.Now()
		h.mu.Unlock()
		_ = rdb.Close()
		return existing.client, func() {}
	}
	for {
		count := 0
		var oldestKey string
		var oldestTime time.Time
		for k, e := range h.redis {
			if e.dbID == cfg.ID {
				count++
				if oldestKey == "" || e.lastUsed.Before(oldestTime) {
					oldestKey = k
					oldestTime = e.lastUsed
				}
			}
		}
		if count < dbMaxPoolsPerTarget || oldestKey == "" {
			break
		}
		evicted = append(evicted, h.redis[oldestKey].client)
		delete(h.redis, oldestKey)
	}
	h.redis[sig] = &pooledRedis{client: rdb, dbID: cfg.ID, tunnelID: cfg.TunnelHostID, lastUsed: time.Now()}
	h.mu.Unlock()
	for _, ec := range evicted {
		_ = ec.Close()
	}
	return rdb, func() {}
}

func (h *connPoolHub) getPooledSQL(cfg *store.DatabaseConfig, extra string, build func() (*sql.DB, error)) (*sql.DB, func(), error) {
	sig := dbSig(cfg, extra)
	if cfg.ID != "" {
		h.mu.Lock()
		if e, ok := h.sqlGeneric[sig]; ok {
			e.lastUsed = time.Now()
			db := e.db
			h.mu.Unlock()
			return db, func() {}, nil
		}
		h.mu.Unlock()
	}
	db, err := build()
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(3 * time.Minute)
	db.SetConnMaxLifetime(15 * time.Minute)
	if cfg.ID == "" {
		return db, func() { _ = db.Close() }, nil
	}
	var evicted []*sql.DB
	h.mu.Lock()
	if existing, ok := h.sqlGeneric[sig]; ok {
		existing.lastUsed = time.Now()
		h.mu.Unlock()
		_ = db.Close()
		return existing.db, func() {}, nil
	}
	for {
		count := 0
		var oldestKey string
		var oldestTime time.Time
		for k, e := range h.sqlGeneric {
			if e.dbID == cfg.ID {
				count++
				if oldestKey == "" || e.lastUsed.Before(oldestTime) {
					oldestKey = k
					oldestTime = e.lastUsed
				}
			}
		}
		if count < dbMaxPoolsPerTarget || oldestKey == "" {
			break
		}
		evicted = append(evicted, h.sqlGeneric[oldestKey].db)
		delete(h.sqlGeneric, oldestKey)
	}
	h.sqlGeneric[sig] = &pooledSQL{db: db, dbID: cfg.ID, tunnelID: cfg.TunnelHostID, lastUsed: time.Now()}
	h.mu.Unlock()
	for _, edb := range evicted {
		_ = edb.Close()
	}
	return db, func() {}, nil
}

func (h *connPoolHub) getClickHouse(cfg *store.DatabaseConfig, dialer TunnelDialer, database string) (*sql.DB, func(), error) {
	effDB := strings.TrimSpace(database)
	if effDB == "" {
		effDB = strings.TrimSpace(cfg.DBName)
	}
	if effDB == "" {
		effDB = "default"
	}
	return h.getPooledSQL(cfg, effDB, func() (*sql.DB, error) {
		port := cfg.Port
		if port <= 0 {
			port = 9000
		}
		proto := clickhouse.Native
		if port == 8123 || port == 8443 {
			proto = clickhouse.HTTP
		}
		user := strings.TrimSpace(cfg.Username)
		if user == "" {
			user = "default"
		}
		rd := routedNetDialer{tunnelID: cfg.TunnelHostID, proxyURL: cfg.ProxyURL, dialer: dialer}
		opts := &clickhouse.Options{
			Protocol: proto,
			Addr:     []string{net.JoinHostPort(cfg.Host, strconv.Itoa(port))},
			Auth: clickhouse.Auth{
				Database: effDB,
				Username: user,
				Password: cfg.Password,
			},
			DialTimeout: 8 * time.Second,
			ReadTimeout: 15 * time.Second,
			DialContext: func(ctx context.Context, addr string) (net.Conn, error) {
				return rd.DialContext(ctx, "tcp", addr)
			},
		}
		if proto == clickhouse.HTTP && ((cfg.TunnelHostID != "" && dialer != nil) || cfg.ProxyURL != "") {
			opts.TransportFunc = func(tr *http.Transport) (http.RoundTripper, error) {
				tr.DialContext = rd.DialContext
				return tr, nil
			}
		}
		return clickhouse.OpenDB(opts), nil
	})
}

func (h *connPoolHub) getMSSQL(cfg *store.DatabaseConfig, dialer TunnelDialer, database string) (*sql.DB, func(), error) {
	effDB := strings.TrimSpace(database)
	if effDB == "" {
		effDB = strings.TrimSpace(cfg.DBName)
	}
	if effDB == "" {
		effDB = "master"
	}
	return h.getPooledSQL(cfg, effDB, func() (*sql.DB, error) {
		port := cfg.Port
		if port <= 0 {
			port = 1433
		}
		q := url.Values{}
		q.Set("database", effDB)
		q.Set("connection timeout", "8")
		q.Set("encrypt", "disable")
		u := &url.URL{
			Scheme:   "sqlserver",
			User:     url.UserPassword(cfg.Username, cfg.Password),
			Host:     net.JoinHostPort(cfg.Host, strconv.Itoa(port)),
			RawQuery: q.Encode(),
		}
		conn, err := mssql.NewConnector(u.String())
		if err != nil {
			return nil, err
		}
		if (cfg.TunnelHostID != "" && dialer != nil) || cfg.ProxyURL != "" {
			conn.Dialer = routedNetDialer{tunnelID: cfg.TunnelHostID, proxyURL: cfg.ProxyURL, dialer: dialer}
		}
		return sql.OpenDB(conn), nil
	})
}

func (h *connPoolHub) getOracle(cfg *store.DatabaseConfig, dialer TunnelDialer) (*sql.DB, func(), error) {
	service := strings.TrimSpace(cfg.DBName)
	if service == "" {
		service = "ORCL"
	}
	return h.getPooledSQL(cfg, service, func() (*sql.DB, error) {
		port := cfg.Port
		if port <= 0 {
			port = 1521
		}
		connStr := go_ora.BuildUrl(cfg.Host, port, service, cfg.Username, cfg.Password, map[string]string{
			"CONNECTION TIMEOUT": "8",
		})
		var c driver.Connector = go_ora.NewConnector(connStr)
		if oc, ok := c.(*go_ora.OracleConnector); ok && ((cfg.TunnelHostID != "" && dialer != nil) || cfg.ProxyURL != "") {
			oc.Dialer(routedNetDialer{tunnelID: cfg.TunnelHostID, proxyURL: cfg.ProxyURL, dialer: dialer})
		}
		return sql.OpenDB(c), nil
	})
}

func (h *connPoolHub) getMongo(cfg *store.DatabaseConfig, dialer TunnelDialer) (*mongo.Client, func(), error) {
	sig := dbSig(cfg, "")
	if cfg.ID != "" {
		h.mu.Lock()
		if e, ok := h.mongo[sig]; ok {
			e.lastUsed = time.Now()
			c := e.client
			h.mu.Unlock()
			return c, func() {}, nil
		}
		h.mu.Unlock()
	}

	port := cfg.Port
	if port <= 0 {
		port = 27017
	}
	opts := mongoopts.Client().
		SetHosts([]string{net.JoinHostPort(cfg.Host, strconv.Itoa(port))}).
		SetConnectTimeout(8 * time.Second).
		SetServerSelectionTimeout(8 * time.Second).
		SetMaxPoolSize(6)

	if strings.TrimSpace(cfg.Username) != "" || cfg.Password != "" {
		authDB := strings.TrimSpace(cfg.DefaultSchema)
		if authDB == "" {
			authDB = "admin"
		}
		opts.SetAuth(mongoopts.Credential{
			AuthSource: authDB,
			Username:   cfg.Username,
			Password:   cfg.Password,
		})
	}
	if (cfg.TunnelHostID != "" && dialer != nil) || cfg.ProxyURL != "" {
		opts.SetDialer(routedNetDialer{tunnelID: cfg.TunnelHostID, proxyURL: cfg.ProxyURL, dialer: dialer})
	}

	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, nil, err
	}
	if cfg.ID == "" {
		return client, func() { _ = client.Disconnect(context.Background()) }, nil
	}

	var evicted []*mongo.Client
	h.mu.Lock()
	if existing, ok := h.mongo[sig]; ok {
		existing.lastUsed = time.Now()
		h.mu.Unlock()
		_ = client.Disconnect(context.Background())
		return existing.client, func() {}, nil
	}
	for {
		count := 0
		var oldestKey string
		var oldestTime time.Time
		for k, e := range h.mongo {
			if e.dbID == cfg.ID {
				count++
				if oldestKey == "" || e.lastUsed.Before(oldestTime) {
					oldestKey = k
					oldestTime = e.lastUsed
				}
			}
		}
		if count < dbMaxPoolsPerTarget || oldestKey == "" {
			break
		}
		evicted = append(evicted, h.mongo[oldestKey].client)
		delete(h.mongo, oldestKey)
	}
	h.mongo[sig] = &pooledMongo{client: client, dbID: cfg.ID, tunnelID: cfg.TunnelHostID, lastUsed: time.Now()}
	h.mu.Unlock()
	for _, ec := range evicted {
		_ = ec.Disconnect(context.Background())
	}
	return client, func() {}, nil
}
