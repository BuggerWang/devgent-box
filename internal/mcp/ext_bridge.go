package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	extconn "github.com/BuggerWang/devgent-box/internal/connectors/ext"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) SetExtManager(em *extconn.Manager) {
	s.ext = em
}

// PlaygroundTool describes any callable tool for the interactive Web Tool Playground.
type PlaygroundTool struct {
	Name        string         `json:"name"`
	Source      string         `json:"source"` // "builtin" | "custom" | "upstream"
	SourceLabel string         `json:"source_label"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	ExposeMode  string         `json:"expose_mode,omitempty"`
}

// PlaygroundResult wraps live invocation output + exact token & latency telemetry.
type PlaygroundResult struct {
	OK             bool   `json:"ok"`
	Tool           string `json:"tool"`
	Target         string `json:"target"`
	LatencyMs      int64  `json:"latency_ms"`
	ResponseBytes  int    `json:"response_bytes"`
	EstTokens      int    `json:"est_tokens"`
	SavedTokens    int    `json:"saved_tokens,omitempty"`
	ChunkID        string `json:"chunk_id,omitempty"`
	PrivacySummary string `json:"privacy_summary"`
	WireText       string `json:"wire_text,omitempty"`
	WireFormat     string `json:"wire_format,omitempty"`
	Rev            string `json:"rev,omitempty"`
	Data           any    `json:"data,omitempty"`
	Error          string `json:"error,omitempty"`
}

func (s *Server) customToolExposedName(rawName string) string {
	n := extconn.SanitizeSegment(rawName)
	if _, collides := s.tools[n]; collides {
		return "custom_" + n
	}
	return n
}

func (s *Server) hasLazyUpstreamMCP() bool {
	if s.store == nil {
		return false
	}
	ups, err := s.store.ListUpstreamMCPs()
	if err != nil {
		return false
	}
	for _, u := range ups {
		if u.Enabled && u.ExposeMode == "lazy" {
			return true
		}
	}
	return false
}

// listVisibleTools builds the dynamic tools/list response according to the active exposure strategy.
func (s *Server) listVisibleTools(scopes policy.Scopes) []map[string]any {
	return s.listVisibleToolsFor(scopes, "")
}

// resolveToolSpec resolves built-in, custom HTTP/CLI, or direct upstream MCP tools dynamically.
func (s *Server) resolveToolSpec(name string) (ToolSpec, bool) {
	if spec, ok := s.tools[name]; ok {
		return spec, true
	}
	if s.store == nil || s.ext == nil {
		return ToolSpec{}, false
	}

	// 1. Custom HTTP/CLI Tools
	if customs, err := s.store.ListCustomTools(); err == nil {
		for _, ct := range customs {
			if !ct.Enabled {
				continue
			}
			if s.customToolExposedName(ct.Name) == name || ct.Name == name {
				toolID := ct.ID
				toolName := ct.Name
				return ToolSpec{
					Name:        name,
					Description: ct.Description,
					InputSchema: extconn.BuildCustomToolSchema(ct),
					Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
						full, err := s.store.GetCustomToolWithSecrets(toolID)
						if err != nil || full == nil {
							return ToolResult{Target: toolName}, fmt.Errorf("custom tool %q not found", toolName)
						}
						ws := s.resolveWorkspace(c)
						wsPath := ""
						if ws != nil {
							wsPath = ws.Path
						}
						res, err := s.ext.InvokeCustomTool(ctx, full, c.Args, wsPath)
						sum := fmt.Sprintf("custom %s · %dms", full.Kind, res.DurationMs)
						if res.StatusCode > 0 {
							sum = fmt.Sprintf("HTTP %d · %dms", res.StatusCode, res.DurationMs)
						}
						if res.RedactedHits > 0 {
							sum += fmt.Sprintf(" · redacted %d", res.RedactedHits)
						}
						return ToolResult{
							Data:           res.Output,
							Target:         "custom:" + full.Name,
							PrivacySummary: sum,
						}, err
					},
				}, true
			}
		}
	}

	// 2. Direct Upstream MCP Tools
	if strings.HasPrefix(name, "ext_") && strings.Contains(name, "__") {
		if ups, err := s.store.ListUpstreamMCPs(); err == nil {
			for _, u := range ups {
				if !u.Enabled {
					continue
				}
				for _, t := range u.CachedTools {
					if t.Disabled {
						continue
					}
					if extconn.QualifiedUpstreamToolName(u.Alias, t.Name) == name {
						upID := u.ID
						upAlias := u.Alias
						remoteTool := t.Name
						return ToolSpec{
							Name:        name,
							Description: t.Description,
							InputSchema: t.InputSchema,
							Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
								full, err := s.store.GetUpstreamMCPWithSecrets(upID)
								if err != nil || full == nil {
									return ToolResult{Target: upAlias}, fmt.Errorf("upstream MCP %q not found", upAlias)
								}
								out, err := s.ext.CallUpstreamTool(ctx, full, remoteTool, c.Args)
								sum := fmt.Sprintf("upstream %s/%s", upAlias, remoteTool)
								if out.RedactedHits > 0 {
									sum += fmt.Sprintf(" · redacted %d", out.RedactedHits)
								}
								return ToolResult{
									Data:           out.Content,
									Target:         upAlias + "/" + remoteTool,
									PrivacySummary: sum,
								}, err
							},
						}, true
					}
				}
			}
		}
	}

	return ToolSpec{}, false
}

func (s *Server) registerExtMetaTools() {
	// Token-lean on-demand discovery for lazy-mode upstream MCP servers
	s.register(ToolSpec{
		Name:        "ext_search_tools",
		Description: "Search cached tools from lazy-loaded external MCP servers by keyword without bloating context. Use ext_call_tool to invoke a matched tool.",
		InputSchema: objSchema(map[string]any{
			"query": prop("string", "Optional keyword to filter external MCP alias, tool name, or description"),
			"alias": prop("string", "Optional external MCP alias filter"),
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			q := strings.ToLower(argStr(c.Args, "query"))
			aliasFilter := strings.ToLower(argStr(c.Args, "alias"))
			ups, err := s.store.ListUpstreamMCPs()
			if err != nil {
				return ToolResult{}, err
			}
			matches := make([]map[string]any, 0)
			for _, u := range ups {
				if !u.Enabled {
					continue
				}
				if aliasFilter != "" && strings.ToLower(u.Alias) != aliasFilter {
					continue
				}
				for _, t := range u.CachedTools {
					if t.Disabled {
						continue
					}
					if q != "" &&
						!strings.Contains(strings.ToLower(u.Alias), q) &&
						!strings.Contains(strings.ToLower(t.Name), q) &&
						!strings.Contains(strings.ToLower(t.Description), q) {
						continue
					}
					matches = append(matches, map[string]any{
						"alias":       u.Alias,
						"tool":        t.Name,
						"description": t.Description,
						"inputSchema": t.InputSchema,
					})
					if len(matches) >= 30 {
						break
					}
				}
			}
			return ToolResult{
				Data:           map[string]any{"count": len(matches), "tools": matches},
				Target:         "ext-pool",
				PrivacySummary: fmt.Sprintf("%d matched external tools", len(matches)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ext_call_tool",
		Description: "Invoke a tool on a registered external MCP server (discovered via ext_search_tools) with vault-injected credentials and output secret redaction.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"alias":     prop("string", "External MCP server alias"),
				"tool":      prop("string", "Exact remote tool name"),
				"arguments": map[string]any{"type": "object", "description": "JSON arguments object for the remote tool"},
			},
			"required": []string{"alias", "tool"},
		},
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.ext == nil {
				return ToolResult{}, errors.New("extension manager unavailable")
			}
			alias := argStr(c.Args, "alias")
			toolName := argStr(c.Args, "tool")
			up, err := s.store.GetUpstreamMCPByAlias(alias)
			if err != nil || up == nil {
				return ToolResult{Target: alias}, fmt.Errorf("external MCP %q not found", alias)
			}
			if !up.Enabled {
				return ToolResult{Target: alias, Denied: true}, fmt.Errorf("external MCP %q is disabled", alias)
			}
			for _, ct := range up.CachedTools {
				if ct.Name == toolName && ct.Disabled {
					return ToolResult{Target: alias + "/" + toolName, Denied: true}, fmt.Errorf("tool %q is disabled on %q", toolName, alias)
				}
			}
			subArgs, _ := c.Args["arguments"].(map[string]any)
			out, err := s.ext.CallUpstreamTool(ctx, up, toolName, subArgs)
			sum := fmt.Sprintf("upstream %s/%s", up.Alias, toolName)
			if out.RedactedHits > 0 {
				sum += fmt.Sprintf(" · redacted %d", out.RedactedHits)
			}
			return ToolResult{
				Data:           out.Content,
				Target:         up.Alias + "/" + toolName,
				PrivacySummary: sum,
			}, err
		},
	})
}

// ListPlaygroundTools returns all built-in, custom, and upstream MCP tools for the interactive Web Playground.
func (s *Server) ListPlaygroundTools() []PlaygroundTool {
	out := make([]PlaygroundTool, 0, len(s.order)+16)
	for _, name := range s.order {
		spec := s.tools[name]
		out = append(out, PlaygroundTool{
			Name:        spec.Name,
			Source:      "builtin",
			SourceLabel: "内置",
			Description: spec.Description,
			InputSchema: spec.InputSchema,
		})
	}
	if s.store != nil {
		if customs, err := s.store.ListCustomTools(); err == nil {
			for _, ct := range customs {
				if !ct.Enabled {
					continue
				}
				desc := strings.TrimSpace(ct.Description)
				if desc == "" {
					desc = ct.Title
				}
				out = append(out, PlaygroundTool{
					Name:        s.customToolExposedName(ct.Name),
					Source:      "custom",
					SourceLabel: strings.ToUpper(ct.Kind),
					Description: desc,
					InputSchema: extconn.BuildCustomToolSchema(ct),
				})
			}
		}
		if ups, err := s.store.ListUpstreamMCPs(); err == nil {
			for _, u := range ups {
				if !u.Enabled {
					continue
				}
				for _, t := range u.CachedTools {
					if t.Disabled || strings.TrimSpace(t.Name) == "" {
						continue
					}
					schema := t.InputSchema
					if schema == nil {
						schema = objSchema(map[string]any{})
					}
					out = append(out, PlaygroundTool{
						Name:        extconn.QualifiedUpstreamToolName(u.Alias, t.Name),
						Source:      "upstream",
						SourceLabel: u.Alias,
						Description: t.Description,
						InputSchema: schema,
						ExposeMode:  u.ExposeMode,
					})
				}
			}
		}
	}
	return out
}

// InvokePlayground executes any tool through the same execution, redaction, and telemetry measurement pipeline.
func (s *Server) InvokePlayground(ctx context.Context, workspaceID, toolName string, args map[string]any) PlaygroundResult {
	if args == nil {
		args = map[string]any{}
	}
	spec, ok := s.resolveToolSpec(toolName)
	if !ok {
		return PlaygroundResult{
			OK:    false,
			Tool:  toolName,
			Error: fmt.Sprintf("unknown or disabled tool %q", toolName),
		}
	}

	var ws *store.Workspace
	if workspaceID != "" {
		ws, _ = s.store.GetWorkspace(workspaceID)
	}
	if ws == nil {
		if wss, err := s.store.ListWorkspaces(); err == nil && len(wss) > 0 {
			ws = &wss[0]
		}
	}
	wsID := ""
	if ws != nil {
		wsID = ws.ID
	}

	adminTok := playgroundToken(wsID)

	start := time.Now()
	res, err := spec.Handle(ctx, ToolCallContext{
		Token:      adminTok,
		Workspace:  ws,
		Args:       args,
		ClientName: "Playground",
	})
	elapsed := time.Since(start).Milliseconds()

	auditTool := effectiveAuditToolName(toolName, args)
	if err != nil {
		errTxt := EnrichSelfHealingError(auditTool, args, err, true)
		respBytes := len(errTxt)
		estTok := estimateTokens(respBytes)
		return PlaygroundResult{
			OK:             false,
			Tool:           toolName,
			Target:         res.Target,
			LatencyMs:      elapsed,
			ResponseBytes:  respBytes,
			EstTokens:      estTok,
			PrivacySummary: res.PrivacySummary,
			WireText:       errTxt,
			WireFormat:     "error",
			Data:           res.Data,
			Error:          errTxt,
		}
	}

	wire := s.finalizeToolPayload("playground-local", adminTok, auditTool, res.Target, res.PrivacySummary, args, res.Data)
	return PlaygroundResult{
		OK:             true,
		Tool:           toolName,
		Target:         res.Target,
		LatencyMs:      elapsed,
		ResponseBytes:  wire.ResponseBytes,
		EstTokens:      wire.EstTokens,
		SavedTokens:    wire.SavedTokens,
		ChunkID:        wire.ChunkID,
		PrivacySummary: wire.PrivacySummary,
		WireText:       wire.Text,
		WireFormat:     string(wire.Format),
		Rev:            wire.Rev,
		Data:           wire.StructuredData,
	}
}

func playgroundToken(wsID string) *store.TokenRecord {
	// Synthetic local admin token with full read-only playground scopes
	return &store.TokenRecord{
		ID:          "playground-local",
		Name:        "playground",
		WorkspaceID: wsID,
		Scopes: policy.Scopes{
			RepoRead:      true,
			DBAliases:     []string{"*"},
			DBReadOnly:    true,
			RedisAliases:  []string{"*"},
			SSHAliases:    []string{"*"},
			SSHReadOnly:   true,
			DockerRead:    true,
			SearchAliases: []string{"*"},
			EnvSchema:     true,
		},
	}

}
