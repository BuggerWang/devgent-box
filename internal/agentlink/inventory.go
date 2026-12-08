package agentlink

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ClientMCPServer struct {
	Name             string   `json:"name"`
	Transport        string   `json:"transport"` // "stdio" | "http"
	URL              string   `json:"url,omitempty"`
	Command          string   `json:"command,omitempty"`
	Args             []string `json:"args,omitempty"`
	EnvKeys          []string `json:"env_keys,omitempty"`
	HeaderKeys       []string `json:"header_keys,omitempty"`
	Disabled         bool     `json:"disabled"`
	IsDevgent        bool     `json:"is_devgent"`
	AlreadyInGateway bool     `json:"already_in_gateway"`
}

type ClientSkillItem struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
	IsDevgent   bool   `json:"is_devgent"`
}

type ClientInventory struct {
	ClientID   string            `json:"client_id"`
	ClientName string            `json:"client_name"`
	Format     string            `json:"format"`
	ConfigPath string            `json:"config_path"`
	SkillDir   string            `json:"skill_dir,omitempty"`
	MCPServers []ClientMCPServer `json:"mcp_servers"`
	Skills     []ClientSkillItem `json:"skills"`
}

type AdoptedMCPPayload struct {
	Name      string
	Transport string
	URL       string
	Command   string
	Args      []string
	Headers   map[string]string
	Env       map[string]string
}

func effectiveRootKey(spec clientSpec) string {
	rk := strings.TrimSpace(spec.RootKey)
	if rk == "" {
		return "mcpServers"
	}
	return rk
}

func parseJSONConfigMap(cfgPath string) (map[string]any, error) {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("parse %s: %w", cfgPath, err)
	}
	if root == nil {
		root = map[string]any{}
	}
	return root, nil
}

func getNestedMap(root map[string]any, dottedKey string) map[string]any {
	parts := strings.Split(dottedKey, ".")
	cur := root
	for _, p := range parts {
		v, ok := cur[p]
		if !ok {
			return nil
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		cur = m
	}
	return cur
}

func parseClientMCPEntry(name string, entry map[string]any) (ClientMCPServer, AdoptedMCPPayload) {
	srv := ClientMCPServer{
		Name:      name,
		IsDevgent: strings.EqualFold(name, ServerKey) || strings.EqualFold(name, LegacyServerKey),
	}
	payload := AdoptedMCPPayload{
		Name:    name,
		Headers: map[string]string{},
		Env:     map[string]string{},
	}

	if d, ok := entry["disabled"].(bool); ok && d {
		srv.Disabled = true
	} else if en, ok := entry["enabled"].(bool); ok && !en {
		srv.Disabled = true
	}

	// Detect URL fields across clients (url, serverUrl, httpUrl)
	urlVal := ""
	for _, k := range []string{"url", "serverUrl", "httpUrl"} {
		if s, ok := entry[k].(string); ok && strings.TrimSpace(s) != "" {
			urlVal = strings.TrimSpace(s)
			break
		}
	}
	cmdVal, _ := entry["command"].(string)
	cmdVal = strings.TrimSpace(cmdVal)

	if urlVal != "" && cmdVal == "" {
		srv.Transport = "http"
		srv.URL = urlVal
		payload.Transport = "http"
		payload.URL = urlVal
	} else {
		srv.Transport = "stdio"
		srv.Command = cmdVal
		payload.Transport = "stdio"
		payload.Command = cmdVal
		if rawArgs, ok := entry["args"].([]any); ok {
			for _, a := range rawArgs {
				if s, ok := a.(string); ok {
					srv.Args = append(srv.Args, s)
					payload.Args = append(payload.Args, s)
				}
			}
		}
	}

	if hdrs, ok := entry["headers"].(map[string]any); ok {
		for k, v := range hdrs {
			srv.HeaderKeys = append(srv.HeaderKeys, k)
			if s, ok := v.(string); ok {
				payload.Headers[k] = s
			}
		}
		sort.Strings(srv.HeaderKeys)
	}
	if envMap, ok := entry["env"].(map[string]any); ok {
		for k, v := range envMap {
			srv.EnvKeys = append(srv.EnvKeys, k)
			if s, ok := v.(string); ok {
				payload.Env[k] = s
			}
		}
		sort.Strings(srv.EnvKeys)
	}
	return srv, payload
}

func extractSkillDescription(mdPath string) string {
	raw, err := os.ReadFile(mdPath)
	if err != nil {
		return ""
	}
	text := string(raw)
	if strings.HasPrefix(text, "---") {
		if end := strings.Index(text[3:], "---"); end > 0 {
			fm := text[3 : 3+end]
			for _, line := range strings.Split(fm, "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(strings.ToLower(trimmed), "description:") {
					val := strings.TrimSpace(trimmed[len("description:"):])
					val = strings.Trim(val, `"'`)
					if len(val) > 160 {
						val = val[:160] + "…"
					}
					return val
				}
			}
		}
	}
	return ""
}

func (l *Linker) InspectClient(clientID string, customs []CustomSpec) (*ClientInventory, error) {
	spec, ok := l.findSpec(clientID, customs)
	if !ok {
		return nil, fmt.Errorf("unknown client %q", clientID)
	}
	cfgPath := l.resolveConfigPath(spec)
	inv := &ClientInventory{
		ClientID:   spec.ID,
		ClientName: spec.Name,
		Format:     spec.Format,
		ConfigPath: cfgPath,
		MCPServers: []ClientMCPServer{},
		Skills:     []ClientSkillItem{},
	}

	// 1. Parse MCP Servers (JSON configs)
	if spec.Format == "json" && cfgPath != "" {
		if root, err := parseJSONConfigMap(cfgPath); err == nil {
			if servers := getNestedMap(root, effectiveRootKey(spec)); servers != nil {
				names := make([]string, 0, len(servers))
				for k := range servers {
					names = append(names, k)
				}
				sort.Strings(names)
				for _, name := range names {
					if entry, ok := servers[name].(map[string]any); ok {
						srv, _ := parseClientMCPEntry(name, entry)
						inv.MCPServers = append(inv.MCPServers, srv)
					}
				}
			}
		}
	}

	// 2. Scan Installed Skills directory
	skillFile := l.resolveSkillPath(spec)
	if skillFile != "" {
		var skillsDir string
		if spec.CursorMDC {
			skillsDir = filepath.Dir(skillFile)
		} else {
			skillsDir = filepath.Dir(filepath.Dir(skillFile))
		}
		inv.SkillDir = skillsDir
		if entries, err := os.ReadDir(skillsDir); err == nil {
			for _, ent := range entries {
				name := ent.Name()
				if strings.HasPrefix(name, ".") {
					continue
				}
				full := filepath.Join(skillsDir, name)
				if ent.IsDir() {
					md := filepath.Join(full, "SKILL.md")
					if _, serr := os.Stat(md); serr == nil {
						inv.Skills = append(inv.Skills, ClientSkillItem{
							Name:        name,
							Path:        md,
							Description: extractSkillDescription(md),
							IsDevgent:   strings.EqualFold(name, ServerKey) || strings.EqualFold(name, LegacyServerKey),
						})
					}
				} else if strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".mdc") {
					inv.Skills = append(inv.Skills, ClientSkillItem{
						Name:        strings.TrimSuffix(strings.TrimSuffix(name, ".mdc"), ".md"),
						Path:        full,
						Description: extractSkillDescription(full),
						IsDevgent:   strings.Contains(strings.ToLower(name), ServerKey) || strings.Contains(strings.ToLower(name), LegacyServerKey),
					})
				}
			}
			sort.Slice(inv.Skills, func(i, j int) bool {
				if inv.Skills[i].IsDevgent != inv.Skills[j].IsDevgent {
					return inv.Skills[i].IsDevgent
				}
				return inv.Skills[i].Name < inv.Skills[j].Name
			})
		}
	}

	return inv, nil
}

func (l *Linker) ToggleClientMCP(clientID, serverName string, enabled bool, customs []CustomSpec) error {
	spec, ok := l.findSpec(clientID, customs)
	if !ok {
		return fmt.Errorf("unknown client %q", clientID)
	}
	if spec.Format != "json" {
		return fmt.Errorf("toggle is currently supported for JSON MCP configs only")
	}
	cfgPath := l.resolveConfigPath(spec)
	root, err := parseJSONConfigMap(cfgPath)
	if err != nil {
		return err
	}
	servers := getNestedMap(root, effectiveRootKey(spec))
	if servers == nil {
		return fmt.Errorf("no MCP servers section found in %s", cfgPath)
	}
	entry, ok := servers[serverName].(map[string]any)
	if !ok {
		return fmt.Errorf("MCP server %q not found in %s", serverName, cfgPath)
	}
	if spec.EnabledFlag {
		entry["enabled"] = enabled
		delete(entry, "disabled")
	} else {
		if enabled {
			delete(entry, "disabled")
		} else {
			entry["disabled"] = true
		}
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cfgPath, append(out, '\n'), 0o644)
}

func (l *Linker) ExtractClientMCPForAdoption(clientID, serverName string, customs []CustomSpec) (*AdoptedMCPPayload, error) {
	spec, ok := l.findSpec(clientID, customs)
	if !ok {
		return nil, fmt.Errorf("unknown client %q", clientID)
	}
	if spec.Format != "json" {
		return nil, fmt.Errorf("adoption is currently supported for JSON MCP configs only")
	}
	cfgPath := l.resolveConfigPath(spec)
	root, err := parseJSONConfigMap(cfgPath)
	if err != nil {
		return nil, err
	}
	servers := getNestedMap(root, effectiveRootKey(spec))
	if servers == nil {
		return nil, fmt.Errorf("no MCP servers section found in %s", cfgPath)
	}
	entry, ok := servers[serverName].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("MCP server %q not found in %s", serverName, cfgPath)
	}
	_, payload := parseClientMCPEntry(serverName, entry)
	if payload.Transport == "http" && payload.URL == "" {
		return nil, fmt.Errorf("server %q has empty URL", serverName)
	}
	if payload.Transport == "stdio" && payload.Command == "" {
		return nil, fmt.Errorf("server %q has empty command", serverName)
	}
	return &payload, nil
}
