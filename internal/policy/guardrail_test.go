package policy

import (
	"strings"
	"testing"
)

func TestGuardrailLatticeIntersection(t *testing.T) {
	// Scenario: Environment uses Free Dev (allow everything, 15s, 500 rows),
	// while a specific mounted database is a shared staging read-replica with local mount override (deny write, 3s, 80 rows, force_ro_tx).
	var freeDev BuiltinPolicyPreset
	for _, p := range DefaultPolicyPresets() {
		if p.ID == "pol_free_dev" {
			freeDev = p
			break
		}
	}
	if freeDev.ID == "" {
		t.Fatal("missing pol_free_dev preset")
	}

	dbIntrinsic := GuardrailFromDBCapabilities(false, 5000, 200) // DB asset itself is writable, 5s, 200 rows
	mountOverride := GuardrailSpec{
		DataMutate:      GateDeny,
		QueryTimeoutMs:  3000,
		MaxRows:         80,
		ForceReadOnlyTx: BoolPtr(true),
	}

	eff := IntersectGuardrails(dbIntrinsic, freeDev.Spec, mountOverride)
	if eff.DataMutate != GateDeny {
		t.Fatalf("expected DataMutate=deny from mount override, got %q", eff.DataMutate)
	}
	if eff.ProcessLifecycle != GateAllow {
		t.Fatalf("expected ProcessLifecycle=allow preserved from freeDev, got %q", eff.ProcessLifecycle)
	}
	if eff.QueryTimeoutMs != 3000 {
		t.Fatalf("expected QueryTimeoutMs=3000 (minPositive of 5000, 15000, 3000), got %d", eff.QueryTimeoutMs)
	}
	if eff.MaxRows != 80 {
		t.Fatalf("expected MaxRows=80 (minPositive of 200, 500, 80), got %d", eff.MaxRows)
	}
	if !eff.IsForceReadOnlyTx() {
		t.Fatal("expected ForceReadOnlyTx=true via logical OR")
	}

	if err := CheckGate(eff.DataMutate, "db_execute", "local-hybrid"); err == nil || !strings.Contains(err.Error(), "gate=deny") {
		t.Fatalf("expected CheckGate deny error, got %v", err)
	}
	if err := CheckGate(eff.ProcessLifecycle, "service.start", "local-hybrid"); err != nil {
		t.Fatalf("expected CheckGate allow nil error, got %v", err)
	}
}

func TestGuardrailIntrinsicReadOnlyCannotBeWidened(t *testing.T) {
	// If the global database asset is configured ReadOnly=true, even an unrestricted environment cannot widen it to allow.
	dbReadOnly := GuardrailFromDBCapabilities(true, 5000, 200)
	envAllow := GuardrailSpec{
		DataMutate:      GateAllow,
		QueryTimeoutMs:  20000,
		MaxRows:         1000,
		ForceReadOnlyTx: BoolPtr(false),
	}
	eff := IntersectGuardrails(dbReadOnly, envAllow)
	if eff.DataMutate != GateDeny {
		t.Fatalf("read-only database asset must never widen to allow; got %q", eff.DataMutate)
	}
	if !eff.IsForceReadOnlyTx() {
		t.Fatal("read-only database asset must keep ForceReadOnlyTx=true")
	}
	if eff.QueryTimeoutMs != 5000 || eff.MaxRows != 200 {
		t.Fatalf("expected intrinsic caps 5000ms/200 rows, got %dms/%d", eff.QueryTimeoutMs, eff.MaxRows)
	}
}

func TestApplyGuardrailOverrideSparse(t *testing.T) {
	base := GuardrailSpec{
		DataMutate:       GateAsk,
		ProcessLifecycle: GateAsk,
		HostExec:         GateDeny,
		QueryTimeoutMs:   5000,
		MaxRows:          200,
		ForceReadOnlyTx:  BoolPtr(true),
	}
	// Environment customizes its template: allows local process start/stop and sets ForceReadOnlyTx=false
	override := GuardrailSpec{
		ProcessLifecycle: GateAllow,
		ForceReadOnlyTx:  BoolPtr(false),
	}
	merged := ApplyGuardrailOverride(base, override)
	if merged.ProcessLifecycle != GateAllow {
		t.Fatalf("expected ProcessLifecycle overridden to allow, got %q", merged.ProcessLifecycle)
	}
	if merged.DataMutate != GateAsk || merged.HostExec != GateDeny {
		t.Fatalf("expected untouched gates preserved, got dm=%q he=%q", merged.DataMutate, merged.HostExec)
	}
	if merged.IsForceReadOnlyTx() {
		t.Fatal("expected explicit false pointer override to clear ForceReadOnlyTx within same layer")
	}
}
