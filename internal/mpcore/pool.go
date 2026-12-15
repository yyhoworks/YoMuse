package mpcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const defaultCallTimeout = 3 * time.Second

type worker struct {
	mu      sync.Mutex
	mod     api.Module
	alloc   api.Function
	dealloc api.Function
	fns     map[string]api.Function
}

// Pool manages a fixed set of wazero instances executing MoviePilot-Rust WASM.
type Pool struct {
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	workers  []*worker
	ch       chan *worker

	optMu        sync.RWMutex
	activeOptKey string
	activeOpts   MetaOptions
}

// NewPool compiles wasmBytes once and instantiates workerCount isolated workers.
func NewPool(ctx context.Context, wasmBytes []byte, workerCount int) (*Pool, error) {
	if len(wasmBytes) == 0 {
		return nil, errors.New("mpcore: empty wasm binary")
	}
	if workerCount <= 0 {
		workerCount = 4
	}
	cfg := wazero.NewRuntimeConfig().WithCloseOnContextDone(true)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("mpcore: instantiate wasi: %w", err)
	}
	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("mpcore: compile wasm: %w", err)
	}

	p := &Pool{
		rt:       rt,
		compiled: compiled,
		workers:  make([]*worker, 0, workerCount),
		ch:       make(chan *worker, workerCount),
	}
	fnNames := []string{
		"set_options",
		"parse_meta_batch",
		"parse_meta_path",
		"filter_torrents_json",
		"parse_rss_json",
	}
	for i := 0; i < workerCount; i++ {
		mcfg := wazero.NewModuleConfig().WithName(fmt.Sprintf("mp-core-%d", i))
		mod, err := rt.InstantiateModule(ctx, compiled, mcfg)
		if err != nil {
			_ = p.Close(ctx)
			return nil, fmt.Errorf("mpcore: instantiate worker %d: %w", i, err)
		}
		w := &worker{
			mod:     mod,
			alloc:   mod.ExportedFunction("alloc"),
			dealloc: mod.ExportedFunction("dealloc"),
			fns:     make(map[string]api.Function, len(fnNames)),
		}
		if w.alloc == nil || w.dealloc == nil {
			_ = p.Close(ctx)
			return nil, errors.New("mpcore: missing alloc/dealloc exports")
		}
		for _, name := range fnNames {
			fn := mod.ExportedFunction(name)
			if fn == nil {
				_ = p.Close(ctx)
				return nil, fmt.Errorf("mpcore: missing export %q", name)
			}
			w.fns[name] = fn
		}
		p.workers = append(p.workers, w)
		p.ch <- w
	}
	return p, nil
}

// NewPoolFromFile loads a compiled mp_core_wasm.wasm file from disk.
func NewPoolFromFile(ctx context.Context, path string, workerCount int) (*Pool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("mpcore: read wasm %s: %w", path, err)
	}
	return NewPool(ctx, raw, workerCount)
}

func (p *Pool) Close(ctx context.Context) error {
	return p.rt.Close(ctx)
}

func (p *Pool) ActiveOptionsKey() string {
	p.optMu.RLock()
	defer p.optMu.RUnlock()
	return p.activeOptKey
}

// WarmupOptions broadcasts compiled MetaOptions to every worker in the pool so
// subsequent parse/filter calls only transmit cacheKey (<2ms even with 700+ words).
func (p *Pool) WarmupOptions(ctx context.Context, cacheKey string, opts MetaOptions) error {
	if cacheKey == "" {
		return errors.New("mpcore: cacheKey is required")
	}
	payload, err := json.Marshal(struct {
		CacheKey string      `json:"cache_key"`
		Options  MetaOptions `json:"options"`
	}{
		CacheKey: cacheKey,
		Options:  opts,
	})
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	errCh := make(chan error, len(p.workers))
	for _, w := range p.workers {
		wg.Add(1)
		go func(wk *worker) {
			defer wg.Done()
			out, err := wk.call(ctx, "set_options", payload)
			if err != nil {
				errCh <- err
				return
			}
			var resp struct {
				OK    bool   `json:"ok"`
				Error string `json:"error"`
			}
			if err := json.Unmarshal(out, &resp); err != nil {
				errCh <- err
				return
			}
			if !resp.OK || resp.Error != "" {
				errCh <- fmt.Errorf("set_options failed: %s", resp.Error)
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	p.optMu.Lock()
	p.activeOptKey = cacheKey
	p.activeOpts = opts
	p.optMu.Unlock()
	return nil
}

func (p *Pool) instantiateWorker(ctx context.Context, idx int) (*worker, error) {
	fnNames := []string{
		"set_options",
		"parse_meta_batch",
		"parse_meta_path",
		"filter_torrents_json",
		"parse_rss_json",
	}
	mcfg := wazero.NewModuleConfig().WithName(fmt.Sprintf("mp-core-%d-%d", idx, time.Now().UnixNano()))
	mod, err := p.rt.InstantiateModule(ctx, p.compiled, mcfg)
	if err != nil {
		return nil, fmt.Errorf("mpcore: instantiate worker %d: %w", idx, err)
	}
	w := &worker{
		mod:     mod,
		alloc:   mod.ExportedFunction("alloc"),
		dealloc: mod.ExportedFunction("dealloc"),
		fns:     make(map[string]api.Function, len(fnNames)),
	}
	if w.alloc == nil || w.dealloc == nil {
		_ = mod.Close(context.Background())
		return nil, errors.New("mpcore: missing alloc/dealloc exports")
	}
	for _, name := range fnNames {
		fn := mod.ExportedFunction(name)
		if fn == nil {
			_ = mod.Close(context.Background())
			return nil, fmt.Errorf("mpcore: missing export %q", name)
		}
		w.fns[name] = fn
	}
	return w, nil
}

func (p *Pool) replacePoisonedWorker(w *worker) *worker {
	_ = w.mod.Close(context.Background())
	fresh, err := p.instantiateWorker(context.Background(), 0)
	if err != nil {
		return w
	}
	p.optMu.RLock()
	key := p.activeOptKey
	opts := p.activeOpts
	p.optMu.RUnlock()
	if key != "" {
		if payload, err := json.Marshal(struct {
			CacheKey string      `json:"cache_key"`
			Options  MetaOptions `json:"options"`
		}{CacheKey: key, Options: opts}); err == nil {
			_, _ = fresh.call(context.Background(), "set_options", payload)
		}
	}
	return fresh
}

func (p *Pool) call(ctx context.Context, fnName string, payload []byte) ([]byte, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultCallTimeout)
		defer cancel()
	}
	var w *worker
	select {
	case w = <-p.ch:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	out, err := w.call(ctx, fnName, payload)
	if w.mod.IsClosed() || (err != nil && ctx.Err() != nil) {
		w = p.replacePoisonedWorker(w)
	}
	p.ch <- w
	return out, err
}

func (w *worker) call(ctx context.Context, fnName string, payload []byte) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	fn := w.fns[fnName]
	var inPtr uint32
	inLen := uint32(len(payload))
	if inLen > 0 {
		res, err := w.alloc.Call(ctx, uint64(inLen))
		if err != nil {
			return nil, fmt.Errorf("mpcore: alloc: %w", err)
		}
		inPtr = uint32(res[0])
		if !w.mod.Memory().Write(inPtr, payload) {
			return nil, errors.New("mpcore: memory write out of bounds")
		}
		defer func() {
			_, _ = w.dealloc.Call(context.Background(), uint64(inPtr), uint64(inLen))
		}()
	}

	res, err := fn.Call(ctx, uint64(inPtr), uint64(inLen))
	if err != nil {
		return nil, fmt.Errorf("mpcore: call %s: %w", fnName, err)
	}
	packed := res[0]
	outPtr := uint32(packed >> 32)
	outLen := uint32(packed & 0xffffffff)
	if outLen == 0 {
		return nil, nil
	}
	defer func() {
		_, _ = w.dealloc.Call(context.Background(), uint64(outPtr), uint64(outLen))
	}()
	raw, ok := w.mod.Memory().Read(outPtr, outLen)
	if !ok {
		return nil, errors.New("mpcore: memory read out of bounds")
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	return out, nil
}

// --- Domain DTOs ---

type MetaOptions struct {
	CustomWords           []string          `json:"custom_words,omitempty"`
	MediaExts             []string          `json:"media_exts,omitempty"`
	ReleaseGroups         string            `json:"release_groups,omitempty"`
	CustomizationPatterns []string          `json:"customization_patterns,omitempty"`
	ContentVariantRules   []string          `json:"content_variant_rules,omitempty"`
	StreamingPlatforms    map[string]string `json:"streaming_platforms,omitempty"`
}

type MetaItem struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	IsFile   bool   `json:"isfile"`
}

type MetaResult struct {
	Kind           string   `json:"kind"`
	Title          string   `json:"title"`
	MediaType      string   `json:"media_type"`
	CNName         string   `json:"cn_name"`
	ENName         string   `json:"en_name"`
	OriginalName   string   `json:"original_name"`
	Year           string   `json:"year"`
	BeginSeason    *int64   `json:"begin_season"`
	EndSeason      *int64   `json:"end_season"`
	TotalSeason    int64    `json:"total_season"`
	BeginEpisode   *int64   `json:"begin_episode"`
	EndEpisode     *int64   `json:"end_episode"`
	TotalEpisode   int64    `json:"total_episode"`
	Part           string   `json:"part"`
	ResourceType   string   `json:"resource_type"`
	ResourceEffect string   `json:"resource_effect"`
	ResourcePix    string   `json:"resource_pix"`
	ResourceTeam   string   `json:"resource_team"`
	Customization  string   `json:"customization"`
	WebSource      string   `json:"web_source"`
	VideoEncode    string   `json:"video_encode"`
	VideoBit       string   `json:"video_bit"`
	AudioEncode    string   `json:"audio_encode"`
	TMDBID         *int64   `json:"tmdbid"`
	DoubanID       string   `json:"doubanid"`
	FPS            *int64   `json:"fps"`
	SubtitleFlag   bool     `json:"subtitle_flag"`
	ApplyWords     []string `json:"apply_words"`
}

func (p *Pool) ParseMetaBatch(ctx context.Context, items []MetaItem) ([]MetaResult, error) {
	req := struct {
		Items    []MetaItem `json:"items"`
		CacheKey string     `json:"cache_key,omitempty"`
	}{
		Items:    items,
		CacheKey: p.ActiveOptionsKey(),
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	out, err := p.call(ctx, "parse_meta_batch", payload)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Results []MetaResult `json:"results"`
		Error   string       `json:"error"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, errors.New(resp.Error)
	}
	return resp.Results, nil
}

func (p *Pool) ParseMetaPath(ctx context.Context, filePath string) (MetaResult, error) {
	req := struct {
		Path     string `json:"path"`
		CacheKey string `json:"cache_key,omitempty"`
	}{
		Path:     filePath,
		CacheKey: p.ActiveOptionsKey(),
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return MetaResult{}, err
	}
	out, err := p.call(ctx, "parse_meta_path", payload)
	if err != nil {
		return MetaResult{}, err
	}
	var res struct {
		MetaResult
		Error string `json:"error"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return MetaResult{}, err
	}
	if res.Error != "" {
		return MetaResult{}, errors.New(res.Error)
	}
	return res.MetaResult, nil
}

type FilterGroup struct {
	Name       string `json:"name"`
	RuleString string `json:"rule_string"`
}

type RuleSpec struct {
	TMDB           map[string]string `json:"tmdb,omitempty"`
	Includes       []string          `json:"includes,omitempty"`
	Excludes       []string          `json:"excludes,omitempty"`
	SizeRange      string            `json:"size_range,omitempty"`
	Seeders        *int64            `json:"seeders,omitempty"`
	DownloadFactor *float64          `json:"download_factor,omitempty"`
	PublishTime    string            `json:"publish_time,omitempty"`
	MatchFields    []string          `json:"match_fields,omitempty"`
}

type TorrentInput struct {
	SiteName             string              `json:"site_name"`
	Title                string              `json:"title"`
	Description          string              `json:"description,omitempty"`
	Labels               []string            `json:"labels,omitempty"`
	Fields               map[string][]string `json:"fields,omitempty"`
	Size                 float64             `json:"size"`
	Seeders              int64               `json:"seeders"`
	DownloadVolumeFactor *float64            `json:"downloadvolumefactor,omitempty"`
	PubMinutes           float64             `json:"pub_minutes"`
}

type FilterMatch struct {
	Index    int   `json:"index"`
	Priority int64 `json:"priority"`
}

type FilterResponse struct {
	Matches []FilterMatch `json:"matches"`
	Traces  []string      `json:"traces"`
	Error   string        `json:"error"`
}

func (p *Pool) FilterTorrents(
	ctx context.Context,
	groups []FilterGroup,
	rules map[string]RuleSpec,
	torrents []TorrentInput,
	mediaValues map[string][]string,
	collectTrace bool,
) (FilterResponse, error) {
	req := struct {
		Groups       []FilterGroup       `json:"groups"`
		Rules        map[string]RuleSpec `json:"rules"`
		Torrents     []TorrentInput      `json:"torrents"`
		MediaValues  map[string][]string `json:"media_values,omitempty"`
		CacheKey     string              `json:"cache_key,omitempty"`
		CollectTrace bool                `json:"collect_trace"`
	}{
		Groups:       groups,
		Rules:        rules,
		Torrents:     torrents,
		MediaValues:  mediaValues,
		CacheKey:     p.ActiveOptionsKey(),
		CollectTrace: collectTrace,
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return FilterResponse{}, err
	}
	out, err := p.call(ctx, "filter_torrents_json", payload)
	if err != nil {
		return FilterResponse{}, err
	}
	var resp FilterResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		return FilterResponse{}, err
	}
	if resp.Error != "" {
		return FilterResponse{}, errors.New(resp.Error)
	}
	return resp, nil
}

type RSSItem struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Link        string `json:"link"`
	Enclosure   string `json:"enclosure"`
	Size        int64  `json:"size"`
	PubDate     string `json:"pubdate"`
	Nickname    string `json:"nickname"`
}

func (p *Pool) ParseRSS(ctx context.Context, xml string, maxItems int) ([]RSSItem, error) {
	if maxItems <= 0 {
		maxItems = 500
	}
	payload, err := json.Marshal(struct {
		XML      string `json:"xml"`
		MaxItems int    `json:"max_items"`
	}{
		XML:      xml,
		MaxItems: maxItems,
	})
	if err != nil {
		return nil, err
	}
	out, err := p.call(ctx, "parse_rss_json", payload)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Items []RSSItem `json:"items"`
		Error string    `json:"error"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, errors.New(resp.Error)
	}
	return resp.Items, nil
}
