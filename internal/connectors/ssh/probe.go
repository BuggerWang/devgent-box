package sshconn

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

type DiskMount struct {
	Mount   string  `json:"mount"`
	FS      string  `json:"fs"`
	UsedGB  float64 `json:"used_gb"`
	TotalGB float64 `json:"total_gb"`
	AvailGB float64 `json:"avail_gb"`
	Percent float64 `json:"percent"`
}

type ProcessEntry struct {
	PID     int     `json:"pid"`
	User    string  `json:"user"`
	CPU     float64 `json:"cpu"`
	Mem     float64 `json:"mem"`
	RSSMB   float64 `json:"rss_mb"`
	Command string  `json:"command"`
}

type ListeningPort struct {
	Proto   string `json:"proto"`
	Address string `json:"address"`
	Port    string `json:"port"`
	Process string `json:"process"`
}

type HostMetricPoint struct {
	Timestamp      string          `json:"ts"`
	Hostname       string          `json:"hostname"`
	OSName         string          `json:"os_name"`
	Kernel         string          `json:"kernel"`
	Arch           string          `json:"arch"`
	CPUModel       string          `json:"cpu_model"`
	IPAddrs        string          `json:"ip_addrs"`
	CPUPercent     float64         `json:"cpu_percent"`
	CPUUser        float64         `json:"cpu_user"`
	CPUSys         float64         `json:"cpu_sys"`
	CPUIOWait      float64         `json:"cpu_iowait"`
	MemPercent     float64         `json:"mem_percent"`
	MemUsedGB      float64         `json:"mem_used_gb"`
	MemTotalGB     float64         `json:"mem_total_gb"`
	MemCachedGB    float64         `json:"mem_cached_gb"`
	SwapUsedGB     float64         `json:"swap_used_gb"`
	SwapTotalGB    float64         `json:"swap_total_gb"`
	SwapPercent    float64         `json:"swap_percent"`
	DiskPercent    float64         `json:"disk_percent"`
	DiskUsedGB     float64         `json:"disk_used_gb"`
	DiskTotalGB    float64         `json:"disk_total_gb"`
	Disks          []DiskMount     `json:"disks"`
	NetRxKBps      float64         `json:"net_rx_kbps"`
	NetTxKBps      float64         `json:"net_tx_kbps"`
	TCPEstablished int             `json:"tcp_established"`
	TCPTimeWait    int             `json:"tcp_time_wait"`
	ProcTotal      int             `json:"proc_total"`
	TopProcs       []ProcessEntry  `json:"top_procs"`
	Ports          []ListeningPort `json:"ports"`
	LoadAvg        string          `json:"load_avg"`
	Uptime         string          `json:"uptime"`
	Cores          int             `json:"cores"`
}

type HostMetricsResponse struct {
	Current HostMetricPoint   `json:"current"`
	History []HostMetricPoint `json:"history"`
}

// CollectMetricsCached returns a recent in-memory probe snapshot when younger than maxAge,
// eliminating redundant SSH probes on rapid host switching while keeping ?refresh=1 instant.
func (m *Manager) CollectMetricsCached(ctx context.Context, host *store.SSHHost, maxAge time.Duration) (HostMetricsResponse, error) {
	if maxAge > 0 && host != nil && host.ID != "" {
		m.mu.RLock()
		cached, ok := m.metricLast[host.ID]
		m.mu.RUnlock()
		if ok && time.Since(cached.at) < maxAge {
			return cached.resp, nil
		}
	}
	return m.CollectMetrics(ctx, host)
}

// CollectMetrics runs a single zero-agent read-only probe over SSH and appends
// the sample to the host's fixed-size RingBuffer.
func (m *Manager) CollectMetrics(ctx context.Context, host *store.SSHHost) (HostMetricsResponse, error) {
	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return HostMetricsResponse{}, err
	}
	defer release()

	client, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return HostMetricsResponse{}, err
	}
	defer client.Close()

	// Lightweight, zero-agent POSIX/Linux probe (~250ms total)
	probe := `
CPU1=$(awk '/^cpu / {print $2,$3,$4,$5,$6,$7,$8}' /proc/stat 2>/dev/null || echo "0 0 0 0 0 0 0")
NET1=$(awk 'NR>2 && $1 !~ /^lo:/ {rx+=$2; tx+=$10} END {printf "%.0f %.0f", rx+0, tx+0}' /proc/net/dev 2>/dev/null || echo "0 0")
sleep 0.25
CPU2=$(awk '/^cpu / {print $2,$3,$4,$5,$6,$7,$8}' /proc/stat 2>/dev/null || echo "0 0 0 0 0 0 0")
NET2=$(awk 'NR>2 && $1 !~ /^lo:/ {rx+=$2; tx+=$10} END {printf "%.0f %.0f", rx+0, tx+0}' /proc/net/dev 2>/dev/null || echo "0 0")
echo "CPU:$CPU1:$CPU2"
echo "NET:$NET1:$NET2"
echo "HOST:$(hostname 2>/dev/null || echo unknown)"
echo "OS:$(awk -F= '/^PRETTY_NAME=/{gsub(/"/,"",$2); print $2; exit}' /etc/os-release 2>/dev/null || uname -s)"
echo "KERNEL:$(uname -r 2>/dev/null)"
echo "ARCH:$(uname -m 2>/dev/null)"
echo "CPUMODEL:$(awk -F': ' '/^model name/{print $2; exit}' /proc/cpuinfo 2>/dev/null)"
echo "IPS:$(hostname -I 2>/dev/null | awk '{print $1, $2}' || true)"
awk '/^(MemTotal|MemAvailable|Buffers|Cached|SwapTotal|SwapFree):/ {print $1, $2}' /proc/meminfo 2>/dev/null | tr '\n' ' '; echo ""
echo "LOAD:$(awk '{print $1,$2,$3}' /proc/loadavg 2>/dev/null)"
echo "UPTIME:$(uptime -p 2>/dev/null || uptime | awk -F',' '{print $1}')"
echo "CORES:$(nproc 2>/dev/null || echo 1)"
echo "PROCTOTAL:$(ps -e --no-headers 2>/dev/null | wc -l || echo 0)"
echo "TCP:$(ss -tan 2>/dev/null | awk 'NR>1{c[$1]++} END{printf "%d %d", c["ESTAB"]+0, c["TIME-WAIT"]+0}' || echo "0 0")"
echo "DISK_BEGIN"
df -B1 -P -x tmpfs -x devtmpfs -x squashfs -x overlay 2>/dev/null | awk 'NR>1 && $2+0>0 {print $1, $2, $3, $4, $5, $6}' | head -n 12
echo "DISK_END"
echo "PROC_BEGIN"
ps -eo pid=,user=,%cpu=,%mem=,rss=,comm= --sort=-%cpu 2>/dev/null | head -n 10
echo "PROC_END"
echo "PORT_BEGIN"
ss -tlnp 2>/dev/null | awk 'NR>1 {print $1, $4, $6}' | head -n 16
echo "PORT_END"
`
	res, err := runSessionCommand(ctx, client.Client, probe, 10*time.Second, 32*1024)
	if err != nil {
		return HostMetricsResponse{}, err
	}

	pt := parseProbeOutput(res.Stdout)
	buf := m.metricBuffer(host.ID)
	buf.Push(pt)
	out := HostMetricsResponse{
		Current: pt,
		History: buf.Snapshot(),
	}
	if host.ID != "" {
		m.mu.Lock()
		m.metricLast[host.ID] = cachedHostMetric{resp: out, at: time.Now()}
		m.mu.Unlock()
	}
	return out, nil
}

var ssProcNameRx = regexp.MustCompile(`"([^"]+)"`)

func parseProbeOutput(out string) HostMetricPoint {
	pt := HostMetricPoint{
		Timestamp: time.Now().Format("15:04:05"),
		Cores:     1,
		Disks:     []DiskMount{},
		TopProcs:  []ProcessEntry{},
		Ports:     []ListeningPort{},
	}
	var memTotalKB, memAvailKB, memBuffersKB, memCachedKB, swapTotalKB, swapFreeKB float64
	section := ""

	for _, rawLn := range strings.Split(out, "\n") {
		ln := strings.TrimSpace(rawLn)
		if ln == "" {
			continue
		}
		switch ln {
		case "DISK_BEGIN":
			section = "disk"
			continue
		case "DISK_END", "PROC_END", "PORT_END":
			section = ""
			continue
		case "PROC_BEGIN":
			section = "proc"
			continue
		case "PORT_BEGIN":
			section = "port"
			continue
		}

		if section == "disk" {
			f := strings.Fields(ln)
			if len(f) >= 6 {
				tot, _ := strconv.ParseFloat(f[1], 64)
				used, _ := strconv.ParseFloat(f[2], 64)
				avail, _ := strconv.ParseFloat(f[3], 64)
				pct, _ := strconv.ParseFloat(strings.TrimSuffix(f[4], "%"), 64)
				mount := f[5]
				dm := DiskMount{
					FS:      f[0],
					Mount:   mount,
					TotalGB: round1(tot / (1024 * 1024 * 1024)),
					UsedGB:  round1(used / (1024 * 1024 * 1024)),
					AvailGB: round1(avail / (1024 * 1024 * 1024)),
					Percent: pct,
				}
				pt.Disks = append(pt.Disks, dm)
				if mount == "/" || pt.DiskTotalGB == 0 {
					pt.DiskTotalGB = dm.TotalGB
					pt.DiskUsedGB = dm.UsedGB
					pt.DiskPercent = dm.Percent
				}
			}
			continue
		}

		if section == "proc" {
			f := strings.Fields(ln)
			if len(f) >= 6 {
				pid, _ := strconv.Atoi(f[0])
				cpuVal, _ := strconv.ParseFloat(f[2], 64)
				memVal, _ := strconv.ParseFloat(f[3], 64)
				rssKB, _ := strconv.ParseFloat(f[4], 64)
				pt.TopProcs = append(pt.TopProcs, ProcessEntry{
					PID:     pid,
					User:    f[1],
					CPU:     round1(cpuVal),
					Mem:     round1(memVal),
					RSSMB:   round1(rssKB / 1024),
					Command: strings.Join(f[5:], " "),
				})
			}
			continue
		}

		if section == "port" {
			f := strings.Fields(ln)
			if len(f) >= 2 {
				localAddr := f[1]
				addr := localAddr
				port := ""
				if idx := strings.LastIndex(localAddr, ":"); idx >= 0 {
					addr = localAddr[:idx]
					port = localAddr[idx+1:]
				}
				procName := ""
				if len(f) >= 3 {
					if m := ssProcNameRx.FindStringSubmatch(strings.Join(f[2:], " ")); len(m) > 1 {
						procName = m[1]
					}
				}
				pt.Ports = append(pt.Ports, ListeningPort{
					Proto:   "TCP",
					Address: addr,
					Port:    port,
					Process: procName,
				})
			}
			continue
		}

		switch {
		case strings.HasPrefix(ln, "CPU:"):
			parts := strings.Split(strings.TrimPrefix(ln, "CPU:"), ":")
			if len(parts) == 2 {
				f1 := strings.Fields(parts[0])
				f2 := strings.Fields(parts[1])
				if len(f1) >= 7 && len(f2) >= 7 {
					var a1, a2 [7]float64
					var sum1, sum2 float64
					for i := 0; i < 7; i++ {
						a1[i], _ = strconv.ParseFloat(f1[i], 64)
						a2[i], _ = strconv.ParseFloat(f2[i], 64)
						sum1 += a1[i]
						sum2 += a2[i]
					}
					dt := sum2 - sum1
					if dt > 0 {
						dIdle := a2[3] - a1[3]
						dUser := (a2[0] - a1[0]) + (a2[1] - a1[1])
						dSys := a2[2] - a1[2]
						dIO := a2[4] - a1[4]
						pt.CPUPercent = round1(((dt - dIdle) / dt) * 100)
						pt.CPUUser = round1((dUser / dt) * 100)
						pt.CPUSys = round1((dSys / dt) * 100)
						pt.CPUIOWait = round1((dIO / dt) * 100)
					}
				}
			}
		case strings.HasPrefix(ln, "NET:"):
			parts := strings.Split(strings.TrimPrefix(ln, "NET:"), ":")
			if len(parts) == 2 {
				f1 := strings.Fields(parts[0])
				f2 := strings.Fields(parts[1])
				if len(f1) >= 2 && len(f2) >= 2 {
					rx1, _ := strconv.ParseFloat(f1[0], 64)
					tx1, _ := strconv.ParseFloat(f1[1], 64)
					rx2, _ := strconv.ParseFloat(f2[0], 64)
					tx2, _ := strconv.ParseFloat(f2[1], 64)
					if rx2 >= rx1 {
						pt.NetRxKBps = round1(((rx2 - rx1) / 0.25) / 1024)
					}
					if tx2 >= tx1 {
						pt.NetTxKBps = round1(((tx2 - tx1) / 0.25) / 1024)
					}
				}
			}
		case strings.HasPrefix(ln, "HOST:"):
			pt.Hostname = strings.TrimSpace(strings.TrimPrefix(ln, "HOST:"))
		case strings.HasPrefix(ln, "OS:"):
			pt.OSName = strings.TrimSpace(strings.TrimPrefix(ln, "OS:"))
		case strings.HasPrefix(ln, "KERNEL:"):
			pt.Kernel = strings.TrimSpace(strings.TrimPrefix(ln, "KERNEL:"))
		case strings.HasPrefix(ln, "ARCH:"):
			pt.Arch = strings.TrimSpace(strings.TrimPrefix(ln, "ARCH:"))
		case strings.HasPrefix(ln, "CPUMODEL:"):
			pt.CPUModel = strings.TrimSpace(strings.TrimPrefix(ln, "CPUMODEL:"))
		case strings.HasPrefix(ln, "IPS:"):
			pt.IPAddrs = strings.TrimSpace(strings.TrimPrefix(ln, "IPS:"))
		case strings.Contains(ln, "MemTotal:"):
			fields := strings.Fields(ln)
			for i := 0; i < len(fields)-1; i++ {
				switch fields[i] {
				case "MemTotal:":
					memTotalKB, _ = strconv.ParseFloat(fields[i+1], 64)
				case "MemAvailable:":
					memAvailKB, _ = strconv.ParseFloat(fields[i+1], 64)
				case "Buffers:":
					memBuffersKB, _ = strconv.ParseFloat(fields[i+1], 64)
				case "Cached:":
					memCachedKB, _ = strconv.ParseFloat(fields[i+1], 64)
				case "SwapTotal:":
					swapTotalKB, _ = strconv.ParseFloat(fields[i+1], 64)
				case "SwapFree:":
					swapFreeKB, _ = strconv.ParseFloat(fields[i+1], 64)
				}
			}
		case strings.HasPrefix(ln, "LOAD:"):
			pt.LoadAvg = strings.TrimSpace(strings.TrimPrefix(ln, "LOAD:"))
		case strings.HasPrefix(ln, "UPTIME:"):
			pt.Uptime = strings.TrimSpace(strings.TrimPrefix(ln, "UPTIME:"))
		case strings.HasPrefix(ln, "CORES:"):
			if c, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(ln, "CORES:"))); err == nil && c > 0 {
				pt.Cores = c
			}
		case strings.HasPrefix(ln, "PROCTOTAL:"):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(ln, "PROCTOTAL:"))); err == nil {
				pt.ProcTotal = n
			}
		case strings.HasPrefix(ln, "TCP:"):
			f := strings.Fields(strings.TrimPrefix(ln, "TCP:"))
			if len(f) >= 2 {
				pt.TCPEstablished, _ = strconv.Atoi(f[0])
				pt.TCPTimeWait, _ = strconv.Atoi(f[1])
			}
		}
	}

	if memTotalKB > 0 {
		usedKB := memTotalKB - memAvailKB
		pt.MemTotalGB = round1(memTotalKB / (1024 * 1024))
		pt.MemUsedGB = round1(usedKB / (1024 * 1024))
		pt.MemCachedGB = round1((memBuffersKB + memCachedKB) / (1024 * 1024))
		pt.MemPercent = round1((usedKB / memTotalKB) * 100)
	}
	if swapTotalKB > 0 {
		swapUsed := swapTotalKB - swapFreeKB
		pt.SwapTotalGB = round1(swapTotalKB / (1024 * 1024))
		pt.SwapUsedGB = round1(swapUsed / (1024 * 1024))
		pt.SwapPercent = round1((swapUsed / swapTotalKB) * 100)
	}
	return pt
}

func round1(v float64) float64 {
	if v < 0 {
		return 0
	}
	return float64(int(v*10+0.5)) / 10
}

// --- Docker Observability (Reusing SSH!) ---

type DockerContainer struct {
	ID     string `json:"id"`
	Names  string `json:"names"`
	Image  string `json:"image"`
	Status string `json:"status"`
	State  string `json:"state"`
	Ports  string `json:"ports"`
}

func (m *Manager) ListDockerContainers(ctx context.Context, host *store.SSHHost) ([]DockerContainer, error) {
	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return nil, err
	}
	defer release()

	client, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	res, err := runSessionCommand(ctx, client.Client, `docker ps -a --format '{{json .}}'`, 8*time.Second, 64*1024)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 && strings.TrimSpace(res.Stdout) == "" {
		return nil, fmt.Errorf("docker unavailable: %s", strings.TrimSpace(res.Stderr))
	}

	out := make([]DockerContainer, 0)
	for _, ln := range strings.Split(res.Stdout, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var raw struct {
			ID     string `json:"ID"`
			Names  string `json:"Names"`
			Image  string `json:"Image"`
			Status string `json:"Status"`
			State  string `json:"State"`
			Ports  string `json:"Ports"`
		}
		if err := json.Unmarshal([]byte(ln), &raw); err == nil {
			out = append(out, DockerContainer{
				ID:     raw.ID,
				Names:  raw.Names,
				Image:  raw.Image,
				Status: raw.Status,
				State:  raw.State,
				Ports:  raw.Ports,
			})
		}
	}
	return out, nil
}

var safeContainerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func (m *Manager) DockerLogs(ctx context.Context, host *store.SSHHost, container string, tail int) (string, error) {
	if !safeContainerName.MatchString(container) {
		return "", fmt.Errorf("invalid container name %q", container)
	}
	if tail <= 0 || tail > 500 {
		tail = 100
	}
	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return "", err
	}
	defer release()

	client, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return "", err
	}
	defer client.Close()

	cmd := fmt.Sprintf("docker logs --tail %d --timestamps %s 2>&1", tail, container)
	res, err := runSessionCommand(ctx, client.Client, cmd, 10*time.Second, 48*1024)
	if err != nil {
		return "", err
	}
	redacted, _ := policy.RedactSecrets(maskLogSecrets(res.Stdout))
	return redacted, nil
}

var logSecretMask = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api_key|authorization)\s*[:=]\s*([^\s"',;]+)`)

func maskLogSecrets(s string) string {
	return logSecretMask.ReplaceAllString(s, "$1=••••")
}
