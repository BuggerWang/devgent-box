package extconn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/procutil"
	"github.com/BuggerWang/devgent-box/internal/store"
)

type Manager struct {
	store *store.Store
	pool  *upstreamPool
}

func NewManager(st *store.Store) *Manager {
	return &Manager{
		store: st,
		pool:  newUpstreamPool(),
	}
}

func (m *Manager) Close() {
	if m != nil && m.pool != nil {
		m.pool.Close()
	}
}

func (m *Manager) InvalidateUpstream(id string) {
	if m != nil && m.pool != nil {
		m.pool.Invalidate(id)
	}
}

var nonIdentRx = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// SanitizeSegment cleans an alias or tool name to satisfy strict MCP client tool name regexes (^[a-zA-Z0-9_-]{1,64}$).
func SanitizeSegment(s string) string {
	clean := nonIdentRx.ReplaceAllString(strings.TrimSpace(s), "_")
	clean = strings.Trim(clean, "_-")
	if clean == "" {
		return "tool"
	}
	return clean
}

// QualifiedUpstreamToolName formats the exposed MCP tool name for a direct upstream MCP tool.
func QualifiedUpstreamToolName(alias, toolName string) string {
	name := "ext_" + SanitizeSegment(alias) + "__" + SanitizeSegment(toolName)
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

// BuildCustomToolSchema generates a standard JSON Schema for a declarative CustomTool.
func BuildCustomToolSchema(t store.CustomTool) map[string]any {
	props := map[string]any{}
	req := make([]string, 0)
	for _, p := range t.Params {
		pn := strings.TrimSpace(p.Name)
		if pn == "" {
			continue
		}
		pt := p.Type
		switch pt {
		case "string", "integer", "number", "boolean":
		default:
			pt = "string"
		}
		desc := strings.TrimSpace(p.Description)
		if p.DefaultVal != "" {
			if desc != "" {
				desc += " "
			}
			desc += fmt.Sprintf("(default: %s)", p.DefaultVal)
		}
		props[pn] = map[string]any{
			"type":        pt,
			"description": desc,
		}
		if p.Required {
			req = append(req, pn)
		}
	}
	schema := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(req) > 0 {
		schema["required"] = req
	}
	return schema
}

// --- Upstream MCP Client (stdio & Streamable HTTP/SSE) ---

type rpcReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (m *Manager) SyncUpstreamMCP(ctx context.Context, cfg *store.UpstreamMCP) ([]store.UpstreamToolSpec, error) {
	if cfg == nil {
		return nil, errors.New("upstream MCP config is nil")
	}
	timeout := time.Duration(cfg.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	rawRes, err := m.upstreamCall(runCtx, cfg, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Tools []store.UpstreamToolSpec `json:"tools"`
	}
	if err := json.Unmarshal(rawRes, &parsed); err != nil {
		return nil, fmt.Errorf("decode upstream tools/list: %w", err)
	}
	if parsed.Tools == nil {
		parsed.Tools = []store.UpstreamToolSpec{}
	}
	if m.store != nil && cfg.ID != "" {
		_ = m.store.SaveUpstreamMCPTools(cfg.ID, parsed.Tools)
	}
	return parsed.Tools, nil
}

type UpstreamCallOutput struct {
	Content      any  `json:"content"`
	IsError      bool `json:"is_error,omitempty"`
	RedactedHits int  `json:"redacted_hits,omitempty"`
}

func (m *Manager) CallUpstreamTool(ctx context.Context, cfg *store.UpstreamMCP, toolName string, args map[string]any) (UpstreamCallOutput, error) {
	if cfg == nil {
		return UpstreamCallOutput{}, errors.New("upstream MCP config is nil")
	}
	timeout := time.Duration(cfg.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if args == nil {
		args = map[string]any{}
	}
	rawRes, err := m.upstreamCall(runCtx, cfg, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": args,
	})
	if err != nil {
		return UpstreamCallOutput{}, err
	}
	var parsed struct {
		Content []map[string]any `json:"content"`
		IsError bool             `json:"isError"`
	}
	if err := json.Unmarshal(rawRes, &parsed); err != nil {
		// Fallback: return redacted raw JSON
		txt, hits := policy.RedactSecrets(string(rawRes))
		return UpstreamCallOutput{Content: txt, RedactedHits: hits}, nil
	}

	totalHits := 0
	var texts []string
	for i := range parsed.Content {
		if txt, ok := parsed.Content[i]["text"].(string); ok {
			red, h := policy.RedactSecrets(txt)
			totalHits += h
			parsed.Content[i]["text"] = red
			texts = append(texts, red)
		}
	}
	// If upstream returned a single JSON text block, unwrap it nicely to avoid double-encoding
	var outContent any = parsed.Content
	if len(texts) == 1 && len(parsed.Content) == 1 {
		var maybeJSON any
		if err := json.Unmarshal([]byte(texts[0]), &maybeJSON); err == nil {
			outContent = maybeJSON
		} else {
			outContent = texts[0]
		}
	}
	if parsed.IsError {
		errMsg := strings.Join(texts, "\n")
		if errMsg == "" {
			errMsg = "upstream tool returned error"
		}
		return UpstreamCallOutput{Content: outContent, IsError: true, RedactedHits: totalHits}, errors.New(errMsg)
	}
	return UpstreamCallOutput{Content: outContent, RedactedHits: totalHits}, nil
}

func (m *Manager) upstreamCall(ctx context.Context, cfg *store.UpstreamMCP, method string, params any) (json.RawMessage, error) {
	if m.pool != nil {
		if cfg.Transport == "http" {
			return m.pool.callHTTP(ctx, cfg, method, params)
		}
		return m.pool.callStdio(ctx, cfg, method, params)
	}
	if cfg.Transport == "http" {
		return callUpstreamHTTP(ctx, cfg, method, params)
	}
	return callUpstreamStdio(ctx, cfg, method, params)
}

func callUpstreamHTTP(ctx context.Context, cfg *store.UpstreamMCP, method string, params any) (json.RawMessage, error) {
	endpoint := strings.TrimSpace(cfg.URL)
	if endpoint == "" {
		return nil, errors.New("upstream MCP URL is required")
	}
	client := &http.Client{Timeout: 30 * time.Second}
	sessionID := ""

	postRPC := func(req rpcReq, expectResp bool) (*rpcResp, error) {
		body, err := json.Marshal(req)
		if err != nil {
			return nil, err
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range cfg.Headers {
			if strings.TrimSpace(k) != "" {
				httpReq.Header.Set(k, v)
			}
		}
		if sessionID != "" {
			httpReq.Header.Set("Mcp-Session-Id", sessionID)
		}
		resp, err := client.Do(httpReq)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if sid := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); sid != "" {
			sessionID = sid
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("upstream HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		if !expectResp || resp.StatusCode == http.StatusAccepted || len(bytes.TrimSpace(raw)) == 0 {
			return nil, nil
		}
		return parseHTTPOrSSEResponse(resp.Header.Get("Content-Type"), raw)
	}

	// 1. Initialize
	initResp, err := postRPC(rpcReq{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params: map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "devgent-box", "version": "0.1.0"},
		},
	}, true)
	if err != nil {
		return nil, fmt.Errorf("upstream initialize failed: %w", err)
	}
	if initResp != nil && initResp.Error != nil {
		return nil, fmt.Errorf("upstream initialize error: %s", initResp.Error.Message)
	}

	// 2. Notification
	_, _ = postRPC(rpcReq{JSONRPC: "2.0", Method: "notifications/initialized"}, false)

	// 3. Target method
	res, err := postRPC(rpcReq{JSONRPC: "2.0", ID: 2, Method: method, Params: params}, true)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, errors.New("empty response from upstream MCP")
	}
	if res.Error != nil {
		return nil, fmt.Errorf("upstream error (%d): %s", res.Error.Code, res.Error.Message)
	}
	return res.Result, nil
}

func parseHTTPOrSSEResponse(contentType string, raw []byte) (*rpcResp, error) {
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") || bytes.HasPrefix(bytes.TrimSpace(raw), []byte("event:")) || bytes.HasPrefix(bytes.TrimSpace(raw), []byte("data:")) {
		var last *rpcResp
		scanner := bufio.NewScanner(bytes.NewReader(raw))
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if payload == "" || payload == "[DONE]" {
				continue
			}
			var r rpcResp
			if err := json.Unmarshal([]byte(payload), &r); err == nil && (r.ID != nil || r.Error != nil || len(r.Result) > 0) {
				cp := r
				last = &cp
			}
		}
		if last == nil {
			return nil, errors.New("no JSON-RPC payload found in SSE stream")
		}
		return last, nil
	}
	var r rpcResp
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("invalid JSON-RPC response: %w", err)
	}
	return &r, nil
}

func callUpstreamStdio(ctx context.Context, cfg *store.UpstreamMCP, method string, params any) (json.RawMessage, error) {
	cmdBin := strings.TrimSpace(cfg.Command)
	if cmdBin == "" {
		return nil, errors.New("stdio command is required")
	}
	cmd := exec.Command(cmdBin, cfg.Args...)
	procutil.ConfigureGroup(cmd)
	if strings.TrimSpace(cfg.WorkDir) != "" {
		cmd.Dir = strings.TrimSpace(cfg.WorkDir)
	}
	env := append([]string{}, os.Environ()...)
	for k, v := range cfg.Env {
		if strings.TrimSpace(k) != "" {
			env = append(env, k+"="+v)
		}
	}
	cmd.Env = env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start stdio MCP %q: %w", cmdBin, err)
	}
	doneOneShot := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = stdin.Close()
			procutil.KillTree(cmd, 300*time.Millisecond)
		case <-doneOneShot:
		}
	}()
	defer func() {
		close(doneOneShot)
		_ = stdin.Close()
		procutil.KillTree(cmd, 400*time.Millisecond)
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	writeMsg := func(req rpcReq) error {
		b, err := json.Marshal(req)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		_, err = stdin.Write(b)
		return err
	}

	readID := func(wantID int) (*rpcResp, error) {
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || !strings.HasPrefix(line, "{") {
				continue
			}
			var r rpcResp
			if err := json.Unmarshal([]byte(line), &r); err != nil {
				continue
			}
			if idFloat, ok := r.ID.(float64); ok && int(idFloat) == wantID {
				return &r, nil
			}
		}
		errMsg := strings.TrimSpace(stderrBuf.String())
		if errMsg != "" {
			if len(errMsg) > 400 {
				errMsg = errMsg[:400]
			}
			return nil, fmt.Errorf("stdio MCP closed before responding: %s", errMsg)
		}
		if err := scanner.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("stdio MCP closed without response")
	}

	// 1. Initialize
	if err := writeMsg(rpcReq{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params: map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "devgent-box", "version": "0.1.0"},
		},
	}); err != nil {
		return nil, err
	}
	initResp, err := readID(1)
	if err != nil {
		return nil, fmt.Errorf("initialize failed: %w", err)
	}
	if initResp.Error != nil {
		return nil, fmt.Errorf("initialize error: %s", initResp.Error.Message)
	}

	// 2. Initialized notification
	_ = writeMsg(rpcReq{JSONRPC: "2.0", Method: "notifications/initialized"})

	// 3. Target RPC
	if err := writeMsg(rpcReq{JSONRPC: "2.0", ID: 2, Method: method, Params: params}); err != nil {
		return nil, err
	}
	res, err := readID(2)
	if err != nil {
		return nil, err
	}
	if res.Error != nil {
		return nil, fmt.Errorf("upstream error (%d): %s", res.Error.Code, res.Error.Message)
	}
	return res.Result, nil
}

// --- Custom Declarative HTTP / CLI Tool Runner ---

type CustomExecResult struct {
	Kind         string `json:"kind"`
	StatusCode   int    `json:"status_code,omitempty"`
	ExitCode     int    `json:"exit_code,omitempty"`
	DurationMs   int64  `json:"duration_ms"`
	Output       any    `json:"output"`
	Stderr       string `json:"stderr,omitempty"`
	Truncated    bool   `json:"truncated,omitempty"`
	RedactedHits int    `json:"redacted_hits,omitempty"`
}

var placeholderRx = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}`)

func resolveArgValues(t *store.CustomTool, args map[string]any) (map[string]string, error) {
	vals := make(map[string]string, len(t.Params))
	for _, p := range t.Params {
		pn := strings.TrimSpace(p.Name)
		if pn == "" {
			continue
		}
		if raw, ok := args[pn]; ok && raw != nil {
			vals[pn] = fmt.Sprintf("%v", raw)
		} else if p.DefaultVal != "" {
			vals[pn] = p.DefaultVal
		} else if p.Required {
			return nil, fmt.Errorf("missing required parameter %q", pn)
		} else {
			vals[pn] = ""
		}
	}
	// Also carry any extra caller-provided args
	for k, v := range args {
		if _, exists := vals[k]; !exists && v != nil {
			vals[k] = fmt.Sprintf("%v", v)
		}
	}
	return vals, nil
}

func (m *Manager) InvokeCustomTool(ctx context.Context, tool *store.CustomTool, args map[string]any, fallbackWorkDir string) (CustomExecResult, error) {
	if tool == nil {
		return CustomExecResult{}, errors.New("custom tool is nil")
	}
	vals, err := resolveArgValues(tool, args)
	if err != nil {
		return CustomExecResult{}, err
	}
	timeout := time.Duration(tool.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if tool.Kind == "cli" {
		return runCustomCLI(runCtx, tool, vals, fallbackWorkDir)
	}
	return runCustomHTTP(runCtx, tool, vals)
}

func renderURLTemplate(tpl string, vals map[string]string) string {
	// Split query part so query values get QueryEscape and path parts get PathEscape
	qIdx := strings.Index(tpl, "?")
	if qIdx < 0 {
		return placeholderRx.ReplaceAllStringFunc(tpl, func(match string) string {
			sub := placeholderRx.FindStringSubmatch(match)
			return url.PathEscape(vals[sub[1]])
		})
	}
	pathPart := placeholderRx.ReplaceAllStringFunc(tpl[:qIdx], func(match string) string {
		sub := placeholderRx.FindStringSubmatch(match)
		return url.PathEscape(vals[sub[1]])
	})
	queryPart := placeholderRx.ReplaceAllStringFunc(tpl[qIdx+1:], func(match string) string {
		sub := placeholderRx.FindStringSubmatch(match)
		return url.QueryEscape(vals[sub[1]])
	})
	return pathPart + "?" + queryPart
}

func runCustomHTTP(ctx context.Context, tool *store.CustomTool, vals map[string]string) (CustomExecResult, error) {
	start := time.Now()
	method := strings.ToUpper(strings.TrimSpace(tool.HTTPMethod))
	if method == "" {
		method = http.MethodGet
	}
	if tool.ReadOnly && method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions && method != http.MethodPost {
		return CustomExecResult{}, fmt.Errorf("read-only custom tool blocks HTTP method %s", method)
	}
	targetURL := renderURLTemplate(strings.TrimSpace(tool.HTTPURL), vals)
	if targetURL == "" {
		return CustomExecResult{}, errors.New("http_url is empty")
	}
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		return CustomExecResult{}, errors.New("http_url must start with http:// or https://")
	}

	var bodyReader io.Reader
	if method != http.MethodGet && method != http.MethodHead && strings.TrimSpace(tool.HTTPBodyTemplate) != "" {
		rendered := placeholderRx.ReplaceAllStringFunc(tool.HTTPBodyTemplate, func(match string) string {
			sub := placeholderRx.FindStringSubmatch(match)
			return vals[sub[1]]
		})
		bodyReader = strings.NewReader(rendered)
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return CustomExecResult{}, err
	}
	for k, v := range tool.HTTPHeaders {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}
	if bodyReader != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return CustomExecResult{Kind: "http", DurationMs: time.Since(start).Milliseconds()}, err
	}
	defer resp.Body.Close()

	const maxBytes = 256 * 1024
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return CustomExecResult{Kind: "http", StatusCode: resp.StatusCode, DurationMs: time.Since(start).Milliseconds()}, err
	}
	truncated := len(raw) > maxBytes
	if truncated {
		raw = raw[:maxBytes]
	}

	redacted, hits := policy.RedactSecrets(string(raw))
	var out any = redacted
	var parsed any
	if err := json.Unmarshal([]byte(redacted), &parsed); err == nil {
		out = parsed
	}
	res := CustomExecResult{
		Kind:         "http",
		StatusCode:   resp.StatusCode,
		DurationMs:   time.Since(start).Milliseconds(),
		Output:       out,
		Truncated:    truncated,
		RedactedHits: hits,
	}
	if resp.StatusCode >= 400 {
		return res, fmt.Errorf("HTTP %d from %s", resp.StatusCode, targetURL)
	}
	return res, nil
}

func shellQuote(s string) string {
	if runtime.GOOS == "windows" {
		// Strip dangerous cmd metacharacters
		r := strings.NewReplacer("&", "", "|", "", ";", "", ">", "", "<", "", "^", "", "\n", " ", "\r", " ")
		return `"` + strings.ReplaceAll(r.Replace(s), `"`, `\"`) + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func runCustomCLI(ctx context.Context, tool *store.CustomTool, vals map[string]string, fallbackWorkDir string) (CustomExecResult, error) {
	start := time.Now()
	tpl := strings.TrimSpace(tool.CLICommand)
	if tpl == "" {
		return CustomExecResult{}, errors.New("cli_command is empty")
	}
	rendered := placeholderRx.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := placeholderRx.FindStringSubmatch(match)
		return shellQuote(vals[sub[1]])
	})

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", rendered)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", rendered)
	}

	workDir := strings.TrimSpace(tool.CLIWorkDir)
	if workDir == "" {
		workDir = strings.TrimSpace(fallbackWorkDir)
	}
	if workDir != "" {
		cmd.Dir = workDir
	}

	env := append([]string{}, os.Environ()...)
	for k, v := range tool.CLIEnv {
		if strings.TrimSpace(k) != "" {
			env = append(env, k+"="+v)
		}
	}
	for k, v := range vals {
		envKey := "DGB_ARG_" + strings.ToUpper(SanitizeSegment(k))
		env = append(env, envKey+"="+v)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
		}
	}

	const maxBytes = 128 * 1024
	outBytes := stdout.Bytes()
	truncated := len(outBytes) > maxBytes
	if truncated {
		outBytes = outBytes[:maxBytes]
	}
	redOut, h1 := policy.RedactSecrets(strings.TrimSpace(string(outBytes)))
	redErr, h2 := policy.RedactSecrets(strings.TrimSpace(stderr.String()))

	var outVal any = redOut
	var parsed any
	if redOut != "" && (strings.HasPrefix(redOut, "{") || strings.HasPrefix(redOut, "[")) {
		if jErr := json.Unmarshal([]byte(redOut), &parsed); jErr == nil {
			outVal = parsed
		}
	}

	res := CustomExecResult{
		Kind:         "cli",
		ExitCode:     exitCode,
		DurationMs:   time.Since(start).Milliseconds(),
		Output:       outVal,
		Stderr:       redErr,
		Truncated:    truncated,
		RedactedHits: h1 + h2,
	}
	if err != nil {
		if redErr != "" {
			return res, fmt.Errorf("exit %d: %s", exitCode, redErr)
		}
		return res, err
	}
	return res, nil
}
