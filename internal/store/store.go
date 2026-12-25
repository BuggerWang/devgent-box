package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/vault"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const tokenTouchFlushInterval = 60 * time.Second

type cachedTokenEntry struct {
	record      TokenRecord
	lastUsedISO string
	lastFlushed time.Time
	dirty       bool
}

type Store struct {
	db         *sql.DB // Dedicated single-connection writer handle
	readDB     *sql.DB // Concurrent WAL query_only reader pool (4 conns)
	vault      *vault.Vault
	tokenMu    sync.RWMutex
	tokenCache map[string]*cachedTokenEntry // keyed by token_hash
}

func (s *Store) rDB() *sql.DB {
	if s.readDB != nil {
		return s.readDB
	}
	return s.db
}

type Workspace struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Path             string `json:"path"`
	VCSKind          string `json:"vcs_kind"`
	CodeGraphMode    string `json:"codegraph_mode"`    // "builtin" | "external"
	CodeGraphRuntime string `json:"codegraph_runtime"` // optional external codegraph path
	CreatedAt        string `json:"created_at"`
}

type DatabaseConfig struct {
	ID             string   `json:"id"`
	WorkspaceID    string   `json:"workspace_id"`
	Alias          string   `json:"alias"`
	Kind           string   `json:"kind"` // postgres | mysql | clickhouse | mssql | oracle | mongodb | sqlite | redis
	Host           string   `json:"host"`
	Port           int      `json:"port"`
	DBName         string   `json:"db_name"`
	DefaultSchema  string   `json:"default_schema"`
	AllowedSchemas []string `json:"allowed_schemas"`
	Username       string   `json:"username"`
	Password       string   `json:"password,omitempty"` // write-only on API; never returned plaintext
	ClearPassword  bool     `json:"clear_password,omitempty"`
	HasSecret      bool     `json:"has_secret"`
	TunnelHostID   string   `json:"tunnel_host_id"`
	ProxyURL       string   `json:"proxy_url"`
	ReadOnly       bool     `json:"readonly"`
	TimeoutMs      int      `json:"timeout_ms"`
	MaxRows        int      `json:"max_rows"`
	MaskedColumns  []string `json:"masked_columns"`
	Note           string   `json:"note"`
	CreatedAt      string   `json:"created_at"`
}

type SSHHost struct {
	ID            string   `json:"id"`
	WorkspaceID   string   `json:"workspace_id"`
	Alias         string   `json:"alias"`
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	Username      string   `json:"username"`
	AuthType      string   `json:"auth_type"` // key | password | agent
	Secret        string   `json:"secret,omitempty"`
	Passphrase    string   `json:"passphrase,omitempty"`
	HasSecret     bool     `json:"has_secret"`
	HasPassphrase bool     `json:"has_passphrase"`
	KeyPath       string   `json:"key_path"`
	JumpHostID    string   `json:"jump_host_id"`
	ProxyURL      string   `json:"proxy_url"`
	WebURL        string   `json:"web_url"`
	Fingerprint   string   `json:"fingerprint"`
	ReadOnly      bool     `json:"read_only"`
	AllowedRoots  []string `json:"allowed_roots"`
	CmdPolicyMode string   `json:"cmd_policy_mode"` // denylist | allowlist
	CmdPatterns   []string `json:"cmd_patterns"`
	Note          string   `json:"note"`
	CreatedAt     string   `json:"created_at"`
}

type EnvVar struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	EnvName     string `json:"env_name"`
	VarKey      string `json:"var_key"`
	IsSecret    bool   `json:"is_secret"`
	Value       string `json:"value"` // masked when is_secret and returned via API
	HasValue    bool   `json:"has_value"`
	Note        string `json:"note"`
	UpdatedAt   string `json:"updated_at"`
}

type TokenRecord struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	TokenPrefix string        `json:"token_prefix"`
	WorkspaceID string        `json:"workspace_id"`
	Scopes      policy.Scopes `json:"scopes"`
	Revoked     bool          `json:"revoked"`
	LastUsedAt  string        `json:"last_used_at"`
	CreatedAt   string        `json:"created_at"`
}

type AuditLog struct {
	ID              int64    `json:"id"`
	Timestamp       string   `json:"ts"`
	TokenName       string   `json:"token_name"`
	ClientName      string   `json:"client_name"`
	ClientVersion   string   `json:"client_version,omitempty"`
	WorkspaceID     string   `json:"workspace_id"`
	ToolName        string   `json:"tool_name"`
	Target          string   `json:"target"`
	Status          string   `json:"status"` // allow | deny | error
	LatencyMs       int64    `json:"latency_ms"`
	ResponseBytes   int      `json:"response_bytes"`
	EstTokens       int      `json:"est_tokens"`
	SavedTokens     int      `json:"saved_tokens,omitempty"`
	PrivacySummary  string   `json:"privacy_summary"`
	DecisionSteps   []string `json:"decision_steps"`
	ArgsPreview     string   `json:"args_preview,omitempty"`
	ResponsePreview string   `json:"response_preview,omitempty"`
}

type CodeRule struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	ScopeGlob   string `json:"scope_glob"`
	Content     string `json:"content"`
	CreatedAt   string `json:"created_at"`
}

// WorkspaceBinding links a project workspace to a shared global database or SSH host,
// with optional per-project overrides (e.g. default tenant schema, container names, log paths).
type WorkspaceBinding struct {
	ID            string   `json:"id"`
	WorkspaceID   string   `json:"workspace_id"`
	ResourceType  string   `json:"resource_type"` // "database" | "ssh"
	ResourceID    string   `json:"resource_id"`
	IsDefault     bool     `json:"is_default"`
	DefaultSchema string   `json:"default_schema"`
	KeyPrefix     string   `json:"key_prefix"`
	LogPaths      []string `json:"log_paths"`
	Containers    []string `json:"containers"`
	Note          string   `json:"note"`
	CreatedAt     string   `json:"created_at"`
	// Enriched read-only metadata from the global resource
	Alias string `json:"alias,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Host  string `json:"host,omitempty"`
	Port  int    `json:"port,omitempty"`
}

func isInMemorySQLitePath(p string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(p))
	return trimmed == ":memory:" || strings.Contains(trimmed, "mode=memory")
}

func Open(dbPath string, v *vault.Vault) (*Store, error) {
	writeDSN := dbPath + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite writer: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &Store{
		db:         db,
		readDB:     db,
		vault:      v,
		tokenCache: make(map[string]*cachedTokenEntry),
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}

	if !isInMemorySQLitePath(dbPath) {
		readDSN := dbPath + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=query_only(ON)"
		if rdb, rErr := sql.Open("sqlite", readDSN); rErr == nil {
			rdb.SetMaxOpenConns(4)
			rdb.SetMaxIdleConns(4)
			s.readDB = rdb
		}
	}

	_, _ = s.DeduplicateAutoTokens()
	return s, nil
}

func (s *Store) flushDirtyTokenTouches() {
	s.tokenMu.Lock()
	type pending struct {
		id string
		ts string
	}
	var batch []pending
	for _, entry := range s.tokenCache {
		if entry.dirty && entry.lastUsedISO != "" {
			batch = append(batch, pending{id: entry.record.ID, ts: entry.lastUsedISO})
			entry.dirty = false
			entry.lastFlushed = time.Now()
		}
	}
	s.tokenMu.Unlock()

	for _, item := range batch {
		_, _ = s.db.Exec(`UPDATE tokens SET last_used_at = ? WHERE id = ?`, item.ts, item.id)
	}
}

func (s *Store) invalidateTokenCache() {
	s.tokenMu.Lock()
	clear(s.tokenCache)
	s.tokenMu.Unlock()
}

func (s *Store) latestCachedTokenUse(tokenID string) string {
	s.tokenMu.RLock()
	defer s.tokenMu.RUnlock()
	for _, entry := range s.tokenCache {
		if entry.record.ID == tokenID && entry.lastUsedISO != "" {
			return entry.lastUsedISO
		}
	}
	return ""
}

func (s *Store) Close() error {
	s.flushDirtyTokenTouches()
	if s.readDB != nil && s.readDB != s.db {
		_ = s.readDB.Close()
	}
	return s.db.Close()
}

// DB exposes the underlying WAL SQLite handle for subsystem index tables (e.g. codegraph FTS5).
func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS workspaces (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	vcs_kind TEXT NOT NULL DEFAULT 'none',
	codegraph_mode TEXT NOT NULL DEFAULT 'builtin',
	codegraph_runtime TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS databases (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	alias TEXT NOT NULL,
	kind TEXT NOT NULL,
	host TEXT NOT NULL DEFAULT '',
	port INTEGER NOT NULL DEFAULT 0,
	db_name TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	secret_enc TEXT NOT NULL DEFAULT '',
	tunnel_host_id TEXT NOT NULL DEFAULT '',
	readonly INTEGER NOT NULL DEFAULT 1,
	timeout_ms INTEGER NOT NULL DEFAULT 5000,
	max_rows INTEGER NOT NULL DEFAULT 200,
	masked_columns_json TEXT NOT NULL DEFAULT '[]',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE(workspace_id, alias)
);

CREATE TABLE IF NOT EXISTS ssh_hosts (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	alias TEXT NOT NULL,
	host TEXT NOT NULL,
	port INTEGER NOT NULL DEFAULT 22,
	username TEXT NOT NULL,
	auth_type TEXT NOT NULL DEFAULT 'key',
	secret_enc TEXT NOT NULL DEFAULT '',
	key_path TEXT NOT NULL DEFAULT '',
	jump_host_id TEXT NOT NULL DEFAULT '',
	fingerprint TEXT NOT NULL DEFAULT '',
	read_only INTEGER NOT NULL DEFAULT 1,
	allowed_roots_json TEXT NOT NULL DEFAULT '[]',
	cmd_policy_mode TEXT NOT NULL DEFAULT 'denylist',
	cmd_patterns_json TEXT NOT NULL DEFAULT '[]',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE(workspace_id, alias)
);

CREATE TABLE IF NOT EXISTS env_vars (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	env_name TEXT NOT NULL,
	var_key TEXT NOT NULL,
	is_secret INTEGER NOT NULL DEFAULT 0,
	value_enc TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	UNIQUE(workspace_id, env_name, var_key)
);

CREATE TABLE IF NOT EXISTS tokens (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	token_prefix TEXT NOT NULL,
	workspace_id TEXT NOT NULL,
	scopes_json TEXT NOT NULL,
	revoked INTEGER NOT NULL DEFAULT 0,
	last_used_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts TEXT NOT NULL,
	token_name TEXT NOT NULL,
	workspace_id TEXT NOT NULL,
	tool_name TEXT NOT NULL,
	target TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	latency_ms INTEGER NOT NULL DEFAULT 0,
	privacy_summary TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS code_rules (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	scope_glob TEXT NOT NULL,
	content TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS db_metadata_cache (
	db_id TEXT NOT NULL,
	cache_key TEXT NOT NULL,
	payload_json TEXT NOT NULL,
	synced_at TEXT NOT NULL,
	PRIMARY KEY (db_id, cache_key)
);

CREATE TABLE IF NOT EXISTS workspace_bindings (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	resource_type TEXT NOT NULL,
	resource_id TEXT NOT NULL,
	is_default INTEGER NOT NULL DEFAULT 0,
	default_schema TEXT NOT NULL DEFAULT '',
	key_prefix TEXT NOT NULL DEFAULT '',
	log_paths_json TEXT NOT NULL DEFAULT '[]',
	containers_json TEXT NOT NULL DEFAULT '[]',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE(workspace_id, resource_type, resource_id)
);

CREATE TABLE IF NOT EXISTS search_engines (
	id TEXT PRIMARY KEY,
	alias TEXT NOT NULL UNIQUE,
	kind TEXT NOT NULL,
	endpoint TEXT NOT NULL,
	auth_type TEXT NOT NULL DEFAULT 'none',
	username TEXT NOT NULL DEFAULT '',
	secret_enc TEXT NOT NULL DEFAULT '',
	tls_skip_verify INTEGER NOT NULL DEFAULT 0,
	tunnel_host_id TEXT NOT NULL DEFAULT '',
	proxy_url TEXT NOT NULL DEFAULT '',
	default_index TEXT NOT NULL DEFAULT '',
	allowed_indices_json TEXT NOT NULL DEFAULT '[]',
	masked_fields_json TEXT NOT NULL DEFAULT '[]',
	timeout_ms INTEGER NOT NULL DEFAULT 5000,
	max_rows INTEGER NOT NULL DEFAULT 50,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_runbooks (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	title TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT 'general',
	content TEXT NOT NULL,
	pinned INTEGER NOT NULL DEFAULT 1,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_services (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	name TEXT NOT NULL,
	command TEXT NOT NULL,
	work_dir TEXT NOT NULL DEFAULT '',
	env_name TEXT NOT NULL DEFAULT 'dev',
	port INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE(workspace_id, name)
);

CREATE TABLE IF NOT EXISTS custom_agent_clients (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	format TEXT NOT NULL DEFAULT 'json',
	config_path TEXT NOT NULL,
	root_key TEXT NOT NULL DEFAULT 'mcpServers',
	url_field TEXT NOT NULL DEFAULT 'url',
	type_value TEXT NOT NULL DEFAULT '',
	skill_path TEXT NOT NULL DEFAULT '',
	enabled_flag INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS app_settings (
	key TEXT PRIMARY KEY,
	value_enc TEXT NOT NULL DEFAULT '',
	is_secret INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_ai_profiles (
	workspace_id TEXT PRIMARY KEY,
	summary TEXT NOT NULL DEFAULT '',
	architecture TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS upstream_mcps (
	id TEXT PRIMARY KEY,
	alias TEXT NOT NULL UNIQUE,
	transport TEXT NOT NULL DEFAULT 'stdio',
	command TEXT NOT NULL DEFAULT '',
	args_json TEXT NOT NULL DEFAULT '[]',
	url TEXT NOT NULL DEFAULT '',
	headers_enc TEXT NOT NULL DEFAULT '',
	env_enc TEXT NOT NULL DEFAULT '',
	work_dir TEXT NOT NULL DEFAULT '',
	expose_mode TEXT NOT NULL DEFAULT 'direct',
	enabled INTEGER NOT NULL DEFAULT 1,
	timeout_ms INTEGER NOT NULL DEFAULT 15000,
	cached_tools_json TEXT NOT NULL DEFAULT '[]',
	last_synced_at TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS custom_tools (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	title TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'http',
	enabled INTEGER NOT NULL DEFAULT 1,
	readonly INTEGER NOT NULL DEFAULT 1,
	timeout_ms INTEGER NOT NULL DEFAULT 15000,
	http_method TEXT NOT NULL DEFAULT 'GET',
	http_url TEXT NOT NULL DEFAULT '',
	http_headers_enc TEXT NOT NULL DEFAULT '',
	http_body_template TEXT NOT NULL DEFAULT '',
	cli_command TEXT NOT NULL DEFAULT '',
	cli_work_dir TEXT NOT NULL DEFAULT '',
	cli_env_enc TEXT NOT NULL DEFAULT '',
	params_json TEXT NOT NULL DEFAULT '[]',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_handoffs (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	branch TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'open',
	summary TEXT NOT NULL,
	author_agent TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_plans (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	title TEXT NOT NULL,
	branch TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'draft',
	goal TEXT NOT NULL DEFAULT '',
	design_md TEXT NOT NULL DEFAULT '',
	target_files_json TEXT NOT NULL DEFAULT '[]',
	steps_json TEXT NOT NULL DEFAULT '[]',
	acceptance_md TEXT NOT NULL DEFAULT '',
	author TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_logs(ts DESC);
CREATE INDEX IF NOT EXISTS idx_env_ws ON env_vars(workspace_id, env_name);
CREATE INDEX IF NOT EXISTS idx_bindings_ws ON workspace_bindings(workspace_id, resource_type);
CREATE INDEX IF NOT EXISTS idx_runbooks_ws ON project_runbooks(workspace_id);
CREATE INDEX IF NOT EXISTS idx_services_ws ON project_services(workspace_id);
CREATE INDEX IF NOT EXISTS idx_handoffs_ws ON project_handoffs(workspace_id, status, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_plans_ws ON project_plans(workspace_id, status, updated_at DESC);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}
	// Forward-compatible incremental column migrations for existing hub.db files
	migrations := []string{
		`ALTER TABLE databases ADD COLUMN proxy_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE databases ADD COLUMN default_schema TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE databases ADD COLUMN allowed_schemas_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE ssh_hosts ADD COLUMN passphrase_enc TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE ssh_hosts ADD COLUMN proxy_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE ssh_hosts ADD COLUMN web_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE ssh_hosts ADD COLUMN read_only INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE audit_logs ADD COLUMN client_name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE audit_logs ADD COLUMN client_version TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE audit_logs ADD COLUMN response_bytes INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE audit_logs ADD COLUMN est_tokens INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE audit_logs ADD COLUMN saved_tokens INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE audit_logs ADD COLUMN decision_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE audit_logs ADD COLUMN args_preview TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE audit_logs ADD COLUMN response_preview TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE project_services ADD COLUMN depends_on_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE project_services ADD COLUMN ready_probe TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE project_services ADD COLUMN auto_restart INTEGER NOT NULL DEFAULT 0`,
	}
	for _, m := range migrations {
		_, _ = s.db.Exec(m) // ignore duplicate column errors
	}

	// Seamless one-time backfill: auto-bind legacy workspace-scoped DBs & SSH hosts into workspace_bindings
	// so existing users keep their project bindings automatically when assets move to the global pool.
	_, _ = s.db.Exec(`
		INSERT OR IGNORE INTO workspace_bindings(id, workspace_id, resource_type, resource_id, is_default, default_schema, created_at)
		SELECT 'bind_db_' || substr(id, 4), workspace_id, 'database', id, 0, default_schema, created_at
		FROM databases
		WHERE workspace_id != '' AND workspace_id != 'global'
	`)
	_, _ = s.db.Exec(`
		INSERT OR IGNORE INTO workspace_bindings(id, workspace_id, resource_type, resource_id, is_default, log_paths_json, created_at)
		SELECT 'bind_ssh_' || substr(id, 5), workspace_id, 'ssh', id, 0, allowed_roots_json, created_at
		FROM ssh_hosts
		WHERE workspace_id != '' AND workspace_id != 'global'
	`)
	if err := s.migrateEnvironments(); err != nil {
		return err
	}
	return nil
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func newID(prefix string) string {
	return prefix + "_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
}

// --- Workspaces ---

func (s *Store) ListWorkspaces() ([]Workspace, error) {
	rows, err := s.db.Query(`SELECT id, name, path, vcs_kind, codegraph_mode, codegraph_runtime, created_at FROM workspaces ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Workspace, 0)
	for rows.Next() {
		var w Workspace
		if err := rows.Scan(&w.ID, &w.Name, &w.Path, &w.VCSKind, &w.CodeGraphMode, &w.CodeGraphRuntime, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) GetWorkspace(id string) (*Workspace, error) {
	var w Workspace
	err := s.db.QueryRow(`SELECT id, name, path, vcs_kind, codegraph_mode, codegraph_runtime, created_at FROM workspaces WHERE id = ?`, id).
		Scan(&w.ID, &w.Name, &w.Path, &w.VCSKind, &w.CodeGraphMode, &w.CodeGraphRuntime, &w.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &w, err
}

func (s *Store) CreateWorkspace(w Workspace) (Workspace, error) {
	if w.ID == "" {
		w.ID = newID("ws")
	}
	if w.CodeGraphMode == "" {
		w.CodeGraphMode = "builtin"
	}
	if w.VCSKind == "" {
		w.VCSKind = "git"
	}
	w.CreatedAt = nowISO()
	_, err := s.db.Exec(`INSERT INTO workspaces(id, name, path, vcs_kind, codegraph_mode, codegraph_runtime, created_at) VALUES(?,?,?,?,?,?,?)`,
		w.ID, w.Name, w.Path, w.VCSKind, w.CodeGraphMode, w.CodeGraphRuntime, w.CreatedAt)
	return w, err
}

func (s *Store) UpdateWorkspaceCodeGraph(id, mode, runtime string) error {
	_, err := s.db.Exec(`UPDATE workspaces SET codegraph_mode = ?, codegraph_runtime = ? WHERE id = ?`, mode, runtime, id)
	return err
}

func (s *Store) DeleteWorkspace(id string) error {
	_, _ = s.db.Exec(`DELETE FROM environment_mounts WHERE env_id IN (SELECT id FROM environments WHERE workspace_id = ?)`, id)
	_, _ = s.db.Exec(`DELETE FROM environments WHERE workspace_id = ?`, id)
	_, _ = s.db.Exec(`DELETE FROM workspace_bindings WHERE workspace_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM workspaces WHERE id = ?`, id)
	return err
}

// FindWorkspaceByCWD resolves the best matching project workspace for a directory path
// using longest normalized path prefix matching.
func (s *Store) FindWorkspaceByCWD(cwd string) (*Workspace, error) {
	cleanCWD := filepath.Clean(strings.TrimSpace(cwd))
	if cleanCWD == "" || cleanCWD == "." {
		return nil, nil
	}
	wss, err := s.ListWorkspaces()
	if err != nil {
		return nil, err
	}
	var best *Workspace
	bestLen := -1
	sep := string(filepath.Separator)
	for i := range wss {
		wsPath := filepath.Clean(strings.TrimSpace(wss[i].Path))
		if wsPath == "" {
			continue
		}
		if cleanCWD == wsPath || strings.HasPrefix(cleanCWD, wsPath+sep) {
			if len(wsPath) > bestLen {
				bestLen = len(wsPath)
				cp := wss[i]
				best = &cp
			}
		}
	}
	return best, nil
}

// --- Project Resource Bindings (Workspace <-> Global DB / SSH Pool) ---

func (s *Store) ListWorkspaceBindings(workspaceID string) ([]WorkspaceBinding, error) {
	// Fetch lookup maps BEFORE opening binding rows (SQLite uses MaxOpenConns=1)
	allDBs, _ := s.ListAllDatabases()
	dbByID := make(map[string]DatabaseConfig, len(allDBs))
	for _, d := range allDBs {
		dbByID[d.ID] = d
	}
	allSSH, _ := s.ListAllSSHHosts()
	sshByID := make(map[string]SSHHost, len(allSSH))
	for _, h := range allSSH {
		sshByID[h.ID] = h
	}
	allSearch, _ := s.ListSearchEngines()
	searchByID := make(map[string]SearchEngine, len(allSearch))
	for _, se := range allSearch {
		searchByID[se.ID] = se
	}

	rows, err := s.db.Query(`
		SELECT id, workspace_id, resource_type, resource_id, is_default, default_schema, key_prefix, log_paths_json, containers_json, note, created_at
		FROM workspace_bindings
		WHERE workspace_id = ?
		ORDER BY is_default DESC, created_at ASC
	`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WorkspaceBinding, 0)
	for rows.Next() {
		var b WorkspaceBinding
		var isDef int
		var logsJSON, contJSON string
		if err := rows.Scan(&b.ID, &b.WorkspaceID, &b.ResourceType, &b.ResourceID, &isDef, &b.DefaultSchema, &b.KeyPrefix, &logsJSON, &contJSON, &b.Note, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.IsDefault = isDef != 0
		_ = json.Unmarshal([]byte(logsJSON), &b.LogPaths)
		_ = json.Unmarshal([]byte(contJSON), &b.Containers)
		if b.LogPaths == nil {
			b.LogPaths = []string{}
		}
		if b.Containers == nil {
			b.Containers = []string{}
		}
		if b.ResourceType == "database" {
			d, ok := dbByID[b.ResourceID]
			if !ok {
				continue // skip orphaned binding
			}
			b.Alias = d.Alias
			b.Kind = d.Kind
			b.Host = d.Host
			b.Port = d.Port
		} else if b.ResourceType == "ssh" {
			h, ok := sshByID[b.ResourceID]
			if !ok {
				continue
			}
			b.Alias = h.Alias
			b.Kind = "ssh"
			b.Host = h.Host
			b.Port = h.Port
		} else if b.ResourceType == "search" {
			se, ok := searchByID[b.ResourceID]
			if !ok {
				continue
			}
			b.Alias = se.Alias
			b.Kind = se.Kind
			b.Host = se.Endpoint
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) UpsertWorkspaceBinding(b WorkspaceBinding) (WorkspaceBinding, error) {
	if b.ID == "" {
		b.ID = newID("bind")
	}
	if b.LogPaths == nil {
		b.LogPaths = []string{}
	}
	if b.Containers == nil {
		b.Containers = []string{}
	}
	logsBytes, _ := json.Marshal(b.LogPaths)
	contBytes, _ := json.Marshal(b.Containers)
	isDef := 0
	if b.IsDefault {
		isDef = 1
		// Ensure single default per (workspace, resource_type) while keeping SQL & Redis defaults independent
		if b.ResourceType == "database" {
			var kind string
			_ = s.db.QueryRow(`SELECT kind FROM databases WHERE id = ?`, b.ResourceID).Scan(&kind)
			if kind == "redis" {
				_, _ = s.db.Exec(`UPDATE workspace_bindings SET is_default = 0 WHERE workspace_id = ? AND resource_type = 'database' AND resource_id IN (SELECT id FROM databases WHERE kind = 'redis')`, b.WorkspaceID)
			} else {
				_, _ = s.db.Exec(`UPDATE workspace_bindings SET is_default = 0 WHERE workspace_id = ? AND resource_type = 'database' AND resource_id IN (SELECT id FROM databases WHERE kind != 'redis')`, b.WorkspaceID)
			}
		} else {
			_, _ = s.db.Exec(`UPDATE workspace_bindings SET is_default = 0 WHERE workspace_id = ? AND resource_type = ?`, b.WorkspaceID, b.ResourceType)
		}
	}
	b.CreatedAt = nowISO()
	_, err := s.db.Exec(`
		INSERT INTO workspace_bindings(id, workspace_id, resource_type, resource_id, is_default, default_schema, key_prefix, log_paths_json, containers_json, note, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(workspace_id, resource_type, resource_id) DO UPDATE SET
			is_default = excluded.is_default,
			default_schema = excluded.default_schema,
			key_prefix = excluded.key_prefix,
			log_paths_json = excluded.log_paths_json,
			containers_json = excluded.containers_json,
			note = excluded.note
	`, b.ID, b.WorkspaceID, b.ResourceType, b.ResourceID, isDef, strings.TrimSpace(b.DefaultSchema), strings.TrimSpace(b.KeyPrefix), string(logsBytes), string(contBytes), strings.TrimSpace(b.Note), b.CreatedAt)
	if err == nil {
		s.syncBindingToLocalEnvironment(b)
	}
	return b, err
}

func (s *Store) DeleteWorkspaceBinding(id string) error {
	_, err := s.db.Exec(`DELETE FROM workspace_bindings WHERE id = ?`, id)
	return err
}

// --- Global Shared Databases & Redis Pool ---

func (s *Store) ListAllDatabases() ([]DatabaseConfig, error) {
	rows, err := s.db.Query(`SELECT id, workspace_id, alias, kind, host, port, db_name, default_schema, allowed_schemas_json, username, secret_enc, tunnel_host_id, proxy_url, readonly, timeout_ms, max_rows, masked_columns_json, note, created_at FROM databases ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DatabaseConfig, 0)
	for rows.Next() {
		var d DatabaseConfig
		var secEnc, maskedJSON, allowedJSON string
		var ro int
		if err := rows.Scan(&d.ID, &d.WorkspaceID, &d.Alias, &d.Kind, &d.Host, &d.Port, &d.DBName, &d.DefaultSchema, &allowedJSON, &d.Username, &secEnc, &d.TunnelHostID, &d.ProxyURL, &ro, &d.TimeoutMs, &d.MaxRows, &maskedJSON, &d.Note, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.ReadOnly = ro != 0
		d.HasSecret = secEnc != ""
		_ = json.Unmarshal([]byte(maskedJSON), &d.MaskedColumns)
		if d.MaskedColumns == nil {
			d.MaskedColumns = []string{}
		}
		_ = json.Unmarshal([]byte(allowedJSON), &d.AllowedSchemas)
		if d.AllowedSchemas == nil {
			d.AllowedSchemas = []string{}
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListDatabases returns the shared global database pool (backward-compatible signature).
func (s *Store) ListDatabases(_ string) ([]DatabaseConfig, error) {
	return s.ListAllDatabases()
}

func (s *Store) GetDatabaseWithSecret(id string) (*DatabaseConfig, error) {
	var d DatabaseConfig
	var secEnc, maskedJSON, allowedJSON string
	var ro int
	err := s.db.QueryRow(`SELECT id, workspace_id, alias, kind, host, port, db_name, default_schema, allowed_schemas_json, username, secret_enc, tunnel_host_id, proxy_url, readonly, timeout_ms, max_rows, masked_columns_json, note, created_at FROM databases WHERE id = ?`, id).
		Scan(&d.ID, &d.WorkspaceID, &d.Alias, &d.Kind, &d.Host, &d.Port, &d.DBName, &d.DefaultSchema, &allowedJSON, &d.Username, &secEnc, &d.TunnelHostID, &d.ProxyURL, &ro, &d.TimeoutMs, &d.MaxRows, &maskedJSON, &d.Note, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.ReadOnly = ro != 0
	d.HasSecret = secEnc != ""
	if secEnc != "" {
		plain, err := s.vault.Decrypt(secEnc)
		if err != nil {
			return nil, err
		}
		d.Password = plain
	}
	_ = json.Unmarshal([]byte(maskedJSON), &d.MaskedColumns)
	if d.MaskedColumns == nil {
		d.MaskedColumns = []string{}
	}
	_ = json.Unmarshal([]byte(allowedJSON), &d.AllowedSchemas)
	if d.AllowedSchemas == nil {
		d.AllowedSchemas = []string{}
	}
	return &d, nil
}

func (s *Store) GetDatabaseByAlias(_, alias string) (*DatabaseConfig, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM databases WHERE lower(alias) = lower(?) LIMIT 1`, alias).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.GetDatabaseWithSecret(id)
}

func (s *Store) CreateDatabase(d DatabaseConfig) (DatabaseConfig, error) {
	if d.ID == "" {
		d.ID = newID("db")
	}
	if d.TimeoutMs <= 0 {
		d.TimeoutMs = 5000
	}
	if d.MaxRows <= 0 {
		d.MaxRows = 200
	}
	if d.MaskedColumns == nil {
		d.MaskedColumns = []string{}
	}
	if d.AllowedSchemas == nil {
		d.AllowedSchemas = []string{}
	}
	secEnc, err := s.vault.Encrypt(d.Password)
	if err != nil {
		return d, err
	}
	maskedBytes, _ := json.Marshal(d.MaskedColumns)
	allowedBytes, _ := json.Marshal(d.AllowedSchemas)
	ro := 0
	if d.ReadOnly {
		ro = 1
	}
	d.CreatedAt = nowISO()
	_, err = s.db.Exec(`INSERT INTO databases(id, workspace_id, alias, kind, host, port, db_name, default_schema, allowed_schemas_json, username, secret_enc, tunnel_host_id, proxy_url, readonly, timeout_ms, max_rows, masked_columns_json, note, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		d.ID, d.WorkspaceID, d.Alias, d.Kind, d.Host, d.Port, d.DBName, strings.TrimSpace(d.DefaultSchema), string(allowedBytes), d.Username, secEnc, d.TunnelHostID, d.ProxyURL, ro, d.TimeoutMs, d.MaxRows, string(maskedBytes), d.Note, d.CreatedAt)
	d.HasSecret = secEnc != ""
	d.Password = ""
	return d, err
}

func (s *Store) UpdateDatabase(d DatabaseConfig) (DatabaseConfig, error) {
	if d.TimeoutMs <= 0 {
		d.TimeoutMs = 5000
	}
	if d.MaxRows <= 0 {
		d.MaxRows = 200
	}
	if d.MaskedColumns == nil {
		d.MaskedColumns = []string{}
	}
	if d.AllowedSchemas == nil {
		d.AllowedSchemas = []string{}
	}
	maskedBytes, _ := json.Marshal(d.MaskedColumns)
	allowedBytes, _ := json.Marshal(d.AllowedSchemas)
	ro := 0
	if d.ReadOnly {
		ro = 1
	}
	secEnc := ""
	if d.Password != "" {
		var err error
		secEnc, err = s.vault.Encrypt(d.Password)
		if err != nil {
			return d, err
		}
	}
	clearPwd := 0
	if d.ClearPassword && d.Password == "" {
		clearPwd = 1
	}
	_, err := s.db.Exec(`
		UPDATE databases SET
			alias = ?, kind = ?, host = ?, port = ?, db_name = ?, default_schema = ?, allowed_schemas_json = ?, username = ?,
			secret_enc = CASE WHEN ? = 1 THEN '' WHEN ? != '' THEN ? ELSE secret_enc END,
			tunnel_host_id = ?, proxy_url = ?, readonly = ?, timeout_ms = ?, max_rows = ?, masked_columns_json = ?, note = ?
		WHERE id = ?`,
		d.Alias, d.Kind, d.Host, d.Port, d.DBName, strings.TrimSpace(d.DefaultSchema), string(allowedBytes), d.Username,
		clearPwd, secEnc, secEnc,
		d.TunnelHostID, d.ProxyURL, ro, d.TimeoutMs, d.MaxRows, string(maskedBytes), d.Note, d.ID)
	d.Password = ""
	d.ClearPassword = false
	return d, err
}

func (s *Store) UpdateDatabaseNote(id, note string, masked []string) error {
	if masked != nil {
		b, _ := json.Marshal(masked)
		_, err := s.db.Exec(`UPDATE databases SET note = ?, masked_columns_json = ? WHERE id = ?`, note, string(b), id)
		return err
	}
	_, err := s.db.Exec(`UPDATE databases SET note = ? WHERE id = ?`, note, id)
	return err
}

func (s *Store) DeleteDatabase(id string) error {
	_, _ = s.db.Exec(`DELETE FROM workspace_bindings WHERE resource_type = 'database' AND resource_id = ?`, id)
	_, _ = s.db.Exec(`DELETE FROM db_metadata_cache WHERE db_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM databases WHERE id = ?`, id)
	return err
}

// --- DB Metadata Persistent Cache (L1 Schemas + L2 Per-Schema Tables) ---

func (s *Store) GetDBMetadataCache(dbID, cacheKey string) (string, string, bool) {
	var payload, syncedAt string
	err := s.db.QueryRow(`SELECT payload_json, synced_at FROM db_metadata_cache WHERE db_id = ? AND cache_key = ?`, dbID, cacheKey).
		Scan(&payload, &syncedAt)
	if err != nil {
		return "", "", false
	}
	return payload, syncedAt, true
}

func (s *Store) SetDBMetadataCache(dbID, cacheKey, payloadJSON string) (string, error) {
	syncedAt := nowISO()
	_, err := s.db.Exec(`
		INSERT INTO db_metadata_cache(db_id, cache_key, payload_json, synced_at)
		VALUES(?, ?, ?, ?)
		ON CONFLICT(db_id, cache_key) DO UPDATE SET
			payload_json = excluded.payload_json,
			synced_at = excluded.synced_at
	`, dbID, cacheKey, payloadJSON, syncedAt)
	return syncedAt, err
}

func (s *Store) ClearDBMetadataCache(dbID string) error {
	_, err := s.db.Exec(`DELETE FROM db_metadata_cache WHERE db_id = ?`, dbID)
	return err
}

// --- Global Shared SSH Hosts Pool ---

func (s *Store) ListAllSSHHosts() ([]SSHHost, error) {
	rows, err := s.db.Query(`SELECT id, workspace_id, alias, host, port, username, auth_type, secret_enc, passphrase_enc, key_path, jump_host_id, proxy_url, web_url, fingerprint, read_only, allowed_roots_json, cmd_policy_mode, cmd_patterns_json, note, created_at FROM ssh_hosts ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SSHHost, 0)
	for rows.Next() {
		var h SSHHost
		var roInt int
		var secEnc, passEnc, rootsJSON, patJSON string
		if err := rows.Scan(&h.ID, &h.WorkspaceID, &h.Alias, &h.Host, &h.Port, &h.Username, &h.AuthType, &secEnc, &passEnc, &h.KeyPath, &h.JumpHostID, &h.ProxyURL, &h.WebURL, &h.Fingerprint, &roInt, &rootsJSON, &h.CmdPolicyMode, &patJSON, &h.Note, &h.CreatedAt); err != nil {
			return nil, err
		}
		h.ReadOnly = roInt != 0
		h.HasSecret = secEnc != ""
		h.HasPassphrase = passEnc != ""
		_ = json.Unmarshal([]byte(rootsJSON), &h.AllowedRoots)
		_ = json.Unmarshal([]byte(patJSON), &h.CmdPatterns)
		if h.AllowedRoots == nil {
			h.AllowedRoots = []string{}
		}
		if h.CmdPatterns == nil {
			h.CmdPatterns = []string{}
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ListSSHHosts returns the shared global SSH host pool (backward-compatible signature).
func (s *Store) ListSSHHosts(_ string) ([]SSHHost, error) {
	return s.ListAllSSHHosts()
}

func (s *Store) GetSSHHostWithSecret(id string) (*SSHHost, error) {
	var h SSHHost
	var roInt int
	var secEnc, passEnc, rootsJSON, patJSON string
	err := s.db.QueryRow(`SELECT id, workspace_id, alias, host, port, username, auth_type, secret_enc, passphrase_enc, key_path, jump_host_id, proxy_url, web_url, fingerprint, read_only, allowed_roots_json, cmd_policy_mode, cmd_patterns_json, note, created_at FROM ssh_hosts WHERE id = ?`, id).
		Scan(&h.ID, &h.WorkspaceID, &h.Alias, &h.Host, &h.Port, &h.Username, &h.AuthType, &secEnc, &passEnc, &h.KeyPath, &h.JumpHostID, &h.ProxyURL, &h.WebURL, &h.Fingerprint, &roInt, &rootsJSON, &h.CmdPolicyMode, &patJSON, &h.Note, &h.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	h.ReadOnly = roInt != 0
	h.HasSecret = secEnc != ""
	h.HasPassphrase = passEnc != ""
	if secEnc != "" {
		plain, err := s.vault.Decrypt(secEnc)
		if err != nil {
			return nil, err
		}
		h.Secret = plain
	}
	if passEnc != "" {
		plainPass, err := s.vault.Decrypt(passEnc)
		if err != nil {
			return nil, err
		}
		h.Passphrase = plainPass
	}
	_ = json.Unmarshal([]byte(rootsJSON), &h.AllowedRoots)
	_ = json.Unmarshal([]byte(patJSON), &h.CmdPatterns)
	return &h, nil
}

func (s *Store) GetSSHHostByAlias(_, alias string) (*SSHHost, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM ssh_hosts WHERE lower(alias) = lower(?) LIMIT 1`, alias).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.GetSSHHostWithSecret(id)
}

func (s *Store) CreateSSHHost(h SSHHost) (SSHHost, error) {
	if h.ID == "" {
		h.ID = newID("ssh")
	}
	if h.Port <= 0 {
		h.Port = 22
	}
	if h.AuthType == "" {
		h.AuthType = "key"
	}
	if h.CmdPolicyMode == "" {
		h.CmdPolicyMode = "denylist"
	}
	if h.AllowedRoots == nil {
		h.AllowedRoots = []string{}
	}
	if h.CmdPatterns == nil {
		h.CmdPatterns = []string{}
	}
	secEnc, err := s.vault.Encrypt(h.Secret)
	if err != nil {
		return h, err
	}
	passEnc, err := s.vault.Encrypt(h.Passphrase)
	if err != nil {
		return h, err
	}
	rootsB, _ := json.Marshal(h.AllowedRoots)
	patB, _ := json.Marshal(h.CmdPatterns)
	h.CreatedAt = nowISO()
	_, err = s.db.Exec(`INSERT INTO ssh_hosts(id, workspace_id, alias, host, port, username, auth_type, secret_enc, passphrase_enc, key_path, jump_host_id, proxy_url, web_url, fingerprint, read_only, allowed_roots_json, cmd_policy_mode, cmd_patterns_json, note, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		h.ID, h.WorkspaceID, h.Alias, h.Host, h.Port, h.Username, h.AuthType, secEnc, passEnc, h.KeyPath, h.JumpHostID, h.ProxyURL, h.WebURL, h.Fingerprint, boolToInt(h.ReadOnly), string(rootsB), h.CmdPolicyMode, string(patB), h.Note, h.CreatedAt)
	h.HasSecret = secEnc != ""
	h.HasPassphrase = passEnc != ""
	h.Secret = ""
	h.Passphrase = ""
	return h, err
}

func (s *Store) UpdateSSHHost(h SSHHost) (SSHHost, error) {
	if h.Port <= 0 {
		h.Port = 22
	}
	if h.AuthType == "" {
		h.AuthType = "key"
	}
	if h.CmdPolicyMode == "" {
		h.CmdPolicyMode = "denylist"
	}
	if h.AllowedRoots == nil {
		h.AllowedRoots = []string{}
	}
	if h.CmdPatterns == nil {
		h.CmdPatterns = []string{}
	}
	secEnc, passEnc := "", ""
	if h.Secret != "" {
		var err error
		secEnc, err = s.vault.Encrypt(h.Secret)
		if err != nil {
			return h, err
		}
	}
	if h.Passphrase != "" {
		var err error
		passEnc, err = s.vault.Encrypt(h.Passphrase)
		if err != nil {
			return h, err
		}
	}
	rootsB, _ := json.Marshal(h.AllowedRoots)
	patB, _ := json.Marshal(h.CmdPatterns)
	_, err := s.db.Exec(`
		UPDATE ssh_hosts SET
			alias = ?, host = ?, port = ?, username = ?, auth_type = ?,
			secret_enc = CASE WHEN ? != '' THEN ? ELSE secret_enc END,
			passphrase_enc = CASE WHEN ? != '' THEN ? ELSE passphrase_enc END,
			key_path = ?, jump_host_id = ?, proxy_url = ?, web_url = ?,
			fingerprint = COALESCE(NULLIF(?, ''), fingerprint),
			read_only = ?, allowed_roots_json = ?, cmd_policy_mode = ?, cmd_patterns_json = ?, note = ?
		WHERE id = ?`,
		h.Alias, h.Host, h.Port, h.Username, h.AuthType,
		secEnc, secEnc, passEnc, passEnc,
		h.KeyPath, h.JumpHostID, h.ProxyURL, h.WebURL,
		h.Fingerprint, boolToInt(h.ReadOnly), string(rootsB), h.CmdPolicyMode, string(patB), h.Note, h.ID)
	h.Secret = ""
	h.Passphrase = ""
	return h, err
}

func (s *Store) UpdateSSHHostMeta(id, fingerprint, note string, allowedRoots []string) error {
	if allowedRoots != nil {
		rootsB, _ := json.Marshal(allowedRoots)
		_, err := s.db.Exec(`UPDATE ssh_hosts SET fingerprint = COALESCE(NULLIF(?, ''), fingerprint), note = ?, allowed_roots_json = ? WHERE id = ?`, fingerprint, note, string(rootsB), id)
		return err
	}
	_, err := s.db.Exec(`UPDATE ssh_hosts SET fingerprint = COALESCE(NULLIF(?, ''), fingerprint), note = ? WHERE id = ?`, fingerprint, note, id)
	return err
}

// PinSSHHostFingerprint persists the first-seen TOFU host key fingerprint without touching existing notes.
func (s *Store) PinSSHHostFingerprint(id, fingerprint string) error {
	if id == "" || fingerprint == "" {
		return nil
	}
	_, err := s.db.Exec(`UPDATE ssh_hosts SET fingerprint = ? WHERE id = ? AND (fingerprint IS NULL OR fingerprint = '')`, fingerprint, id)
	return err
}

func (s *Store) DeleteSSHHost(id string) error {
	_, _ = s.db.Exec(`DELETE FROM workspace_bindings WHERE resource_type = 'ssh' AND resource_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM ssh_hosts WHERE id = ?`, id)
	return err
}

// --- Env Vars (.env Vault) ---

func (s *Store) ListEnvVars(workspaceID, envName string, includeSecrets bool) ([]EnvVar, error) {
	query := `SELECT id, workspace_id, env_name, var_key, is_secret, value_enc, note, updated_at FROM env_vars WHERE workspace_id = ?`
	args := []any{workspaceID}
	if envName != "" {
		query += ` AND env_name = ?`
		args = append(args, envName)
	}
	query += ` ORDER BY env_name ASC, var_key ASC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]EnvVar, 0)
	for rows.Next() {
		var e EnvVar
		var isSec int
		var valEnc string
		if err := rows.Scan(&e.ID, &e.WorkspaceID, &e.EnvName, &e.VarKey, &isSec, &valEnc, &e.Note, &e.UpdatedAt); err != nil {
			return nil, err
		}
		e.IsSecret = isSec != 0
		e.HasValue = valEnc != ""
		if valEnc != "" {
			if !e.IsSecret || includeSecrets {
				plain, err := s.vault.Decrypt(valEnc)
				if err != nil {
					return nil, err
				}
				e.Value = plain
			} else {
				e.Value = "••••••••"
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) UpsertEnvVar(e EnvVar) (EnvVar, error) {
	if e.ID == "" {
		e.ID = newID("env")
	}
	valEnc, err := s.vault.Encrypt(e.Value)
	if err != nil {
		return e, err
	}
	isSec := 0
	if e.IsSecret {
		isSec = 1
	}
	e.UpdatedAt = nowISO()
	_, err = s.db.Exec(`
INSERT INTO env_vars(id, workspace_id, env_name, var_key, is_secret, value_enc, note, updated_at)
VALUES(?,?,?,?,?,?,?,?)
ON CONFLICT(workspace_id, env_name, var_key) DO UPDATE SET
	is_secret = excluded.is_secret,
	value_enc = CASE WHEN excluded.value_enc != '' THEN excluded.value_enc ELSE env_vars.value_enc END,
	note = excluded.note,
	updated_at = excluded.updated_at
`, e.ID, e.WorkspaceID, e.EnvName, e.VarKey, isSec, valEnc, e.Note, e.UpdatedAt)
	e.HasValue = valEnc != ""
	if e.IsSecret {
		e.Value = "••••••••"
	}
	return e, err
}

func (s *Store) DeleteEnvVar(id string) error {
	_, err := s.db.Exec(`DELETE FROM env_vars WHERE id = ?`, id)
	return err
}

// --- Tokens ---

func (s *Store) CreateToken(name, workspaceID string, scopes policy.Scopes) (TokenRecord, string, error) {
	raw, err := vault.RandomToken("dgb_tok_")
	if err != nil {
		return TokenRecord{}, "", err
	}
	rec := TokenRecord{
		ID:          newID("tok"),
		Name:        name,
		TokenPrefix: raw[:14] + "...",
		WorkspaceID: workspaceID,
		Scopes:      scopes,
		Revoked:     false,
		CreatedAt:   nowISO(),
	}
	sb, _ := json.Marshal(scopes)
	hash := vault.HashToken(raw)
	_, err = s.db.Exec(`INSERT INTO tokens(id, name, token_hash, token_prefix, workspace_id, scopes_json, revoked, last_used_at, created_at) VALUES(?,?,?,?,?,?,0,'',?)`,
		rec.ID, rec.Name, hash, rec.TokenPrefix, rec.WorkspaceID, string(sb), rec.CreatedAt)
	if err == nil {
		s.tokenMu.Lock()
		delete(s.tokenCache, hash)
		s.tokenMu.Unlock()
	}
	return rec, raw, err
}

func (s *Store) ListTokens(workspaceID string) ([]TokenRecord, error) {
	query := `SELECT id, name, token_prefix, workspace_id, scopes_json, revoked, last_used_at, created_at FROM tokens`
	var args []any
	if workspaceID != "" && workspaceID != "global" {
		query += ` WHERE workspace_id = ? OR workspace_id = '' OR workspace_id = 'global'`
		args = append(args, workspaceID)
	}
	query += ` ORDER BY created_at DESC`
	rows, err := s.rDB().Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TokenRecord, 0)
	for rows.Next() {
		var t TokenRecord
		var sj string
		var rev int
		if err := rows.Scan(&t.ID, &t.Name, &t.TokenPrefix, &t.WorkspaceID, &sj, &rev, &t.LastUsedAt, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.Revoked = rev != 0
		_ = json.Unmarshal([]byte(sj), &t.Scopes)
		if memTS := s.latestCachedTokenUse(t.ID); memTS > t.LastUsedAt {
			t.LastUsedAt = memTS
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) AuthenticateToken(rawToken string) (*TokenRecord, error) {
	if rawToken == "" {
		return nil, nil
	}
	hash := vault.HashToken(rawToken)
	now := time.Now()
	nowStr := nowISO()

	s.tokenMu.Lock()
	if entry, ok := s.tokenCache[hash]; ok {
		entry.lastUsedISO = nowStr
		entry.record.LastUsedAt = nowStr
		needFlush := now.Sub(entry.lastFlushed) >= tokenTouchFlushInterval
		if needFlush {
			entry.lastFlushed = now
			entry.dirty = false
		} else {
			entry.dirty = true
		}
		copied := entry.record
		s.tokenMu.Unlock()
		if needFlush {
			_, _ = s.db.Exec(`UPDATE tokens SET last_used_at = ? WHERE id = ?`, nowStr, copied.ID)
		}
		return &copied, nil
	}
	s.tokenMu.Unlock()

	var t TokenRecord
	var sj string
	var rev int
	err := s.rDB().QueryRow(`SELECT id, name, token_prefix, workspace_id, scopes_json, revoked, last_used_at, created_at FROM tokens WHERE token_hash = ?`, hash).
		Scan(&t.ID, &t.Name, &t.TokenPrefix, &t.WorkspaceID, &sj, &rev, &t.LastUsedAt, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.Revoked = rev != 0
	if t.Revoked {
		return nil, nil
	}
	_ = json.Unmarshal([]byte(sj), &t.Scopes)

	firstEverUse := t.LastUsedAt == ""
	t.LastUsedAt = nowStr
	s.tokenMu.Lock()
	s.tokenCache[hash] = &cachedTokenEntry{
		record:      t,
		lastUsedISO: nowStr,
		lastFlushed: now,
		dirty:       !firstEverUse,
	}
	s.tokenMu.Unlock()

	if firstEverUse {
		_, _ = s.db.Exec(`UPDATE tokens SET last_used_at = ? WHERE id = ?`, nowStr, t.ID)
	}
	return &t, nil
}

func (s *Store) RevokeToken(id string) error {
	_, err := s.db.Exec(`UPDATE tokens SET revoked = 1 WHERE id = ?`, id)
	s.invalidateTokenCache()
	return err
}

func (s *Store) DeleteToken(id string) error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE id = ?`, id)
	s.invalidateTokenCache()
	return err
}

// DeleteTokensByNameExcept removes stale auto-issued tokens sharing the same name (e.g. "auto-antigravity"),
// keeping only keepID (or deleting all matching tokens when keepID == "").
func (s *Store) DeleteTokensByNameExcept(name, keepID string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	var err error
	if keepID == "" {
		_, err = s.db.Exec(`DELETE FROM tokens WHERE name = ?`, name)
	} else {
		_, err = s.db.Exec(`DELETE FROM tokens WHERE name = ? AND id <> ?`, name, keepID)
	}
	s.invalidateTokenCache()
	return err
}

// DeduplicateAutoTokens cleans up legacy duplicate auto-* tokens (keeping the newest non-revoked token per name).
func (s *Store) DeduplicateAutoTokens() (int64, error) {
	res, err := s.db.Exec(`
		DELETE FROM tokens
		WHERE name LIKE 'auto-%'
		  AND id NOT IN (
			SELECT id FROM (
				SELECT id, ROW_NUMBER() OVER (PARTITION BY name ORDER BY revoked ASC, created_at DESC, rowid DESC) AS rn
				FROM tokens
				WHERE name LIKE 'auto-%'
			) WHERE rn = 1
		  )
	`)
	if err != nil {
		return 0, err
	}
	s.invalidateTokenCache()
	return res.RowsAffected()
}

// --- Audit Logs ---

func (s *Store) InsertAudit(a AuditLog) (AuditLog, error) {
	if a.Timestamp == "" {
		a.Timestamp = nowISO()
	}
	if a.DecisionSteps == nil {
		a.DecisionSteps = []string{}
	}
	decBytes, _ := json.Marshal(a.DecisionSteps)
	res, err := s.db.Exec(`
		INSERT INTO audit_logs(ts, token_name, client_name, client_version, workspace_id, tool_name, target, status, latency_ms, response_bytes, est_tokens, saved_tokens, privacy_summary, decision_json, args_preview, response_preview)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	`, a.Timestamp, a.TokenName, a.ClientName, a.ClientVersion, a.WorkspaceID, a.ToolName, a.Target, a.Status, a.LatencyMs, a.ResponseBytes, a.EstTokens, a.SavedTokens, a.PrivacySummary, string(decBytes), a.ArgsPreview, a.ResponsePreview)
	if err != nil {
		return a, err
	}
	a.ID, _ = res.LastInsertId()
	// Rolling payload-preview compaction: keep full args/response previews for latest 2,000 calls
	// while retaining lightweight metadata & Token billing rows indefinitely.
	if a.ID > 2200 && a.ID%200 == 0 {
		_, _ = s.db.Exec(`UPDATE audit_logs SET args_preview = '', response_preview = '' WHERE id <= ? AND (args_preview != '' OR response_preview != '')`, a.ID-2000)
	}
	return a, nil
}

func (s *Store) ListAudits(workspaceID string, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if workspaceID == "global" {
		workspaceID = ""
	}
	query := `SELECT id, ts, token_name, client_name, client_version, workspace_id, tool_name, target, status, latency_ms, response_bytes, est_tokens, saved_tokens, privacy_summary, decision_json, args_preview, response_preview FROM audit_logs`
	var args []any
	if workspaceID != "" {
		query += ` WHERE workspace_id = ?`
		args = append(args, workspaceID)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.rDB().Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AuditLog, 0)
	for rows.Next() {
		var a AuditLog
		var decJSON string
		if err := rows.Scan(&a.ID, &a.Timestamp, &a.TokenName, &a.ClientName, &a.ClientVersion, &a.WorkspaceID, &a.ToolName, &a.Target, &a.Status, &a.LatencyMs, &a.ResponseBytes, &a.EstTokens, &a.SavedTokens, &a.PrivacySummary, &decJSON, &a.ArgsPreview, &a.ResponsePreview); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(decJSON), &a.DecisionSteps)
		if a.DecisionSteps == nil {
			a.DecisionSteps = []string{}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

type AuditStats struct {
	TotalToday int `json:"total_today"`
	Denied     int `json:"denied"`
	AvgLatency int `json:"avg_latency_ms"`
}

func (s *Store) GetAuditStats(workspaceID string) (AuditStats, error) {
	if workspaceID == "global" {
		workspaceID = ""
	}
	todayPrefix := time.Now().UTC().Format("2006-01-02")
	var st AuditStats
	var avg sql.NullFloat64
	err := s.db.QueryRow(`
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'deny' THEN 1 ELSE 0 END), 0),
			AVG(latency_ms)
		FROM audit_logs
		WHERE (? = '' OR workspace_id = ?) AND ts >= ?
	`, workspaceID, workspaceID, todayPrefix).Scan(&st.TotalToday, &st.Denied, &avg)
	if avg.Valid {
		st.AvgLatency = int(avg.Float64)
	}
	return st, err
}

type AnalyticsBucket struct {
	Label string `json:"label"`
	Allow int    `json:"allow"`
	Deny  int    `json:"deny"`
	Error int    `json:"error"`
	Total int    `json:"total"`
}

type ToolUsageStat struct {
	ToolName     string `json:"tool_name"`
	Category     string `json:"category"` // code | data | server | env | other
	Count        int    `json:"count"`
	DenyCount    int    `json:"deny_count"`
	AvgLatencyMs int    `json:"avg_latency_ms"`
}

type TargetUsageStat struct {
	Target   string `json:"target"`
	Category string `json:"category"`
	Count    int    `json:"count"`
}

type TokenUsageStat struct {
	TokenName    string `json:"token_name"`
	Count        int    `json:"count"`
	DenyCount    int    `json:"deny_count"`
	AvgLatencyMs int    `json:"avg_latency_ms"`
}

type ToolFootprintStat struct {
	ToolName     string `json:"tool_name"`
	Category     string `json:"category"`
	Calls        int    `json:"calls"`
	Bytes        int64  `json:"bytes"`
	EstTokens    int    `json:"est_tokens"`
	AvgLatencyMs int    `json:"avg_latency_ms"`
}

type AgentRuntimeSummary struct {
	ClientName    string `json:"client_name"`
	ClientVersion string `json:"client_version,omitempty"`
	TokenName     string `json:"token_name"`
	Calls         int    `json:"calls"`
	DenyCalls     int    `json:"deny_calls"`
	EstTokens     int    `json:"est_tokens"`
	LastTool      string `json:"last_tool"`
	LastTarget    string `json:"last_target"`
	LastSeenAt    string `json:"last_seen_at"`
	Online        bool   `json:"online"`
}

type AuditAnalytics struct {
	Range            string              `json:"range"`
	TotalCalls       int                 `json:"total_calls"`
	AllowCalls       int                 `json:"allow_calls"`
	DenyCalls        int                 `json:"deny_calls"`
	ErrorCalls       int                 `json:"error_calls"`
	AvgLatencyMs     int                 `json:"avg_latency_ms"`
	P95LatencyMs     int                 `json:"p95_latency_ms"`
	MaskedHits       int                 `json:"masked_hits"`
	TotalBytes       int64               `json:"total_bytes"`
	TotalEstTokens   int                 `json:"total_est_tokens"`
	TotalSavedTokens int                 `json:"total_saved_tokens"`
	Buckets          []AnalyticsBucket   `json:"buckets"`
	TopTools         []ToolUsageStat     `json:"top_tools"`
	TopTargets       []TargetUsageStat   `json:"top_targets"`
	ByToken          []TokenUsageStat    `json:"by_token"`
	ToolFootprint    []ToolFootprintStat `json:"tool_footprint"`
}

func toolCategory(tool string) string {
	switch {
	case strings.HasPrefix(tool, "repo_"):
		return "code"
	case strings.HasPrefix(tool, "db_") || strings.HasPrefix(tool, "redis_"):
		return "data"
	case strings.HasPrefix(tool, "ssh_") || strings.HasPrefix(tool, "docker_"):
		return "server"
	case strings.HasPrefix(tool, "env_"):
		return "env"
	default:
		return "other"
	}
}

func (s *Store) GetAuditAnalytics(workspaceID, rangeKey string) (AuditAnalytics, error) {
	now := time.Now().UTC()
	var since time.Time
	var bucketCount int
	var hourly bool

	switch rangeKey {
	case "7d":
		bucketCount = 7
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(bucketCount - 1))
	case "30d":
		bucketCount = 30
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(bucketCount - 1))
	default:
		rangeKey = "24h"
		hourly = true
		bucketCount = 24
		since = now.Truncate(time.Hour).Add(-time.Duration(bucketCount-1) * time.Hour)
	}

	buckets := make([]AnalyticsBucket, bucketCount)
	bucketIndex := make(map[string]int, bucketCount)
	for i := 0; i < bucketCount; i++ {
		if hourly {
			t := since.Add(time.Duration(i) * time.Hour)
			key := t.Format("2006-01-02T15")
			buckets[i] = AnalyticsBucket{Label: t.Local().Format("15:00")}
			bucketIndex[key] = i
		} else {
			t := since.AddDate(0, 0, i)
			key := t.Format("2006-01-02")
			buckets[i] = AnalyticsBucket{Label: t.Format("01-02")}
			bucketIndex[key] = i
		}
	}

	out := AuditAnalytics{
		Range:         rangeKey,
		Buckets:       buckets,
		TopTools:      []ToolUsageStat{},
		TopTargets:    []TargetUsageStat{},
		ByToken:       []TokenUsageStat{},
		ToolFootprint: []ToolFootprintStat{},
	}

	rows, err := s.db.Query(`
		SELECT ts, token_name, tool_name, target, status, latency_ms, response_bytes, est_tokens, saved_tokens, privacy_summary
		FROM audit_logs
		WHERE (? = '' OR workspace_id = ?) AND ts >= ?
		ORDER BY id ASC
	`, workspaceID, workspaceID, since.Format(time.RFC3339))
	if err != nil {
		return out, err
	}
	defer rows.Close()

	type agg struct {
		count     int
		denyCount int
		latSum    int64
		bytesSum  int64
		tokenSum  int
		category  string
	}
	toolMap := map[string]*agg{}
	targetMap := map[string]*agg{}
	tokenMap := map[string]*agg{}
	latencies := make([]int64, 0, 128)
	var totalLat int64

	for rows.Next() {
		var ts, tokenName, toolName, target, status, summary string
		var lat int64
		var respBytes, estTok, savedTok int
		if err := rows.Scan(&ts, &tokenName, &toolName, &target, &status, &lat, &respBytes, &estTok, &savedTok, &summary); err != nil {
			continue
		}
		out.TotalCalls++
		totalLat += lat
		out.TotalBytes += int64(respBytes)
		out.TotalEstTokens += estTok
		out.TotalSavedTokens += savedTok
		latencies = append(latencies, lat)
		switch status {
		case "allow":
			out.AllowCalls++
		case "deny":
			out.DenyCalls++
		default:
			out.ErrorCalls++
		}
		lowSum := strings.ToLower(summary)
		if strings.Contains(lowSum, "masked") && !strings.Contains(lowSum, "0 masked") {
			out.MaskedHits++
		}

		// Time bucket placement
		if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
			var bKey string
			if hourly {
				bKey = parsed.UTC().Format("2006-01-02T15")
			} else {
				bKey = parsed.UTC().Format("2006-01-02")
			}
			if idx, ok := bucketIndex[bKey]; ok {
				buckets[idx].Total++
				switch status {
				case "allow":
					buckets[idx].Allow++
				case "deny":
					buckets[idx].Deny++
				default:
					buckets[idx].Error++
				}
			}
		}

		cat := toolCategory(toolName)
		if a, ok := toolMap[toolName]; ok {
			a.count++
			a.latSum += lat
			a.bytesSum += int64(respBytes)
			a.tokenSum += estTok
			if status == "deny" {
				a.denyCount++
			}
		} else {
			d := 0
			if status == "deny" {
				d = 1
			}
			toolMap[toolName] = &agg{count: 1, denyCount: d, latSum: lat, bytesSum: int64(respBytes), tokenSum: estTok, category: cat}
		}

		if strings.TrimSpace(target) != "" {
			if a, ok := targetMap[target]; ok {
				a.count++
			} else {
				targetMap[target] = &agg{count: 1, category: cat}
			}
		}

		if strings.TrimSpace(tokenName) != "" {
			if a, ok := tokenMap[tokenName]; ok {
				a.count++
				a.latSum += lat
				if status == "deny" {
					a.denyCount++
				}
			} else {
				d := 0
				if status == "deny" {
					d = 1
				}
				tokenMap[tokenName] = &agg{count: 1, denyCount: d, latSum: lat}
			}
		}
	}

	if out.TotalCalls > 0 {
		out.AvgLatencyMs = int(totalLat / int64(out.TotalCalls))
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		p95Idx := int(float64(len(latencies)-1) * 0.95)
		out.P95LatencyMs = int(latencies[p95Idx])
	}

	for name, a := range toolMap {
		out.TopTools = append(out.TopTools, ToolUsageStat{
			ToolName:     name,
			Category:     a.category,
			Count:        a.count,
			DenyCount:    a.denyCount,
			AvgLatencyMs: int(a.latSum / int64(a.count)),
		})
		out.ToolFootprint = append(out.ToolFootprint, ToolFootprintStat{
			ToolName:     name,
			Category:     a.category,
			Calls:        a.count,
			Bytes:        a.bytesSum,
			EstTokens:    a.tokenSum,
			AvgLatencyMs: int(a.latSum / int64(a.count)),
		})
	}
	sort.Slice(out.TopTools, func(i, j int) bool { return out.TopTools[i].Count > out.TopTools[j].Count })
	if len(out.TopTools) > 8 {
		out.TopTools = out.TopTools[:8]
	}
	sort.Slice(out.ToolFootprint, func(i, j int) bool {
		if out.ToolFootprint[i].EstTokens != out.ToolFootprint[j].EstTokens {
			return out.ToolFootprint[i].EstTokens > out.ToolFootprint[j].EstTokens
		}
		return out.ToolFootprint[i].Calls > out.ToolFootprint[j].Calls
	})
	if len(out.ToolFootprint) > 10 {
		out.ToolFootprint = out.ToolFootprint[:10]
	}

	for target, a := range targetMap {
		out.TopTargets = append(out.TopTargets, TargetUsageStat{
			Target:   target,
			Category: a.category,
			Count:    a.count,
		})
	}
	sort.Slice(out.TopTargets, func(i, j int) bool { return out.TopTargets[i].Count > out.TopTargets[j].Count })
	if len(out.TopTargets) > 8 {
		out.TopTargets = out.TopTargets[:8]
	}

	for name, a := range tokenMap {
		out.ByToken = append(out.ByToken, TokenUsageStat{
			TokenName:    name,
			Count:        a.count,
			DenyCount:    a.denyCount,
			AvgLatencyMs: int(a.latSum / int64(a.count)),
		})
	}
	sort.Slice(out.ByToken, func(i, j int) bool { return out.ByToken[i].Count > out.ByToken[j].Count })

	return out, rows.Err()
}

// ListHistoricalAgents aggregates distinct Agent identities seen in audit logs (last 7 days).
func (s *Store) ListHistoricalAgents(workspaceID string) ([]AgentRuntimeSummary, error) {
	since := time.Now().UTC().AddDate(0, 0, -7).Format(time.RFC3339)
	rows, err := s.db.Query(`
		SELECT ts, token_name, client_name, client_version, tool_name, target, status, est_tokens
		FROM audit_logs
		WHERE (? = '' OR workspace_id = ?) AND ts >= ?
		ORDER BY id DESC
	`, workspaceID, workspaceID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byKey := map[string]*AgentRuntimeSummary{}
	order := make([]string, 0)
	onlineCutoff := time.Now().UTC().Add(-10 * time.Minute)

	for rows.Next() {
		var ts, tokName, cliName, cliVer, toolName, target, status string
		var estTok int
		if err := rows.Scan(&ts, &tokName, &cliName, &cliVer, &toolName, &target, &status, &estTok); err != nil {
			continue
		}
		display := strings.TrimSpace(cliName)
		if display == "" {
			display = tokName
		}
		key := strings.ToLower(display + "|" + tokName)
		rec, exists := byKey[key]
		if !exists {
			online := false
			if parsed, err := time.Parse(time.RFC3339, ts); err == nil && parsed.After(onlineCutoff) {
				online = true
			}
			rec = &AgentRuntimeSummary{
				ClientName:    display,
				ClientVersion: cliVer,
				TokenName:     tokName,
				LastTool:      toolName,
				LastTarget:    target,
				LastSeenAt:    ts,
				Online:        online,
			}
			byKey[key] = rec
			order = append(order, key)
		}
		rec.Calls++
		if status == "deny" {
			rec.DenyCalls++
		}
		rec.EstTokens += estTok
		if rec.ClientVersion == "" && cliVer != "" {
			rec.ClientVersion = cliVer
		}
	}

	out := make([]AgentRuntimeSummary, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out, rows.Err()
}

// --- Code Rules ---

func (s *Store) ListCodeRules(workspaceID string) ([]CodeRule, error) {
	rows, err := s.db.Query(`SELECT id, workspace_id, scope_glob, content, created_at FROM code_rules WHERE workspace_id = ? ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CodeRule, 0)
	for rows.Next() {
		var r CodeRule
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.ScopeGlob, &r.Content, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateCodeRule(r CodeRule) (CodeRule, error) {
	if r.ID == "" {
		r.ID = newID("rule")
	}
	r.CreatedAt = nowISO()
	_, err := s.db.Exec(`INSERT INTO code_rules(id, workspace_id, scope_glob, content, created_at) VALUES(?,?,?,?,?)`,
		r.ID, r.WorkspaceID, r.ScopeGlob, r.Content, r.CreatedAt)
	return r, err
}

func (s *Store) DeleteCodeRule(id string) error {
	_, err := s.db.Exec(`DELETE FROM code_rules WHERE id = ?`, id)
	return err
}
