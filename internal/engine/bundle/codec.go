package bundle

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/store"
)

const SchemaVersion = "1"

// Bundle is a portable, strictly secret-free .devgent.json workspace/environment blueprint.
type Bundle struct {
	SchemaVersion string            `json:"schema_version"`
	ExportedAt    string            `json:"exported_at"`
	WorkspaceName string            `json:"workspace_name"`
	Environment   *EnvSpec          `json:"environment,omitempty"`
	Services      []ServiceSpec     `json:"services"`
	EnvTemplate   []EnvVarSpec      `json:"env_template"`
	Mounts        []MountSpec       `json:"mounts,omitempty"`
	CodeRules     []CodeRuleSpec    `json:"code_rules,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
}

type EnvSpec struct {
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	ReadOnlyLocked bool   `json:"read_only_locked,omitempty"`
	VerifyCmd      string `json:"verify_cmd,omitempty"`
	HealthURL      string `json:"health_url,omitempty"`
	Note           string `json:"note,omitempty"`
}

type ServiceSpec struct {
	Name        string   `json:"name"`
	Command     string   `json:"command"`
	WorkDir     string   `json:"work_dir,omitempty"`
	EnvName     string   `json:"env_name"`
	Port        int      `json:"port,omitempty"`
	DependsOn   []string `json:"depends_on,omitempty"`
	ReadyProbe  string   `json:"ready_probe,omitempty"`
	AutoRestart bool     `json:"auto_restart,omitempty"`
	Note        string   `json:"note,omitempty"`
}

type EnvVarSpec struct {
	EnvName  string `json:"env_name"`
	Key      string `json:"key"`
	Value    string `json:"value"` // Always {{secret:KEY}} when IsSecret == true
	IsSecret bool   `json:"is_secret"`
}

type MountSpec struct {
	SlotKind    string            `json:"slot_kind"`
	SlotKey     string            `json:"slot_key"`
	TargetType  string            `json:"target_type"`
	TargetAlias string            `json:"target_alias,omitempty"`
	AccessMode  string            `json:"access_mode,omitempty"`
	Config      store.MountConfig `json:"config,omitempty"`
}

type CodeRuleSpec struct {
	ScopeGlob string `json:"scope_glob"`
	Content   string `json:"content"`
}

// ImportReport details what was applied and which local secrets need to be filled in.
type ImportReport struct {
	ServicesUpserted int      `json:"services_upserted"`
	EnvVarsUpserted  int      `json:"env_vars_upserted"`
	RulesUpserted    int      `json:"rules_upserted"`
	MissingSecrets   []string `json:"missing_secrets"`
	EnvironmentSlug  string   `json:"environment_slug,omitempty"`
}

// Export builds a sanitized .devgent.json bundle for a workspace and optional environment.
// All secret env variables are deterministically replaced with {{secret:<KEY>}}.
func Export(st *store.Store, workspaceID, envKey string) (Bundle, error) {
	ws, err := st.GetWorkspace(workspaceID)
	if err != nil || ws == nil {
		return Bundle{}, errors.New("workspace not found")
	}

	b := Bundle{
		SchemaVersion: SchemaVersion,
		ExportedAt:    time.Now().UTC().Format(time.RFC3339),
		WorkspaceName: ws.Name,
		Services:      make([]ServiceSpec, 0),
		EnvTemplate:   make([]EnvVarSpec, 0),
		Mounts:        make([]MountSpec, 0),
		CodeRules:     make([]CodeRuleSpec, 0),
	}

	if env, _ := st.ResolveWorkspaceEnvironment(workspaceID, envKey); env != nil {
		b.Environment = &EnvSpec{
			Slug:           env.Slug,
			Name:           env.Name,
			ReadOnlyLocked: env.ReadOnlyLocked,
			VerifyCmd:      env.VerifyCmd,
			HealthURL:      env.HealthURL,
			Note:           env.Note,
		}
		for _, m := range env.Mounts {
			if !m.Enabled {
				continue
			}
			b.Mounts = append(b.Mounts, MountSpec{
				SlotKind:    m.SlotKind,
				SlotKey:     m.SlotKey,
				TargetType:  m.TargetType,
				TargetAlias: m.TargetAlias,
				AccessMode:  m.AccessMode,
				Config:      m.Config,
			})
		}
	}

	if svcs, err := st.ListProjectServices(workspaceID); err == nil {
		for _, sv := range svcs {
			b.Services = append(b.Services, ServiceSpec{
				Name:        sv.Name,
				Command:     sv.Command,
				WorkDir:     sv.WorkDir,
				EnvName:     sv.EnvName,
				Port:        sv.Port,
				DependsOn:   sv.DependsOn,
				ReadyProbe:  sv.ReadyProbe,
				AutoRestart: sv.AutoRestart,
				Note:        sv.Note,
			})
		}
	}

	// Decrypt only non-secret values; secrets ALWAYS become {{secret:KEY}} placeholders.
	if vars, err := st.ListEnvVars(workspaceID, "", true); err == nil {
		for _, ev := range vars {
			val := ev.Value
			if ev.IsSecret || looksSensitiveKey(ev.VarKey) {
				val = fmt.Sprintf("{{secret:%s}}", ev.VarKey)
			}
			b.EnvTemplate = append(b.EnvTemplate, EnvVarSpec{
				EnvName:  ev.EnvName,
				Key:      ev.VarKey,
				Value:    val,
				IsSecret: ev.IsSecret || looksSensitiveKey(ev.VarKey),
			})
		}
	}

	if rules, err := st.ListCodeRules(workspaceID); err == nil {
		for _, r := range rules {
			b.CodeRules = append(b.CodeRules, CodeRuleSpec{
				ScopeGlob: r.ScopeGlob,
				Content:   r.Content,
			})
		}
	}

	return b, nil
}

// Import idempotently applies a sanitized .devgent.json bundle to workspaceID without clobbering existing secrets.
func Import(st *store.Store, workspaceID string, raw []byte) (ImportReport, error) {
	ws, err := st.GetWorkspace(workspaceID)
	if err != nil || ws == nil {
		return ImportReport{}, errors.New("workspace not found")
	}
	var b Bundle
	if err := json.Unmarshal(raw, &b); err != nil {
		return ImportReport{}, fmt.Errorf("invalid bundle JSON: %w", err)
	}

	rep := ImportReport{MissingSecrets: make([]string, 0)}

	// 1. Upsert services matched by name (preserving existing IDs when re-importing).
	existingSvcs, _ := st.ListProjectServices(workspaceID)
	svcByName := make(map[string]store.ProjectService, len(existingSvcs))
	for _, sv := range existingSvcs {
		svcByName[strings.ToLower(strings.TrimSpace(sv.Name))] = sv
	}
	for _, spec := range b.Services {
		if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Command) == "" {
			continue
		}
		target := store.ProjectService{
			WorkspaceID: workspaceID,
			Name:        strings.TrimSpace(spec.Name),
			Command:     strings.TrimSpace(spec.Command),
			WorkDir:     strings.TrimSpace(spec.WorkDir),
			EnvName:     strings.TrimSpace(spec.EnvName),
			Port:        spec.Port,
			DependsOn:   spec.DependsOn,
			ReadyProbe:  strings.TrimSpace(spec.ReadyProbe),
			AutoRestart: spec.AutoRestart,
			Note:        strings.TrimSpace(spec.Note),
		}
		if cur, ok := svcByName[strings.ToLower(target.Name)]; ok {
			target.ID = cur.ID
			target.CreatedAt = cur.CreatedAt
		}
		if _, err := st.UpsertProjectService(target); err == nil {
			rep.ServicesUpserted++
		}
	}

	// 2. Upsert env template variables (never overwrite an already-populated local secret with a placeholder).
	existingVars, _ := st.ListEnvVars(workspaceID, "", true)
	existingMap := make(map[string]store.EnvVar, len(existingVars))
	for _, ev := range existingVars {
		existingMap[ev.EnvName+"::"+ev.VarKey] = ev
	}
	for _, ev := range b.EnvTemplate {
		key := strings.TrimSpace(ev.Key)
		if key == "" {
			continue
		}
		envName := strings.TrimSpace(ev.EnvName)
		if envName == "" {
			envName = "dev"
		}
		isPlaceholder := strings.HasPrefix(strings.TrimSpace(ev.Value), "{{secret:") && strings.HasSuffix(strings.TrimSpace(ev.Value), "}}")
		if isPlaceholder {
			if cur, exists := existingMap[envName+"::"+key]; exists && strings.TrimSpace(cur.Value) != "" && !strings.HasPrefix(cur.Value, "{{secret:") {
				continue
			}
			rep.MissingSecrets = append(rep.MissingSecrets, fmt.Sprintf("%s/%s", envName, key))
			if _, err := st.UpsertEnvVar(store.EnvVar{
				WorkspaceID: workspaceID,
				EnvName:     envName,
				VarKey:      key,
				Value:       "",
				IsSecret:    true,
			}); err == nil {
				rep.EnvVarsUpserted++
			}
			continue
		}
		if _, err := st.UpsertEnvVar(store.EnvVar{
			WorkspaceID: workspaceID,
			EnvName:     envName,
			VarKey:      key,
			Value:       ev.Value,
			IsSecret:    ev.IsSecret,
		}); err == nil {
			rep.EnvVarsUpserted++
		}
	}

	// 3. Upsert code rules (deduplicated by scope + content).
	existingRules, _ := st.ListCodeRules(workspaceID)
	ruleSet := make(map[string]bool, len(existingRules))
	for _, r := range existingRules {
		ruleSet[r.ScopeGlob+"::"+r.Content] = true
	}
	for _, r := range b.CodeRules {
		glob := strings.TrimSpace(r.ScopeGlob)
		content := strings.TrimSpace(r.Content)
		if content == "" || ruleSet[glob+"::"+content] {
			continue
		}
		if _, err := st.CreateCodeRule(store.CodeRule{
			WorkspaceID: workspaceID,
			ScopeGlob:   glob,
			Content:     content,
		}); err == nil {
			ruleSet[glob+"::"+content] = true
			rep.RulesUpserted++
		}
	}

	if b.Environment != nil {
		rep.EnvironmentSlug = b.Environment.Slug
	}
	return rep, nil
}

func looksSensitiveKey(key string) bool {
	up := strings.ToUpper(strings.TrimSpace(key))
	for _, tok := range []string{"SECRET", "PASSWORD", "PASSWD", "TOKEN", "API_KEY", "APIKEY", "PRIVATE_KEY", "DSN"} {
		if strings.Contains(up, tok) {
			return true
		}
	}
	return false
}
