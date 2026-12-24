package toolchain

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Spec describes a language/runtime toolchain mounted into a project environment.
type Spec struct {
	ID       string            `json:"id,omitempty"`
	Alias    string            `json:"alias"`
	Kind     string            `json:"kind"` // conda | venv | jdk | node | go | custom
	Version  string            `json:"version"`
	HomeDir  string            `json:"home_dir"`
	BinDir   string            `json:"bin_dir"`
	ExtraEnv map[string]string `json:"extra_env,omitempty"`
	Source   string            `json:"source"` // auto | manual
}

// Discover scans standard host locations and optional workspace directories for
// Conda environments, Python virtualenvs, JDKs, Node.js versions, and Go SDKs.
// It prioritizes zero-fork metadata files (pyvenv.cfg, conda-meta, JDK release, Go VERSION)
// so scanning completes in milliseconds without blocking.
func Discover(workspacePaths ...string) []Spec {
	home, _ := os.UserHomeDir()
	seenBin := make(map[string]struct{})
	out := make([]Spec, 0, 16)

	add := func(sp Spec) {
		bin := filepath.Clean(strings.TrimSpace(sp.BinDir))
		if bin == "" || bin == "." {
			return
		}
		if st, err := os.Stat(bin); err != nil || !st.IsDir() {
			return
		}
		if _, dup := seenBin[bin]; dup {
			return
		}
		seenBin[bin] = struct{}{}
		sp.BinDir = bin
		sp.HomeDir = filepath.Clean(strings.TrimSpace(sp.HomeDir))
		if sp.Source == "" {
			sp.Source = "auto"
		}
		out = append(out, sp)
	}

	// 1. Conda / Miniconda / Miniforge environments
	condaRoots := []string{}
	if cp := strings.TrimSpace(os.Getenv("CONDA_PREFIX")); cp != "" {
		// If CONDA_PREFIX points inside .../envs/<name>, include its parent root too
		if filepath.Base(filepath.Dir(cp)) == "envs" {
			condaRoots = append(condaRoots, filepath.Dir(filepath.Dir(cp)))
		}
		condaRoots = append(condaRoots, cp)
	}
	if home != "" {
		for _, sub := range []string{"anaconda3", "miniconda3", "miniforge3", "mambaforge", "opt/anaconda3", "opt/miniconda3"} {
			condaRoots = append(condaRoots, filepath.Join(home, sub))
		}
	}
	condaRoots = append(condaRoots, "/opt/anaconda3", "/opt/miniconda3", "/opt/miniforge3", "/opt/homebrew/Caskroom/miniforge/base")

	for _, root := range condaRoots {
		if st, err := os.Stat(root); err != nil || !st.IsDir() {
			continue
		}
		if ver := readCondaPythonVersion(root); ver != "" {
			add(Spec{
				Alias:   "conda:base (" + ver + ")",
				Kind:    "conda",
				Version: ver,
				HomeDir: root,
				BinDir:  condaBinDir(root),
			})
		}
		envsDir := filepath.Join(root, "envs")
		entries, err := os.ReadDir(envsDir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			envHome := filepath.Join(envsDir, ent.Name())
			ver := readCondaPythonVersion(envHome)
			if ver == "" {
				ver = "python"
			}
			alias := fmt.Sprintf("conda:%s (%s)", ent.Name(), ver)
			add(Spec{
				Alias:   alias,
				Kind:    "conda",
				Version: ver,
				HomeDir: envHome,
				BinDir:  condaBinDir(envHome),
			})
		}
	}

	// 2. Workspace & Poetry Python virtualenvs (.venv / venv)
	venvCandidates := make([]string, 0, 12)
	for _, ws := range workspacePaths {
		ws = strings.TrimSpace(ws)
		if ws == "" {
			continue
		}
		for _, sub := range []string{".venv", "venv", ".env"} {
			venvCandidates = append(venvCandidates, filepath.Join(ws, sub))
		}
	}
	if home != "" {
		for _, poetryDir := range []string{
			filepath.Join(home, ".cache", "pypoetry", "virtualenvs"),
			filepath.Join(home, "Library", "Caches", "pypoetry", "virtualenvs"),
		} {
			if entries, err := os.ReadDir(poetryDir); err == nil {
				for _, ent := range entries {
					if ent.IsDir() {
						venvCandidates = append(venvCandidates, filepath.Join(poetryDir, ent.Name()))
					}
				}
			}
		}
	}
	for _, vh := range venvCandidates {
		cfgPath := filepath.Join(vh, "pyvenv.cfg")
		if _, err := os.Stat(cfgPath); err != nil {
			continue
		}
		ver := parsePyVenvVersion(cfgPath)
		label := filepath.Base(vh)
		if label == ".venv" || label == "venv" {
			parent := filepath.Base(filepath.Dir(vh))
			label = parent + "/" + label
		}
		alias := "venv:" + label
		if ver != "" {
			alias = fmt.Sprintf("venv:%s (%s)", label, ver)
		}
		add(Spec{
			Alias:   alias,
			Kind:    "venv",
			Version: ver,
			HomeDir: vh,
			BinDir:  venvBinDir(vh),
		})
	}

	// 3. Java / JDK installations
	jdkHomes := make([]string, 0, 12)
	if jh := strings.TrimSpace(os.Getenv("JAVA_HOME")); jh != "" {
		jdkHomes = append(jdkHomes, jh)
	}
	for _, dir := range []string{"/usr/lib/jvm", "/Library/Java/JavaVirtualMachines"} {
		if entries, err := os.ReadDir(dir); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() {
					continue
				}
				cand := filepath.Join(dir, ent.Name())
				if macHome := filepath.Join(cand, "Contents", "Home"); isDir(macHome) {
					jdkHomes = append(jdkHomes, macHome)
				} else {
					jdkHomes = append(jdkHomes, cand)
				}
			}
		}
	}
	if home != "" {
		for _, dir := range []string{
			filepath.Join(home, ".sdkman", "candidates", "java"),
			filepath.Join(home, ".jdks"),
		} {
			if entries, err := os.ReadDir(dir); err == nil {
				for _, ent := range entries {
					if ent.IsDir() && ent.Name() != "current" {
						jdkHomes = append(jdkHomes, filepath.Join(dir, ent.Name()))
					}
				}
			}
		}
	}
	for _, jh := range jdkHomes {
		bin := filepath.Join(jh, "bin")
		if !hasExecFile(bin, "java") {
			continue
		}
		ver := parseJDKReleaseVersion(filepath.Join(jh, "release"))
		if ver == "" {
			ver = filepath.Base(jh)
		}
		add(Spec{
			Alias:   "jdk:" + ver,
			Kind:    "jdk",
			Version: ver,
			HomeDir: jh,
			BinDir:  bin,
		})
	}

	// 4. Node.js (nvm / fnm / volta / active PATH)
	if home != "" {
		if entries, err := os.ReadDir(filepath.Join(home, ".nvm", "versions", "node")); err == nil {
			for _, ent := range entries {
				if ent.IsDir() {
					nh := filepath.Join(home, ".nvm", "versions", "node", ent.Name())
					add(Spec{
						Alias:   "node:" + ent.Name() + " (nvm)",
						Kind:    "node",
						Version: strings.TrimPrefix(ent.Name(), "v"),
						HomeDir: nh,
						BinDir:  filepath.Join(nh, "bin"),
					})
				}
			}
		}
		for _, fnmBase := range []string{
			filepath.Join(home, ".local", "share", "fnm", "node-versions"),
			filepath.Join(home, ".fnm", "node-versions"),
		} {
			if entries, err := os.ReadDir(fnmBase); err == nil {
				for _, ent := range entries {
					if ent.IsDir() {
						nh := filepath.Join(fnmBase, ent.Name(), "installation")
						add(Spec{
							Alias:   "node:" + ent.Name() + " (fnm)",
							Kind:    "node",
							Version: strings.TrimPrefix(ent.Name(), "v"),
							HomeDir: nh,
							BinDir:  venvBinDir(nh),
						})
					}
				}
			}
		}
		if entries, err := os.ReadDir(filepath.Join(home, ".volta", "tools", "image", "node")); err == nil {
			for _, ent := range entries {
				if ent.IsDir() {
					nh := filepath.Join(home, ".volta", "tools", "image", "node", ent.Name())
					add(Spec{
						Alias:   "node:v" + ent.Name() + " (volta)",
						Kind:    "node",
						Version: ent.Name(),
						HomeDir: nh,
						BinDir:  venvBinDir(nh),
					})
				}
			}
		}
	}
	if nodeBin, err := exec.LookPath("node"); err == nil {
		if realNode, rErr := filepath.EvalSymlinks(nodeBin); rErr == nil {
			nodeBin = realNode
		}
		binDir := filepath.Dir(nodeBin)
		ver := strings.TrimPrefix(probeVersionQuick(nodeBin, "--version"), "v")
		alias := "node:system"
		if ver != "" {
			alias = "node:v" + ver
		}
		add(Spec{
			Alias:   alias,
			Kind:    "node",
			Version: ver,
			HomeDir: filepath.Dir(binDir),
			BinDir:  binDir,
		})
	}

	// 5. Go SDKs (GOROOT / /usr/local/go / ~/sdk/go* / PATH)
	goHomes := []string{}
	if gr := strings.TrimSpace(os.Getenv("GOROOT")); gr != "" {
		goHomes = append(goHomes, gr)
	}
	goHomes = append(goHomes, "/usr/local/go", "/opt/homebrew/opt/go/libexec")
	if home != "" {
		if entries, err := os.ReadDir(filepath.Join(home, "sdk")); err == nil {
			for _, ent := range entries {
				if ent.IsDir() && strings.HasPrefix(ent.Name(), "go") {
					goHomes = append(goHomes, filepath.Join(home, "sdk", ent.Name()))
				}
			}
		}
	}
	if goBin, err := exec.LookPath("go"); err == nil {
		if realGo, rErr := filepath.EvalSymlinks(goBin); rErr == nil {
			goBin = realGo
		}
		goHomes = append(goHomes, filepath.Dir(filepath.Dir(goBin)))
	}
	for _, gh := range goHomes {
		bin := filepath.Join(gh, "bin")
		if !hasExecFile(bin, "go") {
			continue
		}
		ver := parseGoVersionFile(filepath.Join(gh, "VERSION"))
		if ver == "" {
			ver = strings.TrimPrefix(probeVersionQuick(filepath.Join(bin, "go"), "env", "GOVERSION"), "go")
		}
		alias := "go:sdk"
		if ver != "" {
			alias = "go:" + ver
		}
		add(Spec{
			Alias:   alias,
			Kind:    "go",
			Version: ver,
			HomeDir: gh,
			BinDir:  bin,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Alias < out[j].Alias
	})
	return out
}

// ApplyToolchainsToEnv injects mounted toolchains into a process environment slice (`KEY=VAL`).
// Earlier toolchains in `chains` take higher PATH precedence, and standard language home
// variables (CONDA_PREFIX, VIRTUAL_ENV, JAVA_HOME, GOROOT) are set deterministically.
func ApplyToolchainsToEnv(baseEnv []string, chains []Spec) []string {
	if len(chains) == 0 {
		cp := make([]string, len(baseEnv))
		copy(cp, baseEnv)
		return cp
	}

	envMap := make(map[string]string, len(baseEnv)+8)
	keyOrder := make([]string, 0, len(baseEnv)+8)
	pathKey := "PATH"

	for _, kv := range baseEnv {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		k := kv[:idx]
		v := kv[idx+1:]
		if strings.EqualFold(k, "PATH") {
			pathKey = k
		}
		if _, exists := envMap[k]; !exists {
			keyOrder = append(keyOrder, k)
		}
		envMap[k] = v
	}

	setVar := func(k, v string) {
		if k == "" || v == "" {
			return
		}
		if _, exists := envMap[k]; !exists {
			keyOrder = append(keyOrder, k)
		}
		envMap[k] = v
	}

	prependBins := make([]string, 0, len(chains))
	for _, tc := range chains {
		if bin := strings.TrimSpace(tc.BinDir); bin != "" {
			prependBins = append(prependBins, bin)
		}
		home := strings.TrimSpace(tc.HomeDir)
		switch strings.ToLower(strings.TrimSpace(tc.Kind)) {
		case "conda":
			if home != "" {
				setVar("CONDA_PREFIX", home)
				setVar("CONDA_DEFAULT_ENV", filepath.Base(home))
			}
		case "venv":
			if home != "" {
				setVar("VIRTUAL_ENV", home)
			}
		case "jdk":
			if home != "" {
				setVar("JAVA_HOME", home)
			}
		case "go":
			if home != "" {
				setVar("GOROOT", home)
			}
		}
		for ek, ev := range tc.ExtraEnv {
			setVar(strings.TrimSpace(ek), ev)
		}
	}

	if len(prependBins) > 0 {
		existingPath := envMap[pathKey]
		joined := strings.Join(prependBins, string(os.PathListSeparator))
		if existingPath != "" {
			joined = joined + string(os.PathListSeparator) + existingPath
		}
		setVar(pathKey, joined)
	}

	res := make([]string, 0, len(keyOrder))
	for _, k := range keyOrder {
		res = append(res, k+"="+envMap[k])
	}
	return res
}

func condaBinDir(envHome string) string {
	if runtime.GOOS == "windows" {
		scripts := filepath.Join(envHome, "Scripts")
		if isDir(scripts) {
			return scripts
		}
	}
	return filepath.Join(envHome, "bin")
}

func venvBinDir(envHome string) string {
	if runtime.GOOS == "windows" {
		scripts := filepath.Join(envHome, "Scripts")
		if isDir(scripts) {
			return scripts
		}
	}
	if bin := filepath.Join(envHome, "bin"); isDir(bin) {
		return bin
	}
	return envHome
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func hasExecFile(binDir, name string) bool {
	cand := filepath.Join(binDir, name)
	if runtime.GOOS == "windows" {
		cand += ".exe"
	}
	st, err := os.Stat(cand)
	return err == nil && !st.IsDir()
}

func readCondaPythonVersion(envHome string) string {
	metaDir := filepath.Join(envHome, "conda-meta")
	matches, err := filepath.Glob(filepath.Join(metaDir, "python-[0-9]*.json"))
	if err != nil || len(matches) == 0 {
		return ""
	}
	for _, m := range matches {
		base := filepath.Base(m)
		// Skip python-abi / python-dateutil / python-fastjsonschema etc.
		rest := strings.TrimPrefix(base, "python-")
		if len(rest) == 0 || rest[0] < '0' || rest[0] > '9' {
			continue
		}
		raw, rErr := os.ReadFile(m)
		if rErr != nil {
			continue
		}
		var doc struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &doc) == nil && doc.Name == "python" && doc.Version != "" {
			return doc.Version
		}
	}
	return ""
}

func parsePyVenvVersion(cfgPath string) string {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(parts[0]))
		v := strings.TrimSpace(parts[1])
		if (k == "version" || k == "version_info") && v != "" {
			return v
		}
	}
	return ""
}

func parseJDKReleaseVersion(releasePath string) string {
	raw, err := os.ReadFile(releasePath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "JAVA_VERSION=") {
			val := strings.TrimPrefix(line, "JAVA_VERSION=")
			return strings.Trim(val, `"' `)
		}
	}
	return ""
}

func parseGoVersionFile(verPath string) string {
	raw, err := os.ReadFile(verPath)
	if err != nil {
		return ""
	}
	firstLine := strings.TrimSpace(strings.Split(string(raw), "\n")[0])
	return strings.TrimPrefix(firstLine, "go")
}

func probeVersionQuick(bin string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil {
		return ""
	}
	first := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return first
}
