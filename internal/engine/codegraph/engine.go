package codegraph

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	ID        string `json:"id,omitempty"`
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
	Name       string         `json:"name"`
	Files      int            `json:"files"`
	Lines      int            `json:"lines"`
	Symbols    int            `json:"symbols"`
	Languages  map[string]int `json:"languages"`
	TopFiles   []string       `json:"top_files"`
	DependsOn  []string       `json:"depends_on"`
	UsedBy     []string       `json:"used_by"`
	Centrality float64        `json:"centrality"`
}

type ModuleEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Weight int    `json:"weight"`
}

type IndexStatus struct {
	CheckedAt string         `json:"checked_at,omitempty"`
	Revision  string         `json:"revision,omitempty"`
	Skipped   map[string]int `json:"skipped,omitempty"`
	Truncated bool           `json:"truncated"`
}

type Overview struct {
	IndexStatus
	WorkspaceID   string         `json:"workspace_id"`
	IndexedFiles  int            `json:"indexed_files"`
	TotalSymbols  int            `json:"total_symbols"`
	TotalEdges    int            `json:"total_edges"`
	TotalLines    int            `json:"total_lines"`
	Languages     map[string]int `json:"languages"`
	IndexedAt     string         `json:"indexed_at"`
	DurationMs    int64          `json:"duration_ms,omitempty"`
	ReparsedFiles int            `json:"reparsed_files,omitempty"`
	FileLimit     int            `json:"file_limit"`
	LimitReached  bool           `json:"limit_reached"`
	TopHubs       []FileSummary  `json:"top_hubs"`
	Modules       []ModuleNode   `json:"modules"`
	ModuleEdges   []ModuleEdge   `json:"module_edges"`
}

type SearchHit struct {
	EndLine    int      `json:"end_line,omitempty"`
	Path       string   `json:"path"`
	Module     string   `json:"module"`
	Language   string   `json:"language"`
	MatchType  string   `json:"match_type"` // symbol | content | path
	Symbol     string   `json:"symbol,omitempty"`
	SymbolID   string   `json:"symbol_id,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Line       int      `json:"line"`
	LineRange  string   `json:"line_range,omitempty"`
	Snippet    string   `json:"snippet"`
	Score      float64  `json:"score"`
	Confidence float64  `json:"confidence,omitempty"`
	WhyMatched []string `json:"why_matched,omitempty"`
}

type SearchResult struct {
	IndexStatus
	Query             string      `json:"query"`
	TotalHits         int         `json:"total_hits"`
	IndexedAt         string      `json:"indexed_at"`
	Hits              []SearchHit `json:"hits"`
	SuggestedKeywords []string    `json:"suggested_keywords,omitempty"`
}

type FileDetail struct {
	// Existing path lists remain available to older MCP clients.
	IncomingEvidence map[string][]string `json:"incoming_evidence"`
	OutgoingEvidence map[string][]string `json:"outgoing_evidence"`
	IncomingDetails  []EdgeLink          `json:"incoming_details,omitempty"`
	OutgoingDetails  []EdgeLink          `json:"outgoing_details,omitempty"`
	Constraints      []ConstraintItem    `json:"constraints,omitempty"`
	Path             string              `json:"path"`
	Module           string              `json:"module"`
	Language         string              `json:"language"`
	Lines            int                 `json:"lines"`
	Rank             float64             `json:"rank"`
	Symbols          []SymbolInfo        `json:"symbols"`
	Imports          []string            `json:"imports"`
	ImportedBy       []string            `json:"imported_by"`
	RawImports       []string            `json:"raw_imports"`
}

type Engine struct {
	db        *sql.DB
	indexLock chan struct{}
	taggers   map[string]*gts.Tagger
	taggerMu  sync.Mutex
}

func NewEngine(db *sql.DB) (*Engine, error) {
	grammars.SetEmbeddedLanguageCacheLimit(12)
	e := &Engine{
		db:        db,
		indexLock: make(chan struct{}, 1),
		taggers:   make(map[string]*gts.Tagger),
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
	// A WAL reader can keep using the last committed snapshot during a rebuild.
	db.SetMaxOpenConns(2)
	eng, err := NewEngine(db)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return eng, db, nil
}

func (e *Engine) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS cg_status (workspace_id TEXT PRIMARY KEY, status TEXT NOT NULL)`,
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
			content_hash TEXT NOT NULL DEFAULT '',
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
		`CREATE TABLE IF NOT EXISTS cg_constraints (
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
			target TEXT NOT NULL,
			target_type TEXT NOT NULL DEFAULT 'file',
			summary TEXT NOT NULL DEFAULT '',
			constraints TEXT NOT NULL DEFAULT '',
			api_contract TEXT NOT NULL DEFAULT '',
			base_rev TEXT NOT NULL DEFAULT '',
			base_mtime_ns INTEGER NOT NULL DEFAULT 0,
			updated_at TEXT NOT NULL DEFAULT '',
			author TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cg_constraints_ws_target ON cg_constraints(workspace_id, target)`,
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
	// Forward-compatible incremental column migration for existing codegraph.db files
	_, _ = e.db.Exec(`ALTER TABLE cg_files ADD COLUMN content_hash TEXT NOT NULL DEFAULT ''`)
	return nil
}

type parsedFileData struct {
	Path        string
	Module      string
	Language    string
	SizeBytes   int64
	MTimeNS     int64
	ContentHash string
	Lines       int
	Symbols     []SymbolInfo
	Imports     []string
	Calls       []string
	Content     string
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

func revision(ctx context.Context, root string) (string, error) {
	for dir := filepath.Clean(root); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return "", err
		}
		if dir == filepath.Dir(dir) {
			return "", nil
		}
	}
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD", "--symbolic-full-name", "HEAD")
	cmd.Dir = root
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		// Newly initialized repositories may have no commits yet.
		if _, ok := err.(*exec.ExitError); ok {
			return "", nil
		}
		return "", err
	}
	return strings.Join(strings.Fields(string(out)), " "), nil
}

type statusReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readStatus(ctx context.Context, db statusReader, id string) (IndexStatus, error) {
	var status IndexStatus
	var raw string
	err := db.QueryRowContext(ctx, "SELECT status FROM cg_status WHERE workspace_id = ?", id).Scan(&raw)
	if err == sql.ErrNoRows {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	err = json.Unmarshal([]byte(raw), &status)
	return status, err
}

// EnsureIndex coalesces concurrent refreshes. Check Git HEAD on every request,
// and bound repeated filesystem walks for ordinary working-tree edits.
func (e *Engine) EnsureIndex(ctx context.Context, id, root string, refresh bool) error {
	status, err := readStatus(ctx, e.db, id)
	if err != nil {
		return err
	}
	rev, err := revision(ctx, root)
	if err != nil {
		return err
	}
	recent := func(status IndexStatus) bool {
		checked, err := time.Parse(time.RFC3339Nano, status.CheckedAt)
		age := time.Since(checked)
		return err == nil && age >= 0 && age < 5*time.Second && rev == status.Revision
	}
	if !refresh && recent(status) {
		return nil
	}
	if err := e.lockIndex(ctx); err != nil {
		return err
	}
	defer e.unlockIndex()
	if !refresh {
		status, err = readStatus(ctx, e.db, id)
		if err != nil {
			return err
		}
		if recent(status) {
			return nil
		}
	}
	_, err = e.indexWorkspace(ctx, id, root, false, false)
	return err
}

func (e *Engine) lockIndex(ctx context.Context) error {
	select {
	case e.indexLock <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *Engine) unlockIndex() { <-e.indexLock }

// IndexWorkspace incrementally parses all supported source files using pure-Go Tree-sitter AST,
// updates SQLite FTS5 & dependency edges, and recomputes PageRank centrality.
