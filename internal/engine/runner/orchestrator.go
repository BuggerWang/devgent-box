package runner

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/BuggerWang/devgent-box/internal/store"
)

// StackStepResult records the outcome of starting a single service during DAG orchestration.
type StackStepResult struct {
	Wave        int            `json:"wave"`
	ServiceID   string         `json:"service_id"`
	ServiceName string         `json:"service_name"`
	Runtime     ServiceRuntime `json:"runtime"`
	Ready       bool           `json:"ready"`
	ReadyDetail string         `json:"ready_detail,omitempty"`
	Error       string         `json:"error,omitempty"`
	DurationMs  int64          `json:"duration_ms"`
}

// StackStartReport summarizes a topological multi-service launch.
type StackStartReport struct {
	OK         bool              `json:"ok"`
	WaveCount  int               `json:"wave_count"`
	Steps      []StackStepResult `json:"steps"`
	DurationMs int64             `json:"duration_ms"`
}

// TopoLayers orders services into parallelizable execution waves via Kahn's algorithm.
// Dependencies may reference either a service ID or its case-insensitive Name.
func TopoLayers(services []store.ProjectService) ([][]store.ProjectService, error) {
	if len(services) == 0 {
		return nil, nil
	}
	byID := make(map[string]store.ProjectService, len(services))
	nameToID := make(map[string]string, len(services))
	for _, sv := range services {
		byID[sv.ID] = sv
		nameToID[strings.ToLower(strings.TrimSpace(sv.Name))] = sv.ID
	}

	inDegree := make(map[string]int, len(services))
	dependents := make(map[string][]string, len(services))
	for _, sv := range services {
		inDegree[sv.ID] = 0
	}
	for _, sv := range services {
		seen := map[string]bool{}
		for _, depRaw := range sv.DependsOn {
			depKey := strings.TrimSpace(depRaw)
			if depKey == "" {
				continue
			}
			depID := ""
			if _, ok := byID[depKey]; ok {
				depID = depKey
			} else if mapped, ok := nameToID[strings.ToLower(depKey)]; ok {
				depID = mapped
			}
			if depID == "" || depID == sv.ID || seen[depID] {
				continue
			}
			seen[depID] = true
			inDegree[sv.ID]++
			dependents[depID] = append(dependents[depID], sv.ID)
		}
	}

	var waves [][]store.ProjectService
	placed := 0
	// Maintain deterministic original ordering within each wave.
	remaining := make([]string, len(services))
	for i, sv := range services {
		remaining[i] = sv.ID
	}

	for len(remaining) > 0 {
		var waveIDs []string
		var nextRem []string
		for _, id := range remaining {
			if inDegree[id] == 0 {
				waveIDs = append(waveIDs, id)
			} else {
				nextRem = append(nextRem, id)
			}
		}
		if len(waveIDs) == 0 {
			var names []string
			for _, id := range nextRem {
				names = append(names, byID[id].Name)
			}
			return nil, fmt.Errorf("cyclic service dependency detected among: %s", strings.Join(names, ", "))
		}
		wave := make([]store.ProjectService, 0, len(waveIDs))
		for _, id := range waveIDs {
			wave = append(wave, byID[id])
			placed++
			for _, child := range dependents[id] {
				inDegree[child]--
			}
		}
		waves = append(waves, wave)
		remaining = nextRem
	}
	if placed != len(services) {
		return nil, fmt.Errorf("incomplete topological sort (%d/%d)", placed, len(services))
	}
	return waves, nil
}

// ErrorClusters extracts deduplicated error clusters with +/- contextLines for token-efficient AI diagnosis.
func (m *Manager) ErrorClusters(serviceID string, contextLines, maxClusters int) ErrorSliceReport {
	rep := ErrorSliceReport{ServiceID: serviceID, Clusters: []ErrorCluster{}}
	if contextLines <= 0 {
		contextLines = 3
	}
	if maxClusters <= 0 {
		maxClusters = 10
	}

	m.mu.RLock()
	inst, ok := m.procs[serviceID]
	m.mu.RUnlock()
	if !ok {
		return rep
	}

	inst.mu.Lock()
	all := inst.logs.Tail(maxLogLinesPerService)
	inst.mu.Unlock()

	rep.TotalLogLines = len(all)
	if len(all) == 0 {
		return rep
	}

	bySig := make(map[string]int)
	for i, line := range all {
		if line.Level != "error" {
			continue
		}
		rep.ErrorLines++
		sig := normalizeErrorSignature(line.Text)
		if idx, exists := bySig[sig]; exists {
			rep.Clusters[idx].Count++
			rep.Clusters[idx].LastTS = line.TS
			if line.TraceID != "" {
				rep.Clusters[idx].TraceID = line.TraceID
			}
			continue
		}
		if len(rep.Clusters) >= maxClusters {
			continue
		}
		start := i - contextLines
		if start < 0 {
			start = 0
		}
		end := i + contextLines + 1
		if end > len(all) {
			end = len(all)
		}
		ctxSlice := make([]string, 0, end-start)
		for j := start; j < end; j++ {
			prefix := "  "
			if j == i {
				prefix = "> "
			}
			ctxSlice = append(ctxSlice, fmt.Sprintf("%s%s [%s] %s", prefix, all[j].TS, strings.ToUpper(all[j].Level), all[j].Text))
		}
		bySig[sig] = len(rep.Clusters)
		rep.Clusters = append(rep.Clusters, ErrorCluster{
			Signature: sig,
			Count:     1,
			LastTS:    line.TS,
			TraceID:   line.TraceID,
			Context:   ctxSlice,
		})
	}
	return rep
}

// StartStack launches services wave-by-wave according to depends_on DAG and waits for readiness probes.
func (m *Manager) StartStack(ctx context.Context, services []store.ProjectService, envOverride string, humanApproved bool, probeTimeout time.Duration) (StackStartReport, error) {
	t0 := time.Now()
	if probeTimeout <= 0 {
		probeTimeout = 20 * time.Second
	}
	waves, err := TopoLayers(services)
	if err != nil {
		return StackStartReport{OK: false}, err
	}

	// Track which services are depended upon by later waves so we auto-probe their TCP port if no explicit probe is set.
	hasDependents := map[string]bool{}
	nameToID := map[string]string{}
	for _, sv := range services {
		nameToID[strings.ToLower(strings.TrimSpace(sv.Name))] = sv.ID
	}
	for _, sv := range services {
		for _, dep := range sv.DependsOn {
			if id, ok := nameToID[strings.ToLower(strings.TrimSpace(dep))]; ok {
				hasDependents[id] = true
			} else {
				hasDependents[strings.TrimSpace(dep)] = true
			}
		}
	}

	report := StackStartReport{
		OK:        true,
		WaveCount: len(waves),
		Steps:     make([]StackStepResult, 0, len(services)),
	}

	for waveIdx, wave := range waves {
		waveResults := make([]StackStepResult, len(wave))
		var wg sync.WaitGroup
		for i, sv := range wave {
			wg.Add(1)
			go func(idx int, svc store.ProjectService) {
				defer wg.Done()
				st0 := time.Now()
				rt, sErr := m.StartInEnv(svc, envOverride, humanApproved)
				step := StackStepResult{
					Wave:        waveIdx,
					ServiceID:   svc.ID,
					ServiceName: svc.Name,
					Runtime:     rt,
				}
				if sErr != nil {
					step.Error = sErr.Error()
					step.DurationMs = time.Since(st0).Milliseconds()
					waveResults[idx] = step
					return
				}

				probe := strings.TrimSpace(svc.ReadyProbe)
				if probe == "" && hasDependents[svc.ID] && svc.Port > 0 {
					probe = fmt.Sprintf("tcp:%d", svc.Port)
				}
				if probe != "" {
					ok, detail := m.WaitReady(ctx, svc.ID, probe, probeTimeout)
					step.Ready = ok
					step.ReadyDetail = detail
					if !ok {
						step.Error = detail
					}
					step.Runtime = m.Status(svc.ID)
				} else {
					step.Ready = true
					step.ReadyDetail = "started"
				}
				step.DurationMs = time.Since(st0).Milliseconds()
				waveResults[idx] = step
			}(i, sv)
		}
		wg.Wait()

		waveFailed := false
		for _, r := range waveResults {
			report.Steps = append(report.Steps, r)
			if r.Error != "" {
				waveFailed = true
			}
		}
		if waveFailed {
			report.OK = false
			break
		}
	}

	report.DurationMs = time.Since(t0).Milliseconds()
	return report, nil
}

// StopStack stops services in reverse topological order (dependents before dependencies).
func (m *Manager) StopStack(services []store.ProjectService) []ServiceRuntime {
	waves, err := TopoLayers(services)
	if err != nil {
		// Fall back to stopping all on cycle.
		out := make([]ServiceRuntime, 0, len(services))
		for _, sv := range services {
			rt, _ := m.Stop(sv.ID)
			out = append(out, rt)
		}
		return out
	}
	out := make([]ServiceRuntime, 0, len(services))
	for i := len(waves) - 1; i >= 0; i-- {
		for _, sv := range waves[i] {
			rt, _ := m.Stop(sv.ID)
			out = append(out, rt)
		}
	}
	return out
}

// WaitReady evaluates tcp:, http(s)://, or log: readiness probes against a running service.
func (m *Manager) WaitReady(ctx context.Context, serviceID, probe string, timeout time.Duration) (bool, string) {
	probe = strings.TrimSpace(probe)
	if probe == "" {
		return true, "no probe configured"
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	var logRe *regexp.Regexp
	kind := "tcp"
	target := probe
	low := strings.ToLower(probe)
	switch {
	case strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://"):
		kind = "http"
	case strings.HasPrefix(low, "log:"):
		kind = "log"
		expr := strings.TrimSpace(probe[4:])
		var err error
		logRe, err = regexp.Compile(expr)
		if err != nil {
			return false, fmt.Sprintf("invalid log probe regex %q: %v", expr, err)
		}
	case strings.HasPrefix(low, "tcp:"):
		kind = "tcp"
		target = strings.TrimSpace(probe[4:])
		if !strings.Contains(target, ":") {
			target = "127.0.0.1:" + target
		}
	default:
		if !strings.Contains(target, ":") {
			target = "127.0.0.1:" + target
		}
	}

	httpCli := &http.Client{Timeout: 1200 * time.Millisecond}
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	checkOnce := func() (done bool, ok bool, detail string) {
		m.mu.RLock()
		inst := m.procs[serviceID]
		m.mu.RUnlock()
		if inst == nil {
			return true, false, "service not running"
		}
		inst.mu.Lock()
		st := inst.status
		code := inst.exitCode
		inst.mu.Unlock()
		if st != "running" {
			return true, false, fmt.Sprintf("service exited early (code=%d)", code)
		}

		switch kind {
		case "tcp":
			conn, err := net.DialTimeout("tcp", target, 400*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				return true, true, fmt.Sprintf("tcp %s ready", target)
			}
		case "http":
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
			resp, err := httpCli.Do(req)
			if err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 400 {
					return true, true, fmt.Sprintf("http %d ready", resp.StatusCode)
				}
			}
		case "log":
			lines := inst.tailLogs(200)
			for _, l := range lines {
				if logRe.MatchString(l.Text) {
					return true, true, fmt.Sprintf("log matched %q", logRe.String())
				}
			}
		}
		return false, false, ""
	}

	setReady := func(ok bool, detail string) {
		m.mu.RLock()
		inst := m.procs[serviceID]
		m.mu.RUnlock()
		if inst != nil {
			inst.mu.Lock()
			inst.ready = ok
			inst.readyDetail = detail
			inst.mu.Unlock()
		}
	}

	for {
		if done, ok, detail := checkOnce(); done {
			setReady(ok, detail)
			return ok, detail
		}
		if time.Now().After(deadline) {
			detail := fmt.Sprintf("readiness probe %q timed out after %s", probe, timeout)
			setReady(false, detail)
			return false, detail
		}
		select {
		case <-ctx.Done():
			detail := "readiness probe canceled"
			setReady(false, detail)
			return false, detail
		case <-ticker.C:
		}
	}
}
