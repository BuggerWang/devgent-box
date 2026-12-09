package sshconn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/pkg/sftp"
)

const (
	maxSFTPTransferBytes = 512 * 1024 * 1024 // 512 MB cap for zero-token path-based SFTP upload/download
	maxSFTPWriteBytes    = 2 * 1024 * 1024   // 2 MB cap for inline text write_file
)

type RemoteFileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"mod_time"`
}

type SFTPTransferResult struct {
	Direction  string `json:"direction"` // upload | download
	LocalPath  string `json:"local_path"`
	RemotePath string `json:"remote_path"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
	DurationMs int64  `json:"duration_ms"`
}

type SFTPWriteResult struct {
	RemotePath string `json:"remote_path"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
	BackupPath string `json:"backup_path,omitempty"`
	DurationMs int64  `json:"duration_ms"`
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

// verifyRemoteParentSandbox resolves the nearest existing remote ancestor directory
// to verify it does not symlink-escape outside host.AllowedRoots.
func verifyRemoteParentSandbox(sc *sftp.Client, cleanRemote string, allowedRoots []string) error {
	if len(allowedRoots) == 0 {
		return nil
	}
	cur := path.Dir(cleanRemote)
	for cur != "" && cur != "." {
		if realDir, err := sc.RealPath(cur); err == nil && realDir != "" {
			if _, vErr := policy.ValidateAllowedPath(realDir, allowedRoots); vErr != nil {
				return fmt.Errorf("symlink target blocked: %w", vErr)
			}
			return nil
		}
		if cur == "/" {
			break
		}
		cur = path.Dir(cur)
	}
	return nil
}

// SFTPUpload streams a local file directly to a remote SFTP path (zero LLM token bloat).
// Requires host.ReadOnly == false (or caller-verified write permission) and enforces both
// local credential protection and remote allowedRoots + symlink sandboxing.
func (m *Manager) SFTPUpload(ctx context.Context, host *store.SSHHost, localPath, remotePath string, overwrite bool) (SFTPTransferResult, error) {
	start := time.Now()
	cleanLocal, err := policy.ValidateSafeLocalPath(localPath)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	cleanRemote, err := policy.ValidateSafeRemoteFile(remotePath, host.AllowedRoots)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	st, err := os.Stat(cleanLocal)
	if err != nil {
		return SFTPTransferResult{}, fmt.Errorf("stat local file: %w", err)
	}
	if st.IsDir() {
		return SFTPTransferResult{}, fmt.Errorf("local path %q is a directory (archive it as .tar.gz/.zip before uploading)", cleanLocal)
	}
	if st.Size() > maxSFTPTransferBytes {
		return SFTPTransferResult{}, fmt.Errorf("local file size %d exceeds %d MB upload limit", st.Size(), maxSFTPTransferBytes/(1024*1024))
	}

	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	defer release()

	client, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	defer client.Close()

	sc, err := sftp.NewClient(client.Client)
	if err != nil {
		return SFTPTransferResult{}, fmt.Errorf("init sftp: %w", err)
	}
	defer sc.Close()

	if err := verifyRemoteParentSandbox(sc, cleanRemote, host.AllowedRoots); err != nil {
		return SFTPTransferResult{}, err
	}
	if existing, statErr := sc.Stat(cleanRemote); statErr == nil {
		if existing.IsDir() {
			cleanRemote = path.Join(cleanRemote, filepath.Base(cleanLocal))
			if _, vErr := policy.ValidateSafeRemoteFile(cleanRemote, host.AllowedRoots); vErr != nil {
				return SFTPTransferResult{}, vErr
			}
			if _, err2 := sc.Stat(cleanRemote); err2 == nil && !overwrite {
				return SFTPTransferResult{}, fmt.Errorf("remote file %q already exists (set overwrite=true to replace)", cleanRemote)
			}
		} else if !overwrite {
			return SFTPTransferResult{}, fmt.Errorf("remote file %q already exists (set overwrite=true to replace)", cleanRemote)
		}
		if realTarget, rErr := sc.RealPath(cleanRemote); rErr == nil && realTarget != "" {
			if _, vErr := policy.ValidateSafeRemoteFile(realTarget, host.AllowedRoots); vErr != nil {
				return SFTPTransferResult{}, fmt.Errorf("symlink target blocked: %w", vErr)
			}
		}
	}

	if parent := path.Dir(cleanRemote); parent != "" && parent != "/" && parent != "." {
		if err := sc.MkdirAll(parent); err != nil {
			return SFTPTransferResult{}, fmt.Errorf("create remote dir %q: %w", parent, err)
		}
		if err := verifyRemoteParentSandbox(sc, cleanRemote, host.AllowedRoots); err != nil {
			return SFTPTransferResult{}, err
		}
	}

	src, err := os.Open(cleanLocal)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	defer src.Close()

	dst, err := sc.OpenFile(cleanRemote, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return SFTPTransferResult{}, fmt.Errorf("open remote file %q: %w", cleanRemote, err)
	}
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(dst, hasher), io.LimitReader(src, maxSFTPTransferBytes+1))
	closeErr := dst.Close()
	if copyErr != nil {
		return SFTPTransferResult{}, fmt.Errorf("upload failed: %w", copyErr)
	}
	if closeErr != nil {
		return SFTPTransferResult{}, fmt.Errorf("close remote file: %w", closeErr)
	}
	if n > maxSFTPTransferBytes {
		return SFTPTransferResult{}, fmt.Errorf("file exceeded %d MB upload limit", maxSFTPTransferBytes/(1024*1024))
	}
	return SFTPTransferResult{
		Direction:  "upload",
		LocalPath:  cleanLocal,
		RemotePath: cleanRemote,
		Bytes:      n,
		SHA256:     hex.EncodeToString(hasher.Sum(nil)),
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

// SFTPDownload streams a remote SFTP file directly to a local disk path (zero LLM token bloat).
// Safe on read-only hosts; enforces remote allowedRoots + sensitive file blocklist and local path protection.
func (m *Manager) SFTPDownload(ctx context.Context, host *store.SSHHost, remotePath, localPath string, overwrite bool) (SFTPTransferResult, error) {
	start := time.Now()
	cleanRemote, err := policy.ValidateSafeRemoteFile(remotePath, host.AllowedRoots)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	cleanLocal, err := policy.ValidateSafeLocalPath(localPath)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	if st, statErr := os.Stat(cleanLocal); statErr == nil {
		if st.IsDir() {
			cleanLocal = filepath.Join(cleanLocal, path.Base(cleanRemote))
			if _, vErr := policy.ValidateSafeLocalPath(cleanLocal); vErr != nil {
				return SFTPTransferResult{}, vErr
			}
			if _, err2 := os.Stat(cleanLocal); err2 == nil && !overwrite {
				return SFTPTransferResult{}, fmt.Errorf("local file %q already exists (set overwrite=true to replace)", cleanLocal)
			}
		} else if !overwrite {
			return SFTPTransferResult{}, fmt.Errorf("local file %q already exists (set overwrite=true to replace)", cleanLocal)
		}
	}

	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	defer release()

	client, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	defer client.Close()

	sc, err := sftp.NewClient(client.Client)
	if err != nil {
		return SFTPTransferResult{}, fmt.Errorf("init sftp: %w", err)
	}
	defer sc.Close()

	if realRemote, rErr := sc.RealPath(cleanRemote); rErr == nil && realRemote != "" {
		if _, vErr := policy.ValidateSafeRemoteFile(realRemote, host.AllowedRoots); vErr != nil {
			return SFTPTransferResult{}, fmt.Errorf("symlink target blocked: %w", vErr)
		}
	}
	rst, err := sc.Stat(cleanRemote)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	if rst.IsDir() {
		return SFTPTransferResult{}, fmt.Errorf("remote path %q is a directory (only regular files can be downloaded)", cleanRemote)
	}
	if rst.Size() > maxSFTPTransferBytes {
		return SFTPTransferResult{}, fmt.Errorf("remote file size %d exceeds %d MB download limit", rst.Size(), maxSFTPTransferBytes/(1024*1024))
	}

	if err := os.MkdirAll(filepath.Dir(cleanLocal), 0o755); err != nil {
		return SFTPTransferResult{}, fmt.Errorf("create local dir: %w", err)
	}
	src, err := sc.Open(cleanRemote)
	if err != nil {
		return SFTPTransferResult{}, err
	}
	defer src.Close()

	tmpPath := cleanLocal + ".dgb-download.tmp"
	dst, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return SFTPTransferResult{}, fmt.Errorf("create local temp file: %w", err)
	}
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(dst, hasher), io.LimitReader(src, maxSFTPTransferBytes+1))
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			return SFTPTransferResult{}, fmt.Errorf("download failed: %w", copyErr)
		}
		return SFTPTransferResult{}, closeErr
	}
	if n > maxSFTPTransferBytes {
		_ = os.Remove(tmpPath)
		return SFTPTransferResult{}, fmt.Errorf("remote file exceeded %d MB download limit", maxSFTPTransferBytes/(1024*1024))
	}
	if err := os.Rename(tmpPath, cleanLocal); err != nil {
		_ = os.Remove(tmpPath)
		return SFTPTransferResult{}, fmt.Errorf("finalize local file: %w", err)
	}
	return SFTPTransferResult{
		Direction:  "download",
		LocalPath:  cleanLocal,
		RemotePath: cleanRemote,
		Bytes:      n,
		SHA256:     hex.EncodeToString(hasher.Sum(nil)),
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

// SFTPWriteFile writes text content to a remote file inside allowedRoots with optional .bak backup.
func (m *Manager) SFTPWriteFile(ctx context.Context, host *store.SSHHost, remotePath, content string, backup bool) (SFTPWriteResult, error) {
	start := time.Now()
	cleanRemote, err := policy.ValidateSafeRemoteFile(remotePath, host.AllowedRoots)
	if err != nil {
		return SFTPWriteResult{}, err
	}
	data := []byte(content)
	if len(data) > maxSFTPWriteBytes {
		return SFTPWriteResult{}, fmt.Errorf("content size %d exceeds %d MB write_file limit (save locally and use upload for large files)", len(data), maxSFTPWriteBytes/(1024*1024))
	}

	release, err := m.acquireSlot(ctx, host.ID)
	if err != nil {
		return SFTPWriteResult{}, err
	}
	defer release()

	client, _, err := m.AcquirePooled(ctx, host)
	if err != nil {
		return SFTPWriteResult{}, err
	}
	defer client.Close()

	sc, err := sftp.NewClient(client.Client)
	if err != nil {
		return SFTPWriteResult{}, fmt.Errorf("init sftp: %w", err)
	}
	defer sc.Close()

	if err := verifyRemoteParentSandbox(sc, cleanRemote, host.AllowedRoots); err != nil {
		return SFTPWriteResult{}, err
	}

	var backupPath string
	if existing, statErr := sc.Stat(cleanRemote); statErr == nil {
		if existing.IsDir() {
			return SFTPWriteResult{}, errors.New("target remote path is a directory")
		}
		if realTarget, rErr := sc.RealPath(cleanRemote); rErr == nil && realTarget != "" {
			if _, vErr := policy.ValidateSafeRemoteFile(realTarget, host.AllowedRoots); vErr != nil {
				return SFTPWriteResult{}, fmt.Errorf("symlink target blocked: %w", vErr)
			}
		}
		if backup && existing.Size() <= 10*1024*1024 {
			if oldF, oErr := sc.Open(cleanRemote); oErr == nil {
				bakTarget := cleanRemote + ".bak"
				if bakF, bErr := sc.OpenFile(bakTarget, os.O_WRONLY|os.O_CREATE|os.O_TRUNC); bErr == nil {
					_, cpErr := io.Copy(bakF, oldF)
					_ = bakF.Close()
					if cpErr == nil {
						backupPath = bakTarget
					}
				}
				_ = oldF.Close()
			}
		}
	}

	if parent := path.Dir(cleanRemote); parent != "" && parent != "/" && parent != "." {
		if err := sc.MkdirAll(parent); err != nil {
			return SFTPWriteResult{}, fmt.Errorf("create remote dir %q: %w", parent, err)
		}
		if err := verifyRemoteParentSandbox(sc, cleanRemote, host.AllowedRoots); err != nil {
			return SFTPWriteResult{}, err
		}
	}

	dst, err := sc.OpenFile(cleanRemote, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return SFTPWriteResult{}, fmt.Errorf("open remote file %q: %w", cleanRemote, err)
	}
	if _, err := dst.Write(data); err != nil {
		_ = dst.Close()
		return SFTPWriteResult{}, fmt.Errorf("write remote file: %w", err)
	}
	if err := dst.Close(); err != nil {
		return SFTPWriteResult{}, fmt.Errorf("close remote file: %w", err)
	}
	sum := sha256.Sum256(data)
	return SFTPWriteResult{
		RemotePath: cleanRemote,
		Bytes:      int64(len(data)),
		SHA256:     hex.EncodeToString(sum[:]),
		BackupPath: backupPath,
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}
