package toolchain

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestApplyToolchainsToEnvAndWorkspaceVenvDiscovery(t *testing.T) {
	wsDir := t.TempDir()
	venvDir := filepath.Join(wsDir, ".venv")
	binDir := filepath.Join(venvDir, "bin")
	if runtime.GOOS == "windows" {
		binDir = filepath.Join(venvDir, "Scripts")
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(venvDir, "pyvenv.cfg"), []byte("home = /usr/bin\nversion = 3.11.8\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	found := Discover(wsDir)
	var matched *Spec
	for i := range found {
		if found[i].Kind == "venv" && found[i].HomeDir == filepath.Clean(venvDir) {
			matched = &found[i]
			break
		}
	}
	if matched == nil {
		t.Fatalf("expected Discover to detect workspace .venv at %s, got %+v", venvDir, found)
	}
	if matched.Version != "3.11.8" {
		t.Fatalf("expected parsed pyvenv version 3.11.8, got %q", matched.Version)
	}

	jdkHome := filepath.Join(wsDir, "jdk-21")
	jdkBin := filepath.Join(jdkHome, "bin")
	if err := os.MkdirAll(jdkBin, 0o755); err != nil {
		t.Fatal(err)
	}

	baseEnv := []string{"PATH=/usr/local/bin:/usr/bin", "LANG=en_US.UTF-8"}
	injected := ApplyToolchainsToEnv(baseEnv, []Spec{
		*matched,
		{
			Alias:    "jdk:21.0.2",
			Kind:     "jdk",
			Version:  "21.0.2",
			HomeDir:  jdkHome,
			BinDir:   jdkBin,
			ExtraEnv: map[string]string{"JAVA_TOOL_OPTIONS": "-Dfile.encoding=UTF-8"},
		},
	})

	envMap := map[string]string{}
	for _, kv := range injected {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}
	if envMap["VIRTUAL_ENV"] != filepath.Clean(venvDir) {
		t.Fatalf("expected VIRTUAL_ENV=%s, got %q", venvDir, envMap["VIRTUAL_ENV"])
	}
	if envMap["JAVA_HOME"] != jdkHome {
		t.Fatalf("expected JAVA_HOME=%s, got %q", jdkHome, envMap["JAVA_HOME"])
	}
	if envMap["JAVA_TOOL_OPTIONS"] != "-Dfile.encoding=UTF-8" {
		t.Fatalf("expected extra_env JAVA_TOOL_OPTIONS injected, got %q", envMap["JAVA_TOOL_OPTIONS"])
	}
	expectedPrefix := matched.BinDir + string(os.PathListSeparator) + jdkBin + string(os.PathListSeparator)
	if !strings.HasPrefix(envMap["PATH"], expectedPrefix) {
		t.Fatalf("expected PATH prefixed with %q, got %q", expectedPrefix, envMap["PATH"])
	}
}
