package kernel

import (
	"slices"
	"testing"
)

func TestRegistryProfilesAndDependencies(t *testing.T) {
	reg := NewRegistry()

	if snap := reg.Snapshot(); snap.Profile != "fullstack" || len(snap.Disabled) != 0 {
		t.Fatalf("expected fullstack default, got profile=%q disabled=%v", snap.Profile, snap.Disabled)
	}

	// Switching to assistant disables code/workflow/runtime/data/ops but keeps core.
	if !reg.ApplyProfile("assistant") {
		t.Fatal("expected assistant profile to apply")
	}
	if !reg.IsEnabled(ModuleCore) || reg.IsEnabled(ModuleData) || reg.IsEnabled(ModuleCode) {
		t.Fatalf("unexpected assistant module state: %+v", reg.Snapshot().Enabled)
	}
	if reg.IsToolEnabled("db_query") || reg.IsToolEnabled("code_graph") {
		t.Fatal("disabled module tools must be rejected")
	}
	if !reg.IsToolEnabled("project_context") || !reg.IsToolEnabled("ext_custom_tool") {
		t.Fatal("core & custom tools must stay enabled")
	}

	// Enabling runtime automatically pulls in workflow dependency.
	reg.SetEnabled(ModuleRuntime, true)
	if !reg.IsEnabled(ModuleRuntime) || !reg.IsEnabled(ModuleWorkflow) {
		t.Fatalf("expected runtime to pull in workflow, got enabled=%v", reg.Snapshot().Enabled)
	}
	if reg.Snapshot().Profile != "custom" {
		t.Fatalf("expected custom profile, got %q", reg.Snapshot().Profile)
	}

	// Disabling workflow cascades to runtime.
	reg.SetEnabled(ModuleWorkflow, false)
	if reg.IsEnabled(ModuleWorkflow) || reg.IsEnabled(ModuleRuntime) {
		t.Fatalf("expected disabling workflow to cascade to runtime, got enabled=%v", reg.Snapshot().Enabled)
	}

	// Core cannot be disabled.
	reg.SetEnabled(ModuleCore, false)
	if !reg.IsEnabled(ModuleCore) {
		t.Fatal("core module must remain enabled")
	}

	// Developer profile hides data & ops.
	reg.ApplyProfile("developer")
	snap := reg.Snapshot()
	if snap.Profile != "developer" {
		t.Fatalf("expected developer profile, got %q", snap.Profile)
	}
	if !slices.Equal(snap.Disabled, []ModuleID{ModuleData, ModuleOps}) {
		t.Fatalf("expected [data ops] disabled, got %v", snap.Disabled)
	}
}
