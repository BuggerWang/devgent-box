package codegraph

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func rebuildGraphAndRank(ctx context.Context, tx *sql.Tx, workspaceID, repoRoot string) error {
	type fileRec struct {
		path    string
		dir     string
		symbols []SymbolInfo
		imports []string
		calls   []string
	}
	rows, err := tx.QueryContext(ctx, `SELECT path, symbols_json, imports_json, calls_json FROM cg_files WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	files := make([]fileRec, 0, 256)
	pathSet := map[string]bool{}
	dirToFiles := map[string][]string{}
	baseNoExtToPaths := map[string][]string{}
	uniqueSymToPath := map[string]string{}
	dupSym := map[string]bool{}

	for rows.Next() {
		var r fileRec
		var symJ, impJ, callJ string
		if err := rows.Scan(&r.path, &symJ, &impJ, &callJ); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(symJ), &r.symbols); err != nil {
			return fmt.Errorf("decode symbols for %s: %w", r.path, err)
		}
		if err := json.Unmarshal([]byte(impJ), &r.imports); err != nil {
			return fmt.Errorf("decode imports for %s: %w", r.path, err)
		}
		if err := json.Unmarshal([]byte(callJ), &r.calls); err != nil {
			return fmt.Errorf("decode calls for %s: %w", r.path, err)
		}
		r.dir = filepath.ToSlash(filepath.Dir(r.path))
		files = append(files, r)
		pathSet[r.path] = true
		dirToFiles[r.dir] = append(dirToFiles[r.dir], r.path)

		noExt := strings.TrimSuffix(r.path, filepath.Ext(r.path))
		baseNoExtToPaths[noExt] = append(baseNoExtToPaths[noExt], r.path)
		baseName := strings.TrimSuffix(filepath.Base(r.path), filepath.Ext(r.path))
		if baseName != "index" && baseName != "mod" && baseName != "__init__" {
			baseNoExtToPaths[baseName] = append(baseNoExtToPaths[baseName], r.path)
		}

		for _, s := range r.symbols {
			if len(s.Name) < 4 {
				continue
			}
			if prev, exists := uniqueSymToPath[s.Name]; exists && prev != r.path {
				dupSym[s.Name] = true
			} else {
				uniqueSymToPath[s.Name] = r.path
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Detect Go module prefix if go.mod exists
	goModPrefix := ""
	if gm, err := os.ReadFile(filepath.Join(repoRoot, "go.mod")); err == nil {
		for _, ln := range strings.Split(string(gm), "\n") {
			ln = strings.TrimSpace(ln)
			if strings.HasPrefix(ln, "module ") {
				goModPrefix = strings.TrimSpace(strings.TrimPrefix(ln, "module "))
				break
			}
		}
	}

	type edgeKey struct {
		from, to, kind string
	}
	edges := map[edgeKey]bool{}
	outAdj := map[string][]string{}

	addEdge := func(from, to, kind string) {
		if from == to || to == "" || !pathSet[to] {
			return
		}
		k := edgeKey{from: from, to: to, kind: kind}
		if !edges[k] {
			edges[k] = true
			outAdj[from] = append(outAdj[from], to)
		}
	}

	exts := []string{"", ".ts", ".tsx", ".js", ".jsx", ".vue", ".py", ".go", ".java", ".rs", ".c", ".h", ".cpp", ".hpp", ".cs", ".php", "/index.ts", "/index.tsx", "/index.js", "/__init__.py", "/mod.rs"}

	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		// 1. Resolve explicit imports
		for _, imp := range f.imports {
			imp = strings.TrimSpace(imp)
			if imp == "" {
				continue
			}
			// Go module import -> directory files (pick representative first non-test file or all up to 3)
			if goModPrefix != "" && strings.HasPrefix(imp, goModPrefix+"/") {
				subDir := strings.TrimPrefix(imp, goModPrefix+"/")
				if targets := dirToFiles[subDir]; len(targets) > 0 {
					added := 0
					for _, tp := range targets {
						if strings.HasSuffix(tp, "_test.go") {
							continue
						}
						addEdge(f.path, tp, "package")
						added++
						if added >= 3 {
							break
						}
					}
					continue
				}
			}
			// Relative JS/TS/Vue/Python/C import
			if strings.HasPrefix(imp, "./") || strings.HasPrefix(imp, "../") {
				base := filepath.ToSlash(filepath.Clean(filepath.Join(f.dir, imp)))
				for _, ext := range exts {
					if pathSet[base+ext] {
						addEdge(f.path, base+ext, "import")
						break
					}
				}
				continue
			}
			// Alias import (@/foo/bar -> src/foo/bar or web/src/foo/bar)
			if strings.HasPrefix(imp, "@/") {
				tail := strings.TrimPrefix(imp, "@/")
				for _, rootPref := range []string{"src/", "web/src/", ""} {
					found := false
					for _, ext := range exts {
						if pathSet[rootPref+tail+ext] {
							addEdge(f.path, rootPref+tail+ext, "import")
							found = true
							break
						}
					}
					if found {
						break
					}
				}
				continue
			}
			// Dotted imports (Python / Java / C#) -> slash path
			if strings.Contains(imp, ".") && !strings.Contains(imp, "/") {
				slash := strings.ReplaceAll(strings.TrimPrefix(imp, "."), ".", "/")
				if cands := baseNoExtToPaths[slash]; len(cands) > 0 && len(cands) <= 2 {
					for _, tp := range cands {
						addEdge(f.path, tp, "import")
					}
					continue
				}
				// Try last segment (e.g. Java com.acme.OrderService -> OrderService.java)
				parts := strings.Split(imp, ".")
				last := parts[len(parts)-1]
				if cands := baseNoExtToPaths[last]; len(cands) == 1 {
					addEdge(f.path, cands[0], "basename")
				}
			}
		}

		// 2. Resolve unique cross-file symbol calls (lightweight semantic link)
		for _, call := range f.calls {
			if dupSym[call] {
				continue
			}
			if targetPath, ok := uniqueSymToPath[call]; ok && targetPath != f.path {
				addEdge(f.path, targetPath, "call")
			}
		}
	}

	// 3. PageRank Centrality (15 iterations, damping 0.85)
	n := len(files)
	ranks := make(map[string]float64, n)
	if n > 0 {
		initVal := 1.0 / float64(n)
		for _, f := range files {
			ranks[f.path] = initVal
		}
		const damping = 0.85
		for iter := 0; iter < 15; iter++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			next := make(map[string]float64, n)
			base := (1.0 - damping) / float64(n)
			for _, f := range files {
				next[f.path] = base
			}
			for _, f := range files {
				outs := outAdj[f.path]
				if len(outs) == 0 {
					continue
				}
				share := damping * ranks[f.path] / float64(len(outs))
				for _, dst := range outs {
					next[dst] += share
				}
			}
			ranks = next
		}
		// Normalize 0..100 for intuitive display
		maxR := 0.0
		for _, v := range ranks {
			if v > maxR {
				maxR = v
			}
		}
		if maxR > 0 {
			for k, v := range ranks {
				ranks[k] = math.Round((v/maxR)*1000) / 10
			}
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM cg_edges WHERE workspace_id = ?`, workspaceID); err != nil {
		return err
	}
	if len(edges) > 0 {
		edgeStmt, err := tx.PrepareContext(ctx, `INSERT INTO cg_edges(workspace_id, from_path, to_path, kind) VALUES(?,?,?,?)`)
		if err != nil {
			return err
		}
		defer edgeStmt.Close()
		for ek := range edges {
			if _, err := edgeStmt.ExecContext(ctx, workspaceID, ek.from, ek.to, ek.kind); err != nil {
				return err
			}
		}
	}
	if len(ranks) > 0 {
		rankStmt, err := tx.PrepareContext(ctx, `UPDATE cg_files SET rank = ? WHERE workspace_id = ? AND path = ?`)
		if err != nil {
			return err
		}
		defer rankStmt.Close()
		for p, r := range ranks {
			if _, err := rankStmt.ExecContext(ctx, r, workspaceID, p); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetOverview returns the indexed architecture overview, module dependency graph, and top PageRank hubs.
func (e *Engine) GetOverview(workspaceID string) (Overview, error) {
	ov := Overview{
		WorkspaceID: workspaceID,
		Languages:   map[string]int{},
		TopHubs:     []FileSummary{},
		Modules:     []ModuleNode{},
		ModuleEdges: []ModuleEdge{},
		FileLimit:   maxIndexedFiles,
	}

	tx, err := e.db.Begin()
	if err != nil {
		return ov, err
	}
	defer tx.Rollback()
	ov.IndexStatus, err = readStatus(context.Background(), tx, workspaceID)
	if err != nil {
		return ov, err
	}
	// Read edges and files from one committed snapshot.
	inDeg := map[string]int{}
	outDeg := map[string]int{}
	fileMod := map[string]string{}
	type edgePair struct{ from, to string }
	var allEdges []edgePair

	erows, err := tx.Query(`SELECT from_path, to_path FROM cg_edges WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return ov, err
	}
	for erows.Next() {
		var fp, tp string
		if err := erows.Scan(&fp, &tp); err != nil {
			erows.Close()
			return ov, err
		}
		outDeg[fp]++
		inDeg[tp]++
		allEdges = append(allEdges, edgePair{from: fp, to: tp})
	}
	erows.Close()
	if err := erows.Err(); err != nil {
		return ov, err
	}
	ov.TotalEdges = len(allEdges)

	rows, err := tx.Query(`
		SELECT path, module, language, lines, json_array_length(symbols_json), rank, indexed_at
		FROM cg_files
		WHERE workspace_id = ?
		ORDER BY rank DESC, path ASC
	`, workspaceID)
	if err != nil {
		return ov, err
	}
	defer rows.Close()

	type rawFileRow struct {
		path   string
		mod    string
		lang   string
		lines  int
		symCnt int
		rank   float64
	}
	rawFiles := make([]rawFileRow, 0, 128)
	topDirCounts := map[string]int{}

	for rows.Next() {
		var p, mod, lang, idxAt string
		var lines, symCount int
		var rank float64
		if err := rows.Scan(&p, &mod, &lang, &lines, &symCount, &rank, &idxAt); err != nil {
			return ov, err
		}

		ov.IndexedFiles++
		ov.TotalLines += lines
		ov.TotalSymbols += symCount
		ov.Languages[lang]++
		if idxAt > ov.IndexedAt {
			ov.IndexedAt = idxAt
		}
		topDir := mod
		if idx := strings.IndexByte(p, '/'); idx > 0 {
			topDir = p[:idx]
		}
		topDirCounts[topDir]++
		rawFiles = append(rawFiles, rawFileRow{
			path:   p,
			mod:    mod,
			lang:   lang,
			lines:  lines,
			symCnt: symCount,
			rank:   rank,
		})
	}
	if err := rows.Err(); err != nil {
		return ov, err
	}
	ov.LimitReached = ov.IndexedFiles >= maxIndexedFiles

	// Smart 2nd-level module refinement: if a single top-level directory (e.g. apps/, src/, internal/, packages/)
	// holds >45% of all indexed files (>=15 files), automatically refine its files into top/sub modules
	// so Django / Monorepo / layered architectures expose meaningful sub-module topology & edges.
	splitDirs := map[string]bool{}
	for dir, cnt := range topDirCounts {
		if dir != "" && dir != "(root)" && cnt >= 15 && float64(cnt) > float64(ov.IndexedFiles)*0.45 {
			splitDirs[dir] = true
		}
	}

	modMap := map[string]*ModuleNode{}
	allSummaries := make([]FileSummary, 0, len(rawFiles))
	for _, rf := range rawFiles {
		effMod := rf.mod
		parts := strings.Split(rf.path, "/")
		if len(parts) >= 3 && splitDirs[parts[0]] {
			effMod = parts[0] + "/" + parts[1]
		}
		fileMod[rf.path] = effMod

		allSummaries = append(allSummaries, FileSummary{
			Path:        rf.path,
			Module:      effMod,
			Language:    rf.lang,
			Lines:       rf.lines,
			SymbolCount: rf.symCnt,
			InDegree:    inDeg[rf.path],
			OutDegree:   outDeg[rf.path],
			Rank:        rf.rank,
		})

		mn, ok := modMap[effMod]
		if !ok {
			mn = &ModuleNode{
				Name:      effMod,
				Languages: map[string]int{},
				TopFiles:  []string{},
				DependsOn: []string{},
				UsedBy:    []string{},
			}
			modMap[effMod] = mn
		}
		mn.Files++
		mn.Lines += rf.lines
		mn.Symbols += rf.symCnt
		mn.Languages[rf.lang]++
		mn.Centrality += rf.rank
		if len(mn.TopFiles) < 4 {
			mn.TopFiles = append(mn.TopFiles, rf.path)
		}
	}

	if len(allSummaries) > 16 {
		ov.TopHubs = allSummaries[:16]
	} else {
		ov.TopHubs = allSummaries
	}

	// Aggregate file edges into module edges
	modEdgeWeight := map[string]int{}
	modDeps := map[string]map[string]bool{}
	modUsed := map[string]map[string]bool{}
	for _, ed := range allEdges {
		mf := fileMod[ed.from]
		mt := fileMod[ed.to]
		if mf == "" || mt == "" || mf == mt {
			continue
		}
		key := mf + "\x00" + mt
		modEdgeWeight[key]++
		if modDeps[mf] == nil {
			modDeps[mf] = map[string]bool{}
		}
		modDeps[mf][mt] = true
		if modUsed[mt] == nil {
			modUsed[mt] = map[string]bool{}
		}
		modUsed[mt][mf] = true
	}

	for key, w := range modEdgeWeight {
		parts := strings.SplitN(key, "\x00", 2)
		ov.ModuleEdges = append(ov.ModuleEdges, ModuleEdge{From: parts[0], To: parts[1], Weight: w})
	}
	sort.Slice(ov.ModuleEdges, func(i, j int) bool { return ov.ModuleEdges[i].Weight > ov.ModuleEdges[j].Weight })
	if len(ov.ModuleEdges) > 40 {
		ov.ModuleEdges = ov.ModuleEdges[:40]
	}

	for _, mn := range modMap {
		for dep := range modDeps[mn.Name] {
			mn.DependsOn = append(mn.DependsOn, dep)
		}
		for usr := range modUsed[mn.Name] {
			mn.UsedBy = append(mn.UsedBy, usr)
		}
		sort.Strings(mn.DependsOn)
		sort.Strings(mn.UsedBy)
		mn.Centrality = math.Round(mn.Centrality*10) / 10
		ov.Modules = append(ov.Modules, *mn)
	}
	sort.Slice(ov.Modules, func(i, j int) bool {
		if ov.Modules[i].Centrality != ov.Modules[j].Centrality {
			return ov.Modules[i].Centrality > ov.Modules[j].Centrality
		}
		return ov.Modules[i].Files > ov.Modules[j].Files
	})
	return ov, nil
}

// GetFileDetail returns a single file's AST symbols, resolved outgoing imports, and incoming callers/importers.
func (e *Engine) GetFileDetail(workspaceID, relPath string) (*FileDetail, error) {
	rel := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./")
	var d FileDetail
	var symJ, impJ string
	tx, err := e.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	err = tx.QueryRow(`
		SELECT path, module, language, lines, symbols_json, imports_json, rank
		FROM cg_files WHERE workspace_id = ? AND path = ?
	`, workspaceID, rel).Scan(&d.Path, &d.Module, &d.Language, &d.Lines, &symJ, &impJ, &d.Rank)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(symJ), &d.Symbols)
	_ = json.Unmarshal([]byte(impJ), &d.RawImports)
	if d.Symbols == nil {
		d.Symbols = []SymbolInfo{}
	}
	assignSymbolIDs(d.Language, d.Path, d.Symbols)
	if d.RawImports == nil {
		d.RawImports = []string{}
	}
	d.Imports = []string{}
	d.ImportedBy = []string{}

	d.IncomingEvidence = make(map[string][]string)
	d.OutgoingEvidence = make(map[string][]string)
	rows, err := tx.Query(`SELECT from_path,to_path,kind FROM cg_edges
 WHERE workspace_id=? AND (from_path=? OR to_path=?) ORDER BY from_path,to_path,kind`, workspaceID, rel, rel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var from, to, kind string
		if err := rows.Scan(&from, &to, &kind); err != nil {
			return nil, err
		}
		if kind == "call" {
			kind = "unique_symbol_reference"
		}
		if from == rel {
			if len(d.OutgoingEvidence[to]) == 0 {
				d.Imports = append(d.Imports, to)
			}
			d.OutgoingEvidence[to] = append(d.OutgoingEvidence[to], kind)
		} else {
			if len(d.IncomingEvidence[from]) == 0 {
				d.ImportedBy = append(d.ImportedBy, from)
			}
			d.IncomingEvidence[from] = append(d.IncomingEvidence[from], kind)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	d.OutgoingDetails = buildEdgeLinks(d.OutgoingEvidence)
	d.IncomingDetails = buildEdgeLinks(d.IncomingEvidence)
	d.Constraints, _ = e.listConstraintsForTargetsTx(context.Background(), tx, workspaceID, []string{d.Path, d.Module})
	return &d, nil
}
