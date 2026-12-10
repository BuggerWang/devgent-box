package dbconn

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/BuggerWang/devgent-box/internal/netutil"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/redis/go-redis/v9"
)

const (
	dbPoolIdleTTL        = 5 * time.Minute
	dbMaxConcPerTarget   = 6
	dbMaxPoolsPerTarget  = 12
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
	lastUsed time.Time
}

type pooledMySQL struct {
	db       *sql.DB
	dbID     string
	routeKey string
	lastUsed time.Time
}

type pooledRedis struct {
	client   *redis.Client
	dbID     string
	lastUsed time.Time
}

type connPoolHub struct {
	mu      sync.Mutex
	pg      map[string]*pooledPG
	mysql   map[string]*pooledMySQL
	redis   map[string]*pooledRedis
	sems    map[string]chan struct{}
	stopCh  chan struct{}
}

func newConnPoolHub() *connPoolHub {
	h := &connPoolHub{
		pg:     make(map[string]*pooledPG),
		mysql:  make(map[string]*pooledMySQL),
		redis:  make(map[string]*pooledRedis),
		sems:   make(map[string]chan struct{}),
		stopCh: make(chan struct{}),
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
	h.pg[sig] = &pooledPG{pool: pool, dbID: cfg.ID, lastUsed: time.Now()}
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
	h.mysql[sig] = &pooledMySQL{db: db, dbID: cfg.ID, routeKey: routeKey, lastUsed: time.Now()}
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

	h.mu.Lock()
	if existing, ok := h.redis[sig]; ok {
		existing.lastUsed = time.Now()
		h.mu.Unlock()
		_ = rdb.Close()
		return existing.client, func() {}
	}
	h.redis[sig] = &pooledRedis{client: rdb, dbID: cfg.ID, lastUsed: time.Now()}
	h.mu.Unlock()
	return rdb, func() {}
}
