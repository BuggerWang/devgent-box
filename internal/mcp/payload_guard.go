package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/BuggerWang/devgent-box/internal/engine/scm"
	"github.com/BuggerWang/devgent-box/internal/store"
	"github.com/google/uuid"
)

const (
	payloadFoldThresholdBytes = 8 * 1024 // Fold tool payloads > 8 KB (~2,000 tokens)
	payloadPreviewMaxBytes    = 1200     // Lean preview head (~300 tokens)
	payloadMaxCachedChunks    = 64       // Bounded in-memory slot cap
	payloadChunkTTL           = 30 * time.Minute
	maxSliceBytes             = 7500 // Hard byte budget per result_slice response
	maxSingleLineBytes        = 1500 // Per-line safety cap so one huge line can never blow budget
)

// A change to any scope invalidates earlier results, including aggregate
// responses containing multiple aliases. Never cache the bearer secret.
type chunkOwner struct {
	tokenID, workspaceID, scopes string
	legacySearch                 bool
}

func ownerOf(token *store.TokenRecord) chunkOwner {
	if token == nil || token.Revoked {
		return chunkOwner{}
	}
	scopes, _ := json.Marshal(token.Scopes)
	return chunkOwner{token.ID, token.WorkspaceID, string(scopes), token.Scopes.SearchAliases == nil}
}

type cachedChunk struct {
	owner      chunkOwner
	ID         string
	Tool       string
	Target     string
	Lines      []string
	Columns    []string // Populated for columnar tabular payloads (e.g. db_query)
	Rows       [][]any  // Row-level storage for exact row pagination & column projection
	TableMeta  map[string]any
	TotalBytes int
	CreatedAt  time.Time
}

type payloadStore struct {
	mu    sync.RWMutex
	items map[string]*cachedChunk
	order []string
}

func newPayloadStore() *payloadStore {
	return &payloadStore{
		items: make(map[string]*cachedChunk),
		order: make([]string, 0, payloadMaxCachedChunks),
	}
}

func tryParseTabularPayload(fullText string) (cols []string, rows [][]any, meta map[string]any, ok bool) {
	trimmed := strings.TrimSpace(fullText)
	if !strings.HasPrefix(trimmed, "{") {
		return nil, nil, nil, false
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil, nil, nil, false
	}
	rawCols, hasCols := obj["columns"].([]any)
	rawRows, hasRows := obj["rows"].([]any)
	if !hasCols || !hasRows || len(rawCols) == 0 {
		return nil, nil, nil, false
	}
	cols = make([]string, 0, len(rawCols))
	for _, c := range rawCols {
		s, isStr := c.(string)
		if !isStr {
			return nil, nil, nil, false
		}
		cols = append(cols, s)
	}
	rows = make([][]any, 0, len(rawRows))
	for _, r := range rawRows {
		arr, isArr := r.([]any)
		if !isArr {
			return nil, nil, nil, false
		}
		rows = append(rows, arr)
	}
	meta = map[string]any{}
	for _, k := range []string{"database", "schema", "row_count", "duration_ms"} {
		if v, exists := obj[k]; exists {
			meta[k] = v
		}
	}
	return cols, rows, meta, true
}

func normalizeLinesForChunk(fullText string) []string {
	// If compact single-line JSON (like code_graph or search_query), expand to structured lines
	// so line-based result_slice(offset/limit/grep) works cleanly instead of returning total_lines=1.
	if strings.Count(fullText, "\n") < 3 {
		trimmed := strings.TrimSpace(fullText)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			var parsed any
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				if pretty, merr := json.MarshalIndent(parsed, "", " "); merr == nil {
					return strings.Split(string(pretty), "\n")
				}
			}
		}
	}
	return strings.Split(fullText, "\n")
}

func (p *payloadStore) Put(owner chunkOwner, tool, target, fullText string) *cachedChunk {
	id := "chk_" + uuid.NewString()
	c := &cachedChunk{
		owner:      owner,
		ID:         id,
		Tool:       tool,
		Target:     target,
		TotalBytes: len(fullText),
		CreatedAt:  time.Now().UTC(),
	}
	if cols, rows, meta, ok := tryParseTabularPayload(fullText); ok {
		c.Columns = cols
		c.Rows = rows
		c.TableMeta = meta
		c.Lines = make([]string, len(rows))
		for i, r := range rows {
			b, _ := json.Marshal(r)
			c.Lines[i] = string(b)
		}
	} else {
		c.Lines = normalizeLinesForChunk(fullText)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.evictExpiredLocked()
	p.items[id] = c
	p.order = append(p.order, id)
	for len(p.order) > payloadMaxCachedChunks {
		old := p.order[0]
		p.order = p.order[1:]
		delete(p.items, old)
	}
	return c
}

func (p *payloadStore) Get(owner chunkOwner, id string) (*cachedChunk, bool) {
	p.mu.RLock()
	c, ok := p.items[strings.TrimSpace(id)]
	p.mu.RUnlock()
	if !ok || owner.tokenID == "" || c.owner != owner || time.Since(c.CreatedAt) > payloadChunkTTL {
		return nil, false
	}
	return c, true
}

func (p *payloadStore) evictExpiredLocked() {
	now := time.Now().UTC()
	kept := p.order[:0]
	for _, id := range p.order {
		if c, ok := p.items[id]; ok && now.Sub(c.CreatedAt) <= payloadChunkTTL {
			kept = append(kept, id)
		} else {
			delete(p.items, id)
		}
	}
	p.order = kept
}

func buildPreviewHead(full string, maxBytes int) string {
	if len(full) <= maxBytes {
		return full
	}
	cut := maxBytes
	for cut > 0 && (full[cut]&0xc0) == 0x80 {
		cut--
	}
	head := full[:cut]
	if idx := strings.LastIndex(head, "\n"); idx > maxBytes/2 {
		head = head[:idx]
	}
	return head
}

func truncateLineSafely(s string, maxBytes int) string {
	if len(s) <= maxBytes || maxBytes <= 0 {
		return s
	}
	cut := maxBytes
	for cut > 0 && (s[cut]&0xc0) == 0x80 {
		cut--
	}
	return s[:cut] + fmt.Sprintf("… [+%dB]", len(s)-cut)
}

// maybeFoldPayload transparently folds oversized tool responses (> 8 KB) into a token-lean
// preview envelope and caches the full text in memory for on-demand result_slice inspection.
func (s *Server) maybeFoldPayload(token *store.TokenRecord, toolName, target string, pretty []byte) (finalText string, foldedObj any, chunkID string, savedTokens int) {
	if s.chunks == nil || toolName == "result_slice" || len(pretty) <= payloadFoldThresholdBytes {
		return string(pretty), nil, "", 0
	}
	rawText := string(pretty)
	chunk := s.chunks.Put(ownerOf(token), toolName, target, rawText)

	envelope := map[string]any{
		"folded":      true,
		"chunk_id":    chunk.ID,
		"tool":        toolName,
		"total_bytes": chunk.TotalBytes,
	}

	if len(chunk.Columns) > 0 {
		// Tabular SQL/data preview: show columns + first up to 5 rows within payloadPreviewMaxBytes
		sampleRows := make([][]any, 0, 5)
		used := 0
		for i := 0; i < len(chunk.Rows) && i < 5; i++ {
			rb, _ := json.Marshal(chunk.Rows[i])
			if used+len(rb) > payloadPreviewMaxBytes && len(sampleRows) > 0 {
				break
			}
			sampleRows = append(sampleRows, chunk.Rows[i])
			used += len(rb)
		}
		envelope["mode"] = "table"
		envelope["columns"] = chunk.Columns
		envelope["total_rows"] = len(chunk.Rows)
		envelope["sample_rows"] = sampleRows
		if len(chunk.TableMeta) > 0 {
			for k, v := range chunk.TableMeta {
				if k != "row_count" {
					envelope[k] = v
				}
			}
		}
		envelope["hint"] = fmt.Sprintf(
			"Table folded (%s, %d rows -> %d sample rows). Call result_slice(chunk_id=%q, offset=0, limit=20, columns=\"col1,col2\", grep=\"...\") to inspect specific rows/columns.",
			formatKB(chunk.TotalBytes), len(chunk.Rows), len(sampleRows), chunk.ID,
		)
	} else {
		previewText := strings.Join(chunk.Lines, "\n")
		envelope["mode"] = "lines"
		envelope["total_lines"] = len(chunk.Lines)
		envelope["preview"] = buildPreviewHead(previewText, payloadPreviewMaxBytes)
		envelope["hint"] = fmt.Sprintf(
			"Payload folded (%s, %d lines -> lean preview). Call result_slice(chunk_id=%q, grep=..., offset=..., limit=...) to inspect specific lines.",
			formatKB(chunk.TotalBytes), len(chunk.Lines), chunk.ID,
		)
	}

	foldedBytes, _ := json.Marshal(envelope)
	origTok := estimateTokens(len(pretty))
	newTok := estimateTokens(len(foldedBytes))
	saved := origTok - newTok
	if saved < 0 {
		saved = 0
	}
	envelope["saved_tokens"] = saved
	foldedBytes, _ = json.Marshal(envelope)
	return string(foldedBytes), envelope, chunk.ID, saved
}

func (s *Server) registerPhase2Tools() {
	// 1. On-demand chunk slicer for folded oversized payloads (supports table row/column projection & line slicing)
	s.register(ToolSpec{
		Name:        "result_slice",
		Description: "Read, filter, or column-project rows/lines from a folded payload by chunk_id.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"chunk_id": prop("string", "Chunk ID returned by a folded response (e.g. chk_a1b2c3d4)"),
				"grep":     prop("string", "Optional case-insensitive substring filter across rows/lines"),
				"columns":  prop("string", "Optional comma-separated column names to project (for tabular SQL chunks)"),
				"offset":   prop("integer", "Starting row/line index (0-based, default 0)"),
				"limit":    prop("integer", "Max rows/lines to return (default 40, cap 200)"),
			},
			"required": []string{"chunk_id"},
		},
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			if s.chunks == nil {
				return ToolResult{}, errors.New("chunk cache unavailable")
			}
			cid := argStr(c.Args, "chunk_id")
			chunk, ok := s.chunks.Get(ownerOf(c.Token), cid)
			if !ok {
				return ToolResult{Target: cid, Denied: true}, errors.New("chunk unavailable or expired (TTL 30m)")
			}
			grep := strings.ToLower(strings.TrimSpace(argStr(c.Args, "grep")))
			offset := argInt(c.Args, "offset", 0)
			if offset < 0 {
				offset = 0
			}
			limit := argInt(c.Args, "limit", 40)
			if limit <= 0 {
				limit = 40
			}
			if limit > 200 {
				limit = 200
			}

			// Mode A: Columnar Table Chunk -> exact row pagination + optional column projection + byte budget
			if len(chunk.Columns) > 0 {
				colIndices := make([]int, 0, len(chunk.Columns))
				projCols := make([]string, 0, len(chunk.Columns))
				reqColsRaw := strings.TrimSpace(argStr(c.Args, "columns"))
				if reqColsRaw != "" {
					colLookup := make(map[string]int, len(chunk.Columns))
					for i, col := range chunk.Columns {
						colLookup[strings.ToLower(col)] = i
					}
					for _, part := range strings.Split(reqColsRaw, ",") {
						p := strings.TrimSpace(part)
						if p == "" {
							continue
						}
						if idx, exists := colLookup[strings.ToLower(p)]; exists {
							colIndices = append(colIndices, idx)
							projCols = append(projCols, chunk.Columns[idx])
						}
					}
				}
				if len(colIndices) == 0 {
					for i, col := range chunk.Columns {
						colIndices = append(colIndices, i)
						projCols = append(projCols, col)
					}
				}

				matchedIdx := make([]int, 0, len(chunk.Rows))
				for i, line := range chunk.Lines {
					if grep == "" || strings.Contains(strings.ToLower(line), grep) {
						matchedIdx = append(matchedIdx, i)
					}
				}
				totalMatched := len(matchedIdx)
				if offset > totalMatched {
					offset = totalMatched
				}
				end := offset + limit
				if end > totalMatched {
					end = totalMatched
				}

				outRows := make([][]any, 0, end-offset)
				usedBytes := 0
				truncatedByBudget := false
				actualEnd := offset
				for i := offset; i < end; i++ {
					src := chunk.Rows[matchedIdx[i]]
					proj := make([]any, len(colIndices))
					for j, ci := range colIndices {
						if ci < len(src) {
							if sVal, isStr := src[ci].(string); isStr && len(sVal) > maxSingleLineBytes {
								proj[j] = truncateLineSafely(sVal, maxSingleLineBytes)
							} else {
								proj[j] = src[ci]
							}
						}
					}
					rb, _ := json.Marshal(proj)
					if usedBytes+len(rb) > maxSliceBytes && len(outRows) > 0 {
						truncatedByBudget = true
						break
					}
					outRows = append(outRows, proj)
					usedBytes += len(rb)
					actualEnd = i + 1
				}

				data := map[string]any{
					"chunk_id":      chunk.ID,
					"source_tool":   chunk.Tool,
					"mode":          "table",
					"columns":       projCols,
					"total_rows":    len(chunk.Rows),
					"matched_rows":  totalMatched,
					"offset":        offset,
					"returned_rows": len(outRows),
					"has_more":      actualEnd < totalMatched,
					"rows":          outRows,
				}
				if truncatedByBudget {
					data["truncated_by_budget"] = true
					data["next_offset"] = actualEnd
				}
				return ToolResult{
					Data:           data,
					Target:         chunk.ID,
					PrivacySummary: fmt.Sprintf("slice %d/%d rows (%d cols) from %s", len(outRows), totalMatched, len(projCols), chunk.Tool),
				}, nil
			}

			// Mode B: Multi-line structured JSON / text chunk -> line pagination + per-line & total byte caps
			var matched []string
			if grep == "" {
				matched = chunk.Lines
			} else {
				matched = make([]string, 0, 64)
				for idx, ln := range chunk.Lines {
					if strings.Contains(strings.ToLower(ln), grep) {
						matched = append(matched, fmt.Sprintf("L%d: %s", idx+1, ln))
					}
				}
			}

			totalMatched := len(matched)
			if offset > totalMatched {
				offset = totalMatched
			}
			end := offset + limit
			if end > totalMatched {
				end = totalMatched
			}

			var sb strings.Builder
			returned := 0
			actualEnd := offset
			for i := offset; i < end; i++ {
				ln := truncateLineSafely(matched[i], maxSingleLineBytes)
				if sb.Len()+len(ln)+1 > maxSliceBytes && returned > 0 {
					break
				}
				if returned > 0 {
					sb.WriteByte('\n')
				}
				sb.WriteString(ln)
				returned++
				actualEnd = i + 1
			}

			return ToolResult{
				Data: map[string]any{
					"chunk_id":       chunk.ID,
					"source_tool":    chunk.Tool,
					"mode":           "lines",
					"total_lines":    len(chunk.Lines),
					"matched_lines":  totalMatched,
					"offset":         offset,
					"returned_lines": returned,
					"has_more":       actualEnd < totalMatched,
					"content":        sb.String(),
				},
				Target:         chunk.ID,
				PrivacySummary: fmt.Sprintf("slice %d/%d lines from %s", returned, totalMatched, chunk.Tool),
			}, nil
		},
	})

	// 2. Cross-Agent Branch-Scoped Incident / Task Handoff Scratchpad
	s.register(ToolSpec{
		Name:        "project_handoff",
		Description: "List, save, or resolve branch-scoped cross-Agent handoff notes.",
		InputSchema: objSchema(map[string]any{
			"cwd":              prop("string", "Optional working directory path to match project"),
			"action":           prop("string", "Action: list (default), save, or resolve"),
			"id":               prop("string", "Handoff note ID (for updating or resolving)"),
			"branch":           prop("string", "Optional Git branch name (auto-detected if omitted; pass '*' for all branches)"),
			"title":            prop("string", "Concise note title (required for save)"),
			"summary":          prop("string", "Concise findings: root cause, key tables/files, and next steps (required for save)"),
			"include_resolved": prop("boolean", "Include resolved notes when listing"),
		}),
		Visible: nil,
		Handle: func(ctx context.Context, c ToolCallContext) (ToolResult, error) {
			ws, err := s.requireProjectWorkspace(c)
			if err != nil {
				return ToolResult{}, err
			}
			action := strings.ToLower(argStr(c.Args, "action"))
			if action == "" {
				action = "list"
			}
			reqBranch := argStr(c.Args, "branch")
			activeBranch, _, _ := scm.CurrentStatus(ctx, ws.Path)

			switch action {
			case "save":
				title := argStr(c.Args, "title")
				summary := argStr(c.Args, "summary")
				if title == "" || summary == "" {
					return ToolResult{Target: ws.Name}, errors.New("title and summary are required for action=save")
				}
				branch := reqBranch
				if branch == "" {
					branch = activeBranch
				} else if branch == "*" {
					branch = ""
				}
				author := c.ClientName
				if author == "" && c.Token != nil {
					author = c.Token.Name
				}
				saved, err := s.store.UpsertProjectHandoff(store.ProjectHandoff{
					ID:          argStr(c.Args, "id"),
					WorkspaceID: ws.ID,
					Branch:      branch,
					Title:       title,
					Status:      "open",
					Summary:     summary,
					AuthorAgent: author,
				})
				if err != nil {
					return ToolResult{Target: ws.Name}, err
				}
				return ToolResult{
					Data:           saved,
					Target:         ws.Name,
					PrivacySummary: fmt.Sprintf("saved handoff %q (%s)", saved.Title, saved.Branch),
				}, nil

			case "resolve":
				id := argStr(c.Args, "id")
				if id == "" {
					return ToolResult{Target: ws.Name}, errors.New("id is required for action=resolve")
				}
				if err := s.store.ResolveProjectHandoff(id, ws.ID); err != nil {
					return ToolResult{Target: ws.Name}, err
				}
				return ToolResult{
					Data:           map[string]any{"ok": true, "id": id, "status": "resolved"},
					Target:         ws.Name,
					PrivacySummary: "resolved handoff " + id,
				}, nil

			default: // list
				filterBranch := reqBranch
				if filterBranch == "" {
					filterBranch = activeBranch
				} else if filterBranch == "*" {
					filterBranch = ""
				}
				incRes, _ := c.Args["include_resolved"].(bool)
				items, err := s.store.ListProjectHandoffs(ws.ID, filterBranch, incRes)
				if err != nil {
					return ToolResult{Target: ws.Name}, err
				}
				return ToolResult{
					Data: map[string]any{
						"project":  ws.Name,
						"branch":   activeBranch,
						"count":    len(items),
						"handoffs": items,
					},
					Target:         ws.Name,
					PrivacySummary: fmt.Sprintf("%d handoffs", len(items)),
				}, nil
			}
		},
	})
}
