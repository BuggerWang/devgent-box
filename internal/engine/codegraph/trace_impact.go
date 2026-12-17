package codegraph

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BuggerWang/devgent-box/internal/engine/scm"
)

// EdgeLink represents a resolved dependency/caller edge with numeric confidence and tier.
type EdgeLink struct {
	Path       string   `json:"path"`
	Kinds      []string `json:"kinds"`
	Confidence float64  `json:"confidence"`
	Tier       string   `json:"tier"` // confirmed | high | inferred
}

// TraceHop is a single directed edge inside a traced dependency/call path.
type TraceHop struct {
	From       string   `json:"from"`
	To         string   `json:"to"`
	Kinds      []string `json:"kinds"`
	Confidence float64  `json:"confidence"`
	Tier       string   `json:"tier"`
}

// TracePathItem is one concrete path between source and target.
type TracePathItem struct {
	Length        int        `json:"length"`
	MinConfidence float64    `json:"min_confidence"`
	Nodes         []string   `json:"nodes"`
	Hops          []TraceHop `json:"hops"`
}

// TracePathResult returns shortest dependency/call paths between two files or symbols.
type TracePathResult struct {
	Source         string          `json:"source"`
	Target         string          `json:"target"`
	ResolvedSource string          `json:"resolved_source,omitempty"`
	ResolvedTarget string          `json:"resolved_target,omitempty"`
	Direction      string          `json:"direction"` // forward | reverse | none
	MaxDepth       int             `json:"max_depth"`
	Paths          []TracePathItem `json:"paths"`
}

// ImpactNode describes one upstream/downstream file in a multi-hop blast radius.
type ImpactNode struct {
	Path       string   `json:"path"`
	Module     string   `json:"module"`
	Language   string   `json:"language"`
	Hop        int      `json:"hop"`
	Confidence float64  `json:"confidence"`
	Tier       string   `json:"tier"`
	Kinds      []string `json:"kinds,omitempty"`
	Via        string   `json:"via,omitempty"`
	Rank       float64  `json:"rank"`
	IsTest     bool     `json:"is_test,omitempty"`
}

// CoChangeImpact represents a file historically modified in the same Git commits as target.
type CoChangeImpact struct {
	Path       string  `json:"path"`
	Count      int     `json:"count"`
	Confidence float64 `json:"confidence"`
	StaticEdge bool    `json:"static_edge"`
}

// ImpactResult aggregates multi-hop blast radius, related tests, Git co-changes, constraints, and risk score.
type ImpactResult struct {
	Target          string           `json:"target"`
	ResolvedPath    string           `json:"resolved_path"`
	Module          string           `json:"module"`
	Language        string           `json:"language"`
	Rank            float64          `json:"rank"`
	MaxDepth        int              `json:"max_depth"`
	RiskScore       int              `json:"risk_score"`
	RiskLevel       string           `json:"risk_level"` // low | medium | high | critical
	RiskFactors     []string         `json:"risk_factors"`
	DirectCallers   int              `json:"direct_callers"`
	IndirectCallers int              `json:"indirect_callers"`
	ImpactedFiles   []ImpactNode     `json:"impacted_files"`
	Dependencies    []EdgeLink       `json:"dependencies"`
	AffectedModules []string         `json:"affected_modules"`
	RelatedTests    []string         `json:"related_tests"`
	CoChangedFiles  []CoChangeImpact `json:"cochanged_files,omitempty"`
	RecentCommits   int              `json:"recent_commits,omitempty"`
	RecentReverts   int              `json:"recent_reverts,omitempty"`
	Constraints     []ConstraintItem `json:"constraints,omitempty"`
}

// ConstraintItem is a lightweight FRAS-inspired invariant attached to a file, module, or DB table,
// with automatic drift detection (`stale`) when the underlying code/revision changes.
type ConstraintItem struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Target      string `json:"target"`      // relative file path, module name, or table name
	TargetType  string `json:"target_type"` // file | module | table
	Summary     string `json:"summary,omitempty"`
	Constraints string `json:"constraints"`
	APIContract string `json:"api_contract,omitempty"`
	BaseRev     string `json:"base_rev,omitempty"`
	BaseMTimeNS int64  `json:"base_mtime_ns,omitempty"`
	UpdatedAt   string `json:"updated_at"`
	Author      string `json:"author,omitempty"`
	Stale       bool   `json:"stale"`
	StaleReason string `json:"stale_reason,omitempty"`
}

// TableCodeRef links a database table name to matching source code locations.
type TableCodeRef struct {
	Path      string   `json:"path"`
	Module    string   `json:"module"`
	Language  string   `json:"language"`
	Role      string   `json:"role"` // sql_query | model | migration | test | reference
	Line      int      `json:"line"`
	LineRange string   `json:"line_range"`
	Symbol    string   `json:"symbol,omitempty"`
	Snippet   string   `json:"snippet"`
	Score     float64  `json:"score"`
	Reasons   []string `json:"reasons,omitempty"`
}

// TableImpactResult connects a database table to the repository files, tests, and constraints touching it.
type TableImpactResult struct {
	Table        string           `json:"table"`
	Normalized   string           `json:"normalized"`
	TotalMatches int              `json:"total_matches"`
	References   []TableCodeRef   `json:"references"`
	RelatedTests []string         `json:"related_tests,omitempty"`
	Constraints  []ConstraintItem `json:"constraints,omitempty"`
}

// ExternalRule allows callers (MCP/API) to inject matching store.CodeRule entries without circular deps.
type ExternalRule struct {
	ScopeGlob string `json:"scope_glob"`
	Content   string `json:"content"`
}

// ContextPackRequest controls Fast-Context-style lightweight or budget-trimmed snippet packaging.
type ContextPackRequest struct {
	Query           string         `json:"query"`
	FocusFiles      []string       `json:"focus_files,omitempty"`
	Language        string         `json:"language,omitempty"`
	PathPrefix      string         `json:"path_prefix,omitempty"`
	TokenBudget     int            `json:"token_budget,omitempty"`
	IncludeSnippets bool           `json:"include_snippets,omitempty"`
	IncludeTests    bool           `json:"include_tests,omitempty"`
	IncludeHistory  bool           `json:"include_history,omitempty"`
	MaxFiles        int            `json:"max_files,omitempty"`
	ExternalRules   []ExternalRule `json:"-"`
}

// ContextSnippet holds a bounded source excerpt included when include_snippets=true.
type ContextSnippet struct {
	LineRange string `json:"line_range"`
	Symbol    string `json:"symbol,omitempty"`
	Code      string `json:"code"`
}

// ContextPackEntry is one prioritized file inside a ContextPackResult.
type ContextPackEntry struct {
	Path        string           `json:"path"`
	Module      string           `json:"module"`
	Language    string           `json:"language"`
	Rank        float64          `json:"rank"`
	Score       float64          `json:"score"`
	WhyIncluded []string         `json:"why_included"`
	LineRanges  []string         `json:"line_ranges,omitempty"`
	KeySymbols  []SymbolInfo     `json:"key_symbols,omitempty"`
	Snippets    []ContextSnippet `json:"snippets,omitempty"`
	Constraints []ConstraintItem `json:"constraints,omitempty"`
}

// ContextPackResult is a single-shot, token-budgeted context package for AI coding agents.
type ContextPackResult struct {
	IndexStatus
	Query             string             `json:"query"`
	Mode              string             `json:"mode"` // lightweight | snippets
	TokenBudget       int                `json:"token_budget"`
	EstimatedTokens   int                `json:"estimated_tokens"`
	TruncatedByBudget bool               `json:"truncated_by_budget,omitempty"`
	StaleConstraints  int                `json:"stale_constraints,omitempty"`
	Entries           []ContextPackEntry `json:"entries"`
	Paths             []TracePathItem    `json:"paths,omitempty"`
	RelatedTests      []string           `json:"related_tests,omitempty"`
	CoChangedFiles    []CoChangeImpact   `json:"cochanged_files,omitempty"`
	MatchedRules      []ExternalRule     `json:"matched_rules,omitempty"`
	SuggestedKeywords []string           `json:"suggested_keywords,omitempty"`
}

// --- Deterministic Symbol IDs, Line Ranges, Tokenization & Edge Confidence ---

func assignSymbolIDs(lang, relPath string, syms []SymbolInfo) {
	if len(syms) == 0 {
		return
	}
	langPrefix := strings.ToLower(strings.TrimSpace(lang))
	if langPrefix == "" {
		langPrefix = "code"
	}
	nameCount := make(map[string]int, len(syms))
	for _, s := range syms {
		nameCount[s.Name]++
	}
	for i := range syms {
		if syms[i].ID != "" {
			continue
		}
		if nameCount[syms[i].Name] > 1 {
			syms[i].ID = fmt.Sprintf("%s://%s#%s:%d", langPrefix, relPath, syms[i].Name, syms[i].Line)
		} else {
			syms[i].ID = fmt.Sprintf("%s://%s#%s", langPrefix, relPath, syms[i].Name)
		}
	}
}

func FormatLineRange(start, end int) string {
	if start <= 0 {
		return "L1"
	}
	if end > start {
		return fmt.Sprintf("L%d-L%d", start, end)
	}
	return fmt.Sprintf("L%d", start)
}

var stopQueryTokens = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true, "into": true,
	"how": true, "where": true, "what": true, "when": true, "does": true, "this": true,
	"that": true, "are": true, "was": true, "not": true, "all": true, "get": true,
}

func tokenizeQuery(qLow string) []string {
	raw := strings.FieldsFunc(qLow, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r >= 0x4e00)
	})
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, t := range raw {
		if len(t) < 2 || stopQueryTokens[t] || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) >= 6 {
			break
		}
	}
	return out
}

func minTokenThreshold(n int) int {
	if n <= 1 {
		return 1
	}
	if n == 2 {
		return 2
	}
	return (n + 1) / 2
}

func buildSuggestedKeywords(qLow string, hits []SearchHit, related []string) []string {
	out := make([]string, 0, 6)
	seen := map[string]bool{qLow: true}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if len(s) < 3 || len(out) >= 6 {
			return
		}
		low := strings.ToLower(s)
		if seen[low] || strings.Contains(qLow, low) {
			return
		}
		seen[low] = true
		out = append(out, s)
	}
	for _, h := range hits {
		if h.Symbol != "" {
			add(h.Symbol)
		}
	}
	for _, r := range related {
		add(r)
	}
	return out
}

// EdgeConfidence computes a normalized [0, 1] confidence score from one or more edge evidence kinds.
func EdgeConfidence(kinds []string) float64 {
	if len(kinds) == 0 {
		return 0.50
	}
	best := 0.50
	hasPackage := false
	hasCall := false
	for _, k := range kinds {
		switch k {
		case "import":
			if 0.96 > best {
				best = 0.96
			}
		case "package":
			hasPackage = true
			if 0.78 > best {
				best = 0.78
			}
		case "unique_symbol_reference", "call":
			hasCall = true
			if 0.74 > best {
				best = 0.74
			}
		case "basename":
			if 0.55 > best {
				best = 0.55
			}
		}
	}
	if hasPackage && hasCall {
		best = 0.92
	} else if len(kinds) >= 2 && best < 0.96 {
		best = math.Min(0.95, best+0.05)
	}
	return math.Round(best*100) / 100
}

// EdgeTier classifies numeric edge confidence into a human/agent-friendly trust tier.
func EdgeTier(conf float64) string {
	switch {
	case conf >= 0.90:
		return "confirmed"
	case conf >= 0.74:
		return "high"
	default:
		return "inferred"
	}
}

func buildEdgeLinks(ev map[string][]string) []EdgeLink {
	out := make([]EdgeLink, 0, len(ev))
	for p, kinds := range ev {
		cp := append([]string(nil), kinds...)
		sort.Strings(cp)
		conf := EdgeConfidence(cp)
		out = append(out, EdgeLink{
			Path:       p,
			Kinds:      cp,
			Confidence: conf,
			Tier:       EdgeTier(conf),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence > out[j].Confidence
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// --- Target Resolver (Path | SymbolID | Symbol Name) ---

func resolveTargetPathTx(ctx context.Context, tx *sql.Tx, workspaceID, raw string) (string, error) {
	q := strings.TrimSpace(raw)
	if q == "" {
		return "", nil
	}
	// Support SymbolID like "go://internal/store/store.go#GetProjectPlan"
	if idx := strings.Index(q, "://"); idx != -1 {
		rest := q[idx+3:]
		if hash := strings.Index(rest, "#"); hash != -1 {
			rest = rest[:hash]
		}
		q = rest
	}
	clean := strings.TrimPrefix(filepath.ToSlash(q), "./")
	var exact string
	if err := tx.QueryRowContext(ctx, `SELECT path FROM cg_files WHERE workspace_id = ? AND path = ?`, workspaceID, clean).Scan(&exact); err == nil {
		return exact, nil
	}
	// Suffix match on path or exact symbol match
	qLow := strings.ToLower(clean)
	rows, err := tx.QueryContext(ctx, `SELECT path, symbols_json, rank FROM cg_files WHERE workspace_id = ? ORDER BY rank DESC`, workspaceID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	suffixHit := ""
	symHit := ""
	for rows.Next() {
		var p, symJ string
		var rank float64
		if err := rows.Scan(&p, &symJ, &rank); err != nil {
			return "", err
		}
		pLow := strings.ToLower(p)
		if suffixHit == "" && (strings.HasSuffix(pLow, "/"+qLow) || pLow == qLow) {
			suffixHit = p
		}
		if symHit == "" && strings.Contains(strings.ToLower(symJ), qLow) {
			var syms []SymbolInfo
			_ = json.Unmarshal([]byte(symJ), &syms)
			for _, s := range syms {
				if strings.EqualFold(s.Name, clean) {
					symHit = p
					break
				}
			}
		}
		if suffixHit != "" && symHit != "" {
			break
		}
	}
	if suffixHit != "" {
		return suffixHit, nil
	}
	return symHit, rows.Err()
}

// --- TracePath: Bounded Shortest Dependency / Call Paths ---

func (e *Engine) TracePath(ctx context.Context, workspaceID, source, target string, maxDepth int) (TracePathResult, error) {
	if maxDepth <= 0 {
		maxDepth = 5
	}
	if maxDepth > 8 {
		maxDepth = 8
	}
	res := TracePathResult{
		Source:    strings.TrimSpace(source),
		Target:    strings.TrimSpace(target),
		Direction: "none",
		MaxDepth:  maxDepth,
		Paths:     []TracePathItem{},
	}
	if res.Source == "" || res.Target == "" {
		return res, fmt.Errorf("both source and target are required")
	}

	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	srcPath, err := resolveTargetPathTx(ctx, tx, workspaceID, res.Source)
	if err != nil {
		return res, err
	}
	dstPath, err := resolveTargetPathTx(ctx, tx, workspaceID, res.Target)
	if err != nil {
		return res, err
	}
	res.ResolvedSource = srcPath
	res.ResolvedTarget = dstPath
	if srcPath == "" || dstPath == "" {
		return res, nil
	}
	if srcPath == dstPath {
		res.Direction = "forward"
		res.Paths = []TracePathItem{{Length: 0, MinConfidence: 1.0, Nodes: []string{srcPath}, Hops: []TraceHop{}}}
		return res, nil
	}

	adj := map[string]map[string][]string{}
	rows, err := tx.QueryContext(ctx, `SELECT from_path, to_path, kind FROM cg_edges WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var from, to, kind string
		if err := rows.Scan(&from, &to, &kind); err != nil {
			rows.Close()
			return res, err
		}
		if kind == "call" {
			kind = "unique_symbol_reference"
		}
		if adj[from] == nil {
			adj[from] = map[string][]string{}
		}
		adj[from][to] = append(adj[from][to], kind)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}

	if paths := findBoundedPaths(adj, srcPath, dstPath, maxDepth, 3); len(paths) > 0 {
		res.Direction = "forward"
		res.Paths = paths
		return res, nil
	}
	// Helpful fallback: check reverse direction so users know dependency points the opposite way
	if paths := findBoundedPaths(adj, dstPath, srcPath, maxDepth, 2); len(paths) > 0 {
		res.Direction = "reverse"
		res.Paths = paths
	}
	return res, nil
}

func findBoundedPaths(adj map[string]map[string][]string, start, goal string, maxDepth, maxPaths int) []TracePathItem {
	type state struct {
		node string
		path []string
	}
	queue := []state{{node: start, path: []string{start}}}
	bestDepth := maxDepth + 1
	results := make([]TracePathItem, 0, maxPaths)
	visitDepth := map[string]int{start: 0}

	for len(queue) > 0 && len(results) < maxPaths {
		cur := queue[0]
		queue = queue[1:]
		depth := len(cur.path) - 1
		if depth >= bestDepth+1 || depth >= maxDepth {
			continue
		}
		neighbors := adj[cur.node]
		if len(neighbors) == 0 {
			continue
		}
		// Deterministic highest-confidence-first traversal
		keys := make([]string, 0, len(neighbors))
		for nb := range neighbors {
			keys = append(keys, nb)
		}
		sort.Slice(keys, func(i, j int) bool {
			ci := EdgeConfidence(neighbors[keys[i]])
			cj := EdgeConfidence(neighbors[keys[j]])
			if ci != cj {
				return ci > cj
			}
			return keys[i] < keys[j]
		})
		for _, nb := range keys {
			inPath := false
			for _, p := range cur.path {
				if p == nb {
					inPath = true
					break
				}
			}
			if inPath {
				continue
			}
			nextPath := append(append([]string(nil), cur.path...), nb)
			nextDepth := depth + 1
			if nb == goal {
				if nextDepth < bestDepth {
					bestDepth = nextDepth
				}
				results = append(results, buildTracePathItem(adj, nextPath))
				if len(results) >= maxPaths {
					break
				}
				continue
			}
			if prev, ok := visitDepth[nb]; ok && prev < nextDepth-1 {
				continue
			}
			if prev, ok := visitDepth[nb]; !ok || nextDepth < prev {
				visitDepth[nb] = nextDepth
			}
			if nextDepth < maxDepth && nextDepth <= bestDepth {
				queue = append(queue, state{node: nb, path: nextPath})
			}
		}
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Length != results[j].Length {
			return results[i].Length < results[j].Length
		}
		return results[i].MinConfidence > results[j].MinConfidence
	})
	return results
}

func buildTracePathItem(adj map[string]map[string][]string, nodes []string) TracePathItem {
	hops := make([]TraceHop, 0, len(nodes)-1)
	minConf := 1.0
	for i := 0; i+1 < len(nodes); i++ {
		from, to := nodes[i], nodes[i+1]
		kinds := append([]string(nil), adj[from][to]...)
		sort.Strings(kinds)
		conf := EdgeConfidence(kinds)
		if conf < minConf {
			minConf = conf
		}
		hops = append(hops, TraceHop{
			From:       from,
			To:         to,
			Kinds:      kinds,
			Confidence: conf,
			Tier:       EdgeTier(conf),
		})
	}
	return TracePathItem{
		Length:        len(hops),
		MinConfidence: math.Round(minConf*100) / 100,
		Nodes:         nodes,
		Hops:          hops,
	}
}

// --- Multi-Hop Impact Analysis (Static Graph + Related Tests + Git Co-Change + Constraints) ---

func isTestFilePath(p string) bool {
	low := strings.ToLower(filepath.ToSlash(p))
	base := filepath.Base(low)
	return strings.HasSuffix(base, "_test.go") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.") ||
		strings.HasPrefix(base, "test_") ||
		strings.Contains(low, "/__tests__/") ||
		strings.Contains(low, "/tests/")
}

func (e *Engine) AnalyzeImpact(ctx context.Context, workspaceID, repoPath, target string, maxDepth int) (*ImpactResult, error) {
	if maxDepth <= 0 {
		maxDepth = 3
	}
	if maxDepth > 5 {
		maxDepth = 5
	}
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	resolved, err := resolveTargetPathTx(ctx, tx, workspaceID, target)
	if err != nil {
		return nil, err
	}
	if resolved == "" {
		return nil, nil
	}

	type fileMeta struct {
		module string
		lang   string
		rank   float64
	}
	files := map[string]fileMeta{}
	rows, err := tx.QueryContext(ctx, `SELECT path, module, language, rank FROM cg_files WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p, mod, lang string
		var rank float64
		if err := rows.Scan(&p, &mod, &lang, &rank); err != nil {
			rows.Close()
			return nil, err
		}
		files[p] = fileMeta{module: mod, lang: lang, rank: rank}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	inAdj := map[string]map[string][]string{}  // to -> from -> kinds
	outAdj := map[string]map[string][]string{} // from -> to -> kinds
	erows, err := tx.QueryContext(ctx, `SELECT from_path, to_path, kind FROM cg_edges WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return nil, err
	}
	for erows.Next() {
		var from, to, kind string
		if err := erows.Scan(&from, &to, &kind); err != nil {
			erows.Close()
			return nil, err
		}
		if kind == "call" {
			kind = "unique_symbol_reference"
		}
		if inAdj[to] == nil {
			inAdj[to] = map[string][]string{}
		}
		inAdj[to][from] = append(inAdj[to][from], kind)
		if outAdj[from] == nil {
			outAdj[from] = map[string][]string{}
		}
		outAdj[from][to] = append(outAdj[from][to], kind)
	}
	erows.Close()
	if err := erows.Err(); err != nil {
		return nil, err
	}

	meta := files[resolved]
	res := &ImpactResult{
		Target:          target,
		ResolvedPath:    resolved,
		Module:          meta.module,
		Language:        meta.lang,
		Rank:            meta.rank,
		MaxDepth:        maxDepth,
		RiskFactors:     []string{},
		ImpactedFiles:   []ImpactNode{},
		Dependencies:    buildEdgeLinks(outAdj[resolved]),
		AffectedModules: []string{},
		RelatedTests:    []string{},
	}

	// Multi-hop BFS along incoming edges (callers/importers)
	type qItem struct {
		path string
		hop  int
		conf float64
	}
	visited := map[string]int{resolved: 0}
	queue := []qItem{{path: resolved, hop: 0, conf: 1.0}}
	staticNeighbors := map[string]bool{resolved: true}
	for dep := range outAdj[resolved] {
		staticNeighbors[dep] = true
	}
	modSet := map[string]bool{}
	testSet := map[string]bool{}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.hop >= maxDepth {
			continue
		}
		for caller, kinds := range inAdj[cur.path] {
			if _, seen := visited[caller]; seen {
				continue
			}
			hop := cur.hop + 1
			visited[caller] = hop
			staticNeighbors[caller] = true
			edgeConf := EdgeConfidence(kinds)
			pathConf := math.Round(cur.conf*edgeConf*100) / 100
			if pathConf < 0.30 {
				continue
			}
			cm := files[caller]
			isTest := isTestFilePath(caller)
			via := ""
			if cur.path != resolved {
				via = cur.path
			}
			cpKinds := append([]string(nil), kinds...)
			sort.Strings(cpKinds)
			res.ImpactedFiles = append(res.ImpactedFiles, ImpactNode{
				Path:       caller,
				Module:     cm.module,
				Language:   cm.lang,
				Hop:        hop,
				Confidence: pathConf,
				Tier:       EdgeTier(pathConf),
				Kinds:      cpKinds,
				Via:        via,
				Rank:       cm.rank,
				IsTest:     isTest,
			})
			if hop == 1 {
				res.DirectCallers++
			} else {
				res.IndirectCallers++
			}
			if cm.module != "" && cm.module != meta.module {
				modSet[cm.module] = true
			}
			if isTest {
				testSet[caller] = true
			}
			if hop < maxDepth && len(res.ImpactedFiles) < 80 {
				queue = append(queue, qItem{path: caller, hop: hop, conf: pathConf})
			}
		}
	}

	// Discover sibling / stem-matched test files even if no direct edge exists
	dir := filepath.ToSlash(filepath.Dir(resolved))
	stem := strings.TrimSuffix(filepath.Base(resolved), filepath.Ext(resolved))
	stemLow := strings.ToLower(stem)
	for p := range files {
		if p == resolved || !isTestFilePath(p) {
			continue
		}
		pDir := filepath.ToSlash(filepath.Dir(p))
		pBase := strings.ToLower(filepath.Base(p))
		if pDir == dir || (len(stemLow) >= 3 && strings.Contains(pBase, stemLow)) {
			testSet[p] = true
		}
	}

	sort.Slice(res.ImpactedFiles, func(i, j int) bool {
		if res.ImpactedFiles[i].Hop != res.ImpactedFiles[j].Hop {
			return res.ImpactedFiles[i].Hop < res.ImpactedFiles[j].Hop
		}
		if res.ImpactedFiles[i].Confidence != res.ImpactedFiles[j].Confidence {
			return res.ImpactedFiles[i].Confidence > res.ImpactedFiles[j].Confidence
		}
		return res.ImpactedFiles[i].Rank > res.ImpactedFiles[j].Rank
	})
	if len(res.ImpactedFiles) > 40 {
		res.ImpactedFiles = res.ImpactedFiles[:40]
	}

	for m := range modSet {
		res.AffectedModules = append(res.AffectedModules, m)
	}
	sort.Strings(res.AffectedModules)
	for t := range testSet {
		res.RelatedTests = append(res.RelatedTests, t)
	}
	sort.Strings(res.RelatedTests)
	if len(res.RelatedTests) > 15 {
		res.RelatedTests = res.RelatedTests[:15]
	}

	// Load lightweight FRAS constraints for target & its module
	res.Constraints, _ = e.listConstraintsForTargetsTx(ctx, tx, workspaceID, []string{resolved, meta.module})

	// Fuse Git Co-Change & Recent Churn (best-effort, fast local git log)
	if strings.TrimSpace(repoPath) != "" {
		gitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		dash := scm.BuildDashboard(gitCtx, repoPath, 120)
		for _, cc := range dash.CoChanges {
			var partner string
			if cc.FileA == resolved {
				partner = cc.FileB
			} else if cc.FileB == resolved {
				partner = cc.FileA
			}
			if partner != "" {
				res.CoChangedFiles = append(res.CoChangedFiles, CoChangeImpact{
					Path:       partner,
					Count:      cc.Count,
					Confidence: math.Round(cc.Confidence*100) / 100,
					StaticEdge: staticNeighbors[partner],
				})
			}
		}
		sort.Slice(res.CoChangedFiles, func(i, j int) bool {
			if res.CoChangedFiles[i].Count != res.CoChangedFiles[j].Count {
				return res.CoChangedFiles[i].Count > res.CoChangedFiles[j].Count
			}
			return res.CoChangedFiles[i].Confidence > res.CoChangedFiles[j].Confidence
		})
		if len(res.CoChangedFiles) > 10 {
			res.CoChangedFiles = res.CoChangedFiles[:10]
		}
		for _, rf := range dash.Risks {
			if rf.Path == resolved {
				if rf.Kind == "revert" {
					res.RecentReverts += rf.Count
				} else {
					res.RecentCommits += rf.Count
				}
			}
		}
		if res.RecentCommits == 0 {
			for _, c := range dash.Commits {
				for _, f := range c.Files {
					if f == resolved {
						res.RecentCommits++
						if c.IsRevert {
							res.RecentReverts++
						}
						break
					}
				}
			}
		}
	}

	// Explainable Risk Score (0..100)
	score := 10
	if meta.rank >= 60 {
		score += 24
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("核心结构枢纽 (rank %.1f)", meta.rank))
	} else if meta.rank >= 30 {
		score += 12
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("中高中心度节点 (rank %.1f)", meta.rank))
	}
	totalCallers := res.DirectCallers + res.IndirectCallers
	if totalCallers >= 10 {
		score += 26
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("波及 %d 个上游文件 (%d 直接 / %d 间接)", totalCallers, res.DirectCallers, res.IndirectCallers))
	} else if totalCallers >= 3 {
		score += 14
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("波及 %d 个上游文件 (%d 直接 / %d 间接)", totalCallers, res.DirectCallers, res.IndirectCallers))
	}
	if len(res.AffectedModules) >= 2 {
		score += 14
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("跨 %d 个模块传播", len(res.AffectedModules)))
	}
	hiddenCoChanges := 0
	for _, cc := range res.CoChangedFiles {
		if !cc.StaticEdge {
			hiddenCoChanges++
		}
	}
	if hiddenCoChanges > 0 {
		score += 10
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("存在 %d 个无静态导入但历史高频共变文件", hiddenCoChanges))
	}
	if res.RecentReverts > 0 {
		score += 16
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("近期存在 %d 次回滚记录", res.RecentReverts))
	} else if res.RecentCommits >= 5 {
		score += 8
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("近期高频变更 (%d 次提交)", res.RecentCommits))
	}
	if len(res.RelatedTests) == 0 && totalCallers > 0 {
		score += 8
		res.RiskFactors = append(res.RiskFactors, "未发现直接关联的测试文件")
	}
	if len(res.Constraints) > 0 {
		res.RiskFactors = append(res.RiskFactors, fmt.Sprintf("命中 %d 条模块/文件红线约束", len(res.Constraints)))
	}
	if score > 100 {
		score = 100
	}
	res.RiskScore = score
	switch {
	case score >= 75:
		res.RiskLevel = "critical"
	case score >= 52:
		res.RiskLevel = "high"
	case score >= 28:
		res.RiskLevel = "medium"
	default:
		res.RiskLevel = "low"
	}
	return res, nil
}
