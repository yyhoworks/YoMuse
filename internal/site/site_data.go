package site

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// SiteUserData aligns with MoviePilot v3 SiteUserData schema.
type SiteUserData struct {
	Domain        string  `json:"domain"`
	Name          string  `json:"name"`
	Username      string  `json:"username,omitempty"`
	UserID        string  `json:"userid,omitempty"`
	UserLevel     string  `json:"user_level,omitempty"`
	JoinAt        string  `json:"join_at,omitempty"`
	Bonus         float64 `json:"bonus"`
	Upload        int64   `json:"upload"`
	Download      int64   `json:"download"`
	Ratio         float64 `json:"ratio"`
	Seeding       int64   `json:"seeding"`
	Leeching      int64   `json:"leeching"`
	SeedingSize   int64   `json:"seeding_size"`
	LeechingSize  int64   `json:"leeching_size"`
	MessageUnread int64   `json:"message_unread"`
	ErrMsg        string  `json:"err_msg,omitempty"`
	UpdatedDay    string  `json:"updated_day,omitempty"`
	UpdatedTime   string  `json:"updated_time,omitempty"`
}

// SiteStatistic aligns with MoviePilot v3 SiteStatistic schema.
type SiteStatistic struct {
	Domain     string         `json:"domain"`
	Success    int64          `json:"success"`
	Fail       int64          `json:"fail"`
	Seconds    int64          `json:"seconds"`
	LstState   int            `json:"lst_state"` // 0 = ok, 1 = failed
	LstModDate string         `json:"lst_mod_date,omitempty"`
	Note       map[string]int `json:"note,omitempty"`
}

func (s *Service) ListLatestUserData(ctx context.Context) ([]SiteUserData, error) {
	rows, err := s.store.DB().QueryContext(ctx, `
		SELECT domain, name, username, userid, user_level, join_at, bonus, upload, download, ratio,
		       seeding, leeching, seeding_size, leeching_size, message_unread, err_msg, updated_day, updated_time
		FROM site_userdata ORDER BY domain ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SiteUserData{}
	for rows.Next() {
		var u SiteUserData
		if err := rows.Scan(
			&u.Domain, &u.Name, &u.Username, &u.UserID, &u.UserLevel, &u.JoinAt,
			&u.Bonus, &u.Upload, &u.Download, &u.Ratio,
			&u.Seeding, &u.Leeching, &u.SeedingSize, &u.LeechingSize,
			&u.MessageUnread, &u.ErrMsg, &u.UpdatedDay, &u.UpdatedTime,
		); err != nil {
			continue
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Service) ListStatistics(ctx context.Context) ([]SiteStatistic, error) {
	rows, err := s.store.DB().QueryContext(ctx, `
		SELECT domain, success, fail, seconds, lst_state, lst_mod_date, note
		FROM site_statistics ORDER BY domain ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SiteStatistic{}
	for rows.Next() {
		var st SiteStatistic
		var noteRaw string
		if err := rows.Scan(&st.Domain, &st.Success, &st.Fail, &st.Seconds, &st.LstState, &st.LstModDate, &noteRaw); err != nil {
			continue
		}
		if strings.TrimSpace(noteRaw) != "" {
			var note map[string]int
			if json.Unmarshal([]byte(noteRaw), &note) == nil {
				st.Note = note
			}
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Service) GetStatistic(ctx context.Context, domain string) (SiteStatistic, bool) {
	var st SiteStatistic
	var noteRaw string
	err := s.store.DB().QueryRowContext(ctx, `
		SELECT domain, success, fail, seconds, lst_state, lst_mod_date, note
		FROM site_statistics WHERE domain = ?
	`, domain).Scan(&st.Domain, &st.Success, &st.Fail, &st.Seconds, &st.LstState, &st.LstModDate, &noteRaw)
	if err != nil {
		return st, false
	}
	if strings.TrimSpace(noteRaw) != "" {
		var note map[string]int
		if json.Unmarshal([]byte(noteRaw), &note) == nil {
			st.Note = note
		}
	}
	return st, true
}

func (s *Service) RecordStatistic(ctx context.Context, domain string, ok bool, elapsedSec int64) {
	domain = normalizeDomain(domain)
	if domain == "" {
		return
	}
	if elapsedSec < 1 {
		elapsedSec = 1
	}
	var succInc, failInc int64
	lstState := 1
	if ok {
		succInc = 1
		lstState = 0
	} else {
		failInc = 1
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	_, _ = s.store.DB().ExecContext(ctx, `
		INSERT INTO site_statistics(domain, success, fail, seconds, lst_state, lst_mod_date, note)
		VALUES (?, ?, ?, ?, ?, ?, '')
		ON CONFLICT(domain) DO UPDATE SET
			success = site_statistics.success + excluded.success,
			fail = site_statistics.fail + excluded.fail,
			seconds = excluded.seconds,
			lst_state = excluded.lst_state,
			lst_mod_date = excluded.lst_mod_date
	`, domain, succInc, failInc, elapsedSec, lstState, now)
}

func (s *Service) UpsertUserData(ctx context.Context, u SiteUserData) error {
	u.Domain = normalizeDomain(u.Domain)
	if u.Domain == "" {
		return fmt.Errorf("missing site domain")
	}
	_, err := s.store.DB().ExecContext(ctx, `
		INSERT INTO site_userdata(domain, name, username, userid, user_level, join_at, bonus, upload, download, ratio,
		                          seeding, leeching, seeding_size, leeching_size, message_unread, err_msg, updated_day, updated_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(domain) DO UPDATE SET
			name = excluded.name, username = excluded.username, userid = excluded.userid,
			user_level = excluded.user_level, join_at = excluded.join_at, bonus = excluded.bonus,
			upload = excluded.upload, download = excluded.download, ratio = excluded.ratio,
			seeding = excluded.seeding, leeching = excluded.leeching,
			seeding_size = excluded.seeding_size, leeching_size = excluded.leeching_size,
			message_unread = excluded.message_unread, err_msg = excluded.err_msg,
			updated_day = excluded.updated_day, updated_time = excluded.updated_time
	`, u.Domain, u.Name, u.Username, u.UserID, u.UserLevel, u.JoinAt, u.Bonus, u.Upload, u.Download, u.Ratio,
		u.Seeding, u.Leeching, u.SeedingSize, u.LeechingSize, u.MessageUnread, u.ErrMsg, u.UpdatedDay, u.UpdatedTime)
	return err
}

func (s *Service) UpsertIcon(ctx context.Context, domain, name, rawURL, base64Data string) error {
	domain = normalizeDomain(domain)
	if domain == "" || strings.TrimSpace(base64Data) == "" {
		return nil
	}
	_, err := s.store.DB().ExecContext(ctx, `
		INSERT INTO site_icons(domain, name, url, base64)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(domain) DO UPDATE SET name = excluded.name, url = excluded.url, base64 = excluded.base64
	`, domain, name, rawURL, strings.TrimSpace(base64Data))
	return err
}

func parseSiteByteSize(raw string) int64 {
	fields := strings.Fields(strings.ReplaceAll(strings.TrimSpace(raw), ",", ""))
	if len(fields) == 0 {
		return 0
	}
	val, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || val < 0 {
		return 0
	}
	unit := ""
	if len(fields) > 1 {
		unit = strings.ToUpper(fields[1])
	}
	switch {
	case strings.HasPrefix(unit, "P"):
		return int64(val * 1024 * 1024 * 1024 * 1024 * 1024)
	case strings.HasPrefix(unit, "T"):
		return int64(val * 1024 * 1024 * 1024 * 1024)
	case strings.HasPrefix(unit, "G"):
		return int64(val * 1024 * 1024 * 1024)
	case strings.HasPrefix(unit, "M"):
		return int64(val * 1024 * 1024)
	case strings.HasPrefix(unit, "K"):
		return int64(val * 1024)
	default:
		return int64(val)
	}
}

func (s *Service) handleRefreshUserData(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	st, err := s.GetByID(r.Context(), id)
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "未找到该站点")
		return
	}
	meta := s.loadSiteMeta(r.Context(), id)
	baseURL := strings.TrimRight(strings.TrimSpace(meta.URL), "/")
	if baseURL == "" || strings.TrimSpace(meta.Cookie) == "" {
		httpx.Fail(w, http.StatusBadRequest, "站点未配置地址或 Cookie，无法刷新数据")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, baseURL+"/index.php", nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Header.Set("Cookie", meta.Cookie)
	ua := strings.TrimSpace(meta.UA)
	if ua == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
	started := time.Now()
	resp, err := s.client.Do(req)
	elapsed := int64(time.Since(started).Seconds())
	if err != nil {
		s.RecordStatistic(r.Context(), st.Domain, false, elapsed)
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	_ = resp.Body.Close()
	if rerr != nil || resp.StatusCode >= 400 {
		s.RecordStatistic(r.Context(), st.Domain, false, elapsed)
		httpx.Fail(w, http.StatusBadGateway, fmt.Sprintf("站点刷新失败 (HTTP %d)", resp.StatusCode))
		return
	}
	s.RecordStatistic(r.Context(), st.Domain, true, elapsed)

	html := string(raw)
	now := time.Now()
	ud := SiteUserData{
		Domain:      st.Domain,
		Name:        st.Name,
		UpdatedDay:  now.Format("2006-01-02"),
		UpdatedTime: now.Format("15:04:05"),
	}
	if m := reUpload.FindStringSubmatch(html); len(m) > 1 {
		ud.Upload = parseSiteByteSize(m[1])
	}
	if m := reDown.FindStringSubmatch(html); len(m) > 1 {
		ud.Download = parseSiteByteSize(m[1])
	}
	if m := reRatio.FindStringSubmatch(html); len(m) > 1 {
		ud.Ratio, _ = strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
	}
	if m := reBonus.FindStringSubmatch(html); len(m) > 1 {
		ud.Bonus, _ = strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
	}
	if err := s.UpsertUserData(r.Context(), ud); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, ud)
}

func (s *Service) GetIconByDomain(ctx context.Context, domain string) string {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return ""
	}
	var icon string
	err := s.store.DB().QueryRowContext(ctx, `SELECT base64 FROM site_icons WHERE lower(domain) = ?`, domain).Scan(&icon)
	if err != nil && err != sql.ErrNoRows {
		return ""
	}
	icon = strings.TrimSpace(icon)
	if icon == "" {
		// Try without leading www.
		trimmed := strings.TrimPrefix(domain, "www.")
		if trimmed != domain {
			_ = s.store.DB().QueryRowContext(ctx, `SELECT base64 FROM site_icons WHERE lower(domain) = ?`, trimmed).Scan(&icon)
			icon = strings.TrimSpace(icon)
		}
	}
	return icon
}

func (s *Service) handleUserDataLatest(w http.ResponseWriter, r *http.Request) {
	list, err := s.ListLatestUserData(r.Context())
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	httpx.OK(w, list)
}

func (s *Service) handleSiteUserData(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, err := s.GetByID(r.Context(), id)
	if err != nil || st.Domain == "" {
		httpx.OK(w, []any{})
		return
	}
	domain := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(st.Domain), "www."))
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT domain, name, username, userid, user_level, join_at, bonus, upload, download, ratio,
		       seeding, leeching, seeding_size, leeching_size, message_unread, err_msg, updated_day, updated_time
		FROM site_userdata WHERE lower(domain) = ? OR lower(domain) = ?
	`, strings.ToLower(st.Domain), domain)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	defer rows.Close()
	out := []SiteUserData{}
	for rows.Next() {
		var u SiteUserData
		if rows.Scan(
			&u.Domain, &u.Name, &u.Username, &u.UserID, &u.UserLevel, &u.JoinAt,
			&u.Bonus, &u.Upload, &u.Download, &u.Ratio,
			&u.Seeding, &u.Leeching, &u.SeedingSize, &u.LeechingSize,
			&u.MessageUnread, &u.ErrMsg, &u.UpdatedDay, &u.UpdatedTime,
		) == nil {
			out = append(out, u)
		}
	}
	httpx.OK(w, out)
}

func (s *Service) handleSiteIcon(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, err := s.GetByID(r.Context(), id)
	if err != nil {
		httpx.OK(w, map[string]any{"icon": ""})
		return
	}
	icon := s.GetIconByDomain(r.Context(), st.Domain)
	httpx.OK(w, map[string]any{"icon": icon})
}

func (s *Service) handleStatisticList(w http.ResponseWriter, r *http.Request) {
	list, err := s.ListStatistics(r.Context())
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	httpx.OK(w, list)
}

func (s *Service) handleStatisticByDomain(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.PathValue("domain")))
	if st, ok := s.GetStatistic(r.Context(), domain); ok {
		httpx.OK(w, st)
		return
	}
	trimmed := strings.TrimPrefix(domain, "www.")
	if trimmed != domain {
		if st, ok := s.GetStatistic(r.Context(), trimmed); ok {
			httpx.OK(w, st)
			return
		}
	}
	httpx.OK(w, map[string]any{})
}

func (s *Service) handleListByMedia(w http.ResponseWriter, r *http.Request) {
	sites, err := s.List(r.Context())
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	active := make([]Site, 0, len(sites))
	for _, st := range sites {
		if st.IsActive {
			active = append(active, st)
		}
	}
	httpx.OK(w, active)
}

func (s *Service) handleListRSS(w http.ResponseWriter, r *http.Request) {
	sites, err := s.List(r.Context())
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	out := make([]Site, 0, len(sites))
	for _, st := range sites {
		if st.IsActive && strings.TrimSpace(st.RSSURL) != "" {
			out = append(out, st)
		}
	}
	httpx.OK(w, out)
}

func (s *Service) handleSiteMapping(w http.ResponseWriter, r *http.Request) {
	sites, _ := s.List(r.Context())
	m := make(map[string]string, len(sites))
	for _, st := range sites {
		if st.Domain != "" {
			m[st.Domain] = st.Name
		}
	}
	httpx.OK(w, m)
}

func (s *Service) handleGetByDomain(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.PathValue("domain")))
	sites, _ := s.List(r.Context())
	for _, st := range sites {
		if strings.EqualFold(st.Domain, domain) || strings.EqualFold(strings.TrimPrefix(st.Domain, "www."), strings.TrimPrefix(domain, "www.")) {
			httpx.OK(w, st)
			return
		}
	}
	httpx.Fail(w, http.StatusNotFound, "未找到该站点")
}

func (s *Service) handleSetCookie(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var body struct {
		Cookie string `json:"cookie"`
		UA     string `json:"ua"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "参数无效")
		return
	}
	meta := s.loadSiteMeta(r.Context(), id)
	if strings.TrimSpace(body.Cookie) != "" {
		meta.Cookie = strings.TrimSpace(body.Cookie)
		_ = s.store.SetSetting(r.Context(), "SITE_COOKIE_"+id, meta.Cookie)
	}
	if strings.TrimSpace(body.UA) != "" {
		meta.UA = strings.TrimSpace(body.UA)
	}
	if b, err := json.Marshal(meta); err == nil {
		_ = s.store.SetSetting(r.Context(), "site_meta:"+id, string(b))
	}
	httpx.OKMessage(w, "站点 Cookie 与 UA 已更新", map[string]any{"updated": true})
}
