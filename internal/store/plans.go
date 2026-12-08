package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

type PlanStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"` // pending | in_progress | done | skipped
	Note   string `json:"note,omitempty"`
}

// ProjectPlan represents a structured feature spec & implementation checklist
// shared between the developer and all connected Coding Agents.
type ProjectPlan struct {
	ID           string     `json:"id"`
	WorkspaceID  string     `json:"workspace_id"`
	Title        string     `json:"title"`
	Branch       string     `json:"branch"`
	Status       string     `json:"status"` // draft | approved | in_progress | completed
	Goal         string     `json:"goal"`
	DesignMD     string     `json:"design_md"`
	TargetFiles  []string   `json:"target_files"`
	Steps        []PlanStep `json:"steps"`
	AcceptanceMD string     `json:"acceptance_md"`
	Author       string     `json:"author"`
	UpdatedAt    string     `json:"updated_at"`
	CreatedAt    string     `json:"created_at"`
}

func scanPlan(row interface{ Scan(...any) error }) (ProjectPlan, error) {
	var p ProjectPlan
	var filesJSON, stepsJSON string
	if err := row.Scan(
		&p.ID, &p.WorkspaceID, &p.Title, &p.Branch, &p.Status,
		&p.Goal, &p.DesignMD, &filesJSON, &stepsJSON, &p.AcceptanceMD,
		&p.Author, &p.UpdatedAt, &p.CreatedAt,
	); err != nil {
		return p, err
	}
	_ = json.Unmarshal([]byte(filesJSON), &p.TargetFiles)
	_ = json.Unmarshal([]byte(stepsJSON), &p.Steps)
	if p.TargetFiles == nil {
		p.TargetFiles = []string{}
	}
	if p.Steps == nil {
		p.Steps = []PlanStep{}
	}
	return p, nil
}

func (s *Store) ListProjectPlans(workspaceID, branch, statusFilter string) ([]ProjectPlan, error) {
	query := `
		SELECT id, workspace_id, title, branch, status, goal, design_md, target_files_json, steps_json, acceptance_md, author, updated_at, created_at
		FROM project_plans
		WHERE workspace_id = ?
	`
	args := []any{workspaceID}
	if b := strings.TrimSpace(branch); b != "" {
		query += ` AND (branch = ? OR branch = '')`
		args = append(args, b)
	}
	if st := strings.TrimSpace(statusFilter); st != "" {
		query += ` AND status = ?`
		args = append(args, st)
	}
	query += ` ORDER BY CASE status WHEN 'in_progress' THEN 0 WHEN 'approved' THEN 1 WHEN 'draft' THEN 2 ELSE 3 END, updated_at DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProjectPlan, 0)
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetProjectPlan(id string) (*ProjectPlan, error) {
	row := s.db.QueryRow(`
		SELECT id, workspace_id, title, branch, status, goal, design_md, target_files_json, steps_json, acceptance_md, author, updated_at, created_at
		FROM project_plans WHERE id = ?
	`, strings.TrimSpace(id))
	p, err := scanPlan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func normalizePlanStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "approved", "in_progress", "completed":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "draft"
	}
}

func normalizeStepStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "in_progress", "done", "skipped":
		return strings.ToLower(strings.TrimSpace(s))
	default:
		return "pending"
	}
}

func (s *Store) UpsertProjectPlan(p ProjectPlan) (ProjectPlan, error) {
	if p.ID == "" {
		p.ID = newID("plan")
	}
	p.Title = strings.TrimSpace(p.Title)
	p.Branch = strings.TrimSpace(p.Branch)
	p.Status = normalizePlanStatus(p.Status)
	p.Goal = strings.TrimSpace(p.Goal)
	p.DesignMD = strings.TrimSpace(p.DesignMD)
	p.AcceptanceMD = strings.TrimSpace(p.AcceptanceMD)
	p.Author = strings.TrimSpace(p.Author)
	if p.TargetFiles == nil {
		p.TargetFiles = []string{}
	}
	if p.Steps == nil {
		p.Steps = []PlanStep{}
	}
	for i := range p.Steps {
		if strings.TrimSpace(p.Steps[i].ID) == "" {
			p.Steps[i].ID = newID("stp")
		}
		p.Steps[i].Title = strings.TrimSpace(p.Steps[i].Title)
		p.Steps[i].Status = normalizeStepStatus(p.Steps[i].Status)
		p.Steps[i].Note = strings.TrimSpace(p.Steps[i].Note)
	}
	filesB, _ := json.Marshal(p.TargetFiles)
	stepsB, _ := json.Marshal(p.Steps)
	now := nowISO()
	if p.CreatedAt == "" {
		p.CreatedAt = now
	}
	p.UpdatedAt = now

	_, err := s.db.Exec(`
		INSERT INTO project_plans(
			id, workspace_id, title, branch, status, goal, design_md,
			target_files_json, steps_json, acceptance_md, author, updated_at, created_at
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			title = excluded.title,
			branch = excluded.branch,
			status = excluded.status,
			goal = excluded.goal,
			design_md = excluded.design_md,
			target_files_json = excluded.target_files_json,
			steps_json = excluded.steps_json,
			acceptance_md = excluded.acceptance_md,
			author = CASE WHEN excluded.author != '' THEN excluded.author ELSE project_plans.author END,
			updated_at = excluded.updated_at
	`, p.ID, p.WorkspaceID, p.Title, p.Branch, p.Status, p.Goal, p.DesignMD,
		string(filesB), string(stepsB), p.AcceptanceMD, p.Author, p.UpdatedAt, p.CreatedAt)
	return p, err
}

func (s *Store) UpdateProjectPlanStep(planID, stepID, status, note string) (*ProjectPlan, error) {
	p, err := s.GetProjectPlan(planID)
	if err != nil || p == nil {
		return nil, err
	}
	found := false
	allDone := len(p.Steps) > 0
	anyProgress := false
	for i := range p.Steps {
		if p.Steps[i].ID == stepID || p.Steps[i].Title == stepID {
			p.Steps[i].Status = normalizeStepStatus(status)
			if strings.TrimSpace(note) != "" {
				p.Steps[i].Note = strings.TrimSpace(note)
			}
			found = true
		}
		if p.Steps[i].Status != "done" && p.Steps[i].Status != "skipped" {
			allDone = false
		}
		if p.Steps[i].Status == "in_progress" || p.Steps[i].Status == "done" {
			anyProgress = true
		}
	}
	if !found {
		return nil, errors.New("plan step not found")
	}
	if allDone {
		p.Status = "completed"
	} else if anyProgress && (p.Status == "draft" || p.Status == "approved") {
		p.Status = "in_progress"
	}
	saved, err := s.UpsertProjectPlan(*p)
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (s *Store) DeleteProjectPlan(id string) error {
	_, err := s.db.Exec(`DELETE FROM project_plans WHERE id = ?`, id)
	return err
}
