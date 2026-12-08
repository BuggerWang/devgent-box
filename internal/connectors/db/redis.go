package dbconn

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/redis/go-redis/v9"
)

func pingRedis(ctx context.Context, pools *connPoolHub, cfg *store.DatabaseConfig, dialer TunnelDialer) (string, error) {
	rdb, release := pools.getRedis(cfg, dialer)
	defer release()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return "", err
	}
	info, _ := rdb.Info(ctx, "server").Result()
	for _, ln := range strings.Split(info, "\n") {
		if strings.HasPrefix(ln, "redis_version:") {
			return "Redis " + strings.TrimSpace(strings.TrimPrefix(ln, "redis_version:")), nil
		}
	}
	return "Redis", nil
}

func collectRedisMetrics(ctx context.Context, pools *connPoolHub, cfg *store.DatabaseConfig, dialer TunnelDialer) (RedisMetricPoint, error) {
	rdb, release := pools.getRedis(cfg, dialer)
	defer release()
	raw, err := rdb.Info(ctx, "server", "clients", "memory", "stats", "keyspace").Result()
	if err != nil {
		return RedisMetricPoint{}, err
	}
	pt := RedisMetricPoint{Timestamp: time.Now().Format("15:04:05")}
	var hits, misses float64
	for _, ln := range strings.Split(raw, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		switch {
		case k == "used_memory":
			b, _ := strconv.ParseFloat(v, 64)
			pt.UsedMemoryMB = float64(int((b/(1024*1024))*100)) / 100
		case k == "connected_clients":
			pt.Connected, _ = strconv.ParseInt(v, 10, 64)
		case k == "instantaneous_ops_per_sec":
			pt.OpsPerSec, _ = strconv.ParseInt(v, 10, 64)
		case k == "keyspace_hits":
			hits, _ = strconv.ParseFloat(v, 64)
		case k == "keyspace_misses":
			misses, _ = strconv.ParseFloat(v, 64)
		case k == "evicted_keys":
			pt.EvictedKeys, _ = strconv.ParseInt(v, 10, 64)
		case k == "uptime_in_seconds":
			pt.UptimeSeconds, _ = strconv.ParseInt(v, 10, 64)
		case strings.HasPrefix(k, "db"):
			for _, part := range strings.Split(v, ",") {
				if strings.HasPrefix(part, "keys=") {
					n, _ := strconv.ParseInt(strings.TrimPrefix(part, "keys="), 10, 64)
					pt.TotalKeys += n
				}
			}
		}
	}
	if hits+misses > 0 {
		pt.HitRatio = float64(int((hits/(hits+misses))*1000)) / 10
	} else {
		pt.HitRatio = 100
	}
	return pt, nil
}

// scanRedisKeys performs safe cursor-based SCAN + 2-phase Pipeline (avoiding N+1 RTTs) without ever issuing KEYS *.
func scanRedisKeys(ctx context.Context, pools *connPoolHub, cfg *store.DatabaseConfig, dialer TunnelDialer, pattern string, cursor uint64, count int64) (RedisScanResult, error) {
	if pattern == "" {
		pattern = "*"
	}
	if count <= 0 || count > 100 {
		count = 30
	}
	rdb, release := pools.getRedis(cfg, dialer)
	defer release()

	keys, nextCursor, err := rdb.Scan(ctx, cursor, pattern, count).Result()
	if err != nil {
		return RedisScanResult{}, err
	}
	if len(keys) == 0 {
		return RedisScanResult{Cursor: nextCursor, Keys: []RedisKeyEntry{}}, nil
	}

	// Phase 1: Batch TYPE + TTL in 1 RTT
	metaPipe := rdb.Pipeline()
	typeCmds := make([]*redis.StatusCmd, len(keys))
	ttlCmds := make([]*redis.DurationCmd, len(keys))
	for i, k := range keys {
		typeCmds[i] = metaPipe.Type(ctx, k)
		ttlCmds[i] = metaPipe.TTL(ctx, k)
	}
	_, _ = metaPipe.Exec(ctx)

	// Phase 2: Batch value/cardinality fetch in 1 RTT (skipping masked keys)
	valPipe := rdb.Pipeline()
	strCmds := make([]*redis.StringCmd, len(keys))
	intCmds := make([]*redis.IntCmd, len(keys))
	types := make([]string, len(keys))
	maskedFlags := make([]bool, len(keys))
	for i, k := range keys {
		tp, _ := typeCmds[i].Result()
		types[i] = tp
		if isMaskedKey(k, cfg.MaskedColumns) {
			maskedFlags[i] = true
			continue
		}
		switch tp {
		case "string":
			strCmds[i] = valPipe.Get(ctx, k)
		case "list":
			intCmds[i] = valPipe.LLen(ctx, k)
		case "hash":
			intCmds[i] = valPipe.HLen(ctx, k)
		case "set":
			intCmds[i] = valPipe.SCard(ctx, k)
		case "zset":
			intCmds[i] = valPipe.ZCard(ctx, k)
		}
	}
	_, _ = valPipe.Exec(ctx)

	entries := make([]RedisKeyEntry, 0, len(keys))
	for i, k := range keys {
		ttl, _ := ttlCmds[i].Result()
		ttlSec := int64(ttl.Seconds())
		if ttl < 0 {
			ttlSec = -1
		}
		tp := types[i]
		entry := RedisKeyEntry{Key: k, Type: strings.ToUpper(tp), TTLSec: ttlSec}
		if maskedFlags[i] {
			entry.Value = "•••• (masked by policy)"
		} else {
			switch tp {
			case "string":
				if strCmds[i] != nil {
					val, _ := strCmds[i].Result()
					val, _ = policy.RedactSecrets(val)
					if len(val) > 2000 {
						val = val[:2000] + "..."
					}
					entry.Value = val
				}
			case "list":
				if intCmds[i] != nil {
					entry.Size, _ = intCmds[i].Result()
					entry.Value = fmt.Sprintf("list(%d items)", entry.Size)
				}
			case "hash":
				if intCmds[i] != nil {
					entry.Size, _ = intCmds[i].Result()
					entry.Value = fmt.Sprintf("hash(%d fields)", entry.Size)
				}
			case "set":
				if intCmds[i] != nil {
					entry.Size, _ = intCmds[i].Result()
					entry.Value = fmt.Sprintf("set(%d members)", entry.Size)
				}
			case "zset":
				if intCmds[i] != nil {
					entry.Size, _ = intCmds[i].Result()
					entry.Value = fmt.Sprintf("zset(%d members)", entry.Size)
				}
			}
		}
		entries = append(entries, entry)
	}
	return RedisScanResult{Cursor: nextCursor, Keys: entries}, nil
}

func isMaskedKey(key string, masks []string) bool {
	lk := strings.ToLower(key)
	// Built-in default sensitive key prefixes/tokens
	for _, def := range []string{"secret", "password", "passwd", "private_key", "access_token", "refresh_token", "jwt:"} {
		if strings.Contains(lk, def) {
			return true
		}
	}
	for _, m := range masks {
		lm := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(m), "*"))
		if lm != "" && strings.Contains(lk, lm) {
			return true
		}
	}
	return false
}
