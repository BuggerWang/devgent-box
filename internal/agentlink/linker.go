package agentlink

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/BuggerWang/devgent-box/skills"
)

//go:embed registry.json
var embeddedRegistryJSON []byte

const (
	ServerKey       = "devgent-box"
	LegacyServerKey = "loreline-hub"
)

type ClientStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Format         string `json:"format"` // json | toml
	Source         string `json:"source"` // builtin | registry | custom
	Detected       bool   `json:"detected"`
	Linked         bool   `json:"linked"`
	SkillInstalled bool   `json:"skill_installed"`
	ConfigPath     string `json:"config_path"`
	SkillPath      string `json:"skill_path"`
	LinkedURL      string `json:"linked_url,omitempty"`
}

// CustomSpec allows user-defined MCP config adapters stored in SQLite.
type CustomSpec struct {
	ID          string
	Name        string
	Format      string // json | toml
	ConfigPath  string
	RootKey     string
	URLField    string
	TypeValue   string
	SkillPath   string
	EnabledFlag bool
}

type clientSpec struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Format            string   `json:"format"`
	Source            string   `json:"source,omitempty"`
	BinaryName        string   `json:"binary_name,omitempty"`
	ConfigRel         string   `json:"config_rel,omitempty"`
	ConfigRelDarwin   string   `json:"config_rel_darwin,omitempty"`
	ConfigRelWindows  string   `json:"config_rel_windows,omitempty"`
	AbsConfig         string   `json:"abs_config,omitempty"`
	DetectDirs        []string `json:"detect_dirs,omitempty"`
	DetectDirsDarwin  []string `json:"detect_dirs_darwin,omitempty"`
	DetectDirsWindows []string `json:"detect_dirs_windows,omitempty"`
	SkillRel          string   `json:"skill_rel,omitempty"`
	AbsSkill          string   `json:"abs_skill,omitempty"`
	RootKey           string   `json:"root_key,omitempty"`
	URLField          string   `json:"url_field,omitempty"`
	TypeValue         string   `json:"type_value,omitempty"`
	EnabledFlag       bool     `json:"enabled_flag,omitempty"`
	CursorMDC         bool     `json:"cursor_mdc,omitempty"`
}

var builtinSpecs []clientSpec

func init() {
	_ = json.Unmarshal(embeddedRegistryJSON, &builtinSpecs)
	for i := range builtinSpecs {
		if builtinSpecs[i].Source == "" {
			builtinSpecs[i].Source = "builtin"
		}
	}
}

// Linker detects local coding agents accurately from the built-in 30+ agent dictionary
// (plus optional hot-reloaded ~/.loreline-hub/agents_registry.json and user custom adapters)
// and surgically patches their MCP config files without blind scanning false positives.
type Linker struct {
	homeDir string
	goos    string
	skipBin bool // for deterministic unit tests
}

func NewDefaultLinker() *Linker {
	home, _ := os.UserHomeDir()
	return &Linker{homeDir: home, goos: runtime.GOOS}
}

func NewLinkerWithHome(homeDir string) *Linker {
	return &Linker{homeDir: homeDir, goos: runtime.GOOS, skipBin: true}
}

func (l *Linker) targetOS() string {
	if l.goos != "" {
		return l.goos
	}
	return runtime.GOOS
}

func (l *Linker) resolveRelPath(rel string) string {
	rel = strings.TrimSpace(rel)
	if strings.HasPrefix(rel, "$APPDATA/") {
		tail := filepath.FromSlash(strings.TrimPrefix(rel, "$APPDATA/"))
		if l.targetOS() == "windows" {
			if ad := strings.TrimSpace(os.Getenv("APPDATA")); ad != "" && !l.skipBin {
				return filepath.Join(ad, tail)
			}
		}
		return filepath.Join(l.homeDir, "AppData", "Roaming", tail)
	}
	return filepath.Join(l.homeDir, filepath.FromSlash(rel))
}

func (l *Linker) resolveConfigPath(spec clientSpec) string {
	if spec.AbsConfig != "" {
		return expandHomeDir(l.homeDir, spec.AbsConfig)
	}
	rel := spec.ConfigRel
	switch l.targetOS() {
	case "darwin":
		if spec.ConfigRelDarwin != "" {
			rel = spec.ConfigRelDarwin
		}
	case "windows":
		if spec.ConfigRelWindows != "" {
			rel = spec.ConfigRelWindows
		}
	}
	return l.resolveRelPath(rel)
}

func (l *Linker) resolveDetectDirs(spec clientSpec) []string {
	switch l.targetOS() {
	case "darwin":
		if len(spec.DetectDirsDarwin) > 0 {
			return spec.DetectDirsDarwin
		}
	case "windows":
		if len(spec.DetectDirsWindows) > 0 {
			return spec.DetectDirsWindows
		}
	}
	return spec.DetectDirs
}

func (l *Linker) resolveSkillPath(spec clientSpec) string {
	if spec.AbsSkill != "" {
		return expandHomeDir(l.homeDir, spec.AbsSkill)
	}
	if spec.SkillRel == "" {
		return ""
	}
	return l.resolveRelPath(spec.SkillRel)
}

func expandHomeDir(home, p string) string {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") && home != "" {
		return filepath.Join(home, p[2:])
	}
	return p
}

// loadExternalRegistry optionally loads ~/.devgent-box/agents_registry.json (with fallback to ~/.loreline-hub)
// so the agent dictionary can be refreshed or extended without recompiling the binary.
func (l *Linker) loadExternalRegistry() []clientSpec {
	if l.homeDir == "" {
		return nil
	}
	var raw []byte
	for _, dir := range []string{".devgent-box", ".loreline-hub"} {
		p := filepath.Join(l.homeDir, dir, "agents_registry.json")
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			raw = b
			break
		}
	}
	if len(raw) == 0 {
		return nil
	}
	var extra []clientSpec
	if err := json.Unmarshal(raw, &extra); err != nil {
		return nil
	}
	for i := range extra {
		if extra[i].Source == "" {
			extra[i].Source = "registry"
		}
	}
	return extra
}

func (l *Linker) allSpecs(customs []CustomSpec) []clientSpec {
	byID := map[string]int{}
	specs := make([]clientSpec, 0, len(builtinSpecs)+len(customs))

	addOrReplace := func(s clientSpec) {
		key := strings.ToLower(s.ID)
		if idx, exists := byID[key]; exists {
			specs[idx] = s
			return
		}
		byID[key] = len(specs)
		specs = append(specs, s)
	}

	for _, s := range builtinSpecs {
		addOrReplace(s)
	}
	for _, s := range l.loadExternalRegistry() {
		addOrReplace(s)
	}
	for _, c := range customs {
		fmtKind := strings.ToLower(strings.TrimSpace(c.Format))
		if fmtKind != "toml" {
			fmtKind = "json"
		}
		rk := strings.TrimSpace(c.RootKey)
		if rk == "" {
			rk = "mcpServers"
		}
		uf := strings.TrimSpace(c.URLField)
		if uf == "" {
			uf = "url"
		}
		addOrReplace(clientSpec{
			ID:          c.ID,
			Name:        c.Name,
			Format:      fmtKind,
			Source:      "custom",
			AbsConfig:   c.ConfigPath,
			AbsSkill:    c.SkillPath,
			RootKey:     rk,
			URLField:    uf,
			TypeValue:   c.TypeValue,
			EnabledFlag: c.EnabledFlag,
		})
	}
	return specs
}

func (l *Linker) findSpec(id string, customs []CustomSpec) (clientSpec, bool) {
	for _, s := range l.allSpecs(customs) {
		if strings.EqualFold(s.ID, id) {
			return s, true
		}
	}
	return clientSpec{}, false
}

func (l *Linker) DetectAll() []ClientStatus {
	return l.DetectAllWithCustom(nil)
}

func (l *Linker) DetectAllWithCustom(customs []CustomSpec) []ClientStatus {
	specs := l.allSpecs(customs)
	out := make([]ClientStatus, 0, len(specs))
	for _, spec := range specs {
		out = append(out, l.inspect(spec))
	}
	// Sort: linked first -> detected -> dictionary order
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Linked != out[j].Linked {
			return out[i].Linked
		}
		if out[i].Detected != out[j].Detected {
			return out[i].Detected
		}
		return false
	})
	return out
}

func (l *Linker) inspect(spec clientSpec) ClientStatus {
	cfgPath := l.resolveConfigPath(spec)
	skillPath := l.resolveSkillPath(spec)

	detected := fileExists(cfgPath)
	if !detected {
		for _, dd := range l.resolveDetectDirs(spec) {
			if dd != "" && dirExists(l.resolveRelPath(dd)) {
				detected = true
				break
			}
		}
	}
	if !detected && spec.Source == "custom" {
		detected = dirExists(filepath.Dir(cfgPath))
	}
	if !detected && !l.skipBin && spec.BinaryName != "" {
		if _, err := exec.LookPath(spec.BinaryName); err == nil {
			detected = true
		}
	}

	linked, linkedURL := false, ""
	if spec.Format == "json" {
		linked, linkedURL = inspectJSONConfig(cfgPath, spec)
	} else {
		linked, linkedURL = inspectTOMLConfig(cfgPath)
	}

	src := spec.Source
	if src == "" {
		src = "builtin"
	}

	return ClientStatus{
		ID:             spec.ID,
		Name:           spec.Name,
		Format:         spec.Format,
		Source:         src,
		Detected:       detected,
		Linked:         linked,
		SkillInstalled: skillPath != "" && fileExists(skillPath),
		ConfigPath:     cfgPath,
		SkillPath:      skillPath,
		LinkedURL:      linkedURL,
	}
}

func (l *Linker) Link(clientID, mcpURL, token string, syncSkill bool) (ClientStatus, error) {
	return l.LinkWithCustom(clientID, mcpURL, token, syncSkill, nil)
}

func (l *Linker) LinkWithCustom(clientID, mcpURL, token string, syncSkill bool, customs []CustomSpec) (ClientStatus, error) {
	return l.LinkWithSkill(clientID, mcpURL, token, syncSkill, "", customs)
}

func (l *Linker) LinkWithSkill(clientID, mcpURL, token string, syncSkill bool, skillOverride string, customs []CustomSpec) (ClientStatus, error) {
	spec, ok := l.findSpec(clientID, customs)
	if !ok {
		return ClientStatus{}, fmt.Errorf("unsupported agent client %q", clientID)
	}
	mcpURL = strings.TrimSpace(mcpURL)
	if mcpURL == "" {
		return ClientStatus{}, fmt.Errorf("mcp_url is required")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return ClientStatus{}, fmt.Errorf("bearer token is required")
	}

	cfgPath := l.resolveConfigPath(spec)
	var err error
	if spec.Format == "json" {
		err = patchJSONLink(cfgPath, spec, mcpURL, token)
	} else {
		err = patchTOMLLink(cfgPath, mcpURL, token)
	}
	if err != nil {
		return ClientStatus{}, err
	}

	if syncSkill {
		if err := l.writeSkillForSpec(spec, skillOverride); err != nil {
			return ClientStatus{}, err
		}
	}
	return l.inspect(spec), nil
}

func (l *Linker) writeSkillForSpec(spec clientSpec, skillOverride string) error {
	skillPath := l.resolveSkillPath(spec)
	if skillPath == "" {
		return nil
	}
	content := strings.TrimSpace(skillOverride)
	if content == "" {
		content = skills.OfficialSkillMarkdown
	}
	if spec.CursorMDC {
		content = "---\ndescription: Devgent Box local MCP gateway playbook (CodeGraph, Plans, DB, Redis, ES/Solr, SSH, Docker, Runbooks)\nalwaysApply: false\n---\n\n" + content
	}
	if err := writeAtomic(skillPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("sync skill file: %w", err)
	}
	return nil
}

// SyncAllLinkedSkills refreshes SKILL.md across every currently linked Agent client.
func (l *Linker) SyncAllLinkedSkills(skillOverride string, customs []CustomSpec) (synced []string, failed []string) {
	synced = make([]string, 0)
	failed = make([]string, 0)
	for _, spec := range l.allSpecs(customs) {
		st := l.inspect(spec)
		if !st.Linked || st.SkillPath == "" {
			continue
		}
		if err := l.writeSkillForSpec(spec, skillOverride); err != nil {
			failed = append(failed, st.Name+": "+err.Error())
		} else {
			synced = append(synced, st.Name)
		}
	}
	return synced, failed
}

func (l *Linker) Unlink(clientID string, removeSkill bool) (ClientStatus, error) {
	return l.UnlinkWithCustom(clientID, removeSkill, nil)
}

func (l *Linker) UnlinkWithCustom(clientID string, removeSkill bool, customs []CustomSpec) (ClientStatus, error) {
	spec, ok := l.findSpec(clientID, customs)
	if !ok {
		return ClientStatus{}, fmt.Errorf("unsupported agent client %q", clientID)
	}
	cfgPath := l.resolveConfigPath(spec)
	if fileExists(cfgPath) {
		var err error
		if spec.Format == "json" {
			err = patchJSONUnlink(cfgPath, spec)
		} else {
			err = patchTOMLUnlink(cfgPath)
		}
		if err != nil {
			return ClientStatus{}, err
		}
	}
	if removeSkill {
		if skillPath := l.resolveSkillPath(spec); skillPath != "" {
			_ = os.Remove(skillPath)
		}
	}
	return l.inspect(spec), nil
}

// --- JSON Surgical Patcher ---

func rootKeyFor(spec clientSpec) string {
	if spec.RootKey != "" {
		return spec.RootKey
	}
	return "mcpServers"
}

func inspectJSONConfig(cfgPath string, spec clientSpec) (bool, string) {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return false, ""
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return false, ""
	}
	servers, ok := root[rootKeyFor(spec)].(map[string]any)
	if !ok {
		return false, ""
	}
	entry, exists := servers[ServerKey].(map[string]any)
	if !exists {
		entry, exists = servers[LegacyServerKey].(map[string]any)
	}
	if !exists {
		return false, ""
	}
	for _, field := range []string{spec.URLField, "url", "httpUrl", "serverUrl"} {
		if u, ok := entry[field].(string); ok && u != "" {
			return true, u
		}
	}
	return true, ""
}

func patchJSONLink(cfgPath string, spec clientSpec, mcpURL, token string) error {
	root := map[string]any{}
	if raw, err := os.ReadFile(cfgPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &root); err != nil {
			return fmt.Errorf("parse existing JSON config %s: %w", cfgPath, err)
		}
	}
	rk := rootKeyFor(spec)
	servers, ok := root[rk].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	urlField := spec.URLField
	if urlField == "" {
		urlField = "url"
	}
	entry := map[string]any{
		urlField: mcpURL,
		"headers": map[string]string{
			"Authorization": "Bearer " + token,
		},
	}
	if spec.TypeValue != "" {
		entry["type"] = spec.TypeValue
	}
	if spec.EnabledFlag {
		entry["enabled"] = true
	}
	delete(servers, LegacyServerKey)
	servers[ServerKey] = entry
	root[rk] = servers

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	return writeAtomicWithBackup(cfgPath, encoded, 0o600)
}

func patchJSONUnlink(cfgPath string, spec clientSpec) error {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return fmt.Errorf("parse existing JSON config %s: %w", cfgPath, err)
	}
	rk := rootKeyFor(spec)
	if servers, ok := root[rk].(map[string]any); ok {
		delete(servers, ServerKey)
		delete(servers, LegacyServerKey)
		root[rk] = servers
	}
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	return writeAtomicWithBackup(cfgPath, encoded, 0o600)
}

// --- TOML Surgical Patcher (Preserves all comments and unrelated sections) ---

var (
	tomlSectionHeaderRx = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*(?:#.*)?$`)
	tomlURLRx           = regexp.MustCompile(`^\s*url\s*=\s*"([^"]+)"`)
)

func isDevgentTOMLSection(header string) bool {
	h := strings.TrimSpace(header)
	for _, key := range []string{ServerKey, LegacyServerKey} {
		if h == "mcp_servers."+key ||
			h == `mcp_servers."`+key+`"` ||
			strings.HasPrefix(h, "mcp_servers."+key+".") ||
			strings.HasPrefix(h, `mcp_servers."`+key+`".`) {
			return true
		}
	}
	return false
}

func inspectTOMLConfig(cfgPath string) (bool, string) {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return false, ""
	}
	inTarget := false
	found := false
	foundURL := ""
	for _, line := range strings.Split(string(raw), "\n") {
		if m := tomlSectionHeaderRx.FindStringSubmatch(line); m != nil {
			inTarget = isDevgentTOMLSection(m[1])
			if inTarget {
				found = true
			}
			continue
		}
		if inTarget && foundURL == "" {
			if m := tomlURLRx.FindStringSubmatch(line); m != nil {
				foundURL = m[1]
			}
		}
	}
	return found, foundURL
}

func stripDevgentTOMLSections(content string) string {
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	skip := false
	for _, line := range lines {
		if m := tomlSectionHeaderRx.FindStringSubmatch(line); m != nil {
			skip = isDevgentTOMLSection(m[1])
			if skip {
				continue
			}
		}
		if !skip {
			out = append(out, line)
		}
	}
	cleaned := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if cleaned != "" {
		cleaned += "\n"
	}
	return cleaned
}

func patchTOMLLink(cfgPath, mcpURL, token string) error {
	existing := ""
	if raw, err := os.ReadFile(cfgPath); err == nil {
		existing = string(raw)
	}
	base := stripDevgentTOMLSections(existing)
	block := fmt.Sprintf(
		"[mcp_servers.%s]\nurl = %q\n\n[mcp_servers.%s.http_headers]\nAuthorization = %q\n",
		ServerKey, mcpURL, ServerKey, "Bearer "+token,
	)
	var finalContent string
	if strings.TrimSpace(base) == "" {
		finalContent = block
	} else {
		finalContent = strings.TrimRight(base, "\n") + "\n\n" + block
	}
	return writeAtomicWithBackup(cfgPath, []byte(finalContent), 0o600)
}

func patchTOMLUnlink(cfgPath string) error {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	cleaned := stripDevgentTOMLSections(string(raw))
	return writeAtomicWithBackup(cfgPath, []byte(cleaned), 0o600)
}

// --- Filesystem Helpers ---

func writeAtomicWithBackup(target string, data []byte, perm os.FileMode) error {
	if fileExists(target) {
		bak := target + ".devgent.bak"
		if !fileExists(bak) {
			if orig, err := os.ReadFile(target); err == nil {
				_ = os.WriteFile(bak, orig, 0o600)
			}
		}
	}
	return writeAtomic(target, data, perm)
}

func writeAtomic(target string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", target, os.Getpid())
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
