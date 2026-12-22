package mpcore

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func testWasmPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "dist", "mp_core_wasm.wasm")
}

func TestPoolWarmupAndParseMeta(t *testing.T) {
	ctx := context.Background()
	pool, err := NewPoolFromFile(ctx, testWasmPath(t), 4)
	if err != nil {
		t.Fatalf("NewPoolFromFile: %v", err)
	}
	defer pool.Close(ctx)

	words := make([]string, 0, 726)
	words = append(words, `\[DemoSub\] => `)
	for i := 1; i < 726; i++ {
		words = append(words, fmt.Sprintf(`DemoTag%04d => `, i))
	}

	tWarm := time.Now()
	if err := pool.WarmupOptions(ctx, "words-v1", MetaOptions{CustomWords: words}); err != nil {
		t.Fatalf("WarmupOptions: %v", err)
	}
	t.Logf("WarmupOptions (726 words across 4 workers): %v", time.Since(tWarm))

	items := []MetaItem{
		{Title: "[DemoSub] 凡人修仙传 第四季 第13话 [2160p][HDR][简繁内封].mkv", IsFile: true},
		{Title: "三体.Three.Body.S01E15.2024.2160p.WEB-DL.DV.HDR.DDP5.1.Atmos-DemoGrp.mkv", IsFile: true},
		{Title: "葬送的芙莉莲 01-26 Fin [1080p][简日双语].mkv", IsFile: true},
		{Title: "某科幻剧 S01-S02 全集 {[tmdbid=108545]}.mkv", IsFile: true},
	}

	// Verify hot calls across all workers hit precompiled cache quickly!
	var maxHot time.Duration
	for i := 0; i < 8; i++ {
		t0 := time.Now()
		res, err := pool.ParseMetaBatch(ctx, items)
		if err != nil {
			t.Fatalf("ParseMetaBatch iter %d: %v", i, err)
		}
		dur := time.Since(t0)
		if dur > maxHot {
			maxHot = dur
		}
		if len(res) != 4 {
			t.Fatalf("expected 4 results, got %d", len(res))
		}
		if res[0].CNName != "凡人修仙传" || res[0].BeginSeason == nil || *res[0].BeginSeason != 4 || res[0].BeginEpisode == nil || *res[0].BeginEpisode != 13 {
			t.Fatalf("unexpected res[0]: %+v", res[0])
		}
		if res[1].CNName != "三体" || res[1].Year != "2024" || res[1].ResourcePix != "2160p" {
			t.Fatalf("unexpected res[1]: %+v", res[1])
		}
		if res[2].EndEpisode == nil || *res[2].EndEpisode != 26 {
			t.Fatalf("unexpected res[2]: %+v", res[2])
		}
		if res[3].TMDBID == nil || *res[3].TMDBID != 108545 {
			t.Fatalf("unexpected res[3]: %+v", res[3])
		}
	}
	t.Logf("Max hot ParseMetaBatch latency (4 titles + 726 cached words): %v", maxHot)

	pathMeta, err := pool.ParseMetaPath(ctx, "/downloads/tv/三体 (2024)/Season 1/E08.2160p.DV.mkv")
	if err != nil {
		t.Fatalf("ParseMetaPath: %v", err)
	}
	if pathMeta.CNName != "三体" || pathMeta.BeginSeason == nil || *pathMeta.BeginSeason != 1 || pathMeta.BeginEpisode == nil || *pathMeta.BeginEpisode != 8 {
		t.Fatalf("unexpected pathMeta: %+v", pathMeta)
	}
}

func TestPoolFilterAndRSSAndConcurrency(t *testing.T) {
	ctx := context.Background()
	pool, err := NewPoolFromFile(ctx, testWasmPath(t), 4)
	if err != nil {
		t.Fatalf("NewPoolFromFile: %v", err)
	}
	defer pool.Close(ctx)

	zero := 0.0
	one := 1.0
	resp, err := pool.FilterTorrents(
		ctx,
		[]FilterGroup{{Name: "4K优先", RuleString: "4K & FREE > 4K > 1080P"}},
		map[string]RuleSpec{
			"4K":    {Includes: []string{"2160p|4K"}},
			"1080P": {Includes: []string{"1080p"}},
			"FREE":  {DownloadFactor: &zero},
		},
		[]TorrentInput{
			{SiteName: "DemoPT-A", Title: "Three.Body.S01E15.1080p.WEB-DL", Size: 2e9, Seeders: 30, DownloadVolumeFactor: &one},
			{SiteName: "DemoPT-A", Title: "Three.Body.S01E15.2160p.DV.HDR", Size: 6e9, Seeders: 80, DownloadVolumeFactor: &zero},
			{SiteName: "DemoPT-B", Title: "Three.Body.S01E15.2160p.HDR", Size: 5e9, Seeders: 50, DownloadVolumeFactor: &one},
		},
		nil,
		true,
	)
	if err != nil {
		t.Fatalf("FilterTorrents: %v", err)
	}
	if len(resp.Matches) != 3 || resp.Matches[1].Priority <= resp.Matches[2].Priority {
		t.Fatalf("unexpected filter matches: %+v", resp)
	}

	rssXML := `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Demo</title><item><title>Three.Body.S01E15.2160p</title><link>https://example.test/1</link><enclosure url="https://example.test/1.torrent" length="123456"/></item></channel></rss>`
	rssItems, err := pool.ParseRSS(ctx, rssXML, 50)
	if err != nil {
		t.Fatalf("ParseRSS: %v", err)
	}
	if len(rssItems) != 1 || rssItems[0].Size != 123456 {
		t.Fatalf("unexpected rss items: %+v", rssItems)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 25; k++ {
				if _, err := pool.ParseMetaBatch(ctx, []MetaItem{{Title: "三体 S01E15 2160p.mkv", IsFile: true}}); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent parse error: %v", err)
	}
}

func TestPoolWarmupAfterWorkerReplacement(t *testing.T) {
	ctx := context.Background()
	pool, err := NewPoolFromFile(ctx, testWasmPath(t), 2)
	if err != nil {
		t.Fatalf("NewPoolFromFile: %v", err)
	}
	defer pool.Close(ctx)

	if err := pool.WarmupOptions(ctx, "v1", MetaOptions{CustomWords: []string{`OldAlias => `}}); err != nil {
		t.Fatalf("initial WarmupOptions: %v", err)
	}

	// Poison worker[0] by closing its underlying WASM module directly, simulating a timeout/trap.
	pool.workersMu.RLock()
	orig0 := pool.workers[0]
	pool.workersMu.RUnlock()
	if err := orig0.mod.Close(ctx); err != nil {
		t.Fatalf("close worker[0]: %v", err)
	}

	// Drain/trigger calls across both workers so the poisoned worker is checked out and replaced.
	for i := 0; i < 4; i++ {
		_, _ = pool.ParseMetaBatch(ctx, []MetaItem{{Title: "三体 S01E01 2160p.mkv", IsFile: true}})
	}

	pool.workersMu.RLock()
	after0 := pool.workers[0]
	pool.workersMu.RUnlock()
	if after0 == orig0 || after0.mod.IsClosed() {
		t.Fatalf("expected pool.workers[0] to be updated to a live replacement worker")
	}

	// Subsequent WarmupOptions must succeed across all workers AND take effect on the replaced worker.
	if err := pool.WarmupOptions(ctx, "v2", MetaOptions{CustomWords: []string{`\[HotWordSwap\] => 凡人修仙传`}}); err != nil {
		t.Fatalf("WarmupOptions after replacement failed: %v", err)
	}
	for i := 0; i < 6; i++ {
		res, err := pool.ParseMetaBatch(ctx, []MetaItem{{Title: "[HotWordSwap] S01E05 2160p.mkv", IsFile: true}})
		if err != nil {
			t.Fatalf("ParseMetaBatch after warmup iter %d: %v", i, err)
		}
		if len(res) != 1 || res[0].CNName != "凡人修仙传" {
			t.Fatalf("expected replaced worker to receive hot-updated custom words, got %+v", res)
		}
	}
}
