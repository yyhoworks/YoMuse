package strm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/pkg/playback"
)

// RunRequest configures a full, directory-scoped, incremental, or dry-run STRM generation job.
type RunRequest struct {
	Account       cloud.Account
	RootFolderID  string // Cloud folder ID to start scanning from (defaults to Account.Root)
	RelativeRoot  string // Relative output prefix when scanning a subdirectory
	OutputDir     string // Local filesystem directory where .strm files are written
	BasePlayURL   string // External base URL, e.g. http://192.168.1.10:8798
	PlayKey       []byte // 32-byte HMAC key (compatible with YoLink play.key)
	Mode          string // "full" | "incremental" | "dir"
	DryRun        bool
	CopySubtitles bool
	CopyNFO       bool
	MaxDepth      int // defaults to 16 if <= 0
	// Existing maps mediaID -> known file size for incremental skip checks.
	Existing map[string]int64
	// OnMedia persists each discovered media record and its destination STRM path.
	OnMedia func(m cloud.Media, destPath string, strmURL string) error
	// OnProgress reports live progress updates.
	OnProgress func(RunResult)
	// OnLog emits real-time human-readable generation log entries ("info" | "success" | "warn" | "error").
	OnLog func(level, message string)
	// OnFileEvent persists per-file generation outcomes ("created" | "updated" | "failed").
	OnFileEvent func(outcome, name, remotePath, detail string)
}

// RunResult summarizes a completed or in-progress STRM generation run.
type RunResult struct {
	Mode          string   `json:"mode"`
	DryRun        bool     `json:"dry_run"`
	ScannedDirs   int      `json:"scanned_dirs"`
	ScannedFiles  int      `json:"scanned_files"`
	Created       int      `json:"created"`
	Updated       int      `json:"updated"`
	Skipped       int      `json:"skipped"`
	Subtitles     int      `json:"subtitles"`
	NFOs          int      `json:"nfos,omitempty"`
	Errors        int      `json:"errors"`
	PlannedFiles  []string `json:"planned_files,omitempty"`
	FailureDetail []string `json:"failure_detail,omitempty"`
}

// Generator traverses cloud directories and produces YoLink-compatible .strm files.
type Generator struct {
	Clouds      cloud.Clouds
	MediaClient *http.Client
}

// NewGenerator creates a STRM Generator backed by clouds and an SSRF-safe media client.
func NewGenerator(clouds cloud.Clouds) *Generator {
	return &Generator{
		Clouds:      clouds,
		MediaClient: playback.SafeMediaClient(),
	}
}

// Run executes a full, directory-scoped, incremental, or dry-run STRM scan.
func (g *Generator) Run(ctx context.Context, req RunRequest) (RunResult, error) {
	res := RunResult{Mode: req.Mode, DryRun: req.DryRun}
	if g.Clouds == nil {
		return res, errors.New("strm generator: clouds driver is nil")
	}
	if req.OutputDir == "" {
		return res, errors.New("strm generator: output directory is required")
	}
	if len(req.PlayKey) == 0 {
		return res, errors.New("strm generator: play key is required")
	}
	relRoot, err := SafeRelative(req.RelativeRoot)
	if err != nil {
		return res, err
	}
	startID := req.RootFolderID
	if startID == "" {
		startID = req.Account.Root
	}
	maxDepth := req.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 16
	}

	type dirTask struct {
		id    string
		rel   string
		depth int
	}
	queue := []dirTask{{id: startID, rel: relRoot, depth: 0}}
	visited := map[string]bool{}

	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		cur := queue[0]
		queue = queue[1:]
		if cur.id != "" && visited[cur.id] {
			continue
		}
		if cur.id != "" {
			visited[cur.id] = true
		}
		res.ScannedDirs++
		dirDisplay := "/" + strings.TrimPrefix(cur.rel, "/")
		entries, err := g.Clouds.List(ctx, req.Account.ID, cur.id)
		if err != nil {
			emitLog(req.OnLog, "error", "读取目录失败 %s: %v", dirDisplay, err)
			return res, err
		}
		emitLog(req.OnLog, "info", "扫描目录 %s（共 %d 项）", dirDisplay, len(entries))

		// Index subtitles in this directory by stem for fast video matching.
		subsByStem := map[string][]cloud.Entry{}
		for _, e := range entries {
			if !e.Dir && IsSubtitleExt(e.Name) {
				stem := strings.TrimSuffix(e.Name, path.Ext(e.Name))
				subsByStem[stem] = append(subsByStem[stem], e)
			}
		}

		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			safe, serr := SafeName(e.Name)
			if serr != nil {
				res.Errors++
				g.appendErr(req.OnLog, &res, fmt.Sprintf("跳过非法文件名 %s: %v", e.Name, serr))
				continue
			}
			if e.Dir {
				if cur.depth+1 <= maxDepth {
					nextRel := path.Join(cur.rel, safe)
					queue = append(queue, dirTask{id: e.ID, rel: nextRel, depth: cur.depth + 1})
				}
				continue
			}
			res.ScannedFiles++
			if !IsVideoExt(safe) {
				continue
			}

			mediaID := playback.MediaID(req.Account.ID, req.Account.Provider, req.Account.Drive, e.ID)
			remotePath := "/" + path.Join(cur.rel, safe)
			destPath := filepath.Join(req.OutputDir, filepath.FromSlash(cur.rel), StrmName(safe))
			playURL := playback.PlayURL(req.BasePlayURL, mediaID, req.PlayKey)
			m := cloud.Media{
				ID:       mediaID,
				Account:  req.Account.ID,
				RemoteID: e.ID,
				PickCode: e.PickCode,
				Name:     safe,
				Path:     remotePath,
				Size:     e.Size,
			}

			if req.Mode == "incremental" && req.Existing != nil {
				if oldSize, ok := req.Existing[mediaID]; ok && oldSize == e.Size {
					if _, statErr := os.Stat(destPath); statErr == nil {
						res.Skipped++
						if !req.DryRun {
							if req.CopySubtitles {
								g.copyMatchingSubtitles(ctx, req, cur.rel, safe, entries, &res, true)
							}
							if req.CopyNFO {
								g.copyMatchingNFOs(ctx, req, cur.rel, safe, entries, &res, true)
							}
						}
						continue
					}
				}
			}

			if req.DryRun {
				res.Created++
				if len(res.PlannedFiles) < 50 {
					res.PlannedFiles = append(res.PlannedFiles, filepath.ToSlash(destPath))
				}
				emitLog(req.OnLog, "info", "[试运行] 计划生成: %s", remotePath)
				continue
			}

			created, changed, werr := AtomicPublish(destPath, []byte(playURL+"\n"))
			if werr != nil {
				res.Errors++
				msg := fmt.Sprintf("写入 STRM 失败 %s: %v", safe, werr)
				g.appendErr(req.OnLog, &res, msg)
				emitFileEvent(req.OnFileEvent, "failed", safe, remotePath, msg)
				continue
			}
			if req.OnMedia != nil {
				if err := req.OnMedia(m, destPath, playURL); err != nil {
					res.Errors++
					msg := fmt.Sprintf("写入索引失败 %s: %v", safe, err)
					g.appendErr(req.OnLog, &res, msg)
					emitFileEvent(req.OnFileEvent, "failed", safe, remotePath, msg)
					continue
				}
			}
			switch {
			case created:
				res.Created++
				emitLog(req.OnLog, "success", "新增 STRM: %s", remotePath)
				emitFileEvent(req.OnFileEvent, "created", safe, remotePath, destPath)
			case changed:
				res.Updated++
				emitLog(req.OnLog, "info", "更新 STRM: %s", remotePath)
				emitFileEvent(req.OnFileEvent, "updated", safe, remotePath, destPath)
			default:
				res.Skipped++
			}

			if req.CopySubtitles {
				g.copyMatchingSubtitles(ctx, req, cur.rel, safe, entries, &res, false)
			}
			if req.CopyNFO {
				g.copyMatchingNFOs(ctx, req, cur.rel, safe, entries, &res, false)
			}
		}
		if req.CopyNFO && !req.DryRun {
			g.copyDirLevelNFOs(ctx, req, cur.rel, entries, &res, req.Mode == "incremental")
		}
		if req.OnProgress != nil {
			req.OnProgress(res)
		}
	}
	return res, nil
}

func (g *Generator) copyMatchingSubtitles(ctx context.Context, req RunRequest, rel, videoName string, entries []cloud.Entry, res *RunResult, onlyMissing bool) {
	videoStem := strings.TrimSuffix(videoName, path.Ext(videoName))
	for _, f := range entries {
		if f.Dir || !IsSubtitleExt(f.Name) {
			continue
		}
		subStem := strings.TrimSuffix(f.Name, path.Ext(f.Name))
		if subStem != videoStem && !strings.HasPrefix(subStem, videoStem+".") {
			continue
		}
		safeSub, err := SafeName(f.Name)
		if err != nil {
			continue
		}
		subDest := filepath.Join(req.OutputDir, filepath.FromSlash(rel), safeSub)
		if onlyMissing {
			if _, statErr := os.Stat(subDest); statErr == nil {
				continue
			}
		}
		target, err := g.Clouds.Resolve(ctx, cloud.Media{Account: req.Account.ID, RemoteID: f.ID, PickCode: f.PickCode, Name: safeSub})
		if err != nil {
			res.Errors++
			g.appendErr(req.OnLog, res, fmt.Sprintf("字幕解析失败 %s: %v", safeSub, err))
			continue
		}
		body, err := g.downloadSidecar(ctx, target, 8<<20)
		if err != nil {
			res.Errors++
			g.appendErr(req.OnLog, res, fmt.Sprintf("字幕下载失败 %s: %v", safeSub, err))
			continue
		}
		if created, changed, err := AtomicPublish(subDest, body); err != nil {
			res.Errors++
			g.appendErr(req.OnLog, res, fmt.Sprintf("字幕写入失败 %s: %v", safeSub, err))
		} else if created || changed {
			res.Subtitles++
			emitLog(req.OnLog, "info", "同步字幕: /%s", strings.TrimPrefix(path.Join(rel, safeSub), "/"))
		}
	}
}

func (g *Generator) copyMatchingNFOs(ctx context.Context, req RunRequest, rel, videoName string, entries []cloud.Entry, res *RunResult, onlyMissing bool) {
	videoStem := strings.TrimSuffix(videoName, path.Ext(videoName))
	for _, f := range entries {
		if f.Dir || !IsNFOExt(f.Name) {
			continue
		}
		nfoStem := strings.TrimSuffix(f.Name, path.Ext(f.Name))
		if !strings.EqualFold(nfoStem, videoStem) {
			continue
		}
		g.syncOneNFO(ctx, req, rel, f, res, onlyMissing)
	}
}

func (g *Generator) copyDirLevelNFOs(ctx context.Context, req RunRequest, rel string, entries []cloud.Entry, res *RunResult, onlyMissing bool) {
	for _, f := range entries {
		if f.Dir || !IsNFOExt(f.Name) {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(f.Name)) {
		case "tvshow.nfo", "movie.nfo", "season.nfo":
			g.syncOneNFO(ctx, req, rel, f, res, onlyMissing)
		}
	}
}

func (g *Generator) syncOneNFO(ctx context.Context, req RunRequest, rel string, f cloud.Entry, res *RunResult, onlyMissing bool) {
	safeNFO, err := SafeName(f.Name)
	if err != nil {
		return
	}
	nfoDest := filepath.Join(req.OutputDir, filepath.FromSlash(rel), safeNFO)
	if onlyMissing {
		if _, statErr := os.Stat(nfoDest); statErr == nil {
			return
		}
	}
	target, err := g.Clouds.Resolve(ctx, cloud.Media{Account: req.Account.ID, RemoteID: f.ID, PickCode: f.PickCode, Name: safeNFO})
	if err != nil {
		res.Errors++
		g.appendErr(req.OnLog, res, fmt.Sprintf("NFO 解析失败 %s: %v", safeNFO, err))
		return
	}
	body, err := g.downloadSidecar(ctx, target, 2<<20)
	if err != nil {
		res.Errors++
		g.appendErr(req.OnLog, res, fmt.Sprintf("NFO 下载失败 %s: %v", safeNFO, err))
		return
	}
	if created, changed, err := AtomicPublish(nfoDest, body); err != nil {
		res.Errors++
		g.appendErr(req.OnLog, res, fmt.Sprintf("NFO 写入失败 %s: %v", safeNFO, err))
	} else if created || changed {
		res.NFOs++
		emitLog(req.OnLog, "info", "同步 NFO: /%s", strings.TrimPrefix(path.Join(rel, safeNFO), "/"))
	}
}

func (g *Generator) downloadSidecar(ctx context.Context, target cloud.PlaybackTarget, maxBytes int64) ([]byte, error) {
	client := g.MediaClient
	if client == nil {
		client = playback.SafeMediaClient()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		return nil, err
	}
	if target.Headers != nil {
		req.Header = target.Headers.Clone()
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("附属文件超过大小上限")
	}
	return data, nil
}

func (g *Generator) appendErr(onLog func(string, string), res *RunResult, msg string) {
	if len(res.FailureDetail) < 20 {
		res.FailureDetail = append(res.FailureDetail, msg)
	}
	emitLog(onLog, "error", "%s", msg)
}

func emitLog(fn func(string, string), level, format string, args ...any) {
	if fn == nil {
		return
	}
	fn(level, fmt.Sprintf(format, args...))
}

func emitFileEvent(fn func(string, string, string, string), outcome, name, remotePath, detail string) {
	if fn == nil {
		return
	}
	fn(outcome, name, remotePath, detail)
}
