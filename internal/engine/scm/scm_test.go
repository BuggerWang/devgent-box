package scm

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	mustGit := func(args ...string) {
		t.Helper()
		if _, stderr, err := runCmdWithStderr(ctx, dir, "git", args...); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, stderr)
		}
	}
	mustGit("init", "-b", "main")
	mustGit("config", "user.email", "test@loreline.local")
	mustGit("config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", ".")
	mustGit("commit", "-m", "initial commit")
	mustGit("checkout", "-b", "feature/env-switch")
	if err := os.WriteFile(filepath.Join(dir, "feature.txt"), []byte("v2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", ".")
	mustGit("commit", "-m", "add feature")
	return dir
}

func TestListAndCheckoutBranches(t *testing.T) {
	dir := initTestGitRepo(t)
	ctx := context.Background()

	list := ListBranches(ctx, dir)
	if list.VCSKind != "git" {
		t.Fatalf("expected vcs_kind=git, got %q", list.VCSKind)
	}
	if list.Current != "feature/env-switch" {
		t.Fatalf("expected current=feature/env-switch, got %q", list.Current)
	}
	if len(list.Branches) != 2 {
		t.Fatalf("expected 2 local branches, got %d", len(list.Branches))
	}

	// Switch back to main
	after, err := CheckoutBranch(ctx, dir, "main")
	if err != nil {
		t.Fatalf("checkout main failed: %v", err)
	}
	if after.Current != "main" {
		t.Fatalf("expected current=main after checkout, got %q", after.Current)
	}

	// Reject flag injection and malformed refs
	for _, bad := range []string{"", "--force", "-f", "main..HEAD", "bad..name", "foo@{1}", "bad name", "ref.lock"} {
		if _, err := CheckoutBranch(ctx, dir, bad); err == nil {
			t.Fatalf("expected error for invalid branch name %q", bad)
		}
	}

	// Non-existent branch returns error
	if _, err := CheckoutBranch(ctx, dir, "does-not-exist"); err == nil {
		t.Fatalf("expected error for non-existent branch")
	}

	// Protect uncommitted conflicting changes (never force checkout)
	if err := os.WriteFile(filepath.Join(dir, "feature.txt"), []byte("untracked conflict\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckoutBranch(ctx, dir, "feature/env-switch"); err == nil {
		t.Fatalf("expected checkout to fail when untracked file would be overwritten")
	}
}

func TestStructuredDiffWorkingCompareAndFileHistory(t *testing.T) {
	dir := initTestGitRepo(t)
	ctx := context.Background()

	// 1. Compare main...feature/env-switch
	cmp, err := CompareBranches(ctx, dir, "main", "feature/env-switch")
	if err != nil {
		t.Fatalf("CompareBranches failed: %v", err)
	}
	if len(cmp.Commits) != 1 || cmp.Diff.TotalFiles != 1 || cmp.Diff.Files[0].NewPath != "feature.txt" {
		t.Fatalf("unexpected compare result: commits=%d files=%+v", len(cmp.Commits), cmp.Diff.Files)
	}

	// 2. Structured commit diff
	sd, err := GetStructuredCommitDiff(ctx, dir, cmp.Commits[0].ShortHash)
	if err != nil {
		t.Fatalf("GetStructuredCommitDiff failed: %v", err)
	}
	if sd.TotalFiles != 1 || sd.TotalAdded != 1 {
		t.Fatalf("unexpected structured commit diff: %+v", sd)
	}

	// 3. Single file history
	hist, err := GetFileHistory(ctx, dir, "feature.txt", 10)
	if err != nil || len(hist) != 1 {
		t.Fatalf("GetFileHistory failed: err=%v len=%d", err, len(hist))
	}

	// 4. Working tree diff (modified + untracked file)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\nworld\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "draft.txt"), []byte("new draft\n"), 0644); err != nil {
		t.Fatal(err)
	}
	wd, err := GetWorkingTreeDiff(ctx, dir)
	if err != nil {
		t.Fatalf("GetWorkingTreeDiff failed: %v", err)
	}
	if wd.TotalFiles != 2 {
		t.Fatalf("expected 2 changed files (modified + untracked), got %d: %+v", wd.TotalFiles, wd.Files)
	}
}

func TestDashboardSeparatesSampleFromHistory(t *testing.T) {
	dir := initTestGitRepo(t)
	for i := 0; i < 9; i++ {
		if _, err := runCmd(context.Background(), dir, "git", "commit", "--allow-empty", "-m", "test"); err != nil {
			t.Fatal(err)
		}
	}
	d := BuildDashboard(context.Background(), dir, 3)
	if !d.TotalKnown || d.TotalCommits != 11 || d.CommitsSampled != 3 || len(d.Commits) != 3 {
		t.Fatalf("unexpected counts %+v", d)
	}
}
