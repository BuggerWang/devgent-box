package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sshconn "github.com/BuggerWang/devgent-box/internal/connectors/ssh"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

// projectHostMetrics returns the full HostMetricPoint when focus is empty, or a token-saving projected view
// containing only requested slices (summary | cpu | memory | disk | network | procs | ports).
func projectHostMetrics(m sshconn.HostMetricPoint, focusRaw string) any {
	raw := strings.TrimSpace(focusRaw)
	if raw == "" {
		return m
	}
	parts := strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool {
		return r == ',' || r == '|' || r == ' ' || r == ';'
	})
	want := map[string]bool{}
	for _, p := range parts {
		want[p] = true
	}
	if len(want) == 0 || want["all"] {
		return m
	}

	out := map[string]any{
		"ts":       m.Timestamp,
		"hostname": m.Hostname,
		"focus":    parts,
	}
	if want["summary"] {
		out["cpu_percent"] = m.CPUPercent
		out["mem_percent"] = m.MemPercent
		out["mem_used_gb"] = m.MemUsedGB
		out["mem_total_gb"] = m.MemTotalGB
		out["disk_percent"] = m.DiskPercent
		out["disk_used_gb"] = m.DiskUsedGB
		out["disk_total_gb"] = m.DiskTotalGB
		out["load_avg"] = m.LoadAvg
		out["uptime"] = m.Uptime
		out["proc_total"] = m.ProcTotal
		out["port_count"] = len(m.Ports)
	}
	if want["cpu"] {
		out["cpu_percent"] = m.CPUPercent
		out["cpu_user"] = m.CPUUser
		out["cpu_sys"] = m.CPUSys
		out["cpu_iowait"] = m.CPUIOWait
		out["cores"] = m.Cores
		out["load_avg"] = m.LoadAvg
	}
	if want["memory"] || want["mem"] {
		out["mem_percent"] = m.MemPercent
		out["mem_used_gb"] = m.MemUsedGB
		out["mem_total_gb"] = m.MemTotalGB
		out["mem_cached_gb"] = m.MemCachedGB
		out["swap_used_gb"] = m.SwapUsedGB
		out["swap_total_gb"] = m.SwapTotalGB
		out["swap_percent"] = m.SwapPercent
	}
	if want["disk"] || want["disks"] {
		out["disk_percent"] = m.DiskPercent
		out["disk_used_gb"] = m.DiskUsedGB
		out["disk_total_gb"] = m.DiskTotalGB
		out["disks"] = m.Disks
	}
	if want["network"] || want["net"] {
		out["net_rx_kbps"] = m.NetRxKBps
		out["net_tx_kbps"] = m.NetTxKBps
		out["tcp_established"] = m.TCPEstablished
		out["tcp_time_wait"] = m.TCPTimeWait
	}
	if want["procs"] || want["top_procs"] || want["top_processes"] || want["processes"] {
		out["proc_total"] = m.ProcTotal
		out["top_procs"] = m.TopProcs
	}
	if want["ports"] || want["port"] {
		out["ports"] = m.Ports
	}
	return out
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

func (s *Server) registerOpsTools() {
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
		Description: "Collect live CPU, memory, disk, ports, and top processes from an SSH host. Pass focus (e.g. \"summary\", \"disk,ports\", \"cpu,procs\") to trim output tokens.",
		InputSchema: objSchema(map[string]any{
			"cwd":   prop("string", "Optional project directory"),
			"env":   prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"host":  prop("string", "Optional SSH host alias"),
			"focus": prop("string", "Optional comma-separated slices: summary | cpu | memory | disk | network | procs | ports"),
		}),
		Visible: func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			h := route.Host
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
			payload := projectHostMetrics(res.Current, argStr(c.Args, "focus"))
			return ToolResult{
				Data:           payload,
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
			"env":        prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"host":       prop("string", "Optional SSH host alias"),
			"command":    prop("string", "Shell command to run"),
			"background": prop("boolean", "Run asynchronously for long tasks and return job_id"),
		}, "command"),
		Visible: func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			cmd := argStr(c.Args, "command")
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			h := route.Host
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			if gErr := policy.CheckGate(route.Guardrail.HostExec, "ssh_exec", route.EnvSlug); gErr != nil {
				return ToolResult{Target: h.Alias, Denied: true, PrivacySummary: "blocked: env guardrail"}, gErr
			}
			effectiveReadOnly := (h.ReadOnly && c.Token.Scopes.SSHReadOnly) || route.Guardrail.FSWrite != policy.GateAllow || route.Guardrail.DataMutate == policy.GateDeny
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
			"env":  prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"host": prop("string", "Optional SSH host alias"),
			"path": prop("string", "Absolute remote directory path inside allowedRoots"),
		}, "path"),
		Annotations: readOnlyHints("List Remote Directory (SFTP)"),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			dir := argStr(c.Args, "path")
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			h := route.Host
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
			"env":  prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"host": prop("string", "Optional SSH host alias"),
			"path": prop("string", "Absolute remote file path inside allowedRoots"),
		}, "path"),
		Annotations: readOnlyHints("Read Remote File (SFTP)"),
		Visible:     func(sc policy.Scopes) bool { return len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			rpath := argStr(c.Args, "path")
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			h := route.Host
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
			"env":        prop("string", "Optional workspace environment slug (defaults to active environment)"),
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
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			h := route.Host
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
			"env":        prop("string", "Optional workspace environment slug (defaults to active environment)"),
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
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			h := route.Host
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
			if gErr := policy.CheckGate(route.Guardrail.FSWrite, "ssh_upload", route.EnvSlug); gErr != nil {
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: "blocked: env guardrail"}, gErr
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
			"env":     prop("string", "Optional workspace environment slug (defaults to active environment)"),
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
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			h := route.Host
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
			if gErr := policy.CheckGate(route.Guardrail.FSWrite, "ssh_write_file", route.EnvSlug); gErr != nil {
				return ToolResult{Target: h.Alias + ":" + rpath, Denied: true, PrivacySummary: "blocked: env guardrail"}, gErr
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
			"env":  prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"host": prop("string", "Optional SSH host alias"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.DockerRead && len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			h := route.Host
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
			"env":       prop("string", "Optional workspace environment slug (defaults to active environment)"),
			"host":      prop("string", "Optional SSH host alias"),
			"container": prop("string", "Optional container name (auto-selected when project binds 1 container)"),
			"tail":      prop("integer", "Number of lines (default 100)"),
		}),
		Visible: func(sc policy.Scopes) bool { return sc.DockerRead && len(sc.SSHAliases) > 0 },
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			alias := argStr(c.Args, "host")
			container := argStr(c.Args, "container")
			route, rErr := s.resolveEnvSSHRoute(c, alias)
			if rErr != nil {
				return ToolResult{Target: alias}, rErr
			}
			h := route.Host
			if container == "" && len(route.MountCfg.Containers) > 0 {
				container = route.MountCfg.Containers[0]
			}
			if container == "" {
				return ToolResult{Target: h.Alias}, errors.New("container name is required (or bind a container to this project)")
			}
			if !c.Token.Scopes.AllowsSSH(h.Alias) {
				return ToolResult{Target: h.Alias, Denied: true}, fmt.Errorf("token scope denies host %q", h.Alias)
			}
			tail := argInt(c.Args, "tail", 100)
			if route.Guardrail.LogMaxLines > 0 && tail > route.Guardrail.LogMaxLines {
				tail = route.Guardrail.LogMaxLines
			}
			out, err := s.ssh.DockerLogs(ctx, h, container, tail)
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
}
