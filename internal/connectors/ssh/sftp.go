package sshconn

import (
	"context"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/pkg/sftp"
)

type RemoteFileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"mod_time"`
}

func (m *Manager) SFTPList(ctx context.Context, host *store.SSHHost, dir string) ([]RemoteFileEntry, error) {
	cleanDir, err := policy.ValidateAllowedPath(dir, host.AllowedRoots)
	if err != nil {
		return nil, err
	}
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

	sc, err := sftp.NewClient(client.Client)
	if err != nil {
		return nil, fmt.Errorf("init sftp: %w", err)
	}
	defer sc.Close()

	// Resolve symlinks on the remote side to prevent symlink escape outside allowedRoots
	if realDir, rErr := sc.RealPath(cleanDir); rErr == nil && realDir != "" {
		if _, vErr := policy.ValidateAllowedPath(realDir, host.AllowedRoots); vErr != nil {
			return nil, fmt.Errorf("symlink target blocked: %w", vErr)
		}
	}

	entries, err := sc.ReadDir(cleanDir)
	if err != nil {
		return nil, err
	}
	out := make([]RemoteFileEntry, 0, len(entries))
	for _, info := range entries {
		full := cleanDir + "/" + info.Name()
		if cleanDir == "/" {
			full = "/" + info.Name()
		}
		out = append(out, RemoteFileEntry{
			Name:    info.Name(),
			Path:    full,
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			Mode:    info.Mode().String(),
			ModTime: info.ModTime().Format("2006-01-02 15:04"),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// SFTPListDirs lists only subdirectories of dir for the local admin directory picker
// (e.g. configuring allowed_roots or project log_paths). It never returns or reads files.
func (m *Manager) SFTPListDirs(ctx context.Context, host *store.SSHHost, dir string) (string, []RemoteFileEntry, error) {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" {
		cleanDir = "/"
	}
	cleanDir = path.Clean(cleanDir)
	if !strings.HasPrefix(cleanDir, "/") {
		cleanDir = "/" + cleanDir
	}

	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return cleanDir, nil, err
	}
	defer release()

	client, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return cleanDir, nil, err
	}
	defer client.Close()

	sc, err := sftp.NewClient(client.Client)
	if err != nil {
		return cleanDir, nil, fmt.Errorf("init sftp: %w", err)
	}
	defer sc.Close()

	entries, err := sc.ReadDir(cleanDir)
	if err != nil {
		return cleanDir, nil, err
	}
	out := make([]RemoteFileEntry, 0, len(entries))
	for _, info := range entries {
		full := cleanDir + "/" + info.Name()
		if cleanDir == "/" {
			full = "/" + info.Name()
		}
		isDir := info.IsDir()
		if !isDir && info.Mode()&0o120000 != 0 {
			if st, statErr := sc.Stat(full); statErr == nil && st.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		out = append(out, RemoteFileEntry{
			Name:    info.Name(),
			Path:    full,
			IsDir:   true,
			Mode:    info.Mode().String(),
			ModTime: info.ModTime().Format("2006-01-02 15:04"),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return cleanDir, out, nil
}

func (m *Manager) SFTPReadFile(ctx context.Context, host *store.SSHHost, remotePath string, maxBytes int64) ([]byte, bool, error) {
	cleanPath, err := policy.ValidateSafeRemoteFile(remotePath, host.AllowedRoots)
	if err != nil {
		return nil, false, err
	}
	if maxBytes <= 0 || maxBytes > 2*1024*1024 {
		maxBytes = 256 * 1024
	}
	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return nil, false, err
	}
	defer release()

	client, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return nil, false, err
	}
	defer client.Close()

	sc, err := sftp.NewClient(client.Client)
	if err != nil {
		return nil, false, err
	}
	defer sc.Close()

	// Resolve symlinks to prevent symlink escape to /etc/shadow or .env
	if realPath, rErr := sc.RealPath(cleanPath); rErr == nil && realPath != "" {
		if _, vErr := policy.ValidateSafeRemoteFile(realPath, host.AllowedRoots); vErr != nil {
			return nil, false, fmt.Errorf("symlink target blocked: %w", vErr)
		}
	}

	f, err := sc.Open(cleanPath)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, false, err
	}
	truncated := int64(len(buf)) > maxBytes
	if truncated {
		buf = buf[:maxBytes]
	}
	if utf8.Valid(buf) {
		redacted, _ := policy.RedactSecrets(string(buf))
		buf = []byte(redacted)
	}
	return buf, truncated, nil
}
