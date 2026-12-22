package mcp

import (
	"context"
	"encoding/json"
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
	"github.com/BuggerWang/devgent-box/internal/engine/memory"
	"github.com/BuggerWang/devgent-box/internal/engine/runner"
	"github.com/BuggerWang/devgent-box/internal/kernel"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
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

const mcpSessionIdleTTL = 2 * time.Hour

type ToolCallContext struct {
	Token      *store.TokenRecord
	Workspace  *store.Workspace
	Args       map[string]any
	ClientName string
	SessionID  string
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
	memory        *memory.Engine
	runner        *runner.Manager
	env           *envvault.Service
	bus           *telemetry.Bus
	modules       *kernel.Registry
	tools         map[string]ToolSpec
	order         []string
	sessMu        sync.RWMutex
	sessions      map[string]*liveSession // keyed by Mcp-Session-Id
	latestByToken map[string]*liveSession // fallback for stateless clients
	activeDB      map[string]dbSelection
	activeEnv     map[string]string // keyed by "sess:<sid>:<dbID>" or "tok:<tokID>:<dbID>"
	lastReapAt    time.Time
	notifMu       sync.RWMutex
	notifSubs     map[chan string]struct{} // live GET /mcp SSE notification streams
	chunks        *payloadStore            // in-memory folded payload cache
}

func NewServer(st *store.Store, sshMgr *sshconn.Manager, dbMgr *dbconn.Manager, envSvc *envvault.Service, bus *telemetry.Bus) *Server {
	reg := kernel.NewRegistry()
	if st != nil {
		if ms := st.GetModuleSettings(); ms.Configured && len(ms.Enabled) > 0 {
			reg.ApplyStrings(ms.Enabled)
		}
	}
	s := &Server{
		store:         st,
		ssh:           sshMgr,
		db:            dbMgr,
		env:           envSvc,
		bus:           bus,
		modules:       reg,
		tools:         make(map[string]ToolSpec),
		sessions:      make(map[string]*liveSession),
		latestByToken: make(map[string]*liveSession),
		activeDB:      make(map[string]dbSelection),
		activeEnv:     make(map[string]string),
		notifSubs:     make(map[chan string]struct{}),
		chunks:        newPayloadStore(),
	}
	s.registerDefaultTools()
	s.registerEnvCompareTool()
	s.registerEnvAndTaskV2Tools()
	s.registerExtensionTools()
	s.registerExtMetaTools()
	s.registerPhase2Tools()
	s.registerCodeAndPlanTools()
	s.registerRouterMetaTools()
	s.registerDomainAggregatorTools()
	s.registerMemoryTools()
	return s
}

// Modules returns the active microkernel module registry.
func (s *Server) Modules() *kernel.Registry {
	if s.modules == nil {
		s.modules = kernel.NewRegistry()
	}
	return s.modules
}

// SetModuleRegistry replaces the module registry (shared with API layer if needed).
func (s *Server) SetModuleRegistry(reg *kernel.Registry) {
	if reg != nil {
		s.modules = reg
	}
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

	// Streamable HTTP session teardown (evicts both liveSession and any session-scoped activeDB state)
	if r.Method == http.MethodDelete {
		if sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id")); sid != "" {
			s.removeSession(sid)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Streamable HTTP server-to-client SSE notification stream (delivers notifications/tools/list_changed)
	if r.Method == http.MethodGet {
		s.handleNotificationStream(w, r)
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST, DELETE, OPTIONS")
		http.Error(w, "method not allowed; use POST or GET /mcp", http.StatusMethodNotAllowed)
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
	s.reapExpiredSessionsLocked(now)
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

func (s *Server) removeSession(sessionID string) {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	delete(s.sessions, sessionID)
	pfx := "sess:" + sessionID + ":"
	for k := range s.activeDB {
		if strings.HasPrefix(k, pfx) {
			delete(s.activeDB, k)
		}
	}
	for tokID, latest := range s.latestByToken {
		if latest != nil && latest.SessionID == sessionID {
			delete(s.latestByToken, tokID)
		}
	}
}

func (s *Server) reapExpiredSessionsLocked(now time.Time) {
	if !s.lastReapAt.IsZero() && now.Sub(s.lastReapAt) < time.Minute {
		return
	}
	s.lastReapAt = now
	cutoff := now.Add(-mcpSessionIdleTTL)
	for sid, sess := range s.sessions {
		if sess.LastSeenAt.Before(cutoff) {
			delete(s.sessions, sid)
			pfx := "sess:" + sid + ":"
			for k := range s.activeDB {
				if strings.HasPrefix(k, pfx) {
					delete(s.activeDB, k)
				}
			}
		}
	}
	for tokID, latest := range s.latestByToken {
		if latest == nil || latest.LastSeenAt.Before(cutoff) {
			delete(s.latestByToken, tokID)
		}
	}
}

func (s *Server) touchSession(sessionID string) {
	now := time.Now().UTC()
	s.sessMu.Lock()
	if sess, ok := s.sessions[sessionID]; ok {
		sess.LastSeenAt = now
	}
	s.reapExpiredSessionsLocked(now)
	s.sessMu.Unlock()
}

// NotifyToolsChanged broadcasts standard JSON-RPC `notifications/tools/list_changed`
// to all active GET /mcp Streamable HTTP SSE subscribers so connected Agents refresh schemas live.
func (s *Server) NotifyToolsChanged() {
	const payload = `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`
	s.notifMu.RLock()
	defer s.notifMu.RUnlock()
	for ch := range s.notifSubs {
		select {
		case ch <- payload:
		default:
		}
	}
}

// Close cleanly terminates open GET /mcp SSE notification streams on server shutdown.
func (s *Server) Close() {
	s.notifMu.Lock()
	for ch := range s.notifSubs {
		delete(s.notifSubs, ch)
		close(ch)
	}
	s.notifMu.Unlock()
}

func (s *Server) handleNotificationStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	if sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id")); sid != "" {
		s.touchSession(sid)
	}

	ch := make(chan string, 16)
	s.notifMu.Lock()
	s.notifSubs[ch] = struct{}{}
	s.notifMu.Unlock()
	defer func() {
		s.notifMu.Lock()
		delete(s.notifSubs, ch)
		s.notifMu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", msg)
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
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

	// Middleware: Module Gate -> Scope Check -> Execute -> Payload Estimation -> Decision Trace -> Privacy Audit -> SSE Publish
	if !s.isToolModuleEnabled(auditTool) {
		mod := kernel.ModuleForTool(auditTool)
		msg := fmt.Sprintf("Module %q is disabled; enable it in Settings -> Modules to use %q.", mod, auditTool)
		elapsed := time.Since(start).Milliseconds()
		respBytes := len(msg)
		estTok := estimateTokens(respBytes)
		steps := buildDecisionSteps(cliName, cliVer, tok.Name, auditTool, "", "deny", fmt.Sprintf("module %s disabled", mod), elapsed, respBytes, estTok)
		s.updateSession(sess, auditTool, "", true, estTok)
		s.recordAudit(tok, cliName, cliVer, auditTool, "", "deny", elapsed, respBytes, estTok, 0, fmt.Sprintf("module %s disabled", mod), steps, argsPreview, redactAndTruncatePreview(msg, 2048))
		writeToolText(w, req.ID, msg, true)
		return
	}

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

	sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sid == "" && sess != nil {
		sid = sess.SessionID
	}
	ws, _ := s.store.GetWorkspace(tok.WorkspaceID)
	res, err := spec.Handle(r.Context(), ToolCallContext{
		Token:      tok,
		Workspace:  ws,
		Args:       params.Arguments,
		ClientName: cliName,
		SessionID:  sid,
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
		errTxt := EnrichSelfHealingError(auditTool, params.Arguments, err, res.Denied)
		respBytes := len(errTxt)
		estTok := estimateTokens(respBytes)
		steps := buildDecisionSteps(cliName, cliVer, tok.Name, auditTool, res.Target, status, summary, elapsed, respBytes, estTok)
		s.updateSession(sess, auditTool, res.Target, status == "deny", estTok)
		s.recordAudit(tok, cliName, cliVer, auditTool, res.Target, status, elapsed, respBytes, estTok, 0, summary, steps, argsPreview, redactAndTruncatePreview(errTxt, 2048))
		writeToolText(w, req.ID, errTxt, true)
		return
	}

	wire := s.finalizeToolPayload(sid, tok, auditTool, res.Target, res.PrivacySummary, params.Arguments, res.Data)
	steps := buildDecisionSteps(cliName, cliVer, tok.Name, auditTool, res.Target, "allow", wire.PrivacySummary, elapsed, wire.ResponseBytes, wire.EstTokens)
	s.updateSession(sess, auditTool, res.Target, false, wire.EstTokens)
	s.recordAudit(tok, cliName, cliVer, auditTool, res.Target, "allow", elapsed, wire.ResponseBytes, wire.EstTokens, wire.SavedTokens, wire.PrivacySummary, steps, argsPreview, redactAndTruncatePreview(wire.Text, 2048))
	writeToolText(w, req.ID, wire.Text, false)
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

func (s *Server) registerDefaultTools() {
	s.registerWorkspaceAndRepoTools()
	s.registerDatabaseTools()
	s.registerOpsTools()
	s.registerEnvSchemaTool()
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
