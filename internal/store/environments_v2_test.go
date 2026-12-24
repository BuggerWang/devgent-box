package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/vault"
)

func TestEnvironmentsV2MultiRepoAccessLockAndTasks(t *testing.T) {
	tmp := t.TempDir()
	v, err := vault.Open(filepath.Join(tmp, "vault.key"), "")
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	st, err := Open(filepath.Join(tmp, "store.db"), v)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ws1, err := st.CreateWorkspace(Workspace{Name: "api-repo", Path: tmp, VCSKind: "git"})
	if err != nil {
		t.Fatalf("create ws1: %v", err)
	}
	ws2, err := st.CreateWorkspace(Workspace{Name: "web-repo", Path: tmp, VCSKind: "git"})
	if err != nil {
		t.Fatalf("create ws2: %v", err)
	}

	roDB, err := st.CreateDatabase(DatabaseConfig{
		Alias:    "prod-pg",
		Kind:     "postgres",
		Host:     "10.0.0.10",
		Port:     5432,
		DBName:   "prod",
		Username: "reader",
		Password: "s3cr3t",
		ReadOnly: true,
	})
	if err != nil {
		t.Fatalf("create roDB: %v", err)
	}
	rwDB, err := st.CreateDatabase(DatabaseConfig{
		Alias:    "dev-pg",
		Kind:     "postgres",
		Host:     "127.0.0.1",
		Port:     5432,
		DBName:   "app_dev",
		Username: "dev",
		Password: "devpass",
		ReadOnly: false,
	})
	if err != nil {
		t.Fatalf("create rwDB: %v", err)
	}

	env, err := st.CreateEnvironment(Environment{
		Slug:      "fullstack-dev",
		Name:      "全栈开发环境",
		VerifyCmd: "go test ./...",
		IsActive:  true,
	})
	if err != nil {
		t.Fatalf("create global env: %v", err)
	}

	_, err = st.UpsertEnvironmentMount(EnvironmentMount{
		EnvID:      env.ID,
		SlotKind:   "code_repo",
		SlotKey:    "backend",
		TargetType: "workspace",
		TargetID:   ws1.ID,
		IsDefault:  true,
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("mount repo 1: %v", err)
	}
	_, err = st.UpsertEnvironmentMount(EnvironmentMount{
		EnvID:      env.ID,
		SlotKind:   "code_repo",
		SlotKey:    "frontend",
		TargetType: "workspace",
		TargetID:   ws2.ID,
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("mount repo 2: %v", err)
	}
	_, err = st.UpsertEnvironmentMount(EnvironmentMount{
		EnvID:      env.ID,
		SlotKind:   "datastore",
		SlotKey:    "main_db",
		TargetType: "database",
		TargetID:   rwDB.ID,
		IsDefault:  true,
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("mount rwDB: %v", err)
	}
	res, err := st.UpsertEnvironmentMount(EnvironmentMount{
		EnvID:      env.ID,
		SlotKind:   "datastore",
		SlotKey:    "prod_ref",
		TargetType: "database",
		TargetID:   roDB.ID,
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("mount roDB: %v", err)
	}

	var mainMountID, prodMountID string
	for _, m := range res.Mounts {
		if m.SlotKey == "main_db" {
			mainMountID = m.ID
			if m.AccessMode != "rw" {
				t.Fatalf("expected main_db rw, got %s", m.AccessMode)
			}
		}
		if m.SlotKey == "prod_ref" {
			prodMountID = m.ID
			if !m.PoolLocked || m.AccessMode != "ro" {
				t.Fatalf("expected prod_ref pool_locked ro, got locked=%v mode=%s", m.PoolLocked, m.AccessMode)
			}
		}
	}
	res, err = st.SetMountAccessMode(prodMountID, "rw")
	if err != nil {
		t.Fatalf("attempt widen prod_ref: %v", err)
	}
	for _, m := range res.Mounts {
		if m.ID == prodMountID && m.AccessMode != "ro" {
			t.Fatalf("pool ceiling violated! prod_ref became %s", m.AccessMode)
		}
	}

	res, err = st.SetMountAccessMode(mainMountID, "confirm")
	if err != nil {
		t.Fatalf("set confirm: %v", err)
	}
	for _, m := range res.Mounts {
		if m.ID == mainMountID && m.AccessMode != "confirm" {
			t.Fatalf("expected confirm, got %s", m.AccessMode)
		}
	}
	res, err = st.SetEnvironmentReadOnlyLock(env.ID, true)
	if err != nil {
		t.Fatalf("enable ro lock: %v", err)
	}
	for _, m := range res.Mounts {
		if m.ID == mainMountID && m.AccessMode != "ro" {
			t.Fatalf("expected ro under ReadOnlyLocked, got %s", m.AccessMode)
		}
	}
	res, _ = st.SetEnvironmentReadOnlyLock(env.ID, false)
	for _, m := range res.Mounts {
		if m.ID == mainMountID && m.AccessMode != "confirm" {
			t.Fatalf("expected confirm restored after unlock, got %s", m.AccessMode)
		}
	}

	expandedMasked := st.ExpandEnvironmentVariableMap(map[string]string{
		"DATABASE_URL": "${{main_db.url}}",
		"DB_HOST":      "${{main_db.host}}",
	}, res, false)
	if expandedMasked["DB_HOST"] != "127.0.0.1" || expandedMasked["DATABASE_URL"] != "postgresql://dev:***@127.0.0.1:5432/app_dev" {
		t.Fatalf("unexpected masked expansion: %#v", expandedMasked)
	}
	expandedReal := st.ExpandEnvironmentVariableMap(map[string]string{
		"DATABASE_URL": "${{main_db.url}}",
	}, res, true)
	if expandedReal["DATABASE_URL"] != "postgresql://dev:devpass@127.0.0.1:5432/app_dev" {
		t.Fatalf("unexpected secret expansion: %#v", expandedReal)
	}

	rep, err := st.CheckEnvironmentHealth(context.Background(), env.ID)
	if err != nil || rep.TotalCount < 4 {
		t.Fatalf("health check failed: %v %#v", err, rep)
	}
	brEnv, err := st.CreateBranchEnvironment(env.ID, BranchEnvironmentParams{
		Slug:          "fullstack-dev-ag1",
		Name:          "分支沙盒 ag1",
		Branch:        "fix/bug-1",
		IsolatePorts:  true,
		IsolatePrefix: true,
	})
	if err != nil || !brEnv.IsBranch {
		t.Fatalf("create branch env failed: %v", err)
	}

	task, err := st.UpsertTask(TaskRecord{
		Title:    "修复跨仓鉴权问题",
		EnvID:    env.ID,
		RepoIDs:  []string{ws1.ID, ws2.ID},
		Status:   "in_progress",
		Priority: "high",
		Goal:     "打通前后端鉴权错误码",
		Steps:    []PlanStep{{Title: "定位后端 500"}, {Title: "更新前端提示"}},
	})
	if err != nil || len(task.RepoNames) != 2 || task.EnvSlug != "fullstack-dev" {
		t.Fatalf("upsert task failed: %v %#v", err, task)
	}
	_, err = st.AppendCheckpoint(TaskCheckpoint{
		PlanID:       task.ID,
		Title:        "已完成后端根因定位",
		Summary:      "发现 token 解析空指针，已修复并跑通单测",
		AuthorAgent:  "Claude Code",
		Files:        []string{"internal/auth/jwt.go"},
		VerifyStatus: "passed",
	})
	if err != nil {
		t.Fatalf("append checkpoint: %v", err)
	}
	loaded, err := st.GetTask(task.ID)
	if err != nil || loaded.HandoffCount != 1 || loaded.Handoffs[0].EnvSlug != "fullstack-dev" {
		t.Fatalf("get task with handoffs failed: %v %#v", err, loaded)
	}
}
