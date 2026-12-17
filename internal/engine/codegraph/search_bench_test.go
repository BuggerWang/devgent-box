package codegraph

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"
)

func BenchmarkWorkspaceSearch(b *testing.B) {
	root := b.TempDir()
	engine, db, err := OpenStandalone(filepath.Join(b.TempDir(), "index.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	for i := 0; i <= maxIndexedFiles; i++ {
		name := fmt.Sprintf("source%04d.go", i)
		body := fmt.Sprintf("package sample\nfunc Unique%04d() {}\n", i)
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			b.Fatal(err)
		}
	}
	ov, err := engine.IndexWorkspace(context.Background(), "ws", root, false)
	if err != nil || ov.IndexedFiles != maxIndexedFiles || !ov.LimitReached || !ov.Truncated {
		b.Fatalf("files=%d err=%v", ov.IndexedFiles, err)
	}
	b.Run("overview", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := engine.GetOverview("ws"); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("refresh", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if err := engine.EnsureIndex(context.Background(), "ws", root, true); err != nil {
				b.Fatal(err)
			}
		}
	})
	for _, workers := range []int{1, 8, 0} {
		name := fmt.Sprintf("workers%d", workers)
		duringWrite := workers == 0
		if duringWrite {
			name = "duringWrite"
			workers = 1
		}

		b.Run(name, func(b *testing.B) {
			if duringWrite {
				tx, err := db.Begin()
				if err != nil {
					b.Fatal(err)
				}
				defer tx.Rollback()
				if _, err := tx.Exec("UPDATE cg_files SET rank=0 WHERE workspace_id='ws'"); err != nil {
					b.Fatal(err)
				}
			}
			latencies := make([]time.Duration, b.N)
			var wg sync.WaitGroup
			b.ResetTimer()
			for worker := 0; worker < workers; worker++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := worker; i < b.N; i += workers {
						start := time.Now()

						if !duringWrite {
							if err := engine.EnsureIndex(context.Background(), "ws", root, false); err != nil {
								b.Error(err)
								return
							}
						}
						res, err := engine.Search("ws", "Unique4999", "", "", 10)
						latencies[i] = time.Since(start)
						if err != nil || len(res.Hits) != 1 || res.Hits[0].Symbol != "Unique4999" {
							b.Errorf("hits=%v err=%v", res.Hits, err)
							return
						}
					}
				}()
			}
			wg.Wait()
			b.StopTimer()
			sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
			b.ReportMetric(float64(latencies[(95*b.N-1)/100].Microseconds())/1000, "ms/p95")
		})
	}
}
