package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type CalendarHeatCell struct {
	Date        string `json:"date"`    // YYYY-MM-DD (local)
	Weekday     int    `json:"weekday"` // 0=Mon .. 6=Sun
	Calls       int    `json:"calls"`
	Tokens      int    `json:"tokens"`
	SavedTokens int    `json:"saved_tokens"`
	Errors      int    `json:"errors"`
	AvgLatency  int64  `json:"avg_latency_ms"`
}

type MatrixCell struct {
	Calls      int   `json:"calls"`
	Tokens     int   `json:"tokens"`
	AvgLatency int64 `json:"avg_latency_ms"`
	Errors     int   `json:"errors"`
}

type MatrixRow struct {
	Key         string       `json:"key"`
	Label       string       `json:"label"`
	Source      string       `json:"source,omitempty"`       // builtin | upstream | custom | agent
	SourceLabel string       `json:"source_label,omitempty"` // e.g. "内置 · 代码图谱"
	TotalCalls  int          `json:"total_calls"`
	TotalTokens int          `json:"total_tokens"`
	Cells       []MatrixCell `json:"cells"`
}

type HeatmapMatrix struct {
	Columns []string    `json:"columns"`
	Rows    []MatrixRow `json:"rows"`
}

type ToolBillingRow struct {
	ToolName      string  `json:"tool_name"`
	Source        string  `json:"source"` // builtin | upstream | custom
	SourceLabel   string  `json:"source_label"`
	Category      string  `json:"category"` // code | data | search | server | core | ext
	Calls         int     `json:"calls"`
	AllowCalls    int     `json:"allow_calls"`
	DenyCalls     int     `json:"deny_calls"`
	ErrorCalls    int     `json:"error_calls"`
	ErrorRate     float64 `json:"error_rate"` // 0..100
	Tokens        int     `json:"tokens"`
	AvgTokens     int     `json:"avg_tokens"`
	SavedTokens   int     `json:"saved_tokens"`
	TokenSharePct float64 `json:"token_share_pct"`
	Bytes         int     `json:"bytes"`
	AvgLatencyMs  int64   `json:"avg_latency_ms"`
	P95LatencyMs  int64   `json:"p95_latency_ms"`
}

type SourceUsageStat struct {
	Source      string  `json:"source"` // builtin | upstream | custom
	Label       string  `json:"label"`
	Calls       int     `json:"calls"`
	Tokens      int     `json:"tokens"`
	SavedTokens int     `json:"saved_tokens"`
	SharePct    float64 `json:"share_pct"`
	AvgLatency  int64   `json:"avg_latency_ms"`
	ToolCount   int     `json:"tool_count"`
}

type ObservabilityInsight struct {
	Level  string `json:"level"` // info | warn | tip
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Tool   string `json:"tool,omitempty"`
}

type ObservabilitySummary struct {
	TotalCalls       int     `json:"total_calls"`
	AllowCalls       int     `json:"allow_calls"`
	DenyCalls        int     `json:"deny_calls"`
	ErrorCalls       int     `json:"error_calls"`
	AllowRate        float64 `json:"allow_rate"`
	TotalTokens      int     `json:"total_tokens"`
	TotalSavedTokens int     `json:"total_saved_tokens"`
	AvgLatencyMs     int64   `json:"avg_latency_ms"`
	P95LatencyMs     int64   `json:"p95_latency_ms"`
	UniqueTools      int     `json:"unique_tools"`
	UniqueAgents     int     `json:"unique_agents"`
}

type ToolObservabilityReport struct {
	Range       string                 `json:"range"`
	Summary     ObservabilitySummary   `json:"summary"`
	Calendar84d []CalendarHeatCell     `json:"calendar_84d"`
	MatrixTime  HeatmapMatrix          `json:"matrix_time"`
	MatrixAgent HeatmapMatrix          `json:"matrix_agent"`
	Tools       []ToolBillingRow       `json:"tools"`
	Sources     []SourceUsageStat      `json:"sources"`
	Insights    []ObservabilityInsight `json:"insights"`
}

// ListAuditsFiltered retrieves recent audit logs with optional filters for tool drill-down,
// agent client filter, and local date (YYYY-MM-DD) filter.
func (s *Store) ListAuditsFiltered(workspaceID, toolName, clientName, dateYYYYMMDD string, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if workspaceID == "global" {
		workspaceID = ""
	}
	toolName = strings.TrimSpace(toolName)
	clientName = strings.TrimSpace(clientName)
	dateYYYYMMDD = strings.TrimSpace(dateYYYYMMDD)

	// Fast path when no extra drill-down filters are set
	if toolName == "" && clientName == "" && dateYYYYMMDD == "" {
		return s.ListAudits(workspaceID, limit)
	}

	conds := []string{"1=1"}
	var args []any
	if workspaceID != "" {
		conds = append(conds, "workspace_id = ?")
		args = append(args, workspaceID)
	}
	if toolName != "" {
		conds = append(conds, "tool_name = ?")
		args = append(args, toolName)
	}
	if clientName != "" {
		conds = append(conds, "(client_name = ? OR (client_name = '' AND token_name = ?))")
		args = append(args, clientName, clientName)
	}
	// For local date filter, narrow SQL window to ±1 day in UTC then filter exact local date in Go
	if dateYYYYMMDD != "" {
		if d, err := time.ParseInLocation("2006-01-02", dateYYYYMMDD, time.Local); err == nil {
			startUTC := d.UTC().Format(time.RFC3339)
			endUTC := d.AddDate(0, 0, 1).UTC().Format(time.RFC3339)
			conds = append(conds, "ts >= ? AND ts < ?")
			args = append(args, startUTC, endUTC)
		}
	}

	query := `SELECT id, ts, token_name, client_name, client_version, workspace_id, tool_name, target, status, latency_ms, response_bytes, est_tokens, saved_tokens, privacy_summary, decision_json, args_preview, response_preview
		FROM audit_logs WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.rDB().Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AuditLog, 0)
	for rows.Next() {
		var a AuditLog
		var decJSON string
		if err := rows.Scan(&a.ID, &a.Timestamp, &a.TokenName, &a.ClientName, &a.ClientVersion, &a.WorkspaceID, &a.ToolName, &a.Target, &a.Status, &a.LatencyMs, &a.ResponseBytes, &a.EstTokens, &a.SavedTokens, &a.PrivacySummary, &decJSON, &a.ArgsPreview, &a.ResponsePreview); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(decJSON), &a.DecisionSteps)
		if a.DecisionSteps == nil {
			a.DecisionSteps = []string{}
		}
		out = append(out, a)
	}
	return out, nil
}

func classifyToolSource(toolName string, customNames map[string]bool) (source, sourceLabel, category string) {
	if strings.HasPrefix(toolName, "ext_") && strings.Contains(toolName, "__") {
		rest := strings.TrimPrefix(toolName, "ext_")
		alias := rest[:strings.Index(rest, "__")]
		return "upstream", "外部 MCP · " + alias, "ext"
	}
	if customNames[toolName] || strings.HasPrefix(toolName, "custom_") {
		return "custom", "自定义工具", "ext"
	}
	switch {
	case strings.HasPrefix(toolName, "code_") || strings.HasPrefix(toolName, "repo_"):
		return "builtin", "内置 · 代码图谱与 Git", "code"
	case strings.HasPrefix(toolName, "db_") || strings.HasPrefix(toolName, "redis_"):
		return "builtin", "内置 · 数据库与 Redis", "data"
	case strings.HasPrefix(toolName, "search_"):
		return "builtin", "内置 · ES / Solr 检索", "search"
	case strings.HasPrefix(toolName, "ssh_") || strings.HasPrefix(toolName, "docker_") || toolName == "project_service_logs":
		return "builtin", "内置 · 服务器与运维", "server"
	case strings.HasPrefix(toolName, "env_"):
		return "builtin", "内置 · 环境变量", "core"
	case strings.HasPrefix(toolName, "ext_"):
		return "upstream", "外部 MCP 路由", "ext"
	default:
		return "builtin", "内置 · 项目与规划", "core"
	}
}

func calcP95(latencies []int64) int64 {
	if len(latencies) == 0 {
		return 0
	}
	cp := make([]int64, len(latencies))
	copy(cp, latencies)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(math.Ceil(float64(len(cp))*0.95)) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

// GetToolObservability computes full multi-dimensional MCP gateway telemetry:
// 84-day calendar heatmap, Tool×Time matrix, Agent×Tool matrix, sortable tool billing table,
// source breakdown, and automatic optimization insights.
func (s *Store) GetToolObservability(workspaceID, rangeKey string) (ToolObservabilityReport, error) {
	nowLocal := time.Now().Local()
	todayStartLocal := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, time.Local)

	// Calendar always spans 12 complete weeks ending on today's week (up to 84 days aligned Mon..Sun)
	// Offset weekday so Monday=0 .. Sunday=6
	wdToday := (int(todayStartLocal.Weekday()) + 6) % 7
	calDays := 11*7 + wdToday + 1
	calStartLocal := todayStartLocal.AddDate(0, 0, -(calDays - 1))

	// Range window for matrices, billing table, summary, and insights
	var rangeStartLocal time.Time
	var colLabels []string
	var colKeyFn func(t time.Time) string

	switch rangeKey {
	case "7d":
		rangeStartLocal = todayStartLocal.AddDate(0, 0, -6)
		colLabels = make([]string, 7)
		for i := 0; i < 7; i++ {
			colLabels[i] = rangeStartLocal.AddDate(0, 0, i).Format("01-02")
		}
		colKeyFn = func(t time.Time) string { return t.Format("01-02") }
	case "30d":
		rangeStartLocal = todayStartLocal.AddDate(0, 0, -29)
		// Group 30 days into 15 clean 2-day columns so matrix stays readable on desktop
		colLabels = make([]string, 15)
		for i := 0; i < 15; i++ {
			colLabels[i] = rangeStartLocal.AddDate(0, 0, i*2).Format("01-02")
		}
		colKeyFn = func(t time.Time) string {
			dayDiff := int(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local).Sub(rangeStartLocal).Hours() / 24)
			if dayDiff < 0 {
				return ""
			}
			idx := dayDiff / 2
			if idx >= len(colLabels) {
				idx = len(colLabels) - 1
			}
			return colLabels[idx]
		}
	case "90d":
		rangeStartLocal = calStartLocal
		// 12 weekly columns
		numWeeks := (calDays + 6) / 7
		colLabels = make([]string, numWeeks)
		for i := 0; i < numWeeks; i++ {
			colLabels[i] = calStartLocal.AddDate(0, 0, i*7).Format("01-02")
		}
		colKeyFn = func(t time.Time) string {
			dayDiff := int(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local).Sub(calStartLocal).Hours() / 24)
			if dayDiff < 0 {
				return ""
			}
			idx := dayDiff / 7
			if idx >= len(colLabels) {
				idx = len(colLabels) - 1
			}
			return colLabels[idx]
		}
	default:
		rangeKey = "24h"
		rangeStartLocal = nowLocal.Truncate(time.Hour).Add(-23 * time.Hour)
		colLabels = make([]string, 24)
		for i := 0; i < 24; i++ {
			colLabels[i] = rangeStartLocal.Add(time.Duration(i) * time.Hour).Format("15")
		}
		colKeyFn = func(t time.Time) string { return t.Format("15") }
	}

	colIndex := make(map[string]int, len(colLabels))
	for i, lbl := range colLabels {
		colIndex[lbl] = i
	}

	// Read custom tool names & upstream MCP configs BEFORE opening rows cursor (MaxOpenConns=1)
	customNames := map[string]bool{}
	if cts, err := s.ListCustomTools(); err == nil {
		for _, ct := range cts {
			customNames[ct.Name] = true
		}
	}
	upstreams, _ := s.ListUpstreamMCPs()

	// Build empty calendar cells
	calCells := make([]CalendarHeatCell, calDays)
	calIdx := make(map[string]int, calDays)
	calLatSum := make([]int64, calDays)
	for i := 0; i < calDays; i++ {
		d := calStartLocal.AddDate(0, 0, i)
		key := d.Format("2006-01-02")
		calCells[i] = CalendarHeatCell{
			Date:    key,
			Weekday: (int(d.Weekday()) + 6) % 7,
		}
		calIdx[key] = i
	}

	// Query earliest of (calStartLocal, rangeStartLocal)
	fetchStart := calStartLocal
	if rangeStartLocal.Before(fetchStart) {
		fetchStart = rangeStartLocal
	}

	rows, err := s.rDB().Query(`
		SELECT ts, token_name, client_name, tool_name, status, latency_ms, response_bytes, est_tokens, saved_tokens
		FROM audit_logs
		WHERE (? = '' OR workspace_id = ?) AND ts >= ?
		ORDER BY id ASC
	`, workspaceID, workspaceID, fetchStart.UTC().Format(time.RFC3339))
	if err != nil {
		return ToolObservabilityReport{}, err
	}
	defer rows.Close()

	type toolAgg struct {
		source      string
		sourceLabel string
		category    string
		calls       int
		allow       int
		deny        int
		errCnt      int
		tokens      int
		saved       int
		bytes       int
		latSum      int64
		latencies   []int64
		timeCells   []MatrixCell
		timeLatSum  []int64
	}
	type agentAgg struct {
		calls  int
		tokens int
		byTool map[string]*MatrixCell
		latSum map[string]int64
	}
	type srcAgg struct {
		source string
		label  string
		calls  int
		tokens int
		saved  int
		latSum int64
		tools  map[string]bool
	}

	toolMap := map[string]*toolAgg{}
	agentMap := map[string]*agentAgg{}
	sourceMap := map[string]*srcAgg{}
	upstreamCalled := map[string]int{}

	var summary ObservabilitySummary
	var allLatencies []int64
	var totalLatSum int64

	for rows.Next() {
		var tsStr, tokName, cliName, toolName, status string
		var lat int64
		var respBytes, estTok, savedTok int
		if err := rows.Scan(&tsStr, &tokName, &cliName, &toolName, &status, &lat, &respBytes, &estTok, &savedTok); err != nil {
			continue
		}
		tParsed, err := time.Parse(time.RFC3339, tsStr)
		if err != nil {
			continue
		}
		tLocal := tParsed.Local()

		// 1. Update 84-day Calendar Heatmap
		dKey := tLocal.Format("2006-01-02")
		if ci, ok := calIdx[dKey]; ok {
			calCells[ci].Calls++
			calCells[ci].Tokens += estTok
			calCells[ci].SavedTokens += savedTok
			if status != "allow" {
				calCells[ci].Errors++
			}
			calLatSum[ci] += lat
		}

		// 2. Skip rows outside active range for range-scoped charts & tables
		if tLocal.Before(rangeStartLocal) {
			continue
		}

		summary.TotalCalls++
		summary.TotalTokens += estTok
		summary.TotalSavedTokens += savedTok
		totalLatSum += lat
		allLatencies = append(allLatencies, lat)
		switch status {
		case "allow":
			summary.AllowCalls++
		case "deny":
			summary.DenyCalls++
		default:
			summary.ErrorCalls++
		}

		src, srcLabel, cat := classifyToolSource(toolName, customNames)
		if src == "upstream" && strings.HasPrefix(toolName, "ext_") && strings.Contains(toolName, "__") {
			rest := strings.TrimPrefix(toolName, "ext_")
			alias := rest[:strings.Index(rest, "__")]
			upstreamCalled[alias]++
		}

		ta, ok := toolMap[toolName]
		if !ok {
			ta = &toolAgg{
				source:      src,
				sourceLabel: srcLabel,
				category:    cat,
				timeCells:   make([]MatrixCell, len(colLabels)),
				timeLatSum:  make([]int64, len(colLabels)),
			}
			toolMap[toolName] = ta
		}
		ta.calls++
		ta.tokens += estTok
		ta.saved += savedTok
		ta.bytes += respBytes
		ta.latSum += lat
		ta.latencies = append(ta.latencies, lat)
		switch status {
		case "allow":
			ta.allow++
		case "deny":
			ta.deny++
		default:
			ta.errCnt++
		}

		if colKey := colKeyFn(tLocal); colKey != "" {
			if idx, ok := colIndex[colKey]; ok {
				ta.timeCells[idx].Calls++
				ta.timeCells[idx].Tokens += estTok
				if status != "allow" {
					ta.timeCells[idx].Errors++
				}
				ta.timeLatSum[idx] += lat
			}
		}

		// Agent aggregation
		agentKey := strings.TrimSpace(cliName)
		if agentKey == "" {
			agentKey = strings.TrimSpace(tokName)
		}
		if agentKey == "" {
			agentKey = "Unknown Agent"
		}
		aa, ok := agentMap[agentKey]
		if !ok {
			aa = &agentAgg{byTool: map[string]*MatrixCell{}, latSum: map[string]int64{}}
			agentMap[agentKey] = aa
		}
		aa.calls++
		aa.tokens += estTok
		cell, ok := aa.byTool[toolName]
		if !ok {
			cell = &MatrixCell{}
			aa.byTool[toolName] = cell
		}
		cell.Calls++
		cell.Tokens += estTok
		if status != "allow" {
			cell.Errors++
		}
		aa.latSum[toolName] += lat

		// Source breakdown
		sa, ok := sourceMap[srcLabel]
		if !ok {
			sa = &srcAgg{source: src, label: srcLabel, tools: map[string]bool{}}
			sourceMap[srcLabel] = sa
		}
		sa.calls++
		sa.tokens += estTok
		sa.saved += savedTok
		sa.latSum += lat
		sa.tools[toolName] = true
	}

	// Finalize calendar averages
	for i := range calCells {
		if calCells[i].Calls > 0 {
			calCells[i].AvgLatency = calLatSum[i] / int64(calCells[i].Calls)
		}
	}

	// Finalize summary
	if summary.TotalCalls > 0 {
		summary.AllowRate = math.Round((float64(summary.AllowCalls)/float64(summary.TotalCalls))*1000) / 10
		summary.AvgLatencyMs = totalLatSum / int64(summary.TotalCalls)
		summary.P95LatencyMs = calcP95(allLatencies)
	}
	summary.UniqueTools = len(toolMap)
	summary.UniqueAgents = len(agentMap)

	// Build Tool Billing Rows (default sorted by Tokens desc, then Calls desc)
	billingRows := make([]ToolBillingRow, 0, len(toolMap))
	for name, ta := range toolMap {
		avgTok := 0
		var avgLat int64
		errRate := 0.0
		if ta.calls > 0 {
			avgTok = ta.tokens / ta.calls
			avgLat = ta.latSum / int64(ta.calls)
			errRate = math.Round((float64(ta.deny+ta.errCnt)/float64(ta.calls))*1000) / 10
		}
		share := 0.0
		if summary.TotalTokens > 0 {
			share = math.Round((float64(ta.tokens)/float64(summary.TotalTokens))*1000) / 10
		}
		billingRows = append(billingRows, ToolBillingRow{
			ToolName:      name,
			Source:        ta.source,
			SourceLabel:   ta.sourceLabel,
			Category:      ta.category,
			Calls:         ta.calls,
			AllowCalls:    ta.allow,
			DenyCalls:     ta.deny,
			ErrorCalls:    ta.errCnt,
			ErrorRate:     errRate,
			Tokens:        ta.tokens,
			AvgTokens:     avgTok,
			SavedTokens:   ta.saved,
			TokenSharePct: share,
			Bytes:         ta.bytes,
			AvgLatencyMs:  avgLat,
			P95LatencyMs:  calcP95(ta.latencies),
		})
	}
	sort.Slice(billingRows, func(i, j int) bool {
		if billingRows[i].Tokens != billingRows[j].Tokens {
			return billingRows[i].Tokens > billingRows[j].Tokens
		}
		if billingRows[i].Calls != billingRows[j].Calls {
			return billingRows[i].Calls > billingRows[j].Calls
		}
		return billingRows[i].ToolName < billingRows[j].ToolName
	})

	// Build Tool × Time Matrix (Top 12 tools)
	timeMatrixRows := make([]MatrixRow, 0, 12)
	for i, br := range billingRows {
		if i >= 12 {
			break
		}
		ta := toolMap[br.ToolName]
		cells := make([]MatrixCell, len(colLabels))
		for c := range cells {
			cells[c] = ta.timeCells[c]
			if cells[c].Calls > 0 {
				cells[c].AvgLatency = ta.timeLatSum[c] / int64(cells[c].Calls)
			}
		}
		timeMatrixRows = append(timeMatrixRows, MatrixRow{
			Key:         br.ToolName,
			Label:       br.ToolName,
			Source:      br.Source,
			SourceLabel: br.SourceLabel,
			TotalCalls:  br.Calls,
			TotalTokens: br.Tokens,
			Cells:       cells,
		})
	}

	// Build Agent × Tool Matrix (Top 8 Agents × Top 10 Tools)
	topToolCols := make([]string, 0, 10)
	for i, br := range billingRows {
		if i >= 10 {
			break
		}
		topToolCols = append(topToolCols, br.ToolName)
	}
	type agentSortItem struct {
		name string
		agg  *agentAgg
	}
	agentItems := make([]agentSortItem, 0, len(agentMap))
	for k, v := range agentMap {
		agentItems = append(agentItems, agentSortItem{name: k, agg: v})
	}
	sort.Slice(agentItems, func(i, j int) bool {
		if agentItems[i].agg.tokens != agentItems[j].agg.tokens {
			return agentItems[i].agg.tokens > agentItems[j].agg.tokens
		}
		return agentItems[i].agg.calls > agentItems[j].agg.calls
	})
	agentMatrixRows := make([]MatrixRow, 0, 8)
	for i, ai := range agentItems {
		if i >= 8 {
			break
		}
		cells := make([]MatrixCell, len(topToolCols))
		for c, tName := range topToolCols {
			if mc, ok := ai.agg.byTool[tName]; ok && mc.Calls > 0 {
				cells[c] = MatrixCell{
					Calls:      mc.Calls,
					Tokens:     mc.Tokens,
					Errors:     mc.Errors,
					AvgLatency: ai.agg.latSum[tName] / int64(mc.Calls),
				}
			}
		}
		agentMatrixRows = append(agentMatrixRows, MatrixRow{
			Key:         ai.name,
			Label:       ai.name,
			Source:      "agent",
			TotalCalls:  ai.agg.calls,
			TotalTokens: ai.agg.tokens,
			Cells:       cells,
		})
	}

	// Build Source Usage Stats
	sources := make([]SourceUsageStat, 0, len(sourceMap))
	for _, sa := range sourceMap {
		var avgLat int64
		if sa.calls > 0 {
			avgLat = sa.latSum / int64(sa.calls)
		}
		share := 0.0
		if summary.TotalTokens > 0 {
			share = math.Round((float64(sa.tokens)/float64(summary.TotalTokens))*1000) / 10
		}
		sources = append(sources, SourceUsageStat{
			Source:      sa.source,
			Label:       sa.label,
			Calls:       sa.calls,
			Tokens:      sa.tokens,
			SavedTokens: sa.saved,
			SharePct:    share,
			AvgLatency:  avgLat,
			ToolCount:   len(sa.tools),
		})
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].Tokens != sources[j].Tokens {
			return sources[i].Tokens > sources[j].Tokens
		}
		return sources[i].Calls > sources[j].Calls
	})

	// Generate up to 3 concise, high-signal optimization insights
	insights := make([]ObservabilityInsight, 0, 3)
	for _, br := range billingRows {
		if len(insights) >= 2 {
			break
		}
		if br.Calls >= 2 && br.AvgTokens >= 2200 {
			insights = append(insights, ObservabilityInsight{
				Level:  "warn",
				Title:  fmt.Sprintf("%s 单次载荷偏高（均值 ~%d tok）", br.ToolName, br.AvgTokens),
				Detail: "建议提醒 Agent 加大过滤条件或优先用 result_slice 局部切片。",
				Tool:   br.ToolName,
			})
			continue
		}
		if br.Calls >= 3 && br.ErrorRate >= 25 {
			insights = append(insights, ObservabilityInsight{
				Level:  "warn",
				Title:  fmt.Sprintf("%s 异常/拦截率 %.0f%%（%d/%d）", br.ToolName, br.ErrorRate, br.DenyCalls+br.ErrorCalls, br.Calls),
				Detail: "点击该工具查看明细，检查是否缺少默认绑定或触发了只读护栏。",
				Tool:   br.ToolName,
			})
			continue
		}
		if br.Calls >= 2 && br.P95LatencyMs >= 2000 {
			insights = append(insights, ObservabilityInsight{
				Level:  "info",
				Title:  fmt.Sprintf("%s P95 响应较慢（%dms）", br.ToolName, br.P95LatencyMs),
				Detail: "建议检查目标库索引、网络延迟或外部 MCP 响应耗时。",
				Tool:   br.ToolName,
			})
		}
	}
	// Check for idle direct upstream MCPs wasting schema tokens
	for _, u := range upstreams {
		if len(insights) >= 3 {
			break
		}
		if u.Enabled && u.ExposeMode == "direct" && len(u.CachedTools) >= 4 && upstreamCalled[u.Alias] == 0 {
			insights = append(insights, ObservabilityInsight{
				Level:  "tip",
				Title:  fmt.Sprintf("外部 MCP「%s」近 %s 零调用（直出 %d 个工具）", u.Alias, rangeKey, len(u.CachedTools)),
				Detail: "可在「扩展」中切为按需懒加载（lazy）以节省常驻 Schema Token。",
			})
		}
	}

	return ToolObservabilityReport{
		Range:       rangeKey,
		Summary:     summary,
		Calendar84d: calCells,
		MatrixTime: HeatmapMatrix{
			Columns: colLabels,
			Rows:    timeMatrixRows,
		},
		MatrixAgent: HeatmapMatrix{
			Columns: topToolCols,
			Rows:    agentMatrixRows,
		},
		Tools:    billingRows,
		Sources:  sources,
		Insights: insights,
	}, nil
}

// --- SQLite Audit Storage Stats & Tiered Payload Compaction ---

type AuditStorageStats struct {
	TotalRows       int64  `json:"total_rows"`
	RowsWithPayload int64  `json:"rows_with_payload"`
	PayloadBytes    int64  `json:"payload_bytes"`
	DBBytes         int64  `json:"db_bytes"`
	OldestTS        string `json:"oldest_ts,omitempty"`
}

func (s *Store) GetAuditStorageStats() (AuditStorageStats, error) {
	var st AuditStorageStats
	var oldest sql.NullString
	var payloadBytes sql.NullInt64
	var rowsWithPayload sql.NullInt64
	err := s.rDB().QueryRow(`
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN args_preview != '' OR response_preview != '' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(LENGTH(CAST(args_preview AS BLOB)) + LENGTH(CAST(response_preview AS BLOB))), 0),
			MIN(ts)
		FROM audit_logs
	`).Scan(&st.TotalRows, &rowsWithPayload, &payloadBytes, &oldest)
	if err != nil {
		return st, err
	}
	st.RowsWithPayload = rowsWithPayload.Int64
	st.PayloadBytes = payloadBytes.Int64
	if oldest.Valid {
		st.OldestTS = oldest.String
	}
	var pageCount, pageSize int64
	_ = s.db.QueryRow(`PRAGMA page_count`).Scan(&pageCount)
	_ = s.db.QueryRow(`PRAGMA page_size`).Scan(&pageSize)
	st.DBBytes = pageCount * pageSize
	return st, nil
}

// CompactAuditPayloads clears args_preview & response_preview older than olderThanDays
// (or all rows when olderThanDays <= 0), preserving 100% of lightweight audit metadata,
// Token billing, latency, and heatmap records. Optionally runs VACUUM + WAL checkpoint
// to return freed pages to the OS filesystem.
func (s *Store) CompactAuditPayloads(olderThanDays int, runVacuum bool) (int64, int64, error) {
	before, _ := s.GetAuditStorageStats()

	var res sql.Result
	var err error
	if olderThanDays <= 0 {
		res, err = s.db.Exec(`
			UPDATE audit_logs
			SET args_preview = '', response_preview = ''
			WHERE args_preview != '' OR response_preview != ''
		`)
	} else {
		cutoff := time.Now().UTC().AddDate(0, 0, -olderThanDays).Format(time.RFC3339)
		res, err = s.db.Exec(`
			UPDATE audit_logs
			SET args_preview = '', response_preview = ''
			WHERE ts < ? AND (args_preview != '' OR response_preview != '')
		`, cutoff)
	}
	if err != nil {
		return 0, 0, err
	}
	cleared, _ := res.RowsAffected()

	if runVacuum {
		_, _ = s.db.Exec(`VACUUM`)
	} else {
		_, _ = s.db.Exec(`PRAGMA incremental_vacuum`)
	}
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)

	after, _ := s.GetAuditStorageStats()
	freed := before.PayloadBytes - after.PayloadBytes
	if freed < 0 {
		freed = 0
	}
	return cleared, freed, nil
}
