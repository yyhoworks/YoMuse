package system

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func mapEmbyCollectionType(ct string) string {
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "movies":
		return "电影"
	case "tvshows":
		return "电视剧"
	case "music":
		return "音乐"
	default:
		return "未知"
	}
}

func mapEmbyItemType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "movie":
		return "电影"
	case "series", "episode", "season":
		return "电视剧"
	default:
		return "其他"
	}
}

func (c MediaServerConfig) allowsLibrary(libID, libName string) bool {
	if len(c.SyncLibraries) == 0 {
		return true
	}
	for _, entry := range c.SyncLibraries {
		e := strings.TrimSpace(entry)
		if e == "" || strings.EqualFold(e, "all") {
			return true
		}
		if strings.EqualFold(e, libID) || strings.EqualFold(e, libName) {
			return true
		}
	}
	return false
}

func (s *Service) handleMediaServerLibrary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	srv, ok := s.findMediaServer(ctx, r.URL.Query().Get("server"))
	if !ok || srv.APIKey == "" {
		httpx.OK(w, []any{})
		return
	}
	userID, _, err := srv.fetchPrimaryUserAndCount(ctx)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, "无法连接媒体服务器")
		return
	}
	serverID := srv.fetchServerID(ctx)

	var viewsResp struct {
		Items []struct {
			ID             string            `json:"Id"`
			Name           string            `json:"Name"`
			CollectionType string            `json:"CollectionType"`
			Path           string            `json:"Path"`
			ImageTags      map[string]string `json:"ImageTags"`
		} `json:"Items"`
	}
	if err := srv.getJSON(ctx, fmt.Sprintf("/Users/%s/Views", url.PathEscape(userID)), &viewsResp); err != nil {
		httpx.Fail(w, http.StatusBadGateway, "获取媒体库列表失败")
		return
	}

	// Configuration requests pass ?server=<name> to populate the full library picker.
	includeAllLibraries := strings.TrimSpace(r.URL.Query().Get("server")) != ""
	out := make([]map[string]any, 0, len(viewsResp.Items))
	for _, v := range viewsResp.Items {
		ct := strings.ToLower(strings.TrimSpace(v.CollectionType))
		if ct == "playlists" || ct == "boxsets" || ct == "music" {
			continue
		}
		if !includeAllLibraries && !srv.allowsLibrary(v.ID, v.Name) {
			continue
		}
		itemCount := -1
		var countResp struct {
			TotalRecordCount int `json:"TotalRecordCount"`
			Items            []struct {
				ID        string            `json:"Id"`
				ImageTags map[string]string `json:"ImageTags"`
			} `json:"Items"`
		}
		q := fmt.Sprintf(
			"/Users/%s/Items?ParentId=%s&Recursive=true&IncludeItemTypes=Movie,Series&SortBy=DateCreated&SortOrder=Descending&Limit=4",
			url.PathEscape(userID), url.QueryEscape(v.ID),
		)
		var imageList []string
		if srv.getJSON(ctx, q, &countResp) == nil {
			itemCount = countResp.TotalRecordCount
			for _, it := range countResp.Items {
				if tag := it.ImageTags["Primary"]; tag != "" {
					imageList = append(imageList, srv.imageURL(it.ID, tag, 320))
				}
			}
		}

		primaryImg := ""
		if tag := v.ImageTags["Primary"]; tag != "" {
			primaryImg = srv.imageURL(v.ID, tag, 640)
		}
		entry := map[string]any{
			"id":          v.ID,
			"item_id":     v.ID,
			"server":      srv.Name,
			"server_id":   serverID,
			"name":        v.Name,
			"path":        v.Path,
			"type":        mapEmbyCollectionType(v.CollectionType),
			"image":       primaryImg,
			"image_list":  imageList,
			"link":        srv.libraryLink(v.ID, serverID),
			"server_type": srv.Type,
		}
		if itemCount >= 0 {
			entry["item_count"] = itemCount
		}
		out = append(out, entry)
	}
	httpx.OK(w, out)
}

func (s *Service) handleMediaServerLatest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	srv, ok := s.findMediaServer(ctx, r.URL.Query().Get("server"))
	if !ok || srv.APIKey == "" {
		httpx.OK(w, []any{})
		return
	}
	limit := 16
	if raw := strings.TrimSpace(r.URL.Query().Get("count")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 40 {
			limit = n
		}
	}
	userID, _, err := srv.fetchPrimaryUserAndCount(ctx)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, "无法连接媒体服务器")
		return
	}
	serverID := srv.fetchServerID(ctx)

	var items []struct {
		ID                    string            `json:"Id"`
		Name                  string            `json:"Name"`
		Type                  string            `json:"Type"`
		SeriesID              string            `json:"SeriesId"`
		SeriesName            string            `json:"SeriesName"`
		SeriesPrimaryImageTag string            `json:"SeriesPrimaryImageTag"`
		ParentIndexNumber     int               `json:"ParentIndexNumber"`
		IndexNumber           int               `json:"IndexNumber"`
		ProductionYear        int               `json:"ProductionYear"`
		CommunityRating       float64           `json:"CommunityRating"`
		ImageTags             map[string]string `json:"ImageTags"`
	}
	endpoint := fmt.Sprintf(
		"/Users/%s/Items/Latest?Limit=%d&Fields=ProductionYear,CommunityRating,DateCreated&IncludeItemTypes=Movie,Series,Episode&GroupItems=true",
		url.PathEscape(userID), limit,
	)
	if err := srv.getJSON(ctx, endpoint, &items); err != nil {
		httpx.Fail(w, http.StatusBadGateway, "获取最近添加失败")
		return
	}

	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		title := it.Name
		subtitle := ""
		imgItemID := it.ID
		imgTag := it.ImageTags["Primary"]

		if strings.EqualFold(it.Type, "Episode") && it.SeriesName != "" {
			title = it.SeriesName
			if it.ParentIndexNumber > 0 && it.IndexNumber > 0 {
				subtitle = fmt.Sprintf("S%02dE%02d · %s", it.ParentIndexNumber, it.IndexNumber, it.Name)
			} else {
				subtitle = it.Name
			}
			if it.SeriesID != "" {
				imgItemID = it.SeriesID
				imgTag = it.SeriesPrimaryImageTag
			}
		} else if it.ProductionYear > 0 {
			if it.CommunityRating > 0 {
				subtitle = fmt.Sprintf("%d · ★ %.1f", it.ProductionYear, it.CommunityRating)
			} else {
				subtitle = strconv.Itoa(it.ProductionYear)
			}
		}

		out = append(out, map[string]any{
			"id":          it.ID,
			"item_id":     it.ID,
			"server":      srv.Name,
			"server_id":   serverID,
			"title":       title,
			"subtitle":    subtitle,
			"year":        it.ProductionYear,
			"type":        mapEmbyItemType(it.Type),
			"image":       srv.imageURL(imgItemID, imgTag, 460),
			"link":        srv.itemLink(it.ID, serverID),
			"server_type": srv.Type,
		})
	}
	httpx.OK(w, out)
}

func (s *Service) handleMediaServerPlaying(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	srv, ok := s.findMediaServer(ctx, r.URL.Query().Get("server"))
	if !ok || srv.APIKey == "" {
		httpx.OK(w, []any{})
		return
	}
	serverID := srv.fetchServerID(ctx)

	var sessions []struct {
		UserName   string `json:"UserName"`
		DeviceName string `json:"DeviceName"`
		PlayState  struct {
			PositionTicks int64 `json:"PositionTicks"`
		} `json:"PlayState"`
		NowPlayingItem *struct {
			ID                    string            `json:"Id"`
			Name                  string            `json:"Name"`
			Type                  string            `json:"Type"`
			SeriesID              string            `json:"SeriesId"`
			SeriesName            string            `json:"SeriesName"`
			SeriesPrimaryImageTag string            `json:"SeriesPrimaryImageTag"`
			ParentIndexNumber     int               `json:"ParentIndexNumber"`
			IndexNumber           int               `json:"IndexNumber"`
			RunTimeTicks          int64             `json:"RunTimeTicks"`
			ProductionYear        int               `json:"ProductionYear"`
			ImageTags             map[string]string `json:"ImageTags"`
		} `json:"NowPlayingItem"`
	}
	if err := srv.getJSON(ctx, "/Sessions", &sessions); err != nil {
		httpx.Fail(w, http.StatusBadGateway, "获取正在播放会话失败")
		return
	}

	out := make([]map[string]any, 0, 4)
	for _, sess := range sessions {
		item := sess.NowPlayingItem
		if item == nil {
			continue
		}
		title := item.Name
		imgID := item.ID
		imgTag := item.ImageTags["Primary"]
		epTag := ""
		if strings.EqualFold(item.Type, "Episode") && item.SeriesName != "" {
			title = item.SeriesName
			if item.ParentIndexNumber > 0 && item.IndexNumber > 0 {
				epTag = fmt.Sprintf("S%02dE%02d", item.ParentIndexNumber, item.IndexNumber)
			}
			if item.SeriesID != "" {
				imgID = item.SeriesID
				imgTag = item.SeriesPrimaryImageTag
			}
		}
		parts := []string{}
		if epTag != "" {
			parts = append(parts, epTag)
		}
		if sess.UserName != "" {
			parts = append(parts, sess.UserName)
		}
		if sess.DeviceName != "" {
			parts = append(parts, sess.DeviceName)
		}
		percent := 0.0
		if item.RunTimeTicks > 0 && sess.PlayState.PositionTicks > 0 {
			percent = float64(sess.PlayState.PositionTicks) / float64(item.RunTimeTicks) * 100
			if percent > 100 {
				percent = 100
			}
		}
		out = append(out, map[string]any{
			"id":          item.ID,
			"item_id":     item.ID,
			"server":      srv.Name,
			"server_id":   serverID,
			"title":       title,
			"subtitle":    strings.Join(parts, " · "),
			"year":        item.ProductionYear,
			"type":        mapEmbyItemType(item.Type),
			"image":       srv.imageURL(imgID, imgTag, 460),
			"link":        srv.itemLink(item.ID, serverID),
			"percent":     percent,
			"server_type": srv.Type,
		})
	}
	httpx.OK(w, out)
}
