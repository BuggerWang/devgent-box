package ports

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ListeningPort describes a local TCP port currently bound in LISTEN state.
type ListeningPort struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"` // tcp | tcp6
	Address  string `json:"address"`
	PID      int    `json:"pid"`
	Process  string `json:"process"`
	IsSelf   bool   `json:"is_self,omitempty"`
}

// ScanListening returns all locally listening TCP ports sorted by port number.
// On Linux it reads /proc/net/tcp* directly with zero subprocess overhead.
func ScanListening(ctx context.Context) ([]ListeningPort, error) {
	switch runtime.GOOS {
	case "linux":
		return scanLinuxProc(), nil
	case "darwin":
		return scanDarwinLsof(ctx)
	case "windows":
		return scanWindowsNetstat(ctx)
	default:
		return []ListeningPort{}, nil
	}
}

// KillPID terminates a local process occupying a conflicting port (refuses PID <= 1 or self).
func KillPID(pid int) error {
	if pid <= 1 {
		return errors.New("refusing to kill system PID <= 1")
	}
	if pid == os.Getpid() {
		return errors.New("refusing to kill devgent-box itself")
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}

// --- Linux Zero-Subprocess /proc Scanner ---

func scanLinuxProc() []ListeningPort {
	type rawSock struct {
		port  int
		proto string
		addr  string
		inode string
	}
	var socks []rawSock
	for _, src := range []struct {
		path  string
		proto string
	}{
		{"/proc/net/tcp", "tcp"},
		{"/proc/net/tcp6", "tcp6"},
	} {
		f, err := os.Open(src.path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		first := true
		for sc.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(sc.Text())
			if len(fields) < 10 {
				continue
			}
			// State "0A" == TCP_LISTEN
			if fields[3] != "0A" {
				continue
			}
			addr, port, ok := parseProcHexAddr(fields[1], src.proto == "tcp6")
			if !ok || port <= 0 {
				continue
			}
			socks = append(socks, rawSock{port: port, proto: src.proto, addr: addr, inode: fields[9]})
		}
		_ = f.Close()
	}
	if len(socks) == 0 {
		return []ListeningPort{}
	}

	// Build socket inode -> (pid, process name) map in one /proc pass.
	wantedInodes := make(map[string]bool, len(socks))
	for _, s := range socks {
		wantedInodes[s.inode] = true
	}
	type pidInfo struct {
		pid  int
		name string
	}
	inodeMap := make(map[string]pidInfo, len(socks))
	procEntries, _ := os.ReadDir("/proc")
	for _, ent := range procEntries {
		if !ent.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(ent.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join("/proc", ent.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		var procName string
		for _, fd := range fds {
			link, lErr := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if lErr != nil || !strings.HasPrefix(link, "socket:[") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]")
			if !wantedInodes[inode] {
				continue
			}
			if procName == "" {
				if b, err := os.ReadFile(filepath.Join("/proc", ent.Name(), "comm")); err == nil {
					procName = strings.TrimSpace(string(b))
				}
			}
			inodeMap[inode] = pidInfo{pid: pid, name: procName}
		}
	}

	selfPID := os.Getpid()
	seen := make(map[string]bool, len(socks))
	out := make([]ListeningPort, 0, len(socks))
	for _, s := range socks {
		pi := inodeMap[s.inode]
		dedupKey := fmt.Sprintf("%d:%d:%s", s.port, pi.pid, s.addr)
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		out = append(out, ListeningPort{
			Port:     s.port,
			Protocol: s.proto,
			Address:  s.addr,
			PID:      pi.pid,
			Process:  pi.name,
			IsSelf:   pi.pid == selfPID && selfPID > 0,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		return out[i].PID < out[j].PID
	})
	return out
}

func parseProcHexAddr(raw string, isV6 bool) (string, int, bool) {
	parts := strings.Split(raw, ":")
	if len(parts) != 2 {
		return "", 0, false
	}
	port64, err := strconv.ParseInt(parts[1], 16, 32)
	if err != nil {
		return "", 0, false
	}
	addrBytes, err := hex.DecodeString(parts[0])
	if err != nil {
		return "*", int(port64), true
	}
	if !isV6 && len(addrBytes) == 4 {
		// /proc/net/tcp stores IPv4 in little-endian host byte order on x86/arm64.
		ip := net.IPv4(addrBytes[3], addrBytes[2], addrBytes[1], addrBytes[0])
		return ip.String(), int(port64), true
	}
	if isV6 && len(addrBytes) == 16 {
		// /proc/net/tcp6 stores four 32-bit words in little-endian.
		be := make([]byte, 16)
		for w := 0; w < 4; w++ {
			base := w * 4
			be[base+0] = addrBytes[base+3]
			be[base+1] = addrBytes[base+2]
			be[base+2] = addrBytes[base+1]
			be[base+3] = addrBytes[base+0]
		}
		return net.IP(be).String(), int(port64), true
	}
	return "*", int(port64), true
}

// --- macOS lsof Fallback ---

func scanDarwinLsof(ctx context.Context) ([]ListeningPort, error) {
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	outBytes, err := exec.CommandContext(c, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-F", "pcn").Output()
	if err != nil && len(outBytes) == 0 {
		return []ListeningPort{}, nil
	}
	selfPID := os.Getpid()
	var out []ListeningPort
	seen := map[string]bool{}
	curPID := 0
	curProc := ""
	for _, line := range strings.Split(string(outBytes), "\n") {
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			curPID, _ = strconv.Atoi(line[1:])
		case 'c':
			curProc = strings.TrimSpace(line[1:])
		case 'n':
			addrPort := strings.TrimSpace(line[1:])
			idx := strings.LastIndex(addrPort, ":")
			if idx < 0 {
				continue
			}
			port, err := strconv.Atoi(addrPort[idx+1:])
			if err != nil || port <= 0 {
				continue
			}
			addr := strings.Trim(addrPort[:idx], "[]")
			key := fmt.Sprintf("%d:%d:%s", port, curPID, addr)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, ListeningPort{
				Port:     port,
				Protocol: "tcp",
				Address:  addr,
				PID:      curPID,
				Process:  curProc,
				IsSelf:   curPID == selfPID,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out, nil
}

// --- Windows netstat Fallback ---

func scanWindowsNetstat(ctx context.Context) ([]ListeningPort, error) {
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	outBytes, err := exec.CommandContext(c, "netstat", "-ano", "-p", "tcp").Output()
	if err != nil && len(outBytes) == 0 {
		return []ListeningPort{}, nil
	}
	selfPID := os.Getpid()
	var out []ListeningPort
	seen := map[string]bool{}
	for _, line := range strings.Split(string(outBytes), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || !strings.EqualFold(fields[3], "LISTENING") {
			continue
		}
		addrPort := fields[1]
		idx := strings.LastIndex(addrPort, ":")
		if idx < 0 {
			continue
		}
		port, err := strconv.Atoi(addrPort[idx+1:])
		if err != nil || port <= 0 {
			continue
		}
		pid, _ := strconv.Atoi(fields[4])
		addr := strings.Trim(addrPort[:idx], "[]")
		key := fmt.Sprintf("%d:%d:%s", port, pid, addr)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ListeningPort{
			Port:     port,
			Protocol: strings.ToLower(fields[0]),
			Address:  addr,
			PID:      pid,
			IsSelf:   pid == selfPID,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out, nil
}
