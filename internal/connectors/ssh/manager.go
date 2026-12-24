package sshconn

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/BuggerWang/devgent-box/internal/netutil"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/telemetry"
	"github.com/BuggerWang/devgent-box/internal/vault"
	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const (
	sshPoolIdleTTL     = 3 * time.Minute
	sshMaxConcPerHost  = 6
	sshMaxRetainedJobs = 100
)

// TunnelDialer decouples downstream DB/Redis/Search connectors from SSH transport details.
type TunnelDialer interface {
	DialContext(ctx context.Context, tunnelHostID, network, addr string) (net.Conn, error)
}

// ClientHandle wraps an SSH client together with all parent jump-host clients
// and agent sockets so Close() releases the entire chain without leaking sockets.
// When pooled is true, Close() is a no-op because the pool owns the lifecycle.
type ClientHandle struct {
	*ssh.Client
	closers []io.Closer
	pooled  bool
}

func (h *ClientHandle) Close() error {
	if h == nil || h.pooled {
		return nil
	}
	return h.forceClose()
}

func (h *ClientHandle) forceClose() error {
	if h == nil {
		return nil
	}
	var firstErr error
	if h.Client != nil {
		firstErr = h.Client.Close()
	}
	for i := len(h.closers) - 1; i >= 0; i-- {
		if err := h.closers[i].Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

type pooledSSHClient struct {
	handle   *ClientHandle
	sig      string
	lastUsed time.Time
}

type ExecResult struct {
	Stdout       string `json:"stdout"`
	Stderr       string `json:"stderr"`
	ExitCode     int    `json:"exit_code"`
	DurationMs   int64  `json:"duration_ms"`
	Truncated    bool   `json:"truncated"`
	RedactedHits int    `json:"redacted_hits,omitempty"`
}

type TestResult struct {
	OK          bool   `json:"ok"`
	LatencyMs   int64  `json:"latency_ms"`
	Fingerprint string `json:"fingerprint"`
	HasDocker   bool   `json:"has_docker"`
	Hostname    string `json:"hostname"`
	Error       string `json:"error,omitempty"`
}

type BackgroundJob struct {
	ID         string `json:"id"`
	HostAlias  string `json:"host_alias"`
	Command    string `json:"command"`
	Status     string `json:"status"` // running | done | failed
	ExitCode   int    `json:"exit_code"`
	Output     string `json:"output"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

type cachedHostMetric struct {
	resp HostMetricsResponse
	at   time.Time
}

type Manager struct {
	store      *store.Store
	ephemeral  *vault.EphemeralStore
	mu         sync.RWMutex
	jobs       map[string]*BackgroundJob
	jobOrder   []string
	history    map[string]*telemetry.RingBuffer[HostMetricPoint]
	metricLast map[string]cachedHostMetric
	poolMu     sync.Mutex
	pool       map[string]*pooledSSHClient
	sems       map[string]chan struct{}
	stopCh     chan struct{}
}

func NewManager(st *store.Store, eph *vault.EphemeralStore) *Manager {
	if eph == nil {
		eph = vault.NewEphemeralStore()
	}
	m := &Manager{
		store:      st,
		ephemeral:  eph,
		jobs:       make(map[string]*BackgroundJob),
		history:    make(map[string]*telemetry.RingBuffer[HostMetricPoint]),
		metricLast: make(map[string]cachedHostMetric),
		pool:       make(map[string]*pooledSSHClient),
		sems:       make(map[string]chan struct{}),
		stopCh:     make(chan struct{}),
	}
	go m.reapIdleLoop()
	return m
}

func (m *Manager) Close() {
	select {
	case <-m.stopCh:
	default:
		close(m.stopCh)
	}
	m.poolMu.Lock()
	defer m.poolMu.Unlock()
	for id, entry := range m.pool {
		_ = entry.handle.forceClose()
		delete(m.pool, id)
	}
}

func (m *Manager) reapIdleLoop() {
	ticker := time.NewTicker(45 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			now := time.Now()
			m.poolMu.Lock()
			for id, entry := range m.pool {
				if now.Sub(entry.lastUsed) > sshPoolIdleTTL {
					_ = entry.handle.forceClose()
					delete(m.pool, id)
				}
			}
			m.poolMu.Unlock()
		}
	}
}

// InvalidateHost closes and evicts any pooled SSH connection for hostID (and any jump-host children).
func (m *Manager) InvalidateHost(hostID string) {
	_ = m.InvalidateHostCascade(hostID)
}

// InvalidateHostCascade evicts hostID plus any descendant SSH hosts whose JumpHostID
// transitively chains through hostID, returning all affected host IDs so downstream
// DB/Redis/Search tunnel pools can evict stale sockets atomically.
func (m *Manager) InvalidateHostCascade(hostID string) []string {
	if hostID == "" {
		return nil
	}
	affected := map[string]bool{hostID: true}
	if m.store != nil {
		if hosts, err := m.store.ListSSHHosts(""); err == nil {
			changed := true
			for changed {
				changed = false
				for _, h := range hosts {
					if h.JumpHostID != "" && affected[h.JumpHostID] && !affected[h.ID] {
						affected[h.ID] = true
						changed = true
					}
				}
			}
		}
	}

	out := make([]string, 0, len(affected))
	m.poolMu.Lock()
	for id := range affected {
		out = append(out, id)
		if entry, ok := m.pool[id]; ok {
			_ = entry.handle.forceClose()
			delete(m.pool, id)
		}
	}
	m.poolMu.Unlock()

	m.mu.Lock()
	for id := range affected {
		delete(m.metricLast, id)
	}
	m.mu.Unlock()
	return out
}

func (m *Manager) acquireSlot(ctx context.Context, hostKey string) (func(), error) {
	if hostKey == "" {
		hostKey = "ephemeral"
	}
	m.poolMu.Lock()
	sem, ok := m.sems[hostKey]
	if !ok {
		sem = make(chan struct{}, sshMaxConcPerHost)
		m.sems[hostKey] = sem
	}
	m.poolMu.Unlock()

	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("SSH concurrency limit reached for %s: %w", hostKey, ctx.Err())
	}
}

func (m *Manager) hostConfigSignature(host *store.SSHHost) string {
	effSec := host.Secret
	effAuth := host.AuthType
	if host.ID != "" {
		if tmp, ok := m.ephemeral.Get(host.ID); ok && tmp != "" {
			effAuth = "password"
			effSec = tmp
		}
	}
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%d|%s|%s|%s|%s|%s|%s|%s|%s",
		host.Host, host.Port, host.Username, effAuth, effSec, host.Passphrase, host.KeyPath, host.JumpHostID, host.ProxyURL, host.Fingerprint)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// AcquirePooled returns a multiplexed pooled SSH client for short-lived operations
// (Exec, Metrics, Docker, SFTP, DB/Search tunnels), automatically reconnecting stale sockets.
func (m *Manager) AcquirePooled(ctx context.Context, host *store.SSHHost) (*ClientHandle, string, error) {
	if host == nil {
		return nil, "", errors.New("ssh host is nil")
	}
	if host.ID == "" {
		return m.DialHost(ctx, host)
	}

	sig := m.hostConfigSignature(host)
	m.poolMu.Lock()
	entry, ok := m.pool[host.ID]
	if ok && entry.sig == sig {
		entry.lastUsed = time.Now()
		cand := entry.handle
		m.poolMu.Unlock()
		// Fast keepalive liveness check
		if isSSHAlive(cand.Client) {
			return cand, host.Fingerprint, nil
		}
		// Evict dead socket and reconnect
		m.poolMu.Lock()
		if cur, still := m.pool[host.ID]; still && cur.handle == cand {
			_ = cand.forceClose()
			delete(m.pool, host.ID)
		}
		m.poolMu.Unlock()
	} else {
		if ok {
			_ = entry.handle.forceClose()
			delete(m.pool, host.ID)
		}
		m.poolMu.Unlock()
	}

	fresh, fp, err := m.DialHost(ctx, host)
	if err != nil {
		return nil, "", err
	}
	fresh.pooled = true

	m.poolMu.Lock()
	if existing, race := m.pool[host.ID]; race && existing.sig == sig {
		existing.lastUsed = time.Now()
		m.poolMu.Unlock()
		_ = fresh.forceClose()
		return existing.handle, fp, nil
	}
	m.pool[host.ID] = &pooledSSHClient{
		handle:   fresh,
		sig:      sig,
		lastUsed: time.Now(),
	}
	m.poolMu.Unlock()
	return fresh, fp, nil
}

func isSSHAlive(c *ssh.Client) bool {
	if c == nil {
		return false
	}
	done := make(chan bool, 1)
	go func() {
		_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
		done <- (err == nil)
	}()
	select {
	case ok := <-done:
		return ok
	case <-time.After(1500 * time.Millisecond):
		return false
	}
}

func (m *Manager) metricBuffer(hostID string) *telemetry.RingBuffer[HostMetricPoint] {
	m.mu.Lock()
	defer m.mu.Unlock()
	buf, ok := m.history[hostID]
	if !ok {
		buf = telemetry.NewRingBuffer[HostMetricPoint](36)
		m.history[hostID] = buf
	}
	return buf
}

// DialHost establishes a dedicated SSH client handle (used for interactive PTY, tests, and pool refill),
// traversing JumpHost chains safely with cycle detection and TOFU fingerprint auto-pinning.
func (m *Manager) DialHost(ctx context.Context, host *store.SSHHost) (*ClientHandle, string, error) {
	handle, fp, err := m.dialChain(ctx, host, map[string]bool{})
	if err == nil && fp != "" && host != nil && host.ID != "" && host.Fingerprint == "" && m.store != nil {
		// TOFU Auto-Pin: persist first-seen fingerprint so subsequent connections detect MITM changes
		_ = m.store.PinSSHHostFingerprint(host.ID, fp)
		host.Fingerprint = fp
	}
	return handle, fp, err
}

func (m *Manager) dialChain(ctx context.Context, host *store.SSHHost, visited map[string]bool) (*ClientHandle, string, error) {
	if host == nil {
		return nil, "", errors.New("ssh host is nil")
	}
	if host.ID != "" {
		if visited[host.ID] {
			return nil, "", fmt.Errorf("cyclic jump host chain detected at %q", host.Alias)
		}
		visited[host.ID] = true
	}

	// Prefer active in-memory ephemeral token (e.g. bastion temporary token) if set
	effective := *host
	if host.ID != "" {
		if tmpSec, ok := m.ephemeral.Get(host.ID); ok && tmpSec != "" {
			effective.AuthType = "password"
			effective.Secret = tmpSec
		}
	}

	auths, agentCloser, err := buildAuthMethods(&effective)
	if err != nil {
		return nil, "", err
	}

	var closers []io.Closer
	if agentCloser != nil {
		closers = append(closers, agentCloser)
	}
	cleanupOnErr := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			_ = closers[i].Close()
		}
	}

	var capturedFP string
	hostKeyCb := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := FormatFingerprint(key)
		capturedFP = fp
		if host.Fingerprint != "" && host.Fingerprint != fp {
			return fmt.Errorf("SSH host key fingerprint mismatch for %s: expected %s, got %s", host.Alias, host.Fingerprint, fp)
		}
		return nil
	}

	cfg := &ssh.ClientConfig{
		User:            effective.Username,
		Auth:            auths,
		HostKeyCallback: hostKeyCb,
		Timeout:         10 * time.Second,
	}

	addr := net.JoinHostPort(effective.Host, fmt.Sprintf("%d", effective.Port))
	if effective.JumpHostID == "" {
		rawConn, err := netutil.DialViaProxy(ctx, effective.ProxyURL, "tcp", addr)
		if err != nil {
			cleanupOnErr()
			return nil, "", fmt.Errorf("dial %s: %w", addr, err)
		}
		c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
		if err != nil {
			_ = rawConn.Close()
			cleanupOnErr()
			return nil, "", fmt.Errorf("ssh handshake %s: %w", addr, err)
		}
		return &ClientHandle{Client: ssh.NewClient(c, chans, reqs), closers: closers}, capturedFP, nil
	}

	jumpHost, err := m.store.GetSSHHostWithSecret(effective.JumpHostID)
	if err != nil || jumpHost == nil {
		cleanupOnErr()
		return nil, "", fmt.Errorf("jump host %q not found", effective.JumpHostID)
	}
	jumpHandle, _, err := m.dialChain(ctx, jumpHost, visited)
	if err != nil {
		cleanupOnErr()
		return nil, "", fmt.Errorf("connect jump host %s: %w", jumpHost.Alias, err)
	}
	closers = append(closers, jumpHandle)

	nestedConn, err := jumpHandle.Dial("tcp", addr)
	if err != nil {
		cleanupOnErr()
		return nil, "", fmt.Errorf("dial %s via jump host %s: %w", addr, jumpHost.Alias, err)
	}
	c, chans, reqs, err := ssh.NewClientConn(nestedConn, addr, cfg)
	if err != nil {
		_ = nestedConn.Close()
		cleanupOnErr()
		return nil, "", fmt.Errorf("ssh handshake %s via jump host: %w", addr, err)
	}
	return &ClientHandle{Client: ssh.NewClient(c, chans, reqs), closers: closers}, capturedFP, nil
}

// tunnelConn wraps an ssh.Client.Dial net.Conn (*ssh.chanConn) because
// golang.org/x/crypto/ssh's chanConn.Set{,Read,Write}Deadline always returns
// "ssh: tcpChan: deadline not supported", which causes database drivers
// (MySQL go-sql-driver, Redis, pgx, ClickHouse, HTTP/ES, etc.) to immediately
// fail with driver.ErrBadConn ("invalid connection") before the first packet.
type tunnelConn struct {
	net.Conn
}

func (c *tunnelConn) SetDeadline(_ time.Time) error      { return nil }
func (c *tunnelConn) SetReadDeadline(_ time.Time) error  { return nil }
func (c *tunnelConn) SetWriteDeadline(_ time.Time) error { return nil }

// DialContext implements TunnelDialer so SQL DB, Redis & Search connectors reuse
// pooled SSH jump hosts without repeating full SSH handshakes per query.
func (m *Manager) DialContext(ctx context.Context, tunnelHostID, network, addr string) (net.Conn, error) {
	host, err := m.store.GetSSHHostWithSecret(tunnelHostID)
	if err != nil || host == nil {
		return nil, fmt.Errorf("tunnel host %q not found", tunnelHostID)
	}
	handle, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return nil, err
	}
	conn, err := handle.Dial(network, addr)
	if err != nil {
		// Retry once on fresh connection in case the pooled tunnel dropped mid-flight
		m.InvalidateHost(host.ID)
		handle, _, err = m.AcquirePooled(ctx, host)
		if err != nil {
			return nil, err
		}
		conn, err = handle.Dial(network, addr)
		if err != nil {
			return nil, err
		}
	}
	return &tunnelConn{Conn: conn}, nil
}

func buildAuthMethods(h *store.SSHHost) ([]ssh.AuthMethod, io.Closer, error) {
	methods := make([]ssh.AuthMethod, 0, 3)
	var agentConn io.Closer

	switch h.AuthType {
	case "agent":
		sock := os.Getenv("SSH_AUTH_SOCK")
		if sock == "" {
			return nil, nil, errors.New("SSH_AUTH_SOCK is not set in environment")
		}
		conn, err := net.Dial("unix", sock)
		if err != nil {
			return nil, nil, fmt.Errorf("connect ssh-agent: %w", err)
		}
		agentConn = conn
		ag := agent.NewClient(conn)
		methods = append(methods, ssh.PublicKeysCallback(ag.Signers))

	case "password":
		if h.Secret == "" {
			return nil, nil, errors.New("password / ephemeral token is empty")
		}
		pw := h.Secret
		methods = append(methods, ssh.Password(pw))
		// Also support bastion keyboard-interactive password/token prompts
		methods = append(methods, ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
			ans := make([]string, len(questions))
			for i := range questions {
				ans[i] = pw
			}
			return ans, nil
		}))

	default:
		var pemBytes []byte
		if strings.TrimSpace(h.Secret) != "" {
			pemBytes = []byte(h.Secret)
		} else if strings.TrimSpace(h.KeyPath) != "" {
			p := expandHome(h.KeyPath)
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, nil, fmt.Errorf("read ssh key %s: %w", p, err)
			}
			pemBytes = b
		}
		if len(pemBytes) > 0 {
			var signer ssh.Signer
			var err error
			if h.Passphrase != "" {
				signer, err = ssh.ParsePrivateKeyWithPassphrase(pemBytes, []byte(h.Passphrase))
			} else {
				signer, err = ssh.ParsePrivateKey(pemBytes)
			}
			if err != nil {
				return nil, nil, fmt.Errorf("parse private key: %w", err)
			}
			methods = append(methods, ssh.PublicKeys(signer))
		}
		if len(methods) == 0 {
			if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
				if conn, err := net.Dial("unix", sock); err == nil {
					agentConn = conn
					methods = append(methods, ssh.PublicKeysCallback(agent.NewClient(conn).Signers))
				}
			}
		}
	}

	if len(methods) == 0 {
		return nil, nil, errors.New("no valid SSH authentication credentials provided")
	}
	return methods, agentConn, nil
}

func FormatFingerprint(key ssh.PublicKey) string {
	sum := sha256.Sum256(key.Marshal())
	return "SHA256:" + strings.TrimRight(base64.StdEncoding.EncodeToString(sum[:]), "=")
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// TestConnection verifies reachability, captures TOFU fingerprint, and detects Docker availability.
func (m *Manager) TestConnection(ctx context.Context, host *store.SSHHost) TestResult {
	start := time.Now()
	handle, fp, err := m.DialHost(ctx, host)
	if err != nil {
		return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
	}
	defer handle.Close()

	res, _ := runSessionCommand(ctx, handle.Client, "hostname && (command -v docker >/dev/null 2>&1 && echo HAS_DOCKER || true)", 5*time.Second, 4096)
	lines := strings.Split(strings.TrimSpace(res.Stdout), "\n")
	hn := ""
	hasDocker := false
	if len(lines) > 0 {
		hn = strings.TrimSpace(lines[0])
	}
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "HAS_DOCKER" {
			hasDocker = true
		}
	}
	return TestResult{
		OK:          true,
		LatencyMs:   time.Since(start).Milliseconds(),
		Fingerprint: fp,
		HasDocker:   hasDocker,
		Hostname:    hn,
	}
}

func (m *Manager) Exec(ctx context.Context, host *store.SSHHost, cmd string, readOnly bool, timeoutSec int) (ExecResult, error) {
	if err := policy.ValidateSSHCommand(cmd, readOnly, host.CmdPolicyMode, host.CmdPatterns); err != nil {
		return ExecResult{}, err
	}
	if timeoutSec <= 0 || timeoutSec > 120 {
		timeoutSec = 20
	}
	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return ExecResult{}, err
	}
	defer release()

	handle, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return ExecResult{}, err
	}
	defer handle.Close()

	res, err := runSessionCommand(ctx, handle.Client, cmd, time.Duration(timeoutSec)*time.Second, 32*1024)
	if err != nil {
		return res, err
	}
	redOut, h1 := policy.RedactSecrets(res.Stdout)
	redErr, h2 := policy.RedactSecrets(res.Stderr)
	res.Stdout = redOut
	res.Stderr = redErr
	res.RedactedHits = h1 + h2
	return res, nil
}

func (m *Manager) StartBackgroundJob(host *store.SSHHost, cmd string, readOnly bool) (*BackgroundJob, error) {
	if err := policy.ValidateSSHCommand(cmd, readOnly, host.CmdPolicyMode, host.CmdPatterns); err != nil {
		return nil, err
	}
	job := &BackgroundJob{
		ID:        "job_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10],
		HostAlias: host.Alias,
		Command:   cmd,
		Status:    "running",
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	m.mu.Lock()
	m.jobs[job.ID] = job
	m.jobOrder = append(m.jobOrder, job.ID)
	for len(m.jobOrder) > sshMaxRetainedJobs {
		oldest := m.jobOrder[0]
		if oj, ok := m.jobs[oldest]; ok && oj.Status == "running" {
			break
		}
		delete(m.jobs, oldest)
		m.jobOrder = m.jobOrder[1:]
	}
	m.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		handle, _, err := m.AcquirePooled(ctx, host)
		if err != nil {
			m.finishJob(job.ID, "failed", -1, err.Error())
			return
		}
		defer handle.Close()
		res, err := runSessionCommand(ctx, handle.Client, cmd, 5*time.Minute, 64*1024)
		out := res.Stdout
		if res.Stderr != "" {
			if out != "" {
				out += "\n--- stderr ---\n"
			}
			out += res.Stderr
		}
		out, _ = policy.RedactSecrets(out)
		if err != nil {
			m.finishJob(job.ID, "failed", res.ExitCode, out+"\n"+err.Error())
			return
		}
		m.finishJob(job.ID, "done", res.ExitCode, out)
	}()
	return job, nil
}

func (m *Manager) finishJob(id, status string, code int, out string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok {
		j.Status = status
		j.ExitCode = code
		j.Output = out
		j.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	}
}

func (m *Manager) GetJob(id string) (*BackgroundJob, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, false
	}
	cp := *j
	return &cp, true
}

// limitedBuffer caps memory usage during streaming SSH output so huge files/logs cannot OOM the gateway.
type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func newLimitedBuffer(limit int) *limitedBuffer {
	if limit <= 0 {
		limit = 32 * 1024
	}
	return &limitedBuffer{limit: limit}
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rem := l.limit - l.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			l.buf.Write(p)
		} else {
			l.buf.Write(p[:rem])
			l.truncated = true
		}
	} else {
		l.truncated = true
	}
	// Always report full len(p) written so the remote command doesn't hang on SIGPIPE while draining
	return len(p), nil
}

func (l *limitedBuffer) String() (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.truncated {
		return l.buf.String() + "\n... (truncated at gateway memory cap)", true
	}
	return l.buf.String(), false
}

func runSessionCommand(ctx context.Context, client *ssh.Client, cmd string, timeout time.Duration, maxBytes int) (ExecResult, error) {
	start := time.Now()
	session, err := client.NewSession()
	if err != nil {
		return ExecResult{}, err
	}
	defer session.Close()

	stdout := newLimitedBuffer(maxBytes)
	stderr := newLimitedBuffer(maxBytes / 2)
	session.Stdout = stdout
	session.Stderr = stderr

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- session.Run(cmd) }()

	var runErr error
	select {
	case runErr = <-done:
	case <-runCtx.Done():
		_ = session.Signal(ssh.SIGKILL)
		_ = session.Close()
		outStr, trunc := stdout.String()
		return ExecResult{
			Stdout:     outStr,
			Stderr:     "command timed out",
			ExitCode:   124,
			DurationMs: time.Since(start).Milliseconds(),
			Truncated:  trunc,
		}, runCtx.Err()
	}

	exitCode := 0
	if runErr != nil {
		var exitErr *ssh.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitStatus()
		} else {
			exitCode = 1
		}
	}
	outStr, trunc := stdout.String()
	errStr, _ := stderr.String()
	return ExecResult{
		Stdout:     outStr,
		Stderr:     errStr,
		ExitCode:   exitCode,
		DurationMs: time.Since(start).Milliseconds(),
		Truncated:  trunc,
	}, nil
}
