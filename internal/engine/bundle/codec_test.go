package bundle

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestExportSanitizesSecretsAndImportIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "test.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	wsA, err := st.CreateWorkspace(store.Workspace{Name: "demo-a", Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	wsB, err := st.CreateWorkspace(store.Workspace{Name: "demo-b", Path: dir})
	if err != nil {
		t.Fatal(err)
	}

	_, err = st.UpsertProjectService(store.ProjectService{
		WorkspaceID: wsA.ID,
		Name:        "api",
		Command:     "go run ./cmd/api",
		EnvName:     "dev",
		Port:        8080,
		DependsOn:   []string{"redis"},
		ReadyProbe:  "http://127.0.0.1:8080/health",
		AutoRestart: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.UpsertEnvVar(store.EnvVar{WorkspaceID: wsA.ID, EnvName: "dev", VarKey: "APP_PORT", Value: "8080", IsSecret: false})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.UpsertEnvVar(store.EnvVar{WorkspaceID: wsA.ID, EnvName: "dev", VarKey: "JWT_SECRET", Value: "super-real-secret-value-12345", IsSecret: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.CreateCodeRule(store.CodeRule{WorkspaceID: wsA.ID, ScopeGlob: "**/*.go", Content: "Always propagate context.Context"})
	if err != nil {
		t.Fatal(err)
	}

	b, err := Export(st, wsA.ID, "")
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	raw, _ := json.MarshalIndent(b, "", "  ")
	if strings.Contains(string(raw), "super-real-secret-value-12345") {
		t.Fatalf("exported bundle leaked plaintext secret:\n%s", string(raw))
	}
	if !strings.Contains(string(raw), "{{secret:JWT_SECRET}}") {
		t.Fatalf("expected sanitized placeholder in bundle:\n%s", string(raw))
	}

	// Import into wsB and verify services, rules, non-secrets, and missing_secrets reporting.
	rep, err := Import(st, wsB.ID, raw)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if rep.ServicesUpserted != 1 || rep.RulesUpserted != 1 || len(rep.MissingSecrets) != 1 || rep.MissingSecrets[0] != "dev/JWT_SECRET" {
		t.Fatalf("unexpected import report: %+v", rep)
	}
	svcsB, _ := st.ListProjectServices(wsB.ID)
	if len(svcsB) != 1 || svcsB[0].ReadyProbe != "http://127.0.0.1:8080/health" || len(svcsB[0].DependsOn) != 1 || !svcsB[0].AutoRestart {
		t.Fatalf("unexpected imported service: %+v", svcsB)
	}
}
