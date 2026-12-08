package scm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type DiffLine struct {
	Kind    string `json:"kind"` // ctx | add | del
	OldLine int    `json:"old_line,omitempty"`
	NewLine int    `json:"new_line,omitempty"`
	Text    string `json:"text"`
}

type DiffHunk struct {
	Header   string     `json:"header"`
	OldStart int        `json:"old_start"`
	NewStart int        `json:"new_start"`
	Lines    []DiffLine `json:"lines"`
}

type DiffFile struct {
	OldPath   string     `json:"old_path"`
	NewPath   string     `json:"new_path"`
	Status    string     `json:"status"` // added | modified | deleted | renamed
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
	Binary    bool       `json:"binary,omitempty"`
	Untracked bool       `json:"untracked,omitempty"`
	Hunks     []DiffHunk `json:"hunks"`
}

type StructuredDiff struct {
	Title        string     `json:"title,omitempty"`
	Hash         string     `json:"hash,omitempty"`
	Author       string     `json:"author,omitempty"`
	Date         string     `json:"date,omitempty"`
	TotalFiles   int        `json:"total_files"`
	TotalAdded   int        `json:"total_added"`
	TotalDeleted int        `json:"total_deleted"`
	Truncated    bool       `json:"truncated,omitempty"`
	Files        []DiffFile `json:"files"`
}

type BranchCompareResult struct {
	Base    string         `json:"base"`
	Head    string         `json:"head"`
	Commits []Commit       `json:"commits"`
	Diff    StructuredDiff `json:"diff"`
}

var hunkHeaderRx = regexp.MustCompile(`^@@\s+-(\d+)(?:,\d+)?\s+\+(\d+)(?:,\d+)?\s+@@(.*)$`)

// ParseUnifiedDiff converts raw git unified diff output into clean per-file structured hunks and line numbers.
func ParseUnifiedDiff(raw string) StructuredDiff {
	out := StructuredDiff{Files: []DiffFile{}}
	lines := strings.Split(raw, "\n")

	var curFile *DiffFile
	var curHunk *DiffHunk
	oldLine, newLine := 0, 0

	flushHunk := func() {
		if curFile != nil && curHunk != nil {
			curFile.Hunks = append(curFile.Hunks, *curHunk)
			curHunk = nil
		}
	}
	flushFile := func() {
		flushHunk()
		if curFile != nil {
			if curFile.NewPath == "" {
				curFile.NewPath = curFile.OldPath
			}
			if curFile.OldPath == "" {
				curFile.OldPath = curFile.NewPath
			}
			if curFile.Status == "" {
				curFile.Status = "modified"
			}
			out.Files = append(out.Files, *curFile)
			out.TotalAdded += curFile.Additions
			out.TotalDeleted += curFile.Deletions
			curFile = nil
		}
	}

	for _, ln := range lines {
		if strings.HasPrefix(ln, "diff --git ") {
			flushFile()
			curFile = &DiffFile{Status: "modified", Hunks: []DiffHunk{}}
			// Parse "diff --git a/foo b/bar"
			rest := strings.TrimPrefix(ln, "diff --git ")
			if idx := strings.Index(rest, " b/"); idx > 0 {
				curFile.OldPath = strings.TrimPrefix(rest[:idx], "a/")
				curFile.NewPath = rest[idx+3:]
			}
			continue
		}
		if curFile == nil {
			continue
		}
		if strings.HasPrefix(ln, "new file mode ") {
			curFile.Status = "added"
			continue
		}
		if strings.HasPrefix(ln, "deleted file mode ") {
			curFile.Status = "deleted"
			continue
		}
		if strings.HasPrefix(ln, "rename from ") {
			curFile.Status = "renamed"
			curFile.OldPath = strings.TrimPrefix(ln, "rename from ")
			continue
		}
		if strings.HasPrefix(ln, "rename to ") {
			curFile.Status = "renamed"
			curFile.NewPath = strings.TrimPrefix(ln, "rename to ")
			continue
		}
		if strings.HasPrefix(ln, "Binary files ") || strings.HasPrefix(ln, "GIT binary patch") {
			curFile.Binary = true
			continue
		}
		if strings.HasPrefix(ln, "--- ") {
			p := strings.TrimPrefix(ln, "--- ")
			if p != "/dev/null" {
				curFile.OldPath = strings.TrimPrefix(p, "a/")
			}
			continue
		}
		if strings.HasPrefix(ln, "+++ ") {
			p := strings.TrimPrefix(ln, "+++ ")
			if p != "/dev/null" {
				curFile.NewPath = strings.TrimPrefix(p, "b/")
			}
			continue
		}
		if m := hunkHeaderRx.FindStringSubmatch(ln); m != nil {
			flushHunk()
			os, _ := strconv.Atoi(m[1])
			ns, _ := strconv.Atoi(m[2])
			oldLine = os
			newLine = ns
			curHunk = &DiffHunk{
				Header:   ln,
				OldStart: os,
				NewStart: ns,
				Lines:    []DiffLine{},
			}
			continue
		}
		if curHunk == nil {
			continue
		}
		if strings.HasPrefix(ln, "+") {
			curHunk.Lines = append(curHunk.Lines, DiffLine{
				Kind:    "add",
				NewLine: newLine,
				Text:    ln[1:],
			})
			newLine++
			curFile.Additions++
		} else if strings.HasPrefix(ln, "-") {
			curHunk.Lines = append(curHunk.Lines, DiffLine{
				Kind:    "del",
				OldLine: oldLine,
				Text:    ln[1:],
			})
			oldLine++
			curFile.Deletions++
		} else if strings.HasPrefix(ln, " ") {
			curHunk.Lines = append(curHunk.Lines, DiffLine{
				Kind:    "ctx",
				OldLine: oldLine,
				NewLine: newLine,
				Text:    ln[1:],
			})
			oldLine++
			newLine++
		}
	}
	flushFile()
	out.TotalFiles = len(out.Files)
	return out
}

const maxStructuredDiffBytes = 240 * 1024

func capDiffString(raw string) (string, bool) {
	if len(raw) <= maxStructuredDiffBytes {
		return raw, false
	}
	cut := raw[:maxStructuredDiffBytes]
	if idx := strings.LastIndex(cut, "\n"); idx > 0 {
		cut = cut[:idx]
	}
	return cut, true
}

func GetStructuredCommitDiff(ctx context.Context, repoPath, hash string) (StructuredDiff, error) {
	if DetectVCS(repoPath) != "git" {
		return StructuredDiff{Files: []DiffFile{}}, errors.New("structured diff requires a Git repository")
	}
	h := strings.TrimSpace(hash)
	if h == "" || strings.HasPrefix(h, "-") {
		return StructuredDiff{Files: []DiffFile{}}, errors.New("invalid commit hash")
	}
	meta := strings.TrimSpace(mustOut(ctx, repoPath, "git", "show", "-s", "--date=iso-strict", "--format=%h|%an|%ad|%s", h))
	raw, stderr, err := runCmdWithStderr(ctx, repoPath, "git", "show", "--patch", "--unified=3", "--no-color", "--find-renames", "--format=", h)
	if err != nil {
		if stderr != "" {
			return StructuredDiff{Files: []DiffFile{}}, errors.New(stderr)
		}
		return StructuredDiff{Files: []DiffFile{}}, err
	}
	raw, trunc := capDiffString(raw)
	sd := ParseUnifiedDiff(raw)
	sd.Truncated = trunc
	if parts := strings.SplitN(meta, "|", 4); len(parts) == 4 {
		sd.Hash = parts[0]
		sd.Author = parts[1]
		sd.Date = parts[2]
		sd.Title = parts[3]
	} else {
		sd.Hash = h
	}
	return sd, nil
}

// GetWorkingTreeDiff returns structured staged + unstaged + untracked changes in the current Git working directory.
func GetWorkingTreeDiff(ctx context.Context, repoPath string) (StructuredDiff, error) {
	if DetectVCS(repoPath) != "git" {
		return StructuredDiff{Files: []DiffFile{}}, errors.New("workspace is not a Git repository")
	}
	raw, _, err := runCmdWithStderr(ctx, repoPath, "git", "diff", "HEAD", "--unified=3", "--no-color", "--find-renames")
	if err != nil {
		// Fallback for repos without initial HEAD commit
		raw, _, _ = runCmdWithStderr(ctx, repoPath, "git", "diff", "--unified=3", "--no-color")
	}
	raw, trunc := capDiffString(raw)
	sd := ParseUnifiedDiff(raw)
	sd.Title = "工作区未提交改动"
	sd.Truncated = trunc

	// Also include untracked text files (up to 15 files, <= 32KB each) as clean "added" diff cards
	porcelain := mustOut(ctx, repoPath, "git", "status", "--porcelain")
	untrackedCount := 0
	for _, ln := range strings.Split(strings.TrimRight(porcelain, "\n"), "\n") {
		if !strings.HasPrefix(ln, "?? ") || untrackedCount >= 15 {
			continue
		}
		rel := strings.Trim(strings.TrimSpace(strings.TrimPrefix(ln, "?? ")), `"`)
		if rel == "" || strings.HasSuffix(rel, "/") {
			continue
		}
		full := filepath.Join(repoPath, filepath.FromSlash(rel))
		info, stErr := os.Stat(full)
		if stErr != nil || info.IsDir() {
			continue
		}
		untrackedCount++
		df := DiffFile{
			OldPath:   rel,
			NewPath:   rel,
			Status:    "added",
			Untracked: true,
			Hunks:     []DiffHunk{},
		}
		if info.Size() > 32*1024 {
			df.Binary = true
		} else if b, rErr := os.ReadFile(full); rErr == nil {
			isBin := false
			for i := 0; i < len(b) && i < 512; i++ {
				if b[i] == 0 {
					isBin = true
					break
				}
			}
			if isBin {
				df.Binary = true
			} else {
				flines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
				dlines := make([]DiffLine, 0, len(flines))
				for idx, txt := range flines {
					dlines = append(dlines, DiffLine{Kind: "add", NewLine: idx + 1, Text: txt})
				}
				df.Additions = len(dlines)
				df.Hunks = append(df.Hunks, DiffHunk{
					Header:   fmt.Sprintf("@@ -0,0 +1,%d @@ (untracked file)", len(dlines)),
					OldStart: 0,
					NewStart: 1,
					Lines:    dlines,
				})
				sd.TotalAdded += df.Additions
			}
		}
		sd.Files = append(sd.Files, df)
	}
	sd.TotalFiles = len(sd.Files)
	return sd, nil
}

// CompareBranches computes commits and structured diff between base and head (base...head).
func CompareBranches(ctx context.Context, repoPath, base, head string) (BranchCompareResult, error) {
	if DetectVCS(repoPath) != "git" {
		return BranchCompareResult{}, errors.New("workspace is not a Git repository")
	}
	if err := validateBranchName(base); err != nil {
		return BranchCompareResult{}, fmt.Errorf("invalid base branch: %w", err)
	}
	if err := validateBranchName(head); err != nil {
		return BranchCompareResult{}, fmt.Errorf("invalid head branch: %w", err)
	}
	res := BranchCompareResult{
		Base:    base,
		Head:    head,
		Commits: []Commit{},
	}

	// Commits reachable from head but not base
	const sep = "<<<LL_COMMIT>>>"
	logOut, _, _ := runCmdWithStderr(ctx, repoPath, "git", "log",
		"-n", "40",
		"--date=iso-strict",
		"--pretty=format:"+sep+"%H|%h|%an|%ad|%s",
		base+".."+head,
	)
	for _, b := range strings.Split(logOut, sep) {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		parts := strings.SplitN(b, "|", 5)
		if len(parts) < 5 {
			continue
		}
		res.Commits = append(res.Commits, Commit{
			Hash:      parts[0],
			ShortHash: parts[1],
			Author:    parts[2],
			Date:      parts[3],
			Message:   parts[4],
			Files:     []string{},
		})
	}

	diffRaw, stderr, err := runCmdWithStderr(ctx, repoPath, "git", "diff", "--unified=3", "--no-color", "--find-renames", base+"..."+head)
	if err != nil {
		if stderr != "" {
			return res, errors.New(stderr)
		}
		return res, err
	}
	diffRaw, trunc := capDiffString(diffRaw)
	res.Diff = ParseUnifiedDiff(diffRaw)
	res.Diff.Title = fmt.Sprintf("%s ... %s", base, head)
	res.Diff.Truncated = trunc
	return res, nil
}

// GetFileHistory returns the chronological commit evolution for a single relative file path.
func GetFileHistory(ctx context.Context, repoPath, relPath string, limit int) ([]Commit, error) {
	if DetectVCS(repoPath) != "git" {
		return nil, errors.New("file history requires a Git repository")
	}
	clean := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./")
	if clean == "" || strings.HasPrefix(clean, "-") || strings.Contains(clean, "..") {
		return nil, errors.New("invalid file path")
	}
	if limit <= 0 || limit > 80 {
		limit = 30
	}
	const sep = "<<<LL_COMMIT>>>"
	out, stderr, err := runCmdWithStderr(ctx, repoPath, "git", "log",
		"-n", itoa(limit),
		"--follow",
		"--date=iso-strict",
		"--pretty=format:"+sep+"%H|%h|%an|%ad|%s",
		"--", clean,
	)
	if err != nil {
		if stderr != "" {
			return nil, errors.New(stderr)
		}
		return nil, err
	}
	commits := make([]Commit, 0)
	for _, b := range strings.Split(out, sep) {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		parts := strings.SplitN(b, "|", 5)
		if len(parts) < 5 {
			continue
		}
		msg := parts[4]
		low := strings.ToLower(msg)
		commits = append(commits, Commit{
			Hash:      parts[0],
			ShortHash: parts[1],
			Author:    parts[2],
			Date:      parts[3],
			Message:   msg,
			IsRevert:  strings.Contains(low, "revert") || strings.Contains(msg, "回滚") || strings.Contains(msg, "回退"),
			Files:     []string{clean},
		})
	}
	return commits, nil
}
