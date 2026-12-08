package store

import "strings"

// ProjectHandoff is a lightweight, branch-scoped cross-Agent scratchpad note
// allowing Coding Agents (Antigravity, Codex, Claude Code, Cursor, etc.) and humans
// to pass findings, root causes, and next steps seamlessly across sessions.
type ProjectHandoff struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Branch      string `json:"branch"`
	Title       string `json:"title"`
	Status      string `json:"status"` // "open" | "resolved"
	Summary     string `json:"summary"`
	AuthorAgent string `json:"author_agent"`
	UpdatedAt   string `json:"updated_at"`
	CreatedAt   string `json:"created_at"`
}

func (s *Store) ListProjectHandoffs(workspaceID, branch string, includeResolved bool) ([]ProjectHandoff, error) {
	query := `
		SELECT id, workspace_id, branch, title, status, summary, author_agent, updated_at, created_at
		FROM project_handoffs
		WHERE workspace_id = ?
	`
	args := []any{workspaceID}
	if !includeResolved {
		query += ` AND status = 'open'`
	}
	if b := strings.TrimSpace(branch); b != "" {
		// Match notes scoped to this branch OR branch-agnostic project notes
		query += ` AND (branch = ? OR branch = '')`
		args = append(args, b)
	}
	query += ` ORDER BY CASE WHEN status = 'open' THEN 0 ELSE 1 END, updated_at DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProjectHandoff, 0)
	for rows.Next() {
		var h ProjectHandoff
		if err := rows.Scan(&h.ID, &h.WorkspaceID, &h.Branch, &h.Title, &h.Status, &h.Summary, &h.AuthorAgent, &h.UpdatedAt, &h.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) UpsertProjectHandoff(h ProjectHandoff) (ProjectHandoff, error) {
	if h.ID == "" {
		h.ID = newID("hnd")
	}
	h.Branch = strings.TrimSpace(h.Branch)
	h.Title = strings.TrimSpace(h.Title)
	h.Summary = strings.TrimSpace(h.Summary)
	h.AuthorAgent = strings.TrimSpace(h.AuthorAgent)
	if h.Status != "resolved" {
		h.Status = "open"
	}
	now := nowISO()
	if h.CreatedAt == "" {
		h.CreatedAt = now
	}
	h.UpdatedAt = now

	_, err := s.db.Exec(`
		INSERT INTO project_handoffs(id, workspace_id, branch, title, status, summary, author_agent, updated_at, created_at)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			branch = excluded.branch,
			title = excluded.title,
			status = excluded.status,
			summary = excluded.summary,
			author_agent = CASE WHEN excluded.author_agent != '' THEN excluded.author_agent ELSE project_handoffs.author_agent END,
			updated_at = excluded.updated_at
	`, h.ID, h.WorkspaceID, h.Branch, h.Title, h.Status, h.Summary, h.AuthorAgent, h.UpdatedAt, h.CreatedAt)
	return h, err
}

func (s *Store) ResolveProjectHandoff(id, workspaceID string) error {
	_, err := s.db.Exec(`UPDATE project_handoffs SET status = 'resolved', updated_at = ? WHERE id = ? AND (? = '' OR workspace_id = ?)`, nowISO(), id, workspaceID, workspaceID)
	return err
}

func (s *Store) DeleteProjectHandoff(id string) error {
	_, err := s.db.Exec(`DELETE FROM project_handoffs WHERE id = ?`, id)
	return err
}
