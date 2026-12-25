package mcp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

// envBelongsToOtherWorkspace reports whether env is explicitly scoped to a different repository workspace.
func envBelongsToOtherWorkspace(env *store.ResolvedEnvironment, wsID string) bool {
	if env == nil || wsID == "" {
		return false
	}
	if store.EnvironmentMatchesWorkspace(env, wsID) {
		return false
	}
	if env.WorkspaceID != "" && env.WorkspaceID != wsID {
		return true
	}
	for _, m := range env.Mounts {
		if m.Enabled && m.SlotKind == "code_repo" && m.TargetID != "" && m.TargetID != wsID {
			return true
		}
	}
	return false
}

// resolveCallEnvironment resolves the target workspace and active (or explicitly requested `env`) ResolvedEnvironment.
func (s *Server) resolveCallEnvironment(c ToolCallContext) (*store.Workspace, *store.ResolvedEnvironment, error) {
	ws := s.resolveWorkspace(c)
	envArg := strings.TrimSpace(argStr(c.Args, "env"))
	explicitEnv := envArg != ""
	if envArg == "" {
		envArg = s.getSessionEnv(c)
	}
	if ws != nil {
		resolved, err := s.store.ResolveWorkspaceEnvironment(ws.ID, envArg)
		if err == nil && resolved != nil {
			return ws, resolved, nil
		}
		// Try global / cross-repo environment lookup.
		// When no explicit/session env was requested, never leak an environment bound to a different repository.
		if gEnv, gErr := s.store.ResolveGlobalEnvironment(envArg, ws.ID); gErr == nil && gEnv != nil {
			if envArg != "" || !envBelongsToOtherWorkspace(gEnv, ws.ID) {
				return ws, gEnv, nil
			}
		}
		if explicitEnv {
			return ws, nil, err
		}
		resolved, _ = s.store.ResolveWorkspaceEnvironment(ws.ID, "")
		return ws, resolved, nil
	}
	// No cwd/workspace explicitly passed: resolve global environment if specified or session-bound
	if envArg != "" {
		gEnv, gErr := s.store.ResolveGlobalEnvironment(envArg, "")
		if gErr != nil {
			if explicitEnv {
				return nil, nil, gErr
			}
			return nil, nil, nil
		}
		if pid := store.PrimaryWorkspaceIDForEnv(gEnv); pid != "" {
			ws, _ = s.store.GetWorkspace(pid)
		}
		return ws, gEnv, nil
	}
	return nil, nil, nil
}

type resolvedDBRoute struct {
	Config       *store.DatabaseConfig
	OrigReadOnly bool
	Schema       string
	KeyPrefix    string
	Guardrail    policy.GuardrailSpec
	EnvSlug      string
}

func (s *Server) resolveEnvDBRoute(c ToolCallContext, alias, schema string, wantRedis bool) (resolvedDBRoute, error) {
	var route resolvedDBRoute
	ws, env, err := s.resolveCallEnvironment(c)
	if err != nil {
		return route, err
	}

	targetType := "database"
	if wantRedis {
		targetType = "redis"
	}

	var matchedMount *store.EnvironmentMount
	var cfg *store.DatabaseConfig

	if env != nil {
		route.EnvSlug = env.Slug
		if alias == "" {
			for i := range env.Mounts {
				m := &env.Mounts[i]
				if !m.Enabled || m.SlotKind != "datastore" || m.TargetType != targetType {
					continue
				}
				if m.IsDefault || cfg == nil {
					if cand, gErr := s.store.GetDatabaseWithSecret(m.TargetID); gErr == nil && cand != nil {
						cfg = cand
						matchedMount = m
						if m.IsDefault {
							break
						}
					}
				}
			}
		} else {
			// First match semantic mount role / slot_key inside the active environment
			for i := range env.Mounts {
				m := &env.Mounts[i]
				if m.Enabled && m.SlotKind == "datastore" && m.TargetType == targetType && strings.EqualFold(m.SlotKey, alias) {
					if cand, gErr := s.store.GetDatabaseWithSecret(m.TargetID); gErr == nil && cand != nil {
						cfg = cand
						matchedMount = m
					}
					break
				}
			}
			if cfg == nil {
				cand, gErr := s.store.GetDatabaseByAlias("", alias)
				if gErr != nil || cand == nil {
					return route, fmt.Errorf("database %q not found", alias)
				}
				if (cand.Kind == "redis") != wantRedis {
					return route, fmt.Errorf("resource %q has kind %q", alias, cand.Kind)
				}
				cfg = cand
				for i := range env.Mounts {
					m := &env.Mounts[i]
					if m.Enabled && m.SlotKind == "datastore" && m.TargetID == cand.ID {
						matchedMount = m
						break
					}
				}
			}
		}
	}

	// Fallback to legacy workspace_bindings or single global DB when no environment mount matched
	if cfg == nil {
		fallbackCfg, fallbackSchema, fErr := s.resolveDBTarget(c, alias, schema, wantRedis)
		if fErr != nil {
			return route, fErr
		}
		cfg = fallbackCfg
		if schema == "" {
			schema = fallbackSchema
		}
		if ws != nil && route.KeyPrefix == "" {
			if binds, bErr := s.store.ListWorkspaceBindings(ws.ID); bErr == nil {
				for _, b := range binds {
					if b.ResourceType == "database" && b.ResourceID == cfg.ID && b.KeyPrefix != "" {
						route.KeyPrefix = b.KeyPrefix
						break
					}
				}
			}
		}
	}

	// Work on a shallow copy so per-environment timeout/max_rows/database overrides never mutate shared state
	cfgCopy := *cfg
	route.OrigReadOnly = cfg.ReadOnly

	intrinsic := policy.GuardrailFromDBCapabilities(cfg.ReadOnly, cfg.TimeoutMs, cfg.MaxRows)
	layers := []policy.GuardrailSpec{intrinsic}
	if env != nil {
		layers = append(layers, env.EffectivePolicy)
	}
	if matchedMount != nil {
		layers = append(layers, matchedMount.PolicyOverride)
		if !wantRedis {
			if matchedMount.Config.DatabaseOverride != "" {
				if overridden, dErr := dbconn.WithDatabase(&cfgCopy, matchedMount.Config.DatabaseOverride); dErr == nil && overridden != nil {
					cfgCopy = *overridden
				}
			}
			if schema == "" && matchedMount.Config.SchemaOverride != "" {
				schema = matchedMount.Config.SchemaOverride
			}
		} else {
			if matchedMount.Config.RedisDBOverride != nil && *matchedMount.Config.RedisDBOverride >= 0 {
				cfgCopy.DBName = strconv.Itoa(*matchedMount.Config.RedisDBOverride)
			}
			if matchedMount.Config.KeyPrefix != "" {
				route.KeyPrefix = matchedMount.Config.KeyPrefix
			}
		}
	}

	effGuard := policy.IntersectGuardrails(layers...)
	if effGuard.QueryTimeoutMs > 0 {
		cfgCopy.TimeoutMs = effGuard.QueryTimeoutMs
	}
	if effGuard.MaxRows > 0 {
		cfgCopy.MaxRows = effGuard.MaxRows
	}
	if effGuard.DataMutate != policy.GateAllow || effGuard.IsForceReadOnlyTx() {
		cfgCopy.ReadOnly = true
	}

	route.Config = &cfgCopy
	route.Schema = schema
	route.Guardrail = effGuard
	return route, nil
}

type resolvedSSHRoute struct {
	Host      *store.SSHHost
	MountCfg  store.MountConfig
	Guardrail policy.GuardrailSpec
	EnvSlug   string
}

func (s *Server) resolveEnvSSHRoute(c ToolCallContext, alias string) (resolvedSSHRoute, error) {
	var route resolvedSSHRoute
	_, env, err := s.resolveCallEnvironment(c)
	if err != nil {
		return route, err
	}

	var matchedMount *store.EnvironmentMount
	var host *store.SSHHost

	if env != nil {
		route.EnvSlug = env.Slug
		if alias == "" {
			for i := range env.Mounts {
				m := &env.Mounts[i]
				if !m.Enabled || m.SlotKind != "workload" || m.TargetType != "ssh" {
					continue
				}
				if m.IsDefault || host == nil {
					if cand, gErr := s.store.GetSSHHostWithSecret(m.TargetID); gErr == nil && cand != nil {
						host = cand
						matchedMount = m
						if m.IsDefault {
							break
						}
					}
				}
			}
		} else {
			cand, gErr := s.store.GetSSHHostByAlias("", alias)
			if gErr != nil || cand == nil {
				return route, fmt.Errorf("host %q not found", alias)
			}
			host = cand
			for i := range env.Mounts {
				m := &env.Mounts[i]
				if m.Enabled && m.SlotKind == "workload" && m.TargetType == "ssh" && m.TargetID == cand.ID {
					matchedMount = m
					break
				}
			}
		}
	}

	if host == nil {
		fallbackHost, fallbackBind, fErr := s.resolveSSHTarget(c, alias)
		if fErr != nil {
			return route, fErr
		}
		host = fallbackHost
		if fallbackBind != nil {
			route.MountCfg = store.MountConfig{
				LogPaths:   fallbackBind.LogPaths,
				Containers: fallbackBind.Containers,
			}
		}
	}

	tokSSHRO := true
	if c.Token != nil {
		tokSSHRO = c.Token.Scopes.SSHReadOnly
	}
	intrinsic := policy.GuardrailFromSSHCapabilities(host.ReadOnly, tokSSHRO)
	layers := []policy.GuardrailSpec{intrinsic}
	if env != nil {
		layers = append(layers, env.EffectivePolicy)
	}
	if matchedMount != nil {
		layers = append(layers, matchedMount.PolicyOverride)
		route.MountCfg = matchedMount.Config
	}

	route.Host = host
	route.Guardrail = policy.IntersectGuardrails(layers...)
	return route, nil
}

type resolvedSearchRoute struct {
	Engine    *store.SearchEngine
	Index     string
	Guardrail policy.GuardrailSpec
	EnvSlug   string
}

func (s *Server) resolveEnvSearchRoute(c ToolCallContext) (resolvedSearchRoute, error) {
	var route resolvedSearchRoute
	_, env, err := s.resolveCallEnvironment(c)
	if err != nil {
		return route, err
	}

	alias := argStr(c.Args, "alias")
	idx := argStr(c.Args, "index")

	var matchedMount *store.EnvironmentMount
	var se *store.SearchEngine

	if env != nil {
		route.EnvSlug = env.Slug
		if alias == "" {
			for i := range env.Mounts {
				m := &env.Mounts[i]
				if !m.Enabled || m.SlotKind != "datastore" || m.TargetType != "search" {
					continue
				}
				if m.IsDefault || se == nil {
					if cand, gErr := s.store.GetSearchEngineWithSecret(m.TargetID); gErr == nil && cand != nil {
						se = cand
						matchedMount = m
						if m.IsDefault {
							break
						}
					}
				}
			}
		} else {
			cand, gErr := s.store.GetSearchEngineByAlias(alias)
			if gErr != nil || cand == nil {
				return route, fmt.Errorf("search engine alias %q not found", alias)
			}
			se = cand
			for i := range env.Mounts {
				m := &env.Mounts[i]
				if m.Enabled && m.SlotKind == "datastore" && m.TargetType == "search" && m.TargetID == cand.ID {
					matchedMount = m
					break
				}
			}
		}
	}

	if se == nil {
		fallbackSE, fallbackIdx, fErr := s.resolveSearchTarget(c)
		if fErr != nil {
			return route, fErr
		}
		se = fallbackSE
		if idx == "" {
			idx = fallbackIdx
		}
	}

	seCopy := *se
	intrinsic := policy.GuardrailSpec{
		DataMutate:      policy.GateDeny,
		QueryTimeoutMs:  se.TimeoutMs,
		MaxRows:         se.MaxRows,
		ForceReadOnlyTx: policy.BoolPtr(true),
	}
	layers := []policy.GuardrailSpec{intrinsic}
	if env != nil {
		layers = append(layers, env.EffectivePolicy)
	}
	if matchedMount != nil {
		layers = append(layers, matchedMount.PolicyOverride)
		if idx == "" && matchedMount.Config.IndexOverride != "" {
			idx = matchedMount.Config.IndexOverride
		}
	}
	if idx == "" {
		idx = seCopy.DefaultIndex
	}

	effGuard := policy.IntersectGuardrails(layers...)
	if effGuard.QueryTimeoutMs > 0 {
		seCopy.TimeoutMs = effGuard.QueryTimeoutMs
	}
	if effGuard.MaxRows > 0 {
		seCopy.MaxRows = effGuard.MaxRows
	}

	route.Engine = &seCopy
	route.Index = idx
	route.Guardrail = effGuard
	return route, nil
}

func buildEnvironmentContextSummary(env *store.ResolvedEnvironment) map[string]any {
	if env == nil {
		return nil
	}
	toolchains := make([]map[string]string, 0)
	envGroups := make([]string, 0)
	for _, m := range env.Mounts {
		if !m.Enabled {
			continue
		}
		if m.SlotKind == "toolchain" && m.TargetAlias != "" {
			toolchains = append(toolchains, map[string]string{
				"slot":    m.SlotKey,
				"alias":   m.TargetAlias,
				"kind":    m.TargetKind,
				"bin_dir": m.TargetEndpoint,
			})
		}
		if m.SlotKind == "env_group" && m.TargetID != "" {
			envGroups = append(envGroups, m.TargetID)
		}
	}
	out := map[string]any{
		"id":                env.ID,
		"slug":              env.Slug,
		"name":              env.Name,
		"is_active":         env.IsActive,
		"policy_profile":    env.PolicyProfile.Name,
		"policy_badge":      env.PolicyProfile.UIMeta.Badge,
		"effective_policy":  env.EffectivePolicy,
		"guardrail_summary": env.GuardrailSummary,
	}
	if env.BaseEnvSlug != "" {
		out["inherits_from"] = env.BaseEnvSlug
	}
	if len(toolchains) > 0 {
		out["toolchains"] = toolchains
	}
	if len(envGroups) > 0 {
		out["env_groups"] = envGroups
	}
	return out
}

func (s *Server) registerEnvCompareTool() {
	s.register(ToolSpec{
		Name:        "env_compare",
		Description: "Compare two workspace environments (guardrail policies, mounted databases/servers/toolchains, and .env variable key SET/MISSING diffs without exposing secret values).",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":   prop("string", "Optional project working directory path"),
			"env_a": prop("string", "Optional base environment slug (defaults to active workspace environment)"),
			"env_b": prop("string", "Target environment slug to compare against"),
		}, "env_b"),
		Annotations: readOnlyHints("Compare Workspace Environments"),
		Visible:     nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			envA := strings.TrimSpace(argStr(c.Args, "env_a"))
			envB := strings.TrimSpace(argStr(c.Args, "env_b"))
			if envB == "" {
				return ToolResult{}, errors.New("env_b is required")
			}
			cmp, err := s.store.CompareEnvironments(ws.ID, envA, envB)
			if err != nil {
				return ToolResult{Target: envA + ".." + envB}, err
			}
			target := cmp.EnvA.Slug + " vs " + cmp.EnvB.Slug
			summary := fmt.Sprintf("%d policy diffs · %d mount slots · %d env keys", len(cmp.PolicyDiffs), len(cmp.MountDiffs), len(cmp.EnvKeyDiffs))
			return ToolResult{
				Data:           cmp,
				Target:         target,
				PrivacySummary: summary,
			}, nil
		},
	})
}
