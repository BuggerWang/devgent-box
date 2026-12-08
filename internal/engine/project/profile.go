package project

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type ScriptSuggestion struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	WorkDir string `json:"work_dir,omitempty"`
	Port    int    `json:"port,omitempty"`
	Source  string `json:"source"`
}

type ComposeService struct {
	Name  string   `json:"name"`
	Image string   `json:"image,omitempty"`
	Ports []string `json:"ports,omitempty"`
}

type Profile struct {
	RootPath        string             `json:"root_path"`
	Languages       []string           `json:"languages"`
	Frameworks      []string           `json:"frameworks"`
	PackageManagers []string           `json:"package_managers"`
	KeyFiles        []string           `json:"key_files"`
	Scripts         []ScriptSuggestion `json:"scripts"`
	ExposedPorts    []int              `json:"exposed_ports"`
	ComposeServices []ComposeService   `json:"compose_services"`
	EnvExampleKeys  []string           `json:"env_example_keys"`
	Summary         string             `json:"summary"`
	AISummary       string             `json:"ai_summary,omitempty"`
	AIArchitecture  string             `json:"ai_architecture,omitempty"`
	AISource        string             `json:"ai_source,omitempty"`
	AIUpdatedAt     string             `json:"ai_updated_at,omitempty"`
}

// Discover inspects a local workspace directory (shallow, fast, ignoring heavy dirs)
// to produce a structured project profile for both the UI and MCP project_context.
func Discover(rootPath string) Profile {
	p := Profile{
		RootPath:        rootPath,
		Languages:       []string{},
		Frameworks:      []string{},
		PackageManagers: []string{},
		KeyFiles:        []string{},
		Scripts:         []ScriptSuggestion{},
		ExposedPorts:    []int{},
		ComposeServices: []ComposeService{},
		EnvExampleKeys:  []string{},
	}
	if rootPath == "" {
		return p
	}
	if st, err := os.Stat(rootPath); err != nil || !st.IsDir() {
		return p
	}

	langSet := map[string]bool{}
	fwSet := map[string]bool{}
	pmSet := map[string]bool{}
	portSet := map[int]bool{}
	keyFiles := map[string]bool{}

	addLang := func(v string) { langSet[v] = true }
	addFW := func(v string) { fwSet[v] = true }
	addPM := func(v string) { pmSet[v] = true }
	addPort := func(v int) {
		if v > 0 && v < 65536 {
			portSet[v] = true
		}
	}

	// Scan root and immediate subprojects (depth 0 & 1, e.g. web/, backend/, api/)
	scanDirs := []string{""}
	if entries, err := os.ReadDir(rootPath); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, ".") || isIgnoredDir(name) {
				continue
			}
			scanDirs = append(scanDirs, name)
		}
	}

	for _, rel := range scanDirs {
		dir := rootPath
		if rel != "" {
			dir = filepath.Join(rootPath, rel)
		}
		prefix := ""
		if rel != "" {
			prefix = rel + "/"
		}

		// Go
		if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			addLang("Go")
			addPM("go modules")
			keyFiles[prefix+"go.mod"] = true
			text := string(data)
			if strings.Contains(text, "github.com/gin-gonic/gin") {
				addFW("Gin")
			}
			if strings.Contains(text, "github.com/labstack/echo") {
				addFW("Echo")
			}
			if strings.Contains(text, "github.com/gofiber/fiber") {
				addFW("Fiber")
			}
			if strings.Contains(text, "google.golang.org/grpc") {
				addFW("gRPC")
			}
			// Detect cmd/* entrypoints
			if cmds, err := os.ReadDir(filepath.Join(dir, "cmd")); err == nil {
				for _, c := range cmds {
					if c.IsDir() {
						p.Scripts = append(p.Scripts, ScriptSuggestion{
							Name:    c.Name(),
							Command: "go run ./cmd/" + c.Name(),
							WorkDir: rel,
							Source:  prefix + "go.mod",
						})
					}
				}
			}
		}

		// Node / TypeScript
		if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
			keyFiles[prefix+"package.json"] = true
			var pkg struct {
				Scripts         map[string]string `json:"scripts"`
				Dependencies    map[string]string `json:"dependencies"`
				DevDependencies map[string]string `json:"devDependencies"`
			}
			if json.Unmarshal(data, &pkg) == nil {
				allDeps := map[string]bool{}
				for k := range pkg.Dependencies {
					allDeps[k] = true
				}
				for k := range pkg.DevDependencies {
					allDeps[k] = true
				}
				if allDeps["typescript"] || fileExists(filepath.Join(dir, "tsconfig.json")) {
					addLang("TypeScript")
				} else {
					addLang("JavaScript")
				}
				pm := "npm"
				if fileExists(filepath.Join(dir, "pnpm-lock.yaml")) {
					pm = "pnpm"
				} else if fileExists(filepath.Join(dir, "yarn.lock")) {
					pm = "yarn"
				} else if fileExists(filepath.Join(dir, "bun.lockb")) || fileExists(filepath.Join(dir, "bun.lock")) {
					pm = "bun"
				}
				addPM(pm)

				if allDeps["next"] {
					addFW("Next.js")
				}
				if allDeps["react"] {
					addFW("React")
				}
				if allDeps["vue"] {
					addFW("Vue")
				}
				if allDeps["vite"] {
					addFW("Vite")
				}
				if allDeps["@nestjs/core"] {
					addFW("NestJS")
				}
				if allDeps["express"] {
					addFW("Express")
				}

				for _, sName := range []string{"dev", "start", "serve", "build", "test"} {
					if _, ok := pkg.Scripts[sName]; ok {
						label := sName
						if rel != "" {
							label = rel + ":" + sName
						}
						port := 0
						if sName == "dev" {
							if allDeps["vite"] {
								port = 5173
							} else if allDeps["next"] {
								port = 3000
							}
						}
						p.Scripts = append(p.Scripts, ScriptSuggestion{
							Name:    label,
							Command: pm + " run " + sName,
							WorkDir: rel,
							Port:    port,
							Source:  prefix + "package.json",
						})
					}
				}
			}
		}

		// Java (Maven / Gradle)
		if data, err := os.ReadFile(filepath.Join(dir, "pom.xml")); err == nil {
			addLang("Java")
			addPM("Maven")
			keyFiles[prefix+"pom.xml"] = true
			if strings.Contains(string(data), "spring-boot") {
				addFW("Spring Boot")
				p.Scripts = append(p.Scripts, ScriptSuggestion{
					Name:    orDefault(rel, "spring-boot"),
					Command: "mvn spring-boot:run",
					WorkDir: rel,
					Port:    8080,
					Source:  prefix + "pom.xml",
				})
			}
		}
		if fileExists(filepath.Join(dir, "build.gradle")) || fileExists(filepath.Join(dir, "build.gradle.kts")) {
			addLang("Java / Kotlin")
			addPM("Gradle")
			keyFiles[prefix+"build.gradle"] = true
		}

		// Python
		pyPM := ""
		if data, err := os.ReadFile(filepath.Join(dir, "pyproject.toml")); err == nil {
			addLang("Python")
			keyFiles[prefix+"pyproject.toml"] = true
			txt := strings.ToLower(string(data))
			if strings.Contains(txt, "uv") || fileExists(filepath.Join(dir, "uv.lock")) {
				pyPM = "uv"
			} else if strings.Contains(txt, "poetry") {
				pyPM = "poetry"
			} else {
				pyPM = "pip"
			}
			addPM(pyPM)
			if strings.Contains(txt, "fastapi") {
				addFW("FastAPI")
			}
			if strings.Contains(txt, "django") {
				addFW("Django")
			}
			if strings.Contains(txt, "flask") {
				addFW("Flask")
			}
		} else if data, err := os.ReadFile(filepath.Join(dir, "requirements.txt")); err == nil {
			addLang("Python")
			pyPM = "pip"
			addPM("pip")
			keyFiles[prefix+"requirements.txt"] = true
			txt := strings.ToLower(string(data))
			if strings.Contains(txt, "fastapi") {
				addFW("FastAPI")
			}
			if strings.Contains(txt, "django") {
				addFW("Django")
			}
			if strings.Contains(txt, "flask") {
				addFW("Flask")
			}
		}
		if pyPM != "" || fileExists(filepath.Join(dir, "manage.py")) || fileExists(filepath.Join(dir, "main.py")) {
			runPrefix := "python3"
			if pyPM == "poetry" {
				runPrefix = "poetry run python"
			} else if pyPM == "uv" {
				runPrefix = "uv run python"
			}
			if fileExists(filepath.Join(dir, "manage.py")) {
				keyFiles[prefix+"manage.py"] = true
				p.Scripts = append(p.Scripts, ScriptSuggestion{
					Name:    orDefault(rel, "django-server"),
					Command: runPrefix + " manage.py runserver 0.0.0.0:8000",
					WorkDir: rel,
					Port:    8000,
					Source:  prefix + "manage.py",
				})
			}
			if fileExists(filepath.Join(dir, "main.py")) {
				keyFiles[prefix+"main.py"] = true
				cmd := runPrefix + " main.py"
				if data, err := os.ReadFile(filepath.Join(dir, "main.py")); err == nil && strings.Contains(string(data), "dev") {
					cmd = runPrefix + " main.py dev"
				}
				p.Scripts = append(p.Scripts, ScriptSuggestion{
					Name:    orDefault(rel, "python-main"),
					Command: cmd,
					WorkDir: rel,
					Port:    8080,
					Source:  prefix + "main.py",
				})
			}
		}

		// Makefile common targets
		if data, err := os.ReadFile(filepath.Join(dir, "Makefile")); err == nil {
			keyFiles[prefix+"Makefile"] = true
			for _, target := range parseMakeTargets(string(data)) {
				p.Scripts = append(p.Scripts, ScriptSuggestion{
					Name:    "make:" + target,
					Command: "make " + target,
					WorkDir: rel,
					Source:  prefix + "Makefile",
				})
			}
		}

		// Rust
		if fileExists(filepath.Join(dir, "Cargo.toml")) {
			addLang("Rust")
			addPM("Cargo")
			keyFiles[prefix+"Cargo.toml"] = true
		}

		// Dockerfile EXPOSE ports
		if data, err := os.ReadFile(filepath.Join(dir, "Dockerfile")); err == nil {
			keyFiles[prefix+"Dockerfile"] = true
			for _, pt := range parseDockerfilePorts(string(data)) {
				addPort(pt)
			}
		}

		// docker-compose services
		for _, cf := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
			if data, err := os.ReadFile(filepath.Join(dir, cf)); err == nil {
				keyFiles[prefix+cf] = true
				svcs := parseComposeServices(string(data))
				p.ComposeServices = append(p.ComposeServices, svcs...)
			}
		}

		// .env.example / .env.sample keys only (never reads secret values!)
		for _, ef := range []string{".env.example", ".env.sample", ".env.template"} {
			if data, err := os.ReadFile(filepath.Join(dir, ef)); err == nil {
				keyFiles[prefix+ef] = true
				for _, k := range parseEnvKeys(string(data)) {
					p.EnvExampleKeys = appendUnique(p.EnvExampleKeys, k)
				}
			}
		}
	}

	p.Languages = sortedSet(langSet)
	p.Frameworks = sortedSet(fwSet)
	p.PackageManagers = sortedSet(pmSet)
	p.KeyFiles = sortedSet(keyFiles)
	for pt := range portSet {
		p.ExposedPorts = append(p.ExposedPorts, pt)
	}
	sort.Ints(p.ExposedPorts)
	sort.Strings(p.EnvExampleKeys)

	var parts []string
	if len(p.Languages) > 0 {
		parts = append(parts, "语言: "+strings.Join(p.Languages, "/"))
	}
	if len(p.Frameworks) > 0 {
		parts = append(parts, "框架: "+strings.Join(p.Frameworks, "/"))
	}
	if len(p.PackageManagers) > 0 {
		parts = append(parts, "包管理: "+strings.Join(p.PackageManagers, "/"))
	}
	if len(p.ComposeServices) > 0 {
		parts = append(parts, strconv.Itoa(len(p.ComposeServices))+" 个 Compose 服务")
	}
	p.Summary = strings.Join(parts, " · ")
	if p.Summary == "" {
		p.Summary = "通用代码仓库"
	}
	return p
}

func isIgnoredDir(name string) bool {
	switch name {
	case "node_modules", "vendor", "dist", "build", "target", "bin", "out", "__pycache__", ".venv", "venv", "coverage", "tmp":
		return true
	}
	return false
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func orDefault(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

var exposePortRx = regexp.MustCompile(`(?im)^\s*EXPOSE\s+(.+)$`)

func parseDockerfilePorts(content string) []int {
	var out []int
	for _, m := range exposePortRx.FindAllStringSubmatch(content, -1) {
		for _, tok := range strings.Fields(m[1]) {
			numPart, _, _ := strings.Cut(tok, "/")
			if pt, err := strconv.Atoi(numPart); err == nil {
				out = append(out, pt)
			}
		}
	}
	return out
}

func parseComposeServices(content string) []ComposeService {
	var out []ComposeService
	inServices := false
	var current *ComposeService
	inPorts := false

	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			inServices = strings.HasPrefix(trimmed, "services:")
			current = nil
			inPorts = false
			continue
		}
		if !inServices {
			continue
		}
		if indent == 2 && strings.HasSuffix(trimmed, ":") && !strings.HasPrefix(trimmed, "-") {
			name := strings.TrimSuffix(trimmed, ":")
			out = append(out, ComposeService{Name: name})
			current = &out[len(out)-1]
			inPorts = false
			continue
		}
		if current == nil {
			continue
		}
		if indent == 4 && strings.HasPrefix(trimmed, "image:") {
			current.Image = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "image:")), `"'`)
			inPorts = false
		} else if indent == 4 && strings.HasPrefix(trimmed, "ports:") {
			inPorts = true
		} else if indent == 4 {
			inPorts = false
		} else if inPorts && strings.HasPrefix(trimmed, "-") {
			pt := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")), `"'`)
			if pt != "" {
				current.Ports = append(current.Ports, pt)
			}
		}
	}
	return out
}

var envKeyRx = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=`)

func parseEnvKeys(content string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := envKeyRx.FindStringSubmatch(line); len(m) == 2 {
			out = append(out, m[1])
		}
	}
	return out
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var makeTargetRx = regexp.MustCompile(`^([a-zA-Z0-9_-]+)\s*:`)

func parseMakeTargets(content string) []string {
	allowed := map[string]bool{"dev": true, "run": true, "serve": true, "start": true, "build": true, "test": true}
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		if m := makeTargetRx.FindStringSubmatch(sc.Text()); len(m) == 2 {
			t := m[1]
			if allowed[t] && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}
