package codegraph

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
	_ "modernc.org/sqlite"
)

const (
	maxIndexedFileSize = 384 * 1024 // Skip generated/minified files > 384 KB
	maxIndexedFiles    = 5000       // Guardrail cap per workspace
)

var ignoredDirs = map[string]bool{
	".git": true, ".svn": true, ".hg": true, "node_modules": true,
	"dist": true, "build": true, "out": true, "target": true,
	"vendor": true, ".next": true, ".nuxt": true, ".venv": true,
	"venv": true, "__pycache__": true, ".idea": true, ".vscode": true,
	".cache": true, "coverage": true, "bin": true, "obj": true,
	".gradle": true, ".turbo": true, "tmp": true,
}

type SymbolInfo struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"` // function | method | class | interface | struct | type | module
	Line      int    `json:"line"`
	EndLine   int    `json:"end_line"`
	Signature string `json:"signature"`
}

type FileSummary struct {
	Path        string  `json:"path"`
	Module      string  `json:"module"`
	Language    string  `json:"language"`
	Lines       int     `json:"lines"`
	SymbolCount int     `json:"symbol_count"`
	InDegree    int     `json:"in_degree"`
	OutDegree   int     `json:"out_degree"`
	Rank        float64 `json:"rank"`
}

type ModuleNode struct {
	Name        string            `json:"name"`
	Files       int               `json:"files"`
	Lines       int               `json:"lines"`
	Symbols     int               `json:"symbols"`
	Languages   map[string]int    `json:"languages"`
	TopFiles    []string          `json:"top_files"`
	DependsOn   []string          `json:"depends_on"`
	UsedBy      []string          `json:"used_by"`
	Centrality  float64           `json:"centrality"`
}

type ModuleEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Weight int    `json:"weight"`
}

type Overview struct {
	WorkspaceID   string         `json:"workspace_id"`
	IndexedFiles  int            `json:"indexed_files"`
	TotalSymbols  int            `json:"total_symbols"`
	TotalEdges    int            `json:"total_edges"`
	TotalLines    int            `json:"total_lines"`
	Languages     map[string]int `json:"languages"`
	IndexedAt     string         `json:"indexed_at"`
	DurationMs    int64          `json:"duration_ms,omitempty"`
	ReparsedFiles int            `json:"reparsed_files,omitempty"`
	TopHubs       []FileSummary  `json:"top_hubs"`
	Modules       []ModuleNode   `json:"modules"`
	ModuleEdges   []ModuleEdge   `json:"module_edges"`
}

type SearchHit struct {
	Path      string  `json:"path"`
	Module    string  `json:"module"`
	Language  string  `json:"language"`
	MatchType string  `json:"match_type"` // symbol | content | path
	Symbol    string  `json:"symbol,omitempty"`
	Kind      string  `json:"kind,omitempty"`
	Line      int     `json:"line"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score"`
}

type SearchResult struct {
	Query       string      `json:"query"`
	TotalHits   int         `json:"total_hits"`
	IndexedAt   string      `json:"indexed_at"`
	Hits        []SearchHit `json:"hits"`
}

type FileDetail struct {
	Path       string       `json:"path"`
	Module     string       `json:"module"`
	Language   string       `json:"language"`
	Lines      int          `json:"lines"`
	Rank       float64      `json:"rank"`
	Symbols    []SymbolInfo `json:"symbols"`
	Imports    []string     `json:"imports"`
	ImportedBy []string     `json:"imported_by"`
	RawImports []string     `json:"raw_imports"`
}

type Engine struct {
	db       *sql.DB
	mu       sync.Mutex
	taggers  map[string]*gts.Tagger
	taggerMu sync.Mutex
}

func NewEngine(db *sql.DB) (*Engine, error) {
	grammars.SetEmbeddedLanguageCacheLimit(12)
	e := &Engine{
		db:      db,
		taggers: make(map[string]*gts.Tagger),
	}
	if err := e.migrate(); err != nil {
		return nil, err
	}
	return e, nil
}

// OpenStandalone opens a dedicated cold/hot-isolated WAL SQLite database (codegraph.db)
// so indexing large multi-language repositories never blocks hub.db config or audit writes.
func OpenStandalone(dbPath string) (*Engine, *sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, nil, fmt.Errorf("open codegraph db: %w", err)
	}
	db.SetMaxOpenConns(1)
	eng, err := NewEngine(db)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return eng, db, nil
}

func (e *Engine) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS cg_files (
			workspace_id TEXT NOT NULL,
			path TEXT NOT NULL,
			module TEXT NOT NULL DEFAULT '',
			language TEXT NOT NULL DEFAULT '',
			size_bytes INTEGER NOT NULL DEFAULT 0,
			mtime_ns INTEGER NOT NULL DEFAULT 0,
			lines INTEGER NOT NULL DEFAULT 0,
			symbols_json TEXT NOT NULL DEFAULT '[]',
			imports_json TEXT NOT NULL DEFAULT '[]',
			calls_json TEXT NOT NULL DEFAULT '[]',
			rank REAL NOT NULL DEFAULT 0,
			indexed_at TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (workspace_id, path)
		)`,
		`CREATE TABLE IF NOT EXISTS cg_edges (
			workspace_id TEXT NOT NULL,
			from_path TEXT NOT NULL,
			to_path TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'import',
			PRIMARY KEY (workspace_id, from_path, to_path, kind)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cg_edges_to ON cg_edges(workspace_id, to_path)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS cg_fts USING fts5(
			workspace_id UNINDEXED,
			path,
			language UNINDEXED,
			symbols_text,
			content,
			tokenize="unicode61 tokenchars '_'"
		)`,
	}
	for _, s := range stmts {
		if _, err := e.db.Exec(s); err != nil {
			return fmt.Errorf("codegraph migrate: %w", err)
		}
	}
	return nil
}

type parsedFileData struct {
	Path      string
	Module    string
	Language  string
	SizeBytes int64
	MTimeNS   int64
	Lines     int
	Symbols   []SymbolInfo
	Imports   []string
	Calls     []string
	Content   string
}

func moduleForRelPath(rel string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) <= 1 {
		return "(root)"
	}
	// Group second level for common umbrella dirs like internal/*, pkg/*, src/*, web/src/*, cmd/*
	if len(parts) >= 3 && (parts[0] == "internal" || parts[0] == "pkg" || parts[0] == "cmd" || parts[0] == "src" || parts[0] == "app" || parts[0] == "packages" || parts[0] == "services") {
		return parts[0] + "/" + parts[1]
	}
	if len(parts) >= 4 && parts[0] == "web" && parts[1] == "src" {
		return "web/src/" + parts[2]
	}
	return parts[0]
}

// IndexWorkspace incrementally parses all supported source files using pure-Go Tree-sitter AST,
// updates SQLite FTS5 & dependency edges, and recomputes PageRank centrality.
func (e *Engine) IndexWorkspace(ctx context.Context, workspaceID, repoPath string, force bool) (Overview, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	start := time.Now()
	cleanRoot := filepath.Clean(strings.TrimSpace(repoPath))
	if cleanRoot == "" {
		return Overview{}, fmt.Errorf("empty workspace path")
	}

	// 1. Load existing file mtime/size map for fast incremental skip
	type meta struct {
		size  int64
		mtime int64
	}
	existing := map[string]meta{}
	if !force {
		rows, err := e.db.Query(`SELECT path, size_bytes, mtime_ns FROM cg_files WHERE workspace_id = ?`, workspaceID)
		if err == nil {
			for rows.Next() {
				var p string
				var sz, mt int64
				if rows.Scan(&p, &sz, &mt) == nil {
					existing[p] = meta{size: sz, mtime: mt}
				}
			}
			rows.Close()
		}
	}

	// 2. Walk filesystem & parse changed files
	seenPaths := map[string]bool{}
	var toUpsert []parsedFileData
	fileCount := 0

	_ = filepath.WalkDir(cleanRoot, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := d.Name()
		if d.IsDir() {
			if full != cleanRoot && (ignoredDirs[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if fileCount >= maxIndexedFiles {
			return filepath.SkipAll
		}
		if !isIndexableFile(name) {
			return nil
		}
		info, iErr := d.Info()
		if iErr != nil || info.Size() == 0 || info.Size() > maxIndexedFileSize {
			return nil
		}
		rel, rErr := filepath.Rel(cleanRoot, full)
		if rErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		seenPaths[rel] = true
		fileCount++

		if prev, ok := existing[rel]; ok && prev.size == info.Size() && prev.mtime == info.ModTime().UnixNano() {
			return nil
		}
		raw, readErr := os.ReadFile(full)
		if readErr != nil || isBinary(raw) {
			return nil
		}
		parsed := e.parseSource(rel, raw, info.Size(), info.ModTime().UnixNano())
		toUpsert = append(toUpsert, parsed)
		return nil
	})

	// 3. Determine deleted files
	var deletedPaths []string
	for p := range existing {
		if !seenPaths[p] {
			deletedPaths = append(deletedPaths, p)
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	// 4. Persist changed/deleted files atomically in a single transaction
	if force || len(toUpsert) > 0 || len(deletedPaths) > 0 {
		tx, err := e.db.Begin()
		if err != nil {
			return Overview{}, err
		}
		if force {
			_, _ = tx.Exec(`DELETE FROM cg_files WHERE workspace_id = ?`, workspaceID)
			_, _ = tx.Exec(`DELETE FROM cg_fts WHERE workspace_id = ?`, workspaceID)
			_, _ = tx.Exec(`DELETE FROM cg_edges WHERE workspace_id = ?`, workspaceID)
		} else {
			for _, dp := range deletedPaths {
				_, _ = tx.Exec(`DELETE FROM cg_files WHERE workspace_id = ? AND path = ?`, workspaceID, dp)
				_, _ = tx.Exec(`DELETE FROM cg_fts WHERE workspace_id = ? AND path = ?`, workspaceID, dp)
			}
		}

		for _, pf := range toUpsert {
			symB, _ := json.Marshal(pf.Symbols)
			impB, _ := json.Marshal(pf.Imports)
			callB, _ := json.Marshal(pf.Calls)
			_, err := tx.Exec(`
				INSERT INTO cg_files(workspace_id, path, module, language, size_bytes, mtime_ns, lines, symbols_json, imports_json, calls_json, indexed_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?)
				ON CONFLICT(workspace_id, path) DO UPDATE SET
					module = excluded.module,
					language = excluded.language,
					size_bytes = excluded.size_bytes,
					mtime_ns = excluded.mtime_ns,
					lines = excluded.lines,
					symbols_json = excluded.symbols_json,
					imports_json = excluded.imports_json,
					calls_json = excluded.calls_json,
					indexed_at = excluded.indexed_at
			`, workspaceID, pf.Path, pf.Module, pf.Language, pf.SizeBytes, pf.MTimeNS, pf.Lines, string(symB), string(impB), string(callB), nowStr)
			if err != nil {
				_ = tx.Rollback()
				return Overview{}, err
			}

			var symNames []string
			for _, s := range pf.Symbols {
				symNames = append(symNames, s.Name)
			}
			_, _ = tx.Exec(`DELETE FROM cg_fts WHERE workspace_id = ? AND path = ?`, workspaceID, pf.Path)
			_, _ = tx.Exec(`INSERT INTO cg_fts(workspace_id, path, language, symbols_text, content) VALUES(?,?,?,?,?)`,
				workspaceID, pf.Path, pf.Language, strings.Join(symNames, " "), pf.Content)
		}
		if err := tx.Commit(); err != nil {
			return Overview{}, err
		}

		// 5. Rebuild dependency edges + PageRank centrality
		if err := e.rebuildGraphAndRank(workspaceID, cleanRoot); err != nil {
			return Overview{}, err
		}
	}

	ov, err := e.GetOverview(workspaceID)
	ov.DurationMs = time.Since(start).Milliseconds()
	ov.ReparsedFiles = len(toUpsert)
	return ov, err
}

func (e *Engine) getTagger(entry *grammars.LangEntry, lang *gts.Language) *gts.Tagger {
	if entry == nil || entry.TagsQuery == "" || lang == nil {
		return nil
	}
	e.taggerMu.Lock()
	defer e.taggerMu.Unlock()
	if tg, ok := e.taggers[entry.Name]; ok {
		return tg
	}
	tg, err := gts.NewTagger(lang, entry.TagsQuery)
	if err != nil {
		e.taggers[entry.Name] = nil
		return nil
	}
	e.taggers[entry.Name] = tg
	return tg
}

var vueScriptRx = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)

func (e *Engine) parseSource(rel string, raw []byte, sizeBytes, mtimeNS int64) parsedFileData {
	content := string(raw)
	lines := strings.Count(content, "\n") + 1
	pf := parsedFileData{
		Path:      rel,
		Module:    moduleForRelPath(rel),
		Language:  detectFriendlyLang(rel),
		SizeBytes: sizeBytes,
		MTimeNS:   mtimeNS,
		Lines:     lines,
		Symbols:   []SymbolInfo{},
		Imports:   []string{},
		Calls:     []string{},
		Content:   content,
	}

	// Special handling for Vue SFC: parse <script> block with TypeScript/JavaScript Tree-sitter grammar
	parseBytes := raw
	parseFileName := rel
	lineOffset := 0
	if strings.HasSuffix(strings.ToLower(rel), ".vue") {
		if m := vueScriptRx.FindSubmatchIndex(raw); m != nil && len(m) >= 6 {
			attr := strings.ToLower(string(raw[m[2]:m[3]]))
			lineOffset = bytesCountNewlines(raw[:m[4]])
			parseBytes = raw[m[4]:m[5]]
			if strings.Contains(attr, "ts") {
				parseFileName = "script.ts"
			} else {
				parseFileName = "script.js"
			}
		}
	}

	entry := grammars.DetectLanguage(parseFileName)
	if entry != nil && entry.Language != nil && isCodeGrammar(entry.Name) {
		if pf.Language == "text" {
			pf.Language = entry.Name
		}
		func() {
			defer func() { _ = recover() }()
			tree, err := entry.Parse(parseBytes)
			if err != nil || tree == nil {
				return
			}
			defer tree.Release()

			lang := entry.Language()
			seenSym := map[string]bool{}
			seenCall := map[string]bool{}

			// 1. Official Tree-sitter TagsQuery extraction (multi-language definitions & calls)
			if tg := e.getTagger(entry, lang); tg != nil {
				tags := tg.TagTree(tree)
				for _, t := range tags {
					name := strings.TrimSpace(t.Name)
					if name == "" || len(name) > 96 {
						continue
					}
					if strings.HasPrefix(t.Kind, "definition.") {
						kind := strings.TrimPrefix(t.Kind, "definition.")
						line := int(t.NameRange.StartPoint.Row) + 1 + lineOffset
						endLine := int(t.Range.EndPoint.Row) + 1 + lineOffset
						key := fmt.Sprintf("%s:%s:%d", kind, name, line)
						if !seenSym[key] {
							seenSym[key] = true
							sig := extractLineSignature(parseBytes, t.Range.StartByte, t.Range.EndByte)
							pf.Symbols = append(pf.Symbols, SymbolInfo{
								Name:      name,
								Kind:      kind,
								Line:      line,
								EndLine:   endLine,
								Signature: sig,
							})
						}
					} else if strings.HasPrefix(t.Kind, "reference.") {
						if len(name) >= 3 && !seenCall[name] && len(pf.Calls) < 120 {
							seenCall[name] = true
							pf.Calls = append(pf.Calls, name)
						}
					}
				}
			}

			// 2. AST Walk for imports + fallback symbol definitions (for languages without full TagsQuery)
			root := tree.RootNode()
			if root != nil {
				seenImp := map[string]bool{}
				addImp := func(imp string) {
					imp = strings.Trim(strings.TrimSpace(imp), `"'`+"`<>")
					if imp != "" && len(imp) < 200 && !seenImp[imp] {
						seenImp[imp] = true
						pf.Imports = append(pf.Imports, imp)
					}
				}
				gts.Walk(root, func(n *gts.Node, depth int) gts.WalkAction {
					if depth > 8 {
						return gts.WalkSkipChildren
					}
					nt := n.Type(lang)
					switch nt {
					case "import_spec", "import_statement", "import_from_statement", "import_declaration",
						"export_statement", "use_declaration", "preproc_include", "namespace_use_declaration":
						// Try structured ImportItems first, then scan string/path child tokens
						for _, imp := range extractImportsFromNode(n, lang, parseBytes) {
							addImp(imp)
						}
						return gts.WalkSkipChildren
					case "function_declaration", "method_declaration", "class_declaration",
						"interface_declaration", "type_declaration", "struct_item", "trait_item",
						"function_definition", "class_definition", "function_item", "enum_declaration",
						"type_alias_declaration", "create_table_statement":
						if len(pf.Symbols) < 120 {
							if nameNode := n.ChildByFieldName("name", lang); nameNode != nil {
								name := strings.TrimSpace(nameNode.Text(parseBytes))
								if name != "" && len(name) <= 96 {
									line := int(nameNode.StartPoint().Row) + 1 + lineOffset
									endLine := int(n.EndPoint().Row) + 1 + lineOffset
									kind := simplifyNodeKind(nt)
									key := fmt.Sprintf("%s:%s:%d", kind, name, line)
									if !seenSym[key] {
										seenSym[key] = true
										pf.Symbols = append(pf.Symbols, SymbolInfo{
											Name:      name,
											Kind:      kind,
											Line:      line,
											EndLine:   endLine,
											Signature: extractLineSignature(parseBytes, n.StartByte(), n.EndByte()),
										})
									}
								}
							}
						}
					}
					return gts.WalkContinue
				})
			}
		}()
	}

	// Cap symbols per file for clean UI & compact MCP payloads
	if len(pf.Symbols) > 120 {
		pf.Symbols = pf.Symbols[:120]
	}
	return pf
}

var (
	quotedStrRx    = regexp.MustCompile(`["'` + "`" + `]([^"'` + "`" + `\n]+)["'` + "`" + `]`)
	pyFromImportRx = regexp.MustCompile(`(?m)^\s*from\s+([a-zA-Z0-9_.]+)\s+import`)
	pyImportRx     = regexp.MustCompile(`(?m)^\s*import\s+([a-zA-Z0-9_.,\s]+)`)
	javaImportRx   = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([a-zA-Z0-9_.*]+)\s*;`)
	rustUseRx      = regexp.MustCompile(`(?m)^\s*use\s+([a-zA-Z0-9_:]+)`)
	cIncludeRx     = regexp.MustCompile(`#\s*include\s*["<]([^">]+)[">]`)
)

func extractImportsFromNode(n *gts.Node, lang *gts.Language, src []byte) []string {
	txt := n.Text(src)
	var out []string
	// 1. Quoted module paths (Go, JS/TS, C/C++ #include "...")
	for _, m := range quotedStrRx.FindAllStringSubmatch(txt, -1) {
		if len(m) > 1 {
			out = append(out, m[1])
		}
	}
	if len(out) > 0 {
		return out
	}
	// 2. Python from X import Y / import X
	if m := pyFromImportRx.FindStringSubmatch(txt); len(m) > 1 {
		out = append(out, m[1])
		return out
	}
	if m := pyImportRx.FindStringSubmatch(txt); len(m) > 1 {
		for _, part := range strings.Split(m[1], ",") {
			seg := strings.Fields(strings.TrimSpace(part))
			if len(seg) > 0 {
				out = append(out, seg[0])
			}
		}
		return out
	}
	// 3. Java import com.foo.Bar;
	if m := javaImportRx.FindStringSubmatch(txt); len(m) > 1 {
		out = append(out, m[1])
		return out
	}
	// 4. Rust use crate::foo::bar;
	if m := rustUseRx.FindStringSubmatch(txt); len(m) > 1 {
		out = append(out, m[1])
		return out
	}
	// 5. C/C++ #include <foo.h>
	if m := cIncludeRx.FindStringSubmatch(txt); len(m) > 1 {
		out = append(out, m[1])
	}
	return out
}

func simplifyNodeKind(nt string) string {
	switch {
	case strings.Contains(nt, "method"):
		return "method"
	case strings.Contains(nt, "function"):
		return "function"
	case strings.Contains(nt, "class"):
		return "class"
	case strings.Contains(nt, "interface"), strings.Contains(nt, "trait"):
		return "interface"
	case strings.Contains(nt, "struct"):
		return "struct"
	case strings.Contains(nt, "table"):
		return "table"
	default:
		return "type"
	}
}

func extractLineSignature(src []byte, startByte, endByte uint32) string {
	if int(startByte) >= len(src) {
		return ""
	}
	end := int(endByte)
	if end > len(src) || end <= int(startByte) {
		end = len(src)
	}
	if end-int(startByte) > 180 {
		end = int(startByte) + 180
	}
	seg := string(src[startByte:end])
	if nl := strings.IndexByte(seg, '\n'); nl >= 0 {
		seg = seg[:nl]
	}
	seg = strings.TrimSpace(seg)
	seg = strings.TrimSuffix(seg, "{")
	seg = strings.TrimSpace(seg)
	if len(seg) > 140 {
		seg = seg[:140] + "…"
	}
	return seg
}

func (e *Engine) rebuildGraphAndRank(workspaceID, repoRoot string) error {
	type fileRec struct {
		path    string
		dir     string
		symbols []SymbolInfo
		imports []string
		calls   []string
	}
	rows, err := e.db.Query(`SELECT path, symbols_json, imports_json, calls_json FROM cg_files WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return err
	}
	files := make([]fileRec, 0, 256)
	pathSet := map[string]bool{}
	dirToFiles := map[string][]string{}
	baseNoExtToPaths := map[string][]string{}
	uniqueSymToPath := map[string]string{}
	dupSym := map[string]bool{}

	for rows.Next() {
		var r fileRec
		var symJ, impJ, callJ string
		if rows.Scan(&r.path, &symJ, &impJ, &callJ) != nil {
			continue
		}
		_ = json.Unmarshal([]byte(symJ), &r.symbols)
		_ = json.Unmarshal([]byte(impJ), &r.imports)
		_ = json.Unmarshal([]byte(callJ), &r.calls)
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
	rows.Close()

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
						addEdge(f.path, tp, "import")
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
					addEdge(f.path, cands[0], "import")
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

	// 4. Write edges + ranks in one transaction
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	_, _ = tx.Exec(`DELETE FROM cg_edges WHERE workspace_id = ?`, workspaceID)
	for ek := range edges {
		_, _ = tx.Exec(`INSERT OR IGNORE INTO cg_edges(workspace_id, from_path, to_path, kind) VALUES(?,?,?,?)`,
			workspaceID, ek.from, ek.to, ek.kind)
	}
	for p, r := range ranks {
		_, _ = tx.Exec(`UPDATE cg_files SET rank = ? WHERE workspace_id = ? AND path = ?`, r, workspaceID, p)
	}
	return tx.Commit()
}

// GetOverview returns the indexed architecture overview, module dependency graph, and top PageRank hubs.
func (e *Engine) GetOverview(workspaceID string) (Overview, error) {
	ov := Overview{
		WorkspaceID: workspaceID,
		Languages:   map[string]int{},
		TopHubs:     []FileSummary{},
		Modules:     []ModuleNode{},
		ModuleEdges: []ModuleEdge{},
	}

	// Fetch edge degrees first (SQLite MaxOpenConns=1!)
	inDeg := map[string]int{}
	outDeg := map[string]int{}
	fileMod := map[string]string{}
	type edgePair struct{ from, to string }
	var allEdges []edgePair

	erows, err := e.db.Query(`SELECT from_path, to_path FROM cg_edges WHERE workspace_id = ?`, workspaceID)
	if err == nil {
		for erows.Next() {
			var fp, tp string
			if erows.Scan(&fp, &tp) == nil {
				outDeg[fp]++
				inDeg[tp]++
				allEdges = append(allEdges, edgePair{from: fp, to: tp})
			}
		}
		erows.Close()
	}
	ov.TotalEdges = len(allEdges)

	rows, err := e.db.Query(`
		SELECT path, module, language, lines, symbols_json, rank, indexed_at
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
		var p, mod, lang, symJ, idxAt string
		var lines int
		var rank float64
		if rows.Scan(&p, &mod, &lang, &lines, &symJ, &rank, &idxAt) != nil {
			continue
		}
		var syms []SymbolInfo
		_ = json.Unmarshal([]byte(symJ), &syms)
		ov.IndexedFiles++
		ov.TotalLines += lines
		ov.TotalSymbols += len(syms)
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
			symCnt: len(syms),
			rank:   rank,
		})
	}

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

// Search performs hybrid symbol-definition + SQLite FTS5 code search (local fast-context).
func (e *Engine) Search(workspaceID, query, langFilter, pathPrefix string, limit int) (SearchResult, error) {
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

	// 1. Symbol & path matches (highest precision)
	rows, err := e.db.Query(`
		SELECT path, module, language, symbols_json, rank, indexed_at
		FROM cg_files
		WHERE workspace_id = ?
		ORDER BY rank DESC
	`, workspaceID)
	if err != nil {
		return res, err
	}

	seen := map[string]bool{}
	for rows.Next() {
		var p, mod, lang, symJ, idxAt string
		var rank float64
		if rows.Scan(&p, &mod, &lang, &symJ, &rank, &idxAt) != nil {
			continue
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
		var syms []SymbolInfo
		_ = json.Unmarshal([]byte(symJ), &syms)
		for _, s := range syms {
			sn := strings.ToLower(s.Name)
			if strings.Contains(sn, qLow) {
				score := 100.0 + rank*0.2
				if sn == qLow {
					score += 80
				} else if strings.HasPrefix(sn, qLow) {
					score += 40
				}
				key := fmt.Sprintf("%s:%d", p, s.Line)
				if !seen[key] {
					seen[key] = true
					res.Hits = append(res.Hits, SearchHit{
						Path:      p,
						Module:    mod,
						Language:  lang,
						MatchType: "symbol",
						Symbol:    s.Name,
						Kind:      s.Kind,
						Line:      s.Line,
						Snippet:   s.Signature,
						Score:     math.Round(score*10) / 10,
					})
				}
			}
		}
		if strings.Contains(strings.ToLower(p), qLow) {
			key := p + ":0"
			if !seen[key] {
				seen[key] = true
				res.Hits = append(res.Hits, SearchHit{
					Path:      p,
					Module:    mod,
					Language:  lang,
					MatchType: "path",
					Line:      1,
					Snippet:   fmt.Sprintf("%s (%s · %d symbols)", p, lang, len(syms)),
					Score:     math.Round((75.0+rank*0.2)*10) / 10,
				})
			}
		}
	}
	rows.Close()

	// 2. FTS5 full-text snippet search for code lines / comments / strings
	ftsExpr := buildFTSQuery(q)
	if ftsExpr != "" {
		frows, err := e.db.Query(`
			SELECT path, language, content, bm25(cg_fts) AS rank_score
			FROM cg_fts
			WHERE workspace_id = ? AND cg_fts MATCH ?
			ORDER BY rank_score ASC
			LIMIT ?
		`, workspaceID, ftsExpr, limit*2)
		if err == nil {
			for frows.Next() {
				var p, lang, content string
				var bm float64
				if frows.Scan(&p, &lang, &content, &bm) != nil {
					continue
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
				res.Hits = append(res.Hits, SearchHit{
					Path:      p,
					Module:    moduleForRelPath(p),
					Language:  lang,
					MatchType: "content",
					Line:      lineNum,
					Snippet:   snip,
					Score:     math.Round(score*10) / 10,
				})
			}
			frows.Close()
		}
	}

	sort.Slice(res.Hits, func(i, j int) bool { return res.Hits[i].Score > res.Hits[j].Score })
	res.TotalHits = len(res.Hits)
	if len(res.Hits) > limit {
		res.Hits = res.Hits[:limit]
	}
	return res, nil
}

// GetFileDetail returns a single file's AST symbols, resolved outgoing imports, and incoming callers/importers.
func (e *Engine) GetFileDetail(workspaceID, relPath string) (*FileDetail, error) {
	rel := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./")
	var d FileDetail
	var symJ, impJ string
	err := e.db.QueryRow(`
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
	if d.RawImports == nil {
		d.RawImports = []string{}
	}
	d.Imports = []string{}
	d.ImportedBy = []string{}

	outRows, err := e.db.Query(`SELECT DISTINCT to_path FROM cg_edges WHERE workspace_id = ? AND from_path = ? ORDER BY to_path ASC`, workspaceID, rel)
	if err == nil {
		for outRows.Next() {
			var tp string
			if outRows.Scan(&tp) == nil {
				d.Imports = append(d.Imports, tp)
			}
		}
		outRows.Close()
	}
	inRows, err := e.db.Query(`SELECT DISTINCT from_path FROM cg_edges WHERE workspace_id = ? AND to_path = ? ORDER BY from_path ASC`, workspaceID, rel)
	if err == nil {
		for inRows.Next() {
			var fp string
			if inRows.Scan(&fp) == nil {
				d.ImportedBy = append(d.ImportedBy, fp)
			}
		}
		inRows.Close()
	}
	return &d, nil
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

func bytesCountNewlines(b []byte) int {
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	return n
}

func isBinary(b []byte) bool {
	limit := len(b)
	if limit > 1024 {
		limit = 1024
	}
	for i := 0; i < limit; i++ {
		if b[i] == 0 {
			return true
		}
	}
	return false
}

func isCodeGrammar(lang string) bool {
	switch lang {
	case "go", "typescript", "tsx", "javascript", "python", "java", "kotlin",
		"rust", "c", "cpp", "c_sharp", "php", "ruby", "swift", "dart",
		"scala", "sql", "lua", "bash", "zig", "elixir", "haskell":
		return true
	}
	return false
}

func isIndexableFile(name string) bool {
	low := strings.ToLower(name)
	if strings.HasSuffix(low, ".min.js") || strings.HasSuffix(low, ".min.css") ||
		strings.HasSuffix(low, ".lock") || low == "go.sum" || low == "package-lock.json" || low == "pnpm-lock.yaml" {
		return false
	}
	switch filepath.Ext(low) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte",
		".py", ".java", ".kt", ".kts", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp",
		".cs", ".php", ".rb", ".swift", ".dart", ".scala", ".sql", ".sh", ".bash",
		".lua", ".zig", ".yaml", ".yml", ".toml", ".md", ".proto", ".graphql":
		return true
	}
	return low == "dockerfile" || low == "makefile"
}

func detectFriendlyLang(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "tsx"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".jsx":
		return "jsx"
	case ".vue":
		return "vue"
	case ".py":
		return "python"
	case ".java":
		return "java"
	case ".kt", ".kts":
		return "kotlin"
	case ".rs":
		return "rust"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".hpp":
		return "cpp"
	case ".cs":
		return "csharp"
	case ".php":
		return "php"
	case ".rb":
		return "ruby"
	case ".swift":
		return "swift"
	case ".sql":
		return "sql"
	case ".md":
		return "markdown"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".sh", ".bash":
		return "shell"
	default:
		return "text"
	}
}
