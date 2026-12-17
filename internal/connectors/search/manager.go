package searchconn

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BuggerWang/devgent-box/internal/netutil"
	"github.com/BuggerWang/devgent-box/internal/policy"
	"github.com/BuggerWang/devgent-box/internal/store"
)

const (
	searchPoolIdleTTL   = 5 * time.Minute
	searchMaxConc       = 6
	searchMaxBodyBytes  = 1 * 1024 * 1024 // 1MB response cap
	searchHardMaxRows   = 100
)

type TunnelDialer interface {
	DialContext(ctx context.Context, tunnelHostID, network, addr string) (net.Conn, error)
}

type TestResult struct {
	OK          bool   `json:"ok"`
	LatencyMs   int64  `json:"latency_ms"`
	Version     string `json:"version,omitempty"`
	ClusterName string `json:"cluster_name,omitempty"`
	Health      string `json:"health,omitempty"`
	IndexCount  int    `json:"index_count,omitempty"`
	Error       string `json:"error,omitempty"`
}

type IndexInfo struct {
	Name      string `json:"name"`
	Health    string `json:"health,omitempty"`
	Status    string `json:"status,omitempty"`
	DocsCount int64  `json:"docs_count"`
	SizeBytes int64  `json:"size_bytes"`
	StoreSize string `json:"store_size,omitempty"`
	Shards    string `json:"shards,omitempty"`
}

type FieldInfo struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Indexed     bool   `json:"indexed"`
	Stored      bool   `json:"stored"`
	MultiValued bool   `json:"multi_valued,omitempty"`
	Analyzer    string `json:"analyzer,omitempty"`
}

type MappingResult struct {
	Index  string      `json:"index"`
	Fields []FieldInfo `json:"fields"`
	Raw    any         `json:"raw,omitempty"`
}

type QueryParams struct {
	Index  string `json:"index"`
	Query  string `json:"query"`            // ES: JSON DSL or query_string; Solr: q= (e.g. *:* or title:foo)
	Filter string `json:"filter,omitempty"` // Solr fq=
	Fields string `json:"fields,omitempty"` // comma-separated fl / _source includes
	Sort   string `json:"sort,omitempty"`
	From   int    `json:"from,omitempty"` // offset for pagination (ES from / Solr start)
	Size   int    `json:"size,omitempty"`
}

type QueryResult struct {
	Engine       string           `json:"engine"`
	Index        string           `json:"index"`
	Total        int64            `json:"total"`
	From         int              `json:"from"`
	Size         int              `json:"size"`
	Returned     int              `json:"returned"`
	DurationMs   int64            `json:"duration_ms"`
	MaskedFields []string         `json:"masked_fields"`
	Hits         []map[string]any `json:"hits"`
}

type pooledHTTP struct {
	client   *http.Client
	id       string
	tunnelID string
	lastUsed time.Time
}

type Manager struct {
	dialer TunnelDialer
	mu     sync.Mutex
	pools  map[string]*pooledHTTP
	sems   map[string]chan struct{}
	stopCh chan struct{}
}

func NewManager(dialer TunnelDialer) *Manager {
	m := &Manager{
		dialer: dialer,
		pools:  make(map[string]*pooledHTTP),
		sems:   make(map[string]chan struct{}),
		stopCh: make(chan struct{}),
	}
	go m.reapLoop()
	return m
}

func (m *Manager) Close() {
	select {
	case <-m.stopCh:
	default:
		close(m.stopCh)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, p := range m.pools {
		p.client.CloseIdleConnections()
		delete(m.pools, k)
	}
}

func (m *Manager) Invalidate(engineID string) {
	if engineID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, p := range m.pools {
		if p.id == engineID {
			p.client.CloseIdleConnections()
			delete(m.pools, k)
		}
	}
}

func (m *Manager) InvalidateByTunnelHosts(hostIDs []string) {
	if len(hostIDs) == 0 {
		return
	}
	targets := make(map[string]bool, len(hostIDs))
	for _, id := range hostIDs {
		if id != "" {
			targets[id] = true
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, p := range m.pools {
		if targets[p.tunnelID] {
			p.client.CloseIdleConnections()
			delete(m.pools, k)
		}
	}
}

func (m *Manager) reapLoop() {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			now := time.Now()
			m.mu.Lock()
			for k, p := range m.pools {
				if now.Sub(p.lastUsed) > searchPoolIdleTTL {
					p.client.CloseIdleConnections()
					delete(m.pools, k)
				}
			}
			m.mu.Unlock()
		}
	}
}

func (m *Manager) acquireSlot(ctx context.Context, key string) (func(), error) {
	if key == "" {
		key = "ephemeral"
	}
	m.mu.Lock()
	sem, ok := m.sems[key]
	if !ok {
		sem = make(chan struct{}, searchMaxConc)
		m.sems[key] = sem
	}
	m.mu.Unlock()

	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("search engine concurrency limit reached: %w", ctx.Err())
	}
}

func (m *Manager) getClient(cfg *store.SearchEngine) (*http.Client, func()) {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%s|%t|%s|%s", cfg.ID, cfg.Endpoint, cfg.TLSSkipVerify, cfg.TunnelHostID, cfg.ProxyURL)
	sig := hex.EncodeToString(h.Sum(nil))[:16]

	if cfg.ID != "" {
		m.mu.Lock()
		if p, ok := m.pools[sig]; ok {
			p.lastUsed = time.Now()
			c := p.client
			m.mu.Unlock()
			return c, func() {}
		}
		m.mu.Unlock()
	}

	tr := &http.Transport{
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     3 * time.Minute,
		TLSHandshakeTimeout: 8 * time.Second,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: cfg.TLSSkipVerify},
	}
	if cfg.TunnelHostID != "" && m.dialer != nil {
		tunnelID := cfg.TunnelHostID
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return m.dialer.DialContext(ctx, tunnelID, network, addr)
		}
	} else if cfg.ProxyURL != "" {
		pURL := cfg.ProxyURL
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return netutil.DialViaProxy(ctx, pURL, network, addr)
		}
	} else {
		tr.DialContext = (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}

	cli := &http.Client{Transport: tr}
	if cfg.ID == "" {
		return cli, func() { cli.CloseIdleConnections() }
	}

	m.mu.Lock()
	if existing, ok := m.pools[sig]; ok {
		existing.lastUsed = time.Now()
		m.mu.Unlock()
		cli.CloseIdleConnections()
		return existing.client, func() {}
	}
	m.pools[sig] = &pooledHTTP{client: cli, id: cfg.ID, tunnelID: cfg.TunnelHostID, lastUsed: time.Now()}
	m.mu.Unlock()
	return cli, func() {}
}

func (m *Manager) doRequest(ctx context.Context, cfg *store.SearchEngine, method, rawURL string, body []byte) ([]byte, int, error) {
	timeout := time.Duration(cfg.TimeoutMs) * time.Millisecond
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 5 * time.Second
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(rctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	switch strings.ToLower(cfg.AuthType) {
	case "basic":
		cred := base64.StdEncoding.EncodeToString([]byte(cfg.Username + ":" + cfg.Secret))
		req.Header.Set("Authorization", "Basic "+cred)
	case "apikey":
		req.Header.Set("Authorization", "ApiKey "+cfg.Secret)
	case "bearer":
		req.Header.Set("Authorization", "Bearer "+cfg.Secret)
	}

	cli, release := m.getClient(cfg)
	defer release()

	resp, err := cli.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, searchMaxBodyBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(data) > searchMaxBodyBytes {
		return nil, resp.StatusCode, fmt.Errorf("response exceeded gateway safety cap (%d bytes); narrow fields or reduce size", searchMaxBodyBytes)
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 280 {
			msg = msg[:280] + "..."
		}
		return data, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return data, resp.StatusCode, nil
}

func solrBaseURL(endpoint string) string {
	base := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if strings.HasSuffix(strings.ToLower(base), "/solr") {
		return base
	}
	return base + "/solr"
}

func (m *Manager) TestConnection(ctx context.Context, cfg *store.SearchEngine) TestResult {
	start := time.Now()
	base := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if base == "" {
		return TestResult{OK: false, Error: "endpoint is empty"}
	}
	if strings.EqualFold(cfg.Kind, "solr") {
		sb := solrBaseURL(base)
		data, _, err := m.doRequest(ctx, cfg, http.MethodGet, sb+"/admin/info/system?wt=json", nil)
		if err != nil {
			// Fallback to cores status if system info is restricted
			if _, _, err2 := m.doRequest(ctx, cfg, http.MethodGet, sb+"/admin/cores?action=STATUS&wt=json", nil); err2 != nil {
				return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
			}
			indices, _ := m.ListIndices(ctx, cfg, "")
			return TestResult{OK: true, LatencyMs: time.Since(start).Milliseconds(), Version: "Apache Solr", Health: "green", IndexCount: len(indices)}
		}
		var info struct {
			Mode   string `json:"mode"`
			Lucene struct {
				SolrSpecVersion string `json:"solr-spec-version"`
			} `json:"lucene"`
		}
		_ = json.Unmarshal(data, &info)
		ver := "Apache Solr"
		if info.Lucene.SolrSpecVersion != "" {
			ver = "Solr " + info.Lucene.SolrSpecVersion
		}
		indices, _ := m.ListIndices(ctx, cfg, "")
		return TestResult{
			OK:          true,
			LatencyMs:   time.Since(start).Milliseconds(),
			Version:     ver,
			ClusterName: info.Mode,
			Health:      "green",
			IndexCount:  len(indices),
		}
	}

	// Elasticsearch / OpenSearch
	data, _, err := m.doRequest(ctx, cfg, http.MethodGet, base+"/", nil)
	if err != nil {
		return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
	}
	var root struct {
		ClusterName string `json:"cluster_name"`
		Version     struct {
			Number       string `json:"number"`
			Distribution string `json:"distribution"`
		} `json:"version"`
	}
	_ = json.Unmarshal(data, &root)
	ver := "Elasticsearch"
	if root.Version.Distribution != "" {
		ver = root.Version.Distribution
	}
	if root.Version.Number != "" {
		ver += " " + root.Version.Number
	}

	healthStr := "green"
	if hData, _, hErr := m.doRequest(ctx, cfg, http.MethodGet, base+"/_cluster/health", nil); hErr == nil {
		var h struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(hData, &h) == nil && h.Status != "" {
			healthStr = h.Status
		}
	}
	indices, _ := m.ListIndices(ctx, cfg, "")
	return TestResult{
		OK:          true,
		LatencyMs:   time.Since(start).Milliseconds(),
		Version:     ver,
		ClusterName: root.ClusterName,
		Health:      healthStr,
		IndexCount:  len(indices),
	}
}

func (m *Manager) ListIndices(ctx context.Context, cfg *store.SearchEngine, search string) ([]IndexInfo, error) {
	release, err := m.acquireSlot(ctx, cfg.ID)
	if err != nil {
		return nil, err
	}
	defer release()

	var raw []IndexInfo
	if strings.EqualFold(cfg.Kind, "solr") {
		raw, err = m.listSolrCores(ctx, cfg)
	} else {
		raw, err = m.listESIndices(ctx, cfg)
	}
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(search))
	out := make([]IndexInfo, 0, len(raw))
	for _, item := range raw {
		if len(cfg.AllowedIndices) > 0 && !policy.MatchSchemaPattern(item.Name, cfg.AllowedIndices) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(item.Name), q) {
			continue
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DocsCount != out[j].DocsCount {
			return out[i].DocsCount > out[j].DocsCount
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > 200 {
		out = out[:200]
	}
	return out, nil
}

func (m *Manager) listESIndices(ctx context.Context, cfg *store.SearchEngine) ([]IndexInfo, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	data, _, err := m.doRequest(ctx, cfg, http.MethodGet, base+"/_cat/indices?format=json&bytes=b&h=index,health,status,docs.count,store.size,pri", nil)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	out := make([]IndexInfo, 0, len(rows))
	for _, r := range rows {
		name := fmt.Sprint(r["index"])
		if name == "" || strings.HasPrefix(name, ".") {
			continue // hide internal .kibana/.security system indices
		}
		docs, _ := strconv.ParseInt(fmt.Sprint(r["docs.count"]), 10, 64)
		szBytes, _ := strconv.ParseInt(fmt.Sprint(r["store.size"]), 10, 64)
		out = append(out, IndexInfo{
			Name:      name,
			Health:    fmt.Sprint(r["health"]),
			Status:    fmt.Sprint(r["status"]),
			DocsCount: docs,
			SizeBytes: szBytes,
			StoreSize: formatBytes(szBytes),
			Shards:    fmt.Sprint(r["pri"]),
		})
	}
	return out, nil
}

func (m *Manager) listSolrCores(ctx context.Context, cfg *store.SearchEngine) ([]IndexInfo, error) {
	sb := solrBaseURL(cfg.Endpoint)
	out := make([]IndexInfo, 0)
	seen := map[string]bool{}

	if data, _, err := m.doRequest(ctx, cfg, http.MethodGet, sb+"/admin/cores?action=STATUS&wt=json", nil); err == nil {
		var resp struct {
			Status map[string]struct {
				Name  string `json:"name"`
				Index struct {
					NumDocs     int64  `json:"numDocs"`
					SizeInBytes int64  `json:"sizeInBytes"`
					Size        string `json:"size"`
				} `json:"index"`
			} `json:"status"`
		}
		if json.Unmarshal(data, &resp) == nil {
			for key, st := range resp.Status {
				name := st.Name
				if name == "" {
					name = key
				}
				seen[name] = true
				sz := st.Index.Size
				if sz == "" {
					sz = formatBytes(st.Index.SizeInBytes)
				}
				out = append(out, IndexInfo{
					Name:      name,
					Health:    "green",
					Status:    "open",
					DocsCount: st.Index.NumDocs,
					SizeBytes: st.Index.SizeInBytes,
					StoreSize: sz,
				})
			}
		}
	}

	// Also check SolrCloud collections if available
	if data, _, err := m.doRequest(ctx, cfg, http.MethodGet, sb+"/admin/collections?action=LIST&wt=json", nil); err == nil {
		var resp struct {
			Collections []string `json:"collections"`
		}
		if json.Unmarshal(data, &resp) == nil {
			for _, col := range resp.Collections {
				if !seen[col] {
					seen[col] = true
					out = append(out, IndexInfo{
						Name:   col,
						Health: "green",
						Status: "collection",
					})
				}
			}
		}
	}
	return out, nil
}

func (m *Manager) GetMapping(ctx context.Context, cfg *store.SearchEngine, index string) (MappingResult, error) {
	target := strings.TrimSpace(index)
	if target == "" {
		target = strings.TrimSpace(cfg.DefaultIndex)
	}
	if target == "" {
		return MappingResult{}, fmt.Errorf("index / core name is required")
	}
	if err := policy.ValidateSearchIndex(target, cfg.AllowedIndices); err != nil {
		return MappingResult{}, err
	}
	release, err := m.acquireSlot(ctx, cfg.ID)
	if err != nil {
		return MappingResult{}, err
	}
	defer release()

	if strings.EqualFold(cfg.Kind, "solr") {
		sb := solrBaseURL(cfg.Endpoint)
		data, _, err := m.doRequest(ctx, cfg, http.MethodGet, sb+"/"+url.PathEscape(target)+"/schema?wt=json", nil)
		if err != nil {
			return MappingResult{}, err
		}
		var resp struct {
			Schema struct {
				Fields []struct {
					Name        string `json:"name"`
					Type        string `json:"type"`
					Indexed     *bool  `json:"indexed"`
					Stored      *bool  `json:"stored"`
					MultiValued bool   `json:"multiValued"`
				} `json:"fields"`
			} `json:"schema"`
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			return MappingResult{}, err
		}
		fields := make([]FieldInfo, 0, len(resp.Schema.Fields))
		for _, f := range resp.Schema.Fields {
			idx := true
			if f.Indexed != nil {
				idx = *f.Indexed
			}
			st := true
			if f.Stored != nil {
				st = *f.Stored
			}
			fields = append(fields, FieldInfo{
				Name:        f.Name,
				Type:        f.Type,
				Indexed:     idx,
				Stored:      st,
				MultiValued: f.MultiValued,
			})
		}
		return MappingResult{Index: target, Fields: fields}, nil
	}

	// Elasticsearch _mapping
	base := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	data, _, err := m.doRequest(ctx, cfg, http.MethodGet, base+"/"+url.PathEscape(target)+"/_mapping", nil)
	if err != nil {
		return MappingResult{}, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return MappingResult{}, err
	}
	fields := make([]FieldInfo, 0)
	for _, v := range raw {
		if idxMap, ok := v.(map[string]any); ok {
			if mappings, ok := idxMap["mappings"].(map[string]any); ok {
				if props, ok := mappings["properties"].(map[string]any); ok {
					flattenESProps("", props, &fields)
				}
			}
		}
	}
	sort.Slice(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
	return MappingResult{Index: target, Fields: fields}, nil
}

func flattenESProps(prefix string, props map[string]any, out *[]FieldInfo) {
	for name, val := range props {
		full := name
		if prefix != "" {
			full = prefix + "." + name
		}
		m, ok := val.(map[string]any)
		if !ok {
			continue
		}
		if sub, ok := m["properties"].(map[string]any); ok {
			flattenESProps(full, sub, out)
			continue
		}
		tp, _ := m["type"].(string)
		if tp == "" {
			tp = "object"
		}
		analyzer, _ := m["analyzer"].(string)
		indexed := true
		if idxVal, ok := m["index"].(bool); ok {
			indexed = idxVal
		}
		*out = append(*out, FieldInfo{
			Name:     full,
			Type:     tp,
			Indexed:  indexed,
			Stored:   true,
			Analyzer: analyzer,
		})
	}
}

func (m *Manager) Query(ctx context.Context, cfg *store.SearchEngine, params QueryParams) (QueryResult, error) {
	start := time.Now()
	target := strings.TrimSpace(params.Index)
	if target == "" {
		target = strings.TrimSpace(cfg.DefaultIndex)
	}
	if target == "" {
		return QueryResult{}, fmt.Errorf("index / core name is required")
	}
	if err := policy.ValidateSearchIndex(target, cfg.AllowedIndices); err != nil {
		return QueryResult{}, err
	}

	limit := params.Size
	if limit <= 0 {
		limit = cfg.MaxRows
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > searchHardMaxRows {
		limit = searchHardMaxRows
	}
	from := params.From
	if from < 0 {
		from = 0
	}
	// Guard against deep-pagination OOM on ES/Solr (max window 10,000)
	if from+limit > 10000 {
		return QueryResult{}, fmt.Errorf("pagination window exceeds safety cap (from+size <= 10000); add filter conditions to narrow results")
	}
	params.From = from

	release, err := m.acquireSlot(ctx, cfg.ID)
	if err != nil {
		return QueryResult{}, err
	}
	defer release()

	if strings.EqualFold(cfg.Kind, "solr") {
		return m.querySolr(ctx, cfg, target, params, limit, start)
	}
	return m.queryES(ctx, cfg, target, params, limit, start)
}

func (m *Manager) queryES(ctx context.Context, cfg *store.SearchEngine, index string, params QueryParams, limit int, start time.Time) (QueryResult, error) {
	rawQ := strings.TrimSpace(params.Query)
	if err := policy.ValidateESQueryDSL(rawQ); err != nil {
		return QueryResult{}, err
	}
	payload := map[string]any{}
	if rawQ == "" || rawQ == "*" {
		payload["query"] = map[string]any{"match_all": map[string]any{}}
	} else if strings.HasPrefix(rawQ, "{") {
		if err := json.Unmarshal([]byte(rawQ), &payload); err != nil {
			return QueryResult{}, fmt.Errorf("invalid Elasticsearch JSON DSL: %w", err)
		}
	} else {
		payload["query"] = map[string]any{"query_string": map[string]any{"query": rawQ}}
	}
	// Hard-enforce size cap and pagination offset on payload
	if existingSize, ok := payload["size"].(float64); !ok || int(existingSize) > limit || int(existingSize) <= 0 {
		payload["size"] = limit
	}
	if params.From > 0 {
		payload["from"] = params.From
	} else if _, hasFrom := payload["from"]; !hasFrom {
		payload["from"] = 0
	}
	if params.Fields != "" {
		parts := splitCSV(params.Fields)
		if len(parts) > 0 {
			payload["_source"] = parts
		}
	}
	body, _ := json.Marshal(payload)

	base := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	data, _, err := m.doRequest(ctx, cfg, http.MethodPost, base+"/"+url.PathEscape(index)+"/_search", body)
	if err != nil {
		return QueryResult{}, err
	}

	var resp struct {
		Hits struct {
			Total any `json:"total"`
			Hits  []struct {
				ID     string         `json:"_id"`
				Index  string         `json:"_index"`
				Score  any            `json:"_score"`
				Source map[string]any `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return QueryResult{}, err
	}
	var total int64
	switch t := resp.Hits.Total.(type) {
	case float64:
		total = int64(t)
	case map[string]any:
		if v, ok := t["value"].(float64); ok {
			total = int64(v)
		}
	}

	maskedSet := map[string]bool{}
	hits := make([]map[string]any, 0, len(resp.Hits.Hits))
	for _, h := range resp.Hits.Hits {
		doc := map[string]any{"_id": h.ID, "_index": h.Index}
		if h.Score != nil {
			doc["_score"] = h.Score
		}
		for k, v := range h.Source {
			doc[k] = maskAny(k, v, cfg.MaskedFields, maskedSet)
		}
		hits = append(hits, doc)
	}
	return QueryResult{
		Engine:       cfg.Alias,
		Index:        index,
		Total:        total,
		From:         params.From,
		Size:         limit,
		Returned:     len(hits),
		DurationMs:   time.Since(start).Milliseconds(),
		MaskedFields: sortedKeys(maskedSet),
		Hits:         hits,
	}, nil
}

func (m *Manager) querySolr(ctx context.Context, cfg *store.SearchEngine, core string, params QueryParams, limit int, start time.Time) (QueryResult, error) {
	q := strings.TrimSpace(params.Query)
	if q == "" {
		q = "*:*"
	}
	vals := url.Values{}
	vals.Set("q", q)
	vals.Set("start", strconv.Itoa(params.From))
	vals.Set("rows", strconv.Itoa(limit))
	vals.Set("wt", "json")
	if strings.TrimSpace(params.Filter) != "" {
		vals.Set("fq", strings.TrimSpace(params.Filter))
	}
	if strings.TrimSpace(params.Fields) != "" {
		vals.Set("fl", strings.TrimSpace(params.Fields))
	}
	if strings.TrimSpace(params.Sort) != "" {
		vals.Set("sort", strings.TrimSpace(params.Sort))
	}

	sb := solrBaseURL(cfg.Endpoint)
	reqURL := sb + "/" + url.PathEscape(core) + "/select?" + vals.Encode()
	data, _, err := m.doRequest(ctx, cfg, http.MethodGet, reqURL, nil)
	if err != nil {
		return QueryResult{}, err
	}

	var resp struct {
		Response struct {
			NumFound int64            `json:"numFound"`
			Docs     []map[string]any `json:"docs"`
		} `json:"response"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return QueryResult{}, err
	}

	maskedSet := map[string]bool{}
	hits := make([]map[string]any, 0, len(resp.Response.Docs))
	for _, doc := range resp.Response.Docs {
		clean := make(map[string]any, len(doc))
		for k, v := range doc {
			clean[k] = maskAny(k, v, cfg.MaskedFields, maskedSet)
		}
		hits = append(hits, clean)
	}
	return QueryResult{
		Engine:       cfg.Alias,
		Index:        core,
		Total:        resp.Response.NumFound,
		From:         params.From,
		Size:         limit,
		Returned:     len(hits),
		DurationMs:   time.Since(start).Milliseconds(),
		MaskedFields: sortedKeys(maskedSet),
		Hits:         hits,
	}, nil
}

func maskAny(key string, val any, custom []string, hitSet map[string]bool) any {
	if isMaskedField(key, custom) {
		hitSet[key] = true
		return "••••"
	}
	switch x := val.(type) {
	case string:
		if len(x) >= 12 {
			if red, n := policy.RedactSecrets(x); n > 0 {
				hitSet[key] = true
				return red
			}
		}
		if len(x) > 4000 {
			return x[:4000] + "..."
		}
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = maskAny(k, v, custom, hitSet)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = maskAny(key, v, custom, hitSet)
		}
		return out
	default:
		return val
	}
}

func isMaskedField(key string, custom []string) bool {
	if policy.IsDefaultSensitiveColumn(key) {
		return true
	}
	lk := strings.ToLower(strings.TrimSpace(key))
	for _, c := range custom {
		if strings.ToLower(strings.TrimSpace(c)) == lk {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func formatBytes(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}
