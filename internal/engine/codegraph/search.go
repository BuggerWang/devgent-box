package codegraph

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
)

// Search performs hybrid symbol-definition + SQLite FTS5 code search (local fast-context).
func (e *Engine) Search(workspaceID, query, langFilter, pathPrefix string, limit int) (SearchResult, error) {
	return e.SearchContext(context.Background(), workspaceID, query, langFilter, pathPrefix, limit)
}

func (e *Engine) SearchContext(ctx context.Context, workspaceID, query, langFilter, pathPrefix string, limit int) (SearchResult, error) {
	if limit <= 0 || limit > 60 {
		limit = 20
	}
	q := strings.TrimSpace(query)
	res := SearchResult{Query: q, Hits: []SearchHit{}}
	if q == "" {
		return res, nil
	}
	qLow := strings.ToLower(q)
	langLow := strings.ToLower(strings.TrimSpace(langFilter))
	prefClean := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(pathPrefix)), "./")

	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	res.IndexStatus, err = readStatus(ctx, tx, workspaceID)
	if err != nil {
		return res, err
	}
	// Match JSON-escaped fragments, including quotes and HTML escapes.
	encoded, _ := json.Marshal(qLow)
	needle := string(encoded[1 : len(encoded)-1])
	qTokens := tokenizeQuery(qLow)
	multiToken := len(qTokens) > 1
	// 1. Symbol & path matches (highest precision)
	rows, err := tx.QueryContext(ctx, `
		SELECT path, module, language, symbols_json, rank, indexed_at
		FROM cg_files
		WHERE workspace_id = ?
		ORDER BY rank DESC
	`, workspaceID)
	if err != nil {
		return res, err
	}

	seen := map[string]bool{}
	relatedSyms := make([]string, 0, 16)
	for rows.Next() {
		var p, mod, lang, symJ, idxAt string
		var rank float64
		if err := rows.Scan(&p, &mod, &lang, &symJ, &rank, &idxAt); err != nil {
			rows.Close()
			return res, err
		}
		if idxAt > res.IndexedAt {
			res.IndexedAt = idxAt
		}
		if langLow != "" && strings.ToLower(lang) != langLow {
			continue
		}
		if prefClean != "" && !strings.HasPrefix(p, prefClean) {
			continue
		}
		pLow := strings.ToLower(p)
		pathMatch := strings.Contains(pLow, qLow)
		pathTokenHits := 0
		if !pathMatch && multiToken {
			for _, tk := range qTokens {
				if strings.Contains(pLow, tk) {
					pathTokenHits++
				}
			}
			if pathTokenHits >= 2 || (pathTokenHits == len(qTokens) && pathTokenHits > 0) {
				pathMatch = true
			}
		}
		symLow := ""
		symCandidate := false
		if !multiToken {
			symCandidate = strings.Contains(strings.ToLower(symJ), needle)
		} else {
			symLow = strings.ToLower(symJ)
			for _, tk := range qTokens {
				if strings.Contains(symLow, tk) {
					symCandidate = true
					break
				}
			}
		}
		if !pathMatch && !symCandidate {
			continue
		}
		var syms []SymbolInfo
		_ = json.Unmarshal([]byte(symJ), &syms)
		assignSymbolIDs(lang, p, syms)
		for _, s := range syms {
			sn := strings.ToLower(s.Name)
			sigLow := strings.ToLower(s.Signature)
			exact := sn == qLow
			prefix := !exact && strings.HasPrefix(sn, qLow)
			substr := !exact && !prefix && strings.Contains(sn, qLow)
			matchedTokens := 0
			exactTokenHit := false
			if multiToken && !exact && !prefix && !substr {
				for _, tk := range qTokens {
					if sn == tk {
						exactTokenHit = true
						matchedTokens++
					} else if strings.Contains(sn, tk) || strings.Contains(sigLow, tk) || strings.Contains(pLow, tk) {
						matchedTokens++
					}
				}
			}
			if exact || prefix || substr || (multiToken && (matchedTokens >= minTokenThreshold(len(qTokens)) || exactTokenHit)) {
				score := 100.0 + rank*0.2
				conf := 0.78
				reasons := make([]string, 0, 4)
				if exact {
					score += 80
					conf = 0.99
					reasons = append(reasons, "exact_symbol_match")
				} else if prefix {
					score += 40
					conf = 0.92
					reasons = append(reasons, "prefix_symbol_match")
				} else if substr {
					conf = 0.84
					reasons = append(reasons, "symbol_substring_match")
				} else if exactTokenHit && matchedTokens < minTokenThreshold(len(qTokens)) {
					score = 96.0 + rank*0.2
					conf = 0.88
					reasons = append(reasons, "exact_token_symbol_match")
				} else {
					ratio := float64(matchedTokens) / float64(len(qTokens))
					score = 82.0 + ratio*48.0 + rank*0.2
					conf = math.Round((0.68+ratio*0.24)*100) / 100
					reasons = append(reasons, fmt.Sprintf("multi_token_symbol_match(%d/%d)", matchedTokens, len(qTokens)))
				}
				if pathMatch {
					score += 10
					reasons = append(reasons, "path_match")
				}
				if rank >= 40 {
					reasons = append(reasons, fmt.Sprintf("hub_centrality(rank=%.1f)", rank))
				}
				key := fmt.Sprintf("%s:%d", p, s.Line)
				if !seen[key] {
					seen[key] = true
					res.Hits = append(res.Hits, SearchHit{
						Path:       p,
						Module:     mod,
						Language:   lang,
						MatchType:  "symbol",
						Symbol:     s.Name,
						SymbolID:   s.ID,
						Kind:       s.Kind,
						Line:       s.Line,
						EndLine:    s.EndLine,
						LineRange:  FormatLineRange(s.Line, s.EndLine),
						Snippet:    s.Signature,
						Score:      math.Round(score*10) / 10,
						Confidence: conf,
						WhyMatched: reasons,
					})
					if len(relatedSyms) < 16 {
						relatedSyms = append(relatedSyms, s.Name)
					}
				}
			}
		}
		if pathMatch {
			key := p + ":0"
			if !seen[key] {
				seen[key] = true
				reasons := []string{"path_match"}
				conf := 0.85
				score := 75.0 + rank*0.2
				if !strings.Contains(pLow, qLow) && multiToken {
					reasons = []string{fmt.Sprintf("multi_token_path_match(%d/%d)", pathTokenHits, len(qTokens))}
					conf = 0.74
					score = 68.0 + float64(pathTokenHits)*6.0 + rank*0.2
				}
				if rank >= 40 {
					reasons = append(reasons, fmt.Sprintf("hub_centrality(rank=%.1f)", rank))
				}
				res.Hits = append(res.Hits, SearchHit{
					Path:       p,
					Module:     mod,
					Language:   lang,
					MatchType:  "path",
					Line:       1,
					LineRange:  "L1",
					Snippet:    fmt.Sprintf("%s (%s · %d symbols)", p, lang, len(syms)),
					Score:      math.Round(score*10) / 10,
					Confidence: conf,
					WhyMatched: reasons,
				})
				if len(relatedSyms) < 16 {
					for _, s := range syms {
						if len(relatedSyms) >= 16 {
							break
						}
						relatedSyms = append(relatedSyms, s.Name)
					}
				}
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}

	// 2. FTS5 full-text snippet search for code lines / comments / strings
	ftsExpr := buildFTSQuery(q)
	if ftsExpr != "" {
		frows, err := tx.QueryContext(ctx, `
			SELECT path, language, content, bm25(cg_fts) AS rank_score
			FROM cg_fts
			WHERE workspace_id = ? AND cg_fts MATCH ?
			ORDER BY rank_score ASC
			LIMIT ?
		`, workspaceID, ftsExpr, limit*2)
		if err != nil {
			return res, err
		}
		for frows.Next() {
			var p, lang, content string
			var bm float64
			if err := frows.Scan(&p, &lang, &content, &bm); err != nil {
				frows.Close()
				return res, err
			}
			if langLow != "" && strings.ToLower(lang) != langLow {
				continue
			}
			if prefClean != "" && !strings.HasPrefix(p, prefClean) {
				continue
			}
			lineNum, snip := findBestSnippet(content, qLow)
			key := fmt.Sprintf("%s:%d", p, lineNum)
			if seen[key] {
				continue
			}
			seen[key] = true
			score := math.Max(10.0, 60.0-bm)
			reasons := []string{"fts5_content_match"}
			if strings.Contains(strings.ToLower(p), qLow) {
				reasons = append(reasons, "path_match")
			}
			res.Hits = append(res.Hits, SearchHit{
				Path:       p,
				Module:     moduleForRelPath(p),
				Language:   lang,
				MatchType:  "content",
				Line:       lineNum,
				LineRange:  FormatLineRange(lineNum, lineNum),
				Snippet:    snip,
				Score:      math.Round(score*10) / 10,
				Confidence: 0.65,
				WhyMatched: reasons,
			})
		}
		frows.Close()
		if err := frows.Err(); err != nil {
			return res, err
		}
	}

	sort.Slice(res.Hits, func(i, j int) bool { return res.Hits[i].Score > res.Hits[j].Score })
	res.TotalHits = len(res.Hits)
	if len(res.Hits) > limit {
		res.Hits = res.Hits[:limit]
	}
	res.SuggestedKeywords = buildSuggestedKeywords(qLow, res.Hits, relatedSyms)
	return res, nil
}

func buildFTSQuery(raw string) string {
	tokens := strings.FieldsFunc(raw, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r >= 0x4e00)
	})
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if len(t) == 0 {
			continue
		}
		parts = append(parts, `"`+strings.ReplaceAll(t, `"`, ``)+`"*`)
		if len(parts) >= 5 {
			break
		}
	}
	return strings.Join(parts, " AND ")
}

func findBestSnippet(content, qLow string) (int, string) {
	lines := strings.Split(content, "\n")
	terms := strings.Fields(qLow)
	for i, ln := range lines {
		low := strings.ToLower(ln)
		if strings.Contains(low, qLow) {
			return i + 1, trimSnippet(ln)
		}
	}
	for i, ln := range lines {
		low := strings.ToLower(ln)
		for _, t := range terms {
			if len(t) >= 2 && strings.Contains(low, t) {
				return i + 1, trimSnippet(ln)
			}
		}
	}
	if len(lines) > 0 {
		return 1, trimSnippet(lines[0])
	}
	return 1, ""
}

func trimSnippet(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 160 {
		return s[:160] + "…"
	}
	return s
}
