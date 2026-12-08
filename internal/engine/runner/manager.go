package runner

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

const maxLogLinesPerService = 2000

type ServiceRuntime struct {
	ServiceID   string `json:"service_id"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Status      string `json:"status"` // stopped | running | exited
	PID         int    `json:"pid"`
	ExitCode    int    `json:"exit_code"`
	StartedAt   string `json:"started_at,omitempty"`
	StoppedAt   string `json:"stopped_at,omitempty"`
	EnvInjected int    `json:"env_injected"`
	LogLines    int    `json:"log_lines"`
}

type LogLine struct {
	TS     string `json:"ts"`
	Stream string `json:"stream"` // stdout | stderr | system
	Text   string `json:"text"`
}

type procInstance struct {
	mu            sync.Mutex
	service       store.ProjectService
	cmd           *exec.Cmd
	status        string
	pid           int
	exitCode      int
	startedAt     string
	stoppedAt     string
	envInjected   int
	secretValues  []string // exact secret values scrubbed from logs in real time
	logs          []LogLine
}

func (p *procInstance) appendLog(stream, text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	clean := text
	// Scrub exact injected secret values first so accidental console.log(process.env.SECRET) never leaks
	for _, sv := range p.secretValues {
		if len(sv) >= 6 && strings.Contains(clean, sv) {
			clean = strings.ReplaceAll(clean, sv, "[REDACTED_ENV]")
		}
	}
	clean, _ = policy.RedactSecrets(clean)
	p.logs = append(p.logs, LogLine{
		TS:     time.Now().Format("15:04:05"),
		Stream: stream,
		Text:   clean,
	})
	if len(p.logs) > maxLogLinesPerService {
		p.logs = p.logs[len(p.logs)-maxLogLinesPerService:]
	}
}

func (p *procInstance) snapshot() ServiceRuntime {
	p.mu.Lock()
	defer p.mu.Unlock()
	return ServiceRuntime{
		ServiceID:   p.service.ID,
		WorkspaceID: p.service.WorkspaceID,
		Name:        p.service.Name,
		Status:      p.status,
		PID:         p.pid,
		ExitCode:    p.exitCode,
		StartedAt:   p.startedAt,
		StoppedAt:   p.stoppedAt,
		EnvInjected: p.envInjected,
		LogLines:    len(p.logs),
	}
}

func (p *procInstance) tailLogs(n int) []LogLine {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n <= 0 || n > 500 {
		n = 200
	}
	if len(p.logs) <= n {
		cp := make([]LogLine, len(p.logs))
		copy(cp, p.logs)
		return cp
	}
	cp := make([]LogLine, n)
	copy(cp, p.logs[len(p.logs)-n:])
	return cp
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

// Start launches a configured project service with vault .env secrets injected strictly into process memory.
func (m *Manager) Start(svc store.ProjectService) (ServiceRuntime, error) {
	if strings.TrimSpace(svc.Command) == "" {
		return ServiceRuntime{}, errors.New("service command is empty")
	}
	ws, err := m.store.GetWorkspace(svc.WorkspaceID)
	if err != nil || ws == nil {
		return ServiceRuntime{}, errors.New("workspace not found")
	}

	workDir := ws.Path
	if sub := strings.TrimSpace(svc.WorkDir); sub != "" {
		candidate := filepath.Clean(filepath.Join(ws.Path, sub))
		// Prevent directory escape outside workspace root
		rel, rErr := filepath.Rel(ws.Path, candidate)
		if rErr != nil || strings.HasPrefix(rel, "..") {
			return ServiceRuntime{}, fmt.Errorf("work_dir %q escapes workspace root", sub)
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

	// Load .env secrets strictly into child process memory (zero plaintext files on disk)
	envVars, _ := m.store.ListEnvVars(svc.WorkspaceID, svc.EnvName, true)
	childEnv := os.Environ()
	secretVals := make([]string, 0)
	for _, ev := range envVars {
		childEnv = append(childEnv, fmt.Sprintf("%s=%s", ev.VarKey, ev.Value))
		if ev.IsSecret && len(ev.Value) >= 6 {
			secretVals = append(secretVals, ev.Value)
		}
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", svc.Command)
	} else {
		cmd = exec.Command("sh", "-c", svc.Command)
		configureProcessGroup(cmd)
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
		envInjected:  len(envVars),
		secretValues: secretVals,
		logs:         make([]LogLine, 0, 128),
	}
	inst.appendLog("system", fmt.Sprintf("Started PID %d in %s (env=%s, %d vars injected into memory)", inst.pid, workDir, svc.EnvName, len(envVars)))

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
			inst.appendLog(stream, sc.Text())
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
		stopProcessTree(inst, cmd, pid)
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
