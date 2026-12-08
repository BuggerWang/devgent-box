package api

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type fsDirEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsRepo  bool   `json:"is_repo"`
	VCSKind string `json:"vcs_kind,omitempty"`
}

type fsQuickRoot struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type fsListResponse struct {
	Current    string        `json:"current"`
	Parent     string        `json:"parent"`
	QuickRoots []fsQuickRoot `json:"quick_roots"`
	Dirs       []fsDirEntry  `json:"dirs"`
}

func (s *Server) handleFSList(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()

	target := strings.TrimSpace(r.URL.Query().Get("path"))
	if target == "" {
		if home != "" {
			// Prefer ~/project or ~/projects if present
			for _, cand := range []string{filepath.Join(home, "project"), filepath.Join(home, "projects"), filepath.Join(home, "workspace"), home} {
				if st, err := os.Stat(cand); err == nil && st.IsDir() {
					target = cand
					break
				}
			}
		}
		if target == "" {
			target = cwd
		}
	}
	if strings.HasPrefix(target, "~/") && home != "" {
		target = filepath.Join(home, target[2:])
	} else if target == "~" && home != "" {
		target = home
	}
	absPath, err := filepath.Abs(target)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || !info.IsDir() {
		writeErr(w, http.StatusBadRequest, "directory not found: "+absPath)
		return
	}

	entries, err := os.ReadDir(absPath)
	if err != nil {
		writeErr(w, http.StatusForbidden, "cannot read directory: "+err.Error())
		return
	}

	showHidden := r.URL.Query().Get("hidden") == "1"
	dirs := make([]fsDirEntry, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(absPath, name)
		isDir := e.IsDir()
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			if st, statErr := os.Stat(full); statErr == nil && st.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		vcs := detectQuickVCS(full)
		dirs = append(dirs, fsDirEntry{
			Name:    name,
			Path:    full,
			IsRepo:  vcs != "",
			VCSKind: vcs,
		})
	}
	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i].IsRepo != dirs[j].IsRepo {
			return dirs[i].IsRepo
		}
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})

	parent := filepath.Dir(absPath)
	if parent == absPath {
		parent = ""
	}

	quick := make([]fsQuickRoot, 0, 5)
	seen := map[string]bool{}
	addQuick := func(label, p string) {
		if p == "" || seen[p] {
			return
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			seen[p] = true
			quick = append(quick, fsQuickRoot{Label: label, Path: p})
		}
	}
	if home != "" {
		addQuick("主目录 (~)", home)
		addQuick("项目目录", filepath.Join(home, "project"))
		addQuick("Projects", filepath.Join(home, "projects"))
		addQuick("桌面", filepath.Join(home, "Desktop"))
	}
	addQuick("当前目录", cwd)
	if runtime.GOOS != "windows" {
		addQuick("根目录 (/)", "/")
	}

	writeJSON(w, http.StatusOK, fsListResponse{
		Current:    absPath,
		Parent:     parent,
		QuickRoots: quick,
		Dirs:       dirs,
	})
}

func detectQuickVCS(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return "git"
	}
	if _, err := os.Stat(filepath.Join(dir, ".svn")); err == nil {
		return "svn"
	}
	return ""
}

// handleFSPickDir tries to open the native OS folder chooser (kdialog / zenity / osascript / PowerShell).
// Returns {supported: false} gracefully when running headless so the UI falls back to the built-in browser.
func (s *Server) handleFSPickDir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		StartPath string `json:"start_path"`
	}
	_ = decodeJSON(r, &body)
	startDir := strings.TrimSpace(body.StartPath)
	if startDir == "" {
		startDir, _ = os.UserHomeDir()
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		script := `POSIX path of (choose folder with prompt "选择本地项目目录")`
		cmd = exec.CommandContext(ctx, "osascript", "-e", script)
	case "windows":
		ps := `Add-Type -AssemblyName System.Windows.Forms; $f = New-Object System.Windows.Forms.FolderBrowserDialog; if($f.ShowDialog() -eq 'OK'){ Write-Output $f.SelectedPath }`
		cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", ps)
	default:
		// Linux desktop: check DISPLAY / WAYLAND_DISPLAY and prefer kdialog (KDE) or zenity (GNOME)
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			writeJSON(w, http.StatusOK, map[string]any{"supported": false, "reason": "无图形桌面环境，请使用内置目录浏览器"})
			return
		}
		if p, err := exec.LookPath("kdialog"); err == nil {
			cmd = exec.CommandContext(ctx, p, "--getexistingdirectory", startDir, "--title", "选择本地项目目录")
		} else if p, err := exec.LookPath("zenity"); err == nil {
			cmd = exec.CommandContext(ctx, p, "--file-selection", "--directory", "--filename="+startDir+"/", "--title=选择本地项目目录")
		} else {
			writeJSON(w, http.StatusOK, map[string]any{"supported": false, "reason": "未检测到 kdialog/zenity，请使用内置目录浏览器"})
			return
		}
	}

	out, err := cmd.Output()
	if err != nil {
		// User cancelled dialog
		writeJSON(w, http.StatusOK, map[string]any{"supported": true, "cancelled": true})
		return
	}
	picked := strings.TrimSpace(string(out))
	if picked == "" {
		writeJSON(w, http.StatusOK, map[string]any{"supported": true, "cancelled": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"supported": true, "path": picked})
}
