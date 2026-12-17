package policy

import (
	"fmt"
	"strings"
)

// ActionGate represents an atomic execution gate in the orthogonal guardrail engine.
// Ordering in the permission lattice: deny (1) < ask (2) < allow (3).
type ActionGate string

const (
	GateUnset ActionGate = ""
	GateAllow ActionGate = "allow"
	GateAsk   ActionGate = "ask"
	GateDeny  ActionGate = "deny"
)

func (g ActionGate) Normalize() ActionGate {
	switch strings.ToLower(strings.TrimSpace(string(g))) {
	case "allow", "allowed", "permit":
		return GateAllow
	case "ask", "confirm", "prompt", "approval":
		return GateAsk
	case "deny", "denied", "block", "blocked", "readonly":
		return GateDeny
	default:
		return GateUnset
	}
}

func (g ActionGate) IsValid() bool {
	switch g.Normalize() {
	case GateAllow, GateAsk, GateDeny:
		return true
	default:
		return strings.TrimSpace(string(g)) == ""
	}
}

func gateRank(g ActionGate) int {
	switch g.Normalize() {
	case GateDeny:
		return 1
	case GateAsk:
		return 2
	case GateAllow:
		return 3
	default:
		return 0
	}
}

// IntersectGates computes the lattice meet (strictest bound) across multiple gates.
// Unset gates do not widen or narrow explicit gates; if all gates are unset, GateAllow is returned.
func IntersectGates(gates ...ActionGate) ActionGate {
	bestRank := 0
	bestGate := GateAllow
	for _, raw := range gates {
		g := raw.Normalize()
		r := gateRank(g)
		if r == 0 {
			continue
		}
		if bestRank == 0 || r < bestRank {
			bestRank = r
			bestGate = g
		}
	}
	return bestGate
}

// CheckGate validates whether an autonomous Agent call may proceed without human confirmation.
func CheckGate(g ActionGate, actionLabel, envSlug string) error {
	ctxName := strings.TrimSpace(envSlug)
	if ctxName == "" {
		ctxName = "active"
	}
	switch g.Normalize() {
	case GateDeny:
		return fmt.Errorf("guardrail blocks %s in environment %q (gate=deny); switch environment or adjust guardrail policy in Devgent Box", actionLabel, ctxName)
	case GateAsk:
		return fmt.Errorf("guardrail requires explicit human approval for %s in environment %q (gate=ask); perform this action from the Devgent Box console or relax the gate to allow", actionLabel, ctxName)
	default:
		return nil
	}
}

func BoolPtr(v bool) *bool {
	b := v
	return &b
}

// GuardrailSpec decomposes runtime safety into orthogonal, composable primitives
// rather than hardcoding "dev / staging / production" branches in execution code.
type GuardrailSpec struct {
	// 5 Orthogonal Action Gates ("allow" | "ask" | "deny")
	DataMutate       ActionGate `json:"data_mutate,omitempty"`       // SQL DML/DDL, Mongo writes, Redis mutations
	ProcessLifecycle ActionGate `json:"process_lifecycle,omitempty"` // Start / stop / restart local managed services
	HostExec         ActionGate `json:"host_exec,omitempty"`         // Remote SSH command execution
	FSWrite          ActionGate `json:"fs_write,omitempty"`          // Remote SFTP upload / write_file
	TrafficReplay    ActionGate `json:"traffic_replay,omitempty"`    // HTTP / browser / webhook mutating replay

	// 5 Resource Quotas & Read-Only Isolation Primitives
	QueryTimeoutMs  int   `json:"query_timeout_ms,omitempty"` // Max query execution timeout (minPositive wins)
	MaxRows         int   `json:"max_rows,omitempty"`         // Max returned rows/documents (minPositive wins)
	ForceReadOnlyTx *bool `json:"force_ro_tx,omitempty"`      // Enforce read-only SQL/session guard (OR wins)
	LogTailOnly     *bool `json:"log_tail_only,omitempty"`    // Restrict log inspection to bounded tail reads (OR wins)
	LogMaxLines     int   `json:"log_max_lines,omitempty"`    // Max log lines returned per call (minPositive wins)
}

func (g GuardrailSpec) IsForceReadOnlyTx() bool {
	return g.ForceReadOnlyTx != nil && *g.ForceReadOnlyTx
}

func (g GuardrailSpec) IsLogTailOnly() bool {
	return g.LogTailOnly != nil && *g.LogTailOnly
}

func (g GuardrailSpec) IsEmpty() bool {
	return g.DataMutate.Normalize() == GateUnset &&
		g.ProcessLifecycle.Normalize() == GateUnset &&
		g.HostExec.Normalize() == GateUnset &&
		g.FSWrite.Normalize() == GateUnset &&
		g.TrafficReplay.Normalize() == GateUnset &&
		g.QueryTimeoutMs <= 0 &&
		g.MaxRows <= 0 &&
		g.ForceReadOnlyTx == nil &&
		g.LogTailOnly == nil &&
		g.LogMaxLines <= 0
}

func (g GuardrailSpec) Normalized() GuardrailSpec {
	out := GuardrailSpec{
		DataMutate:       g.DataMutate.Normalize(),
		ProcessLifecycle: g.ProcessLifecycle.Normalize(),
		HostExec:         g.HostExec.Normalize(),
		FSWrite:          g.FSWrite.Normalize(),
		TrafficReplay:    g.TrafficReplay.Normalize(),
	}
	if g.QueryTimeoutMs > 0 {
		out.QueryTimeoutMs = g.QueryTimeoutMs
	}
	if g.MaxRows > 0 {
		out.MaxRows = g.MaxRows
	}
	if g.ForceReadOnlyTx != nil {
		out.ForceReadOnlyTx = BoolPtr(*g.ForceReadOnlyTx)
	}
	if g.LogTailOnly != nil {
		out.LogTailOnly = BoolPtr(*g.LogTailOnly)
	}
	if g.LogMaxLines > 0 {
		out.LogMaxLines = g.LogMaxLines
	}
	return out
}

// ApplyGuardrailOverride overlays non-empty fields from `override` onto `base`.
// Used within a single configuration layer (e.g. an Environment customizing its base PolicyProfile).
func ApplyGuardrailOverride(base, override GuardrailSpec) GuardrailSpec {
	out := base.Normalized()
	ov := override.Normalized()
	if ov.DataMutate != GateUnset {
		out.DataMutate = ov.DataMutate
	}
	if ov.ProcessLifecycle != GateUnset {
		out.ProcessLifecycle = ov.ProcessLifecycle
	}
	if ov.HostExec != GateUnset {
		out.HostExec = ov.HostExec
	}
	if ov.FSWrite != GateUnset {
		out.FSWrite = ov.FSWrite
	}
	if ov.TrafficReplay != GateUnset {
		out.TrafficReplay = ov.TrafficReplay
	}
	if ov.QueryTimeoutMs > 0 {
		out.QueryTimeoutMs = ov.QueryTimeoutMs
	}
	if ov.MaxRows > 0 {
		out.MaxRows = ov.MaxRows
	}
	if ov.ForceReadOnlyTx != nil {
		out.ForceReadOnlyTx = BoolPtr(*ov.ForceReadOnlyTx)
	}
	if ov.LogTailOnly != nil {
		out.LogTailOnly = BoolPtr(*ov.LogTailOnly)
	}
	if ov.LogMaxLines > 0 {
		out.LogMaxLines = ov.LogMaxLines
	}
	return out
}

func minPositive(a, b int) int {
	if a <= 0 {
		return b
	}
	if b <= 0 {
		return a
	}
	if a < b {
		return a
	}
	return b
}

// IntersectGuardrails computes the AWS IAM-style permission lattice intersection:
// Effective = ComponentIntrinsicCap ∩ EnvPolicy ∩ MountLocalOverride ∩ AgentTokenScope
//   - Gates: deny < ask < allow
//   - Timeouts / Rows / LogLines: minPositive
//   - Protective Booleans (ForceReadOnlyTx, LogTailOnly): logical OR
func IntersectGuardrails(specs ...GuardrailSpec) GuardrailSpec {
	var (
		dmGates []ActionGate
		plGates []ActionGate
		heGates []ActionGate
		fwGates []ActionGate
		trGates []ActionGate
		timeout int
		maxRows int
		logMax  int
		forceRO bool
		hasFRO  bool
		tailRO  bool
		hasTRO  bool
	)
	for _, raw := range specs {
		s := raw.Normalized()
		dmGates = append(dmGates, s.DataMutate)
		plGates = append(plGates, s.ProcessLifecycle)
		heGates = append(heGates, s.HostExec)
		fwGates = append(fwGates, s.FSWrite)
		trGates = append(trGates, s.TrafficReplay)
		timeout = minPositive(timeout, s.QueryTimeoutMs)
		maxRows = minPositive(maxRows, s.MaxRows)
		logMax = minPositive(logMax, s.LogMaxLines)
		if s.ForceReadOnlyTx != nil {
			hasFRO = true
			forceRO = forceRO || *s.ForceReadOnlyTx
		}
		if s.LogTailOnly != nil {
			hasTRO = true
			tailRO = tailRO || *s.LogTailOnly
		}
	}
	out := GuardrailSpec{
		DataMutate:       IntersectGates(dmGates...),
		ProcessLifecycle: IntersectGates(plGates...),
		HostExec:         IntersectGates(heGates...),
		FSWrite:          IntersectGates(fwGates...),
		TrafficReplay:    IntersectGates(trGates...),
		QueryTimeoutMs:   timeout,
		MaxRows:          maxRows,
		LogMaxLines:      logMax,
	}
	if hasFRO {
		out.ForceReadOnlyTx = BoolPtr(forceRO)
	}
	if hasTRO {
		out.LogTailOnly = BoolPtr(tailRO)
	}
	return out
}

// GuardrailFromDBCapabilities derives the intrinsic upper-bound capability of a global database asset.
func GuardrailFromDBCapabilities(readOnly bool, timeoutMs, maxRows int) GuardrailSpec {
	dm := GateAllow
	fro := false
	if readOnly {
		dm = GateDeny
		fro = true
	}
	return GuardrailSpec{
		DataMutate:      dm,
		QueryTimeoutMs:  timeoutMs,
		MaxRows:         maxRows,
		ForceReadOnlyTx: BoolPtr(fro),
	}
}

// GuardrailFromSSHCapabilities derives the intrinsic upper-bound capability of a global SSH host + token scope.
func GuardrailFromSSHCapabilities(hostReadOnly, tokenSSHReadOnly bool) GuardrailSpec {
	fw := GateAllow
	if hostReadOnly && tokenSSHReadOnly {
		fw = GateDeny
	}
	return GuardrailSpec{
		HostExec: GateAllow,
		FSWrite:  fw,
	}
}

// SummarizeGuardrail builds concise human-readable guardrail badges for UI & Agent context discovery.
func SummarizeGuardrail(g GuardrailSpec) []string {
	s := IntersectGuardrails(g)
	tags := make([]string, 0, 6)
	tags = append(tags, fmt.Sprintf("data_mutate:%s", s.DataMutate))
	tags = append(tags, fmt.Sprintf("process:%s", s.ProcessLifecycle))
	tags = append(tags, fmt.Sprintf("host_exec:%s", s.HostExec))
	tags = append(tags, fmt.Sprintf("fs_write:%s", s.FSWrite))
	if s.QueryTimeoutMs > 0 {
		tags = append(tags, fmt.Sprintf("timeout:%dms", s.QueryTimeoutMs))
	}
	if s.MaxRows > 0 {
		tags = append(tags, fmt.Sprintf("max_rows:%d", s.MaxRows))
	}
	if s.IsForceReadOnlyTx() {
		tags = append(tags, "force_ro_tx")
	}
	return tags
}

// PolicyUIMeta stores visual presentation tokens completely decoupled from execution semantics.
type PolicyUIMeta struct {
	Color  string `json:"color"`            // emerald | sky | amber | rose | violet | slate
	Icon   string `json:"icon"`             // terminal | flask | layers | shield-alert | lock
	Banner bool   `json:"banner"`           // show protective top banner when environment is active
	Badge  string `json:"badge,omitempty"`  // short pill label
}

type BuiltinPolicyPreset struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Spec        GuardrailSpec `json:"spec"`
	UIMeta      PolicyUIMeta  `json:"ui_meta"`
}

// DefaultPolicyPresets defines the 4 seed policy templates persisted into SQLite `policy_profiles`.
func DefaultPolicyPresets() []BuiltinPolicyPreset {
	return []BuiltinPolicyPreset{
		{
			ID:          "pol_free_dev",
			Name:        "读写开发",
			Description: "允许本地服务启停、数据库读写与远程命令执行，适合日常开发调试。",
			Spec: GuardrailSpec{
				DataMutate:       GateAllow,
				ProcessLifecycle: GateAllow,
				HostExec:         GateAllow,
				FSWrite:          GateAllow,
				TrafficReplay:    GateAllow,
				QueryTimeoutMs:   15000,
				MaxRows:          500,
				ForceReadOnlyTx:  BoolPtr(false),
				LogTailOnly:      BoolPtr(false),
				LogMaxLines:      500,
			},
			UIMeta: PolicyUIMeta{
				Color:  "emerald",
				Icon:   "terminal",
				Banner: false,
				Badge:  "读写开发",
			},
		},
		{
			ID:          "pol_hybrid_ro_db",
			Name:        "只读联调",
			Description: "本地服务可自由启停调试，数据库与远端文件强制只读，适合连预发/线上从库排错。",
			Spec: GuardrailSpec{
				DataMutate:       GateDeny,
				ProcessLifecycle: GateAllow,
				HostExec:         GateAsk,
				FSWrite:          GateDeny,
				TrafficReplay:    GateAllow,
				QueryTimeoutMs:   5000,
				MaxRows:          200,
				ForceReadOnlyTx:  BoolPtr(true),
				LogTailOnly:      BoolPtr(true),
				LogMaxLines:      300,
			},
			UIMeta: PolicyUIMeta{
				Color:  "sky",
				Icon:   "flask",
				Banner: true,
				Badge:  "只读联调",
			},
		},
		{
			ID:          "pol_controlled_staging",
			Name:        "受控确认",
			Description: "查询与日志自由读取，数据写入、服务启停或远端命令需人工确认。",
			Spec: GuardrailSpec{
				DataMutate:       GateAsk,
				ProcessLifecycle: GateAsk,
				HostExec:         GateAsk,
				FSWrite:          GateAsk,
				TrafficReplay:    GateAsk,
				QueryTimeoutMs:   5000,
				MaxRows:          200,
				ForceReadOnlyTx:  BoolPtr(false),
				LogTailOnly:      BoolPtr(true),
				LogMaxLines:      300,
			},
			UIMeta: PolicyUIMeta{
				Color:  "amber",
				Icon:   "layers",
				Banner: true,
				Badge:  "受控确认",
			},
		},
		{
			ID:          "pol_strict_forensics",
			Name:        "只读排查",
			Description: "全链路只读保护：禁止一切数据写入、服务启停与远端命令，查询限时 3 秒 / 100 行。",
			Spec: GuardrailSpec{
				DataMutate:       GateDeny,
				ProcessLifecycle: GateDeny,
				HostExec:         GateDeny,
				FSWrite:          GateDeny,
				TrafficReplay:    GateDeny,
				QueryTimeoutMs:   3000,
				MaxRows:          100,
				ForceReadOnlyTx:  BoolPtr(true),
				LogTailOnly:      BoolPtr(true),
				LogMaxLines:      150,
			},
			UIMeta: PolicyUIMeta{
				Color:  "rose",
				Icon:   "shield-alert",
				Banner: true,
				Badge:  "只读排查",
			},
		},
	}
}
