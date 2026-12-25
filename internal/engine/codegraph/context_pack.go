package codegraph

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// --- Lightweight FRAS Constraints & Live Drift Detection ---

func newConstraintID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "cgc_" + hex.EncodeToString(b[:])
}

func (e *Engine) SaveConstraint(ctx context.Context, in ConstraintItem) (ConstraintItem, error) {
	in.WorkspaceID = strings.TrimSpace(in.WorkspaceID)
	in.Target = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(in.Target)), "./")
	in.TargetType = strings.ToLower(strings.TrimSpace(in.TargetType))
	if in.TargetType == "" {
		in.TargetType = "file"
	}
	if in.WorkspaceID == "" || in.Target == "" || strings.TrimSpace(in.Constraints) == "" {
		return ConstraintItem{}, fmt.Errorf("workspace_id, target, and constraints are required")
	}
	if in.ID == "" {
		// Upsert by (workspace_id, target, target_type) if one already exists
		var existingID string
		_ = e.db.QueryRowContext(ctx,
			`SELECT id FROM cg_constraints WHERE workspace_id = ? AND target = ? AND target_type = ? LIMIT 1`,
			in.WorkspaceID, in.Target, in.TargetType,
		).Scan(&existingID)
		if existingID != "" {
			in.ID = existingID
		} else {
			in.ID = newConstraintID()
		}
	}
	status, _ := readStatus(ctx, e.db, in.WorkspaceID)
	in.BaseRev = status.Revision
	in.BaseMTimeNS = 0
	if in.TargetType == "file" {
		_ = e.db.QueryRowContext(ctx,
			`SELECT mtime_ns FROM cg_files WHERE workspace_id = ? AND path = ?`,
			in.WorkspaceID, in.Target,
		).Scan(&in.BaseMTimeNS)
	}
	in.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	_, err := e.db.ExecContext(ctx, `
		INSERT INTO cg_constraints(id, workspace_id, target, target_type, summary, constraints, api_contract, base_rev, base_mtime_ns, updated_at, author)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			target = excluded.target,
			target_type = excluded.target_type,
			summary = excluded.summary,
			constraints = excluded.constraints,
			api_contract = excluded.api_contract,
			base_rev = excluded.base_rev,
			base_mtime_ns = excluded.base_mtime_ns,
			updated_at = excluded.updated_at,
			author = excluded.author
	`, in.ID, in.WorkspaceID, in.Target, in.TargetType, in.Summary, in.Constraints, in.APIContract, in.BaseRev, in.BaseMTimeNS, in.UpdatedAt, in.Author)
	if err != nil {
		return ConstraintItem{}, err
	}
	in.Stale = false
	in.StaleReason = ""
	return in, nil
}

func (e *Engine) DeleteConstraint(ctx context.Context, workspaceID, id string) error {
	_, err := e.db.ExecContext(ctx, `DELETE FROM cg_constraints WHERE workspace_id = ? AND id = ?`, workspaceID, id)
	return err
}

func (e *Engine) ListConstraints(ctx context.Context, workspaceID, targetFilter string) ([]ConstraintItem, error) {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	filter := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(targetFilter)), "./")
	var targets []string
	if filter != "" {
		targets = []string{filter}
	}
	return e.listConstraintsForTargetsTx(ctx, tx, workspaceID, targets)
}

func (e *Engine) listConstraintsForTargetsTx(ctx context.Context, tx *sql.Tx, workspaceID string, targets []string) ([]ConstraintItem, error) {
	status, _ := readStatus(ctx, tx, workspaceID)
	var rows *sql.Rows
	var err error
	if len(targets) == 0 {
		rows, err = tx.QueryContext(ctx, `
			SELECT id, workspace_id, target, target_type, summary, constraints, api_contract, base_rev, base_mtime_ns, updated_at, author
			FROM cg_constraints
			WHERE workspace_id = ?
			ORDER BY updated_at DESC
		`, workspaceID)
	} else {
		cleanTargets := make([]string, 0, len(targets))
		seen := map[string]bool{}
		for _, t := range targets {
			t = strings.TrimSpace(t)
			if t != "" && !seen[t] {
				seen[t] = true
				cleanTargets = append(cleanTargets, t)
			}
		}
		if len(cleanTargets) == 0 {
			return []ConstraintItem{}, nil
		}
		placeholders := strings.Repeat("?,", len(cleanTargets))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, 0, len(cleanTargets)+1)
		args = append(args, workspaceID)
		for _, t := range cleanTargets {
			args = append(args, t)
		}
		rows, err = tx.QueryContext(ctx, `
			SELECT id, workspace_id, target, target_type, summary, constraints, api_contract, base_rev, base_mtime_ns, updated_at, author
			FROM cg_constraints
			WHERE workspace_id = ? AND target IN (`+placeholders+`)
			ORDER BY updated_at DESC
		`, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ConstraintItem, 0)
	for rows.Next() {
		var c ConstraintItem
		if err := rows.Scan(&c.ID, &c.WorkspaceID, &c.Target, &c.TargetType, &c.Summary, &c.Constraints, &c.APIContract, &c.BaseRev, &c.BaseMTimeNS, &c.UpdatedAt, &c.Author); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Evaluate live drift status (`stale`)
	for i := range out {
		c := &out[i]
		switch c.TargetType {
		case "file":
			var curMTime int64
			err := tx.QueryRowContext(ctx, `SELECT mtime_ns FROM cg_files WHERE workspace_id = ? AND path = ?`, workspaceID, c.Target).Scan(&curMTime)
			if err == sql.ErrNoRows {
				c.Stale = true
				c.StaleReason = "目标文件已删除或未在当前索引中"
			} else if err == nil && c.BaseMTimeNS > 0 && curMTime != c.BaseMTimeNS {
				c.Stale = true
				c.StaleReason = "文件自红线记录后已发生变更，建议复核"
			}
		case "module":
			if c.BaseRev != "" && status.Revision != "" && c.BaseRev != status.Revision {
				c.Stale = true
				c.StaleReason = fmt.Sprintf("仓库提交已从 %s 演进至 %s", shortRev(c.BaseRev), shortRev(status.Revision))
			}
		case "table":
			if c.BaseRev != "" && status.Revision != "" && c.BaseRev != status.Revision {
				c.Stale = true
				c.StaleReason = fmt.Sprintf("代码基线已更新 (%s → %s)，请核对表约束", shortRev(c.BaseRev), shortRev(status.Revision))
			}
		}
	}
	return out, nil
}

func shortRev(r string) string {
	r = strings.TrimSpace(r)
	if len(r) > 8 {
		return r[:8]
	}
	return r
}

// --- Database Table <-> Code Linkage ---

var sqlVerbRx = regexp.MustCompile(`(?i)\b(SELECT|INSERT\s+INTO|UPDATE|DELETE\s+FROM|FROM|JOIN|CREATE\s+TABLE|ALTER\s+TABLE|DROP\s+TABLE)\b`)

func (e *Engine) FindTableReferences(ctx context.Context, workspaceID, table string, limit int) (TableImpactResult, error) {
	raw := strings.TrimSpace(table)
	norm := raw
	if dot := strings.LastIndex(norm, "."); dot != -1 {
		norm = norm[dot+1:]
	}
	norm = strings.Trim(norm, "`\"[] ")
	if limit <= 0 || limit > 40 {
		limit = 20
	}
	res := TableImpactResult{
		Table:        raw,
		Normalized:   norm,
		References:   []TableCodeRef{},
		RelatedTests: []string{},
	}
	if norm == "" {
		return res, nil
	}

	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	normLow := strings.ToLower(norm)
	ftsExpr := `"` + strings.ReplaceAll(norm, `"`, ``) + `"`
	rows, err := tx.QueryContext(ctx, `
		SELECT path, language, content, bm25(cg_fts) AS bm
		FROM cg_fts
		WHERE workspace_id = ? AND cg_fts MATCH ?
		ORDER BY bm ASC
		LIMIT ?
	`, workspaceID, ftsExpr, limit*3)
	if err != nil {
		return res, err
	}

	tableWordRx := regexp.MustCompile(`(?i)(^|[^a-z0-9_])` + regexp.QuoteMeta(norm) + `([^a-z0-9_]|$)`)
	testSet := map[string]bool{}
	for rows.Next() {
		var p, lang, content string
		var bm float64
		if err := rows.Scan(&p, &lang, &content, &bm); err != nil {
			rows.Close()
			return res, err
		}
		lines := strings.Split(content, "\n")
		bestLine := 0
		bestSnip := ""
		hasSQL := false
		for i, ln := range lines {
			if !tableWordRx.MatchString(ln) {
				continue
			}
			isSQL := sqlVerbRx.MatchString(ln)
			if bestLine == 0 || (isSQL && !hasSQL) {
				bestLine = i + 1
				bestSnip = trimSnippet(ln)
				hasSQL = isSQL
				if hasSQL {
					break
				}
			}
		}
		if bestLine == 0 {
			continue
		}
		pLow := strings.ToLower(p)
		role := "reference"
		reasons := []string{"table_identifier_match"}
		score := math.Max(20.0, 75.0-bm)
		switch {
		case isTestFilePath(p):
			role = "test"
			testSet[p] = true
			reasons = append(reasons, "test_file")
		case strings.Contains(pLow, "migrat") || strings.HasSuffix(pLow, ".sql") || strings.Contains(strings.ToUpper(bestSnip), "CREATE TABLE") || strings.Contains(strings.ToUpper(bestSnip), "ALTER TABLE"):
			role = "migration"
			score += 22
			reasons = append(reasons, "ddl_or_migration")
		case hasSQL:
			role = "sql_query"
			score += 20
			reasons = append(reasons, "sql_statement_reference")
		case strings.Contains(pLow, "model") || strings.Contains(pLow, "entity") || strings.Contains(pLow, "store") || strings.Contains(pLow, "repo") || strings.Contains(pLow, "schema") || strings.Contains(strings.ToLower(bestSnip), "tablename") || strings.Contains(strings.ToLower(bestSnip), "@table"):
			role = "model"
			score += 15
			reasons = append(reasons, "model_or_store_layer")
		}
		if strings.Contains(pLow, normLow) {
			score += 10
			reasons = append(reasons, "path_match")
		}
		res.References = append(res.References, TableCodeRef{
			Path:      p,
			Module:    moduleForRelPath(p),
			Language:  lang,
			Role:      role,
			Line:      bestLine,
			LineRange: FormatLineRange(bestLine, bestLine),
			Snippet:   bestSnip,
			Score:     math.Round(score*10) / 10,
			Reasons:   reasons,
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}

	sort.Slice(res.References, func(i, j int) bool { return res.References[i].Score > res.References[j].Score })
	res.TotalMatches = len(res.References)
	if len(res.References) > limit {
		res.References = res.References[:limit]
	}
	for t := range testSet {
		res.RelatedTests = append(res.RelatedTests, t)
	}
	sort.Strings(res.RelatedTests)
	res.Constraints, _ = e.listConstraintsForTargetsTx(ctx, tx, workspaceID, []string{raw, norm})
	return res, nil
}

// --- Token-Aware Code Context Pack (Fast-Context Lightweight + Budgeted Snippets) ---

func estimateTokens(s string) int {
	if len(s) == 0 {
		return 0
	}
	return (len(s) + 3) / 4
}

func matchSimpleGlob(glob, relPath string) bool {
	g := strings.TrimSpace(filepath.ToSlash(glob))
	p := filepath.ToSlash(relPath)
	if g == "" || g == "*" || g == "**" || g == "**/*" {
		return true
	}
	if strings.HasSuffix(g, "/**") {
		pref := strings.TrimSuffix(g, "/**")
		return p == pref || strings.HasPrefix(p, pref+"/")
	}
	if ok, _ := filepath.Match(g, p); ok {
		return true
	}
	if ok, _ := filepath.Match(g, filepath.Base(p)); ok {
		return true
	}
	return strings.Contains(p, strings.Trim(g, "*"))
}

func readBoundedExcerpt(repoPath, relPath string, startLine, endLine, maxLines int) string {
	if repoPath == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(repoPath, filepath.FromSlash(relPath)))
	if err != nil {
		return ""
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) == 0 {
		return ""
	}
	if startLine < 1 {
		startLine = 1
	}
	if endLine < startLine {
		endLine = startLine + 12
	}
	// Expand 2 lines of context above/below single-line hits
	if endLine == startLine {
		startLine = max(1, startLine-2)
		endLine = startLine + 10
	}
	if endLine-startLine+1 > maxLines {
		endLine = startLine + maxLines - 1
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}
	if startLine > len(lines) {
		return ""
	}
	var b strings.Builder
	for i := startLine; i <= endLine; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i, lines[i-1])
	}
	return strings.TrimRight(b.String(), "\n")
}

func (e *Engine) BuildContextPack(ctx context.Context, workspaceID, repoPath string, req ContextPackRequest) (ContextPackResult, error) {
	if req.TokenBudget <= 0 {
		req.TokenBudget = 4000
	}
	if req.TokenBudget > 24000 {
		req.TokenBudget = 24000
	}
	if req.MaxFiles <= 0 || req.MaxFiles > 20 {
		req.MaxFiles = 8
	}
	mode := "lightweight"
	if req.IncludeSnippets {
		mode = "snippets"
	}

	out := ContextPackResult{
		Query:        strings.TrimSpace(req.Query),
		Mode:         mode,
		TokenBudget:  req.TokenBudget,
		Entries:      []ContextPackEntry{},
		Paths:        []TracePathItem{},
		RelatedTests: []string{},
	}

	searchRes, err := e.SearchContext(ctx, workspaceID, out.Query, req.Language, req.PathPrefix, 30)
	if err != nil {
		return out, err
	}
	out.IndexStatus = searchRes.IndexStatus
	out.SuggestedKeywords = searchRes.SuggestedKeywords

	type aggFile struct {
		path      string
		module    string
		language  string
		score     float64
		reasons   []string
		reasonSet map[string]bool
		ranges    []string
		rangeSet  map[string]bool
		hitLines  [][2]int
		hitSyms   []string
	}
	byFile := map[string]*aggFile{}
	ensureFile := func(p, mod, lang string) *aggFile {
		if f, ok := byFile[p]; ok {
			return f
		}
		f := &aggFile{
			path:      p,
			module:    mod,
			language:  lang,
			reasonSet: map[string]bool{},
			rangeSet:  map[string]bool{},
		}
		byFile[p] = f
		return f
	}
	addReason := func(f *aggFile, r string) {
		if r != "" && !f.reasonSet[r] {
			f.reasonSet[r] = true
			f.reasons = append(f.reasons, r)
		}
	}
	addRange := func(f *aggFile, start, end int, sym string) {
		lr := FormatLineRange(start, end)
		if !f.rangeSet[lr] && len(f.ranges) < 6 {
			f.rangeSet[lr] = true
			f.ranges = append(f.ranges, lr)
			f.hitLines = append(f.hitLines, [2]int{start, end})
			f.hitSyms = append(f.hitSyms, sym)
		}
	}

	for _, fp := range req.FocusFiles {
		clean := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(fp)), "./")
		if clean == "" {
			continue
		}
		f := ensureFile(clean, moduleForRelPath(clean), detectFriendlyLang(clean))
		f.score += 180
		addReason(f, "focus_file")
	}

	for _, h := range searchRes.Hits {
		f := ensureFile(h.Path, h.Module, h.Language)
		if h.Score > f.score {
			f.score = h.Score
		} else {
			f.score += 8
		}
		for _, r := range h.WhyMatched {
			addReason(f, r)
		}
		addRange(f, h.Line, h.EndLine, h.Symbol)
	}

	ordered := make([]*aggFile, 0, len(byFile))
	for _, f := range byFile {
		ordered = append(ordered, f)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].score != ordered[j].score {
			return ordered[i].score > ordered[j].score
		}
		return ordered[i].path < ordered[j].path
	})
	if len(ordered) > req.MaxFiles {
		ordered = ordered[:req.MaxFiles]
	}

	// Enrich each selected file with symbols, rank, constraints, and optional budgeted snippets
	usedTokens := 250 // reserve for metadata envelope
	testSet := map[string]bool{}
	ruleSet := map[string]bool{}
	staleCount := 0

	for _, af := range ordered {
		det, err := e.GetFileDetail(workspaceID, af.path)
		if err != nil || det == nil {
			continue
		}
		entry := ContextPackEntry{
			Path:        det.Path,
			Module:      det.Module,
			Language:    det.Language,
			Rank:        det.Rank,
			Score:       math.Round(af.score*10) / 10,
			WhyIncluded: af.reasons,
			LineRanges:  af.ranges,
			Constraints: det.Constraints,
		}
		for _, c := range det.Constraints {
			if c.Stale {
				staleCount++
			}
		}
		// Pick top key symbols (prefer matched symbols first, up to 6)
		symCap := 6
		for _, s := range det.Symbols {
			if len(entry.KeySymbols) >= symCap {
				break
			}
			entry.KeySymbols = append(entry.KeySymbols, s)
		}

		// Match external CodeRules
		for _, r := range req.ExternalRules {
			if !ruleSet[r.ScopeGlob+"::"+r.Content] && matchSimpleGlob(r.ScopeGlob, det.Path) {
				ruleSet[r.ScopeGlob+"::"+r.Content] = true
				out.MatchedRules = append(out.MatchedRules, r)
			}
		}

		// Estimate entry metadata cost before adding snippets
		metaBytes, _ := json.Marshal(entry)
		entryTok := estimateTokens(string(metaBytes))
		if usedTokens+entryTok > req.TokenBudget && len(out.Entries) > 0 {
			out.TruncatedByBudget = true
			break
		}
		usedTokens += entryTok

		if req.IncludeSnippets && repoPath != "" {
			remain := req.TokenBudget - usedTokens
			if remain > 120 {
				linesToRead := af.hitLines
				symsToRead := af.hitSyms
				if len(linesToRead) == 0 && len(det.Symbols) > 0 {
					linesToRead = [][2]int{{det.Symbols[0].Line, det.Symbols[0].EndLine}}
					symsToRead = []string{det.Symbols[0].Name}
				}
				for idx, lr := range linesToRead {
					if idx >= 2 {
						break
					}
					code := readBoundedExcerpt(repoPath, det.Path, lr[0], lr[1], 36)
					if code == "" {
						continue
					}
					snipTok := estimateTokens(code) + 20
					if usedTokens+snipTok > req.TokenBudget {
						out.TruncatedByBudget = true
						break
					}
					symName := ""
					if idx < len(symsToRead) {
						symName = symsToRead[idx]
					}
					entry.Snippets = append(entry.Snippets, ContextSnippet{
						LineRange: FormatLineRange(lr[0], lr[1]),
						Symbol:    symName,
						Code:      code,
					})
					usedTokens += snipTok
				}
			}
		}

		out.Entries = append(out.Entries, entry)
	}

	// Auto-trace dependency/call path between the top 2 files if distinct
	if len(out.Entries) >= 2 {
		if tp, err := e.TracePath(ctx, workspaceID, out.Entries[0].Path, out.Entries[1].Path, 4); err == nil && len(tp.Paths) > 0 {
			out.Paths = append(out.Paths, tp.Paths[0])
		}
	}

	// Pull related tests & Git co-changes from the primary matched file
	if len(out.Entries) > 0 && (req.IncludeTests || req.IncludeHistory) {
		impactRepo := ""
		if req.IncludeHistory {
			impactRepo = repoPath
		}
		if imp, err := e.AnalyzeImpact(ctx, workspaceID, impactRepo, out.Entries[0].Path, 2); err == nil && imp != nil {
			if req.IncludeTests {
				for _, t := range imp.RelatedTests {
					testSet[t] = true
				}
			}
			if req.IncludeHistory {
				out.CoChangedFiles = imp.CoChangedFiles
			}
		}
	}
	for t := range testSet {
		out.RelatedTests = append(out.RelatedTests, t)
	}
	sort.Strings(out.RelatedTests)
	if len(out.RelatedTests) > 10 {
		out.RelatedTests = out.RelatedTests[:10]
	}

	out.StaleConstraints = staleCount
	enforceContextPackHardBudget(&out)
	return out, nil
}

// enforceContextPackHardBudget guarantees out.EstimatedTokens stays within out.TokenBudget
// by progressively shedding lowest-priority optional fields while preserving the core matched files.
func enforceContextPackHardBudget(out *ContextPackResult) {
	if out == nil {
		return
	}
	measure := func() int {
		b, _ := json.Marshal(out)
		return estimateTokens(string(b))
	}
	tok := measure()
	if out.TokenBudget <= 0 || tok <= out.TokenBudget {
		out.EstimatedTokens = tok
		return
	}
	out.TruncatedByBudget = true

	// Stage 1: drop non-essential discovery extras
	if len(out.SuggestedKeywords) > 0 || len(out.MatchedRules) > 0 {
		out.SuggestedKeywords = nil
		out.MatchedRules = nil
		if tok = measure(); tok <= out.TokenBudget {
			out.EstimatedTokens = tok
			return
		}
	}
	// Stage 2: drop paths, co-changes, and related tests
	if len(out.CoChangedFiles) > 0 || len(out.Paths) > 0 {
		out.CoChangedFiles = nil
		out.Paths = nil
		if tok = measure(); tok <= out.TokenBudget {
			out.EstimatedTokens = tok
			return
		}
	}
	if len(out.RelatedTests) > 0 {
		out.RelatedTests = nil
		if tok = measure(); tok <= out.TokenBudget {
			out.EstimatedTokens = tok
			return
		}
	}
	// Stage 3: shed code snippets from tail entries first
	for i := len(out.Entries) - 1; i >= 0 && tok > out.TokenBudget; i-- {
		if len(out.Entries[i].Snippets) > 0 {
			out.Entries[i].Snippets = nil
			tok = measure()
		}
	}
	if tok <= out.TokenBudget {
		out.EstimatedTokens = tok
		return
	}
	// Stage 4: compact symbol lists & secondary reasons
	for i := len(out.Entries) - 1; i >= 0 && tok > out.TokenBudget; i-- {
		if len(out.Entries[i].KeySymbols) > 2 {
			out.Entries[i].KeySymbols = out.Entries[i].KeySymbols[:2]
			tok = measure()
		}
	}
	for i := len(out.Entries) - 1; i >= 0 && tok > out.TokenBudget; i-- {
		if len(out.Entries[i].KeySymbols) > 0 || len(out.Entries[i].Constraints) > 0 || len(out.Entries[i].WhyIncluded) > 1 {
			out.Entries[i].KeySymbols = nil
			out.Entries[i].Constraints = nil
			if len(out.Entries[i].WhyIncluded) > 1 {
				out.Entries[i].WhyIncluded = out.Entries[i].WhyIncluded[:1]
			}
			tok = measure()
		}
	}
	// Stage 5: drop lowest-ranked tail entries, keeping at least the top entry
	for len(out.Entries) > 1 && tok > out.TokenBudget {
		out.Entries = out.Entries[:len(out.Entries)-1]
		tok = measure()
	}
	out.EstimatedTokens = tok
}
