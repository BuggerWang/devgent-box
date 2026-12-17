package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BuggerWang/devgent-box/internal/config"
	dbconn "github.com/BuggerWang/devgent-box/internal/connectors/db"
	extconn "github.com/BuggerWang/devgent-box/internal/connectors/ext"
	searchconn "github.com/BuggerWang/devgent-box/internal/connectors/search"
	sshconn "github.com/BuggerWang/devgent-box/internal/connectors/ssh"
	"github.com/BuggerWang/devgent-box/internal/engine/codegraph"
	"github.com/BuggerWang/devgent-box/internal/engine/envvault"
	"github.com/BuggerWang/devgent-box/internal/engine/project"
	"github.com/BuggerWang/devgent-box/internal/engine/runner"
	"github.com/BuggerWang/devgent-box/internal/engine/scm"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
	"github.com/BuggerWang/devgent-box/internal/vault"
	"github.com/google/uuid"
)

// ToolResult wraps both the structured payload returned to the Agent and a
// privacy-safe audit summary (never recording plaintext secrets or file contents).
type ToolResult struct {
	Data           any
	Target         string
	PrivacySummary string
	Denied         bool
}

type ToolCallContext struct {
	Token      *store.TokenRecord
	Workspace  *store.Workspace
	Args       map[string]any
	ClientName string
}

// ToolAnnotations follows MCP 2025-03-26 / 2025-06-18 standard tool hints so clients
// auto-approve trusted read-only tools and prompt confirmation before destructive writes.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   bool   `json:"openWorldHint"`
}

func readOnlyHints(title string) *ToolAnnotations {
	return &ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    true,
		DestructiveHint: false,
		IdempotentHint:  true,
		OpenWorldHint:   false,
	}
}

func writeHints(title string, destructive bool) *ToolAnnotations {
	return &ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		DestructiveHint: destructive,
		IdempotentHint:  false,
		OpenWorldHint:   false,
	}
}

type ToolSpec struct {
	Name        string
	Description string
	InputSchema map[string]any
	Annotations *ToolAnnotations
	Visible     func(policy.Scopes) bool
	Handle      func(context.Context, ToolCallContext) (ToolResult, error)
}

type liveSession struct {
	SessionID     string
	ClientName    string
	ClientVersion string
	TokenID       string
	TokenName     string
	WorkspaceID   string
	ConnectedAt   time.Time
	LastSeenAt    time.Time
	LastTool      string
	LastTarget    string
	Calls         int
	Denied        int
	EstTokens     int
}

type dbSelection struct {
	Database string
	Schema   string
}

type Server struct {
	store         *store.Store
	ssh           *sshconn.Manager
	db            *dbconn.Manager
	search        *searchconn.Manager
	ext           *extconn.Manager
	codegraph     *codegraph.Engine
	runner        *runner.Manager
	env           *envvault.Service
	bus           *telemetry.Bus
	tools         map[string]ToolSpec
	order         []string
	sessMu        sync.RWMutex
	sessions      map[string]*liveSession // keyed by Mcp-Session-Id
	latestByToken map[string]*liveSession // fallback for stateless clients
	activeDB      map[string]dbSelection  // keyed by tokenID + ":" + dbID
	chunks        *payloadStore           // in-memory folded payload cache
}

func NewServer(st *store.Store, sshMgr *sshconn.Manager, dbMgr *dbconn.Manager, envSvc *envvault.Service, bus *telemetry.Bus) *Server {
	s := &Server{
		store:         st,
		ssh:           sshMgr,
		db:            dbMgr,
		env:           envSvc,
		bus:           bus,
		tools:         make(map[string]ToolSpec),
		sessions:      make(map[string]*liveSession),
		latestByToken: make(map[string]*liveSession),
		activeDB:      make(map[string]dbSelection),
		chunks:        newPayloadStore(),
	}
	s.registerDefaultTools()
	s.registerExtensionTools()
	s.registerExtMetaTools()
	s.registerPhase2Tools()
	s.registerCodeAndPlanTools()
	s.registerRouterMetaTools()
	s.registerDomainAggregatorTools()
	return s
}

func (s *Server) register(spec ToolSpec) {
	s.tools[spec.Name] = spec
	s.order = append(s.order, spec.Name)
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ServeHTTP implements Streamable HTTP MCP (2025-03-26 JSON-RPC 2.0 over /mcp).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	rawToken := extractBearer(r.Header.Get("Authorization"))
	tok, err := s.store.AuthenticateToken(rawToken)
	if err != nil {
		writeRPC(w, http.StatusInternalServerError, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32603, Message: "auth lookup error"}})
		return
	}
	if tok == nil {
		writeRPC(w, http.StatusUnauthorized, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32001, Message: "missing, invalid, or revoked Bearer token"}})
		return
	}

	// Streamable HTTP session teardown
	if r.Method == http.MethodDelete {
		if sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id")); sid != "" {
			s.sessMu.Lock()
			delete(s.sessions, sid)
			s.sessMu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, DELETE, OPTIONS")
		http.Error(w, "method not allowed; use POST /mcp", http.StatusMethodNotAllowed)
		return
	}

	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeRPC(w, http.StatusBadRequest, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "invalid JSON-RPC payload"}})
		return
	}

	// Per MCP Streamable HTTP spec, JSON-RPC notifications (no id, or notifications/*)
	// MUST return 202 Accepted with an empty body (required by strict clients like Codex rmcp).
	if strings.HasPrefix(req.Method, "notifications/") || (req.ID == nil && req.Method != "initialize") {
		if sid := r.Header.Get("Mcp-Session-Id"); sid != "" {
			s.touchSession(sid)
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}

	switch req.Method {
	case "initialize":
		s.handleInitialize(w, r, tok, req)
	case "ping":
		if sid := r.Header.Get("Mcp-Session-Id"); sid != "" {
			s.touchSession(sid)
		}
		writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}})
	case "tools/list":
		if sid := r.Header.Get("Mcp-Session-Id"); sid != "" {
			s.touchSession(sid)
		}
		kit := r.URL.Query().Get("kit")
		list := s.listVisibleToolsFor(tok.Scopes, kit)
		writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": list}})
	case "resources/list":
		writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resources": []any{}}})
	case "resources/templates/list":
		writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resourceTemplates": []any{}}})
	case "prompts/list":
		writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"prompts": s.listMCPPrompts()}})
	case "prompts/get":
		res, rpcErr := s.handlePromptsGet(req)
		if rpcErr != nil {
			writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: rpcErr})
		} else {
			writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: res})
		}
	case "tools/call":
		s.handleToolCall(w, r, tok, req)
	default:
		writeRPC(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		})
	}
}

func (s *Server) handleInitialize(w http.ResponseWriter, r *http.Request, tok *store.TokenRecord, req rpcRequest) {
	var initParams struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}
	_ = json.Unmarshal(req.Params, &initParams)

	cliName := normalizeClientName(initParams.ClientInfo.Name, r.Header.Get("User-Agent"), tok.Name)
	cliVer := strings.TrimSpace(initParams.ClientInfo.Version)
	sessionID := "sess_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	now := time.Now().UTC()

	sess := &liveSession{
		SessionID:     sessionID,
		ClientName:    cliName,
		ClientVersion: cliVer,
		TokenID:       tok.ID,
		TokenName:     tok.Name,
		WorkspaceID:   tok.WorkspaceID,
		ConnectedAt:   now,
		LastSeenAt:    now,
	}

	s.sessMu.Lock()
	s.sessions[sessionID] = sess
	s.latestByToken[tok.ID] = sess
	s.sessMu.Unlock()

	if s.bus != nil {
		s.bus.Publish(telemetry.Event{
			Type: "agent_connected",
			Payload: store.AgentRuntimeSummary{
				ClientName:    cliName,
				ClientVersion: cliVer,
				TokenName:     tok.Name,
				LastSeenAt:    now.Format(time.RFC3339),
				Online:        true,
			},
		})
	}

	protoVer := "2025-03-26"
	switch strings.TrimSpace(initParams.ProtocolVersion) {
	case "2025-06-18", "2025-03-26", "2024-11-05":
		protoVer = strings.TrimSpace(initParams.ProtocolVersion)
	}

	kit := r.URL.Query().Get("kit")
	w.Header().Set("Mcp-Session-Id", sessionID)
	writeRPC(w, http.StatusOK, rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]any{
			"protocolVersion": protoVer,
			"capabilities": map[string]any{
				"tools":   map[string]any{"listChanged": true},
				"prompts": map[string]any{"listChanged": false},
			},
			"serverInfo":   map[string]any{"name": "devgent-box", "version": config.Version},
			"instructions": s.BuildInitializeInstructions(tok.Scopes, kit),
		},
	})
}

func (s *Server) touchSession(sessionID string) {
	s.sessMu.Lock()
	if sess, ok := s.sessions[sessionID]; ok {
		sess.LastSeenAt = time.Now().UTC()
	}
	s.sessMu.Unlock()
}

func (s *Server) resolveCaller(r *http.Request, tok *store.TokenRecord) (*liveSession, string, string) {
	sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	s.sessMu.RLock()
	if sid != "" {
		if sess, ok := s.sessions[sid]; ok {
			s.sessMu.RUnlock()
			return sess, sess.ClientName, sess.ClientVersion
		}
	}
	if sess, ok := s.latestByToken[tok.ID]; ok {
		s.sessMu.RUnlock()
		return sess, sess.ClientName, sess.ClientVersion
	}
	s.sessMu.RUnlock()

	cliName := normalizeClientName(r.Header.Get("X-MCP-Client"), r.Header.Get("User-Agent"), tok.Name)
	return nil, cliName, ""
}

// ActiveSessions returns live in-memory MCP sessions (connected via initialize).
func (s *Server) ActiveSessions(workspaceID string) []store.AgentRuntimeSummary {
	s.sessMu.RLock()
	defer s.sessMu.RUnlock()
	cutoff := time.Now().UTC().Add(-10 * time.Minute)
	out := make([]store.AgentRuntimeSummary, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if workspaceID != "" && sess.WorkspaceID != workspaceID {
			continue
		}
		out = append(out, store.AgentRuntimeSummary{
			ClientName:    sess.ClientName,
			ClientVersion: sess.ClientVersion,
			TokenName:     sess.TokenName,
			Calls:         sess.Calls,
			DenyCalls:     sess.Denied,
			EstTokens:     sess.EstTokens,
			LastTool:      sess.LastTool,
			LastTarget:    sess.LastTarget,
			LastSeenAt:    sess.LastSeenAt.Format(time.RFC3339),
			Online:        sess.LastSeenAt.After(cutoff),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeenAt > out[j].LastSeenAt })
	return out
}

func normalizeClientName(explicit, userAgent, tokenName string) string {
	raw := strings.TrimSpace(explicit)
	if raw == "" {
		raw = strings.TrimSpace(userAgent)
	}
	if raw == "" {
		raw = strings.TrimSpace(tokenName)
	}
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "codex"):
		return "Codex"
	case strings.Contains(low, "claude-code") || strings.Contains(low, "claude code") || strings.Contains(low, "auto-claude-code"):
		return "Claude Code"
	case strings.Contains(low, "claude"):
		return "Claude"
	case strings.Contains(low, "cursor"):
		return "Cursor"
	case strings.Contains(low, "windsurf"):
		return "Windsurf"
	case strings.Contains(low, "gemini"):
		return "Gemini CLI"
	case strings.Contains(low, "opencode"):
		return "OpenCode"
	case strings.Contains(low, "vscode") || strings.Contains(low, "copilot"):
		return "VS Code"
	case low == "pi" || strings.HasPrefix(low, "pi-") || strings.HasPrefix(low, "pi/"):
		return "Pi"
	}
	return raw
}

func estimateTokens(byteLen int) int {
	if byteLen <= 0 {
		return 0
	}
	t := (byteLen + 3) / 4
	if t < 1 {
		return 1
	}
	return t
}

func formatKB(b int) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	return fmt.Sprintf("%.1f KB", float64(b)/1024)
}

func buildDecisionSteps(clientName, clientVer, tokenName, toolName, target, status, summary string, elapsedMs int64, respBytes, estTokens int) []string {
	actor := clientName
	if clientVer != "" {
		actor = fmt.Sprintf("%s v%s", clientName, clientVer)
	}
	dest := target
	if dest == "" {
		dest = "workspace"
	}

	step1 := fmt.Sprintf("%s（Token: %s）发起 %s → 目标 %s", actor, tokenName, toolName, dest)

	var step2 string
	lowSum := strings.ToLower(summary)
	switch {
	case status == "deny":
		step2 = fmt.Sprintf("安全护栏拦截：%s（请求未触达下游资源）", summary)
	case strings.Contains(lowSum, "(cached)"):
		step2 = "Scope 校验通过 · 命中 SQLite 本地元数据缓存，跳过生产库连接"
	case strings.HasPrefix(toolName, "db_"):
		step2 = "Scope 校验通过 · 经 Vault 解密建连 · 强制 READ ONLY 事务与行数护栏"
	case strings.HasPrefix(toolName, "redis_"):
		step2 = "Scope 校验通过 · 强制游标 SCAN 安全模式（禁用 KEYS * / FLUSH）"
	case strings.HasPrefix(toolName, "ssh_") || strings.HasPrefix(toolName, "docker_"):
		step2 = "Scope 校验通过 · 经 SSH 安全通道与只读命令/路径沙箱校验"
	case strings.HasPrefix(toolName, "env_"):
		step2 = "Scope 校验通过 · 仅返回键名与配置状态，密文真值留在 Vault 内"
	default:
		step2 = "Scope 校验通过 · 已路由至本地工作区引擎执行"
	}

	var step3 string
	if status == "allow" {
		step3 = fmt.Sprintf("耗时 %dms · %s · 返回载荷 %s（≈ %d tokens）", elapsedMs, summary, formatKB(respBytes), estTokens)
	} else {
		step3 = fmt.Sprintf("耗时 %dms · 状态 %s · 返回说明 %s", elapsedMs, strings.ToUpper(status), formatKB(respBytes))
	}
	return []string{step1, step2, step3}
}

// effectiveAuditToolName unwraps proxy meta-tools (hub_call_tool / ext_call_tool)
// and domain-aggregator tools (db / search / ops / repo) so heatmaps and billing
// always attribute calls to the real underlying tool.
func effectiveAuditToolName(rawName string, args map[string]any) string {
	switch rawName {
	case "hub_call_tool":
		if inner := strings.TrimSpace(argStr(args, "tool")); inner != "" {
			return inner
		}
	case "ext_call_tool":
		alias := strings.TrimSpace(argStr(args, "alias"))
		tool := strings.TrimSpace(argStr(args, "tool"))
		if alias != "" && tool != "" {
			return extconn.QualifiedUpstreamToolName(alias, tool)
		}
		if tool != "" {
			return tool
		}
	case "db":
		switch strings.ToLower(strings.TrimSpace(argStr(args, "action"))) {
		case "schema", "list", "tables":
			return "db_schema"
		case "switch":
			return "db_switch"
		case "describe", "desc":
			return "db_describe_table"
		case "query", "select":
			return "db_query"
		case "explain":
			return "db_explain"
		case "execute", "exec", "write":
			return "db_execute"
		case "redis_scan", "redis":
			return "redis_scan"
		}
	case "search":
		switch strings.ToLower(strings.TrimSpace(argStr(args, "action"))) {
		case "indices", "list":
			return "search_list_indices"
		case "mapping", "schema":
			return "search_mapping"
		case "query", "search":
			return "search_query"
		}
	case "ops":
		switch strings.ToLower(strings.TrimSpace(argStr(args, "action"))) {
		case "hosts":
			return "ssh_hosts"
		case "metrics":
			return "ssh_metrics"
		case "docker_ps", "ps":
			return "docker_ps"
		case "docker_logs", "logs":
			return "docker_logs"
		case "list_dir", "ls", "dir":
			return "ssh_list_dir"
		case "read_file", "read":
			return "ssh_read_file"
		case "download", "get":
			return "ssh_download"
		case "upload", "put":
			return "ssh_upload"
		case "write_file", "write":
			return "ssh_write_file"
		case "exec":
			return "ssh_exec"
		case "job_status":
			return "ssh_job_status"
		case "service_logs", "local_logs":
			return "project_service_logs"
		}
	case "repo":
		switch strings.ToLower(strings.TrimSpace(argStr(args, "action"))) {
		case "history", "log":
			return "repo_history"
		case "diff":
			return "repo_diff"
		case "hotspots", "risk":
			return "repo_risk_radar"
		}
	}
	return rawName
}

func (s *Server) handleToolCall(w http.ResponseWriter, r *http.Request, tok *store.TokenRecord, req rpcRequest) {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid tool params"}})
		return
	}
	if params.Arguments == nil {
		params.Arguments = map[string]any{}
	}

	spec, ok := s.resolveToolSpec(params.Name)
	if !ok {
		writeRPC(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)}})
		return
	}

	auditTool := effectiveAuditToolName(params.Name, params.Arguments)
	argsPreview := redactAndTruncateArgs(params.Arguments, 1024)
	sess, cliName, cliVer := s.resolveCaller(r, tok)
	start := time.Now()

	// Middleware: Scope Check -> Execute -> Payload Estimation -> Decision Trace -> Privacy Audit -> SSE Publish
	if spec.Visible != nil && !spec.Visible(tok.Scopes) {
		msg := "Permission denied by token scope policy."
		elapsed := time.Since(start).Milliseconds()
		respBytes := len(msg)
		estTok := estimateTokens(respBytes)
		steps := buildDecisionSteps(cliName, cliVer, tok.Name, auditTool, "", "deny", "blocked by token scope", elapsed, respBytes, estTok)
		s.updateSession(sess, auditTool, "", true, estTok)
		s.recordAudit(tok, cliName, cliVer, auditTool, "", "deny", elapsed, respBytes, estTok, 0, "blocked by token scope", steps, argsPreview, redactAndTruncatePreview(msg, 2048))
		writeToolText(w, req.ID, msg, true)
		return
	}

	ws, _ := s.store.GetWorkspace(tok.WorkspaceID)
	res, err := spec.Handle(r.Context(), ToolCallContext{
		Token:      tok,
		Workspace:  ws,
		Args:       params.Arguments,
		ClientName: cliName,
	})
	elapsed := time.Since(start).Milliseconds()

	if err != nil {
		status := "error"
		if res.Denied {
			status = "deny"
		}
		summary := res.PrivacySummary
		if summary == "" {
			summary = err.Error()
		}
		errTxt := err.Error()
		respBytes := len(errTxt)
		estTok := estimateTokens(respBytes)
		steps := buildDecisionSteps(cliName, cliVer, tok.Name, auditTool, res.Target, status, summary, elapsed, respBytes, estTok)
		s.updateSession(sess, auditTool, res.Target, status == "deny", estTok)
		s.recordAudit(tok, cliName, cliVer, auditTool, res.Target, status, elapsed, respBytes, estTok, 0, summary, steps, argsPreview, redactAndTruncatePreview(errTxt, 2048))
		writeToolText(w, req.ID, errTxt, true)
		return
	}

	// Compact JSON saves ~20-30% runtime tokens over indented JSON with zero information loss.
	compact, _ := json.Marshal(res.Data)
	finalText, _, chunkID, savedTok := s.maybeFoldPayload(tok, auditTool, res.Target, compact)
	summary := res.PrivacySummary
	if chunkID != "" {
		if summary != "" {
			summary += " · "
		}
		summary += fmt.Sprintf("folded %s (saved ~%d tok)", chunkID, savedTok)
	}
	respBytes := len(finalText)
	estTok := estimateTokens(respBytes)
	steps := buildDecisionSteps(cliName, cliVer, tok.Name, auditTool, res.Target, "allow", summary, elapsed, respBytes, estTok)
	s.updateSession(sess, auditTool, res.Target, false, estTok)
	s.recordAudit(tok, cliName, cliVer, auditTool, res.Target, "allow", elapsed, respBytes, estTok, savedTok, summary, steps, argsPreview, redactAndTruncatePreview(finalText, 2048))
	writeToolText(w, req.ID, finalText, false)
}

func (s *Server) updateSession(sess *liveSession, tool, target string, denied bool, estTok int) {
	if sess == nil {
		return
	}
	s.sessMu.Lock()
	sess.LastSeenAt = time.Now().UTC()
	sess.LastTool = tool
	sess.LastTarget = target
	sess.Calls++
	if denied {
		sess.Denied++
	}
	sess.EstTokens += estTok
	s.sessMu.Unlock()
}

func (s *Server) recordAudit(tok *store.TokenRecord, clientName, clientVer, tool, target, status string, latencyMs int64, respBytes, estTok, savedTok int, summary string, steps []string, argsPreview, respPreview string) {
	rec, err := s.store.InsertAudit(store.AuditLog{
		TokenName:       tok.Name,
		ClientName:      clientName,
		ClientVersion:   clientVer,
		WorkspaceID:     tok.WorkspaceID,
		ToolName:        tool,
		Target:          target,
		Status:          status,
		LatencyMs:       latencyMs,
		ResponseBytes:   respBytes,
		EstTokens:       estTok,
		SavedTokens:     savedTok,
		PrivacySummary:  summary,
		DecisionSteps:   steps,
		ArgsPreview:     argsPreview,
		ResponsePreview: respPreview,
	})
	if err == nil && s.bus != nil {
		s.bus.Publish(telemetry.Event{Type: "audit", Payload: rec})
	}
}

func isSensitiveAuditKey(k string) bool {
	lk := strings.ToLower(k)
	for _, kw := range []string{"password", "passwd", "secret", "token", "api_key", "apikey", "authorization", "cookie", "private_key", "passphrase", "credential"} {
		if strings.Contains(lk, kw) {
			return true
		}
	}
	return false
}

func redactAuditValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(tv))
		for k, val := range tv {
			if isSensitiveAuditKey(k) {
				out[k] = "***"
			} else {
				out[k] = redactAuditValue(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(tv))
		for i, item := range tv {
			out[i] = redactAuditValue(item)
		}
		return out
	default:
		return v
	}
}

func utf8TruncateWithNote(s string, maxBytes int) string {
	if len(s) <= maxBytes || maxBytes <= 0 {
		return s
	}
	// Walk back to a valid UTF-8 rune boundary
	cut := maxBytes
	for cut > 0 && (s[cut]&0xc0) == 0x80 {
		cut--
	}
	omitted := len(s) - cut
	return s[:cut] + fmt.Sprintf("\n… [truncated %d bytes]", omitted)
}

func redactAndTruncateArgs(args map[string]any, maxBytes int) string {
	if len(args) == 0 {
		return ""
	}
	safe := redactAuditValue(args)
	b, err := json.Marshal(safe)
	if err != nil {
		return ""
	}
	return utf8TruncateWithNote(string(b), maxBytes)
}

func redactAndTruncatePreview(raw string, maxBytes int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return utf8TruncateWithNote(raw, maxBytes)
}

// resolveWorkspace returns the matched project workspace for c.
// If caller explicitly passed `cwd` and it does NOT match any registered project,
// returns nil (never silently hijacks an unrelated project's bindings or code index).
// If caller omitted `cwd`, falls back to the token's default workspace (e.g. Playground).
func (s *Server) resolveWorkspace(c ToolCallContext) *store.Workspace {
	if cwd := strings.TrimSpace(argStr(c.Args, "cwd")); cwd != "" {
		if matched, err := s.store.FindWorkspaceByCWD(cwd); err == nil && matched != nil {
			return matched
		}
		return nil
	}
	return c.Workspace
}

// requireProjectWorkspace strictly resolves a workspace for project-scoped tools
// (CodeGraph, Git history, Plans, Runbooks, Handoffs, Local Services, .env).
func (s *Server) requireProjectWorkspace(c ToolCallContext) (*store.Workspace, error) {
	reqCWD := strings.TrimSpace(argStr(c.Args, "cwd"))
	if reqCWD != "" {
		if matched, err := s.store.FindWorkspaceByCWD(reqCWD); err == nil && matched != nil {
			return matched, nil
		}
		var regNames []string
		if wss, err := s.store.ListWorkspaces(); err == nil {
			for _, w := range wss {
				regNames = append(regNames, fmt.Sprintf("%s (%s)", w.Name, w.Path))
			}
		}
		hint := "none registered yet"
		if len(regNames) > 0 {
			hint = strings.Join(regNames, ", ")
		}
		return nil, fmt.Errorf("directory %q is not registered as a Devgent Box project workspace (registered: %s). Add it in Projects to unlock project-scoped tools, or call global pool resources (DB/Redis/ES/SSH/Extensions) directly with an explicit alias", reqCWD, hint)
	}
	if c.Workspace != nil {
		return c.Workspace, nil
	}
	return nil, errors.New("workspace not found; pass cwd of a registered project")
}

// buildGlobalResourceCatalog lists authorized resources in the global shared pool (aliases & kinds only, zero secrets).
func (s *Server) buildGlobalResourceCatalog(scopes policy.Scopes) map[string]any {
	dbs := make([]map[string]any, 0)
	if allDB, err := s.store.ListAllDatabases(); err == nil {
		for _, d := range allDB {
			if (d.Kind == "redis" && !scopes.AllowsRedis(d.Alias)) || (d.Kind != "redis" && !scopes.AllowsDB(d.Alias)) {
				continue
			}
			item := map[string]any{
				"alias":    d.Alias,
				"kind":     d.Kind,
				"writable": !d.ReadOnly,
			}
			if d.Note != "" {
				item["note"] = d.Note
			}
			dbs = append(dbs, item)
		}
	}
	searches := make([]map[string]any, 0)
	if allSE, err := s.store.ListSearchEngines(); err == nil {
		for _, se := range allSE {
			if !scopes.AllowsSearch(se.Alias) {
				continue
			}
			searches = append(searches, map[string]any{
				"alias": se.Alias,
				"kind":  se.Kind,
				"note":  se.Note,
			})
		}
	}
	servers := make([]map[string]any, 0)
	if allSSH, err := s.store.ListAllSSHHosts(); err == nil {
		for _, h := range allSSH {
			if !scopes.AllowsSSH(h.Alias) {
				continue
			}
			servers = append(servers, map[string]any{
				"alias":    h.Alias,
				"host":     h.Host,
				"writable": !h.ReadOnly,
				"note":     h.Note,
			})
		}
	}
	customs := make([]string, 0)
	if cts, err := s.store.ListCustomTools(); err == nil {
		for _, ct := range cts {
			if ct.Enabled {
				customs = append(customs, s.customToolExposedName(ct.Name))
			}
		}
	}
	upstreams := make([]map[string]any, 0)
	if ups, err := s.store.ListUpstreamMCPs(); err == nil {
		for _, u := range ups {
			if u.Enabled {
				upstreams = append(upstreams, map[string]any{
					"alias":       u.Alias,
					"expose_mode": u.ExposeMode,
					"tool_count":  len(u.CachedTools),
				})
			}
		}
	}
	return map[string]any{
		"databases":      dbs,
		"search_engines": searches,
		"servers":        servers,
		"custom_tools":   customs,
		"upstream_mcps":  upstreams,
	}
}

func (s *Server) resolveDBTarget(c ToolCallContext, alias, schema string, wantRedis bool) (*store.DatabaseConfig, string, error) {
	ws := s.resolveWorkspace(c)
	var bindings []store.WorkspaceBinding
	if ws != nil {
		bindings, _ = s.store.ListWorkspaceBindings(ws.ID)
	}

	var cfg *store.DatabaseConfig
	var err error
	if alias == "" {
		// 1. Prefer project's default bound DB/Redis
		for _, b := range bindings {
			if b.ResourceType != "database" {
				continue
			}
			isRedis := b.Kind == "redis"
			if isRedis != wantRedis {
				continue
			}
			if b.IsDefault || cfg == nil {
				if cand, gErr := s.store.GetDatabaseWithSecret(b.ResourceID); gErr == nil && cand != nil {
					cfg = cand
					if schema == "" && b.DefaultSchema != "" {
						schema = b.DefaultSchema
					}
					if b.IsDefault {
						break
					}
				}
			}
		}
		// 2. If project has no binding, auto-select if global pool has exactly 1 matching resource
		if cfg == nil {
			all, _ := s.store.ListAllDatabases()
			var matches []store.DatabaseConfig
			for _, d := range all {
				if (d.Kind == "redis") == wantRedis {
					matches = append(matches, d)
				}
			}
			if len(matches) == 1 {
				cfg, _ = s.store.GetDatabaseWithSecret(matches[0].ID)
			}
		}
		if cfg == nil {
			if wantRedis {
				return nil, schema, errors.New("no Redis alias specified and no default Redis bound to this project; call project_context or db_schema first")
			}
			return nil, schema, errors.New("no database alias specified and no default database bound to this project; call project_context or db_schema first")
		}
	} else {
		cfg, err = s.store.GetDatabaseByAlias("", alias)
		if err != nil || cfg == nil {
			return nil, schema, fmt.Errorf("database %q not found", alias)
		}
		if (cfg.Kind == "redis") != wantRedis {
			return nil, schema, fmt.Errorf("resource %q has kind %q", alias, cfg.Kind)
		}
		// Inherit project's bound default_schema when caller omitted schema
		if schema == "" {
			for _, b := range bindings {
				if b.ResourceType == "database" && b.ResourceID == cfg.ID && b.DefaultSchema != "" {
					schema = b.DefaultSchema
					break
				}
			}
		}
	}
	return cfg, schema, nil
}

func (s *Server) getActiveDBSelection(tokenID, dbID string) (dbSelection, bool) {
	if tokenID == "" || dbID == "" {
		return dbSelection{}, false
	}
	s.sessMu.RLock()
	sel, ok := s.activeDB[tokenID+":"+dbID]
	s.sessMu.RUnlock()
	return sel, ok
}

func (s *Server) setActiveDBSelection(tokenID, dbID, database, schema string) {
	if tokenID == "" || dbID == "" {
		return
	}
	s.sessMu.Lock()
	s.activeDB[tokenID+":"+dbID] = dbSelection{Database: database, Schema: schema}
	s.sessMu.Unlock()
}

// resolveSQLTarget resolves the DB config, applies dynamic database override (explicit arg or prior db_switch),
// and resolves the effective schema while preserving multi-tenant safety.
func (s *Server) resolveSQLTarget(c ToolCallContext, alias, database, schema string) (*store.DatabaseConfig, string, error) {
	cfg, resolvedSchema, err := s.resolveDBTarget(c, alias, schema, false)
	if err != nil {
		return nil, "", err
	}
	effDB := strings.TrimSpace(database)
	if effDB == "" {
		if sel, ok := s.getActiveDBSelection(c.Token.ID, cfg.ID); ok {
			if sel.Database != "" {
				effDB = sel.Database
			}
			if strings.TrimSpace(schema) == "" && sel.Schema != "" {
				resolvedSchema = sel.Schema
			}
		}
	} else if strings.TrimSpace(schema) == "" && (cfg.Kind == "postgres" || cfg.Kind == "mssql") && !strings.EqualFold(effDB, strings.TrimSpace(cfg.DBName)) {
		// Switching PostgreSQL/SQL Server database without explicit schema defaults to public/dbo instead of stale bound schema
		if cfg.Kind == "mssql" {
			resolvedSchema = "dbo"
		} else {
			resolvedSchema = "public"
		}
	}

	// Smart PostgreSQL / SQL Server multi-DB binding fix: if project binding put a database name in default_schema
	// and caller omitted `database`, check L1 cached database catalog and auto-route database + default schema.
	defaultTwoLevelSchema := "public"
	if cfg.Kind == "mssql" {
		defaultTwoLevelSchema = "dbo"
	}
	if effDB == "" && (cfg.Kind == "postgres" || cfg.Kind == "mssql") && resolvedSchema != "" && !strings.EqualFold(resolvedSchema, defaultTwoLevelSchema) && s.store != nil {
		if payload, _, ok := s.store.GetDBMetadataCache(cfg.ID, "databases"); ok && payload != "" {
			var cachedDBs []string
			if json.Unmarshal([]byte(payload), &cachedDBs) == nil {
				for _, dbName := range cachedDBs {
					if strings.EqualFold(dbName, resolvedSchema) {
						effDB = dbName
						resolvedSchema = defaultTwoLevelSchema
						break
					}
				}
			}
		}
	}

	if effDB != "" {
		cfg, err = dbconn.WithDatabase(cfg, effDB)
		if err != nil {
			return cfg, resolvedSchema, err
		}
	}
	return cfg, resolvedSchema, nil
}

func formatSQLTarget(cfg *store.DatabaseConfig, schema string) string {
	t := cfg.Alias
	dbName := dbconn.DefaultDatabaseFor(cfg)
	if (cfg.Kind == "postgres" || cfg.Kind == "mssql") && dbName != "" {
		t += "/" + dbName
	}
	if schema != "" && !strings.EqualFold(schema, dbName) {
		t += "/" + schema
	}
	return t
}

func compactTables(tables []dbconn.TableInfo, search string, limit int) ([]map[string]any, int, bool) {
	q := strings.ToLower(strings.TrimSpace(search))
	filtered := make([]dbconn.TableInfo, 0, len(tables))
	for _, t := range tables {
		if q == "" || strings.Contains(strings.ToLower(t.Name), q) {
			filtered = append(filtered, t)
		}
	}
	total := len(filtered)
	truncated := total > limit
	if truncated {
		filtered = filtered[:limit]
	}
	out := make([]map[string]any, 0, len(filtered))
	for _, t := range filtered {
		item := map[string]any{"name": t.Name}
		if t.Rows > 0 {
			item["rows"] = t.Rows
		}
		out = append(out, item)
	}
	return out, total, truncated
}

func containsIgnoreCase(list []string, target string) bool {
	for _, s := range list {
		if strings.EqualFold(s, target) {
			return true
		}
	}
	return false
}

func (s *Server) resolveSSHTarget(c ToolCallContext, alias string) (*store.SSHHost, *store.WorkspaceBinding, error) {
	ws := s.resolveWorkspace(c)
	var bindings []store.WorkspaceBinding
	if ws != nil {
		bindings, _ = s.store.ListWorkspaceBindings(ws.ID)
	}

	var host *store.SSHHost
	var matchedBind *store.WorkspaceBinding
	if alias == "" {
		for i := range bindings {
			b := &bindings[i]
			if b.ResourceType != "ssh" {
				continue
			}
			if b.IsDefault || host == nil {
				if cand, err := s.store.GetSSHHostWithSecret(b.ResourceID); err == nil && cand != nil {
					host = cand
					matchedBind = b
					if b.IsDefault {
						break
					}
				}
			}
		}
		if host == nil {
			all, _ := s.store.ListAllSSHHosts()
			if len(all) == 1 {
				host, _ = s.store.GetSSHHostWithSecret(all[0].ID)
			}
		}
		if host == nil {
			return nil, nil, errors.New("no SSH host specified and no default server bound to this project; call project_context or ssh_hosts first")
		}
	} else {
		h, err := s.store.GetSSHHostByAlias("", alias)
		if err != nil || h == nil {
			return nil, nil, fmt.Errorf("host %q not found", alias)
		}
		host = h
		for i := range bindings {
			if bindings[i].ResourceType == "ssh" && bindings[i].ResourceID == h.ID {
				matchedBind = &bindings[i]
				break
			}
		}
	}
	return host, matchedBind, nil
}

func (s *Server) registerDefaultTools() {
	// 0. Project Context Discovery (Maps cwd -> bound DBs/Schemas, SSH hosts/containers, rules, and .env keys)
	s.register(ToolSpec{
		Name:        "project_context",
		Description: "Discover workspace profile, bound DB/Redis/Search/SSH defaults, active_plans, active_handoffs, runbooks, and rules.",
		InputSchema: objSchema(map[string]any{
			"cwd": prop("string", "Optional current working directory path to auto-match a registered project workspace"),
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			reqCWD := strings.TrimSpace(argStr(c.Args, "cwd"))
			var ws *store.Workspace
			cwdMatched := true
			if reqCWD != "" {
				if matched, err := s.store.FindWorkspaceByCWD(reqCWD); err == nil && matched != nil {
					ws = matched
				} else {
					cwdMatched = false
				}
			}

			// If caller explicitly passed a cwd that does NOT match any registered project workspace,
			// do NOT leak an unrelated project's bindings/profile; instead return global shared pool resources.
			if reqCWD != "" && !cwdMatched {
				reg := make([]map[string]string, 0)
				if allWS, err := s.store.ListWorkspaces(); err == nil {
					for _, w := range allWS {
						reg = append(reg, map[string]string{"name": w.Name, "path": w.Path})
					}
				}
				return ToolResult{
					Data: map[string]any{
						"scope":                 "global_only",
						"cwd_matched":           false,
						"requested_cwd":         reqCWD,
						"global_resources":      s.buildGlobalResourceCatalog(c.Token.Scopes),
						"registered_workspaces": reg,
						"hint":                  "Current directory is not registered as a project workspace. Global pool resources (databases, search_engines, servers, custom_tools, upstream_mcps) can be called directly with an explicit alias. Add this directory in Devgent Box Projects to enable CodeGraph, Plans, Runbooks, and auto-default bindings.",
					},
					Target:         "global-pool",
					PrivacySummary: "global shared pool (cwd not registered as project)",
				}, nil
			}

			if ws == nil {
				ws = c.Workspace
			}
			if ws == nil {
				wss, _ := s.store.ListWorkspaces()
				if len(wss) > 0 {
					ws = &wss[0]
				}
			}
			if ws == nil {
				return ToolResult{
					Data: map[string]any{
						"scope":            "global_only",
						"cwd_matched":      false,
						"global_resources": s.buildGlobalResourceCatalog(c.Token.Scopes),
						"hint":             "No project workspace configured yet; global pool resources can still be called directly by alias.",
					},
					Target:         "global-pool",
					PrivacySummary: "global shared pool",
				}, nil
			}
			bindings, _ := s.store.ListWorkspaceBindings(ws.ID)
			rules, _ := s.store.ListCodeRules(ws.ID)
			envs, _ := s.store.ListEnvVars(ws.ID, "", false)
			runbooks, _ := s.store.ListProjectRunbooks(ws.ID)
			services, _ := s.store.ListProjectServices(ws.ID)
			profile := project.Discover(ws.Path)
			if aip := s.store.GetProjectAIProfile(ws.ID); aip != nil {
				profile.AISummary = aip.Summary
				profile.AIArchitecture = aip.Architecture
				profile.AISource = aip.Source
				profile.AIUpdatedAt = aip.UpdatedAt
			}

			allDBWritable := map[string]bool{}
			if allDBs, err := s.store.ListAllDatabases(); err == nil {
				for _, d := range allDBs {
					allDBWritable[d.ID] = !d.ReadOnly
				}
			}
			boundDBs := make([]map[string]any, 0)
			boundSSH := make([]map[string]any, 0)
			boundSearch := make([]map[string]any, 0)
			for _, b := range bindings {
				if b.ResourceType == "database" {
					if (b.Kind == "redis" && !c.Token.Scopes.AllowsRedis(b.Alias)) || (b.Kind != "redis" && !c.Token.Scopes.AllowsDB(b.Alias)) {
						continue
					}
					entry := map[string]any{
						"alias":      b.Alias,
						"kind":       b.Kind,
						"is_default": b.IsDefault,
						"writable":   allDBWritable[b.ResourceID],
					}
					if b.DefaultSchema != "" {
						entry["default_schema"] = b.DefaultSchema
					}
					if b.KeyPrefix != "" {
						entry["key_prefix"] = b.KeyPrefix
					}
					if b.Note != "" {
						entry["note"] = b.Note
					}
					boundDBs = append(boundDBs, entry)
				} else if b.ResourceType == "ssh" {
					if !c.Token.Scopes.AllowsSSH(b.Alias) {
						continue
					}
					boundSSH = append(boundSSH, map[string]any{
						"alias":      b.Alias,
						"host":       b.Host,
						"is_default": b.IsDefault,
						"log_paths":  b.LogPaths,
						"containers": b.Containers,
						"note":       b.Note,
					})
				} else if b.ResourceType == "search" {
					if !c.Token.Scopes.AllowsSearch(b.Alias) {
						continue
					}
					boundSearch = append(boundSearch, map[string]any{
						"alias":         b.Alias,
						"kind":          b.Kind,
						"endpoint":      b.Host,
						"is_default":    b.IsDefault,
						"default_index": b.DefaultSchema,
						"note":          b.Note,
					})
				}
			}

			pinnedRunbooks := make([]map[string]any, 0)
			for _, rb := range runbooks {
				if rb.Pinned {
					pinnedRunbooks = append(pinnedRunbooks, map[string]any{
						"title":    rb.Title,
						"category": rb.Category,
						"content":  rb.Content,
					})
				}
			}

			localServices := make([]map[string]any, 0, len(services))
			for _, sv := range services {
				status := "stopped"
				if s.runner != nil {
					status = s.runner.Status(sv.ID).Status
				}
				localServices = append(localServices, map[string]any{
					"name":     sv.Name,
					"env_name": sv.EnvName,
					"port":     sv.Port,
					"status":   status,
				})
			}

			projInfo := map[string]any{
				"id":       ws.ID,
				"name":     ws.Name,
				"path":     ws.Path,
				"vcs_kind": ws.VCSKind,
			}
			activeBranch := ""
			if branch, head, dirty := scm.CurrentStatus(ctx, ws.Path); branch != "" {
				activeBranch = branch
				projInfo["branch"] = branch
				if head != "" {
					projInfo["head"] = head
				}
				if dirty > 0 {
					projInfo["dirty_files"] = dirty
				}
			}

			activeHandoffs := make([]map[string]any, 0)
			if hList, err := s.store.ListProjectHandoffs(ws.ID, activeBranch, false); err == nil {
				for i, h := range hList {
					if i >= 5 {
						break
					}
					activeHandoffs = append(activeHandoffs, map[string]any{
						"id":           h.ID,
						"branch":       h.Branch,
						"title":        h.Title,
						"summary":      h.Summary,
						"author_agent": h.AuthorAgent,
						"updated_at":   h.UpdatedAt,
					})
				}
			}

			activePlans := make([]map[string]any, 0)
			if pList, err := s.store.ListProjectPlans(ws.ID, activeBranch, ""); err == nil {
				for _, p := range pList {
					if p.Status == "completed" {
						continue
					}
					doneCnt := 0
					for _, st := range p.Steps {
						if st.Status == "done" {
							doneCnt++
						}
					}
					activePlans = append(activePlans, map[string]any{
						"id":       p.ID,
						"title":    p.Title,
						"status":   p.Status,
						"branch":   p.Branch,
						"goal":     p.Goal,
						"progress": fmt.Sprintf("%d/%d", doneCnt, len(p.Steps)),
					})
					if len(activePlans) >= 4 {
						break
					}
				}
			}

			respData := map[string]any{
				"scope":            "project",
				"cwd_matched":      cwdMatched,
				"project":          projInfo,
				"profile":          profile,
				"bound_databases":  boundDBs,
				"global_resources": s.buildGlobalResourceCatalog(c.Token.Scopes),
				"active_handoffs":  activeHandoffs,
				"active_plans":     activePlans,
			}
			if len(boundSSH) > 0 {
				respData["bound_servers"] = boundSSH
			}
			if len(boundSearch) > 0 {
				respData["bound_search_engines"] = boundSearch
			}
			if len(pinnedRunbooks) > 0 {
				respData["pinned_runbooks"] = pinnedRunbooks
			}
			if len(runbooks) > 0 {
				respData["total_runbooks"] = len(runbooks)
			}
			if len(localServices) > 0 {
				respData["local_services"] = localServices
			}
			if len(rules) > 0 {
				respData["code_rules"] = rules
			}
			if len(envs) > 0 {
				respData["env_var_count"] = len(envs)
			}
			return ToolResult{
				Data:           respData,
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("%d dbs · %d search · %d servers · %d runbooks · %d services", len(boundDBs), len(boundSearch), len(boundSSH), len(runbooks), len(localServices)),
			}, nil
		},
	})

	// 1. Repository Evolution & Risk Radar
	s.register(ToolSpec{
		Name:        "repo_history",
		Description: "Get recent Git/SVN commits and contributor summary for the workspace.",
		InputSchema: objSchema(map[string]any{
			"cwd":   prop("string", "Optional working directory path to select project workspace"),
			"limit": prop("integer", "Max commits to inspect (default 30)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			dash := scm.BuildDashboard(ctx, ws.Path, argInt(c.Args, "limit", 60))
			return ToolResult{
				Data:           dash,
				Target:         ws.Name,
				PrivacySummary: fmt.Sprintf("%s · %d commits · %d risks", dash.VCSKind, dash.TotalCommits, len(dash.Risks)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "repo_diff",
		Description: "Get unified diff of a Git commit hash or SVN revision.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":  prop("string", "Optional working directory path"),
			"hash": prop("string", "Commit SHA or SVN revision (e.g. a94f21c or r120)"),
		}, "hash"),
		Visible: func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			hash := argStr(c.Args, "hash")
			diff, err := scm.GetCommitDiff(ctx, ws.Path, hash)
			if err != nil {
				return ToolResult{Target: hash}, err
			}
			return ToolResult{
				Data:           map[string]any{"hash": hash, "diff": diff},
				Target:         hash,
				PrivacySummary: vault.DigestSummary([]byte(diff)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "repo_risk_radar",
		Description: "Get frequently changed files, co-changed file pairs, and path coding rules.",
		InputSchema: objSchema(map[string]any{
			"cwd":  prop("string", "Optional working directory path"),
			"path": prop("string", "Optional file path filter"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.RepoRead },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			dash := scm.BuildDashboard(ctx, ws.Path, 200)
			rules, _ := s.store.ListCodeRules(ws.ID)
			filter := argStr(c.Args, "path")
			co := dash.CoChanges
			risks := dash.Risks
			if filter != "" {
				var fCo []scm.CoChangePair
				for _, p := range co {
					if strings.Contains(p.FileA, filter) || strings.Contains(p.FileB, filter) {
						fCo = append(fCo, p)
					}
				}
				var fRisk []scm.RiskFile
				for _, r := range risks {
					if strings.Contains(r.Path, filter) {
						fRisk = append(fRisk, r)
					}
				}
				co, risks = fCo, fRisk
			}
			return ToolResult{
				Data: map[string]any{
					"workspace": ws.Name,
					"risks":     risks,
					"cochanges": co,
					"rules":     rules,
				},
				Target:         filter,
				PrivacySummary: fmt.Sprintf("%d risks · %d cochanges · %d rules", len(risks), len(co), len(rules)),
			}, nil
		},
	})

	// 2. Database & Redis Tools (Token-efficient, supports PostgreSQL multi-database switching)
	s.register(ToolSpec{
		Name:        "db_schema",
		Description: "List authorized databases, filter cached tenant DBs/schemas locally, or list tables.",
		InputSchema: objSchema(map[string]any{
			"cwd":      prop("string", "Optional project directory for auto-selecting bound database"),
			"alias":    prop("string", "Database alias. Omit to list all authorized data sources."),
			"database": prop("string", "Target database name (e.g. PostgreSQL tenant DB). Omit to use active/default database."),
			"schema":   prop("string", "Target schema name (or MySQL DB). Provide with/without database to list tables."),
			"search":   prop("string", "Keyword filter applied locally to cached databases/schemas/tables (saves tokens & DB load)."),
			"limit":    prop("integer", "Max items to return (default 30, max 100)."),
			"refresh":  prop("boolean", "Bypass local metadata cache and re-sync from server."),
		}),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 || len(sc.RedisAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			schema := argStr(c.Args, "schema")
			search := argStr(c.Args, "search")
			// Auto-route to the project's bound default DB & search tables when caller passes search (e.g. cwd + search="user")
			autoSearchTables := false
			if alias == "" && database == "" && schema == "" {
				if search != "" {
					if cfgAuto, schAuto, errAuto := s.resolveSQLTarget(c, "", "", ""); errAuto == nil && cfgAuto != nil {
						alias = cfgAuto.Alias
						if schAuto != "" {
							schema = schAuto
						} else {
							schema = dbconn.DefaultSchemaFor(cfgAuto)
						}
						autoSearchTables = true
					}
				}
			}
			if alias == "" && database == "" && schema == "" {
				all, err := s.store.ListDatabases(c.Token.WorkspaceID)
				if err != nil {
					return ToolResult{}, err
				}
				allowed := make([]map[string]any, 0)
				for _, d := range all {
					if (d.Kind == "redis" && c.Token.Scopes.AllowsRedis(d.Alias)) || (d.Kind != "redis" && c.Token.Scopes.AllowsDB(d.Alias)) {
						entry := map[string]any{
							"alias":            d.Alias,
							"kind":             d.Kind,
							"writable":         !d.ReadOnly,
							"default_database": dbconn.DefaultDatabaseFor(&d),
							"default_schema":   dbconn.DefaultSchemaFor(&d),
						}
						if sel, ok := s.getActiveDBSelection(c.Token.ID, d.ID); ok && sel.Database != "" {
							entry["active_database"] = sel.Database
						}
						if d.Note != "" {
							entry["note"] = d.Note
						}
						allowed = append(allowed, entry)
					}
				}
				return ToolResult{Data: allowed, Target: "all", PrivacySummary: fmt.Sprintf("%d sources", len(allowed))}, nil
			}

			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token is not authorized for database %q", cfg.Alias)
			}

			limit := argInt(c.Args, "limit", 30)
			if limit <= 0 {
				limit = 30
			}
			if limit > 100 {
				limit = 100
			}
			refresh := argBool(c.Args, "refresh", false)

			// When caller specifies database, schema, or auto-routed cwd+search, return compact L2 cached tables
			if database != "" || schema != "" || autoSearchTables {
				effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
				target := formatSQLTarget(cfg, effSchema)
				if sErr != nil {
					return ToolResult{Target: target, Denied: true, PrivacySummary: sErr.Error()}, sErr
				}
				tRes, err := s.db.ListTablesCached(ctx, cfg, effSchema, refresh)
				if err != nil {
					return ToolResult{Target: target}, err
				}
				compact, totalTables, truncated := compactTables(tRes.Tables, search, limit)
				cacheTag := "live"
				if tRes.FromCache {
					cacheTag = "cached"
				}
				payload := map[string]any{
					"alias":        cfg.Alias,
					"kind":         cfg.Kind,
					"database":     tRes.Database,
					"schema":       tRes.Schema,
					"tables":       compact,
					"total_tables": totalTables,
					"truncated":    truncated,
					"from_cache":   tRes.FromCache,
				}
				if cfg.Note != "" {
					payload["note"] = cfg.Note
				}
				if truncated {
					payload["hint"] = "Table list truncated; pass `search` to filter locally."
				}
				return ToolResult{
					Data:           payload,
					Target:         target,
					PrivacySummary: fmt.Sprintf("%d/%d tables (%s)", len(compact), totalTables, cacheTag),
				}, nil
			}

			// PostgreSQL / SQL Server catalog discovery: return L1 cached databases list (filtered locally by search)
			if cfg.Kind == "postgres" || cfg.Kind == "mssql" {
				dRes, err := s.db.ListDatabases(ctx, cfg, search, limit, refresh)
				if err != nil {
					return ToolResult{Target: cfg.Alias}, err
				}
				cacheTag := "live"
				if dRes.FromCache {
					cacheTag = "cached"
				}
				payload := map[string]any{
					"alias":            cfg.Alias,
					"kind":             cfg.Kind,
					"active_database":  dbconn.DefaultDatabaseFor(cfg),
					"default_database": dRes.DefaultDatabase,
					"databases":        dRes.Databases,
					"total_databases":  dRes.TotalDatabases,
					"matched_count":    dRes.MatchedCount,
					"truncated":        dRes.Truncated,
					"from_cache":       dRes.FromCache,
				}
				if cfg.Note != "" {
					payload["note"] = cfg.Note
				}
				if dRes.Truncated {
					payload["hint"] = "Pass `search` to filter cached databases locally, or call `db_switch` / pass `database` to inspect tables."
				}
				return ToolResult{
					Data:           payload,
					Target:         cfg.Alias,
					PrivacySummary: fmt.Sprintf("%d/%d dbs (%s)", len(dRes.Databases), dRes.TotalDatabases, cacheTag),
				}, nil
			}

			// MySQL / SQLite: return L1 cached schemas (= databases in MySQL)
			sRes, err := s.db.ListSchemas(ctx, cfg, search, limit, refresh)
			if err != nil {
				return ToolResult{Target: cfg.Alias}, err
			}
			cacheTag := "live"
			if sRes.FromCache {
				cacheTag = "cached"
			}
			payload := map[string]any{
				"alias":          cfg.Alias,
				"kind":           cfg.Kind,
				"default_schema": sRes.DefaultSchema,
				"schemas":        sRes.Schemas,
				"total_schemas":  sRes.TotalSchemas,
				"matched_count":  sRes.MatchedCount,
				"truncated":      sRes.Truncated,
				"from_cache":     sRes.FromCache,
			}
			if cfg.Note != "" {
				payload["note"] = cfg.Note
			}
			if sRes.Truncated {
				payload["hint"] = "Pass `search` to filter locally, or pass `schema` to list tables."
			}
			return ToolResult{
				Data:           payload,
				Target:         cfg.Alias,
				PrivacySummary: fmt.Sprintf("%d/%d schemas (%s)", len(sRes.Schemas), sRes.TotalSchemas, cacheTag),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_switch",
		Description: "Switch active database/schema for subsequent SQL tool calls on this server.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":      prop("string", "Optional project directory for auto-selecting bound database"),
			"alias":    prop("string", "Optional database alias"),
			"database": prop("string", "Target database name to switch to"),
			"schema":   prop("string", "Optional schema inside the target database (defaults to public for PostgreSQL)"),
		}, "database"),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			schema := argStr(c.Args, "schema")
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			// Verify target database is reachable & warm its L1/L2 cache
			sRes, err := s.db.ListSchemas(ctx, cfg, "", 20, false)
			if err != nil {
				return ToolResult{Target: formatSQLTarget(cfg, resolvedSchema)}, err
			}
			effSchema := strings.TrimSpace(resolvedSchema)
			if effSchema == "" || (len(sRes.Schemas) > 0 && !containsIgnoreCase(sRes.Schemas, effSchema)) {
				effSchema = sRes.DefaultSchema
			}
			effDB := dbconn.DefaultDatabaseFor(cfg)
			s.setActiveDBSelection(c.Token.ID, cfg.ID, effDB, effSchema)

			topNames := make([]string, 0, 15)
			tableCount := 0
			if tRes, tErr := s.db.ListTablesCached(ctx, cfg, effSchema, false); tErr == nil {
				tableCount = len(tRes.Tables)
				for i := 0; i < len(tRes.Tables) && i < 15; i++ {
					topNames = append(topNames, tRes.Tables[i].Name)
				}
			}
			target := formatSQLTarget(cfg, effSchema)
			return ToolResult{
				Data: map[string]any{
					"alias":       cfg.Alias,
					"database":    effDB,
					"schema":      effSchema,
					"schemas":     sRes.Schemas,
					"table_count": tableCount,
					"top_tables":  topNames,
				},
				Target:         target,
				PrivacySummary: fmt.Sprintf("switched -> %s (%d tables)", effDB, tableCount),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_query",
		Description: "Run a read-only query (SQL for PG/MySQL/ClickHouse/MSSQL/Oracle/SQLite, or JSON/collection.find() for MongoDB) with automatic row limits and column masking.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":      prop("string", "Optional project directory for auto-selecting bound database"),
			"alias":    prop("string", "Optional database alias"),
			"database": prop("string", "Optional target database name (overrides active/default database for this call)"),
			"schema":   prop("string", "Optional schema name"),
			"sql":      prop("string", "Read-only SQL statement (SELECT / WITH / EXPLAIN / SHOW) or MongoDB JSON / collection.find({...})"),
		}, "sql"),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			rawSQL := argStr(c.Args, "sql")
			schema := argStr(c.Args, "schema")
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
			target := formatSQLTarget(cfg, effSchema)
			if sErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked schema: " + sErr.Error()}, sErr
			}
			if _, vErr := policy.ValidateReadOnlySQLForKind(cfg.Kind, rawSQL, cfg.MaxRows); vErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked query: " + vErr.Error()}, vErr
			}
			res, err := s.db.QueryReadOnly(ctx, cfg, effSchema, rawSQL)
			if err != nil {
				errMsg := err.Error()
				if strings.Contains(strings.ToLower(errMsg), "does not exist") || strings.Contains(strings.ToLower(errMsg), "doesn't exist") {
					err = fmt.Errorf("%w [hint: queried database=%q schema=%q on %q; if targeting another tenant DB pass database=\"...\" or call db_schema(alias=%q, search=\"...\")]", err, dbconn.DefaultDatabaseFor(cfg), effSchema, cfg.Alias, cfg.Alias)
				}
				return ToolResult{Target: target}, err
			}
			summary := fmt.Sprintf("%d rows · %dms", res.RowCount, res.DurationMs)
			if len(res.MaskedCols) > 0 {
				summary += fmt.Sprintf(" · masked(%s)", strings.Join(res.MaskedCols, ","))
			}
			return ToolResult{Data: res, Target: target, PrivacySummary: summary}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_execute",
		Description: "Execute write SQL (or MongoDB write JSON op) on a writable DB. Multi-statement statements[] runs in an ACID transaction where supported (PG/MySQL/MSSQL/Oracle/SQLite). Confirm with user first.",
		InputSchema: objSchema(map[string]any{
			"cwd":        prop("string", "Optional project directory"),
			"alias":      prop("string", "Optional database alias (omit for project default)"),
			"database":   prop("string", "Optional target database name"),
			"schema":     prop("string", "Optional schema name"),
			"sql":        prop("string", "Single write SQL statement (UPDATE/DELETE must include WHERE) or MongoDB write JSON op"),
			"statements": strArrayProp("Atomic tx SQL list (all-or-nothing, alternative to sql; not supported on ClickHouse/MongoDB)"),
		}),
		Annotations: writeHints("Execute Database Write SQL", true),
		Visible:     func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			rawSQL := argStr(c.Args, "sql")
			statements := argStrSlice(c.Args, "statements")
			schema := argStr(c.Args, "schema")
			if len(statements) == 0 && rawSQL != "" {
				statements = []string{rawSQL}
			}
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			if cfg.ReadOnly {
				err := fmt.Errorf("database %q is read-only; enable「允许写入」for this database in Devgent Box Data settings to permit writes", cfg.Alias)
				return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: "blocked: database readonly"}, err
			}
			effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
			target := formatSQLTarget(cfg, effSchema)
			if sErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked schema: " + sErr.Error()}, sErr
			}
			if len(statements) == 0 {
				err := fmt.Errorf("either sql or statements[] is required")
				return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked write SQL: empty"}, err
			}
			for i, stSQL := range statements {
				if _, vErr := policy.ValidateWriteQueryForKind(cfg.Kind, stSQL, len(statements)); vErr != nil {
					if len(statements) > 1 {
						vErr = fmt.Errorf("statement #%d blocked: %w", i+1, vErr)
					}
					return ToolResult{Target: target, Denied: true, PrivacySummary: "blocked write query: " + vErr.Error()}, vErr
				}
			}
			res, err := s.db.ExecuteWriteBatch(ctx, cfg, effSchema, statements)
			if err != nil {
				errMsg := err.Error()
				if strings.Contains(strings.ToLower(errMsg), "does not exist") || strings.Contains(strings.ToLower(errMsg), "doesn't exist") {
					err = fmt.Errorf("%w [hint: executed on database=%q schema=%q on %q; pass database=\"...\" if targeting another tenant DB]", err, dbconn.DefaultDatabaseFor(cfg), effSchema, cfg.Alias)
				}
				return ToolResult{Target: target}, err
			}
			summary := fmt.Sprintf("WRITE · %d rows affected · %dms", res.RowsAffected, res.DurationMs)
			if len(statements) > 1 {
				summary = fmt.Sprintf("WRITE TX (%d stmts) · %d rows affected · %dms", len(statements), res.RowsAffected, res.DurationMs)
			}
			return ToolResult{Data: res, Target: target, PrivacySummary: summary}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_describe_table",
		Description: "Get columns, types, keys, and comments for a SQL table (or sampled fields for a MongoDB collection).",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":      prop("string", "Optional project directory"),
			"alias":    prop("string", "Optional database alias"),
			"database": prop("string", "Optional target database name"),
			"schema":   prop("string", "Optional schema name"),
			"table":    prop("string", "Table name (or schema.table)"),
		}, "table"),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			table := argStr(c.Args, "table")
			schema := argStr(c.Args, "schema")
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
			target := formatSQLTarget(cfg, effSchema) + "." + table
			if sErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: sErr.Error()}, sErr
			}
			cols, err := s.db.DescribeTable(ctx, cfg, effSchema, table)
			if err != nil {
				return ToolResult{Target: target}, err
			}
			resp := map[string]any{"alias": cfg.Alias, "database": dbconn.DefaultDatabaseFor(cfg), "schema": effSchema, "table": table, "columns": cols}
			// Cross-asset linkage: attach compact code references when cwd matches an indexed workspace
			if s.codegraph != nil && c.Token != nil && c.Token.Scopes.RepoRead {
				if ws := s.resolveWorkspace(c); ws != nil {
					if err := s.codegraph.EnsureIndex(ctx, ws.ID, ws.Path, false); err == nil {
						if tr, tErr := s.codegraph.FindTableReferences(ctx, ws.ID, table, 6); tErr == nil && (tr.TotalMatches > 0 || len(tr.Constraints) > 0) {
							resp["code_impact"] = tr
						}
					}
				}
			}
			return ToolResult{
				Data:           resp,
				Target:         target,
				PrivacySummary: fmt.Sprintf("%d columns", len(cols)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "db_explain",
		Description: "Run read-only EXPLAIN plan for a SQL or MongoDB query.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":      prop("string", "Optional project directory"),
			"alias":    prop("string", "Optional database alias"),
			"database": prop("string", "Optional target database name"),
			"schema":   prop("string", "Optional schema name"),
			"sql":      prop("string", "Read-only SQL statement to explain"),
		}, "sql"),
		Visible: func(sc policy.Scopes) bool { return len(sc.DBAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			database := argStr(c.Args, "database")
			rawSQL := argStr(c.Args, "sql")
			schema := argStr(c.Args, "schema")
			cfg, resolvedSchema, rErr := s.resolveSQLTarget(c, alias, database, schema)
			if rErr != nil {
				if cfg != nil {
					return ToolResult{Target: cfg.Alias, Denied: true, PrivacySummary: rErr.Error()}, rErr
				}
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsDB(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies database %q", cfg.Alias)
			}
			effSchema, sErr := dbconn.ResolveEffectiveSchema(cfg, resolvedSchema)
			target := formatSQLTarget(cfg, effSchema)
			if sErr != nil {
				return ToolResult{Target: target, Denied: true, PrivacySummary: sErr.Error()}, sErr
			}
			plan, err := s.db.Explain(ctx, cfg, effSchema, rawSQL)
			if err != nil {
				return ToolResult{Target: target}, err
			}
			return ToolResult{
				Data:           map[string]any{"alias": cfg.Alias, "database": dbconn.DefaultDatabaseFor(cfg), "schema": effSchema, "plan": plan},
				Target:         target,
				PrivacySummary: vault.DigestSummary([]byte(plan)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "redis_scan",
		Description: "Scan Redis keys safely via cursor SCAN (never KEYS *).",
		InputSchema: objSchema(map[string]any{
			"cwd":     prop("string", "Optional project directory"),
			"alias":   prop("string", "Optional Redis alias"),
			"pattern": prop("string", "Glob pattern (default *)"),
			"cursor":  prop("integer", "Scan cursor (default 0)"),
		}),
		Visible: func(sc policy.Scopes) bool { return len(sc.RedisAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "alias")
			cfg, _, rErr := s.resolveDBTarget(c, alias, "", true)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsRedis(cfg.Alias) {
				return ToolResult{Target: cfg.Alias, Denied: true}, fmt.Errorf("token scope denies redis %q", cfg.Alias)
			}
			res, err := s.db.RedisScan(ctx, cfg, argStr(c.Args, "pattern"), uint64(argInt(c.Args, "cursor", 0)), 30)
			if err != nil {
				return ToolResult{Target: cfg.Alias}, err
			}
			return ToolResult{
				Data:           res,
				Target:         cfg.Alias,
				PrivacySummary: fmt.Sprintf("scanned %d keys · next_cursor=%d", len(res.Keys), res.Cursor),
			}, nil
		},
	})

	// 3. SSH & Docker Tools (Global pool + Project binding auto-routing)
	s.register(ToolSpec{
		Name:        "ssh_hosts",
		Description: "List authorized SSH hosts, allowed roots, and host notes.",
		InputSchema: objSchema(nil),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			all, err := s.store.ListAllSSHHosts()
			if err != nil {
				return ToolResult{}, err
			}
			allowed := make([]map[string]any, 0)
			for _, h := range all {
				if c.Token.Scopes.AllowsSSH(h.Alias) {
					rootsPolicy := "strict_allowlist"
					if len(h.AllowedRoots) == 0 {
						rootsPolicy = "unrestricted_except_sensitive_files"
					}
					allowed = append(allowed, map[string]any{
						"alias":                h.Alias,
						"writable":             !h.ReadOnly,
						"allowed_roots":        h.AllowedRoots,
						"allowed_roots_policy": rootsPolicy,
						"note":                 h.Note,
					})
				}
			}
			return ToolResult{Data: allowed, Target: "all", PrivacySummary: fmt.Sprintf("listed %d hosts", len(allowed))}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ssh_metrics",
		Description: "Collect live CPU, memory, disk, ports, and top processes from an SSH host.",
		InputSchema: objSchema(map[string]any{
			"cwd":  prop("string", "Optional project directory"),
			"host": prop("string", "Optional SSH host alias"),
		}),
		Visible: func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			h, _, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			res, err := s.ssh.CollectMetrics(ctx, h)
			if err != nil {
				return ToolResult{Target: h.Alias}, err
			}
			return ToolResult{
				Data:           res.Current,
				Target:         h.Alias,
				PrivacySummary: fmt.Sprintf("cpu=%.1f%% mem=%.1f%% disk=%.1f%%", res.Current.CPUPercent, res.Current.MemPercent, res.Current.DiskPercent),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ssh_exec",
		Description: "Run a policy-checked shell command on an authorized SSH host.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":        prop("string", "Optional project directory"),
			"host":       prop("string", "Optional SSH host alias"),
			"command":    prop("string", "Shell command to run"),
			"background": prop("boolean", "Run asynchronously for long tasks and return job_id"),
		}, "command"),
		Visible: func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			cmd := argStr(c.Args, "command")
			h, _, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			effectiveReadOnly := h.ReadOnly && c.Token.Scopes.SSHReadOnly
			if vErr := policy.ValidateSSHCommand(cmd, effectiveReadOnly, h.CmdPolicyMode, h.CmdPatterns); vErr != nil {
				return ToolResult{Target: h.Alias, Denied: true, PrivacySummary: "blocked cmd: " + vErr.Error()}, vErr
			}
			if bg, _ := c.Args["background"].(bool); bg {
				job, err := s.ssh.StartBackgroundJob(h, cmd, effectiveReadOnly)
				if err != nil {
					return ToolResult{Target: h.Alias}, err
				}
				return ToolResult{Data: job, Target: h.Alias, PrivacySummary: "started background " + job.ID}, nil
			}
			res, err := s.ssh.Exec(ctx, h, cmd, effectiveReadOnly, 20)
			if err != nil {
				return ToolResult{Target: h.Alias}, err
			}
			return ToolResult{
				Data:           res,
				Target:         h.Alias,
				PrivacySummary: fmt.Sprintf("exit=%d · %s", res.ExitCode, vault.DigestSummary([]byte(res.Stdout))),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ssh_job_status",
		Description: "Check status and output of an async SSH background job.",
		InputSchema: objSchemaReq(map[string]any{"job_id": prop("string", "Background job ID")}, "job_id"),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			jobID := argStr(c.Args, "job_id")
			job, ok := s.ssh.GetJob(jobID)
			if !ok {
				return ToolResult{Target: jobID}, fmt.Errorf("background job %q not found", jobID)
			}
			if !c.Token.Scopes.AllowsSSH(job.HostAlias) {
				return ToolResult{Target: jobID, Denied: true}, fmt.Errorf("token scope denies host %q", job.HostAlias)
			}
			return ToolResult{
				Data:           job,
				Target:         job.HostAlias + "/" + jobID,
				PrivacySummary: fmt.Sprintf("status=%s · %s", job.Status, vault.DigestSummary([]byte(job.Output))),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ssh_list_dir",
		Description: "List files and subdirectories in a remote directory inside the SSH host's allowedRoots sandbox.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":  prop("string", "Optional project directory"),
			"host": prop("string", "Optional SSH host alias"),
			"path": prop("string", "Absolute remote directory path inside allowedRoots"),
		}, "path"),
		Annotations: readOnlyHints("List Remote Directory (SFTP)"),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			dir := argStr(c.Args, "path")
			h, _, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			if _, pErr := policy.ValidateAllowedPath(dir, h.AllowedRoots); pErr != nil {
				return ToolResult{Target: h.Alias + ":" + dir, Denied: true, PrivacySummary: pErr.Error()}, pErr
			}
			entries, err := s.ssh.SFTPList(ctx, h, dir)
			if err != nil {
				return ToolResult{Target: h.Alias + ":" + dir}, err
			}
			return ToolResult{
				Data:           map[string]any{"host": h.Alias, "path": dir, "count": len(entries), "entries": entries},
				Target:         h.Alias + ":" + dir,
				PrivacySummary: fmt.Sprintf("listed %d entries", len(entries)),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ssh_read_file",
		Description: "Read a remote file inside the SSH host's allowedRoots sandbox.",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":  prop("string", "Optional project directory"),
			"host": prop("string", "Optional SSH host alias"),
			"path": prop("string", "Absolute remote file path inside allowedRoots"),
		}, "path"),
		Annotations: readOnlyHints("Read Remote File (SFTP)"),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			rpath := argStr(c.Args, "path")
			h, _, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			if _, pErr := policy.ValidateSafeRemoteFile(rpath, h.AllowedRoots); pErr != nil {
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: pErr.Error()}, pErr
			}
			data, trunc, err := s.ssh.SFTPReadFile(ctx, h, rpath, 128*1024)
			if err != nil {
				return ToolResult{Target: h.Alias + ":" + rpath}, err
			}
			return ToolResult{
				Data:           map[string]any{"path": rpath, "truncated": trunc, "content": string(data)},
				Target:         h.Alias + ":" + rpath,
				PrivacySummary: vault.DigestSummary(data),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ssh_download",
		Description: "Download a remote file directly to a local path via SFTP (zero-token transfer, up to 512MB).",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":        prop("string", "Optional project directory"),
			"host":       prop("string", "Optional SSH host alias"),
			"path":       prop("string", "Absolute remote file path inside allowedRoots"),
			"local_path": prop("string", "Local destination file path or directory"),
			"overwrite":  prop("boolean", "Overwrite existing local file (default true)"),
		}, "path", "local_path"),
		Annotations: readOnlyHints("Download Remote File (SFTP)"),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			rpath := argStr(c.Args, "path")
			lpath := argStr(c.Args, "local_path")
			overwrite := argBool(c.Args, "overwrite", true)
			h, _, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			if _, pErr := policy.ValidateSafeRemoteFile(rpath, h.AllowedRoots); pErr != nil {
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: pErr.Error()}, pErr
			}
			if _, lErr := policy.ValidateSafeLocalPath(lpath); lErr != nil {
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: lErr.Error()}, lErr
			}
			res, err := s.ssh.SFTPDownload(ctx, h, rpath, lpath, overwrite)
			if err != nil {
				return ToolResult{Target: h.Alias + ":" + rpath}, err
			}
			return ToolResult{
				Data:           res,
				Target:         h.Alias + ":" + res.RemotePath,
				PrivacySummary: fmt.Sprintf("DOWNLOAD %d B -> %s (%dms)", res.Bytes, res.LocalPath, res.DurationMs),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ssh_upload",
		Description: "Upload a local file directly to a remote path via SFTP (zero-token transfer, up to 512MB, requires writable host).",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":        prop("string", "Optional project directory"),
			"host":       prop("string", "Optional SSH host alias"),
			"local_path": prop("string", "Local source file path"),
			"path":       prop("string", "Remote destination file path or directory inside allowedRoots"),
			"overwrite":  prop("boolean", "Overwrite existing remote file (default true)"),
		}, "local_path", "path"),
		Annotations: writeHints("Upload File to Remote Host (SFTP)", true),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			lpath := argStr(c.Args, "local_path")
			rpath := argStr(c.Args, "path")
			overwrite := argBool(c.Args, "overwrite", true)
			h, _, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			if h.ReadOnly && c.Token.Scopes.SSHReadOnly {
				err := fmt.Errorf("server %q is read-only; enable「允许 Agent 写入与运维」in Devgent Box Servers settings to permit file upload", h.Alias)
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: "blocked: server readonly"}, err
			}
			if _, lErr := policy.ValidateSafeLocalPath(lpath); lErr != nil {
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: lErr.Error()}, lErr
			}
			if _, pErr := policy.ValidateSafeRemoteFile(rpath, h.AllowedRoots); pErr != nil {
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: pErr.Error()}, pErr
			}
			res, err := s.ssh.SFTPUpload(ctx, h, lpath, rpath, overwrite)
			if err != nil {
				return ToolResult{Target: h.Alias + ":" + rpath}, err
			}
			return ToolResult{
				Data:           res,
				Target:         h.Alias + ":" + res.RemotePath,
				PrivacySummary: fmt.Sprintf("UPLOAD %d B -> %s (%dms)", res.Bytes, res.RemotePath, res.DurationMs),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "ssh_write_file",
		Description: "Write UTF-8 text content to a remote file inside allowedRoots (auto .bak backup, requires writable host).",
		InputSchema: objSchemaReq(map[string]any{
			"cwd":     prop("string", "Optional project directory"),
			"host":    prop("string", "Optional SSH host alias"),
			"path":    prop("string", "Absolute remote file path inside allowedRoots"),
			"content": prop("string", "UTF-8 file content to write (max 2MB)"),
			"backup":  prop("boolean", "Save .bak backup before overwriting (default true)"),
		}, "path", "content"),
		Annotations: writeHints("Write Remote File (SFTP)", true),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			rpath := argStr(c.Args, "path")
			content, _ := c.Args["content"].(string)
			backup := argBool(c.Args, "backup", true)
			h, _, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			if h.ReadOnly && c.Token.Scopes.SSHReadOnly {
				err := fmt.Errorf("server %q is read-only; enable「允许 Agent 写入与运维」in Devgent Box Servers settings to permit file write", h.Alias)
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: "blocked: server readonly"}, err
			}
			if _, pErr := policy.ValidateSafeRemoteFile(rpath, h.AllowedRoots); pErr != nil {
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: pErr.Error()}, pErr
			}
			res, err := s.ssh.SFTPWriteFile(ctx, h, rpath, content, backup)
			if err != nil {
				return ToolResult{Target: h.Alias + ":" + rpath}, err
			}
			return ToolResult{
				Data:           res,
				Target:         h.Alias + ":" + res.RemotePath,
				PrivacySummary: fmt.Sprintf("WRITE FILE %d B -> %s (%dms)", res.Bytes, res.RemotePath, res.DurationMs),
			}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "docker_ps",
		Description: "List Docker containers on an authorized SSH host.",
		InputSchema: objSchema(map[string]any{
			"cwd":  prop("string", "Optional project directory"),
			"host": prop("string", "Optional SSH host alias"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.DockerRead && len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			h, _, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			list, err := s.ssh.ListDockerContainers(ctx, h)
			if err != nil {
				return ToolResult{Target: h.Alias}, err
			}
			return ToolResult{Data: list, Target: h.Alias, PrivacySummary: fmt.Sprintf("%d containers", len(list))}, nil
		},
	})

	s.register(ToolSpec{
		Name:        "docker_logs",
		Description: "Fetch recent secret-scrubbed logs from a remote Docker container.",
		InputSchema: objSchema(map[string]any{
			"cwd":       prop("string", "Optional project directory"),
			"host":      prop("string", "Optional SSH host alias"),
			"container": prop("string", "Optional container name (auto-selected when project binds 1 container)"),
			"tail":      prop("integer", "Number of lines (default 100)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.DockerRead && len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			container := argStr(c.Args, "container")
			h, bind, rErr := s.resolveSSHTarget(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if container == "" && bind != nil && len(bind.Containers) > 0 {
				container = bind.Containers[0]
			}
			if container == "" {
				return ToolResult{Target: h.Alias}, errors.New("container name is required (or bind a container to this project)")
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			out, err := s.ssh.DockerLogs(ctx, h, container, argInt(c.Args, "tail", 100))
			if err != nil {
				return ToolResult{Target: h.Alias + "/" + container}, err
			}
			return ToolResult{
				Data:           map[string]any{"host": h.Alias, "container": container, "logs": out},
				Target:         h.Alias + "/" + container,
				PrivacySummary: vault.DigestSummary([]byte(out)),
			}, nil
		},
	})

	// 4. .env Vault Schema (Keys & status ONLY, never secret values!)
	s.register(ToolSpec{
		Name:        "env_schema",
		Description: "Inspect .env variable names and SET/MISSING status (never returns secret values).",
		InputSchema: objSchema(map[string]any{
			"cwd": prop("string", "Optional project working directory path"),
			"env": prop("string", "Optional environment name (e.g. dev, staging)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.EnvSchema },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			envName := argStr(c.Args, "env")
			items, err := s.env.Schema(ws.ID, envName)
			if err != nil {
				return ToolResult{}, err
			}
			return ToolResult{
				Data:           items,
				Target:         envName,
				PrivacySummary: fmt.Sprintf("%d env keys (values omitted)", len(items)),
			}, nil
		},
	})
}

func extractBearer(hdr string) string {
	if len(hdr) > 7 && strings.EqualFold(hdr[:7], "Bearer ") {
		return strings.TrimSpace(hdr[7:])
	}
	return ""
}

func writeRPC(w http.ResponseWriter, code int, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(resp)
}

func writeToolText(w http.ResponseWriter, id any, text string, isErr bool) {
	writeRPC(w, http.StatusOK, rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": isErr,
		},
	})
}

func prop(t, desc string) map[string]any {
	return map[string]any{"type": t, "description": desc}
}

func strArrayProp(desc string) map[string]any {
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"description": desc,
	}
}

func objSchema(props map[string]any) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	return map[string]any{"type": "object", "properties": props}
}

func objSchemaReq(props map[string]any, req ...string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": req}
}

func argStr(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func argStrSlice(m map[string]any, key string) []string {
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	switch arr := raw.(type) {
	case []string:
		out := make([]string, 0, len(arr))
		for _, s := range arr {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok {
				if t := strings.TrimSpace(s); t != "" {
					out = append(out, t)
				}
			}
		}
		return out
	}
	return nil
}

func argInt(m map[string]any, key string, def int) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return int(n)
		}
	}
	return def
}

func argBool(m map[string]any, key string, def bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return def
}
