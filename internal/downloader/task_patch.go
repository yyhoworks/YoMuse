package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

type taskPatchOpResult struct {
	Operation string `json:"operation"`
	Success   bool   `json:"success"`
	Message   string `json:"message,omitempty"`
}

// flexibleStringList accepts either JSON string[] (frontend DownloadTaskUpdateRequest.trackers)
// or a newline-delimited string for legacy callers.
type flexibleStringList []string

func (f *flexibleStringList) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = nil
		return nil
	}
	var arr []string
	if err := json.Unmarshal(data, &arr); err == nil {
		*f = arr
		return nil
	}
	var raw string
	if err := json.Unmarshal(data, &raw); err == nil {
		lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
		out := make([]string, 0, len(lines))
		for _, ln := range lines {
			if t := strings.TrimSpace(ln); t != "" {
				out = append(out, t)
			}
		}
		*f = out
		return nil
	}
	return errors.New("trackers 必须为字符串或字符串数组")
}

type taskPatchRequest struct {
	Downloader       string             `json:"downloader"`
	SavePath         *string            `json:"save_path"`
	Category         *string            `json:"category"`
	Tags             []string           `json:"tags"`
	Trackers         flexibleStringList `json:"trackers"`
	DownloadLimit    *float64           `json:"download_limit"`
	UploadLimit      *float64           `json:"upload_limit"`
	RatioLimit       *float64           `json:"ratio_limit"`
	SeedingTimeLimit *int64             `json:"seeding_time_limit"`
}

func (s *Service) resolveTaskEndpoint(ctx context.Context, requestedDownloader, hash string) (DownloaderEndpoint, bool, error) {
	eps := s.ListConfiguredDownloaders(ctx)
	reqName := strings.TrimSpace(requestedDownloader)
	if len(eps) == 0 {
		if reqName != "" && strings.EqualFold(reqName, "transmission") {
			return DownloaderEndpoint{}, false, errors.New("未配置已启用的 Transmission 下载器")
		}
		return DownloaderEndpoint{Name: "qBittorrent", Type: "qbittorrent"}, true, nil
	}
	if reqName != "" {
		for _, ep := range eps {
			if strings.EqualFold(ep.Name, reqName) {
				return ep, ep.Type == "qbittorrent" && ep.Name == eps[0].Name, nil
			}
		}
		// Secondary match by downloader type when unambiguous.
		var byType []DownloaderEndpoint
		for _, ep := range eps {
			if strings.EqualFold(ep.Type, reqName) {
				byType = append(byType, ep)
			}
		}
		if len(byType) == 1 {
			return byType[0], false, nil
		}
		return DownloaderEndpoint{}, false, fmt.Errorf("未找到名为 %q 的已启用下载器", reqName)
	}
	if len(eps) == 1 {
		return eps[0], eps[0].Type == "qbittorrent", nil
	}
	firstQBSeen := false
	for _, ep := range eps {
		isFirstQB := false
		if ep.Type == "qbittorrent" && !firstQBSeen {
			firstQBSeen = true
			isFirstQB = true
		}
		if s.endpointHasHash(ctx, ep, hash, isFirstQB) {
			return ep, isFirstQB, nil
		}
	}
	return DownloaderEndpoint{}, false, fmt.Errorf("未在任何已启用的下载器中找到种子 %s", hash)
}

func (s *Service) handlePatchTask(w http.ResponseWriter, r *http.Request) {
	hash := strings.TrimSpace(r.PathValue("hash"))
	if hash == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少种子 Hash")
		return
	}
	var body taskPatchRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的任务设置参数")
		return
	}

	ep, useLegacyQB, err := s.resolveTaskEndpoint(r.Context(), body.Downloader, hash)
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, err.Error())
		return
	}

	var results []taskPatchOpResult
	switch ep.Type {
	case "transmission":
		results = s.patchTransmissionTask(r.Context(), ep, hash, body)
	default:
		results = s.patchQBitTask(r.Context(), ep, useLegacyQB && ep.Host == "", hash, body)
	}

	if len(results) == 0 {
		httpx.OK(w, map[string]any{"results": results})
		return
	}
	failed := 0
	for _, res := range results {
		if !res.Success {
			failed++
		}
	}
	if failed > 0 && failed < len(results) {
		httpx.RawJSON(w, http.StatusOK, map[string]any{
			"success": false,
			"message": fmt.Sprintf("部分设置保存失败（%d/%d）", failed, len(results)),
			"data":    map[string]any{"results": results},
		})
		return
	}
	if failed == len(results) {
		httpx.RawJSON(w, http.StatusBadGateway, map[string]any{
			"success": false,
			"message": results[0].Message,
			"data":    map[string]any{"results": results},
		})
		return
	}
	httpx.OK(w, map[string]any{"results": results})
}

func (s *Service) patchQBitTask(ctx context.Context, ep DownloaderEndpoint, useDefaultClient bool, hash string, body taskPatchRequest) []taskPatchOpResult {
	results := make([]taskPatchOpResult, 0, 5)
	addRes := func(op string, err error) {
		if err != nil {
			results = append(results, taskPatchOpResult{Operation: op, Success: false, Message: err.Error()})
		} else {
			results = append(results, taskPatchOpResult{Operation: op, Success: true})
		}
	}
	postStatus := func(path string, form url.Values) (int, error) {
		if useDefaultClient {
			_, code, err := s.postForm(ctx, path, form)
			return code, err
		}
		return s.postQBEndpointForm(ctx, ep, path, form)
	}
	post := func(path string, form url.Values) error {
		_, err := postStatus(path, form)
		return err
	}

	if body.SavePath != nil && strings.TrimSpace(*body.SavePath) != "" {
		addRes("save_path", post("/api/v2/torrents/setLocation", url.Values{
			"hashes":   {hash},
			"location": {strings.TrimSpace(*body.SavePath)},
		}))
	}
	if body.Category != nil {
		cat := strings.TrimSpace(*body.Category)
		form := url.Values{
			"hashes":   {hash},
			"category": {cat},
		}
		code, err := postStatus("/api/v2/torrents/setCategory", form)
		if err != nil && code == http.StatusConflict && cat != "" {
			// qBittorrent v2 returns 409 when setting a non-existent category; auto-create then retry.
			_, _ = postStatus("/api/v2/torrents/createCategory", url.Values{
				"category": {cat},
				"savePath": {""},
			})
			_, err = postStatus("/api/v2/torrents/setCategory", form)
		}
		addRes("category", err)
	}
	if len(body.Tags) > 0 {
		cleanTags := dedupStringsCI(body.Tags)
		if len(cleanTags) > 0 {
			addRes("tags", post("/api/v2/torrents/addTags", url.Values{
				"hashes": {hash},
				"tags":   {strings.Join(cleanTags, ",")},
			}))
		}
	}
	if len(body.Trackers) > 0 {
		clean := dedupStringsCI(body.Trackers)
		if len(clean) > 0 {
			addRes("trackers", post("/api/v2/torrents/addTrackers", url.Values{
				"hash": {hash},
				"urls": {strings.Join(clean, "\n")},
			}))
		}
	}
	if body.DownloadLimit != nil || body.UploadLimit != nil || body.RatioLimit != nil || body.SeedingTimeLimit != nil {
		var limitErr error
		if body.DownloadLimit != nil {
			// Frontend submits KiB/s; qB expects bytes/s.
			dlLim := int64(math.Max(0, *body.DownloadLimit) * 1024)
			limitErr = post("/api/v2/torrents/setDownloadLimit", url.Values{
				"hashes": {hash},
				"limit":  {strconv.FormatInt(dlLim, 10)},
			})
		}
		if limitErr == nil && body.UploadLimit != nil {
			upLim := int64(math.Max(0, *body.UploadLimit) * 1024)
			limitErr = post("/api/v2/torrents/setUploadLimit", url.Values{
				"hashes": {hash},
				"limit":  {strconv.FormatInt(upLim, 10)},
			})
		}
		if limitErr == nil && (body.RatioLimit != nil || body.SeedingTimeLimit != nil) {
			ratio := -2.0
			if body.RatioLimit != nil {
				ratio = *body.RatioLimit
			}
			seedingTime := int64(-2)
			if body.SeedingTimeLimit != nil {
				seedingTime = *body.SeedingTimeLimit
			}
			limitErr = post("/api/v2/torrents/setShareLimits", url.Values{
				"hashes":                   {hash},
				"ratioLimit":               {strconv.FormatFloat(ratio, 'f', -1, 64)},
				"seedingTimeLimit":         {strconv.FormatInt(seedingTime, 10)},
				"inactiveSeedingTimeLimit": {"-2"},
			})
		}
		addRes("limits", limitErr)
	}
	return results
}

func (s *Service) patchTransmissionTask(ctx context.Context, ep DownloaderEndpoint, hash string, body taskPatchRequest) []taskPatchOpResult {
	tc := newTRClient(ep, s.client.Transport)
	results := make([]taskPatchOpResult, 0, 5)
	addRes := func(op string, err error) {
		if err != nil {
			results = append(results, taskPatchOpResult{Operation: op, Success: false, Message: err.Error()})
		} else {
			results = append(results, taskPatchOpResult{Operation: op, Success: true})
		}
	}

	if body.SavePath != nil && strings.TrimSpace(*body.SavePath) != "" {
		err := tc.call(ctx, "torrent-set-location", map[string]any{
			"ids":      []string{hash},
			"location": strings.TrimSpace(*body.SavePath),
			"move":     true,
		}, nil)
		addRes("save_path", err)
	}
	if body.Category != nil {
		addRes("category", errors.New("Transmission 不支持修改分类"))
	}

	// Load existing torrent metadata once when tags or trackers need merging.
	var existing *trTorrent
	loadExisting := func() (*trTorrent, error) {
		if existing != nil {
			return existing, nil
		}
		var resp struct {
			Torrents []trTorrent `json:"torrents"`
		}
		if err := tc.call(ctx, "torrent-get", map[string]any{
			"ids":    []string{hash},
			"fields": []string{"id", "hashString", "labels", "trackers"},
		}, &resp); err != nil {
			return nil, err
		}
		if len(resp.Torrents) == 0 {
			return nil, fmt.Errorf("Transmission 中未找到种子 %s", hash)
		}
		existing = &resp.Torrents[0]
		return existing, nil
	}

	if len(body.Tags) > 0 {
		cleanTags := dedupStringsCI(body.Tags)
		if len(cleanTags) > 0 {
			cur, err := loadExisting()
			if err != nil {
				addRes("tags", err)
			} else {
				merged := dedupStringsCI(append(append([]string(nil), cur.Labels...), cleanTags...))
				addRes("tags", tc.call(ctx, "torrent-set", map[string]any{
					"ids":    []int{cur.ID},
					"labels": merged,
				}, nil))
			}
		}
	}

	if len(body.Trackers) > 0 {
		cleanTrackers := dedupStringsCI(body.Trackers)
		if len(cleanTrackers) > 0 {
			cur, err := loadExisting()
			if err != nil {
				addRes("trackers", err)
			} else if tc.sessionRPCVersion(ctx) >= 17 {
				allURLs := make([]string, 0, len(cur.Trackers)+len(cleanTrackers))
				for _, tk := range cur.Trackers {
					if u := strings.TrimSpace(tk.Announce); u != "" {
						allURLs = append(allURLs, u)
					}
				}
				allURLs = dedupStringsCI(append(allURLs, cleanTrackers...))
				addRes("trackers", tc.setTrackerList(ctx, cur.ID, strings.Join(allURLs, "\n\n")))
			} else {
				addRes("trackers", tc.call(ctx, "torrent-set", map[string]any{
					"ids":        []int{cur.ID},
					"trackerAdd": cleanTrackers,
				}, nil))
			}
		}
	}

	if body.DownloadLimit != nil || body.UploadLimit != nil || body.RatioLimit != nil || body.SeedingTimeLimit != nil {
		args := map[string]any{"ids": []string{hash}}
		if body.DownloadLimit != nil {
			v := int64(math.Round(*body.DownloadLimit))
			if v <= 0 {
				args["downloadLimited"] = false
			} else {
				args["downloadLimited"] = true
				args["downloadLimit"] = v
			}
		}
		if body.UploadLimit != nil {
			v := int64(math.Round(*body.UploadLimit))
			if v <= 0 {
				args["uploadLimited"] = false
			} else {
				args["uploadLimited"] = true
				args["uploadLimit"] = v
			}
		}
		if body.RatioLimit != nil {
			r := *body.RatioLimit
			switch {
			case r < -1:
				args["seedRatioMode"] = 0 // follow global
			case r <= 0:
				args["seedRatioMode"] = 2 // unlimited
			default:
				args["seedRatioMode"] = 1
				args["seedRatioLimit"] = r
			}
		}
		if body.SeedingTimeLimit != nil {
			st := *body.SeedingTimeLimit
			switch {
			case st < -1:
				args["seedIdleMode"] = 0
			case st <= 0:
				args["seedIdleMode"] = 2
			default:
				args["seedIdleMode"] = 1
				args["seedIdleLimit"] = st
			}
		}
		addRes("limits", tc.call(ctx, "torrent-set", args, nil))
	}
	return results
}
