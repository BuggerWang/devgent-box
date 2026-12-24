package codegraph

import (
	"strings"
)

// FileEdge represents a resolved cross-file dependency or symbol-call link.
type FileEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// FileCatalog provides the complete indexed directory file list and file-level edges
// for the IDE directory explorer tree and interactive dependency topology graph.
type FileCatalog struct {
	WorkspaceID string        `json:"workspace_id"`
	TotalFiles  int           `json:"total_files"`
	TotalEdges  int           `json:"total_edges"`
	Files       []FileSummary `json:"files"`
	Edges       []FileEdge    `json:"edges"`
}

const maxCatalogEdges = 2400

// GetFileCatalog returns all indexed files (ordered by path) with symbol/degree metrics
// and file-to-file dependency edges from a consistent SQLite snapshot.
func (e *Engine) GetFileCatalog(workspaceID string) (FileCatalog, error) {
	cat := FileCatalog{
		WorkspaceID: workspaceID,
		Files:       []FileSummary{},
		Edges:       []FileEdge{},
	}

	tx, err := e.db.Begin()
	if err != nil {
		return cat, err
	}
	defer tx.Rollback()

	inDeg := map[string]int{}
	outDeg := map[string]int{}
	erows, err := tx.Query(`SELECT from_path, to_path, kind FROM cg_edges WHERE workspace_id = ? ORDER BY from_path ASC, to_path ASC`, workspaceID)
	if err != nil {
		return cat, err
	}
	for erows.Next() {
		var fp, tp, kind string
		if err := erows.Scan(&fp, &tp, &kind); err != nil {
			erows.Close()
			return cat, err
		}
		outDeg[fp]++
		inDeg[tp]++
		cat.TotalEdges++
		if len(cat.Edges) < maxCatalogEdges {
			if kind == "call" {
				kind = "unique_symbol_reference"
			}
			cat.Edges = append(cat.Edges, FileEdge{
				From: fp,
				To:   tp,
				Kind: kind,
			})
		}
	}
	erows.Close()
	if err := erows.Err(); err != nil {
		return cat, err
	}

	rows, err := tx.Query(`
		SELECT path, module, language, lines, json_array_length(symbols_json), rank
		FROM cg_files
		WHERE workspace_id = ?
		ORDER BY path ASC
	`, workspaceID)
	if err != nil {
		return cat, err
	}
	defer rows.Close()

	type rawItem struct {
		path   string
		mod    string
		lang   string
		lines  int
		symCnt int
		rank   float64
	}
	raw := make([]rawItem, 0, 256)
	topDirCounts := map[string]int{}

	for rows.Next() {
		var it rawItem
		if err := rows.Scan(&it.path, &it.mod, &it.lang, &it.lines, &it.symCnt, &it.rank); err != nil {
			return cat, err
		}
		topDir := it.mod
		if idx := strings.IndexByte(it.path, '/'); idx > 0 {
			topDir = it.path[:idx]
		}
		topDirCounts[topDir]++
		raw = append(raw, it)
	}
	if err := rows.Err(); err != nil {
		return cat, err
	}

	cat.TotalFiles = len(raw)
	splitDirs := map[string]bool{}
	for dir, cnt := range topDirCounts {
		if dir != "" && dir != "(root)" && cnt >= 15 && float64(cnt) > float64(cat.TotalFiles)*0.45 {
			splitDirs[dir] = true
		}
	}

	cat.Files = make([]FileSummary, 0, len(raw))
	for _, rf := range raw {
		effMod := rf.mod
		parts := strings.Split(rf.path, "/")
		if len(parts) >= 3 && splitDirs[parts[0]] {
			effMod = parts[0] + "/" + parts[1]
		}
		cat.Files = append(cat.Files, FileSummary{
			Path:        rf.path,
			Module:      effMod,
			Language:    rf.lang,
			Lines:       rf.lines,
			SymbolCount: rf.symCnt,
			InDegree:    inDeg[rf.path],
			OutDegree:   outDeg[rf.path],
			Rank:        rf.rank,
		})
	}

	return cat, nil
}
