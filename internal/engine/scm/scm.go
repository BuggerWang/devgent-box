package scm

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Commit struct {
	Hash      string   `json:"hash"`
	ShortHash string   `json:"short_hash"`
	Author    string   `json:"author"`
	Date      string   `json:"date"`
	Message   string   `json:"message"`
	IsRevert  bool     `json:"is_revert"`
	Files     []string `json:"files"`
}

type WeekBucket struct {
	Label     string `json:"label"`
	Count     int    `json:"count"`
	HasRevert bool   `json:"has_revert"`
}

type Contributor struct {
	Author string `json:"author"`
	Count  int    `json:"count"`
}

type CoChangePair struct {
	FileA      string  `json:"file_a"`
	FileB      string  `json:"file_b"`
	Count      int     `json:"count"`
	Confidence float64 `json:"confidence"`
	Score      float64 `json:"score"`
}

type RiskFile struct {
	Path        string `json:"path"`
	Kind        string `json:"kind"` // revert | churn
	Count       int    `json:"count"`
	LastMessage string `json:"last_message"`
}

type Dashboard struct {
	VCSKind        string         `json:"vcs_kind"`
	Branch         string         `json:"branch"`
	Head           string         `json:"head"`
	DirtyFiles     int            `json:"dirty_files"`
	TotalCommits   int            `json:"total_commits"`
	TotalKnown     bool           `json:"total_known"`
	CommitsSampled int            `json:"commits_sampled"`
	Weekly         []WeekBucket   `json:"weekly"`
	Contributors   []Contributor  `json:"contributors"`
	Commits        []Commit       `json:"commits"`
	CoChanges      []CoChangePair `json:"cochanges"`
	Risks          []RiskFile     `json:"risks"`
}

func DetectVCS(repoPath string) string {
	if _, err := os.Stat(filepath.Join(repoPath, ".git")); err == nil {
		return "git"
	}
	if _, err := os.Stat(filepath.Join(repoPath, ".svn")); err == nil {
		return "svn"
	}
	// Try git rev-parse for nested subdir
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if out, err := runCmd(ctx, repoPath, "git", "rev-parse", "--is-inside-work-tree"); err == nil && strings.TrimSpace(out) == "true" {
		return "git"
	}
	return "none"
}

type BranchInfo struct {
	Name     string `json:"name"`
	Current  bool   `json:"current"`
	Hash     string `json:"hash"`
	Upstream string `json:"upstream,omitempty"`
	IsRemote bool   `json:"is_remote"`
}

type BranchListResult struct {
	VCSKind    string       `json:"vcs_kind"`
	Current    string       `json:"current"`
	Head       string       `json:"head"`
	DirtyFiles int          `json:"dirty_files"`
	Branches   []BranchInfo `json:"branches"`
}

var safeBranchRe = regexp.MustCompile(`^[a-zA-Z0-9._/@-]+$`)

func validateBranchName(name string) error {
	b := strings.TrimSpace(name)
	if b == "" || len(b) > 128 {
		return errors.New("branch name must be 1..128 characters")
	}
	if strings.HasPrefix(b, "-") || strings.HasPrefix(b, "/") || strings.HasSuffix(b, "/") || strings.HasSuffix(b, ".") {
		return fmt.Errorf("invalid branch name %q", b)
	}
	if strings.Contains(b, "..") || strings.Contains(b, "@{") || strings.Contains(b, "//") || strings.HasSuffix(b, ".lock") {
		return fmt.Errorf("invalid branch name %q", b)
	}
	if !safeBranchRe.MatchString(b) {
		return fmt.Errorf("branch name %q contains disallowed characters", b)
	}
	return nil
}

func runCmdWithStderr(ctx context.Context, dir, bin string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), strings.TrimSpace(stderr.String()), err
}

func runCmd(ctx context.Context, dir, bin string, args ...string) (string, error) {
	out, _, err := runCmdWithStderr(ctx, dir, bin, args...)
	if err != nil {
		return "", err
	}
	return out, nil
}

// CurrentStatus returns the active branch, short HEAD hash, and dirty file count for a Git workspace.
func CurrentStatus(ctx context.Context, repoPath string) (branch, head string, dirty int) {
	if DetectVCS(repoPath) != "git" {
		return "", "", 0
	}
	branch = strings.TrimSpace(mustOut(ctx, repoPath, "git", "rev-parse", "--abbrev-ref", "HEAD"))
	head = strings.TrimSpace(mustOut(ctx, repoPath, "git", "rev-parse", "--short", "HEAD"))
	porcelain := mustOut(ctx, repoPath, "git", "status", "--porcelain")
	for _, ln := range strings.Split(strings.TrimSpace(porcelain), "\n") {
		if strings.TrimSpace(ln) != "" {
			dirty++
		}
	}
	return branch, head, dirty
}

// ListBranches returns local and remote Git branches sorted by most recent commit date.
func ListBranches(ctx context.Context, repoPath string) BranchListResult {
	vcs := DetectVCS(repoPath)
	res := BranchListResult{
		VCSKind:  vcs,
		Branches: []BranchInfo{},
	}
	if vcs != "git" {
		return res
	}
	res.Current, res.Head, res.DirtyFiles = CurrentStatus(ctx, repoPath)

	localSet := make(map[string]struct{})
	localOut := mustOut(ctx, repoPath, "git", "for-each-ref",
		"--sort=-committerdate",
		"--format=%(HEAD)|%(refname:short)|%(objectname:short)|%(upstream:short)",
		"refs/heads",
	)
	for _, ln := range strings.Split(strings.TrimSpace(localOut), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		parts := strings.SplitN(ln, "|", 4)
		if len(parts) < 3 {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name == "" {
			continue
		}
		localSet[name] = struct{}{}
		upstream := ""
		if len(parts) >= 4 {
			upstream = strings.TrimSpace(parts[3])
		}
		res.Branches = append(res.Branches, BranchInfo{
			Name:     name,
			Current:  strings.TrimSpace(parts[0]) == "*" || name == res.Current,
			Hash:     strings.TrimSpace(parts[2]),
			Upstream: upstream,
			IsRemote: false,
		})
	}

	remoteOut := mustOut(ctx, repoPath, "git", "for-each-ref",
		"--sort=-committerdate",
		"--format=%(refname:short)|%(objectname:short)",
		"refs/remotes",
	)
	for _, ln := range strings.Split(strings.TrimSpace(remoteOut), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		parts := strings.SplitN(ln, "|", 2)
		if len(parts) < 2 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		if name == "" || strings.HasSuffix(name, "/HEAD") || !strings.Contains(name, "/") {
			continue
		}
		// Skip remote branch if a local branch with the same short name already exists
		shortName := name[strings.Index(name, "/")+1:]
		if _, exists := localSet[shortName]; exists {
			continue
		}
		res.Branches = append(res.Branches, BranchInfo{
			Name:     name,
			Current:  false,
			Hash:     strings.TrimSpace(parts[1]),
			IsRemote: true,
		})
	}
	return res
}

// CheckoutBranch safely switches a Git workspace to an existing local or remote-tracking branch.
// It never uses --force so uncommitted local changes are always protected.
func CheckoutBranch(ctx context.Context, repoPath, branch string) (*BranchListResult, error) {
	if DetectVCS(repoPath) != "git" {
		return nil, errors.New("workspace is not a Git repository")
	}
	target := strings.TrimSpace(branch)
	if err := validateBranchName(target); err != nil {
		return nil, err
	}

	// 1. Existing local branch
	if _, _, err := runCmdWithStderr(ctx, repoPath, "git", "show-ref", "--verify", "--quiet", "refs/heads/"+target); err == nil {
		if _, stderr, err := runCmdWithStderr(ctx, repoPath, "git", "checkout", target); err != nil {
			if stderr != "" {
				return nil, errors.New(stderr)
			}
			return nil, err
		}
		res := ListBranches(ctx, repoPath)
		return &res, nil
	}

	// 2. Existing remote branch (e.g. origin/release-1.2) -> create local tracking branch
	if _, _, err := runCmdWithStderr(ctx, repoPath, "git", "show-ref", "--verify", "--quiet", "refs/remotes/"+target); err == nil {
		if _, stderr, err := runCmdWithStderr(ctx, repoPath, "git", "checkout", "--track", target); err != nil {
			if stderr != "" {
				return nil, errors.New(stderr)
			}
			return nil, err
		}
		res := ListBranches(ctx, repoPath)
		return &res, nil
	}

	return nil, fmt.Errorf("branch %q not found", target)
}

func BuildDashboard(ctx context.Context, repoPath string, limit int) Dashboard {
	if limit <= 0 {
		limit = 200
	}
	vcs := DetectVCS(repoPath)
	dash := Dashboard{
		VCSKind:      vcs,
		Weekly:       make([]WeekBucket, 12),
		Contributors: []Contributor{},
		Commits:      []Commit{},
		CoChanges:    []CoChangePair{},
		Risks:        []RiskFile{},
	}
	if vcs == "none" {
		return dash
	}

	var commits []Commit
	if vcs == "git" {
		dash.Branch = strings.TrimSpace(mustOut(ctx, repoPath, "git", "rev-parse", "--abbrev-ref", "HEAD"))
		dash.Head = strings.TrimSpace(mustOut(ctx, repoPath, "git", "rev-parse", "--short", "HEAD"))
		porcelain := mustOut(ctx, repoPath, "git", "status", "--porcelain")
		for _, ln := range strings.Split(strings.TrimSpace(porcelain), "\n") {
			if strings.TrimSpace(ln) != "" {
				dash.DirtyFiles++
			}
		}
		commits = fetchGitCommits(ctx, repoPath, limit)
		if count, err := strconv.Atoi(strings.TrimSpace(mustOut(ctx, repoPath, "git", "rev-list", "--count", "HEAD"))); err == nil && count >= 0 {
			dash.TotalCommits = count
			dash.TotalKnown = true
		}
	} else if vcs == "svn" {
		dash.Branch = "trunk"
		commits = fetchSVNCommits(ctx, repoPath, limit)
		if len(commits) > 0 {
			dash.Head = commits[0].ShortHash
		}
	}

	dash.CommitsSampled = len(commits)
	if len(commits) > 30 {
		dash.Commits = commits[:30]
	} else {
		dash.Commits = commits
	}
	dash.Weekly = computeWeekly(commits)
	dash.Contributors = computeContributors(commits)
	dash.CoChanges = computeCoChanges(commits)
	dash.Risks = computeRisks(commits)
	return dash
}

func mustOut(ctx context.Context, dir, bin string, args ...string) string {
	out, _ := runCmd(ctx, dir, bin, args...)
	return out
}

func fetchGitCommits(ctx context.Context, repoPath string, limit int) []Commit {
	const sep = "<<<LL_COMMIT>>>"
	out, err := runCmd(ctx, repoPath, "git", "log",
		"-n", itoa(limit),
		"--date=iso-strict",
		"--pretty=format:"+sep+"%H|%h|%an|%ad|%s",
		"--name-only",
	)
	if err != nil {
		return nil
	}
	blocks := strings.Split(out, sep)
	commits := make([]Commit, 0, len(blocks))
	for _, b := range blocks {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		lines := strings.Split(b, "\n")
		parts := strings.SplitN(lines[0], "|", 5)
		if len(parts) < 5 {
			continue
		}
		files := make([]string, 0)
		for _, fl := range lines[1:] {
			fl = strings.TrimSpace(fl)
			if fl != "" {
				files = append(files, fl)
			}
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
			Files:     files,
		})
	}
	return commits
}

type svnLogXML struct {
	Entries []struct {
		Rev    string `xml:"revision,attr"`
		Author string `xml:"author"`
		Date   string `xml:"date"`
		Msg    string `xml:"msg"`
		Paths  []struct {
			Path string `xml:",chardata"`
		} `xml:"paths>path"`
	} `xml:"logentry"`
}

func fetchSVNCommits(ctx context.Context, repoPath string, limit int) []Commit {
	out, err := runCmd(ctx, repoPath, "svn", "log", "--xml", "-v", "-l", itoa(limit))
	if err != nil {
		return nil
	}
	var parsed svnLogXML
	if err := xml.Unmarshal([]byte(out), &parsed); err != nil {
		return nil
	}
	commits := make([]Commit, 0, len(parsed.Entries))
	for _, e := range parsed.Entries {
		files := make([]string, 0, len(e.Paths))
		for _, p := range e.Paths {
			files = append(files, strings.TrimSpace(p.Path))
		}
		msg := strings.TrimSpace(e.Msg)
		low := strings.ToLower(msg)
		commits = append(commits, Commit{
			Hash:      "r" + e.Rev,
			ShortHash: "r" + e.Rev,
			Author:    e.Author,
			Date:      e.Date,
			Message:   msg,
			IsRevert:  strings.Contains(low, "revert") || strings.Contains(msg, "回滚"),
			Files:     files,
		})
	}
	return commits
}

func GetCommitDiff(ctx context.Context, repoPath, hash string) (string, error) {
	vcs := DetectVCS(repoPath)
	var out string
	var err error
	if vcs == "git" {
		out, err = runCmd(ctx, repoPath, "git", "show", "--stat", "--patch", "--no-color", hash)
	} else if vcs == "svn" {
		rev := strings.TrimPrefix(hash, "r")
		out, err = runCmd(ctx, repoPath, "svn", "diff", "-c", rev)
	}
	if err != nil {
		return "", err
	}
	if len(out) > 12000 {
		out = out[:12000] + "\n... (truncated)"
	}
	return out, nil
}

func computeWeekly(commits []Commit) []WeekBucket {
	now := time.Now()
	buckets := make([]WeekBucket, 12)
	for i := 0; i < 12; i++ {
		buckets[i] = WeekBucket{Label: "W" + itoa(i+1)}
	}
	for _, c := range commits {
		ts, err := time.Parse(time.RFC3339, c.Date)
		if err != nil {
			continue
		}
		weeksAgo := int(now.Sub(ts).Hours() / (24 * 7))
		if weeksAgo >= 0 && weeksAgo < 12 {
			idx := 11 - weeksAgo
			buckets[idx].Count++
			if c.IsRevert {
				buckets[idx].HasRevert = true
			}
		}
	}
	return buckets
}

func computeContributors(commits []Commit) []Contributor {
	cutoff := time.Now().AddDate(0, 0, -90)
	counts := map[string]int{}
	for _, c := range commits {
		if ts, err := time.Parse(time.RFC3339, c.Date); err == nil && ts.Before(cutoff) {
			continue
		}
		counts[c.Author]++
	}
	if len(counts) == 0 {
		for _, c := range commits {
			counts[c.Author]++
		}
	}
	out := make([]Contributor, 0, len(counts))
	for a, n := range counts {
		out = append(out, Contributor{Author: a, Count: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

// computeCoChanges calculates 180-day exponential time-decay temporal coupling across files.
func computeCoChanges(commits []Commit) []CoChangePair {
	now := time.Now()
	decay := math.Log(2) / 180.0
	fileCounts := map[string]int{}
	type acc struct {
		a, b  string
		count int
		score float64
	}
	pairs := map[string]*acc{}

	for _, c := range commits {
		uniq := dedupeFiles(c.Files)
		if len(uniq) < 2 || len(uniq) > 35 {
			continue
		}
		weight := 1.0
		if ts, err := time.Parse(time.RFC3339, c.Date); err == nil {
			days := math.Max(0, now.Sub(ts).Hours()/24.0)
			weight = math.Exp(-decay * days)
		}
		for _, f := range uniq {
			fileCounts[f]++
		}
		sort.Strings(uniq)
		for i := 0; i < len(uniq); i++ {
			for j := i + 1; j < len(uniq); j++ {
				key := uniq[i] + "\x00" + uniq[j]
				st, ok := pairs[key]
				if !ok {
					st = &acc{a: uniq[i], b: uniq[j]}
					pairs[key] = st
				}
				st.count++
				st.score += weight
			}
		}
	}

	out := make([]CoChangePair, 0)
	for _, p := range pairs {
		if p.count < 2 {
			continue
		}
		denom := math.Min(float64(fileCounts[p.a]), float64(fileCounts[p.b]))
		if denom <= 0 {
			continue
		}
		conf := float64(p.count) / denom
		if conf < 0.35 {
			continue
		}
		out = append(out, CoChangePair{
			FileA:      p.a,
			FileB:      p.b,
			Count:      p.count,
			Confidence: math.Round(conf*100) / 100,
			Score:      math.Round(p.score*100) / 100,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

func computeRisks(commits []Commit) []RiskFile {
	reverts := map[string]*RiskFile{}
	churn := map[string]*RiskFile{}
	for _, c := range commits {
		for _, f := range dedupeFiles(c.Files) {
			if c.IsRevert {
				if r, ok := reverts[f]; ok {
					r.Count++
				} else {
					reverts[f] = &RiskFile{Path: f, Kind: "revert", Count: 1, LastMessage: c.Message}
				}
			}
			if ch, ok := churn[f]; ok {
				ch.Count++
			} else {
				churn[f] = &RiskFile{Path: f, Kind: "churn", Count: 1, LastMessage: c.Message}
			}
		}
	}
	out := make([]RiskFile, 0)
	for _, r := range reverts {
		out = append(out, *r)
	}
	churnList := make([]RiskFile, 0)
	for _, ch := range churn {
		if ch.Count >= 4 {
			if _, isRev := reverts[ch.Path]; !isRev {
				churnList = append(churnList, *ch)
			}
		}
	}
	sort.Slice(churnList, func(i, j int) bool { return churnList[i].Count > churnList[j].Count })
	if len(churnList) > 6 {
		churnList = churnList[:6]
	}
	out = append(out, churnList...)
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

func dedupeFiles(files []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(files))
	for _, f := range files {
		if f == "" || strings.HasSuffix(f, "lock.yaml") || strings.HasSuffix(f, "package-lock.json") || strings.HasSuffix(f, "go.sum") {
			continue
		}
		if _, ok := seen[f]; !ok {
			seen[f] = struct{}{}
			out = append(out, f)
		}
	}
	return out
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
