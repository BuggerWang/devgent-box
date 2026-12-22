package store

import (
	"path/filepath"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestEnvironmentsInheritanceCloneAndCompare(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "hub.db"), v)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// 1. Seed policy profiles exist
	profiles, err := st.ListPolicyProfiles()
	if err != nil || len(profiles) < 4 {
		t.Fatalf("expected >=4 seeded policy profiles, got %d (err=%v)", len(profiles), err)
	}

	ws, err := st.CreateWorkspace(Workspace{Name: "billing-core", Path: dir, VCSKind: "git"})
	if err != nil {
		t.Fatal(err)
	}

	pgDev, err := st.CreateDatabase(DatabaseConfig{
		Alias:    "pg-dev",
		Kind:     "postgres",
		Host:     "127.0.0.1",
		Port:     5432,
		DBName:   "billing_dev",
		ReadOnly: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	pgStage, err := st.CreateDatabase(DatabaseConfig{
		Alias:    "pg-staging-ro",
		Kind:     "postgres",
		Host:     "10.0.2.15",
		Port:     5432,
		DBName:   "billing_stage",
		ReadOnly: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	tcPy, err := st.UpsertToolchain(ToolchainRecord{
		Alias:   "conda:py311",
		Kind:    "conda",
		Version: "3.11.8",
		HomeDir: "/opt/miniconda3/envs/py311",
		BinDir:  "/opt/miniconda3/envs/py311/bin",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Legacy binding + secret .env var before resolving environment
	if _, err := st.UpsertWorkspaceBinding(WorkspaceBinding{
		WorkspaceID:   ws.ID,
		ResourceType:  "database",
		ResourceID:    pgDev.ID,
		IsDefault:     true,
		DefaultSchema: "tenant_alpha",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertEnvVar(EnvVar{
		WorkspaceID: ws.ID,
		EnvName:     "dev",
		VarKey:      "STRIPE_API_KEY",
		Value:       "sk_test_super_secret_123456",
		IsSecret:    true,
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Explicit bootstrap helper migrates legacy binding & .env group into `local`
	if _, err := st.EnsureWorkspaceDefaultEnvironment(ws.ID); err != nil {
		t.Fatal(err)
	}
	localEnv, err := st.ResolveWorkspaceEnvironment(ws.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if localEnv.Slug != "local" || !localEnv.IsActive {
		t.Fatalf("expected active default local env, got %+v", localEnv)
	}

	// Mount Python toolchain onto `local`
	localEnv, err = st.UpsertEnvironmentMount(EnvironmentMount{
		EnvID:      localEnv.ID,
		SlotKind:   "toolchain",
		SlotKey:    "python",
		TargetType: "toolchain",
		TargetID:   tcPy.ID,
		IsDefault:  true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 3. 1-Click Clone in `inherit` mode -> inherits `python` toolchain & `primary-db` from `local`, switches policy to hybrid RO, copies encrypted .env
	hybridEnv, err := st.CloneEnvironment(ws.ID, localEnv.ID, CloneEnvironmentParams{
		Slug:            "local-stage-db",
		Name:            "本地代码 + 预发只读库",
		Mode:            "inherit",
		PolicyProfileID: "pol_hybrid_ro_db",
		CopyEnvVars:     true,
		Activate:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hybridEnv.IsActive || hybridEnv.BaseEnvID != localEnv.ID {
		t.Fatalf("expected active inherited clone, got %+v", hybridEnv)
	}
	if hybridEnv.EffectivePolicy.DataMutate != policy.GateDeny || hybridEnv.EffectivePolicy.ProcessLifecycle != policy.GateAllow {
		t.Fatalf("expected hybrid guardrail (data_mutate=deny, process=allow), got %+v", hybridEnv.EffectivePolicy)
	}

	// Override ONLY `primary-db` in `local-stage-db` to point to `pg-staging-ro` with 2500ms timeout override;
	// `python` toolchain remains inherited!
	hybridEnv, err = st.UpsertEnvironmentMount(EnvironmentMount{
		EnvID:      hybridEnv.ID,
		SlotKind:   "datastore",
		SlotKey:    "primary-db",
		TargetType: "database",
		TargetID:   pgStage.ID,
		IsDefault:  true,
		Config:     MountConfig{SchemaOverride: "public"},
		PolicyOverride: policy.GuardrailSpec{
			QueryTimeoutMs: 2500,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var dbMnt, pyMnt *EnvironmentMount
	for i := range hybridEnv.Mounts {
		m := &hybridEnv.Mounts[i]
		if m.SlotKind == "datastore" && m.SlotKey == "primary-db" {
			dbMnt = m
		}
		if m.SlotKind == "toolchain" && m.SlotKey == "python" {
			pyMnt = m
		}
	}
	if dbMnt == nil || dbMnt.Inherited || !dbMnt.OverridesParent || dbMnt.TargetAlias != "pg-staging-ro" {
		t.Fatalf("expected overridden primary-db -> pg-staging-ro, got %+v", dbMnt)
	}
	if dbMnt.EffectiveGuardrail.QueryTimeoutMs != 2500 || dbMnt.EffectiveGuardrail.DataMutate != policy.GateDeny {
		t.Fatalf("expected lattice intersection timeout=2500ms & data_mutate=deny, got %+v", dbMnt.EffectiveGuardrail)
	}
	if pyMnt == nil || !pyMnt.Inherited || pyMnt.InheritedFromSlug != "local" {
		t.Fatalf("expected inherited python toolchain from local, got %+v", pyMnt)
	}

	// Verify copied encrypted secret decrypts identically in cloned namespace
	clonedVars, err := st.ListEnvVars(ws.ID, "local-stage-db", true)
	if err != nil || len(clonedVars) != 1 || clonedVars[0].Value != "sk_test_super_secret_123456" {
		t.Fatalf("expected encrypted .env secret cloned intact, got %+v (err=%v)", clonedVars, err)
	}

	// 4. Compare Environments (`local` vs `local-stage-db`)
	cmp, err := st.CompareEnvironments(ws.ID, "local", "local-stage-db")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmp.PolicyDiffs) == 0 {
		t.Fatal("expected policy diffs between pol_free_dev and pol_hybrid_ro_db")
	}

	// 5. Deleting child override restores inherited `pg-dev` automatically!
	hybridRestored, err := st.DeleteEnvironmentMount(dbMnt.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range hybridRestored.Mounts {
		if m.SlotKind == "datastore" && m.SlotKey == "primary-db" {
			if !m.Inherited || m.TargetAlias != "pg-dev" {
				t.Fatalf("expected restored inherited pg-dev after deleting child override, got %+v", m)
			}
		}
	}
}
