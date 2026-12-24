package extconn

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BuggerWang/devgent-box/internal/procutil"
	"github.com/BuggerWang/devgent-box/internal/store"
)

const upstreamIdleTTL = 5 * time.Minute

type pooledStdio struct {
	mu          sync.Mutex
	fingerprint string
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	scanner     *bufio.Scanner
	stderr      *bytes.Buffer
	nextID      atomic.Int64
	lastUsed    time.Time
	closed      bool
}

func (p *pooledStdio) closeLocked() {
	if p.closed {
		return
	}
	p.closed = true
	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	if p.cmd != nil {
		procutil.KillTree(p.cmd, 600*time.Millisecond)
	}
}

func (p *pooledStdio) writeMsg(req rpcReq) error {
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = p.stdin.Write(b)
	return err
}

func (p *pooledStdio) readID(wantID int) (*rpcResp, error) {
	for p.scanner.Scan() {
		line := strings.TrimSpace(p.scanner.Text())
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
	errMsg := strings.TrimSpace(p.stderr.String())
	if errMsg != "" {
		if len(errMsg) > 400 {
			errMsg = errMsg[:400]
		}
		return nil, fmt.Errorf("stdio MCP closed before responding: %s", errMsg)
	}
	if err := p.scanner.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("stdio MCP closed without response")
}

type pooledHTTP struct {
	mu          sync.Mutex
	fingerprint string
	sessionID   string
	nextID      atomic.Int64
	lastUsed    time.Time
}

type upstreamPool struct {
	mu         sync.Mutex
	httpClient *http.Client
	stdios     map[string]*pooledStdio
	https      map[string]*pooledHTTP
	stopCh     chan struct{}
	stopOnce   sync.Once
}

func newUpstreamPool() *upstreamPool {
	p := &upstreamPool{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        32,
				MaxIdleConnsPerHost: 8,
				IdleConnTimeout:     90 * time.Second,
			},
		},
		stdios: map[string]*pooledStdio{},
		https:  map[string]*pooledHTTP{},
		stopCh: make(chan struct{}),
	}
	go p.reapLoop()
	return p
}

func (p *upstreamPool) reapLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopCh:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-upstreamIdleTTL)
			p.mu.Lock()
			for id, sess := range p.stdios {
				if sess.mu.TryLock() {
					if sess.lastUsed.Before(cutoff) {
						sess.closeLocked()
						delete(p.stdios, id)
					}
					sess.mu.Unlock()
				}
			}
			for id, hs := range p.https {
				if hs.mu.TryLock() {
					if hs.lastUsed.Before(cutoff) {
						delete(p.https, id)
					}
					hs.mu.Unlock()
				}
			}
			p.mu.Unlock()
		}
	}
}

func (p *upstreamPool) Close() {
	p.stopOnce.Do(func() { close(p.stopCh) })
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, sess := range p.stdios {
		sess.mu.Lock()
		sess.closeLocked()
		sess.mu.Unlock()
		delete(p.stdios, id)
	}
	for id := range p.https {
		delete(p.https, id)
	}
	p.httpClient.CloseIdleConnections()
}

func (p *upstreamPool) Invalidate(id string) {
	if id == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if sess, ok := p.stdios[id]; ok {
		sess.mu.Lock()
		sess.closeLocked()
		sess.mu.Unlock()
		delete(p.stdios, id)
	}
	delete(p.https, id)
}

func upstreamFingerprint(cfg *store.UpstreamMCP) string {
	h := sha256.New()
	_, _ = io.WriteString(h, cfg.Transport+"|"+cfg.URL+"|"+cfg.Command+"|"+cfg.WorkDir+"|"+strings.Join(cfg.Args, "\x00"))
	b1, _ := json.Marshal(cfg.Headers)
	b2, _ := json.Marshal(cfg.Env)
	h.Write(b1)
	h.Write(b2)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func startPooledStdio(cfg *store.UpstreamMCP, fp string) (*pooledStdio, error) {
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

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	ps := &pooledStdio{
		fingerprint: fp,
		cmd:         cmd,
		stdin:       stdin,
		scanner:     scanner,
		stderr:      &stderrBuf,
		lastUsed:    time.Now(),
	}
	ps.nextID.Store(2)

	// Perform 1-time MCP initialize handshake
	if err := ps.writeMsg(rpcReq{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params: map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "devgent-box", "version": "0.1.0"},
		},
	}); err != nil {
		ps.closeLocked()
		return nil, err
	}
	initResp, err := ps.readID(1)
	if err != nil {
		ps.closeLocked()
		return nil, fmt.Errorf("initialize failed: %w", err)
	}
	if initResp.Error != nil {
		ps.closeLocked()
		return nil, fmt.Errorf("initialize error: %s", initResp.Error.Message)
	}
	_ = ps.writeMsg(rpcReq{JSONRPC: "2.0", Method: "notifications/initialized"})
	return ps, nil
}

func (p *upstreamPool) callStdio(ctx context.Context, cfg *store.UpstreamMCP, method string, params any) (json.RawMessage, error) {
	// If no persistent ID (unsaved test), fall back to ephemeral one-shot
	if strings.TrimSpace(cfg.ID) == "" {
		return callUpstreamStdio(ctx, cfg, method, params)
	}
	fp := upstreamFingerprint(cfg)

	for attempt := 0; attempt < 2; attempt++ {
		p.mu.Lock()
		sess := p.stdios[cfg.ID]
		if sess != nil && (sess.closed || sess.fingerprint != fp) {
			sess.mu.Lock()
			sess.closeLocked()
			sess.mu.Unlock()
			delete(p.stdios, cfg.ID)
			sess = nil
		}
		if sess == nil {
			var err error
			sess, err = startPooledStdio(cfg, fp)
			if err != nil {
				p.mu.Unlock()
				return nil, err
			}
			p.stdios[cfg.ID] = sess
		}
		p.mu.Unlock()

		sess.mu.Lock()
		if sess.closed {
			sess.mu.Unlock()
			continue
		}
		id := int(sess.nextID.Add(1))
		reqErr := sess.writeMsg(rpcReq{JSONRPC: "2.0", ID: id, Method: method, Params: params})
		var resp *rpcResp
		if reqErr == nil {
			// Respect caller context cancellation by closing pipe if ctx expires
			doneCh := make(chan struct{})
			go func() {
				select {
				case <-ctx.Done():
					_ = sess.stdin.Close()
				case <-doneCh:
				}
			}()
			resp, reqErr = sess.readID(id)
			close(doneCh)
		}
		if reqErr != nil {
			sess.closeLocked()
			sess.mu.Unlock()
			p.mu.Lock()
			if p.stdios[cfg.ID] == sess {
				delete(p.stdios, cfg.ID)
			}
			p.mu.Unlock()
			if attempt == 0 && ctx.Err() == nil {
				continue // transparent single retry with fresh process
			}
			return nil, reqErr
		}
		sess.lastUsed = time.Now()
		sess.mu.Unlock()

		if resp.Error != nil {
			return nil, fmt.Errorf("upstream error (%d): %s", resp.Error.Code, resp.Error.Message)
		}
		return resp.Result, nil
	}
	return nil, errors.New("upstream stdio retry exhausted")
}

func (p *upstreamPool) callHTTP(ctx context.Context, cfg *store.UpstreamMCP, method string, params any) (json.RawMessage, error) {
	endpoint := strings.TrimSpace(cfg.URL)
	if endpoint == "" {
		return nil, errors.New("upstream MCP URL is required")
	}
	if strings.TrimSpace(cfg.ID) == "" {
		return callUpstreamHTTP(ctx, cfg, method, params)
	}
	fp := upstreamFingerprint(cfg)

	p.mu.Lock()
	hs := p.https[cfg.ID]
	if hs == nil || hs.fingerprint != fp {
		hs = &pooledHTTP{fingerprint: fp, lastUsed: time.Now()}
		hs.nextID.Store(2)
		p.https[cfg.ID] = hs
	}
	p.mu.Unlock()

	postRPC := func(req rpcReq, sid string, expectResp bool) (*rpcResp, string, int, error) {
		body, err := json.Marshal(req)
		if err != nil {
			return nil, sid, 0, err
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, sid, 0, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range cfg.Headers {
			if strings.TrimSpace(k) != "" {
				httpReq.Header.Set(k, v)
			}
		}
		if sid != "" {
			httpReq.Header.Set("Mcp-Session-Id", sid)
		}
		resp, err := p.httpClient.Do(httpReq)
		if err != nil {
			return nil, sid, 0, err
		}
		defer resp.Body.Close()
		if newSID := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); newSID != "" {
			sid = newSID
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		if err != nil {
			return nil, sid, resp.StatusCode, err
		}
		if resp.StatusCode >= 400 {
			return nil, sid, resp.StatusCode, fmt.Errorf("upstream HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		if !expectResp || resp.StatusCode == http.StatusAccepted || len(bytes.TrimSpace(raw)) == 0 {
			return nil, sid, resp.StatusCode, nil
		}
		parsed, pErr := parseHTTPOrSSEResponse(resp.Header.Get("Content-Type"), raw)
		return parsed, sid, resp.StatusCode, pErr
	}

	hs.mu.Lock()
	defer hs.mu.Unlock()

	ensureInit := func() error {
		initResp, sid, _, err := postRPC(rpcReq{
			JSONRPC: "2.0",
			ID:      1,
			Method:  "initialize",
			Params: map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{},
				"clientInfo":      map[string]any{"name": "devgent-box", "version": "0.1.0"},
			},
		}, "", true)
		if err != nil {
			return fmt.Errorf("upstream initialize failed: %w", err)
		}
		if initResp != nil && initResp.Error != nil {
			return fmt.Errorf("upstream initialize error: %s", initResp.Error.Message)
		}
		hs.sessionID = sid
		_, _, _, _ = postRPC(rpcReq{JSONRPC: "2.0", Method: "notifications/initialized"}, sid, false)
		return nil
	}

	if hs.sessionID == "" {
		if err := ensureInit(); err != nil {
			return nil, err
		}
	}

	id := int(hs.nextID.Add(1))
	res, sid, status, err := postRPC(rpcReq{JSONRPC: "2.0", ID: id, Method: method, Params: params}, hs.sessionID, true)
	if err != nil && (status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusGone) {
		// Session expired on remote server — transparently re-initialize once
		hs.sessionID = ""
		if iErr := ensureInit(); iErr != nil {
			return nil, iErr
		}
		id = int(hs.nextID.Add(1))
		res, sid, _, err = postRPC(rpcReq{JSONRPC: "2.0", ID: id, Method: method, Params: params}, hs.sessionID, true)
	}
	if err != nil {
		return nil, err
	}
	hs.sessionID = sid
	hs.lastUsed = time.Now()
	if res == nil {
		return nil, errors.New("empty response from upstream MCP")
	}
	if res.Error != nil {
		return nil, fmt.Errorf("upstream error (%d): %s", res.Error.Code, res.Error.Message)
	}
	return res.Result, nil
}
