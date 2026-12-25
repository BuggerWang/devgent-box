package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/BuggerWang/devgent-box/internal/engine/memory"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) SetMemoryEngine(eng *memory.Engine) {
	s.memory = eng
}

func (s *Server) registerMemoryRoutes() {
	s.mux.HandleFunc("GET /api/memory/stats", s.handleMemoryStats)
	s.mux.HandleFunc("GET /api/memory/sources", s.handleMemorySources)
	s.mux.HandleFunc("POST /api/memory/sync", s.handleMemorySync)
	s.mux.HandleFunc("POST /api/memory/import", s.handleMemoryImport)
	s.mux.HandleFunc("GET /api/memory/sessions", s.handleMemorySessions)
	s.mux.HandleFunc("GET /api/memory/sessions/{id}/messages", s.handleMemorySessionMessages)
	s.mux.HandleFunc("POST /api/memory/sessions/{id}/export", s.handleMemoryExportSession)
	s.mux.HandleFunc("PATCH /api/memory/sessions/{id}/star", s.handleMemoryToggleStar)
	s.mux.HandleFunc("GET /api/memory/search", s.handleMemorySearch)
	s.mux.HandleFunc("GET /api/memory/entries", s.handleMemoryListEntries)
	s.mux.HandleFunc("POST /api/memory/entries", s.handleMemoryCreateEntry)
	s.mux.HandleFunc("PATCH /api/memory/entries/{id}", s.handleMemoryUpdateEntry)
	s.mux.HandleFunc("DELETE /api/memory/entries/{id}", s.handleMemoryDeleteEntry)
	s.mux.HandleFunc("POST /api/memory/handoff", s.handleMemoryHandoff)
	s.mux.HandleFunc("POST /api/memory/handoff/to-task", s.handleMemoryHandoffToTask)
}

func (s *Server) handleMemoryStats(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.memory.Stats())
}

func (s *Server) handleMemorySources(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.memory.Sources())
}

func (s *Server) handleMemoryImport(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	var in struct {
		Client  string `json:"client"`
		Title   string `json:"title"`
		WorkDir string `json:"work_dir"`
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	sess, turns, err := s.memory.ImportConversation(in.Client, in.Title, in.WorkDir, in.Content)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"session": sess,
		"turns":   turns,
		"stats":   s.memory.Stats(),
	})
}

func (s *Server) handleMemorySync(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	rep, err := s.memory.SyncNow(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"report": rep,
		"stats":  s.memory.Stats(),
	})
}

func (s *Server) handleMemorySessions(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	starredOnly := q.Get("starred") == "1" || q.Get("starred") == "true"
	list, err := s.memory.ListSessions(q.Get("workspace_id"), q.Get("client"), q.Get("q"), starredOnly, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleMemorySessionMessages(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	id := r.PathValue("id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	newestFirst := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("order")), "desc")
	sess, msgs, err := s.memory.GetSessionMessagesOrdered(id, limit, offset, newestFirst)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sess == nil {
		writeErr(w, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session":  sess,
		"messages": msgs,
	})
}

func (s *Server) handleMemoryExportSession(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	var in struct {
		Target    string `json:"target"`
		WorkDir   string `json:"work_dir"`
		MaxTurns  int    `json:"max_turns"`
		MaxTokens int    `json:"max_tokens"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	res, err := s.memory.ExportSessionToAgent(memory.ExportRequest{
		SessionID: r.PathValue("id"),
		Target:    in.Target,
		WorkDir:   in.WorkDir,
		MaxTurns:  in.MaxTurns,
		MaxTokens: in.MaxTokens,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMemoryToggleStar(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	var in struct {
		Starred bool `json:"starred"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.memory.ToggleSessionStar(r.PathValue("id"), in.Starred); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "starred": in.Starred})
}

func (s *Server) handleMemorySearch(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	hits, err := s.memory.SearchMessages(q.Get("q"), q.Get("workspace_id"), q.Get("client"), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hits)
}

func (s *Server) handleMemoryListEntries(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := s.memory.ListEntries(q.Get("workspace_id"), q.Get("status"), q.Get("kind"), q.Get("q"), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleMemoryCreateEntry(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	var in struct {
		WorkspaceID   string `json:"workspace_id"`
		Scope         string `json:"scope"`
		Kind          string `json:"kind"`
		Status        string `json:"status"`
		Title         string `json:"title"`
		Content       string `json:"content"`
		SourceSession string `json:"source_session"`
		SourceMsgIdx  int    `json:"source_msg_idx"`
		SupersedesID  string `json:"supersedes_id"`
	}
	in.SourceMsgIdx = -1
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	created, err := s.memory.CreateEntry(memory.MemoryEntry{
		WorkspaceID:   in.WorkspaceID,
		Scope:         in.Scope,
		Kind:          in.Kind,
		Status:        in.Status,
		Title:         in.Title,
		Content:       in.Content,
		SourceSession: in.SourceSession,
		SourceMsgIdx:  in.SourceMsgIdx,
	}, in.SupersedesID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleMemoryUpdateEntry(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	var in memory.MemoryEntry
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	updated, err := s.memory.UpdateEntry(r.PathValue("id"), in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleMemoryDeleteEntry(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	if err := s.memory.DeleteEntry(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMemoryHandoff(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	var in struct {
		SessionID string `json:"session_id"`
		FromIdx   int    `json:"from_idx"`
		ToIdx     int    `json:"to_idx"`
		MaxTokens int    `json:"max_tokens"`
	}
	in.FromIdx = -1
	in.ToIdx = -1
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	draft, err := s.memory.BuildHandoffDraft(in.SessionID, in.FromIdx, in.ToIdx, in.MaxTokens)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (s *Server) handleMemoryHandoffToTask(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeErr(w, http.StatusServiceUnavailable, "memory engine unavailable")
		return
	}
	var in struct {
		SessionID   string `json:"session_id"`
		WorkspaceID string `json:"workspace_id"`
		Title       string `json:"title"`
		FromIdx     int    `json:"from_idx"`
		ToIdx       int    `json:"to_idx"`
	}
	in.FromIdx = -1
	in.ToIdx = -1
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	draft, err := s.memory.BuildHandoffDraft(in.SessionID, in.FromIdx, in.ToIdx, 1200)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	wsID := strings.TrimSpace(in.WorkspaceID)
	if wsID == "" {
		wsID = draft.WorkspaceID
	}
	if wsID == "" {
		if wss, _ := s.store.ListWorkspaces(); len(wss) > 0 {
			wsID = wss[0].ID
		}
	}
	if wsID == "" {
		writeErr(w, http.StatusBadRequest, "no workspace available for task creation")
		return
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = fmt.Sprintf("接力：%s", draft.SessionTitle)
	}
	plan, err := s.store.UpsertProjectPlan(store.ProjectPlan{
		WorkspaceID: wsID,
		Title:       title,
		Status:      "in_progress",
		Goal:        fmt.Sprintf("源自 %s 会话 `%s` (%s)", draft.Client, draft.SessionID, draft.Range),
		DesignMD:    draft.Markdown,
		Author:      "memory-dock",
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"task":  plan,
		"draft": draft,
	})
}
