package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BuggerWang/devgent-box/internal/policy"
)

func readOnlyProtectionSpec() policy.GuardrailSpec {
	return policy.GuardrailSpec{
		DataMutate:       policy.GateDeny,
		ProcessLifecycle: policy.GateDeny,
		HostExec:         policy.GateDeny,
		FSWrite:          policy.GateDeny,
		TrafficReplay:    policy.GateDeny,
		ForceReadOnlyTx:  policy.BoolPtr(true),
	}
}

func (s *Store) addColumnIfMissing(table, col, ddlType string) {
	rows, err := s.db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return
	}
	exists := false
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			if strings.EqualFold(name, col) {
				exists = true
			}
		}
	}
	rows.Close()
	if !exists {
		_, _ = s.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, col, ddlType))
	}
}

func (s *Store) migrateEnvironmentsV2() {
	s.addColumnIfMissing("environments", "read_only_locked", "INTEGER NOT NULL DEFAULT 0")
	s.addColumnIfMissing("environments", "verify_cmd", "TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("environments", "health_url", "TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("environments", "is_branch", "INTEGER NOT NULL DEFAULT 0")
}

func computeMountAccessSummary(m *EnvironmentMount, cat assetCatalogLookup) {
	switch m.TargetType {
	case "database", "redis":
		if d, ok := cat.dbs[m.TargetID]; ok && d.ReadOnly {
			m.PoolLocked = true
		}
		g := m.EffectiveGuardrail.DataMutate.Normalize()
		switch g {
		case policy.GateDeny:
			m.AccessMode = "ro"
		case policy.GateAsk:
			m.AccessMode = "confirm"
		default:
			m.AccessMode = "rw"
		}
	case "search":
		m.PoolLocked = true
		m.AccessMode = "ro"
	case "ssh":
		if h, ok := cat.ssh[m.TargetID]; ok && h.ReadOnly {
			m.PoolLocked = true
		}
		if m.EffectiveGuardrail.IsLogTailOnly() || m.EffectiveGuardrail.HostExec.Normalize() == policy.GateDeny {
			m.AccessMode = "log_only"
		} else if m.EffectiveGuardrail.HostExec.Normalize() == policy.GateAsk {
			m.AccessMode = "confirm"
		} else {
			m.AccessMode = "allow_cmd"
		}
	case "local_service":
		g := m.EffectiveGuardrail.ProcessLifecycle.Normalize()
		switch g {
		case policy.GateDeny:
			m.AccessMode = "ro"
		case policy.GateAsk:
			m.AccessMode = "confirm"
		default:
			m.AccessMode = "rw"
		}
	case "workspace":
		m.AccessMode = "rw"
		if !m.TargetWritable {
			m.AccessMode = "ro"
		}
	}
}

func (s *Store) listAllRawEnvironments() ([]Environment, error) {
	rows, err := s.rDB().Query(`
		SELECT id, workspace_id, slug, name, base_env_id, policy_profile_id, policy_override_json,
		       is_active, sort_order, note, created_at, read_only_locked, verify_cmd, health_url, is_branch
		FROM environments
		ORDER BY is_active DESC, sort_order ASC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Environment, 0)
	for rows.Next() {
		e, sErr := scanEnvironment(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ensureLegacyEnvsBackfilled seeds default environments for workspaces that have none yet
// and ensures every workspace-created environment has at least one code_repo mount so it works seamlessly in multi-repo mode.
func (s *Store) ensureLegacyEnvsBackfilled() {
	wss, err := s.ListWorkspaces()
	if err == nil {
		for _, w := range wss {
			_, _ = s.EnsureWorkspaceDefaultEnvironment(w.ID)
		}
	}
	rawEnvs, err := s.listAllRawEnvironments()
	if err != nil {
		return
	}
	now := nowISO()
	for _, e := range rawEnvs {
		if strings.TrimSpace(e.WorkspaceID) == "" {
			continue
		}
		var cnt int
		_ = s.rDB().QueryRow(`SELECT COUNT(1) FROM environment_mounts WHERE env_id = ? AND slot_kind = 'code_repo'`, e.ID).Scan(&cnt)
		if cnt == 0 {
			_, _ = s.db.Exec(`
				INSERT OR IGNORE INTO environment_mounts(id, env_id, slot_kind, slot_key, target_type, target_id, is_default, config_json, policy_override_json, enabled, note, created_at)
				VALUES(?, ?, 'code_repo', 'primary-repo', 'workspace', ?, 1, '{}', '{}', 1, '', ?)
			`, newID("mnt"), e.ID, e.WorkspaceID, now)
		}
	}
}

// ListAllResolvedEnvironments returns all environments across the gateway as first-class entities.
func (s *Store) ListAllResolvedEnvironments() ([]ResolvedEnvironment, error) {
	s.ensureLegacyEnvsBackfilled()
	rawEnvs, err := s.listAllRawEnvironments()
	if err != nil {
		return nil, err
	}
	if len(rawEnvs) == 0 {
		return []ResolvedEnvironment{}, nil
	}
	envByID := make(map[string]Environment, len(rawEnvs))
	envIDs := make([]string, 0, len(rawEnvs))
	for _, e := range rawEnvs {
		envByID[e.ID] = e
		envIDs = append(envIDs, e.ID)
	}
	mountsByEnv, err := s.listRawMountsByEnvIDs(envIDs)
	if err != nil {
		return nil, err
	}
	cat := s.loadAssetCatalogLookup("")
	out := make([]ResolvedEnvironment, 0, len(rawEnvs))
	for _, e := range rawEnvs {
		out = append(out, materializeResolvedEnvironment(e, envByID, mountsByEnv, cat))
	}
	return out, nil
}

// ResolveGlobalEnvironment resolves an environment by ID or slug without requiring a workspace_id upfront.
func (s *Store) ResolveGlobalEnvironment(idOrSlug, preferredWorkspaceID string) (*ResolvedEnvironment, error) {
	all, err := s.ListAllResolvedEnvironments()
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	q := strings.TrimSpace(idOrSlug)
	prefWS := strings.TrimSpace(preferredWorkspaceID)
	if q == "" {
		if prefWS != "" {
			for i := range all {
				if all[i].IsActive && EnvironmentMatchesWorkspace(&all[i], prefWS) {
					return &all[i], nil
				}
			}
			for i := range all {
				if EnvironmentMatchesWorkspace(&all[i], prefWS) {
					return &all[i], nil
				}
			}
		}
		for i := range all {
			if all[i].IsActive {
				return &all[i], nil
			}
		}
		return &all[0], nil
	}
	// 1. Exact ID match
	for i := range all {
		if all[i].ID == q {
			return &all[i], nil
		}
	}
	// 2. Slug match preferring preferredWorkspaceID if provided
	if prefWS != "" {
		for i := range all {
			if strings.EqualFold(all[i].Slug, q) && EnvironmentMatchesWorkspace(&all[i], prefWS) {
				return &all[i], nil
			}
		}
	}
	for i := range all {
		if strings.EqualFold(all[i].Slug, q) {
			return &all[i], nil
		}
	}
	return nil, fmt.Errorf("environment %q not found", q)
}

func EnvironmentMatchesWorkspace(env *ResolvedEnvironment, workspaceID string) bool {
	if env == nil || workspaceID == "" {
		return false
	}
	if env.WorkspaceID == workspaceID {
		return true
	}
	for _, m := range env.Mounts {
		if m.Enabled && m.SlotKind == "code_repo" && m.TargetType == "workspace" && m.TargetID == workspaceID {
			return true
		}
	}
	return false
}

func PrimaryWorkspaceIDForEnv(env *ResolvedEnvironment) string {
	if env == nil {
		return ""
	}
	for _, m := range env.Mounts {
		if m.Enabled && m.SlotKind == "code_repo" && m.TargetType == "workspace" && m.IsDefault && m.TargetID != "" {
			return m.TargetID
		}
	}
	for _, m := range env.Mounts {
		if m.Enabled && m.SlotKind == "code_repo" && m.TargetType == "workspace" && m.TargetID != "" {
			return m.TargetID
		}
	}
	return env.WorkspaceID
}

func (s *Store) SetEnvironmentReadOnlyLock(envID string, locked bool) (*ResolvedEnvironment, error) {
	cur, err := s.GetEnvironment(envID)
	if err != nil || cur == nil {
		return nil, errors.New("environment not found")
	}
	if _, err := s.db.Exec(`UPDATE environments SET read_only_locked = ? WHERE id = ?`, boolToInt(locked), cur.ID); err != nil {
		return nil, err
	}
	return s.ResolveGlobalEnvironment(cur.ID, cur.WorkspaceID)
}

// SetMountAccessMode sets an intuitive 3-state capability on an individual mount ("rw" | "confirm" | "ro" | "allow_cmd" | "log_only").
func (s *Store) SetMountAccessMode(mountID, mode string) (*ResolvedEnvironment, error) {
	mnt, err := s.GetEnvironmentMount(mountID)
	if err != nil || mnt == nil {
		return nil, errors.New("mount not found")
	}
	env, err := s.GetEnvironment(mnt.EnvID)
	if err != nil || env == nil {
		return nil, errors.New("environment not found")
	}
	md := strings.ToLower(strings.TrimSpace(mode))
	ov := mnt.PolicyOverride
	switch mnt.TargetType {
	case "database", "redis":
		switch md {
		case "rw", "allow":
			ov.DataMutate = policy.GateAllow
			ov.ForceReadOnlyTx = nil
		case "confirm", "ask":
			ov.DataMutate = policy.GateAsk
			ov.ForceReadOnlyTx = nil
		case "ro", "deny", "readonly":
			ov.DataMutate = policy.GateDeny
			ov.ForceReadOnlyTx = policy.BoolPtr(true)
		default:
			return nil, fmt.Errorf("unsupported access mode %q", mode)
		}
	case "ssh":
		switch md {
		case "allow_cmd", "rw", "allow":
			ov.HostExec = policy.GateAllow
			ov.FSWrite = policy.GateAllow
			ov.LogTailOnly = nil
		case "confirm", "ask":
			ov.HostExec = policy.GateAsk
			ov.FSWrite = policy.GateAsk
			ov.LogTailOnly = nil
		case "log_only", "ro", "deny":
			ov.HostExec = policy.GateDeny
			ov.FSWrite = policy.GateDeny
			ov.LogTailOnly = policy.BoolPtr(true)
		default:
			return nil, fmt.Errorf("unsupported ssh mode %q", mode)
		}
	case "local_service":
		switch md {
		case "rw", "allow":
			ov.ProcessLifecycle = policy.GateAllow
		case "confirm", "ask":
			ov.ProcessLifecycle = policy.GateAsk
		case "ro", "deny":
			ov.ProcessLifecycle = policy.GateDeny
		default:
			return nil, fmt.Errorf("unsupported service mode %q", mode)
		}
	}
	ovB, _ := json.Marshal(ov.Normalized())
	if _, err := s.db.Exec(`UPDATE environment_mounts SET policy_override_json = ? WHERE id = ?`, string(ovB), mnt.ID); err != nil {
		return nil, err
	}
	return s.ResolveGlobalEnvironment(env.ID, env.WorkspaceID)
}

// --- Zero-Drift Reference Variable Wiring (${{role.url}}, ${{role.host}}, etc.) ---

type EnvReferenceToken struct {
	SlotKey      string `json:"slot_key"`
	TargetAlias  string `json:"target_alias"`
	TargetType   string `json:"target_type"`
	Token        string `json:"token"`
	PreviewValue string `json:"preview_value"`
}

func (s *Store) buildMountReferenceMap(env *ResolvedEnvironment, includeSecrets bool) (map[string]string, []EnvReferenceToken) {
	lookup := map[string]string{}
	tokens := make([]EnvReferenceToken, 0)
	if env == nil {
		return lookup, tokens
	}
	addRef := func(slotKey, alias, tType, field, realVal, previewVal string) {
		if realVal == "" {
			return
		}
		val := previewVal
		if includeSecrets {
			val = realVal
		}
		k1 := slotKey + "." + field
		lookup[k1] = val
		if alias != "" {
			lookup[sanitizeSlotToken(alias, slotKey)+"."+field] = val
		}
		tokens = append(tokens, EnvReferenceToken{
			SlotKey:      slotKey,
			TargetAlias:  alias,
			TargetType:   tType,
			Token:        "${{" + k1 + "}}",
			PreviewValue: previewVal,
		})
	}

	for _, m := range env.Mounts {
		if !m.Enabled {
			continue
		}
		switch m.TargetType {
		case "database", "redis":
			d, err := s.GetDatabaseWithSecret(m.TargetID)
			if err != nil || d == nil {
				continue
			}
			host := d.Host
			port := strconv.Itoa(d.Port)
			dbName := d.DBName
			if m.Config.DatabaseOverride != "" {
				dbName = m.Config.DatabaseOverride
			}
			schema := m.Config.SchemaOverride
			addRef(m.SlotKey, d.Alias, m.TargetType, "host", host, host)
			if d.Port > 0 {
				addRef(m.SlotKey, d.Alias, m.TargetType, "port", port, port)
			}
			if dbName != "" {
				addRef(m.SlotKey, d.Alias, m.TargetType, "database", dbName, dbName)
			}
			if schema != "" {
				addRef(m.SlotKey, d.Alias, m.TargetType, "schema", schema, schema)
			}
			scheme := strings.ToLower(d.Kind)
			if scheme == "postgres" || scheme == "postgresql" {
				scheme = "postgresql"
			}
			if d.Kind == "sqlite" {
				u := "sqlite://" + dbName
				addRef(m.SlotKey, d.Alias, m.TargetType, "url", u, u)
			} else if host != "" {
				userPartReal := ""
				userPartMask := ""
				if d.Username != "" {
					if d.Password != "" {
						userPartReal = url.UserPassword(d.Username, d.Password).String() + "@"
						userPartMask = d.Username + ":***@"
					} else {
						userPartReal = url.PathEscape(d.Username) + "@"
						userPartMask = userPartReal
					}
				}
				pathPart := ""
				if dbName != "" {
					pathPart = "/" + dbName
				}
				realURL := fmt.Sprintf("%s://%s%s:%s%s", scheme, userPartReal, host, port, pathPart)
				maskURL := fmt.Sprintf("%s://%s%s:%s%s", scheme, userPartMask, host, port, pathPart)
				addRef(m.SlotKey, d.Alias, m.TargetType, "url", realURL, maskURL)
			}
			if m.Config.KeyPrefix != "" {
				addRef(m.SlotKey, d.Alias, m.TargetType, "prefix", m.Config.KeyPrefix, m.Config.KeyPrefix)
			}
		case "search":
			ses, _ := s.ListSearchEngines()
			for _, se := range ses {
				if se.ID == m.TargetID {
					addRef(m.SlotKey, se.Alias, "search", "url", se.Endpoint, se.Endpoint)
					if m.Config.IndexOverride != "" {
						addRef(m.SlotKey, se.Alias, "search", "index", m.Config.IndexOverride, m.Config.IndexOverride)
					}
					break
				}
			}
		case "local_service":
			port := m.Config.PortOverride
			if port <= 0 {
				if sv, ok := s.loadAssetCatalogLookup("").services[m.TargetID]; ok {
					port = sv.Port
				}
			}
			if port > 0 {
				pStr := strconv.Itoa(port)
				u := "http://127.0.0.1:" + pStr
				addRef(m.SlotKey, m.TargetAlias, "local_service", "port", pStr, pStr)
				addRef(m.SlotKey, m.TargetAlias, "local_service", "url", u, u)
			}
		}
	}
	return lookup, tokens
}

func (s *Store) BuildEnvironmentReferenceTokens(env *ResolvedEnvironment) []EnvReferenceToken {
	_, tokens := s.buildMountReferenceMap(env, false)
	return tokens
}

// ExpandEnvironmentVariableMap resolves ${{slot.field}} placeholders across key-value variables.
func (s *Store) ExpandEnvironmentVariableMap(raw map[string]string, env *ResolvedEnvironment, includeSecrets bool) map[string]string {
	if len(raw) == 0 || env == nil {
		return raw
	}
	lookup, _ := s.buildMountReferenceMap(env, includeSecrets)
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		res := v
		for refKey, refVal := range lookup {
			res = strings.ReplaceAll(res, "${{"+refKey+"}}", refVal)
		}
		out[k] = res
	}
	return out
}

// --- Parallel Environment Connection & Readiness Health Check ---

type MountHealthItem struct {
	MountID     string `json:"mount_id"`
	SlotKind    string `json:"slot_kind"`
	SlotKey     string `json:"slot_key"`
	TargetType  string `json:"target_type"`
	TargetAlias string `json:"target_alias"`
	Status      string `json:"status"` // ok | warn | error
	LatencyMs   int64  `json:"latency_ms"`
	Detail      string `json:"detail"`
}

type EnvironmentHealthReport struct {
	EnvID      string            `json:"env_id"`
	EnvSlug    string            `json:"env_slug"`
	ReadyCount int               `json:"ready_count"`
	TotalCount int               `json:"total_count"`
	CheckedAt  string            `json:"checked_at"`
	Items      []MountHealthItem `json:"items"`
}

func probeTCPAddr(addr string, timeout time.Duration) (int64, error) {
	t0 := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	lat := time.Since(t0).Milliseconds()
	if err != nil {
		return lat, err
	}
	_ = conn.Close()
	return lat, nil
}

func (s *Store) CheckEnvironmentHealth(ctx context.Context, envID string) (*EnvironmentHealthReport, error) {
	env, err := s.ResolveGlobalEnvironment(envID, "")
	if err != nil || env == nil {
		return nil, errors.New("environment not found")
	}
	cat := s.loadAssetCatalogLookup("")
	enabledMounts := make([]EnvironmentMount, 0, len(env.Mounts))
	for _, m := range env.Mounts {
		if m.Enabled && m.SlotKind != "env_group" {
			enabledMounts = append(enabledMounts, m)
		}
	}

	items := make([]MountHealthItem, len(enabledMounts))
	var wg sync.WaitGroup
	for idx, m := range enabledMounts {
		wg.Add(1)
		go func(i int, mnt EnvironmentMount) {
			defer wg.Done()
			it := MountHealthItem{
				MountID:     mnt.ID,
				SlotKind:    mnt.SlotKind,
				SlotKey:     mnt.SlotKey,
				TargetType:  mnt.TargetType,
				TargetAlias: mnt.TargetAlias,
				Status:      "ok",
			}
			if mnt.TargetMissing {
				it.Status = "error"
				it.Detail = "关联资产已不存在"
				items[i] = it
				return
			}
			switch mnt.TargetType {
			case "workspace":
				ws := cat.workspaces[mnt.TargetID]
				if st, sErr := os.Stat(ws.Path); sErr != nil || !st.IsDir() {
					it.Status = "error"
					it.Detail = "目录不可访问: " + ws.Path
				} else {
					it.Detail = ws.Path
				}
			case "database", "redis":
				d := cat.dbs[mnt.TargetID]
				if d.Kind == "sqlite" {
					if _, sErr := os.Stat(d.DBName); sErr != nil {
						it.Status = "warn"
						it.Detail = "SQLite 文件未找到"
					} else {
						it.Detail = "本地文件就绪"
					}
				} else {
					addr := net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
					lat, pErr := probeTCPAddr(addr, 1500*time.Millisecond)
					it.LatencyMs = lat
					if pErr != nil {
						it.Status = "error"
						it.Detail = pErr.Error()
					} else {
						it.Detail = fmt.Sprintf("TCP 可达 · %dms", lat)
					}
				}
			case "search":
				se := cat.search[mnt.TargetID]
				u, uErr := url.Parse(se.Endpoint)
				if uErr != nil || u.Host == "" {
					it.Status = "error"
					it.Detail = "无效检索地址"
				} else {
					hostPort := u.Host
					if !strings.Contains(hostPort, ":") {
						if u.Scheme == "https" {
							hostPort += ":443"
						} else {
							hostPort += ":80"
						}
					}
					lat, pErr := probeTCPAddr(hostPort, 1500*time.Millisecond)
					it.LatencyMs = lat
					if pErr != nil {
						it.Status = "error"
						it.Detail = pErr.Error()
					} else {
						it.Detail = fmt.Sprintf("TCP 可达 · %dms", lat)
					}
				}
			case "ssh":
				h := cat.ssh[mnt.TargetID]
				p := h.Port
				if p <= 0 {
					p = 22
				}
				lat, pErr := probeTCPAddr(net.JoinHostPort(h.Host, strconv.Itoa(p)), 1500*time.Millisecond)
				it.LatencyMs = lat
				if pErr != nil {
					it.Status = "error"
					it.Detail = pErr.Error()
				} else {
					it.Detail = fmt.Sprintf("SSH 端口可达 · %dms", lat)
				}
			case "local_service":
				sv := cat.services[mnt.TargetID]
				p := mnt.Config.PortOverride
				if p <= 0 {
					p = sv.Port
				}
				if p > 0 {
					lat, pErr := probeTCPAddr(net.JoinHostPort("127.0.0.1", strconv.Itoa(p)), 600*time.Millisecond)
					it.LatencyMs = lat
					if pErr != nil {
						it.Status = "warn"
						it.Detail = fmt.Sprintf("端口 :%d 未监听（服务未启动）", p)
					} else {
						it.Detail = fmt.Sprintf("端口 :%d 监听中 · %dms", p, lat)
					}
				} else {
					it.Detail = "未配置固定监听端口"
				}
			case "toolchain":
				tc := cat.toolchains[mnt.TargetID]
				if st, sErr := os.Stat(tc.BinDir); sErr != nil || !st.IsDir() {
					it.Status = "error"
					it.Detail = "运行时路径不存在"
				} else {
					it.Detail = tc.BinDir
				}
			}
			items[i] = it
		}(idx, m)
	}
	wg.Wait()

	if strings.TrimSpace(env.HealthURL) != "" {
		t0 := time.Now()
		req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(env.HealthURL), nil)
		client := &http.Client{Timeout: 2 * time.Second}
		hIt := MountHealthItem{
			MountID:     "health_url",
			SlotKind:    "verify",
			SlotKey:     "health_url",
			TargetType:  "http",
			TargetAlias: env.HealthURL,
			Status:      "ok",
		}
		if rErr != nil {
			hIt.Status = "error"
			hIt.Detail = rErr.Error()
		} else if resp, doErr := client.Do(req); doErr != nil {
			hIt.LatencyMs = time.Since(t0).Milliseconds()
			hIt.Status = "warn"
			hIt.Detail = doErr.Error()
		} else {
			hIt.LatencyMs = time.Since(t0).Milliseconds()
			_ = resp.Body.Close()
			if resp.StatusCode >= 400 {
				hIt.Status = "error"
			}
			hIt.Detail = fmt.Sprintf("HTTP %d · %dms", resp.StatusCode, hIt.LatencyMs)
		}
		items = append(items, hIt)
	}

	sort.SliceStable(items, func(i, j int) bool {
		return slotKindRank(items[i].SlotKind) < slotKindRank(items[j].SlotKind)
	})
	ready := 0
	for _, it := range items {
		if it.Status == "ok" {
			ready++
		}
	}
	return &EnvironmentHealthReport{
		EnvID:      env.ID,
		EnvSlug:    env.Slug,
		ReadyCount: ready,
		TotalCount: len(items),
		CheckedAt:  nowISO(),
		Items:      items,
	}, nil
}

// --- Branch Environment Creation (Isolated Port Offset & Namespace Prefix) ---

type BranchEnvironmentParams struct {
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	Branch        string `json:"branch,omitempty"`
	IsolatePorts  bool   `json:"isolate_ports"`
	IsolatePrefix bool   `json:"isolate_prefix"`
	CopyEnvVars   bool   `json:"copy_env_vars"`
	Activate      bool   `json:"activate"`
	Note          string `json:"note,omitempty"`
}

func (s *Store) CreateBranchEnvironment(sourceEnvID string, params BranchEnvironmentParams) (*ResolvedEnvironment, error) {
	src, err := s.ResolveGlobalEnvironment(sourceEnvID, "")
	if err != nil || src == nil {
		return nil, errors.New("source environment not found")
	}
	cloned, err := s.CloneEnvironment(src.WorkspaceID, src.ID, CloneEnvironmentParams{
		Slug:        params.Slug,
		Name:        params.Name,
		Mode:        "snapshot",
		CopyEnvVars: params.CopyEnvVars,
		Activate:    params.Activate,
		Note:        params.Note,
	})
	if err != nil {
		return nil, err
	}
	_, _ = s.db.Exec(`UPDATE environments SET is_branch = 1, base_env_id = ?, verify_cmd = ?, health_url = ? WHERE id = ?`,
		src.ID, src.VerifyCmd, src.HealthURL, cloned.ID)

	cat := s.loadAssetCatalogLookup("")
	portStep := 1
	for _, m := range cloned.Mounts {
		changed := false
		cfg := m.Config
		if params.Branch != "" && m.SlotKind == "code_repo" {
			cfg.BranchOverride = strings.TrimSpace(params.Branch)
			changed = true
		}
		if params.IsolatePorts && m.TargetType == "local_service" {
			basePort := cfg.PortOverride
			if basePort <= 0 {
				if sv, ok := cat.services[m.TargetID]; ok {
					basePort = sv.Port
				}
			}
			if basePort > 0 {
				cfg.PortOverride = basePort + portStep
				portStep++
				changed = true
			}
		}
		if params.IsolatePrefix && m.TargetType == "redis" {
			cfg.KeyPrefix = cloned.Slug + ":"
			changed = true
		}
		if changed {
			cfgB, _ := json.Marshal(cfg)
			_, _ = s.db.Exec(`UPDATE environment_mounts SET config_json = ? WHERE id = ?`, string(cfgB), m.ID)
		}
	}
	return s.ResolveGlobalEnvironment(cloned.ID, cloned.WorkspaceID)
}
