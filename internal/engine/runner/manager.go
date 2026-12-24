package runner

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/BuggerWang/devgent-box/internal/engine/toolchain"
	"github.com/BuggerWang/devgent-box/internal/kit"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/procutil"
	"github.com/BuggerWang/devgent-box/internal/store"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	maxLogLinesPerService = 3000
	maxLogBytesPerService = 2 * 1024 * 1024 // 2 MiB bounded per service
	maxSingleLogLineBytes = 32 * 1024
)

type ServiceRuntime struct {
	ServiceID   string   `json:"service_id"`
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name"`
	Status      string   `json:"status"` // stopped | running | exited
	PID         int      `json:"pid"`
	ExitCode    int      `json:"exit_code"`
	StartedAt   string   `json:"started_at,omitempty"`
	StoppedAt   string   `json:"stopped_at,omitempty"`
	EnvSlug     string   `json:"env_slug,omitempty"`
	Toolchains  []string `json:"toolchains,omitempty"`
	EnvInjected int      `json:"env_injected"`
	LogLines    int      `json:"log_lines"`
	ErrorCount  int      `json:"error_count"`
	Ready       bool     `json:"ready"`
	ReadyDetail string   `json:"ready_detail,omitempty"`
}

type LogLine struct {
	TS      string `json:"ts"`
	Stream  string `json:"stream"` // stdout | stderr | system
	Level   string `json:"level"`  // debug | info | warn | error
	TraceID string `json:"trace_id,omitempty"`
	Text    string `json:"text"`
}

type ErrorCluster struct {
	Signature string   `json:"signature"`
	Count     int      `json:"count"`
	LastTS    string   `json:"last_ts"`
	TraceID   string   `json:"trace_id,omitempty"`
	Context   []string `json:"context"`
}

type ErrorSliceReport struct {
	ServiceID     string         `json:"service_id"`
	TotalLogLines int            `json:"total_log_lines"`
	ErrorLines    int            `json:"error_lines"`
	Clusters      []ErrorCluster `json:"clusters"`
}

var (
	traceIDPattern  = regexp.MustCompile(`(?i)(?:trace[_-]?id|req(?:uest)?[_-]?id)[=:\s"]+([a-z0-9_-]{6,64})`)
	ansiEscapeRegex = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
	normDigitsRegex = regexp.MustCompile(`\b(?:0x[0-9a-fA-F]+|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}|\d{2,})\b`)
)

func decodeConsoleBytes(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); err == nil && utf8.Valid(decoded) {
		return string(decoded)
	}
	return string(bytes.ToValidUTF8(raw, []byte("?")))
}

func classifyLogLine(stream, text string) (level string, traceID string) {
	stripped := ansiEscapeRegex.ReplaceAllString(text, "")
	if m := traceIDPattern.FindStringSubmatch(stripped); len(m) == 2 {
		traceID = m[1]
	}
	low := strings.ToLower(stripped)
	switch {
	case strings.Contains(low, "panic:") || strings.Contains(low, "traceback (most recent") ||
		strings.Contains(low, "fatal") || strings.Contains(low, "exception") ||
		strings.Contains(low, "level=error") || strings.Contains(low, "[error]") ||
		strings.Contains(low, " error:") || strings.HasPrefix(low, "error:") ||
		strings.Contains(low, " err ") || strings.Contains(low, "failed to "):
		return "error", traceID
	case strings.Contains(low, "level=warn") || strings.Contains(low, "[warn]") ||
		strings.Contains(low, "warning:") || strings.HasPrefix(low, "warn"):
		return "warn", traceID
	case strings.Contains(low, "level=info") || strings.Contains(low, "[info]") ||
		strings.HasPrefix(low, "info:") || strings.HasPrefix(low, "info "):
		// Fixes Uvicorn / Go slog / Python logging writing INFO lines to stderr.
		return "info", traceID
	case strings.Contains(low, "level=debug") || strings.Contains(low, "[debug]") ||
		strings.HasPrefix(low, "debug:"):
		return "debug", traceID
	case stream == "stderr":
		return "warn", traceID
	default:
		return "info", traceID
	}
}

func normalizeErrorSignature(text string) string {
	clean := ansiEscapeRegex.ReplaceAllString(strings.TrimSpace(text), "")
	clean = traceIDPattern.ReplaceAllString(clean, "trace_id=#")
	clean = normDigitsRegex.ReplaceAllString(clean, "#")
	if len(clean) > 120 {
		clean = clean[:120]
	}
	return clean
}

type procInstance struct {
	mu           sync.Mutex
	service      store.ProjectService
	cmd          *exec.Cmd
	status       string
	pid          int
	exitCode     int
	startedAt    string
	stoppedAt    string
	envSlug      string
	toolchains   []string
	envInjected  int
	errorCount   int
	ready        bool
	readyDetail  string
	secretValues []string // exact secret values scrubbed from logs in real time
	logs         *kit.RingBuffer[LogLine]
}

func (p *procInstance) appendLog(stream, text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	clean := text
	if len(clean) > maxSingleLogLineBytes {
		clean = clean[:maxSingleLogLineBytes] + " ...[truncated]"
	}
	// Scrub exact injected secret values first so accidental console.log(process.env.SECRET) never leaks
	for _, sv := range p.secretValues {
		if len(sv) >= 6 && strings.Contains(clean, sv) {
			clean = strings.ReplaceAll(clean, sv, "[REDACTED_ENV]")
		}
	}
	clean, _ = policy.RedactSecrets(clean)
	lvl, tid := classifyLogLine(stream, clean)
	if lvl == "error" {
		p.errorCount++
	}
	p.logs.Push(LogLine{
		TS:      time.Now().Format("15:04:05"),
		Stream:  stream,
		Level:   lvl,
		TraceID: tid,
		Text:    clean,
	})
}

func (p *procInstance) snapshot() ServiceRuntime {
	p.mu.Lock()
	defer p.mu.Unlock()
	var tcs []string
	if len(p.toolchains) > 0 {
		tcs = append([]string(nil), p.toolchains...)
	}
	return ServiceRuntime{
		ServiceID:   p.service.ID,
		WorkspaceID: p.service.WorkspaceID,
		Name:        p.service.Name,
		Status:      p.status,
		PID:         p.pid,
		ExitCode:    p.exitCode,
		StartedAt:   p.startedAt,
		StoppedAt:   p.stoppedAt,
		EnvSlug:     p.envSlug,
		Toolchains:  tcs,
		EnvInjected: p.envInjected,
		LogLines:    p.logs.Len(),
		ErrorCount:  p.errorCount,
		Ready:       p.ready,
		ReadyDetail: p.readyDetail,
	}
}

func (p *procInstance) tailLogs(n int) []LogLine {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n <= 0 || n > 500 {
		n = 200
	}
	return p.logs.Tail(n)
}

type Manager struct {
	store *store.Store
	mu    sync.RWMutex
	procs map[string]*procInstance // serviceID -> procInstance
}

func NewManager(st *store.Store) *Manager {
	return &Manager{
		store: st,
		procs: make(map[string]*procInstance),
	}
}

// Start launches a configured project service from the human Web Console (humanApproved=true).
func (m *Manager) Start(svc store.ProjectService) (ServiceRuntime, error) {
	return m.StartInEnv(svc, "", true)
}

// StartInEnv launches a project service bound to the resolved environment's guardrails, toolchains, and .env secrets.
func (m *Manager) StartInEnv(svc store.ProjectService, envOverride string, humanApproved bool) (ServiceRuntime, error) {
	if strings.TrimSpace(svc.Command) == "" {
		return ServiceRuntime{}, errors.New("service command is empty")
	}
	ws, err := m.store.GetWorkspace(svc.WorkspaceID)
	if err != nil || ws == nil {
		return ServiceRuntime{}, errors.New("workspace not found")
	}

	// Resolve target environment (explicit override > active workspace environment > service.EnvName)
	targetEnvKey := strings.TrimSpace(envOverride)
	resolvedEnv, _ := m.store.ResolveWorkspaceEnvironment(svc.WorkspaceID, targetEnvKey)
	if resolvedEnv == nil && strings.TrimSpace(svc.EnvName) != "" {
		resolvedEnv, _ = m.store.ResolveWorkspaceEnvironment(svc.WorkspaceID, svc.EnvName)
	}

	effectiveSubDir := strings.TrimSpace(svc.WorkDir)
	envSlug := strings.TrimSpace(svc.EnvName)
	var tcSpecs []toolchain.Spec
	var tcAliases []string
	var envGroups []string

	if resolvedEnv != nil {
		envSlug = resolvedEnv.Slug
		gate := resolvedEnv.EffectivePolicy.ProcessLifecycle
		// Check service-specific workload mount override if mounted
		for _, mnt := range resolvedEnv.Mounts {
			if !mnt.Enabled {
				continue
			}
			if mnt.SlotKind == "workload" && mnt.TargetType == "local_service" && mnt.TargetID == svc.ID {
				gate = mnt.EffectiveGuardrail.ProcessLifecycle
				if mnt.Config.WorkDir != "" {
					effectiveSubDir = strings.TrimSpace(mnt.Config.WorkDir)
				}
			}
			if mnt.SlotKind == "toolchain" && mnt.TargetType == "toolchain" {
				if tcRec, gErr := m.store.GetToolchain(mnt.TargetID); gErr == nil && tcRec != nil {
					tcSpecs = append(tcSpecs, tcRec.ToSpec())
					tcAliases = append(tcAliases, tcRec.Alias)
				}
			}
			if mnt.SlotKind == "env_group" && mnt.TargetType == "env_vault" && mnt.TargetID != "" {
				envGroups = append(envGroups, mnt.TargetID)
			}
		}

		if gate.Normalize() == policy.GateDeny {
			return ServiceRuntime{}, fmt.Errorf("当前环境 %q 护栏策略禁止启停本地进程 (process_lifecycle=deny)，请切换至开发/联调环境后再启动", resolvedEnv.Name)
		}
		if !humanApproved {
			if gErr := policy.CheckGate(gate, "process_lifecycle", resolvedEnv.Slug); gErr != nil {
				return ServiceRuntime{}, gErr
			}
		}
	}

	workDir := ws.Path
	if effectiveSubDir != "" {
		candidate := filepath.Clean(filepath.Join(ws.Path, effectiveSubDir))
		// Prevent directory escape outside workspace root
		rel, rErr := filepath.Rel(ws.Path, candidate)
		if rErr != nil || strings.HasPrefix(rel, "..") {
			return ServiceRuntime{}, fmt.Errorf("work_dir %q escapes workspace root", effectiveSubDir)
		}
		workDir = candidate
	}
	if st, err := os.Stat(workDir); err != nil || !st.IsDir() {
		return ServiceRuntime{}, fmt.Errorf("working directory not found: %s", workDir)
	}

	m.mu.Lock()
	if cur, ok := m.procs[svc.ID]; ok {
		cur.mu.Lock()
		running := cur.status == "running"
		cur.mu.Unlock()
		if running {
			m.mu.Unlock()
			return cur.snapshot(), nil
		}
	}
	m.mu.Unlock()

	// 1. Inject mounted multi-language toolchains (PATH, CONDA_PREFIX, VIRTUAL_ENV, JAVA_HOME, GOROOT)
	childEnv := toolchain.ApplyToolchainsToEnv(os.Environ(), tcSpecs)

	// 2. Load .env secrets strictly into child process memory (zero plaintext files on disk)
	if len(envGroups) == 0 && strings.TrimSpace(svc.EnvName) != "" {
		envGroups = []string{strings.TrimSpace(svc.EnvName)}
	}
	secretVals := make([]string, 0)
	injectedCount := 0
	seenGroups := map[string]bool{}
	for _, grp := range envGroups {
		if seenGroups[grp] {
			continue
		}
		seenGroups[grp] = true
		envVars, _ := m.store.ListEnvVars(svc.WorkspaceID, grp, true)
		if len(envVars) == 0 && resolvedEnv != nil && resolvedEnv.WorkspaceID != "" && resolvedEnv.WorkspaceID != svc.WorkspaceID {
			envVars, _ = m.store.ListEnvVars(resolvedEnv.WorkspaceID, grp, true)
		}
		rawMap := make(map[string]string, len(envVars))
		for _, ev := range envVars {
			rawMap[ev.VarKey] = ev.Value
		}
		if resolvedEnv != nil && len(rawMap) > 0 {
			rawMap = m.store.ExpandEnvironmentVariableMap(rawMap, resolvedEnv, true)
		}
		for _, ev := range envVars {
			val := rawMap[ev.VarKey]
			childEnv = append(childEnv, fmt.Sprintf("%s=%s", ev.VarKey, val))
			injectedCount++
			if (ev.IsSecret || val != ev.Value) && len(val) >= 6 {
				secretVals = append(secretVals, val)
			}
		}
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", svc.Command)
	} else {
		cmd = exec.Command("sh", "-c", svc.Command)
		procutil.ConfigureGroup(cmd)
	}
	cmd.Dir = workDir
	cmd.Env = childEnv

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ServiceRuntime{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return ServiceRuntime{}, err
	}

	if err := cmd.Start(); err != nil {
		return ServiceRuntime{}, fmt.Errorf("start %q: %w", svc.Name, err)
	}

	inst := &procInstance{
		service:      svc,
		cmd:          cmd,
		status:       "running",
		pid:          cmd.Process.Pid,
		startedAt:    time.Now().UTC().Format(time.RFC3339),
		envSlug:      envSlug,
		toolchains:   tcAliases,
		envInjected:  injectedCount,
		secretValues: secretVals,
		logs:         kit.NewRingBuffer[LogLine](maxLogLinesPerService, maxLogBytesPerService, func(l LogLine) int { return len(l.Text) + 32 }),
	}
	tcNote := ""
	if len(tcAliases) > 0 {
		tcNote = fmt.Sprintf(", toolchains=[%s]", strings.Join(tcAliases, ", "))
	}
	inst.appendLog("system", fmt.Sprintf("Started PID %d in %s (env=%s%s, %d vars injected into memory)", inst.pid, workDir, envSlug, tcNote, injectedCount))

	m.mu.Lock()
	m.procs[svc.ID] = inst
	m.mu.Unlock()

	var wg sync.WaitGroup
	wg.Add(2)
	pump := func(rd io.Reader, stream string) {
		defer wg.Done()
		sc := bufio.NewScanner(rd)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			inst.appendLog(stream, decodeConsoleBytes(sc.Bytes()))
		}
	}
	go pump(stdout, "stdout")
	go pump(stderr, "stderr")

	go func() {
		wg.Wait()
		waitErr := cmd.Wait()
		code := 0
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				code = 1
			}
		}
		inst.mu.Lock()
		inst.status = "exited"
		inst.exitCode = code
		inst.stoppedAt = time.Now().UTC().Format(time.RFC3339)
		inst.mu.Unlock()
		inst.appendLog("system", fmt.Sprintf("Process exited (code=%d)", code))
	}()

	return inst.snapshot(), nil
}

// Stop gracefully terminates the entire process group of a service (SIGTERM -> SIGKILL).
func (m *Manager) Stop(serviceID string) (ServiceRuntime, error) {
	m.mu.RLock()
	inst, ok := m.procs[serviceID]
	m.mu.RUnlock()
	if !ok {
		return ServiceRuntime{ServiceID: serviceID, Status: "stopped"}, nil
	}

	inst.mu.Lock()
	running := inst.status == "running"
	pid := inst.pid
	cmd := inst.cmd
	inst.mu.Unlock()

	if running && cmd != nil && cmd.Process != nil {
		procutil.SignalGroupGraceful(pid, 3*time.Second, func() bool {
			inst.mu.Lock()
			defer inst.mu.Unlock()
			return inst.status != "running"
		})
	}
	return inst.snapshot(), nil
}

func (m *Manager) StopAll() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.procs))
	for id := range m.procs {
		ids = append(ids, id)
	}
	m.mu.RUnlock()
	for _, id := range ids {
		_, _ = m.Stop(id)
	}
}

func (m *Manager) Status(serviceID string) ServiceRuntime {
	m.mu.RLock()
	inst, ok := m.procs[serviceID]
	m.mu.RUnlock()
	if !ok {
		return ServiceRuntime{ServiceID: serviceID, Status: "stopped"}
	}
	return inst.snapshot()
}

func (m *Manager) Logs(serviceID string, tail int) []LogLine {
	m.mu.RLock()
	inst, ok := m.procs[serviceID]
	m.mu.RUnlock()
	if !ok {
		return []LogLine{}
	}
	return inst.tailLogs(tail)
}
