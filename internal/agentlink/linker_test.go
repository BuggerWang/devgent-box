package agentlink

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSurgicalJSONLinkAndUnlink(t *testing.T) {
	home := t.TempDir()
	cursorDir := filepath.Join(home, ".cursor")
	if err := os.MkdirAll(cursorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{
  "mcpServers": {
    "other-server": {
      "command": "npx",
      "args": ["-y", "something"]
    }
  },
  "customFlag": true
}`
	cfgPath := filepath.Join(cursorDir, "mcp.json")
	if err := os.WriteFile(cfgPath, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	l := NewLinkerWithHome(home)
	st, err := l.Link("cursor", "http://127.0.0.1:7420/mcp", "lh_test_token_123", true)
	if err != nil {
		t.Fatalf("Link failed: %v", err)
	}
	if !st.Linked || !st.SkillInstalled || st.LinkedURL != "http://127.0.0.1:7420/mcp" {
		t.Fatalf("unexpected linked status: %+v", st)
	}

	// Ensure unrelated keys and other MCP servers are untouched
	raw, _ := os.ReadFile(cfgPath)
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid json after link: %v", err)
	}
	if parsed["customFlag"] != true {
		t.Fatalf("customFlag lost after surgical patch")
	}
	servers := parsed["mcpServers"].(map[string]any)
	if _, ok := servers["other-server"]; !ok {
		t.Fatalf("other-server lost after surgical patch")
	}
	if _, ok := servers[ServerKey]; !ok {
		t.Fatalf("devgent-box not added")
	}

	// Backup should exist
	if !fileExists(cfgPath + ".devgent.bak") {
		t.Fatalf("expected backup file to be created")
	}

	// Unlink cleanly
	st2, err := l.Unlink("cursor", true)
	if err != nil {
		t.Fatalf("Unlink failed: %v", err)
	}
	if st2.Linked || st2.SkillInstalled {
		t.Fatalf("expected unlinked status: %+v", st2)
	}
	raw2, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(raw2), "other-server") {
		t.Fatalf("other-server should survive unlink")
	}
	if strings.Contains(string(raw2), ServerKey) {
		t.Fatalf("devgent-box should be removed")
	}
}

func TestSurgicalTOMLPreservesComments(t *testing.T) {
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	orig := `# User codex configuration
model = "o3"

# Existing server comment
[mcp_servers.context7]
command = "npx"
`
	cfgPath := filepath.Join(codexDir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}

	l := NewLinkerWithHome(home)
	st, err := l.Link("codex", "http://127.0.0.1:7420/mcp", "lh_codex_999", true)
	if err != nil {
		t.Fatalf("Link codex failed: %v", err)
	}
	if !st.Linked || !st.SkillInstalled {
		t.Fatalf("expected codex linked & skill installed: %+v", st)
	}

	afterLink, _ := os.ReadFile(cfgPath)
	txt := string(afterLink)
	if !strings.Contains(txt, "# User codex configuration") || !strings.Contains(txt, "# Existing server comment") {
		t.Fatalf("TOML comments were stripped!\n%s", txt)
	}
	if !strings.Contains(txt, `[mcp_servers.devgent-box]`) || !strings.Contains(txt, "Bearer lh_codex_999") {
		t.Fatalf("missing devgent-box TOML section:\n%s", txt)
	}

	// Re-linking with new token should replace cleanly without duplicating sections
	_, err = l.Link("codex", "http://127.0.0.1:7420/mcp", "lh_codex_new", false)
	if err != nil {
		t.Fatalf("Re-link failed: %v", err)
	}
	afterRelink, _ := os.ReadFile(cfgPath)
	if strings.Count(string(afterRelink), "[mcp_servers.devgent-box]") != 1 {
		t.Fatalf("duplicated TOML sections:\n%s", string(afterRelink))
	}

	// Unlink preserves original comments & sections
	st2, err := l.Unlink("codex", false)
	if err != nil {
		t.Fatalf("Unlink codex failed: %v", err)
	}
	if st2.Linked {
		t.Fatalf("expected codex unlinked")
	}
	afterUnlink, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(afterUnlink), "# User codex configuration") || !strings.Contains(string(afterUnlink), "[mcp_servers.context7]") {
		t.Fatalf("original TOML lost on unlink:\n%s", string(afterUnlink))
	}
	if strings.Contains(string(afterUnlink), "devgent-box") {
		t.Fatalf("devgent-box section still present after unlink:\n%s", string(afterUnlink))
	}
}

func TestVSCodeAndWindsurfNativeSchemas(t *testing.T) {
	home := t.TempDir()
	l := NewLinkerWithHome(home)

	stVS, err := l.Link("vscode", "http://127.0.0.1:7420/mcp", "lh_vs_1", false)
	if err != nil || !stVS.Linked {
		t.Fatalf("vscode link failed: %v %+v", err, stVS)
	}
	rawVS, _ := os.ReadFile(stVS.ConfigPath)
	if !strings.Contains(string(rawVS), `"servers"`) || !strings.Contains(string(rawVS), `"type": "http"`) {
		t.Fatalf("expected VS Code native servers schema, got:\n%s", string(rawVS))
	}

	stWS, err := l.Link("windsurf", "http://127.0.0.1:7420/mcp", "lh_ws_1", false)
	if err != nil || !stWS.Linked {
		t.Fatalf("windsurf link failed: %v %+v", err, stWS)
	}
	rawWS, _ := os.ReadFile(stWS.ConfigPath)
	if !strings.Contains(string(rawWS), `"serverUrl"`) {
		t.Fatalf("expected Windsurf native serverUrl field, got:\n%s", string(rawWS))
	}
}

func TestAntigravityPiGrokAndExternalRegistry(t *testing.T) {
	home := t.TempDir()
	// Create a random generic ~/.config/mcp/mcp.json to verify it is NOT falsely detected
	randomDir := filepath.Join(home, ".config", "mcp")
	_ = os.MkdirAll(randomDir, 0o755)
	_ = os.WriteFile(filepath.Join(randomDir, "mcp.json"), []byte(`{"mcpServers":{"foo":{"command":"echo"}}}`), 0o600)

	// Create an external hot-reloaded registry entry under ~/.devgent-box/agents_registry.json
	hubDir := filepath.Join(home, ".devgent-box")
	_ = os.MkdirAll(hubDir, 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".myagent"), 0o755)
	_ = os.WriteFile(filepath.Join(hubDir, "agents_registry.json"), []byte(`[{"id":"myagent","name":"MyAgent","format":"json","config_rel":".myagent/mcp.json","detect_dirs":[".myagent"],"root_key":"mcpServers","url_field":"url"}]`), 0o600)

	l := NewLinkerWithHome(home)

	// 1. Antigravity uses serverUrl
	stAgy, err := l.Link("antigravity", "http://127.0.0.1:7420/mcp", "lh_agy_1", true)
	if err != nil || !stAgy.Linked || !stAgy.SkillInstalled {
		t.Fatalf("antigravity link failed: %v %+v", err, stAgy)
	}
	rawAgy, _ := os.ReadFile(stAgy.ConfigPath)
	if !strings.Contains(string(rawAgy), `"serverUrl"`) {
		t.Fatalf("expected Antigravity serverUrl, got:\n%s", string(rawAgy))
	}

	// 2. Pi uses enabled: true
	stPi, err := l.Link("pi", "http://127.0.0.1:7420/mcp", "lh_pi_1", false)
	if err != nil || !stPi.Linked {
		t.Fatalf("pi link failed: %v %+v", err, stPi)
	}
	rawPi, _ := os.ReadFile(stPi.ConfigPath)
	if !strings.Contains(string(rawPi), `"enabled": true`) {
		t.Fatalf("expected Pi enabled:true, got:\n%s", string(rawPi))
	}

	// 3. Grok Build uses TOML
	stGrok, err := l.Link("grok-build", "http://127.0.0.1:7420/mcp", "lh_grok_1", false)
	if err != nil || !stGrok.Linked {
		t.Fatalf("grok-build link failed: %v %+v", err, stGrok)
	}
	rawGrok, _ := os.ReadFile(stGrok.ConfigPath)
	if !strings.Contains(string(rawGrok), `[mcp_servers.devgent-box]`) {
		t.Fatalf("expected Grok TOML section, got:\n%s", string(rawGrok))
	}

	// 4. Verify external registry entry detected & random ~/.config/mcp/mcp.json NOT falsely detected
	all := l.DetectAll()
	foundMyAgent := false
	for _, c := range all {
		if strings.Contains(c.ConfigPath, filepath.Join(".config", "mcp", "mcp.json")) {
			t.Fatalf("unexpected false-positive detection of generic .config/mcp/mcp.json: %+v", c)
		}
		if c.ID == "myagent" && c.Detected {
			foundMyAgent = true
		}
	}
	if !foundMyAgent {
		t.Fatalf("expected external registry entry myagent to be detected")
	}
}

func TestCrossPlatformPathsDarwinAndWindows(t *testing.T) {
	home := t.TempDir()

	darwinLinker := &Linker{homeDir: home, goos: "darwin", skipBin: true}
	vsMac, ok := darwinLinker.findSpec("vscode", nil)
	if !ok {
		t.Fatal("vscode spec missing")
	}
	macPath := darwinLinker.resolveConfigPath(vsMac)
	if !strings.Contains(macPath, filepath.Join("Library", "Application Support", "Code", "User", "mcp.json")) {
		t.Fatalf("unexpected macOS vscode path: %s", macPath)
	}

	winLinker := &Linker{homeDir: home, goos: "windows", skipBin: true}
	cdWin, ok := winLinker.findSpec("claude-desktop", nil)
	if !ok {
		t.Fatal("claude-desktop spec missing")
	}
	winPath := winLinker.resolveConfigPath(cdWin)
	if !strings.Contains(winPath, filepath.Join("AppData", "Roaming", "Claude", "claude_desktop_config.json")) {
		t.Fatalf("unexpected Windows claude-desktop path: %s", winPath)
	}
}

func TestClientInventoryToggleAndAdoption(t *testing.T) {
	home := t.TempDir()
	l := NewLinkerWithHome(home)

	// Seed Antigravity mcp_config.json with Devgent Box + a third-party stdio MCP + a skill
	cfgDir := filepath.Join(home, ".gemini", "config")
	if err := os.MkdirAll(filepath.Join(cfgDir, "skills", "custom-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgJSON := `{
  "mcpServers": {
    "devgent-box": { "serverUrl": "http://127.0.0.1:7420/mcp" },
    "github": { "command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"], "env": { "GITHUB_TOKEN": "ghp_secret" } }
  }
}`
	if err := os.WriteFile(filepath.Join(cfgDir, "mcp_config.json"), []byte(cfgJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "skills", "custom-skill", "SKILL.md"), []byte("---\ndescription: Custom test skill\n---\n# Hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	inv, err := l.InspectClient("antigravity", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.MCPServers) != 2 || len(inv.Skills) != 1 {
		t.Fatalf("expected 2 MCP servers & 1 skill, got %+v", inv)
	}
	if inv.Skills[0].Description != "Custom test skill" {
		t.Fatalf("expected parsed frontmatter description, got %q", inv.Skills[0].Description)
	}

	// Extract secrets server-side for adoption
	adopted, err := l.ExtractClientMCPForAdoption("antigravity", "github", nil)
	if err != nil {
		t.Fatal(err)
	}
	if adopted.Command != "npx" || adopted.Env["GITHUB_TOKEN"] != "ghp_secret" {
		t.Fatalf("unexpected adopted payload: %+v", adopted)
	}

	// Disable third-party MCP cleanly inside client config
	if err := l.ToggleClientMCP("antigravity", "github", false, nil); err != nil {
		t.Fatal(err)
	}
	inv2, err := l.InspectClient("antigravity", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range inv2.MCPServers {
		if s.Name == "github" && !s.Disabled {
			t.Fatalf("expected github to be marked disabled after toggle")
		}
	}
}
