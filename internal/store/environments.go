package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BuggerWang/devgent-box/internal/engine/toolchain"
	"github.com/BuggerWang/devgent-box/internal/policy"
)

var envSlugRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,47}$`)

// NormalizeEnvSlug normalizes and validates a user-provided environment slug.
func NormalizeEnvSlug(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "-")
	if s == "" {
		return "", errors.New("environment slug is required")
	}
	if !envSlugRegex.MatchString(s) {
		return "", fmt.Errorf("invalid environment slug %q (use lowercase letters, numbers, '-', '_', '.')", raw)
	}
	return s, nil
}

// PolicyProfile is a reusable, data-driven guardrail template (builtin preset or user-saved custom profile).
type PolicyProfile struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Description string               `json:"description"`
	IsBuiltin   bool                 `json:"is_builtin"`
	Spec        policy.GuardrailSpec `json:"spec"`
	UIMeta      policy.PolicyUIMeta  `json:"ui_meta"`
	CreatedAt   string               `json:"created_at"`
}

// ToolchainRecord stores an auto-discovered or manually registered host runtime toolchain.
type ToolchainRecord struct {
	ID        string            `json:"id"`
	Alias     string            `json:"alias"`
	Kind      string            `json:"kind"` // conda | venv | jdk | node | go | custom
	Version   string            `json:"version"`
	HomeDir   string            `json:"home_dir"`
	BinDir    string            `json:"bin_dir"`
	ExtraEnv  map[string]string `json:"extra_env"`
	Source    string            `json:"source"` // auto | manual
	Note      string            `json:"note"`
	CreatedAt string            `json:"created_at"`
}

func (tc ToolchainRecord) ToSpec() toolchain.Spec {
	return toolchain.Spec{
		ID:       tc.ID,
		Alias:    tc.Alias,
		Kind:     tc.Kind,
		Version:  tc.Version,
		HomeDir:  tc.HomeDir,
		BinDir:   tc.BinDir,
		ExtraEnv: tc.ExtraEnv,
		Source:   tc.Source,
	}
}

// Environment is a polymorphic mount container with orthogonal policy composition and optional prototype inheritance.
type Environment struct {
	ID              string               `json:"id"`
	WorkspaceID     string               `json:"workspace_id"`
	Slug            string               `json:"slug"`
	Name            string               `json:"name"`
	BaseEnvID       string               `json:"base_env_id"`
	PolicyProfileID string               `json:"policy_profile_id"`
	PolicyOverride  policy.GuardrailSpec `json:"policy_override"`
	IsActive        bool                 `json:"is_active"`
	SortOrder       int                  `json:"sort_order"`
	Note            string               `json:"note"`
	CreatedAt       string               `json:"created_at"`
	ReadOnlyLocked  bool                 `json:"read_only_locked"`
	VerifyCmd       string               `json:"verify_cmd,omitempty"`
	HealthURL       string               `json:"health_url,omitempty"`
	IsBranch        bool                 `json:"is_branch,omitempty"`
}

// MountConfig captures per-environment target coordinate overrides without duplicating global assets.
type MountConfig struct {
	DatabaseOverride string   `json:"database_override,omitempty"`
	SchemaOverride   string   `json:"schema_override,omitempty"`
	RedisDBOverride  *int     `json:"redis_db_override,omitempty"`
	KeyPrefix        string   `json:"key_prefix,omitempty"`
	IndexOverride    string   `json:"index_override,omitempty"`
	WorkDir          string   `json:"work_dir,omitempty"`
	LogPaths         []string `json:"log_paths,omitempty"`
	Containers       []string `json:"containers,omitempty"`
	PortOverride     int      `json:"port_override,omitempty"`
	BaseURL          string   `json:"base_url,omitempty"`
	BranchOverride   string   `json:"branch_override,omitempty"`
	VerifyCmd        string   `json:"verify_cmd,omitempty"`
	HealthURL        string   `json:"health_url,omitempty"`
}

// EnvironmentMount binds one global or project component into a named slot inside an Environment.
type EnvironmentMount struct {
	ID             string               `json:"id"`
	EnvID          string               `json:"env_id"`
	SlotKind       string               `json:"slot_kind"`   // datastore | workload | toolchain | env_group
	SlotKey        string               `json:"slot_key"`    // logical slot key for prototype inheritance override
	TargetType     string               `json:"target_type"` // database | redis | search | ssh | local_service | toolchain | env_vault
	TargetID       string               `json:"target_id"`
	IsDefault      bool                 `json:"is_default"`
	Config         MountConfig          `json:"config"`
	PolicyOverride policy.GuardrailSpec `json:"policy_override"`
	Enabled        bool                 `json:"enabled"`
	Note           string               `json:"note"`
	CreatedAt      string               `json:"created_at"`

	// Resolved inheritance & target enrichment metadata (computed on read)
	Inherited          bool                 `json:"inherited"`
	InheritedFromEnvID string               `json:"inherited_from_env_id,omitempty"`
	InheritedFromSlug  string               `json:"inherited_from_slug,omitempty"`
	InheritedFromName  string               `json:"inherited_from_name,omitempty"`
	OverridesParent    bool                 `json:"overrides_parent"`
	ParentEnvSlug      string               `json:"parent_env_slug,omitempty"`
	TargetAlias        string               `json:"target_alias,omitempty"`
	TargetKind         string               `json:"target_kind,omitempty"`
	TargetEndpoint     string               `json:"target_endpoint,omitempty"`
	TargetWritable     bool                 `json:"target_writable"`
	TargetMissing      bool                 `json:"target_missing,omitempty"`
	PoolLocked         bool                 `json:"pool_locked,omitempty"`
	AccessMode         string               `json:"access_mode,omitempty"`
	EffectiveGuardrail policy.GuardrailSpec `json:"effective_guardrail"`
	GuardrailSummary   []string             `json:"guardrail_summary,omitempty"`
}

// ResolvedEnvironment represents a fully materialized environment after resolving base_env_id inheritance and lattice policies.
type ResolvedEnvironment struct {
	Environment
	BaseEnvSlug      string               `json:"base_env_slug,omitempty"`
	BaseEnvName      string               `json:"base_env_name,omitempty"`
	InheritanceChain []string             `json:"inheritance_chain,omitempty"`
	PolicyProfile    PolicyProfile        `json:"policy_profile"`
	EffectivePolicy  policy.GuardrailSpec `json:"effective_policy"`
	GuardrailSummary []string             `json:"guardrail_summary"`
	Mounts           []EnvironmentMount   `json:"mounts"`
	OwnMountCount    int                  `json:"own_mount_count"`
	InheritedCount   int                  `json:"inherited_mount_count"`
}

type CloneEnvironmentParams struct {
	Slug            string `json:"slug"`
	Name            string `json:"name"`
	Mode            string `json:"mode"` // "snapshot" | "inherit"
	PolicyProfileID string `json:"policy_profile_id,omitempty"`
	CopyEnvVars     bool   `json:"copy_env_vars"`
	Activate        bool   `json:"activate"`
	Note            string `json:"note,omitempty"`
}

type PolicyDiffItem struct {
	Field  string `json:"field"`
	ValueA string `json:"value_a"`
	ValueB string `json:"value_b"`
}

type MountDiffItem struct {
	SlotKind    string            `json:"slot_kind"`
	SlotKey     string            `json:"slot_key"`
	Status      string            `json:"status"` // identical | changed | only_in_a | only_in_b
	Differences []string          `json:"differences,omitempty"`
	MountA      *EnvironmentMount `json:"mount_a,omitempty"`
	MountB      *EnvironmentMount `json:"mount_b,omitempty"`
}

type EnvVarKeyDiff struct {
	Key     string `json:"key"`
	Status  string `json:"status"` // both_set | only_in_a | only_in_b | missing_value
	InA     bool   `json:"in_a"`
	InB     bool   `json:"in_b"`
	SecretA bool   `json:"secret_a,omitempty"`
	SecretB bool   `json:"secret_b,omitempty"`
}

type EnvironmentComparison struct {
	EnvA        EnvironmentSummaryLite `json:"env_a"`
	EnvB        EnvironmentSummaryLite `json:"env_b"`
	PolicyDiffs []PolicyDiffItem       `json:"policy_diffs"`
	MountDiffs  []MountDiffItem        `json:"mount_diffs"`
	EnvKeyDiffs []EnvVarKeyDiff        `json:"env_key_diffs"`
}

type EnvironmentSummaryLite struct {
	ID              string               `json:"id"`
	Slug            string               `json:"slug"`
	Name            string               `json:"name"`
	BaseEnvSlug     string               `json:"base_env_slug,omitempty"`
	PolicyName      string               `json:"policy_name"`
	UIMeta          policy.PolicyUIMeta  `json:"ui_meta"`
	EffectivePolicy policy.GuardrailSpec `json:"effective_policy"`
	MountCount      int                  `json:"mount_count"`
}

func (s *Store) migrateEnvironments() error {
	ddl := `
CREATE TABLE IF NOT EXISTS policy_profiles (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	is_builtin INTEGER NOT NULL DEFAULT 0,
	spec_json TEXT NOT NULL DEFAULT '{}',
	ui_meta_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS toolchains (
	id TEXT PRIMARY KEY,
	alias TEXT NOT NULL UNIQUE,
	kind TEXT NOT NULL,
	version TEXT NOT NULL DEFAULT '',
	home_dir TEXT NOT NULL DEFAULT '',
	bin_dir TEXT NOT NULL,
	extra_env_json TEXT NOT NULL DEFAULT '{}',
	source TEXT NOT NULL DEFAULT 'auto',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS environments (
	id TEXT PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	slug TEXT NOT NULL,
	name TEXT NOT NULL,
	base_env_id TEXT NOT NULL DEFAULT '',
	policy_profile_id TEXT NOT NULL DEFAULT 'pol_free_dev',
	policy_override_json TEXT NOT NULL DEFAULT '{}',
	is_active INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	read_only_locked INTEGER NOT NULL DEFAULT 0,
	verify_cmd TEXT NOT NULL DEFAULT '',
	health_url TEXT NOT NULL DEFAULT '',
	is_branch INTEGER NOT NULL DEFAULT 0,
	UNIQUE(workspace_id, slug)
);

CREATE TABLE IF NOT EXISTS environment_mounts (
	id TEXT PRIMARY KEY,
	env_id TEXT NOT NULL,
	slot_kind TEXT NOT NULL,
	slot_key TEXT NOT NULL,
	target_type TEXT NOT NULL,
	target_id TEXT NOT NULL,
	is_default INTEGER NOT NULL DEFAULT 0,
	config_json TEXT NOT NULL DEFAULT '{}',
	policy_override_json TEXT NOT NULL DEFAULT '{}',
	enabled INTEGER NOT NULL DEFAULT 1,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE(env_id, slot_kind, slot_key)
);

CREATE INDEX IF NOT EXISTS idx_environments_ws ON environments(workspace_id, sort_order ASC);
CREATE INDEX IF NOT EXISTS idx_env_mounts_env ON environment_mounts(env_id, slot_kind);
`
	if _, err := s.db.Exec(ddl); err != nil {
		return fmt.Errorf("migrate environments tables: %w", err)
	}
	s.migrateEnvironmentsV2()
	s.migrateTasksV2()

	if err := s.seedBuiltinPolicyProfiles(); err != nil {
		return err
	}

	// Normalize legacy verbose default label if unmodified
	_, _ = s.db.Exec(`UPDATE environments SET name = '本地开发' WHERE slug = 'local' AND name = '本地开发 (Local)'`)

	// Auto-bootstrap default `local` environment for every existing workspace that has 0 environments yet.
	wss, err := s.ListWorkspaces()
	if err == nil {
		for _, ws := range wss {
			_, _ = s.EnsureWorkspaceDefaultEnvironment(ws.ID)
		}
	}
	return nil
}

func (s *Store) seedBuiltinPolicyProfiles() error {
	now := nowISO()
	for _, p := range policy.DefaultPolicyPresets() {
		specB, _ := json.Marshal(p.Spec)
		metaB, _ := json.Marshal(p.UIMeta)
		if _, err := s.db.Exec(`
			INSERT INTO policy_profiles(id, name, description, is_builtin, spec_json, ui_meta_json, created_at)
			VALUES(?, ?, ?, 1, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				description = excluded.description,
				ui_meta_json = excluded.ui_meta_json
			WHERE is_builtin = 1
		`, p.ID, p.Name, p.Description, string(specB), string(metaB), now); err != nil {
			return err
		}
	}
	return nil
}

// --- Policy Profiles CRUD ---

func (s *Store) ListPolicyProfiles() ([]PolicyProfile, error) {
	rows, err := s.rDB().Query(`
		SELECT id, name, description, is_builtin, spec_json, ui_meta_json, created_at
		FROM policy_profiles
		ORDER BY is_builtin DESC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PolicyProfile, 0, 8)
	for rows.Next() {
		p, err := scanPolicyProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetPolicyProfile(id string) (*PolicyProfile, error) {
	row := s.rDB().QueryRow(`
		SELECT id, name, description, is_builtin, spec_json, ui_meta_json, created_at
		FROM policy_profiles
		WHERE id = ?
	`, strings.TrimSpace(id))
	p, err := scanPolicyProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func scanPolicyProfile(r rowScanner) (PolicyProfile, error) {
	var p PolicyProfile
	var builtin int
	var specJSON, metaJSON string
	if err := r.Scan(&p.ID, &p.Name, &p.Description, &builtin, &specJSON, &metaJSON, &p.CreatedAt); err != nil {
		return PolicyProfile{}, err
	}
	p.IsBuiltin = builtin != 0
	_ = json.Unmarshal([]byte(specJSON), &p.Spec)
	_ = json.Unmarshal([]byte(metaJSON), &p.UIMeta)
	p.Spec = p.Spec.Normalized()
	if p.UIMeta.Color == "" {
		p.UIMeta.Color = "emerald"
	}
	if p.UIMeta.Icon == "" {
		p.UIMeta.Icon = "layers"
	}
	return p, nil
}

func (s *Store) UpsertPolicyProfile(p PolicyProfile) (PolicyProfile, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return p, errors.New("policy profile name is required")
	}
	p.Spec = p.Spec.Normalized()
	if p.UIMeta.Color == "" {
		p.UIMeta.Color = "violet"
	}
	if p.UIMeta.Icon == "" {
		p.UIMeta.Icon = "layers"
	}
	specB, _ := json.Marshal(p.Spec)
	metaB, _ := json.Marshal(p.UIMeta)

	if p.ID != "" {
		existing, _ := s.GetPolicyProfile(p.ID)
		if existing != nil {
			if existing.IsBuiltin {
				return p, errors.New("内置护栏预设不可直接覆盖，请另存为自定义策略模板")
			}
			_, err := s.db.Exec(`
				UPDATE policy_profiles
				SET name = ?, description = ?, spec_json = ?, ui_meta_json = ?
				WHERE id = ? AND is_builtin = 0
			`, p.Name, p.Description, string(specB), string(metaB), p.ID)
			p.CreatedAt = existing.CreatedAt
			return p, err
		}
	}

	p.ID = newID("pol")
	p.IsBuiltin = false
	p.CreatedAt = nowISO()
	_, err := s.db.Exec(`
		INSERT INTO policy_profiles(id, name, description, is_builtin, spec_json, ui_meta_json, created_at)
		VALUES(?, ?, ?, 0, ?, ?, ?)
	`, p.ID, p.Name, p.Description, string(specB), string(metaB), p.CreatedAt)
	return p, err
}

func (s *Store) DeletePolicyProfile(id string) error {
	existing, err := s.GetPolicyProfile(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}
	if existing.IsBuiltin {
		return errors.New("cannot delete builtin policy preset")
	}
	// Reassign any environments referencing this custom profile back to pol_controlled_staging safely
	_, _ = s.db.Exec(`UPDATE environments SET policy_profile_id = 'pol_controlled_staging' WHERE policy_profile_id = ?`, id)
	_, err = s.db.Exec(`DELETE FROM policy_profiles WHERE id = ? AND is_builtin = 0`, id)
	return err
}

// --- Host Toolchains Pool CRUD & Auto-Discovery Sync ---

func (s *Store) ListToolchains() ([]ToolchainRecord, error) {
	rows, err := s.rDB().Query(`
		SELECT id, alias, kind, version, home_dir, bin_dir, extra_env_json, source, note, created_at
		FROM toolchains
		ORDER BY kind ASC, alias ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ToolchainRecord, 0, 12)
	for rows.Next() {
		tc, err := scanToolchain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}

func (s *Store) GetToolchain(id string) (*ToolchainRecord, error) {
	row := s.rDB().QueryRow(`
		SELECT id, alias, kind, version, home_dir, bin_dir, extra_env_json, source, note, created_at
		FROM toolchains
		WHERE id = ?
	`, strings.TrimSpace(id))
	tc, err := scanToolchain(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &tc, nil
}

func scanToolchain(r rowScanner) (ToolchainRecord, error) {
	var tc ToolchainRecord
	var extraJSON string
	if err := r.Scan(&tc.ID, &tc.Alias, &tc.Kind, &tc.Version, &tc.HomeDir, &tc.BinDir, &extraJSON, &tc.Source, &tc.Note, &tc.CreatedAt); err != nil {
		return ToolchainRecord{}, err
	}
	_ = json.Unmarshal([]byte(extraJSON), &tc.ExtraEnv)
	if tc.ExtraEnv == nil {
		tc.ExtraEnv = map[string]string{}
	}
	return tc, nil
}

func (s *Store) UpsertToolchain(tc ToolchainRecord) (ToolchainRecord, error) {
	tc.Alias = strings.TrimSpace(tc.Alias)
	tc.Kind = strings.ToLower(strings.TrimSpace(tc.Kind))
	tc.BinDir = strings.TrimSpace(tc.BinDir)
	tc.HomeDir = strings.TrimSpace(tc.HomeDir)
	if tc.Alias == "" || tc.BinDir == "" {
		return tc, errors.New("toolchain alias and bin_dir are required")
	}
	if tc.Kind == "" {
		tc.Kind = "custom"
	}
	if tc.Source == "" {
		tc.Source = "manual"
	}
	if tc.ExtraEnv == nil {
		tc.ExtraEnv = map[string]string{}
	}
	extraB, _ := json.Marshal(tc.ExtraEnv)

	if tc.ID != "" {
		if existing, _ := s.GetToolchain(tc.ID); existing != nil {
			_, err := s.db.Exec(`
				UPDATE toolchains
				SET alias = ?, kind = ?, version = ?, home_dir = ?, bin_dir = ?, extra_env_json = ?, note = ?
				WHERE id = ?
			`, tc.Alias, tc.Kind, tc.Version, tc.HomeDir, tc.BinDir, string(extraB), tc.Note, tc.ID)
			tc.CreatedAt = existing.CreatedAt
			tc.Source = existing.Source
			return tc, err
		}
	}

	tc.ID = newID("tc")
	tc.CreatedAt = nowISO()
	_, err := s.db.Exec(`
		INSERT INTO toolchains(id, alias, kind, version, home_dir, bin_dir, extra_env_json, source, note, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tc.ID, tc.Alias, tc.Kind, tc.Version, tc.HomeDir, tc.BinDir, string(extraB), tc.Source, tc.Note, tc.CreatedAt)
	return tc, err
}

func (s *Store) DeleteToolchain(id string) error {
	_, _ = s.db.Exec(`DELETE FROM environment_mounts WHERE target_type = 'toolchain' AND target_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM toolchains WHERE id = ?`, id)
	return err
}

// SyncDiscoveredToolchains merges freshly scanned host toolchains into SQLite without duplicating bin_dir entries.
func (s *Store) SyncDiscoveredToolchains(specs []toolchain.Spec) ([]ToolchainRecord, error) {
	existing, err := s.ListToolchains()
	if err != nil {
		return nil, err
	}
	byBin := make(map[string]ToolchainRecord, len(existing))
	byAlias := make(map[string]bool, len(existing))
	for _, e := range existing {
		byBin[e.BinDir] = e
		byAlias[strings.ToLower(e.Alias)] = true
	}

	for _, sp := range specs {
		bin := strings.TrimSpace(sp.BinDir)
		if bin == "" {
			continue
		}
		if cur, ok := byBin[bin]; ok {
			if cur.Version == "" && sp.Version != "" {
				_, _ = s.db.Exec(`UPDATE toolchains SET version = ? WHERE id = ?`, sp.Version, cur.ID)
			}
			continue
		}
		alias := strings.TrimSpace(sp.Alias)
		if alias == "" {
			alias = sp.Kind + ":" + bin
		}
		if byAlias[strings.ToLower(alias)] {
			alias = fmt.Sprintf("%s [%s]", alias, filepath.Base(filepath.Dir(bin)))
		}
		byAlias[strings.ToLower(alias)] = true
		_, _ = s.UpsertToolchain(ToolchainRecord{
			Alias:    alias,
			Kind:     sp.Kind,
			Version:  sp.Version,
			HomeDir:  sp.HomeDir,
			BinDir:   bin,
			ExtraEnv: sp.ExtraEnv,
			Source:   "auto",
		})
	}
	return s.ListToolchains()
}

// --- Workspace Environments & Lossless Legacy Binding Bootstrap ---

// EnsureWorkspaceDefaultEnvironment guarantees every workspace has at least one active environment (`local`),
// migrating any legacy workspace_bindings, project_services, and env_vars namespaces losslessly on first creation.
func (s *Store) EnsureWorkspaceDefaultEnvironment(workspaceID string) (*Environment, error) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		return nil, errors.New("workspace_id is required")
	}
	rawEnvs, err := s.listRawEnvironments(wsID)
	if err != nil {
		return nil, err
	}
	if len(rawEnvs) > 0 {
		hasActive := false
		var activeEnv Environment
		for _, e := range rawEnvs {
			if e.IsActive {
				hasActive = true
				activeEnv = e
				break
			}
		}
		if !hasActive {
			_, _ = s.db.Exec(`UPDATE environments SET is_active = 1 WHERE id = ?`, rawEnvs[0].ID)
			rawEnvs[0].IsActive = true
			activeEnv = rawEnvs[0]
		}
		return &activeEnv, nil
	}

	// Collect legacy project bindings, services, and .env namespaces BEFORE starting writes
	bindings, _ := s.ListWorkspaceBindings(wsID)
	services, _ := s.ListProjectServices(wsID)
	envVars, _ := s.ListEnvVars(wsID, "", false)

	now := nowISO()
	defEnv := Environment{
		ID:              newID("env"),
		WorkspaceID:     wsID,
		Slug:            "local",
		Name:            "本地开发",
		BaseEnvID:       "",
		PolicyProfileID: "pol_free_dev",
		PolicyOverride:  policy.GuardrailSpec{},
		IsActive:        true,
		SortOrder:       0,
		Note:            "默认工作区开发环境",
		CreatedAt:       now,
	}
	if _, err := s.db.Exec(`
		INSERT OR IGNORE INTO environments(id, workspace_id, slug, name, base_env_id, policy_profile_id, policy_override_json, is_active, sort_order, note, created_at)
		VALUES(?, ?, ?, ?, '', 'pol_free_dev', '{}', 1, 0, ?, ?)
	`, defEnv.ID, defEnv.WorkspaceID, defEnv.Slug, defEnv.Name, defEnv.Note, defEnv.CreatedAt); err != nil {
		return nil, err
	}

	// Re-query in case concurrent caller inserted `local` first
	rawEnvs, err = s.listRawEnvironments(wsID)
	if err != nil || len(rawEnvs) == 0 {
		return &defEnv, err
	}
	defEnv = rawEnvs[0]

	// Backfill legacy workspace_bindings into polymorphic environment_mounts
	usedSlotKeys := map[string]bool{}
	for _, b := range bindings {
		slotKind := "datastore"
		targetType := b.ResourceType
		slotKey := ""
		cfg := MountConfig{
			LogPaths:   b.LogPaths,
			Containers: b.Containers,
		}
		switch b.ResourceType {
		case "database":
			if strings.EqualFold(b.Kind, "redis") {
				targetType = "redis"
				cfg.KeyPrefix = b.KeyPrefix
				if b.IsDefault && !usedSlotKeys["datastore:primary-redis"] {
					slotKey = "primary-redis"
				} else {
					slotKey = "redis:" + sanitizeSlotToken(b.Alias, b.ResourceID)
				}
			} else {
				targetType = "database"
				cfg.SchemaOverride = b.DefaultSchema
				if b.IsDefault && !usedSlotKeys["datastore:primary-db"] {
					slotKey = "primary-db"
				} else {
					slotKey = "db:" + sanitizeSlotToken(b.Alias, b.ResourceID)
				}
			}
		case "search":
			targetType = "search"
			cfg.IndexOverride = b.DefaultSchema
			if b.IsDefault && !usedSlotKeys["datastore:primary-search"] {
				slotKey = "primary-search"
			} else {
				slotKey = "search:" + sanitizeSlotToken(b.Alias, b.ResourceID)
			}
		case "ssh":
			slotKind = "workload"
			targetType = "ssh"
			if b.IsDefault && !usedSlotKeys["workload:primary-ssh"] {
				slotKey = "primary-ssh"
			} else {
				slotKey = "ssh:" + sanitizeSlotToken(b.Alias, b.ResourceID)
			}
		default:
			continue
		}
		usedSlotKeys[slotKind+":"+slotKey] = true
		cfgB, _ := json.Marshal(cfg)
		_, _ = s.db.Exec(`
			INSERT OR IGNORE INTO environment_mounts(id, env_id, slot_kind, slot_key, target_type, target_id, is_default, config_json, policy_override_json, enabled, note, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, '{}', 1, ?, ?)
		`, newID("mnt"), defEnv.ID, slotKind, slotKey, targetType, b.ResourceID, boolToInt(b.IsDefault), string(cfgB), b.Note, now)
	}

	// Backfill local managed services as workload mounts
	for i, sv := range services {
		slotKey := "svc:" + sanitizeSlotToken(sv.Name, sv.ID)
		cfgB, _ := json.Marshal(MountConfig{WorkDir: sv.WorkDir, PortOverride: sv.Port})
		_, _ = s.db.Exec(`
			INSERT OR IGNORE INTO environment_mounts(id, env_id, slot_kind, slot_key, target_type, target_id, is_default, config_json, policy_override_json, enabled, note, created_at)
			VALUES(?, ?, 'workload', ?, 'local_service', ?, ?, ?, '{}', 1, ?, ?)
		`, newID("mnt"), defEnv.ID, slotKey, sv.ID, boolToInt(i == 0), string(cfgB), sv.Note, now)
	}

	// Mount primary .env namespace ("dev" if existing env_vars use "dev", otherwise "dev")
	primaryEnvGroup := "dev"
	if len(envVars) > 0 && strings.TrimSpace(envVars[0].EnvName) != "" {
		primaryEnvGroup = strings.TrimSpace(envVars[0].EnvName)
	}
	_, _ = s.db.Exec(`
		INSERT OR IGNORE INTO environment_mounts(id, env_id, slot_kind, slot_key, target_type, target_id, is_default, config_json, policy_override_json, enabled, note, created_at)
		VALUES(?, ?, 'env_group', 'primary-env', 'env_vault', ?, 1, '{}', '{}', 1, '默认注入密钥组', ?)
	`, newID("mnt"), defEnv.ID, primaryEnvGroup, now)

	return &defEnv, nil
}

func sanitizeSlotToken(preferred, fallback string) string {
	raw := strings.ToLower(strings.TrimSpace(preferred))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(fallback))
	}
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "item"
	}
	return res
}

// syncBindingToLocalEnvironment mirrors legacy workspace_bindings updates onto the workspace's `local` environment
// so both legacy API/tests and the multi-environment workbench remain 100% unified.
func (s *Store) syncBindingToLocalEnvironment(b WorkspaceBinding) {
	if strings.TrimSpace(b.WorkspaceID) == "" || strings.TrimSpace(b.ResourceID) == "" {
		return
	}
	rawEnvs, err := s.listRawEnvironments(b.WorkspaceID)
	if err != nil || len(rawEnvs) == 0 {
		return
	}
	targetEnv := rawEnvs[0]
	for _, e := range rawEnvs {
		if e.Slug == "local" {
			targetEnv = e
			break
		}
	}
	slotKind := "datastore"
	targetType := b.ResourceType
	cfg := MountConfig{LogPaths: b.LogPaths, Containers: b.Containers}
	slotKey := ""
	switch b.ResourceType {
	case "database":
		var kind, alias string
		_ = s.db.QueryRow(`SELECT kind, alias FROM databases WHERE id = ?`, b.ResourceID).Scan(&kind, &alias)
		if strings.EqualFold(kind, "redis") {
			targetType = "redis"
			cfg.KeyPrefix = b.KeyPrefix
			if b.IsDefault {
				slotKey = "primary-redis"
			} else {
				slotKey = "redis:" + sanitizeSlotToken(alias, b.ResourceID)
			}
		} else {
			targetType = "database"
			cfg.SchemaOverride = b.DefaultSchema
			if b.IsDefault {
				slotKey = "primary-db"
			} else {
				slotKey = "db:" + sanitizeSlotToken(alias, b.ResourceID)
			}
		}
	case "search":
		var alias string
		_ = s.db.QueryRow(`SELECT alias FROM search_engines WHERE id = ?`, b.ResourceID).Scan(&alias)
		targetType = "search"
		cfg.IndexOverride = b.DefaultSchema
		if b.IsDefault {
			slotKey = "primary-search"
		} else {
			slotKey = "search:" + sanitizeSlotToken(alias, b.ResourceID)
		}
	case "ssh":
		var alias string
		_ = s.db.QueryRow(`SELECT alias FROM ssh_hosts WHERE id = ?`, b.ResourceID).Scan(&alias)
		slotKind = "workload"
		targetType = "ssh"
		if b.IsDefault {
			slotKey = "primary-ssh"
		} else {
			slotKey = "ssh:" + sanitizeSlotToken(alias, b.ResourceID)
		}
	default:
		return
	}
	_, _ = s.UpsertEnvironmentMount(EnvironmentMount{
		EnvID:      targetEnv.ID,
		SlotKind:   slotKind,
		SlotKey:    slotKey,
		TargetType: targetType,
		TargetID:   b.ResourceID,
		IsDefault:  b.IsDefault,
		Config:     cfg,
		Enabled:    true,
		Note:       b.Note,
	})
}

func (s *Store) listRawEnvironments(workspaceID string) ([]Environment, error) {
	rows, err := s.rDB().Query(`
		SELECT id, workspace_id, slug, name, base_env_id, policy_profile_id, policy_override_json, is_active, sort_order, note, created_at, read_only_locked, verify_cmd, health_url, is_branch
		FROM environments
		WHERE workspace_id = ?
		ORDER BY sort_order ASC, created_at ASC
	`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Environment, 0, 4)
	for rows.Next() {
		e, err := scanEnvironment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetEnvironment(envID string) (*Environment, error) {
	row := s.rDB().QueryRow(`
		SELECT id, workspace_id, slug, name, base_env_id, policy_profile_id, policy_override_json, is_active, sort_order, note, created_at, read_only_locked, verify_cmd, health_url, is_branch
		FROM environments
		WHERE id = ?
	`, strings.TrimSpace(envID))
	e, err := scanEnvironment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func scanEnvironment(r rowScanner) (Environment, error) {
	var e Environment
	var overrideJSON string
	var active, roLocked, isBranch int
	if err := r.Scan(
		&e.ID, &e.WorkspaceID, &e.Slug, &e.Name, &e.BaseEnvID, &e.PolicyProfileID,
		&overrideJSON, &active, &e.SortOrder, &e.Note, &e.CreatedAt,
		&roLocked, &e.VerifyCmd, &e.HealthURL, &isBranch,
	); err != nil {
		return Environment{}, err
	}
	e.IsActive = active != 0
	e.ReadOnlyLocked = roLocked != 0
	e.IsBranch = isBranch != 0
	_ = json.Unmarshal([]byte(overrideJSON), &e.PolicyOverride)
	e.PolicyOverride = e.PolicyOverride.Normalized()
	if e.PolicyProfileID == "" {
		e.PolicyProfileID = "pol_free_dev"
	}
	return e, nil
}

func (s *Store) listRawMountsByEnvIDs(envIDs []string) (map[string][]EnvironmentMount, error) {
	out := make(map[string][]EnvironmentMount, len(envIDs))
	if len(envIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(envIDs))
	args := make([]any, len(envIDs))
	for i, id := range envIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	q := fmt.Sprintf(`
		SELECT id, env_id, slot_kind, slot_key, target_type, target_id, is_default,
		       config_json, policy_override_json, enabled, note, created_at
		FROM environment_mounts
		WHERE env_id IN (%s)
		ORDER BY is_default DESC, created_at ASC
	`, strings.Join(placeholders, ","))
	rows, err := s.rDB().Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanEnvironmentMount(rows)
		if err != nil {
			return nil, err
		}
		out[m.EnvID] = append(out[m.EnvID], m)
	}
	return out, rows.Err()
}

func (s *Store) GetEnvironmentMount(mountID string) (*EnvironmentMount, error) {
	row := s.rDB().QueryRow(`
		SELECT id, env_id, slot_kind, slot_key, target_type, target_id, is_default,
		       config_json, policy_override_json, enabled, note, created_at
		FROM environment_mounts
		WHERE id = ?
	`, strings.TrimSpace(mountID))
	m, err := scanEnvironmentMount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func scanEnvironmentMount(r rowScanner) (EnvironmentMount, error) {
	var m EnvironmentMount
	var isDef, enabled int
	var cfgJSON, polJSON string
	if err := r.Scan(
		&m.ID, &m.EnvID, &m.SlotKind, &m.SlotKey, &m.TargetType, &m.TargetID, &isDef,
		&cfgJSON, &polJSON, &enabled, &m.Note, &m.CreatedAt,
	); err != nil {
		return EnvironmentMount{}, err
	}
	m.IsDefault = isDef != 0
	m.Enabled = enabled != 0
	_ = json.Unmarshal([]byte(cfgJSON), &m.Config)
	_ = json.Unmarshal([]byte(polJSON), &m.PolicyOverride)
	m.PolicyOverride = m.PolicyOverride.Normalized()
	if m.Config.LogPaths == nil {
		m.Config.LogPaths = []string{}
	}
	if m.Config.Containers == nil {
		m.Config.Containers = []string{}
	}
	return m, nil
}

type assetCatalogLookup struct {
	workspaces map[string]Workspace
	dbs        map[string]DatabaseConfig
	ssh        map[string]SSHHost
	search     map[string]SearchEngine
	services   map[string]ProjectService
	toolchains map[string]ToolchainRecord
	profiles   map[string]PolicyProfile
}

func (s *Store) loadAssetCatalogLookup(workspaceID string) assetCatalogLookup {
	cat := assetCatalogLookup{
		workspaces: map[string]Workspace{},
		dbs:        map[string]DatabaseConfig{},
		ssh:        map[string]SSHHost{},
		search:     map[string]SearchEngine{},
		services:   map[string]ProjectService{},
		toolchains: map[string]ToolchainRecord{},
		profiles:   map[string]PolicyProfile{},
	}
	if dbs, err := s.ListAllDatabases(); err == nil {
		for _, d := range dbs {
			cat.dbs[d.ID] = d
		}
	}
	if hosts, err := s.ListAllSSHHosts(); err == nil {
		for _, h := range hosts {
			cat.ssh[h.ID] = h
		}
	}
	if ses, err := s.ListSearchEngines(); err == nil {
		for _, se := range ses {
			cat.search[se.ID] = se
		}
	}
	if wss, err := s.ListWorkspaces(); err == nil {
		for _, w := range wss {
			cat.workspaces[w.ID] = w
			if workspaceID == "" {
				if svcs, sErr := s.ListProjectServices(w.ID); sErr == nil {
					for _, sv := range svcs {
						cat.services[sv.ID] = sv
					}
				}
			}
		}
	}
	if workspaceID != "" {
		if svcs, err := s.ListProjectServices(workspaceID); err == nil {
			for _, sv := range svcs {
				cat.services[sv.ID] = sv
			}
		}
	}
	if tcs, err := s.ListToolchains(); err == nil {
		for _, tc := range tcs {
			cat.toolchains[tc.ID] = tc
		}
	}
	if profs, err := s.ListPolicyProfiles(); err == nil {
		for _, p := range profs {
			cat.profiles[p.ID] = p
		}
	}
	return cat
}

// ListResolvedEnvironments returns all environments in a workspace with inheritance and effective policies materialized.
func (s *Store) ListResolvedEnvironments(workspaceID string) ([]ResolvedEnvironment, error) {
	if _, err := s.EnsureWorkspaceDefaultEnvironment(workspaceID); err != nil {
		return nil, err
	}
	rawEnvs, err := s.listRawEnvironments(workspaceID)
	if err != nil {
		return nil, err
	}
	envIDs := make([]string, len(rawEnvs))
	envByID := make(map[string]Environment, len(rawEnvs))
	for i, e := range rawEnvs {
		envIDs[i] = e.ID
		envByID[e.ID] = e
	}
	mountsByEnv, err := s.listRawMountsByEnvIDs(envIDs)
	if err != nil {
		return nil, err
	}
	cat := s.loadAssetCatalogLookup(workspaceID)

	out := make([]ResolvedEnvironment, 0, len(rawEnvs))
	for _, e := range rawEnvs {
		out = append(out, materializeResolvedEnvironment(e, envByID, mountsByEnv, cat))
	}
	return out, nil
}

// ResolveWorkspaceEnvironment resolves a specific environment by slug or ID (or the active environment when empty).
func (s *Store) ResolveWorkspaceEnvironment(workspaceID, slugOrID string) (*ResolvedEnvironment, error) {
	all, err := s.ListResolvedEnvironments(workspaceID)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, errors.New("no environment configured for workspace")
	}
	query := strings.TrimSpace(slugOrID)
	if query == "" {
		for i := range all {
			if all[i].IsActive {
				return &all[i], nil
			}
		}
		return &all[0], nil
	}
	for i := range all {
		if all[i].ID == query || strings.EqualFold(all[i].Slug, query) {
			return &all[i], nil
		}
	}
	// Graceful compatibility: if a legacy ProjectService specifies env_name="dev" and no "dev" slug exists,
	// route to the active environment if its mounted env_group targets "dev", or fallback to "local".
	if strings.EqualFold(query, "dev") {
		for i := range all {
			if all[i].IsActive {
				return &all[i], nil
			}
		}
		for i := range all {
			if all[i].Slug == "local" {
				return &all[i], nil
			}
		}
	}
	return nil, fmt.Errorf("environment %q not found in workspace", query)
}

func materializeResolvedEnvironment(
	target Environment,
	envByID map[string]Environment,
	mountsByEnv map[string][]EnvironmentMount,
	cat assetCatalogLookup,
) ResolvedEnvironment {
	// 1. Build cycle-safe inheritance chain (root ancestor -> ... -> target)
	chain := []Environment{target}
	visited := map[string]bool{target.ID: true}
	cur := target
	for depth := 0; depth < 8 && cur.BaseEnvID != ""; depth++ {
		if visited[cur.BaseEnvID] {
			break
		}
		parent, ok := envByID[cur.BaseEnvID]
		if !ok {
			break
		}
		visited[parent.ID] = true
		chain = append([]Environment{parent}, chain...)
		cur = parent
	}

	// 2. Resolve PolicyProfile and EffectivePolicy
	prof, ok := cat.profiles[target.PolicyProfileID]
	if !ok {
		prof = fallbackFreeDevProfile()
	}
	effPolicy := policy.ApplyGuardrailOverride(prof.Spec, target.PolicyOverride)
	if target.ReadOnlyLocked {
		effPolicy = policy.IntersectGuardrails(effPolicy, readOnlyProtectionSpec())
	} else {
		effPolicy = policy.IntersectGuardrails(effPolicy)
	}

	// 3. Fold mounts from root ancestor down to target by (slot_kind, slot_key)
	type slotEntry struct {
		mount      EnvironmentMount
		fromEnv    Environment
		overridden bool
		parentSlug string
	}
	slotOrder := make([]string, 0, 12)
	slotMap := make(map[string]slotEntry, 12)

	for idx, layerEnv := range chain {
		isOwn := idx == len(chain)-1
		for _, m := range mountsByEnv[layerEnv.ID] {
			compositeKey := m.SlotKind + ":" + m.SlotKey
			prev, exists := slotMap[compositeKey]
			entry := slotEntry{
				mount:   m,
				fromEnv: layerEnv,
			}
			if exists {
				if isOwn && prev.fromEnv.ID != target.ID {
					entry.overridden = true
					entry.parentSlug = prev.fromEnv.Slug
				}
			} else {
				slotOrder = append(slotOrder, compositeKey)
			}
			slotMap[compositeKey] = entry
		}
	}

	resolvedMounts := make([]EnvironmentMount, 0, len(slotOrder))
	ownCount := 0
	inheritedCount := 0
	for _, ck := range slotOrder {
		ent := slotMap[ck]
		m := ent.mount
		if ent.fromEnv.ID != target.ID {
			m.Inherited = true
			m.InheritedFromEnvID = ent.fromEnv.ID
			m.InheritedFromSlug = ent.fromEnv.Slug
			m.InheritedFromName = ent.fromEnv.Name
			inheritedCount++
		} else {
			m.Inherited = false
			m.OverridesParent = ent.overridden
			m.ParentEnvSlug = ent.parentSlug
			ownCount++
		}
		enrichMountTargetAndPolicy(&m, effPolicy, cat)
		resolvedMounts = append(resolvedMounts, m)
	}

	sort.SliceStable(resolvedMounts, func(i, j int) bool {
		if slotKindRank(resolvedMounts[i].SlotKind) != slotKindRank(resolvedMounts[j].SlotKind) {
			return slotKindRank(resolvedMounts[i].SlotKind) < slotKindRank(resolvedMounts[j].SlotKind)
		}
		if resolvedMounts[i].IsDefault != resolvedMounts[j].IsDefault {
			return resolvedMounts[i].IsDefault
		}
		return resolvedMounts[i].SlotKey < resolvedMounts[j].SlotKey
	})

	chainSlugs := make([]string, 0, len(chain))
	for _, ce := range chain {
		chainSlugs = append(chainSlugs, ce.Slug)
	}

	res := ResolvedEnvironment{
		Environment:      target,
		InheritanceChain: chainSlugs,
		PolicyProfile:    prof,
		EffectivePolicy:  effPolicy,
		GuardrailSummary: policy.SummarizeGuardrail(effPolicy),
		Mounts:           resolvedMounts,
		OwnMountCount:    ownCount,
		InheritedCount:   inheritedCount,
	}
	if target.BaseEnvID != "" {
		if parent, ok := envByID[target.BaseEnvID]; ok {
			res.BaseEnvSlug = parent.Slug
			res.BaseEnvName = parent.Name
		}
	}
	return res
}

func slotKindRank(k string) int {
	switch k {
	case "code_repo":
		return 0
	case "datastore":
		return 1
	case "workload":
		return 2
	case "toolchain":
		return 3
	case "env_group":
		return 4
	default:
		return 5
	}
}

func enrichMountTargetAndPolicy(m *EnvironmentMount, envPolicy policy.GuardrailSpec, cat assetCatalogLookup) {
	intrinsic := policy.GuardrailSpec{}
	switch m.TargetType {
	case "database", "redis":
		if d, ok := cat.dbs[m.TargetID]; ok {
			m.TargetAlias = d.Alias
			m.TargetKind = d.Kind
			if d.Kind == "sqlite" {
				m.TargetEndpoint = d.DBName
			} else {
				m.TargetEndpoint = fmt.Sprintf("%s:%d", d.Host, d.Port)
				if d.DBName != "" {
					m.TargetEndpoint += "/" + d.DBName
				}
			}
			m.TargetWritable = !d.ReadOnly
			intrinsic = policy.GuardrailFromDBCapabilities(d.ReadOnly, d.TimeoutMs, d.MaxRows)
		} else {
			m.TargetMissing = true
		}
	case "search":
		if se, ok := cat.search[m.TargetID]; ok {
			m.TargetAlias = se.Alias
			m.TargetKind = se.Kind
			m.TargetEndpoint = se.Endpoint
			m.TargetWritable = false
			intrinsic = policy.GuardrailSpec{
				DataMutate:      policy.GateDeny,
				QueryTimeoutMs:  se.TimeoutMs,
				MaxRows:         se.MaxRows,
				ForceReadOnlyTx: policy.BoolPtr(true),
			}
		} else {
			m.TargetMissing = true
		}
	case "ssh":
		if h, ok := cat.ssh[m.TargetID]; ok {
			m.TargetAlias = h.Alias
			m.TargetKind = "ssh"
			m.TargetEndpoint = fmt.Sprintf("%s@%s:%d", h.Username, h.Host, h.Port)
			m.TargetWritable = !h.ReadOnly
			intrinsic = policy.GuardrailFromSSHCapabilities(h.ReadOnly, true)
		} else {
			m.TargetMissing = true
		}
	case "local_service":
		if sv, ok := cat.services[m.TargetID]; ok {
			m.TargetAlias = sv.Name
			m.TargetKind = "local_service"
			m.TargetEndpoint = sv.Command
			if sv.Port > 0 {
				m.TargetEndpoint = fmt.Sprintf(":%d · %s", sv.Port, sv.Command)
			}
			m.TargetWritable = true
		} else {
			m.TargetMissing = true
		}
	case "toolchain":
		if tc, ok := cat.toolchains[m.TargetID]; ok {
			m.TargetAlias = tc.Alias
			m.TargetKind = tc.Kind
			m.TargetEndpoint = tc.BinDir
			m.TargetWritable = false
		} else {
			m.TargetMissing = true
		}
	case "workspace":
		if ws, ok := cat.workspaces[m.TargetID]; ok {
			m.TargetAlias = ws.Name
			m.TargetKind = ws.VCSKind
			if m.TargetKind == "" {
				m.TargetKind = "git"
			}
			m.TargetEndpoint = ws.Path
			m.TargetWritable = envPolicy.DataMutate.Normalize() != policy.GateDeny || !envPolicy.IsForceReadOnlyTx()
		} else {
			m.TargetMissing = true
		}
	case "env_vault":
		m.TargetAlias = ".env:" + m.TargetID
		m.TargetKind = "env_vault"
		m.TargetEndpoint = m.TargetID
		m.TargetWritable = false
	}

	m.EffectiveGuardrail = policy.IntersectGuardrails(intrinsic, envPolicy, m.PolicyOverride)
	m.GuardrailSummary = policy.SummarizeGuardrail(m.EffectiveGuardrail)
	computeMountAccessSummary(m, cat)
}

func fallbackFreeDevProfile() PolicyProfile {
	presets := policy.DefaultPolicyPresets()
	p := presets[0]
	return PolicyProfile{
		ID:          p.ID,
		Name:        p.Name,
		Description: p.Description,
		IsBuiltin:   true,
		Spec:        p.Spec,
		UIMeta:      p.UIMeta,
	}
}

// --- Environment Create / Update / Activate / Delete / Mounts / Clone / Compare ---

func (s *Store) CreateEnvironment(e Environment) (*ResolvedEnvironment, error) {
	e.WorkspaceID = strings.TrimSpace(e.WorkspaceID)
	if e.WorkspaceID != "" {
		if _, err := s.EnsureWorkspaceDefaultEnvironment(e.WorkspaceID); err != nil {
			return nil, err
		}
	}
	slug, err := NormalizeEnvSlug(e.Slug)
	if err != nil {
		return nil, err
	}
	e.Slug = slug
	e.Name = strings.TrimSpace(e.Name)
	if e.Name == "" {
		e.Name = e.Slug
	}
	if e.PolicyProfileID == "" {
		e.PolicyProfileID = "pol_free_dev"
	}
	if e.BaseEnvID != "" {
		base, bErr := s.GetEnvironment(e.BaseEnvID)
		if bErr != nil || base == nil {
			return nil, errors.New("base_env_id not found")
		}
		if e.WorkspaceID != "" && base.WorkspaceID != "" && base.WorkspaceID != e.WorkspaceID {
			return nil, errors.New("base_env_id must belong to the same workspace")
		}
	}
	e.ID = newID("env")
	e.CreatedAt = nowISO()
	e.PolicyOverride = e.PolicyOverride.Normalized()
	ovB, _ := json.Marshal(e.PolicyOverride)

	existing, _ := s.listRawEnvironments(e.WorkspaceID)
	e.SortOrder = len(existing)

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if e.IsActive {
		if _, err := tx.Exec(`UPDATE environments SET is_active = 0 WHERE workspace_id = ?`, e.WorkspaceID); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(`
		INSERT INTO environments(id, workspace_id, slug, name, base_env_id, policy_profile_id, policy_override_json, is_active, sort_order, note, created_at, read_only_locked, verify_cmd, health_url, is_branch)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, e.ID, e.WorkspaceID, e.Slug, e.Name, e.BaseEnvID, e.PolicyProfileID, string(ovB), boolToInt(e.IsActive), e.SortOrder, e.Note, e.CreatedAt, boolToInt(e.ReadOnlyLocked), strings.TrimSpace(e.VerifyCmd), strings.TrimSpace(e.HealthURL), boolToInt(e.IsBranch)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if e.WorkspaceID == "" {
		return s.ResolveGlobalEnvironment(e.ID, "")
	}
	return s.ResolveWorkspaceEnvironment(e.WorkspaceID, e.ID)
}

func (s *Store) UpdateEnvironment(e Environment) (*ResolvedEnvironment, error) {
	cur, err := s.GetEnvironment(e.ID)
	if err != nil || cur == nil {
		return nil, errors.New("environment not found")
	}
	slug, err := NormalizeEnvSlug(e.Slug)
	if err != nil {
		return nil, err
	}
	if e.BaseEnvID != "" {
		if e.BaseEnvID == cur.ID {
			return nil, errors.New("environment cannot inherit from itself")
		}
		// Prevent inheritance cycles
		if err := s.validateNoInheritanceCycle(cur.WorkspaceID, cur.ID, e.BaseEnvID); err != nil {
			return nil, err
		}
	}
	name := strings.TrimSpace(e.Name)
	if name == "" {
		name = slug
	}
	profID := strings.TrimSpace(e.PolicyProfileID)
	if profID == "" {
		profID = cur.PolicyProfileID
	}
	ov := e.PolicyOverride.Normalized()
	ovB, _ := json.Marshal(ov)

	verifyCmd := strings.TrimSpace(e.VerifyCmd)
	if verifyCmd == "" && cur.VerifyCmd != "" && e.VerifyCmd == "" {
		verifyCmd = strings.TrimSpace(e.VerifyCmd)
	}
	healthURL := strings.TrimSpace(e.HealthURL)
	if _, err := s.db.Exec(`
		UPDATE environments
		SET slug = ?, name = ?, base_env_id = ?, policy_profile_id = ?, policy_override_json = ?, note = ?,
		    read_only_locked = ?, verify_cmd = ?, health_url = ?
		WHERE id = ?
	`, slug, name, e.BaseEnvID, profID, string(ovB), e.Note, boolToInt(e.ReadOnlyLocked), verifyCmd, healthURL, cur.ID); err != nil {
		return nil, err
	}
	if cur.WorkspaceID == "" {
		return s.ResolveGlobalEnvironment(cur.ID, "")
	}
	if cur.WorkspaceID == "" {
		return s.ResolveGlobalEnvironment(cur.ID, "")
	}
	return s.ResolveWorkspaceEnvironment(cur.WorkspaceID, cur.ID)
}

func (s *Store) validateNoInheritanceCycle(workspaceID, envID, candidateParentID string) error {
	rawEnvs, err := s.listRawEnvironments(workspaceID)
	if err != nil {
		return err
	}
	byID := make(map[string]Environment, len(rawEnvs))
	for _, item := range rawEnvs {
		byID[item.ID] = item
	}
	parent, ok := byID[candidateParentID]
	if !ok {
		return errors.New("base environment not found in workspace")
	}
	cur := parent
	for depth := 0; depth < 12; depth++ {
		if cur.ID == envID {
			return errors.New("inheritance cycle detected")
		}
		if cur.BaseEnvID == "" {
			return nil
		}
		next, exists := byID[cur.BaseEnvID]
		if !exists {
			return nil
		}
		cur = next
	}
	return errors.New("inheritance depth exceeds maximum limit (8)")
}

func (s *Store) ActivateEnvironment(envID string) (*ResolvedEnvironment, error) {
	cur, err := s.GetEnvironment(envID)
	if err != nil || cur == nil {
		return nil, errors.New("environment not found")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE environments SET is_active = 0 WHERE workspace_id = ?`, cur.WorkspaceID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE environments SET is_active = 1 WHERE id = ?`, cur.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if cur.WorkspaceID == "" {
		return s.ResolveGlobalEnvironment(cur.ID, "")
	}
	return s.ResolveWorkspaceEnvironment(cur.WorkspaceID, cur.ID)
}

func (s *Store) DeleteEnvironment(envID string) error {
	cur, err := s.GetEnvironment(envID)
	if err != nil || cur == nil {
		return nil
	}
	rawEnvs, err := s.listRawEnvironments(cur.WorkspaceID)
	if err != nil {
		return err
	}
	if len(rawEnvs) <= 1 {
		return errors.New("每个项目至少需保留一个环境")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Detach children inheriting from this environment to point to cur.BaseEnvID
	_, _ = tx.Exec(`UPDATE environments SET base_env_id = ? WHERE workspace_id = ? AND base_env_id = ?`, cur.BaseEnvID, cur.WorkspaceID, cur.ID)
	_, _ = tx.Exec(`DELETE FROM environment_mounts WHERE env_id = ?`, cur.ID)
	if _, err := tx.Exec(`DELETE FROM environments WHERE id = ?`, cur.ID); err != nil {
		return err
	}
	if cur.IsActive {
		for _, other := range rawEnvs {
			if other.ID != cur.ID {
				_, _ = tx.Exec(`UPDATE environments SET is_active = 1 WHERE id = ?`, other.ID)
				break
			}
		}
	}
	return tx.Commit()
}

// UpsertEnvironmentMount creates or updates an explicit mount on `m.EnvID` (overriding any inherited parent slot with the same slot_kind + slot_key).
func (s *Store) UpsertEnvironmentMount(m EnvironmentMount) (*ResolvedEnvironment, error) {
	env, err := s.GetEnvironment(m.EnvID)
	if err != nil || env == nil {
		return nil, errors.New("target environment not found")
	}
	m.SlotKind = strings.ToLower(strings.TrimSpace(m.SlotKind))
	m.TargetType = strings.ToLower(strings.TrimSpace(m.TargetType))
	m.TargetID = strings.TrimSpace(m.TargetID)
	if m.SlotKind == "" || m.TargetType == "" || m.TargetID == "" {
		return nil, errors.New("slot_kind, target_type, and target_id are required")
	}
	switch m.SlotKind {
	case "code_repo", "datastore", "workload", "toolchain", "env_group":
	default:
		return nil, fmt.Errorf("unsupported slot_kind %q", m.SlotKind)
	}
	m.SlotKey = strings.TrimSpace(m.SlotKey)
	if m.SlotKey == "" {
		m.SlotKey = defaultSlotKeyForMount(m)
	}
	if m.Config.LogPaths == nil {
		m.Config.LogPaths = []string{}
	}
	if m.Config.Containers == nil {
		m.Config.Containers = []string{}
	}
	m.PolicyOverride = m.PolicyOverride.Normalized()
	cfgB, _ := json.Marshal(m.Config)
	polB, _ := json.Marshal(m.PolicyOverride)
	now := nowISO()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if m.IsDefault {
		// Clear is_default on sibling mounts of the same target_type in this environment
		_, _ = tx.Exec(`UPDATE environment_mounts SET is_default = 0 WHERE env_id = ? AND target_type = ?`, env.ID, m.TargetType)
	}

	var existingID string
	if m.ID != "" {
		_ = tx.QueryRow(`SELECT id FROM environment_mounts WHERE id = ? AND env_id = ?`, m.ID, env.ID).Scan(&existingID)
	}
	if existingID == "" {
		_ = tx.QueryRow(`SELECT id FROM environment_mounts WHERE env_id = ? AND slot_kind = ? AND slot_key = ?`, env.ID, m.SlotKind, m.SlotKey).Scan(&existingID)
	}

	enabledInt := 1
	if !m.Enabled && m.ID != "" {
		enabledInt = 0
	}
	if existingID != "" {
		if _, err := tx.Exec(`
			UPDATE environment_mounts
			SET slot_kind = ?, slot_key = ?, target_type = ?, target_id = ?, is_default = ?,
			    config_json = ?, policy_override_json = ?, enabled = ?, note = ?
			WHERE id = ?
		`, m.SlotKind, m.SlotKey, m.TargetType, m.TargetID, boolToInt(m.IsDefault), string(cfgB), string(polB), enabledInt, m.Note, existingID); err != nil {
			return nil, err
		}
	} else {
		id := newID("mnt")
		if _, err := tx.Exec(`
			INSERT INTO environment_mounts(id, env_id, slot_kind, slot_key, target_type, target_id, is_default, config_json, policy_override_json, enabled, note, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
		`, id, env.ID, m.SlotKind, m.SlotKey, m.TargetType, m.TargetID, boolToInt(m.IsDefault), string(cfgB), string(polB), m.Note, now); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if env.WorkspaceID == "" {
		return s.ResolveGlobalEnvironment(env.ID, "")
	}
	return s.ResolveWorkspaceEnvironment(env.WorkspaceID, env.ID)
}

func defaultSlotKeyForMount(m EnvironmentMount) string {
	if m.IsDefault {
		switch m.TargetType {
		case "database":
			return "primary-db"
		case "redis":
			return "primary-redis"
		case "search":
			return "primary-search"
		case "ssh":
			return "primary-ssh"
		case "workspace":
			return "primary-repo"
		case "env_vault":
			return "primary-env"
		}
	}
	return m.TargetType + ":" + sanitizeSlotToken(m.TargetID, "item")
}

// DeleteEnvironmentMount deletes an explicit mount row. If the environment inherits from a parent environment
// that defines the same (slot_kind, slot_key), deleting the child row automatically restores inheritance.
func (s *Store) DeleteEnvironmentMount(mountID string) (*ResolvedEnvironment, error) {
	mnt, err := s.GetEnvironmentMount(mountID)
	if err != nil || mnt == nil {
		return nil, errors.New("mount not found")
	}
	env, err := s.GetEnvironment(mnt.EnvID)
	if err != nil || env == nil {
		return nil, errors.New("environment not found")
	}
	if _, err := s.db.Exec(`DELETE FROM environment_mounts WHERE id = ?`, mnt.ID); err != nil {
		return nil, err
	}
	if env.WorkspaceID == "" {
		return s.ResolveGlobalEnvironment(env.ID, "")
	}
	return s.ResolveWorkspaceEnvironment(env.WorkspaceID, env.ID)
}

// CloneEnvironment performs an atomic 1-click clone of an environment in either "snapshot" or "inherit" mode,
// optionally duplicating encrypted .env variables directly in SQLite without decrypting secrets.
func (s *Store) CloneEnvironment(workspaceID, sourceEnvID string, params CloneEnvironmentParams) (*ResolvedEnvironment, error) {
	var srcResolved *ResolvedEnvironment
	var err error
	if strings.TrimSpace(workspaceID) == "" {
		srcResolved, err = s.ResolveGlobalEnvironment(sourceEnvID, "")
	} else {
		srcResolved, err = s.ResolveWorkspaceEnvironment(workspaceID, sourceEnvID)
	}
	if err != nil || srcResolved == nil {
		return nil, errors.New("source environment not found")
	}
	slug, err := NormalizeEnvSlug(params.Slug)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		name = slug
	}
	mode := strings.ToLower(strings.TrimSpace(params.Mode))
	if mode != "inherit" {
		mode = "snapshot"
	}
	profID := strings.TrimSpace(params.PolicyProfileID)
	var policyOverride policy.GuardrailSpec
	if profID == "" {
		profID = srcResolved.PolicyProfileID
		policyOverride = srcResolved.PolicyOverride
	}
	ovB, _ := json.Marshal(policyOverride)

	existing, _ := s.listRawEnvironments(workspaceID)
	sortOrder := len(existing)
	now := nowISO()
	newEnvID := newID("env")
	baseEnvID := ""
	if mode == "inherit" {
		baseEnvID = srcResolved.ID
	}

	// Determine source env_vault namespace if CopyEnvVars is requested
	sourceEnvGroup := srcResolved.Slug
	sourceEnvSlotKey := "primary-env"
	for _, m := range srcResolved.Mounts {
		if m.SlotKind == "env_group" && m.TargetType == "env_vault" && m.TargetID != "" {
			sourceEnvGroup = m.TargetID
			sourceEnvSlotKey = m.SlotKey
			break
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if params.Activate {
		if _, err := tx.Exec(`UPDATE environments SET is_active = 0 WHERE workspace_id = ?`, workspaceID); err != nil {
			return nil, err
		}
	}

	note := strings.TrimSpace(params.Note)
	if note == "" {
		note = fmt.Sprintf("克隆自 %s (%s)", srcResolved.Name, mode)
	}
	if _, err := tx.Exec(`
		INSERT INTO environments(id, workspace_id, slug, name, base_env_id, policy_profile_id, policy_override_json, is_active, sort_order, note, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, newEnvID, workspaceID, slug, name, baseEnvID, profID, string(ovB), boolToInt(params.Activate), sortOrder, note, now); err != nil {
		return nil, err
	}

	// Copy encrypted env_vars ciphertexts directly inside SQLite if requested
	if params.CopyEnvVars && sourceEnvGroup != "" && !strings.EqualFold(sourceEnvGroup, slug) {
		type rawEnvCipher struct {
			varKey   string
			isSecret int
			valEnc   string
			note     string
		}
		var ciphers []rawEnvCipher
		rows, qErr := tx.Query(`SELECT var_key, is_secret, value_enc, note FROM env_vars WHERE workspace_id = ? AND env_name = ?`, workspaceID, sourceEnvGroup)
		if qErr == nil {
			for rows.Next() {
				var c rawEnvCipher
				if rows.Scan(&c.varKey, &c.isSecret, &c.valEnc, &c.note) == nil {
					ciphers = append(ciphers, c)
				}
			}
			_ = rows.Close()
		}
		for _, c := range ciphers {
			_, _ = tx.Exec(`
				INSERT OR IGNORE INTO env_vars(id, workspace_id, env_name, var_key, is_secret, value_enc, note, updated_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?)
			`, newID("envv"), workspaceID, slug, c.varKey, c.isSecret, c.valEnc, c.note, now)
		}
	}

	if mode == "snapshot" {
		for _, m := range srcResolved.Mounts {
			targetID := m.TargetID
			if params.CopyEnvVars && m.SlotKind == "env_group" && m.TargetType == "env_vault" && m.SlotKey == sourceEnvSlotKey {
				targetID = slug
			}
			cfgB, _ := json.Marshal(m.Config)
			mPolB, _ := json.Marshal(m.PolicyOverride)
			if _, err := tx.Exec(`
				INSERT INTO environment_mounts(id, env_id, slot_kind, slot_key, target_type, target_id, is_default, config_json, policy_override_json, enabled, note, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, newID("mnt"), newEnvID, m.SlotKind, m.SlotKey, m.TargetType, targetID, boolToInt(m.IsDefault), string(cfgB), string(mPolB), boolToInt(m.Enabled), m.Note, now); err != nil {
				return nil, err
			}
		}
	} else if params.CopyEnvVars {
		// In inherit mode, keep all parent mounts inherited except bind the newly cloned env_vault namespace
		if _, err := tx.Exec(`
			INSERT INTO environment_mounts(id, env_id, slot_kind, slot_key, target_type, target_id, is_default, config_json, policy_override_json, enabled, note, created_at)
			VALUES(?, ?, 'env_group', ?, 'env_vault', ?, 1, '{}', '{}', 1, '独立环境密钥组', ?)
		`, newID("mnt"), newEnvID, sourceEnvSlotKey, slug, now); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(workspaceID) == "" {
		return s.ResolveGlobalEnvironment(newEnvID, "")
	}
	return s.ResolveWorkspaceEnvironment(workspaceID, newEnvID)
}

// CompareEnvironments computes a read-only structural diff of guardrails, mounted assets, and .env variable keys (zero secrets).
func (s *Store) CompareEnvironments(workspaceID, envASlug, envBSlug string) (*EnvironmentComparison, error) {
	envA, err := s.ResolveWorkspaceEnvironment(workspaceID, envASlug)
	if err != nil {
		return nil, err
	}
	envB, err := s.ResolveWorkspaceEnvironment(workspaceID, envBSlug)
	if err != nil {
		return nil, err
	}

	polDiffs := diffGuardrailSpecs(envA.EffectivePolicy, envB.EffectivePolicy)

	// Diff mounts by composite (slot_kind, slot_key)
	mapA := make(map[string]EnvironmentMount, len(envA.Mounts))
	mapB := make(map[string]EnvironmentMount, len(envB.Mounts))
	keySet := make(map[string]struct{})
	for _, m := range envA.Mounts {
		k := m.SlotKind + ":" + m.SlotKey
		mapA[k] = m
		keySet[k] = struct{}{}
	}
	for _, m := range envB.Mounts {
		k := m.SlotKind + ":" + m.SlotKey
		mapB[k] = m
		keySet[k] = struct{}{}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	mountDiffs := make([]MountDiffItem, 0, len(keys))
	for _, k := range keys {
		ma, okA := mapA[k]
		mb, okB := mapB[k]
		if okA && !okB {
			cpA := ma
			mountDiffs = append(mountDiffs, MountDiffItem{
				SlotKind: ma.SlotKind,
				SlotKey:  ma.SlotKey,
				Status:   "only_in_a",
				MountA:   &cpA,
			})
			continue
		}
		if !okA && okB {
			cpB := mb
			mountDiffs = append(mountDiffs, MountDiffItem{
				SlotKind: mb.SlotKind,
				SlotKey:  mb.SlotKey,
				Status:   "only_in_b",
				MountB:   &cpB,
			})
			continue
		}
		cpA, cpB := ma, mb
		diffs := compareTwoMounts(ma, mb)
		status := "identical"
		if len(diffs) > 0 {
			status = "changed"
		}
		mountDiffs = append(mountDiffs, MountDiffItem{
			SlotKind:    ma.SlotKind,
			SlotKey:     ma.SlotKey,
			Status:      status,
			Differences: diffs,
			MountA:      &cpA,
			MountB:      &cpB,
		})
	}

	// Diff .env variable keys (status & secret flags only — never plaintext values)
	envGroupA := primaryEnvVaultName(envA)
	envGroupB := primaryEnvVaultName(envB)
	varsA, _ := s.ListEnvVars(workspaceID, envGroupA, false)
	varsB, _ := s.ListEnvVars(workspaceID, envGroupB, false)

	vMapA := make(map[string]EnvVar, len(varsA))
	vMapB := make(map[string]EnvVar, len(varsB))
	vKeys := make(map[string]struct{})
	for _, v := range varsA {
		vMapA[v.VarKey] = v
		vKeys[v.VarKey] = struct{}{}
	}
	for _, v := range varsB {
		vMapB[v.VarKey] = v
		vKeys[v.VarKey] = struct{}{}
	}
	sortedVKeys := make([]string, 0, len(vKeys))
	for k := range vKeys {
		sortedVKeys = append(sortedVKeys, k)
	}
	sort.Strings(sortedVKeys)

	envKeyDiffs := make([]EnvVarKeyDiff, 0, len(sortedVKeys))
	for _, vk := range sortedVKeys {
		va, inA := vMapA[vk]
		vb, inB := vMapB[vk]
		status := "both_set"
		if inA && !inB {
			status = "only_in_a"
		} else if !inA && inB {
			status = "only_in_b"
		} else if !va.HasValue || !vb.HasValue {
			status = "missing_value"
		}
		envKeyDiffs = append(envKeyDiffs, EnvVarKeyDiff{
			Key:     vk,
			Status:  status,
			InA:     inA,
			InB:     inB,
			SecretA: va.IsSecret,
			SecretB: vb.IsSecret,
		})
	}

	return &EnvironmentComparison{
		EnvA: EnvironmentSummaryLite{
			ID:              envA.ID,
			Slug:            envA.Slug,
			Name:            envA.Name,
			BaseEnvSlug:     envA.BaseEnvSlug,
			PolicyName:      envA.PolicyProfile.Name,
			UIMeta:          envA.PolicyProfile.UIMeta,
			EffectivePolicy: envA.EffectivePolicy,
			MountCount:      len(envA.Mounts),
		},
		EnvB: EnvironmentSummaryLite{
			ID:              envB.ID,
			Slug:            envB.Slug,
			Name:            envB.Name,
			BaseEnvSlug:     envB.BaseEnvSlug,
			PolicyName:      envB.PolicyProfile.Name,
			UIMeta:          envB.PolicyProfile.UIMeta,
			EffectivePolicy: envB.EffectivePolicy,
			MountCount:      len(envB.Mounts),
		},
		PolicyDiffs: polDiffs,
		MountDiffs:  mountDiffs,
		EnvKeyDiffs: envKeyDiffs,
	}, nil
}

func primaryEnvVaultName(env *ResolvedEnvironment) string {
	for _, m := range env.Mounts {
		if m.SlotKind == "env_group" && m.TargetType == "env_vault" && m.Enabled && m.TargetID != "" {
			return m.TargetID
		}
	}
	return env.Slug
}

func diffGuardrailSpecs(a, b policy.GuardrailSpec) []PolicyDiffItem {
	var diffs []PolicyDiffItem
	addIfDiff := func(field, va, vb string) {
		if va != vb {
			diffs = append(diffs, PolicyDiffItem{Field: field, ValueA: va, ValueB: vb})
		}
	}
	addIfDiff("data_mutate", string(a.DataMutate), string(b.DataMutate))
	addIfDiff("process_lifecycle", string(a.ProcessLifecycle), string(b.ProcessLifecycle))
	addIfDiff("host_exec", string(a.HostExec), string(b.HostExec))
	addIfDiff("fs_write", string(a.FSWrite), string(b.FSWrite))
	addIfDiff("traffic_replay", string(a.TrafficReplay), string(b.TrafficReplay))
	addIfDiff("query_timeout_ms", fmt.Sprintf("%d", a.QueryTimeoutMs), fmt.Sprintf("%d", b.QueryTimeoutMs))
	addIfDiff("max_rows", fmt.Sprintf("%d", a.MaxRows), fmt.Sprintf("%d", b.MaxRows))
	addIfDiff("force_ro_tx", fmt.Sprintf("%v", a.IsForceReadOnlyTx()), fmt.Sprintf("%v", b.IsForceReadOnlyTx()))
	addIfDiff("log_tail_only", fmt.Sprintf("%v", a.IsLogTailOnly()), fmt.Sprintf("%v", b.IsLogTailOnly()))
	addIfDiff("log_max_lines", fmt.Sprintf("%d", a.LogMaxLines), fmt.Sprintf("%d", b.LogMaxLines))
	return diffs
}

func compareTwoMounts(a, b EnvironmentMount) []string {
	var diffs []string
	if a.TargetType != b.TargetType || a.TargetID != b.TargetID {
		diffs = append(diffs, fmt.Sprintf("target: %s(%s) -> %s(%s)", a.TargetAlias, a.TargetType, b.TargetAlias, b.TargetType))
	}
	cfgA, _ := json.Marshal(a.Config)
	cfgB, _ := json.Marshal(b.Config)
	if string(cfgA) != string(cfgB) {
		diffs = append(diffs, fmt.Sprintf("config: %s -> %s", string(cfgA), string(cfgB)))
	}
	if a.EffectiveGuardrail.DataMutate != b.EffectiveGuardrail.DataMutate {
		diffs = append(diffs, fmt.Sprintf("data_mutate: %s -> %s", a.EffectiveGuardrail.DataMutate, b.EffectiveGuardrail.DataMutate))
	}
	if a.EffectiveGuardrail.QueryTimeoutMs != b.EffectiveGuardrail.QueryTimeoutMs {
		diffs = append(diffs, fmt.Sprintf("timeout_ms: %d -> %d", a.EffectiveGuardrail.QueryTimeoutMs, b.EffectiveGuardrail.QueryTimeoutMs))
	}
	return diffs
}
