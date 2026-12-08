package project

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type AIAnalysisResult struct {
	Summary      string `json:"summary"`
	Architecture string `json:"architecture"`
	Services     []struct {
		Name    string `json:"name"`
		Command string `json:"command"`
		WorkDir string `json:"work_dir"`
		Port    int    `json:"port"`
		Note    string `json:"note"`
	} `json:"services"`
	Runbooks []struct {
		Title    string `json:"title"`
		Category string `json:"category"`
		Content  string `json:"content"`
	} `json:"runbooks"`
}

// BuildSafeRepoDigest gathers non-secret structural manifests & README excerpt (max ~10KB)
// so an OpenAI-compatible model (e.g. local Magpie) can infer accurate launch commands & architecture.
func BuildSafeRepoDigest(rootPath string) string {
	var b strings.Builder
	prof := Discover(rootPath)
	b.WriteString("Static Profile Summary: " + prof.Summary + "\n")
	b.WriteString("Key Files: " + strings.Join(prof.KeyFiles, ", ") + "\n")

	if entries, err := os.ReadDir(rootPath); err == nil {
		var names []string
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") || isIgnoredDir(e.Name()) {
				continue
			}
			label := e.Name()
			if e.IsDir() {
				label += "/"
			}
			names = append(names, label)
		}
		b.WriteString("Top-level entries: " + strings.Join(names, ", ") + "\n\n")
	}

	readExcerpt := func(rel string, maxChars int) {
		p := filepath.Join(rootPath, rel)
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) == 0 {
			return
		}
		txt := string(raw)
		if len(txt) > maxChars {
			txt = txt[:maxChars] + "\n...(truncated)"
		}
		b.WriteString("=== " + rel + " ===\n" + txt + "\n\n")
	}

	// Never read .env or secret files — strictly safe build/doc files only
	for _, rel := range []string{
		"README.md", "README_CN.md", "pyproject.toml", "package.json", "ui/package.json",
		"web/package.json", "frontend/package.json", "go.mod", "Makefile", "main.py",
		"docker-compose.yml", "docker-compose.yaml",
	} {
		readExcerpt(rel, 2200)
		if b.Len() > 11000 {
			break
		}
	}
	return b.String()
}

// AnalyzeWithOpenAI calls an optional OpenAI-compatible /chat/completions endpoint
// (for example local Magpie at http://127.0.0.1:3425/v1) to produce structured project insights.
func AnalyzeWithOpenAI(ctx context.Context, baseURL, apiKey, model, rootPath string) (AIAnalysisResult, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return AIAnalysisResult{}, errors.New("未配置 AI 接口地址（可指向本机 Magpie 如 http://127.0.0.1:3425/v1）")
	}
	if strings.TrimSpace(model) == "" {
		model = "gpt-4o-mini"
	}

	digest := BuildSafeRepoDigest(rootPath)
	sysPrompt := `You are a senior software architect analyzing a local repository for Devgent Box.
Respond ONLY with a valid JSON object (no markdown fences) matching:
{
  "summary": "一句简洁中文概括项目定位与技术栈",
  "architecture": "2-4 句中文说明核心目录分层、模块依赖与运行机制",
  "services": [
    {"name": "backend", "command": "exact local dev command", "work_dir": "", "port": 8080, "note": "用途"}
  ],
  "runbooks": [
    {"title": "本地启动与调试", "category": "build", "content": "简洁可执行的步骤或注意事项"}
  ]
}
Keep services to 1-3 realistic dev launch commands and runbooks to 1-2 high-signal entries.`

	reqBody := map[string]any{
		"model":       model,
		"temperature": 0.1,
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": "Analyze this repository:\n\n" + digest},
		},
	}
	rawReq, _ := json.Marshal(reqBody)

	endpoint := base
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	rctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(rctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return AIAnalysisResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}

	cli := &http.Client{Timeout: 45 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return AIAnalysisResult{}, fmt.Errorf("request AI endpoint: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return AIAnalysisResult{}, err
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 260 {
			msg = msg[:260] + "..."
		}
		return AIAnalysisResult{}, fmt.Errorf("AI endpoint HTTP %d: %s", resp.StatusCode, msg)
	}

	var chatResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &chatResp); err != nil {
		return AIAnalysisResult{}, fmt.Errorf("decode AI response: %w", err)
	}
	if len(chatResp.Choices) == 0 {
		return AIAnalysisResult{}, errors.New("AI returned empty choices")
	}

	content := strings.TrimSpace(chatResp.Choices[0].Message.Content)
	// Strip optional ```json fences
	if idx := strings.Index(content, "{"); idx >= 0 {
		if end := strings.LastIndex(content, "}"); end > idx {
			content = content[idx : end+1]
		}
	}

	var out AIAnalysisResult
	if err := json.Unmarshal([]byte(content), &out); err != nil {
		return AIAnalysisResult{}, fmt.Errorf("parse AI JSON output: %w", err)
	}
	return out, nil
}
