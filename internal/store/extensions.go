package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// --- Public Shared Search Engines (Elasticsearch / Solr) ---

type SearchEngine struct {
	ID             string   `json:"id"`
	Alias          string   `json:"alias"`
	Kind           string   `json:"kind"` // elasticsearch | solr
	Endpoint       string   `json:"endpoint"`
	AuthType       string   `json:"auth_type"` // none | basic | apikey | bearer
	Username       string   `json:"username"`
	Secret         string   `json:"secret,omitempty"` // password, API key, or bearer token
	HasSecret      bool     `json:"has_secret"`
	TLSSkipVerify  bool     `json:"tls_skip_verify"`
	TunnelHostID   string   `json:"tunnel_host_id"`
	ProxyURL       string   `json:"proxy_url"`
	DefaultIndex   string   `json:"default_index"`
	AllowedIndices []string `json:"allowed_indices"`
	MaskedFields   []string `json:"masked_fields"`
	TimeoutMs      int      `json:"timeout_ms"`
	MaxRows        int      `json:"max_rows"`
	Note           string   `json:"note"`
	CreatedAt      string   `json:"created_at"`
}

func (s *Store) ListSearchEngines() ([]SearchEngine, error) {
	rows, err := s.db.Query(`
		SELECT id, alias, kind, endpoint, auth_type, username, secret_enc, tls_skip_verify,
		       tunnel_host_id, proxy_url, default_index, allowed_indices_json, masked_fields_json,
		       timeout_ms, max_rows, note, created_at
		FROM search_engines
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SearchEngine, 0)
	for rows.Next() {
		se, err := scanSearchEngine(rows, s, false)
		if err != nil {
			return nil, err
		}
		out = append(out, se)
	}
	return out, rows.Err()
}

func (s *Store) GetSearchEngineWithSecret(id string) (*SearchEngine, error) {
	row := s.db.QueryRow(`
		SELECT id, alias, kind, endpoint, auth_type, username, secret_enc, tls_skip_verify,
		       tunnel_host_id, proxy_url, default_index, allowed_indices_json, masked_fields_json,
		       timeout_ms, max_rows, note, created_at
		FROM search_engines
		WHERE id = ?
	`, id)
	se, err := scanSearchEngine(row, s, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &se, nil
}

func (s *Store) GetSearchEngineByAlias(alias string) (*SearchEngine, error) {
	row := s.db.QueryRow(`
		SELECT id, alias, kind, endpoint, auth_type, username, secret_enc, tls_skip_verify,
		       tunnel_host_id, proxy_url, default_index, allowed_indices_json, masked_fields_json,
		       timeout_ms, max_rows, note, created_at
		FROM search_engines
		WHERE lower(alias) = lower(?)
		LIMIT 1
	`, strings.TrimSpace(alias))
	se, err := scanSearchEngine(row, s, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &se, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSearchEngine(r rowScanner, s *Store, decrypt bool) (SearchEngine, error) {
	var se SearchEngine
	var secEnc, allowedJSON, maskedJSON string
	var tlsSkip int
	if err := r.Scan(
		&se.ID, &se.Alias, &se.Kind, &se.Endpoint, &se.AuthType, &se.Username, &secEnc, &tlsSkip,
		&se.TunnelHostID, &se.ProxyURL, &se.DefaultIndex, &allowedJSON, &maskedJSON,
		&se.TimeoutMs, &se.MaxRows, &se.Note, &se.CreatedAt,
	); err != nil {
		return SearchEngine{}, err
	}
	se.TLSSkipVerify = tlsSkip != 0
	se.HasSecret = secEnc != ""
	_ = json.Unmarshal([]byte(allowedJSON), &se.AllowedIndices)
	_ = json.Unmarshal([]byte(maskedJSON), &se.MaskedFields)
	if se.AllowedIndices == nil {
		se.AllowedIndices = []string{}
	}
	if se.MaskedFields == nil {
		se.MaskedFields = []string{}
	}
	if decrypt && secEnc != "" {
		plain, err := s.vault.Decrypt(secEnc)
		if err != nil {
			return SearchEngine{}, err
		}
		se.Secret = plain
	}
	return se, nil
}

func (s *Store) CreateSearchEngine(se SearchEngine) (SearchEngine, error) {
	if se.ID == "" {
		se.ID = newID("srch")
	}
	if se.CreatedAt == "" {
		se.CreatedAt = nowISO()
	}
	if se.AuthType == "" {
		se.AuthType = "none"
	}
	if se.TimeoutMs <= 0 {
		se.TimeoutMs = 5000
	}
	if se.MaxRows <= 0 {
		se.MaxRows = 50
	}
	if se.AllowedIndices == nil {
		se.AllowedIndices = []string{}
	}
	if se.MaskedFields == nil {
		se.MaskedFields = []string{}
	}
	secEnc, err := s.vault.Encrypt(se.Secret)
	if err != nil {
		return se, err
	}
	allowedB, _ := json.Marshal(se.AllowedIndices)
	maskedB, _ := json.Marshal(se.MaskedFields)
	tlsSkip := 0
	if se.TLSSkipVerify {
		tlsSkip = 1
	}
	_, err = s.db.Exec(`
		INSERT INTO search_engines
		(id, alias, kind, endpoint, auth_type, username, secret_enc, tls_skip_verify,
		 tunnel_host_id, proxy_url, default_index, allowed_indices_json, masked_fields_json,
		 timeout_ms, max_rows, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, se.ID, se.Alias, se.Kind, strings.TrimRight(strings.TrimSpace(se.Endpoint), "/"),
		se.AuthType, se.Username, secEnc, tlsSkip,
		se.TunnelHostID, se.ProxyURL, se.DefaultIndex, string(allowedB), string(maskedB),
		se.TimeoutMs, se.MaxRows, se.Note, se.CreatedAt)
	if err != nil {
		return se, err
	}
	se.HasSecret = secEnc != ""
	se.Secret = ""
	return se, nil
}

func (s *Store) UpdateSearchEngine(se SearchEngine) (SearchEngine, error) {
	existing, err := s.GetSearchEngineWithSecret(se.ID)
	if err != nil {
		return se, err
	}
	if existing == nil {
		return se, errors.New("search engine not found")
	}
	secPlain := se.Secret
	if secPlain == "" {
		secPlain = existing.Secret
	}
	secEnc, err := s.vault.Encrypt(secPlain)
	if err != nil {
		return se, err
	}
	if se.AllowedIndices == nil {
		se.AllowedIndices = []string{}
	}
	if se.MaskedFields == nil {
		se.MaskedFields = []string{}
	}
	if se.TimeoutMs <= 0 {
		se.TimeoutMs = 5000
	}
	if se.MaxRows <= 0 {
		se.MaxRows = 50
	}
	allowedB, _ := json.Marshal(se.AllowedIndices)
	maskedB, _ := json.Marshal(se.MaskedFields)
	tlsSkip := 0
	if se.TLSSkipVerify {
		tlsSkip = 1
	}
	_, err = s.db.Exec(`
		UPDATE search_engines
		SET alias = ?, kind = ?, endpoint = ?, auth_type = ?, username = ?, secret_enc = ?,
		    tls_skip_verify = ?, tunnel_host_id = ?, proxy_url = ?, default_index = ?,
		    allowed_indices_json = ?, masked_fields_json = ?, timeout_ms = ?, max_rows = ?, note = ?
		WHERE id = ?
	`, se.Alias, se.Kind, strings.TrimRight(strings.TrimSpace(se.Endpoint), "/"),
		se.AuthType, se.Username, secEnc, tlsSkip,
		se.TunnelHostID, se.ProxyURL, se.DefaultIndex, string(allowedB), string(maskedB),
		se.TimeoutMs, se.MaxRows, se.Note, se.ID)
	if err != nil {
		return se, err
	}
	se.HasSecret = secEnc != ""
	se.Secret = ""
	se.CreatedAt = existing.CreatedAt
	return se, nil
}

func (s *Store) DeleteSearchEngine(id string) error {
	_, _ = s.db.Exec(`DELETE FROM workspace_bindings WHERE resource_type = 'search' AND resource_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM search_engines WHERE id = ?`, id)
	return err
}

// --- Cross-Agent Shared Project Runbooks ---

type ProjectRunbook struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Title       string `json:"title"`
	Category    string `json:"category"` // build | debug | database | guardrail | architecture
	Content     string `json:"content"`
	Pinned      bool   `json:"pinned"`
	UpdatedAt   string `json:"updated_at"`
}

func (s *Store) ListProjectRunbooks(workspaceID string) ([]ProjectRunbook, error) {
	rows, err := s.db.Query(`
		SELECT id, workspace_id, title, category, content, pinned, updated_at
		FROM project_runbooks
		WHERE workspace_id = ?
		ORDER BY pinned DESC, updated_at DESC
	`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ProjectRunbook, 0)
	for rows.Next() {
		var r ProjectRunbook
		var pinned int
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.Title, &r.Category, &r.Content, &pinned, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Pinned = pinned != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpsertProjectRunbook(r ProjectRunbook) (ProjectRunbook, error) {
	if r.ID == "" {
		r.ID = newID("rb")
	}
	if r.Category == "" {
		r.Category = "general"
	}
	r.UpdatedAt = nowISO()
	pinned := 0
	if r.Pinned {
		pinned = 1
	}
	_, err := s.db.Exec(`
		INSERT INTO project_runbooks (id, workspace_id, title, category, content, pinned, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title = excluded.title,
			category = excluded.category,
			content = excluded.content,
			pinned = excluded.pinned,
			updated_at = excluded.updated_at
	`, r.ID, r.WorkspaceID, r.Title, r.Category, r.Content, pinned, r.UpdatedAt)
	return r, err
}

func (s *Store) DeleteProjectRunbook(id string) error {
	_, err := s.db.Exec(`DELETE FROM project_runbooks WHERE id = ?`, id)
	return err
}

// --- Local Project Service Runner Definitions ---

type ProjectService struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Command     string `json:"command"`
	WorkDir     string   `json:"work_dir"` // optional relative subpath inside workspace
	EnvName     string   `json:"env_name"` // e.g. dev | staging
	Port        int      `json:"port"`
	DependsOn   []string `json:"depends_on"`             // service names or IDs that must become ready first
	ReadyProbe  string   `json:"ready_probe,omitempty"`  // tcp:8080 | http://127.0.0.1:8080/health | log:listening
	AutoRestart bool     `json:"auto_restart,omitempty"` // optional auto-restart flag
	Note        string   `json:"note"`
	CreatedAt   string   `json:"created_at"`
}

func (s *Store) ListProjectServices(workspaceID string) ([]ProjectService, error) {
	rows, err := s.db.Query(`
		SELECT id, workspace_id, name, command, work_dir, env_name, port, depends_on_json, ready_probe, auto_restart, note, created_at
		FROM project_services
		WHERE workspace_id = ?
		ORDER BY created_at ASC
	`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ProjectService, 0)
	for rows.Next() {
		var sv ProjectService
		var depJSON string
		var autoRestart int
		if err := rows.Scan(&sv.ID, &sv.WorkspaceID, &sv.Name, &sv.Command, &sv.WorkDir, &sv.EnvName, &sv.Port, &depJSON, &sv.ReadyProbe, &autoRestart, &sv.Note, &sv.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(depJSON), &sv.DependsOn)
		if sv.DependsOn == nil {
			sv.DependsOn = []string{}
		}
		sv.AutoRestart = autoRestart != 0
		out = append(out, sv)
	}
	return out, rows.Err()
}

func (s *Store) GetProjectService(id string) (*ProjectService, error) {
	var sv ProjectService
	var depJSON string
	var autoRestart int
	err := s.db.QueryRow(`
		SELECT id, workspace_id, name, command, work_dir, env_name, port, depends_on_json, ready_probe, auto_restart, note, created_at
		FROM project_services
		WHERE id = ?
	`, id).Scan(&sv.ID, &sv.WorkspaceID, &sv.Name, &sv.Command, &sv.WorkDir, &sv.EnvName, &sv.Port, &depJSON, &sv.ReadyProbe, &autoRestart, &sv.Note, &sv.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(depJSON), &sv.DependsOn)
	if sv.DependsOn == nil {
		sv.DependsOn = []string{}
	}
	sv.AutoRestart = autoRestart != 0
	return &sv, nil
}

func (s *Store) UpsertProjectService(sv ProjectService) (ProjectService, error) {
	if sv.ID == "" {
		sv.ID = newID("svc")
	}
	if sv.EnvName == "" {
		sv.EnvName = "dev"
	}
	if sv.CreatedAt == "" {
		sv.CreatedAt = nowISO()
	}
	cleanDeps := make([]string, 0, len(sv.DependsOn))
	seenDep := map[string]bool{}
	for _, d := range sv.DependsOn {
		d = strings.TrimSpace(d)
		if d != "" && !seenDep[d] && d != sv.ID && !strings.EqualFold(d, sv.Name) {
			seenDep[d] = true
			cleanDeps = append(cleanDeps, d)
		}
	}
	sv.DependsOn = cleanDeps
	sv.ReadyProbe = strings.TrimSpace(sv.ReadyProbe)
	depBytes, _ := json.Marshal(sv.DependsOn)
	arFlag := 0
	if sv.AutoRestart {
		arFlag = 1
	}
	_, err := s.db.Exec(`
		INSERT INTO project_services (id, workspace_id, name, command, work_dir, env_name, port, depends_on_json, ready_probe, auto_restart, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			command = excluded.command,
			work_dir = excluded.work_dir,
			env_name = excluded.env_name,
			port = excluded.port,
			depends_on_json = excluded.depends_on_json,
			ready_probe = excluded.ready_probe,
			auto_restart = excluded.auto_restart,
			note = excluded.note
	`, sv.ID, sv.WorkspaceID, sv.Name, sv.Command, sv.WorkDir, sv.EnvName, sv.Port, string(depBytes), sv.ReadyProbe, arFlag, sv.Note, sv.CreatedAt)
	return sv, err
}

func (s *Store) DeleteProjectService(id string) error {
	_, err := s.db.Exec(`DELETE FROM project_services WHERE id = ?`, id)
	return err
}

// --- Custom Local Agent Client Adapters ---

type CustomAgentClient struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Format      string `json:"format"` // json | toml
	ConfigPath  string `json:"config_path"`
	RootKey     string `json:"root_key"`
	URLField    string `json:"url_field"`
	TypeValue   string `json:"type_value"`
	SkillPath   string `json:"skill_path"`
	EnabledFlag bool   `json:"enabled_flag"`
	CreatedAt   string `json:"created_at"`
}

func (s *Store) ListCustomAgentClients() ([]CustomAgentClient, error) {
	rows, err := s.db.Query(`
		SELECT id, name, format, config_path, root_key, url_field, type_value, skill_path, enabled_flag, created_at
		FROM custom_agent_clients
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CustomAgentClient, 0)
	for rows.Next() {
		var c CustomAgentClient
		var en int
		if err := rows.Scan(&c.ID, &c.Name, &c.Format, &c.ConfigPath, &c.RootKey, &c.URLField, &c.TypeValue, &c.SkillPath, &en, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.EnabledFlag = en != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) UpsertCustomAgentClient(c CustomAgentClient) (CustomAgentClient, error) {
	if c.ID == "" {
		c.ID = newID("custom_agent")
	}
	if c.Format == "" {
		c.Format = "json"
	}
	if c.RootKey == "" {
		c.RootKey = "mcpServers"
	}
	if c.URLField == "" {
		c.URLField = "url"
	}
	if c.CreatedAt == "" {
		c.CreatedAt = nowISO()
	}
	en := 0
	if c.EnabledFlag {
		en = 1
	}
	_, err := s.db.Exec(`
		INSERT INTO custom_agent_clients
		(id, name, format, config_path, root_key, url_field, type_value, skill_path, enabled_flag, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			format = excluded.format,
			config_path = excluded.config_path,
			root_key = excluded.root_key,
			url_field = excluded.url_field,
			type_value = excluded.type_value,
			skill_path = excluded.skill_path,
			enabled_flag = excluded.enabled_flag
	`, c.ID, c.Name, c.Format, c.ConfigPath, c.RootKey, c.URLField, c.TypeValue, c.SkillPath, en, c.CreatedAt)
	return c, err
}

func (s *Store) DeleteCustomAgentClient(id string) error {
	_, err := s.db.Exec(`DELETE FROM custom_agent_clients WHERE id = ?`, id)
	return err
}

// --- Optional AI Endpoint Settings (Vault-encrypted API Key) ---

type AISettings struct {
	BaseURL   string   `json:"base_url"`
	Model     string   `json:"model"`
	Models    []string `json:"models,omitempty"`
	APIKey    string   `json:"api_key,omitempty"`
	HasAPIKey bool     `json:"has_api_key"`
}

// NormalizeAIBaseURL trims whitespace, trailing slashes, and accidental /chat/completions or /models suffixes.
func NormalizeAIBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	for _, suffix := range []string{"/chat/completions", "/models"} {
		if strings.HasSuffix(strings.ToLower(u), suffix) {
			u = strings.TrimRight(u[:len(u)-len(suffix)], "/")
		}
	}
	return u
}

func sanitizeModelList(list []string) []string {
	seen := make(map[string]struct{}, len(list))
	out := make([]string, 0, len(list))
	for _, raw := range list {
		m := strings.TrimSpace(raw)
		if m == "" {
			continue
		}
		if _, ok := seen[m]; ok {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
	}
	return out
}

func (s *Store) GetAISettings(includeSecret bool) AISettings {
	var out AISettings
	rows, err := s.db.Query(`SELECT key, value_enc, is_secret FROM app_settings WHERE key IN ('ai_base_url', 'ai_model', 'ai_models', 'ai_api_key')`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, val string
		var isSec int
		if err := rows.Scan(&k, &val, &isSec); err != nil {
			continue
		}
		if isSec != 0 && val != "" {
			out.HasAPIKey = true
			if includeSecret {
				if plain, err := s.vault.Decrypt(val); err == nil {
					out.APIKey = plain
				}
			}
			continue
		}
		switch k {
		case "ai_base_url":
			out.BaseURL = val
		case "ai_model":
			out.Model = val
		case "ai_models":
			if strings.TrimSpace(val) != "" {
				var parsed []string
				if err := json.Unmarshal([]byte(val), &parsed); err == nil {
					out.Models = sanitizeModelList(parsed)
				}
			}
		}
	}
	return out
}

func (s *Store) SaveAIModels(models []string) error {
	clean := sanitizeModelList(models)
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT INTO app_settings (key, value_enc, is_secret, updated_at)
		VALUES ('ai_models', ?, 0, ?)
		ON CONFLICT(key) DO UPDATE SET value_enc = excluded.value_enc, is_secret = 0, updated_at = excluded.updated_at
	`, string(raw), nowISO())
	return err
}

func (s *Store) SaveAISettings(in AISettings) error {
	prev := s.GetAISettings(false)
	cleanBase := NormalizeAIBaseURL(in.BaseURL)
	cleanModel := strings.TrimSpace(in.Model)

	now := nowISO()
	saveKV := func(k, v string, secret bool) error {
		secFlag := 0
		storeVal := v
		if secret {
			secFlag = 1
			if v != "" {
				enc, err := s.vault.Encrypt(v)
				if err != nil {
					return err
				}
				storeVal = enc
			}
		}
		_, err := s.db.Exec(`
			INSERT INTO app_settings (key, value_enc, is_secret, updated_at)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value_enc = excluded.value_enc, is_secret = excluded.is_secret, updated_at = excluded.updated_at
		`, k, storeVal, secFlag, now)
		return err
	}
	if err := saveKV("ai_base_url", cleanBase, false); err != nil {
		return err
	}
	if err := saveKV("ai_model", cleanModel, false); err != nil {
		return err
	}
	if in.Models != nil {
		if err := s.SaveAIModels(in.Models); err != nil {
			return err
		}
	} else if prev.BaseURL != "" && !strings.EqualFold(prev.BaseURL, cleanBase) {
		// Clear stale cached models when switching to a different endpoint without fetching first
		if err := s.SaveAIModels(nil); err != nil {
			return err
		}
	}
	if strings.TrimSpace(in.APIKey) != "" {
		if err := saveKV("ai_api_key", strings.TrimSpace(in.APIKey), true); err != nil {
			return err
		}
	}
	return nil
}

// --- Persisted AI / Agent-Enriched Project Profiles ---

type ProjectAIProfile struct {
	WorkspaceID  string `json:"workspace_id"`
	Summary      string `json:"summary"`
	Architecture string `json:"architecture"`
	Source       string `json:"source"`
	UpdatedAt    string `json:"updated_at"`
}

func (s *Store) GetProjectAIProfile(workspaceID string) *ProjectAIProfile {
	var p ProjectAIProfile
	err := s.db.QueryRow(`
		SELECT workspace_id, summary, architecture, source, updated_at
		FROM project_ai_profiles WHERE workspace_id = ?
	`, workspaceID).Scan(&p.WorkspaceID, &p.Summary, &p.Architecture, &p.Source, &p.UpdatedAt)
	if err != nil {
		return nil
	}
	return &p
}

func (s *Store) UpsertProjectAIProfile(p ProjectAIProfile) (ProjectAIProfile, error) {
	p.UpdatedAt = nowISO()
	_, err := s.db.Exec(`
		INSERT INTO project_ai_profiles (workspace_id, summary, architecture, source, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id) DO UPDATE SET
			summary = excluded.summary,
			architecture = excluded.architecture,
			source = excluded.source,
			updated_at = excluded.updated_at
	`, p.WorkspaceID, p.Summary, p.Architecture, p.Source, p.UpdatedAt)
	return p, err
}

// --- MCP Exposure Strategy Settings (adaptive | router | full) ---

type MCPExposureSettings struct {
	Mode string `json:"mode"` // "adaptive" (default) | "router" | "full"
}

func normalizeExposureMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "compact", "router", "full", "adaptive":
		return strings.ToLower(strings.TrimSpace(m))
	default:
		return "adaptive"
	}
}

func (s *Store) GetMCPExposureSettings() MCPExposureSettings {
	out := MCPExposureSettings{Mode: "adaptive"}
	var val string
	if err := s.db.QueryRow(`SELECT value_enc FROM app_settings WHERE key = 'mcp_exposure_mode'`).Scan(&val); err == nil && val != "" {
		out.Mode = normalizeExposureMode(val)
	}
	return out
}

func (s *Store) SaveMCPExposureSettings(in MCPExposureSettings) (MCPExposureSettings, error) {
	mode := normalizeExposureMode(in.Mode)
	now := nowISO()
	_, err := s.db.Exec(`
		INSERT INTO app_settings (key, value_enc, is_secret, updated_at)
		VALUES ('mcp_exposure_mode', ?, 0, ?)
		ON CONFLICT(key) DO UPDATE SET value_enc = excluded.value_enc, updated_at = excluded.updated_at
	`, mode, now)
	return MCPExposureSettings{Mode: mode}, err
}

// CountEnvVars returns total stored env vars across all workspaces (lightweight metadata check).
func (s *Store) CountEnvVars() int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM env_vars`).Scan(&n)
	return n
}

// CountProjectServices returns total configured local dev services across all workspaces.
func (s *Store) CountProjectServices() int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM project_services`).Scan(&n)
	return n
}

// --- Modular Kernel Settings (Role Profiles & Enabled Modules) ---

type ModuleSettings struct {
	Profile    string   `json:"profile"`
	Enabled    []string `json:"enabled"`
	Configured bool     `json:"configured"`
}

func (s *Store) GetModuleSettings() ModuleSettings {
	out := ModuleSettings{Profile: "fullstack"}
	var raw string
	if err := s.db.QueryRow(`SELECT value_enc FROM app_settings WHERE key = 'enabled_modules_json'`).Scan(&raw); err == nil && strings.TrimSpace(raw) != "" {
		var list []string
		if json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
			out.Enabled = list
			out.Configured = true
		}
	}
	var prof string
	if err := s.db.QueryRow(`SELECT value_enc FROM app_settings WHERE key = 'module_profile'`).Scan(&prof); err == nil && strings.TrimSpace(prof) != "" {
		out.Profile = strings.TrimSpace(prof)
	}
	return out
}

func (s *Store) SaveModuleSettings(profile string, enabled []string) (ModuleSettings, error) {
	raw, err := json.Marshal(enabled)
	if err != nil {
		return ModuleSettings{}, err
	}
	prof := strings.TrimSpace(profile)
	if prof == "" {
		prof = "custom"
	}
	now := nowISO()
	save := func(k, v string) error {
		_, e := s.db.Exec(`
			INSERT INTO app_settings (key, value_enc, is_secret, updated_at)
			VALUES (?, ?, 0, ?)
			ON CONFLICT(key) DO UPDATE SET value_enc = excluded.value_enc, updated_at = excluded.updated_at
		`, k, v, now)
		return e
	}
	if err := save("enabled_modules_json", string(raw)); err != nil {
		return ModuleSettings{}, err
	}
	if err := save("module_profile", prof); err != nil {
		return ModuleSettings{}, err
	}
	return ModuleSettings{Profile: prof, Enabled: enabled, Configured: true}, nil
}

// HasConfiguredInfraAssets returns true when the user has already added databases, search clusters,
// SSH hosts, custom tools, or upstream MCP servers (used to skip first-run profile onboarding for upgrades).
func (s *Store) HasConfiguredInfraAssets() bool {
	var total int
	for _, q := range []string{
		`SELECT COUNT(1) FROM databases`,
		`SELECT COUNT(1) FROM search_engines`,
		`SELECT COUNT(1) FROM ssh_hosts`,
		`SELECT COUNT(1) FROM custom_tools`,
		`SELECT COUNT(1) FROM upstream_mcps`,
	} {
		var n int
		if err := s.db.QueryRow(q).Scan(&n); err == nil {
			total += n
		}
	}
	return total > 0
}
