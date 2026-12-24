package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// TaskCheckpoint unifies cross-Agent and human handoff notes directly onto a Task timeline (or standalone).
type TaskCheckpoint struct {
	ID           string   `json:"id"`
	PlanID       string   `json:"plan_id"`
	WorkspaceID  string   `json:"workspace_id"`
	EnvID        string   `json:"env_id"`
	EnvName      string   `json:"env_name,omitempty"`
	EnvSlug      string   `json:"env_slug,omitempty"`
	Branch       string   `json:"branch"`
	Title        string   `json:"title"`
	Status       string   `json:"status"` // open | resolved
	Summary      string   `json:"summary"`
	AuthorAgent  string   `json:"author_agent"`
	Files        []string `json:"files"`
	VerifyStatus string   `json:"verify_status"` // passed | failed | ""
	UpdatedAt    string   `json:"updated_at"`
	CreatedAt    string   `json:"created_at"`
}

// TaskRecord is the first-class cross-repository, environment-bound engineering task.
type TaskRecord struct {
	ID           string           `json:"id"`
	WorkspaceID  string           `json:"workspace_id"`
	RepoIDs      []string         `json:"repo_ids"`
	RepoNames    []string         `json:"repo_names,omitempty"`
	EnvID        string           `json:"env_id"`
	EnvName      string           `json:"env_name,omitempty"`
	EnvSlug      string           `json:"env_slug,omitempty"`
	Title        string           `json:"title"`
	Branch       string           `json:"branch"`
	Status       string           `json:"status"`   // draft | approved | in_progress | completed
	Priority     string           `json:"priority"` // low | medium | high
	Goal         string           `json:"goal"`
	DesignMD     string           `json:"design_md"`
	TargetFiles  []string         `json:"target_files"`
	Steps        []PlanStep       `json:"steps"`
	AcceptanceMD string           `json:"acceptance_md"`
	Author       string           `json:"author"`
	HandoffCount int              `json:"handoff_count"`
	Handoffs     []TaskCheckpoint `json:"handoffs,omitempty"`
	UpdatedAt    string           `json:"updated_at"`
	CreatedAt    string           `json:"created_at"`
}

type TaskFilter struct {
	WorkspaceID string
	EnvID       string
	Status      string
}

func (s *Store) migrateTasksV2() {
	s.addColumnIfMissing("project_plans", "env_id", "TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("project_plans", "repo_ids_json", "TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("project_plans", "priority", "TEXT NOT NULL DEFAULT 'medium'")

	s.addColumnIfMissing("project_handoffs", "plan_id", "TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("project_handoffs", "env_id", "TEXT NOT NULL DEFAULT ''")
	s.addColumnIfMissing("project_handoffs", "files_json", "TEXT NOT NULL DEFAULT '[]'")
	s.addColumnIfMissing("project_handoffs", "verify_status", "TEXT NOT NULL DEFAULT ''")
}

func scanTaskRecord(r rowScanner) (TaskRecord, error) {
	var t TaskRecord
	var filesJSON, stepsJSON, reposJSON string
	if err := r.Scan(
		&t.ID, &t.WorkspaceID, &t.Title, &t.Branch, &t.Status,
		&t.Goal, &t.DesignMD, &filesJSON, &stepsJSON, &t.AcceptanceMD,
		&t.Author, &t.UpdatedAt, &t.CreatedAt,
		&t.EnvID, &reposJSON, &t.Priority,
	); err != nil {
		return t, err
	}
	_ = json.Unmarshal([]byte(filesJSON), &t.TargetFiles)
	_ = json.Unmarshal([]byte(stepsJSON), &t.Steps)
	_ = json.Unmarshal([]byte(reposJSON), &t.RepoIDs)
	if t.TargetFiles == nil {
		t.TargetFiles = []string{}
	}
	if t.Steps == nil {
		t.Steps = []PlanStep{}
	}
	if len(t.RepoIDs) == 0 && t.WorkspaceID != "" {
		t.RepoIDs = []string{t.WorkspaceID}
	}
	if t.RepoIDs == nil {
		t.RepoIDs = []string{}
	}
	if t.Priority == "" {
		t.Priority = "medium"
	}
	return t, nil
}

func scanTaskCheckpoint(r rowScanner) (TaskCheckpoint, error) {
	var c TaskCheckpoint
	var filesJSON string
	if err := r.Scan(
		&c.ID, &c.WorkspaceID, &c.Branch, &c.Title, &c.Status, &c.Summary, &c.AuthorAgent,
		&c.UpdatedAt, &c.CreatedAt, &c.PlanID, &c.EnvID, &filesJSON, &c.VerifyStatus,
	); err != nil {
		return c, err
	}
	_ = json.Unmarshal([]byte(filesJSON), &c.Files)
	if c.Files == nil {
		c.Files = []string{}
	}
	return c, nil
}

func (s *Store) enrichTasksMeta(tasks []TaskRecord) {
	wsNames := map[string]string{}
	if wss, err := s.ListWorkspaces(); err == nil {
		for _, w := range wss {
			wsNames[w.ID] = w.Name
		}
	}
	envMap := map[string]Environment{}
	if envs, err := s.listAllRawEnvironments(); err == nil {
		for _, e := range envs {
			envMap[e.ID] = e
		}
	}
	// Count checkpoints per plan_id
	hCounts := map[string]int{}
	if rows, err := s.rDB().Query(`SELECT plan_id, COUNT(1) FROM project_handoffs WHERE plan_id != '' GROUP BY plan_id`); err == nil {
		for rows.Next() {
			var pid string
			var cnt int
			if rows.Scan(&pid, &cnt) == nil {
				hCounts[pid] = cnt
			}
		}
		rows.Close()
	}
	for i := range tasks {
		names := make([]string, 0, len(tasks[i].RepoIDs))
		for _, rid := range tasks[i].RepoIDs {
			if n, ok := wsNames[rid]; ok {
				names = append(names, n)
			}
		}
		tasks[i].RepoNames = names
		if tasks[i].EnvID != "" {
			if e, ok := envMap[tasks[i].EnvID]; ok {
				tasks[i].EnvName = e.Name
				tasks[i].EnvSlug = e.Slug
			}
		}
		tasks[i].HandoffCount = hCounts[tasks[i].ID]
	}
}

func (s *Store) ListTasks(f TaskFilter) ([]TaskRecord, error) {
	q := `
		SELECT id, workspace_id, title, branch, status, goal, design_md, target_files_json, steps_json,
		       acceptance_md, author, updated_at, created_at, env_id, repo_ids_json, priority
		FROM project_plans
		WHERE 1=1
	`
	args := make([]any, 0)
	if st := strings.TrimSpace(f.Status); st != "" && st != "all" {
		if st == "active" {
			q += ` AND status != 'completed'`
		} else {
			q += ` AND status = ?`
			args = append(args, st)
		}
	}
	if eid := strings.TrimSpace(f.EnvID); eid != "" {
		q += ` AND env_id = ?`
		args = append(args, eid)
	}
	q += ` ORDER BY CASE WHEN status = 'in_progress' THEN 0 WHEN status = 'approved' THEN 1 WHEN status = 'draft' THEN 2 ELSE 3 END, updated_at DESC`

	rows, err := s.rDB().Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TaskRecord, 0)
	wsFilter := strings.TrimSpace(f.WorkspaceID)
	for rows.Next() {
		t, sErr := scanTaskRecord(rows)
		if sErr != nil {
			return nil, sErr
		}
		if wsFilter != "" {
			matched := t.WorkspaceID == wsFilter
			for _, rid := range t.RepoIDs {
				if rid == wsFilter {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.enrichTasksMeta(out)
	return out, nil
}

func (s *Store) GetTask(id string) (*TaskRecord, error) {
	row := s.rDB().QueryRow(`
		SELECT id, workspace_id, title, branch, status, goal, design_md, target_files_json, steps_json,
		       acceptance_md, author, updated_at, created_at, env_id, repo_ids_json, priority
		FROM project_plans
		WHERE id = ?
	`, strings.TrimSpace(id))
	t, err := scanTaskRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	list := []TaskRecord{t}
	s.enrichTasksMeta(list)
	out := list[0]
	cps, _ := s.ListCheckpoints(out.ID, "", "", true)
	out.Handoffs = cps
	out.HandoffCount = len(cps)
	return &out, nil
}

func (s *Store) UpsertTask(t TaskRecord) (*TaskRecord, error) {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return nil, errors.New("task title is required")
	}
	if t.Status == "" {
		t.Status = "draft"
	}
	if t.Priority == "" {
		t.Priority = "medium"
	}
	if t.Author == "" {
		t.Author = "developer"
	}
	if len(t.RepoIDs) > 0 && t.WorkspaceID == "" {
		t.WorkspaceID = t.RepoIDs[0]
	} else if t.WorkspaceID != "" && len(t.RepoIDs) == 0 {
		t.RepoIDs = []string{t.WorkspaceID}
	}
	if t.RepoIDs == nil {
		t.RepoIDs = []string{}
	}
	if t.TargetFiles == nil {
		t.TargetFiles = []string{}
	}
	if t.Steps == nil {
		t.Steps = []PlanStep{}
	}
	for i := range t.Steps {
		if strings.TrimSpace(t.Steps[i].ID) == "" {
			t.Steps[i].ID = newID("stp")
		}
		if t.Steps[i].Status == "" {
			t.Steps[i].Status = "pending"
		}
	}
	filesB, _ := json.Marshal(t.TargetFiles)
	stepsB, _ := json.Marshal(t.Steps)
	reposB, _ := json.Marshal(t.RepoIDs)
	now := nowISO()

	if t.ID != "" {
		if cur, _ := s.GetTask(t.ID); cur != nil {
			_, err := s.db.Exec(`
				UPDATE project_plans
				SET workspace_id = ?, title = ?, branch = ?, status = ?, goal = ?, design_md = ?,
				    target_files_json = ?, steps_json = ?, acceptance_md = ?, author = ?, updated_at = ?,
				    env_id = ?, repo_ids_json = ?, priority = ?
				WHERE id = ?
			`, t.WorkspaceID, t.Title, t.Branch, t.Status, t.Goal, t.DesignMD,
				string(filesB), string(stepsB), t.AcceptanceMD, t.Author, now,
				t.EnvID, string(reposB), t.Priority, cur.ID)
			if err != nil {
				return nil, err
			}
			return s.GetTask(cur.ID)
		}
	}
	t.ID = newID("pln")
	_, err := s.db.Exec(`
		INSERT INTO project_plans(
			id, workspace_id, title, branch, status, goal, design_md, target_files_json, steps_json,
			acceptance_md, author, updated_at, created_at, env_id, repo_ids_json, priority
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, t.ID, t.WorkspaceID, t.Title, t.Branch, t.Status, t.Goal, t.DesignMD,
		string(filesB), string(stepsB), t.AcceptanceMD, t.Author, now, now,
		t.EnvID, string(reposB), t.Priority)
	if err != nil {
		return nil, err
	}
	return s.GetTask(t.ID)
}

func (s *Store) ListCheckpoints(planID, workspaceID, envID string, includeResolved bool) ([]TaskCheckpoint, error) {
	q := `
		SELECT id, workspace_id, branch, title, status, summary, author_agent, updated_at, created_at,
		       plan_id, env_id, files_json, verify_status
		FROM project_handoffs
		WHERE 1=1
	`
	args := make([]any, 0)
	if pid := strings.TrimSpace(planID); pid != "" {
		if pid == "_standalone" {
			q += ` AND plan_id = ''`
		} else {
			q += ` AND plan_id = ?`
			args = append(args, pid)
		}
	}
	if wid := strings.TrimSpace(workspaceID); wid != "" {
		q += ` AND workspace_id = ?`
		args = append(args, wid)
	}
	if eid := strings.TrimSpace(envID); eid != "" {
		q += ` AND env_id = ?`
		args = append(args, eid)
	}
	if !includeResolved {
		q += ` AND status = 'open'`
	}
	q += ` ORDER BY created_at DESC`

	rows, err := s.rDB().Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	envMap := map[string]Environment{}
	if envs, eErr := s.listAllRawEnvironments(); eErr == nil {
		for _, e := range envs {
			envMap[e.ID] = e
		}
	}

	out := make([]TaskCheckpoint, 0)
	for rows.Next() {
		cp, sErr := scanTaskCheckpoint(rows)
		if sErr != nil {
			return nil, sErr
		}
		if cp.EnvID != "" {
			if e, ok := envMap[cp.EnvID]; ok {
				cp.EnvName = e.Name
				cp.EnvSlug = e.Slug
			}
		}
		out = append(out, cp)
	}
	return out, rows.Err()
}

func (s *Store) AppendCheckpoint(cp TaskCheckpoint) (*TaskCheckpoint, error) {
	cp.Title = strings.TrimSpace(cp.Title)
	cp.Summary = strings.TrimSpace(cp.Summary)
	if cp.Title == "" && cp.Summary == "" {
		return nil, errors.New("checkpoint title or summary is required")
	}
	if cp.Title == "" {
		r := []rune(cp.Summary)
		if len(r) > 36 {
			cp.Title = string(r[:36]) + "..."
		} else {
			cp.Title = cp.Summary
		}
	}
	if cp.Status == "" {
		cp.Status = "open"
	}
	if cp.AuthorAgent == "" {
		cp.AuthorAgent = "developer"
	}
	if cp.PlanID != "" && (cp.WorkspaceID == "" || cp.EnvID == "") {
		if task, _ := s.GetTask(cp.PlanID); task != nil {
			if cp.WorkspaceID == "" {
				cp.WorkspaceID = task.WorkspaceID
			}
			if cp.EnvID == "" {
				cp.EnvID = task.EnvID
			}
			if cp.Branch == "" {
				cp.Branch = task.Branch
			}
		}
	}
	if cp.Files == nil {
		cp.Files = []string{}
	}
	filesB, _ := json.Marshal(cp.Files)
	now := nowISO()

	if cp.ID != "" {
		var existingID string
		_ = s.rDB().QueryRow(`SELECT id FROM project_handoffs WHERE id = ?`, cp.ID).Scan(&existingID)
		if existingID != "" {
			_, err := s.db.Exec(`
				UPDATE project_handoffs
				SET workspace_id = ?, branch = ?, title = ?, status = ?, summary = ?, author_agent = ?,
				    updated_at = ?, plan_id = ?, env_id = ?, files_json = ?, verify_status = ?
				WHERE id = ?
			`, cp.WorkspaceID, cp.Branch, cp.Title, cp.Status, cp.Summary, cp.AuthorAgent,
				now, cp.PlanID, cp.EnvID, string(filesB), cp.VerifyStatus, existingID)
			if err != nil {
				return nil, err
			}
			cp.UpdatedAt = now
			return &cp, nil
		}
	}
	cp.ID = newID("hnd")
	cp.CreatedAt = now
	cp.UpdatedAt = now
	_, err := s.db.Exec(`
		INSERT INTO project_handoffs(
			id, workspace_id, branch, title, status, summary, author_agent, updated_at, created_at,
			plan_id, env_id, files_json, verify_status
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, cp.ID, cp.WorkspaceID, cp.Branch, cp.Title, cp.Status, cp.Summary, cp.AuthorAgent,
		now, now, cp.PlanID, cp.EnvID, string(filesB), cp.VerifyStatus)
	if err != nil {
		return nil, err
	}
	if cp.PlanID != "" {
		_, _ = s.db.Exec(`UPDATE project_plans SET updated_at = ? WHERE id = ?`, now, cp.PlanID)
	}
	return &cp, nil
}

func (s *Store) UpdateCheckpointStatus(id, status string) error {
	st := strings.ToLower(strings.TrimSpace(status))
	if st != "resolved" {
		st = "open"
	}
	_, err := s.db.Exec(`UPDATE project_handoffs SET status = ?, updated_at = ? WHERE id = ?`, st, nowISO(), strings.TrimSpace(id))
	return err
}

func (s *Store) DeleteCheckpoint(id string) error {
	_, err := s.db.Exec(`DELETE FROM project_handoffs WHERE id = ?`, strings.TrimSpace(id))
	return err
}
