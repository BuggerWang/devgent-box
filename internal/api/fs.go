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

type fsFileEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int64  `json:"size"`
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
	Files      []fsFileEntry `json:"files,omitempty"`
}

func resolveFSStartDir(raw, home, cwd string, fallbackToParent bool) string {
	target := strings.TrimSpace(raw)
	if target == "" {
		if home != "" {
			for _, cand := range []string{filepath.Join(home, "project"), filepath.Join(home, "projects"), filepath.Join(home, "workspace"), home} {
				if st, err := os.Stat(cand); err == nil && st.IsDir() {
					return cand
				}
			}
		}
		return cwd
	}
	if strings.HasPrefix(target, "~/") && home != "" {
		target = filepath.Join(home, target[2:])
	} else if target == "~" && home != "" {
		target = home
	}
	absPath, err := filepath.Abs(target)
	if err != nil {
		return target
	}
	if st, statErr := os.Stat(absPath); statErr == nil {
		if st.IsDir() {
			return absPath
		}
		if fallbackToParent {
			return filepath.Dir(absPath)
		}
		return absPath
	}
	if fallbackToParent {
		parent := filepath.Dir(absPath)
		if st, pErr := os.Stat(parent); pErr == nil && st.IsDir() {
			return parent
		}
		if home != "" {
			return home
		}
	}
	return absPath
}

func (s *Server) handleFSList(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()

	includeFiles := r.URL.Query().Get("include_files") == "1"
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	target := resolveFSStartDir(rawPath, home, cwd, includeFiles)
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
	var files []fsFileEntry
	if includeFiles {
		files = make([]fsFileEntry, 0, len(entries))
	}
	for _, e := range entries {
		name := e.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(absPath, name)
		isDir := e.IsDir()
		var fileSize int64
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			if st, statErr := os.Stat(full); statErr == nil {
				if st.IsDir() {
					isDir = true
				} else if includeFiles {
					fileSize = st.Size()
				}
			}
		} else if !isDir && includeFiles {
			if fi, fiErr := e.Info(); fiErr == nil {
				fileSize = fi.Size()
			}
		}
		if isDir {
			vcs := detectQuickVCS(full)
			dirs = append(dirs, fsDirEntry{
				Name:    name,
				Path:    full,
				IsRepo:  vcs != "",
				VCSKind: vcs,
			})
			continue
		}
		if includeFiles {
			files = append(files, fsFileEntry{
				Name: name,
				Path: full,
				Size: fileSize,
			})
		}
	}
	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i].IsRepo != dirs[j].IsRepo {
			return dirs[i].IsRepo
		}
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})
	if includeFiles {
		sort.Slice(files, func(i, j int) bool {
			return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
		})
	}

	parent := filepath.Dir(absPath)
	if parent == absPath {
		parent = ""
	}

	quick := make([]fsQuickRoot, 0, 6)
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
		if includeFiles {
			addQuick("SSH 密钥 (~/.ssh)", filepath.Join(home, ".ssh"))
		}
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
		Files:      files,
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

// handleFSPickFile tries to open the native OS file chooser (kdialog / zenity / osascript / PowerShell).
// Returns {supported: false} gracefully when running headless so the UI falls back to the built-in browser.
func (s *Server) handleFSPickFile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		StartPath string `json:"start_path"`
		Title     string `json:"title"`
	}
	_ = decodeJSON(r, &body)
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	startDir := resolveFSStartDir(body.StartPath, home, cwd, true)
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = "选择本地文件"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		safeTitle := strings.ReplaceAll(title, `"`, `\"`)
		script := `POSIX path of (choose file with prompt "` + safeTitle + `")`
		if startDir != "" {
			safeDir := strings.ReplaceAll(startDir, `"`, `\"`)
			script = `POSIX path of (choose file with prompt "` + safeTitle + `" default location POSIX file "` + safeDir + `")`
		}
		cmd = exec.CommandContext(ctx, "osascript", "-e", script)
	case "windows":
		safeDir := strings.ReplaceAll(startDir, `'`, `''`)
		safeTitle := strings.ReplaceAll(title, `'`, `''`)
		ps := `Add-Type -AssemblyName System.Windows.Forms; $f = New-Object System.Windows.Forms.OpenFileDialog; $f.Title = '` + safeTitle + `'; if(Test-Path '` + safeDir + `'){ $f.InitialDirectory = '` + safeDir + `' }; if($f.ShowDialog() -eq 'OK'){ Write-Output $f.FileName }`
		cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", ps)
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			writeJSON(w, http.StatusOK, map[string]any{"supported": false, "reason": "无图形桌面环境，请使用内置文件浏览器"})
			return
		}
		if p, err := exec.LookPath("kdialog"); err == nil {
			cmd = exec.CommandContext(ctx, p, "--getopenfilename", startDir, "--title", title)
		} else if p, err := exec.LookPath("zenity"); err == nil {
			cmd = exec.CommandContext(ctx, p, "--file-selection", "--filename="+startDir+"/", "--title="+title)
		} else {
			writeJSON(w, http.StatusOK, map[string]any{"supported": false, "reason": "未检测到 kdialog/zenity，请使用内置文件浏览器"})
			return
		}
	}

	out, err := cmd.Output()
	if err != nil {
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
