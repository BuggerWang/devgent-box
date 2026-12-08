package searchconn

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/store"
)

func TestElasticsearchReadOnlyAndMasking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cluster_name": "test-es",
				"version":      map[string]any{"number": "8.14.0"},
			})
		case r.URL.Path == "/_cluster/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "green"})
		case r.URL.Path == "/_cat/indices":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"index": "books_idx", "health": "green", "status": "open", "docs.count": "120", "store.size": "20480", "pri": "1"},
				{"index": ".kibana", "health": "green", "status": "open", "docs.count": "5", "store.size": "1024", "pri": "1"},
			})
		case r.URL.Path == "/books_idx/_mapping":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"books_idx": map[string]any{
					"mappings": map[string]any{
						"properties": map[string]any{
							"title": map[string]any{"type": "text", "analyzer": "ik_max_word"},
							"phone": map[string]any{"type": "keyword"},
						},
					},
				},
			})
		case r.URL.Path == "/books_idx/_search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": map[string]any{
					"total": map[string]any{"value": 1},
					"hits": []map[string]any{
						{
							"_id":    "1",
							"_index": "books_idx",
							"_source": map[string]any{
								"title":    "Go Systems",
								"phone":    "13800138000",
								"password": "secret-password",
							},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(nil)
	defer mgr.Close()

	cfg := &store.SearchEngine{
		ID:             "es-1",
		Alias:          "main-es",
		Kind:           "elasticsearch",
		Endpoint:       srv.URL,
		DefaultIndex:   "books_idx",
		AllowedIndices: []string{"books_*"},
		MaskedFields:   []string{"phone"},
		TimeoutMs:      3000,
		MaxRows:        20,
	}

	tr := mgr.TestConnection(context.Background(), cfg)
	if !tr.OK || tr.IndexCount != 1 {
		t.Fatalf("unexpected test result: %+v", tr)
	}

	mp, err := mgr.GetMapping(context.Background(), cfg, "books_idx")
	if err != nil || len(mp.Fields) != 2 {
		t.Fatalf("unexpected mapping: %+v err=%v", mp, err)
	}

	// Script DSL must be blocked
	if _, err := mgr.Query(context.Background(), cfg, QueryParams{Index: "books_idx", Query: `{"script_fields":{"x":{"script":"1+1"}}}`}); err == nil {
		t.Fatal("expected script_fields to be blocked")
	}

	qr, err := mgr.Query(context.Background(), cfg, QueryParams{Index: "books_idx", Query: "Go"})
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if qr.Hits[0]["phone"] != "••••" || qr.Hits[0]["password"] != "••••" {
		t.Fatalf("expected phone & password masked, got %+v", qr.Hits[0])
	}
}

func TestSolrReadOnlyAndMasking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/solr/admin/info/system":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mode":   "std",
				"lucene": map[string]any{"solr-spec-version": "9.6.1"},
			})
		case "/solr/admin/cores":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{
					"articles": map[string]any{
						"name":  "articles",
						"index": map[string]any{"numDocs": 42, "sizeInBytes": 8192},
					},
				},
			})
		case "/solr/articles/schema":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"schema": map[string]any{
					"fields": []map[string]any{
						{"name": "id", "type": "string"},
						{"name": "title_cn", "type": "text_ik"},
					},
				},
			})
		case "/solr/articles/select":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"response": map[string]any{
					"numFound": 1,
					"docs": []map[string]any{
						{"id": "a1", "title_cn": "检索测试", "api_secret": "topsecret"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(nil)
	defer mgr.Close()

	cfg := &store.SearchEngine{
		ID:           "solr-1",
		Alias:        "edu-solr",
		Kind:         "solr",
		Endpoint:     srv.URL,
		DefaultIndex: "articles",
		TimeoutMs:    3000,
		MaxRows:      20,
	}

	tr := mgr.TestConnection(context.Background(), cfg)
	if !tr.OK || tr.Version != "Solr 9.6.1" || tr.IndexCount != 1 {
		t.Fatalf("unexpected solr test result: %+v", tr)
	}
	qr, err := mgr.Query(context.Background(), cfg, QueryParams{Query: "title_cn:检索"})
	if err != nil {
		t.Fatalf("solr query failed: %v", err)
	}
	if qr.Total != 1 || qr.Hits[0]["api_secret"] != "••••" {
		t.Fatalf("expected api_secret masked by default sensitive policy, got %+v", qr.Hits[0])
	}
}
