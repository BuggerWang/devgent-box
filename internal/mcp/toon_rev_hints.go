package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ShortRevHash computes a compact 6-hex-char content fingerprint for MCP state short-circuiting.
func ShortRevHash(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:3])
}

type revEntry struct {
	rev       string
	updatedAt time.Time
}

type revTracker struct {
	mu    sync.Mutex
	items map[string]revEntry
}

var globalRevTracker = &revTracker{
	items: make(map[string]revEntry, 128),
}

func canonicalArgsKey(args map[string]any) string {
	if len(args) == 0 {
		return "{}"
	}
	clean := make(map[string]any, len(args))
	for k, v := range args {
		if k == "if_none_match" || k == "format" {
			continue
		}
		clean[k] = v
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return "{}"
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}

func isReadOnlyCacheableTool(toolName string) bool {
	switch toolName {
	case "project_context", "env_compare", "db_schema", "db_describe_table",
		"search_list_indices", "search_mapping", "code_graph", "code_context_pack",
		"ssh_hosts", "env_schema", "repo_history", "repo_risk_radar":
		return true
	default:
		return false
	}
}

// CheckRevShortCircuit checks whether a read-only tool response matches the caller's if_none_match
// revision (or "last" / "*" within the same session) and records the latest revision fingerprint.
func CheckRevShortCircuit(sessionID, tokenID, toolName string, args map[string]any, payload []byte) (rev string, shortCircuited bool) {
	rev = ShortRevHash(payload)
	if !isReadOnlyCacheableTool(toolName) {
		return rev, false
	}
	want := strings.ToLower(strings.TrimSpace(argStr(args, "if_none_match")))
	scopeKey := sessionID + "|" + tokenID + "|" + toolName + "|" + canonicalArgsKey(args)

	globalRevTracker.mu.Lock()
	defer globalRevTracker.mu.Unlock()

	now := time.Now().UTC()
	if len(globalRevTracker.items) > 512 {
		for k, ent := range globalRevTracker.items {
			if now.Sub(ent.updatedAt) > 15*time.Minute {
				delete(globalRevTracker.items, k)
			}
		}
		if len(globalRevTracker.items) > 512 {
			globalRevTracker.items = make(map[string]revEntry, 128)
		}
	}

	prev, hasPrev := globalRevTracker.items[scopeKey]
	globalRevTracker.items[scopeKey] = revEntry{rev: rev, updatedAt: now}

	if want == "" {
		return rev, false
	}
	if want == rev {
		return rev, true
	}
	if (want == "last" || want == "*" || want == "auto") && sessionID != "" && hasPrev && prev.rev == rev && now.Sub(prev.updatedAt) <= 15*time.Minute {
		return rev, true
	}
	return rev, false
}

func EnrichSelfHealingError(toolName string, args map[string]any, err error, denied bool) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(msg, "[HINT]") || strings.Contains(msg, "Hint:") {
		return msg
	}
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "only insert / update / delete"):
		return msg + "\n[HINT] db_execute accepts write SQL (INSERT/UPDATE/DELETE/CREATE/ALTER). Use db(action=\"query\") or db_query for SELECT."
	case strings.Contains(low, "without a where clause"):
		return msg + "\n[HINT] Add an explicit WHERE clause before retrying UPDATE/DELETE."
	case strings.Contains(low, "multiple sql statements"):
		return msg + "\n[HINT] Pass one statement per call for read queries, or pass statements[] for transactional write batches."
	case denied && (strings.Contains(low, "read-only") || strings.Contains(low, "readonly") || strings.Contains(low, "只读") || strings.Contains(low, "guardrail") || strings.Contains(low, "护栏") || strings.Contains(low, "force_ro_tx") || strings.Contains(low, "forbid") || strings.Contains(low, "scope denies")):
		return msg + "\n[HINT] Write/mutation is blocked by active environment or connector guardrails. Retry with a read-only query, pass env=\"local\" if a writable local sandbox exists, or ask the user to unlock write permission."
	case denied && (strings.Contains(low, "confirm") || strings.Contains(low, "确认") || strings.Contains(low, "approval")):
		return msg + "\n[HINT] This action requires interactive human confirmation in active environment policy. Present the exact command/SQL to the user instead of retrying automatically."
	case strings.Contains(low, "not registered as a devgent box project workspace") || strings.Contains(low, "workspace not found"):
		return msg + "\n[HINT] Pass cwd pointing to a registered workspace root directory, or omit cwd to use the token's default bound workspace."
	case strings.Contains(low, "unknown database") || strings.Contains(low, "database alias") || strings.Contains(low, "no database"):
		return msg + "\n[HINT] Call db_schema(action=\"list\") or project_context first to discover valid bound database aliases."
	case strings.Contains(low, "unknown ssh") || strings.Contains(low, "host alias") || strings.Contains(low, "server not found"):
		return msg + "\n[HINT] Call ssh_hosts or project_context first to discover authorized SSH host aliases."
	case strings.Contains(low, "unknown index") || strings.Contains(low, "cluster alias"):
		return msg + "\n[HINT] Call search_list_indices or project_context first to discover valid search cluster aliases and index names."
	case strings.Contains(low, "unsupported action") || strings.Contains(low, "invalid action"):
		return msg + "\n[HINT] Check the tool's action enum via hub_search_tools(query=\"" + toolName + "\") and pass a supported action value."
	default:
		return msg
	}
}

func CompactToolSignature(name string, schema map[string]any) string {
	if schema == nil {
		return name + "()"
	}
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 {
		return name + "()"
	}
	reqSet := make(map[string]bool)
	switch rq := schema["required"].(type) {
	case []string:
		for _, r := range rq {
			reqSet[r] = true
		}
	case []any:
		for _, r := range rq {
			if rs, ok := r.(string); ok {
				reqSet[rs] = true
			}
		}
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		ri, rj := reqSet[keys[i]], reqSet[keys[j]]
		if ri != rj {
			return ri
		}
		return keys[i] < keys[j]
	})
	limit := len(keys)
	truncated := false
	if limit > 6 {
		limit = 6
		truncated = true
	}
	parts := make([]string, 0, limit+1)
	for _, k := range keys[:limit] {
		if reqSet[k] {
			parts = append(parts, k+"*")
		} else {
			parts = append(parts, k+"?")
		}
	}
	if truncated {
		parts = append(parts, "...")
	}
	return fmt.Sprintf("%s(%s)", name, strings.Join(parts, ", "))
}

func IsCodingHarnessClient(clientName string) bool {
	low := strings.ToLower(strings.TrimSpace(clientName))
	if low == "" {
		return false
	}
	for _, marker := range []string{"claude", "codex", "cursor", "windsurf", "opencode", "cline", "roo", "aider", "zed", "gemini-cli", "pi"} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}
