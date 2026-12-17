package codegraph

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func hashFileBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

func (e *Engine) IndexWorkspace(ctx context.Context, workspaceID, repoPath string, force bool) (Overview, error) {
	if err := e.lockIndex(ctx); err != nil {
		return Overview{}, err
	}
	defer e.unlockIndex()
	return e.indexWorkspace(ctx, workspaceID, repoPath, force, true)
}

func (e *Engine) indexWorkspace(ctx context.Context, workspaceID, repoPath string, force, withOverview bool) (Overview, error) {

	start := time.Now()
	if err := ctx.Err(); err != nil {
		return Overview{}, err
	}
	if strings.TrimSpace(repoPath) == "" {
		return Overview{}, fmt.Errorf("empty workspace path")
	}

	cleanRoot := filepath.Clean(strings.TrimSpace(repoPath))

	rev, err := revision(ctx, cleanRoot)
	if err != nil {
		return Overview{}, err
	}
	previousStatus, err := readStatus(ctx, e.db, workspaceID)
	if err != nil {
		return Overview{}, err
	}
	if previousStatus.CheckedAt == "" {
		force = true
	}
	// When Git revision changed (commit or branch checkout) and force is false,
	// verify content_hash instead of wiping all 5,000 files so unchanged files skip Tree-sitter + FTS5.
	revChanged := previousStatus.CheckedAt != "" && previousStatus.Revision != rev
	status := IndexStatus{Revision: rev, Skipped: map[string]int{}}
	// 1. Load existing file mtime/size/content_hash map for fast incremental skip
	type meta struct {
		size  int64
		mtime int64
		hash  string
	}
	existing := map[string]meta{}
	if !force {
		rows, err := e.db.QueryContext(ctx, `SELECT path, size_bytes, mtime_ns, content_hash FROM cg_files WHERE workspace_id = ?`, workspaceID)
		if err != nil {
			return Overview{}, err
		}
		for rows.Next() {
			var path string
			var previous meta
			if err := rows.Scan(&path, &previous.size, &previous.mtime, &previous.hash); err != nil {
				rows.Close()
				return Overview{}, err
			}
			existing[path] = previous
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return Overview{}, err
		}
	}

	// 2. Walk filesystem & parse changed files
	seenPaths := map[string]bool{}
	var toUpsert []parsedFileData
	fileCount := 0

	err = filepath.WalkDir(cleanRoot, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if full == cleanRoot && !d.IsDir() {
			return fmt.Errorf("workspace root is not a directory: %s", full)
		}
		name := d.Name()
		if d.IsDir() {
			if full != cleanRoot && (ignoredDirs[name] || strings.HasPrefix(name, ".")) {
				status.Skipped["directories"]++
				return filepath.SkipDir
			}
			return nil
		}
		if !isIndexableFile(name) {
			status.Skipped["unsupported"]++
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			status.Skipped["symlink"]++
			return nil
		}
		info, iErr := d.Info()
		if iErr != nil {
			return iErr
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			status.Skipped["empty_or_special"]++
			return nil
		}
		if info.Size() > maxIndexedFileSize {
			status.Skipped["oversized"]++
			return nil
		}
		if fileCount >= maxIndexedFiles {
			status.Truncated = true
			return filepath.SkipAll
		}
		rel, rErr := filepath.Rel(cleanRoot, full)
		if rErr != nil {
			return rErr
		}
		rel = filepath.ToSlash(rel)
		seenPaths[rel] = true
		fileCount++

		prev, hadPrev := existing[rel]
		if !revChanged && hadPrev && prev.size == info.Size() && prev.mtime == info.ModTime().UnixNano() {
			return nil
		}
		raw, readErr := os.ReadFile(full)
		if readErr != nil {
			return readErr
		}
		if isBinary(raw) {
			delete(seenPaths, rel)
			fileCount--
			status.Skipped["binary"]++
			return nil
		}
		contentHash := hashFileBytes(raw)
		if hadPrev && prev.hash != "" && prev.hash == contentHash {
			// Content bytes are identical across commit/checkout or touch — skip expensive Tree-sitter & FTS5!
			return nil
		}
		parsed := e.parseSource(rel, raw, info.Size(), info.ModTime().UnixNano())
		parsed.ContentHash = contentHash
		toUpsert = append(toUpsert, parsed)
		return nil
	})

	if err != nil {
		return Overview{}, err
	}
	if err := ctx.Err(); err != nil {
		return Overview{}, err
	}

	// Only a completed walk can determine which previously indexed files disappeared.
	var deletedPaths []string
	for p := range existing {
		if !seenPaths[p] {
			deletedPaths = append(deletedPaths, p)
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	status.CheckedAt = start.UTC().Format(time.RFC3339Nano)
	encoded, err := json.Marshal(status)
	if err != nil {
		return Overview{}, err
	}

	// 4. Persist changed/deleted files atomically in a single transaction
	{
		tx, err := e.db.BeginTx(ctx, nil)
		if err != nil {
			return Overview{}, err
		}
		defer tx.Rollback()
		if force {
			if _, err := tx.ExecContext(ctx, `DELETE FROM cg_files WHERE workspace_id = ?`, workspaceID); err != nil {
				return Overview{}, err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM cg_fts WHERE workspace_id = ?`, workspaceID); err != nil {
				return Overview{}, err
			}
		}
		for _, path := range deletedPaths {
			if _, err := tx.ExecContext(ctx, `DELETE FROM cg_files WHERE workspace_id = ? AND path = ?`, workspaceID, path); err != nil {
				return Overview{}, err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM cg_fts WHERE workspace_id = ? AND path = ?`, workspaceID, path); err != nil {
				return Overview{}, err
			}
		}

		if len(toUpsert) > 0 {
			upsertFileStmt, err := tx.PrepareContext(ctx, `
				INSERT INTO cg_files(workspace_id, path, module, language, size_bytes, mtime_ns, content_hash, lines, symbols_json, imports_json, calls_json, indexed_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
				ON CONFLICT(workspace_id, path) DO UPDATE SET
					module = excluded.module,
					language = excluded.language,
					size_bytes = excluded.size_bytes,
					mtime_ns = excluded.mtime_ns,
					content_hash = excluded.content_hash,
					lines = excluded.lines,
					symbols_json = excluded.symbols_json,
					imports_json = excluded.imports_json,
					calls_json = excluded.calls_json,
					indexed_at = excluded.indexed_at
			`)
			if err != nil {
				return Overview{}, err
			}
			defer upsertFileStmt.Close()

			insertFTSStmt, err := tx.PrepareContext(ctx, `INSERT INTO cg_fts(workspace_id, path, language, symbols_text, content) VALUES(?,?,?,?,?)`)
			if err != nil {
				return Overview{}, err
			}
			defer insertFTSStmt.Close()

			for _, pf := range toUpsert {
				symB, _ := json.Marshal(pf.Symbols)
				impB, _ := json.Marshal(pf.Imports)
				callB, _ := json.Marshal(pf.Calls)
				if _, err := upsertFileStmt.ExecContext(ctx, workspaceID, pf.Path, pf.Module, pf.Language, pf.SizeBytes, pf.MTimeNS, pf.ContentHash, pf.Lines, string(symB), string(impB), string(callB), nowStr); err != nil {
					return Overview{}, err
				}

				var symNames []string
				for _, s := range pf.Symbols {
					symNames = append(symNames, s.Name)
				}
				// Avoid O(N^2) FTS5 table scans: only delete from cg_fts when updating an already-indexed file during incremental refresh
				if _, wasIndexed := existing[pf.Path]; !force && wasIndexed {
					if _, err := tx.ExecContext(ctx, `DELETE FROM cg_fts WHERE workspace_id = ? AND path = ?`, workspaceID, pf.Path); err != nil {
						return Overview{}, err
					}
				}
				if _, err := insertFTSStmt.ExecContext(ctx, workspaceID, pf.Path, pf.Language, strings.Join(symNames, " "), pf.Content); err != nil {
					return Overview{}, err
				}
			}
		}
		// Publish files, search content and derived graph as one snapshot.
		if force || len(toUpsert) > 0 || len(deletedPaths) > 0 {
			if err := rebuildGraphAndRank(ctx, tx, workspaceID, cleanRoot); err != nil {
				return Overview{}, err
			}
		}
		endRev, err := revision(ctx, cleanRoot)
		if err != nil {
			return Overview{}, err
		}
		if endRev != rev {
			return Overview{}, fmt.Errorf("Git revision changed while indexing; retry")
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO cg_status(workspace_id,status) VALUES(?,?)", workspaceID, string(encoded)); err != nil {
			return Overview{}, err
		}
		if err := tx.Commit(); err != nil {
			return Overview{}, err
		}
	}

	if !withOverview {
		return Overview{}, nil
	}
	ov, err := e.GetOverview(workspaceID)
	ov.DurationMs = time.Since(start).Milliseconds()
	ov.ReparsedFiles = len(toUpsert)
	return ov, err
}
