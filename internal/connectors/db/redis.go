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
	// Plain `INFO` (no multi-section args) works across all Redis 4/5/6/7/8 versions
	raw, err := rdb.Info(ctx).Result()
	if err != nil {
		return RedisMetricPoint{}, err
	}
	pt := RedisMetricPoint{
		Timestamp:   time.Now().Format("15:04:05"),
		DBKeyCounts: make(map[string]int64),
	}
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
			dbNum := strings.TrimPrefix(k, "db")
			for _, part := range strings.Split(v, ",") {
				if strings.HasPrefix(part, "keys=") {
					n, _ := strconv.ParseInt(strings.TrimPrefix(part, "keys="), 10, 64)
					pt.TotalKeys += n
					if dbNum != "" {
						pt.DBKeyCounts[dbNum] = n
					}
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

// scanRedisKeys performs bounded-loop cursor-based SCAN + 2-phase Pipeline (avoiding N+1 RTTs and empty pages)
// without ever issuing KEYS *. Loops up to 25 SCAN iterations (COUNT 200) until target count is met or cursor == 0.
func scanRedisKeys(ctx context.Context, pools *connPoolHub, cfg *store.DatabaseConfig, dialer TunnelDialer, pattern string, cursor uint64, count int64, preview bool) (RedisScanResult, error) {
	if strings.TrimSpace(pattern) == "" {
		pattern = "*"
	}
	if count <= 0 || count > 200 {
		count = 60
	}
	dbIdx := 0
	if cfg.DBName != "" {
		dbIdx, _ = strconv.Atoi(cfg.DBName)
	}
	rdb, release := pools.getRedis(cfg, dialer)
	defer release()

	totalKeys, _ := rdb.DBSize(ctx).Result()

	seen := make(map[string]struct{}, count)
	keys := make([]string, 0, count)
	cur := cursor
	deadline := time.Now().Add(2500 * time.Millisecond)
	const maxRounds = 25

	for round := 0; round < maxRounds; round++ {
		batch, nextCursor, err := rdb.Scan(ctx, cur, pattern, 200).Result()
		if err != nil {
			return RedisScanResult{}, err
		}
		for _, k := range batch {
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
		cur = nextCursor
		if cur == 0 || int64(len(keys)) >= count || time.Now().After(deadline) {
			break
		}
	}
	nextCursor := cur

	if len(keys) == 0 {
		return RedisScanResult{Cursor: nextCursor, DBIndex: dbIdx, TotalKeys: totalKeys, Keys: []RedisKeyEntry{}}, nil
	}

	// Phase 1: Batch TYPE + TTL in 1 RTT
	metaPipe := rdb.Pipeline()
	typeCmds := make([]*redis.StatusCmd, len(keys))
	ttlCmds := make([]*redis.DurationCmd, len(keys))
	for i, k := range keys {
		typeCmds[i] = metaPipe.Type(ctx, k)
		ttlCmds[i] = metaPipe.TTL(ctx, k)
	}
	if _, err := metaPipe.Exec(ctx); err != nil {
		return RedisScanResult{}, fmt.Errorf("read key metadata: %w", err)
	}

	// Phase 2: Batch value/cardinality fetch in 1 RTT (skipping masked keys)
	valPipe := rdb.Pipeline()
	strCmds := make([]*redis.StringCmd, len(keys))
	intCmds := make([]*redis.IntCmd, len(keys))
	types := make([]string, len(keys))
	maskedFlags := make([]bool, len(keys))
	const previewBytes = 512
	remaining := 16 * 1024
	for i, k := range keys {
		tp, _ := typeCmds[i].Result()
		types[i] = tp
		if isMaskedKey(k, cfg.MaskedColumns) {
			maskedFlags[i] = true
			continue
		}
		switch tp {
		case "string":
			if preview && remaining >= previewBytes {
				strCmds[i] = valPipe.GetRange(ctx, k, 0, previewBytes-1)
				remaining -= previewBytes
			}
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
	if _, err := valPipe.Exec(ctx); err != nil {
		return RedisScanResult{}, fmt.Errorf("read key previews: %w", err)
	}

	entries := make([]RedisKeyEntry, 0, len(keys))
	for i, k := range keys {
		ttl, _ := ttlCmds[i].Result()
		ttlSec := int64(ttl.Seconds())
		if ttl < 0 {
			ttlSec = -1
		}
		tp := types[i]
		if tp == "none" || ttl == -2 {
			continue
		}
		entry := RedisKeyEntry{Key: k, Type: strings.ToUpper(tp), TTLSec: ttlSec}
		if maskedFlags[i] {
			entry.Value = "•••• (masked by policy)"
		} else {
			switch tp {
			case "string":
				if strCmds[i] != nil {
					val := strCmds[i].Val()
					truncated := len(val) == previewBytes
					val, _ = policy.RedactSecrets(val)
					if truncated || len(val) >= previewBytes {
						val = val[:min(len(val), previewBytes-3)] + "..."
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
	return RedisScanResult{Cursor: nextCursor, DBIndex: dbIdx, TotalKeys: totalKeys, Keys: entries}, nil
}

// getRedisKeyDetail fetches structured read-only details for a single Redis key
// with safe item/byte caps and zero-plaintext secret masking.
func getRedisKeyDetail(ctx context.Context, pools *connPoolHub, cfg *store.DatabaseConfig, dialer TunnelDialer, key string) (RedisKeyDetail, error) {
	if key == "" {
		return RedisKeyDetail{}, fmt.Errorf("redis key is empty")
	}
	rdb, release := pools.getRedis(cfg, dialer)
	defer release()

	tp, err := rdb.Type(ctx, key).Result()
	if err != nil {
		return RedisKeyDetail{}, err
	}
	if tp == "none" {
		return RedisKeyDetail{}, fmt.Errorf("key %q does not exist or has expired", key)
	}
	ttl, _ := rdb.TTL(ctx, key).Result()
	ttlSec := int64(ttl.Seconds())
	if ttl < 0 {
		ttlSec = -1
	}

	detail := RedisKeyDetail{
		Key:    key,
		Type:   strings.ToUpper(tp),
		TTLSec: ttlSec,
	}
	if isMaskedKey(key, cfg.MaskedColumns) {
		detail.Masked = true
		detail.Value = "•••• (masked by policy)"
		return detail, nil
	}

	const maxStringBytes = 64 * 1024
	const maxCollectionItems = 200

	switch tp {
	case "string":
		pipe := rdb.Pipeline()
		length := pipe.StrLen(ctx, key)
		prefix := pipe.GetRange(ctx, key, 0, maxStringBytes-1)
		if _, err := pipe.Exec(ctx); err != nil {
			return RedisKeyDetail{}, err
		}
		detail.Size = length.Val()
		detail.Truncated = detail.Size > maxStringBytes
		val := prefix.Val()
		val, _ = policy.RedactSecrets(val)
		detail.Value = val
	case "hash":
		total, _ := rdb.HLen(ctx, key).Result()
		detail.Size = total
		var cur uint64
		fields := make([]RedisHashField, 0, min(total, maxCollectionItems))
		for round := 0; round < 10; round++ {
			kv, next, err := rdb.HScan(ctx, key, cur, "*", 100).Result()
			if err != nil {
				return RedisKeyDetail{}, err
			}
			for i := 0; i+1 < len(kv); i += 2 {
				v, _ := policy.RedactSecrets(kv[i+1])
				if len(v) > 4000 {
					v = v[:4000] + "..."
				}
				fields = append(fields, RedisHashField{Field: kv[i], Value: v})
				if len(fields) >= maxCollectionItems {
					break
				}
			}
			cur = next
			if cur == 0 || len(fields) >= maxCollectionItems {
				break
			}
		}
		detail.Fields = fields
		detail.Truncated = total > int64(len(fields))
	case "list":
		total, _ := rdb.LLen(ctx, key).Result()
		detail.Size = total
		raw, err := rdb.LRange(ctx, key, 0, maxCollectionItems-1).Result()
		if err != nil {
			return RedisKeyDetail{}, err
		}
		items := make([]string, len(raw))
		for i, v := range raw {
			v, _ = policy.RedactSecrets(v)
			if len(v) > 4000 {
				v = v[:4000] + "..."
			}
			items[i] = v
		}
		detail.Items = items
		detail.Truncated = total > int64(len(items))
	case "set":
		total, _ := rdb.SCard(ctx, key).Result()
		detail.Size = total
		var cur uint64
		items := make([]string, 0, min(total, maxCollectionItems))
		for round := 0; round < 10; round++ {
			batch, next, err := rdb.SScan(ctx, key, cur, "*", 100).Result()
			if err != nil {
				return RedisKeyDetail{}, err
			}
			for _, v := range batch {
				v, _ = policy.RedactSecrets(v)
				if len(v) > 4000 {
					v = v[:4000] + "..."
				}
				items = append(items, v)
				if len(items) >= maxCollectionItems {
					break
				}
			}
			cur = next
			if cur == 0 || len(items) >= maxCollectionItems {
				break
			}
		}
		detail.Items = items
		detail.Truncated = total > int64(len(items))
	case "zset":
		total, _ := rdb.ZCard(ctx, key).Result()
		detail.Size = total
		zs, err := rdb.ZRangeWithScores(ctx, key, 0, maxCollectionItems-1).Result()
		if err != nil {
			return RedisKeyDetail{}, err
		}
		zitems := make([]RedisZSetItem, len(zs))
		for i, z := range zs {
			m := fmt.Sprint(z.Member)
			m, _ = policy.RedactSecrets(m)
			zitems[i] = RedisZSetItem{Member: m, Score: z.Score}
		}
		detail.ZSetItems = zitems
		detail.Truncated = total > int64(len(zitems))
	default:
		detail.Value = fmt.Sprintf("(%s type preview not supported)", tp)
	}
	return detail, nil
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
