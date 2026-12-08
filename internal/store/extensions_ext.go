package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

type UpstreamToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
	Disabled    bool           `json:"disabled,omitempty"`
}

type UpstreamMCP struct {
	ID           string             `json:"id"`
	Alias        string             `json:"alias"`
	Transport    string             `json:"transport"` // "stdio" | "http"
	Command      string             `json:"command"`
	Args         []string           `json:"args"`
	URL          string             `json:"url"`
	Headers      map[string]string  `json:"headers,omitempty"`
	HeaderKeys   []string           `json:"header_keys"`
	Env          map[string]string  `json:"env,omitempty"`
	EnvKeys      []string           `json:"env_keys"`
	WorkDir      string             `json:"work_dir"`
	ExposeMode   string             `json:"expose_mode"` // "direct" | "lazy"
	Enabled      bool               `json:"enabled"`
	TimeoutMs    int                `json:"timeout_ms"`
	CachedTools  []UpstreamToolSpec `json:"cached_tools"`
	LastSyncedAt string             `json:"last_synced_at"`
	Note         string             `json:"note"`
	CreatedAt    string             `json:"created_at"`
}

type CustomToolParam struct {
	Name        string `json:"name"`
	Type        string `json:"type"` // string | integer | number | boolean
	Description string `json:"description"`
	Required    bool   `json:"required"`
	DefaultVal  string `json:"default,omitempty"`
}

type CustomTool struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Title            string            `json:"title"`
	Description      string            `json:"description"`
	Kind             string            `json:"kind"` // "http" | "cli"
	Enabled          bool              `json:"enabled"`
	ReadOnly         bool              `json:"readonly"`
	TimeoutMs        int               `json:"timeout_ms"`
	HTTPMethod       string            `json:"http_method"`
	HTTPURL          string            `json:"http_url"`
	HTTPHeaders      map[string]string `json:"http_headers,omitempty"`
	HTTPHeaderKeys   []string          `json:"http_header_keys"`
	HTTPBodyTemplate string            `json:"http_body_template"`
	CLICommand       string            `json:"cli_command"`
	CLIWorkDir       string            `json:"cli_work_dir"`
	CLIEnv           map[string]string `json:"cli_env,omitempty"`
	CLIEnvKeys       []string          `json:"cli_env_keys"`
	Params           []CustomToolParam `json:"params"`
	Note             string            `json:"note"`
	CreatedAt        string            `json:"created_at"`
}

func (s *Store) encryptMap(m map[string]string) (string, error) {
	if len(m) == 0 {
		return "", nil
	}
	clean := make(map[string]string, len(m))
	for k, v := range m {
		kk := strings.TrimSpace(k)
		if kk != "" {
			clean[kk] = v
		}
	}
	if len(clean) == 0 {
		return "", nil
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return "", err
	}
	return s.vault.Encrypt(string(b))
}

func (s *Store) decryptMap(enc string) map[string]string {
	if strings.TrimSpace(enc) == "" {
		return map[string]string{}
	}
	raw, err := s.vault.Decrypt(enc)
	if err != nil || raw == "" {
		return map[string]string{}
	}
	out := map[string]string{}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func sortedMapKeys(m map[string]string) []string {
	if len(m) == 0 {
		return []string{}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// --- Upstream MCP Servers ---

func (s *Store) scanUpstreamMCP(row interface{ Scan(...any) error }, includeSecrets bool) (UpstreamMCP, error) {
	var u UpstreamMCP
	var argsJSON, headersEnc, envEnc, toolsJSON string
	var enabledInt int
	if err := row.Scan(
		&u.ID, &u.Alias, &u.Transport, &u.Command, &argsJSON, &u.URL,
		&headersEnc, &envEnc, &u.WorkDir, &u.ExposeMode, &enabledInt,
		&u.TimeoutMs, &toolsJSON, &u.LastSyncedAt, &u.Note, &u.CreatedAt,
	); err != nil {
		return u, err
	}
	u.Enabled = enabledInt != 0
	if u.ExposeMode == "" {
		u.ExposeMode = "direct"
	}
	if u.TimeoutMs <= 0 {
		u.TimeoutMs = 15000
	}
	_ = json.Unmarshal([]byte(argsJSON), &u.Args)
	if u.Args == nil {
		u.Args = []string{}
	}
	_ = json.Unmarshal([]byte(toolsJSON), &u.CachedTools)
	if u.CachedTools == nil {
		u.CachedTools = []UpstreamToolSpec{}
	}
	hMap := s.decryptMap(headersEnc)
	eMap := s.decryptMap(envEnc)
	u.HeaderKeys = sortedMapKeys(hMap)
	u.EnvKeys = sortedMapKeys(eMap)
	if includeSecrets {
		u.Headers = hMap
		u.Env = eMap
	}
	return u, nil
}

func (s *Store) ListUpstreamMCPs() ([]UpstreamMCP, error) {
	rows, err := s.db.Query(`
		SELECT id, alias, transport, command, args_json, url, headers_enc, env_enc, work_dir,
		       expose_mode, enabled, timeout_ms, cached_tools_json, last_synced_at, note, created_at
		FROM upstream_mcps
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]UpstreamMCP, 0)
	for rows.Next() {
		u, err := s.scanUpstreamMCP(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) GetUpstreamMCPWithSecrets(id string) (*UpstreamMCP, error) {
	row := s.db.QueryRow(`
		SELECT id, alias, transport, command, args_json, url, headers_enc, env_enc, work_dir,
		       expose_mode, enabled, timeout_ms, cached_tools_json, last_synced_at, note, created_at
		FROM upstream_mcps WHERE id = ?
	`, id)
	u, err := s.scanUpstreamMCP(row, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUpstreamMCPByAlias(alias string) (*UpstreamMCP, error) {
	row := s.db.QueryRow(`
		SELECT id, alias, transport, command, args_json, url, headers_enc, env_enc, work_dir,
		       expose_mode, enabled, timeout_ms, cached_tools_json, last_synced_at, note, created_at
		FROM upstream_mcps WHERE lower(alias) = lower(?)
	`, strings.TrimSpace(alias))
	u, err := s.scanUpstreamMCP(row, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) CreateUpstreamMCP(u UpstreamMCP) (UpstreamMCP, error) {
	if u.ID == "" {
		u.ID = newID("umcp")
	}
	if u.Transport != "http" {
		u.Transport = "stdio"
	}
	if u.ExposeMode != "lazy" {
		u.ExposeMode = "direct"
	}
	if u.TimeoutMs <= 0 {
		u.TimeoutMs = 15000
	}
	if u.Args == nil {
		u.Args = []string{}
	}
	if u.CachedTools == nil {
		u.CachedTools = []UpstreamToolSpec{}
	}
	argsBytes, _ := json.Marshal(u.Args)
	toolsBytes, _ := json.Marshal(u.CachedTools)
	headersEnc, err := s.encryptMap(u.Headers)
	if err != nil {
		return u, err
	}
	envEnc, err := s.encryptMap(u.Env)
	if err != nil {
		return u, err
	}
	enabledInt := 0
	if u.Enabled {
		enabledInt = 1
	}
	u.CreatedAt = nowISO()
	_, err = s.db.Exec(`
		INSERT INTO upstream_mcps(
			id, alias, transport, command, args_json, url, headers_enc, env_enc, work_dir,
			expose_mode, enabled, timeout_ms, cached_tools_json, last_synced_at, note, created_at
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	`, u.ID, strings.TrimSpace(u.Alias), u.Transport, strings.TrimSpace(u.Command), string(argsBytes),
		strings.TrimSpace(u.URL), headersEnc, envEnc, strings.TrimSpace(u.WorkDir), u.ExposeMode,
		enabledInt, u.TimeoutMs, string(toolsBytes), u.LastSyncedAt, strings.TrimSpace(u.Note), u.CreatedAt)
	if err != nil {
		return u, err
	}
	u.HeaderKeys = sortedMapKeys(u.Headers)
	u.EnvKeys = sortedMapKeys(u.Env)
	u.Headers = nil
	u.Env = nil
	return u, nil
}

func (s *Store) UpdateUpstreamMCP(u UpstreamMCP, replaceHeaders, replaceEnv bool) (UpstreamMCP, error) {
	var curHeadersEnc, curEnvEnc, curToolsJSON, curSynced string
	if err := s.db.QueryRow(`SELECT headers_enc, env_enc, cached_tools_json, last_synced_at FROM upstream_mcps WHERE id = ?`, u.ID).
		Scan(&curHeadersEnc, &curEnvEnc, &curToolsJSON, &curSynced); err != nil {
		return u, err
	}
	headersEnc := curHeadersEnc
	if replaceHeaders {
		var err error
		headersEnc, err = s.encryptMap(u.Headers)
		if err != nil {
			return u, err
		}
	}
	envEnc := curEnvEnc
	if replaceEnv {
		var err error
		envEnc, err = s.encryptMap(u.Env)
		if err != nil {
			return u, err
		}
	}
	if u.Transport != "http" {
		u.Transport = "stdio"
	}
	if u.ExposeMode != "lazy" {
		u.ExposeMode = "direct"
	}
	if u.TimeoutMs <= 0 {
		u.TimeoutMs = 15000
	}
	if u.Args == nil {
		u.Args = []string{}
	}
	argsBytes, _ := json.Marshal(u.Args)
	toolsJSON := curToolsJSON
	if u.CachedTools != nil {
		b, _ := json.Marshal(u.CachedTools)
		toolsJSON = string(b)
	}
	enabledInt := 0
	if u.Enabled {
		enabledInt = 1
	}
	_, err := s.db.Exec(`
		UPDATE upstream_mcps SET
			alias = ?, transport = ?, command = ?, args_json = ?, url = ?,
			headers_enc = ?, env_enc = ?, work_dir = ?, expose_mode = ?, enabled = ?,
			timeout_ms = ?, cached_tools_json = ?, note = ?
		WHERE id = ?
	`, strings.TrimSpace(u.Alias), u.Transport, strings.TrimSpace(u.Command), string(argsBytes),
		strings.TrimSpace(u.URL), headersEnc, envEnc, strings.TrimSpace(u.WorkDir), u.ExposeMode,
		enabledInt, u.TimeoutMs, toolsJSON, strings.TrimSpace(u.Note), u.ID)
	if err != nil {
		return u, err
	}
	res, err := s.GetUpstreamMCPWithSecrets(u.ID)
	if err != nil || res == nil {
		return u, err
	}
	res.Headers = nil
	res.Env = nil
	return *res, nil
}

func (s *Store) SaveUpstreamMCPTools(id string, tools []UpstreamToolSpec) error {
	if tools == nil {
		tools = []UpstreamToolSpec{}
	}
	// Preserve existing disabled toggles by tool name
	var curJSON string
	if err := s.db.QueryRow(`SELECT cached_tools_json FROM upstream_mcps WHERE id = ?`, id).Scan(&curJSON); err == nil {
		var old []UpstreamToolSpec
		if _ = json.Unmarshal([]byte(curJSON), &old); len(old) > 0 {
			disabled := map[string]bool{}
			for _, t := range old {
				if t.Disabled {
					disabled[t.Name] = true
				}
			}
			for i := range tools {
				if disabled[tools[i].Name] {
					tools[i].Disabled = true
				}
			}
		}
	}
	b, _ := json.Marshal(tools)
	_, err := s.db.Exec(`UPDATE upstream_mcps SET cached_tools_json = ?, last_synced_at = ? WHERE id = ?`, string(b), nowISO(), id)
	return err
}

func (s *Store) DeleteUpstreamMCP(id string) error {
	_, _ = s.db.Exec(`DELETE FROM workspace_bindings WHERE resource_type = 'upstream_mcp' AND resource_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM upstream_mcps WHERE id = ?`, id)
	return err
}

// --- Custom Declarative HTTP / CLI Tools ---

func (s *Store) scanCustomTool(row interface{ Scan(...any) error }, includeSecrets bool) (CustomTool, error) {
	var t CustomTool
	var enabledInt, roInt int
	var headersEnc, envEnc, paramsJSON string
	if err := row.Scan(
		&t.ID, &t.Name, &t.Title, &t.Description, &t.Kind, &enabledInt, &roInt, &t.TimeoutMs,
		&t.HTTPMethod, &t.HTTPURL, &headersEnc, &t.HTTPBodyTemplate,
		&t.CLICommand, &t.CLIWorkDir, &envEnc, &paramsJSON, &t.Note, &t.CreatedAt,
	); err != nil {
		return t, err
	}
	t.Enabled = enabledInt != 0
	t.ReadOnly = roInt != 0
	if t.TimeoutMs <= 0 {
		t.TimeoutMs = 15000
	}
	if t.HTTPMethod == "" {
		t.HTTPMethod = "GET"
	}
	_ = json.Unmarshal([]byte(paramsJSON), &t.Params)
	if t.Params == nil {
		t.Params = []CustomToolParam{}
	}
	hMap := s.decryptMap(headersEnc)
	eMap := s.decryptMap(envEnc)
	t.HTTPHeaderKeys = sortedMapKeys(hMap)
	t.CLIEnvKeys = sortedMapKeys(eMap)
	if includeSecrets {
		t.HTTPHeaders = hMap
		t.CLIEnv = eMap
	}
	return t, nil
}

func (s *Store) ListCustomTools() ([]CustomTool, error) {
	rows, err := s.db.Query(`
		SELECT id, name, title, description, kind, enabled, readonly, timeout_ms,
		       http_method, http_url, http_headers_enc, http_body_template,
		       cli_command, cli_work_dir, cli_env_enc, params_json, note, created_at
		FROM custom_tools
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CustomTool, 0)
	for rows.Next() {
		t, err := s.scanCustomTool(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetCustomToolWithSecrets(id string) (*CustomTool, error) {
	row := s.db.QueryRow(`
		SELECT id, name, title, description, kind, enabled, readonly, timeout_ms,
		       http_method, http_url, http_headers_enc, http_body_template,
		       cli_command, cli_work_dir, cli_env_enc, params_json, note, created_at
		FROM custom_tools WHERE id = ?
	`, id)
	t, err := s.scanCustomTool(row, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) GetCustomToolByName(name string) (*CustomTool, error) {
	row := s.db.QueryRow(`
		SELECT id, name, title, description, kind, enabled, readonly, timeout_ms,
		       http_method, http_url, http_headers_enc, http_body_template,
		       cli_command, cli_work_dir, cli_env_enc, params_json, note, created_at
		FROM custom_tools WHERE lower(name) = lower(?)
	`, strings.TrimSpace(name))
	t, err := s.scanCustomTool(row, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) CreateCustomTool(t CustomTool) (CustomTool, error) {
	if t.ID == "" {
		t.ID = newID("ctool")
	}
	if t.Kind != "cli" {
		t.Kind = "http"
	}
	if t.TimeoutMs <= 0 {
		t.TimeoutMs = 15000
	}
	if t.HTTPMethod == "" {
		t.HTTPMethod = "GET"
	}
	if t.Params == nil {
		t.Params = []CustomToolParam{}
	}
	paramsBytes, _ := json.Marshal(t.Params)
	headersEnc, err := s.encryptMap(t.HTTPHeaders)
	if err != nil {
		return t, err
	}
	envEnc, err := s.encryptMap(t.CLIEnv)
	if err != nil {
		return t, err
	}
	enabledInt, roInt := 0, 0
	if t.Enabled {
		enabledInt = 1
	}
	if t.ReadOnly {
		roInt = 1
	}
	t.CreatedAt = nowISO()
	_, err = s.db.Exec(`
		INSERT INTO custom_tools(
			id, name, title, description, kind, enabled, readonly, timeout_ms,
			http_method, http_url, http_headers_enc, http_body_template,
			cli_command, cli_work_dir, cli_env_enc, params_json, note, created_at
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
	`, t.ID, strings.TrimSpace(t.Name), strings.TrimSpace(t.Title), strings.TrimSpace(t.Description),
		t.Kind, enabledInt, roInt, t.TimeoutMs, strings.ToUpper(strings.TrimSpace(t.HTTPMethod)),
		strings.TrimSpace(t.HTTPURL), headersEnc, t.HTTPBodyTemplate,
		strings.TrimSpace(t.CLICommand), strings.TrimSpace(t.CLIWorkDir), envEnc,
		string(paramsBytes), strings.TrimSpace(t.Note), t.CreatedAt)
	if err != nil {
		return t, err
	}
	t.HTTPHeaderKeys = sortedMapKeys(t.HTTPHeaders)
	t.CLIEnvKeys = sortedMapKeys(t.CLIEnv)
	t.HTTPHeaders = nil
	t.CLIEnv = nil
	return t, nil
}

func (s *Store) UpdateCustomTool(t CustomTool, replaceHeaders, replaceEnv bool) (CustomTool, error) {
	var curHeadersEnc, curEnvEnc string
	if err := s.db.QueryRow(`SELECT http_headers_enc, cli_env_enc FROM custom_tools WHERE id = ?`, t.ID).
		Scan(&curHeadersEnc, &curEnvEnc); err != nil {
		return t, err
	}
	headersEnc := curHeadersEnc
	if replaceHeaders {
		var err error
		headersEnc, err = s.encryptMap(t.HTTPHeaders)
		if err != nil {
			return t, err
		}
	}
	envEnc := curEnvEnc
	if replaceEnv {
		var err error
		envEnc, err = s.encryptMap(t.CLIEnv)
		if err != nil {
			return t, err
		}
	}
	if t.Kind != "cli" {
		t.Kind = "http"
	}
	if t.TimeoutMs <= 0 {
		t.TimeoutMs = 15000
	}
	if t.HTTPMethod == "" {
		t.HTTPMethod = "GET"
	}
	if t.Params == nil {
		t.Params = []CustomToolParam{}
	}
	paramsBytes, _ := json.Marshal(t.Params)
	enabledInt, roInt := 0, 0
	if t.Enabled {
		enabledInt = 1
	}
	if t.ReadOnly {
		roInt = 1
	}
	_, err := s.db.Exec(`
		UPDATE custom_tools SET
			name = ?, title = ?, description = ?, kind = ?, enabled = ?, readonly = ?, timeout_ms = ?,
			http_method = ?, http_url = ?, http_headers_enc = ?, http_body_template = ?,
			cli_command = ?, cli_work_dir = ?, cli_env_enc = ?, params_json = ?, note = ?
		WHERE id = ?
	`, strings.TrimSpace(t.Name), strings.TrimSpace(t.Title), strings.TrimSpace(t.Description),
		t.Kind, enabledInt, roInt, t.TimeoutMs, strings.ToUpper(strings.TrimSpace(t.HTTPMethod)),
		strings.TrimSpace(t.HTTPURL), headersEnc, t.HTTPBodyTemplate,
		strings.TrimSpace(t.CLICommand), strings.TrimSpace(t.CLIWorkDir), envEnc,
		string(paramsBytes), strings.TrimSpace(t.Note), t.ID)
	if err != nil {
		return t, err
	}
	res, err := s.GetCustomToolWithSecrets(t.ID)
	if err != nil || res == nil {
		return t, err
	}
	res.HTTPHeaders = nil
	res.CLIEnv = nil
	return *res, nil
}

func (s *Store) DeleteCustomTool(id string) error {
	_, _ = s.db.Exec(`DELETE FROM workspace_bindings WHERE resource_type = 'custom_tool' AND resource_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM custom_tools WHERE id = ?`, id)
	return err
}
