package site

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

const sitePrioritiesKey = "SITE_PRIORITIES_JSON"
const siteStatsCacheKey = "SITE_STATS_CACHE_JSON"

func (s *Service) loadPriorities(ctx context.Context) map[string]int {
	out := map[string]int{}
	if raw, ok, _ := s.store.GetSetting(ctx, sitePrioritiesKey); ok && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (s *Service) sortSitesByPriority(ctx context.Context, list []Site) {
	pris := s.loadPriorities(ctx)
	if len(pris) == 0 {
		return
	}
	sort.SliceStable(list, func(i, j int) bool {
		pi, oki := pris[string(list[i].ID)]
		pj, okj := pris[string(list[j].ID)]
		if oki && okj && pi != pj {
			return pi < pj
		}
		if oki != okj {
			return oki
		}
		return list[i].Name < list[j].Name
	})
}

func (s *Service) handleSavePriorities(w http.ResponseWriter, r *http.Request) {
	var items []struct {
		ID  FlexID `json:"id"`
		Pri int    `json:"pri"`
	}
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的站点优先级参数")
		return
	}
	existing, err := s.List(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	validIDs := make(map[string]bool, len(existing))
	for _, st := range existing {
		validIDs[string(st.ID)] = true
	}
	pris := s.loadPriorities(r.Context())
	updated := 0
	for _, it := range items {
		id := string(it.ID)
		if id == "" || !validIDs[id] {
			continue
		}
		pris[id] = it.Pri
		updated++
	}
	b, _ := json.Marshal(pris)
	if err := s.store.SetSetting(r.Context(), sitePrioritiesKey, string(b)); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "优先级已保存", map[string]any{"saved": true, "updated": updated})
}

func (s *Service) loadCachedStats(ctx context.Context) []SiteStat {
	out := []SiteStat{}
	if raw, ok, _ := s.store.GetSetting(ctx, siteStatsCacheKey); ok && strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (s *Service) saveCachedStats(ctx context.Context, stats []SiteStat) {
	if b, err := json.Marshal(stats); err == nil {
		_ = s.store.SetSetting(ctx, siteStatsCacheKey, string(b))
	}
}
