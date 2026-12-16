package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

const maxMigrateUploadBytes int64 = 512 << 20 // 512 MiB cap for large YoLink / Muvyo SQLite databases

// Service mounts unified lossless migration HTTP endpoints for MoviePilot v3, YoLink, and Muvyo.
type Service struct {
	store         *store.Store
	baseURLFn     func(context.Context) string
	playKeyFn     func() []byte
	reloadPlayKey func([]byte) error
	afterMP3      func(context.Context)
}

// NewService constructs a migration HTTP service with optional live playback key and identifier reload hooks.
func NewService(
	st *store.Store,
	baseURLFn func(context.Context) string,
	playKeyFn func() []byte,
	reloadPlayKey func([]byte) error,
	afterMP3 func(context.Context),
) *Service {
	return &Service{
		store:         st,
		baseURLFn:     baseURLFn,
		playKeyFn:     playKeyFn,
		reloadPlayKey: reloadPlayKey,
		afterMP3:      afterMP3,
	}
}

// RegisterRoute mounts backwards-compatible POST /api/v1/system/import-mp3 without cloud hooks.
func RegisterRoute(mux *http.ServeMux, st *store.Store, afterImport func(context.Context)) {
	NewService(st, nil, nil, nil, afterImport).RegisterRoutes(mux)
}

// RegisterRoutes mounts /api/v1/migrate/* and legacy /api/v1/system/import-mp3.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/migrate/formats", s.handleFormats)
	mux.HandleFunc("POST /api/v1/migrate/mp3", s.handleMP3)
	mux.HandleFunc("POST /api/v1/system/import-mp3", s.handleMP3)
	mux.HandleFunc("POST /api/v1/migrate/yolink", s.handleYoLink)
	mux.HandleFunc("POST /api/v1/migrate/muvyo", s.handleMuvyo)
}

func (s *Service) baseURL(ctx context.Context) string {
	if s.baseURLFn != nil {
		return s.baseURLFn(ctx)
	}
	return "http://127.0.0.1:8798"
}

func (s *Service) playKey() []byte {
	if s.playKeyFn != nil {
		return s.playKeyFn()
	}
	return nil
}

func (s *Service) handleFormats(w http.ResponseWriter, _ *http.Request) {
	pgExportCmd := `docker exec -i postgresql psql -U moviepilot -d moviepilot -t -A -c "SELECT json_build_object('system_settings', COALESCE((SELECT json_object_agg(key, value) FROM systemconfig), '{}'::json), 'custom_identifiers', COALESCE((SELECT CASE WHEN json_typeof(value)='array' THEN value ELSE '[]'::json END FROM systemconfig WHERE key='CustomIdentifiers' LIMIT 1), '[]'::json), 'directories', COALESCE((SELECT CASE WHEN json_typeof(value)='array' THEN value ELSE '[]'::json END FROM systemconfig WHERE key='Directories' LIMIT 1), '[]'::json), 'subscriptions', COALESCE((SELECT json_agg(json_build_object('id', 'mp3-' || s.id::text, 'type', COALESCE(s.type,''), 'tmdbid', CASE WHEN lower(COALESCE(s.media_source,'')) IN ('themoviedb','tmdb') AND COALESCE(s.media_id,'') ~ '^[0-9]+$' THEN s.media_id::int ELSE 0 END, 'name', COALESCE(s.name,''), 'year', COALESCE(s.year,''), 'season', COALESCE(s.season,0), 'total_episode', COALESCE(s.total_episode,0), 'lack_episode', COALESCE(s.lack_episode,0), 'best_version', COALESCE(s.best_version,0), 'filter', COALESCE(s.filter,''), 'save_path', COALESCE(s.save_path,''), 'state', COALESCE(s.state,'R'), 'poster', COALESCE(s.poster,''), 'backdrop', COALESCE(s.backdrop,''), 'vote', COALESCE(s.vote,0), 'description', COALESCE(s.description,''))) FROM subscribe s), '[]'::json), 'sites', COALESCE((SELECT json_agg(json_build_object('id', 'mp3-site-' || st.id::text, 'name', COALESCE(st.name,''), 'url', COALESCE(st.url,''), 'rss', COALESCE(st.rss,''), 'cookie', COALESCE(st.cookie,''), 'ua', COALESCE(st.ua,''), 'proxy', COALESCE(st.proxy,0) <> 0, 'is_active', COALESCE(st.is_active,true))) FROM site st), '[]'::json), 'transfer_history', COALESCE((SELECT json_agg(json_build_object('src_path', COALESCE(th.src,''), 'dest_path', COALESCE(th.dest,''), 'src_storage', COALESCE(th.src_storage,'local'), 'dest_storage', COALESCE(th.dest_storage,'local'), 'file_size', COALESCE(NULLIF(th.src_fileitem->>'size','')::bigint, NULLIF(th.dest_fileitem->>'size','')::bigint, 0), 'category', COALESCE(th.category,''), 'date', COALESCE(th.date,''), 'mode', COALESCE(th.mode,'link'), 'media_type', COALESCE(th.type,''), 'title', COALESCE(th.title,''), 'year', COALESCE(th.year,''), 'tmdbid', CASE WHEN lower(COALESCE(th.media_source,'')) IN ('themoviedb','tmdb') AND COALESCE(th.media_id,'') ~ '^[0-9]+$' THEN th.media_id::int ELSE 0 END, 'seasons', COALESCE(th.seasons,''), 'episodes', COALESCE(th.episodes,''), 'status', COALESCE(th.status,true), 'errmsg', COALESCE(th.errmsg,''), 'image', COALESCE(th.image,'')) ORDER BY th.date DESC NULLS LAST, th.id DESC) FROM transferhistory th), '[]'::json));" > mp3_snapshot.json`
	httpx.OK(w, map[string]any{
		"sources": []map[string]any{
			{
				"id":          "mp3",
				"name":        "MoviePilot v3",
				"accept":      ".json,.db,.env,.yaml,.yml",
				"description": "支持直传 SQLite user.db、PostgreSQL 导出 JSON 快照，以及 app.env 与 category.yaml 无损导入",
				"pg_cmd":      pgExportCmd,
			},
			{
				"id":          "yolink",
				"name":        "YoLink",
				"accept":      ".db,.key,.zip,.tar.gz,.tgz",
				"description": "支持 strmlink.db + credentials.key + playback.key（或压缩包）无损解密网盘账号、规则、索引并继承播放签名密钥",
			},
			{
				"id":          "muvyo",
				"name":        "Muvyo",
				"accept":      ".db",
				"description": "支持导入 115_files.db（账号骨架、STRM 规则与媒体索引）及本地 Muvyo .strm 目录原地转换为 YoMuse 302 签名链接",
			},
		},
	})
}

func (s *Service) handleMP3(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMigrateUploadBytes)
	dryRun := isTruthyParam(r.URL.Query().Get("dry_run"))
	ct := strings.ToLower(r.Header.Get("Content-Type"))

	var snap MP3Snapshot
	if strings.Contains(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "解析上传表单失败: "+err.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		if v := r.FormValue("dry_run"); v != "" {
			dryRun = isTruthyParam(v)
		}
		loadedAny := false
		if path, cleanup, err := saveUploadedFile(r, "db", ".db"); err == nil {
			defer cleanup()
			dbSnap, serr := LoadMP3SQLiteSnapshot(r.Context(), path)
			if serr != nil {
				httpx.Fail(w, http.StatusBadRequest, serr.Error())
				return
			}
			snap = dbSnap
			loadedAny = true
		}
		if raw, err := readUploadedBytes(r, "snapshot", 64<<20); err == nil && len(raw) > 0 {
			var jsonSnap MP3Snapshot
			if err := json.Unmarshal(raw, &jsonSnap); err != nil {
				httpx.Fail(w, http.StatusBadRequest, "MP3 JSON 快照格式无效: "+err.Error())
				return
			}
			snap = mergeMP3Snapshots(snap, jsonSnap)
			loadedAny = true
		}
		if raw, err := readUploadedBytes(r, "app_env", 4<<20); err == nil && len(raw) > 0 {
			snap.AppEnv = string(raw)
			loadedAny = true
		}
		if raw, err := readUploadedBytes(r, "category_yaml", 4<<20); err == nil && len(raw) > 0 {
			snap.CategoryYAML = string(raw)
			loadedAny = true
		}
		if !loadedAny {
			httpx.Fail(w, http.StatusBadRequest, "请至少上传 user.db、mp3_snapshot.json、app.env 或 category.yaml 之一")
			return
		}
	} else {
		if err := json.NewDecoder(r.Body).Decode(&snap); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "无效的 MP3 快照 JSON: "+err.Error())
			return
		}
	}

	rep, err := ImportSnapshotWithOptions(r.Context(), s.store, snap, MP3ImportOptions{DryRun: dryRun})
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !dryRun && s.afterMP3 != nil {
		s.afterMP3(r.Context())
	}
	msg := "MoviePilot 数据无损导入完成"
	if dryRun {
		msg = "MoviePilot 迁移试运行预览完成（未写入数据库）"
	}
	httpx.OKMessage(w, msg, rep)
}

func (s *Service) handleYoLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMigrateUploadBytes)
	dryRun := isTruthyParam(r.URL.Query().Get("dry_run"))
	inheritKey := isTruthyParam(r.URL.Query().Get("inherit_play_key"))
	ct := strings.ToLower(r.Header.Get("Content-Type"))

	if !strings.Contains(ct, "multipart/form-data") {
		httpx.Fail(w, http.StatusBadRequest, "请使用 multipart/form-data 上传 YoLink strmlink.db / 密钥或压缩包")
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "解析 YoLink 上传表单失败: "+err.Error())
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	if v := r.FormValue("dry_run"); v != "" {
		dryRun = isTruthyParam(v)
	}
	if v := r.FormValue("inherit_play_key"); v != "" {
		inheritKey = isTruthyParam(v)
	}

	opts := YoLinkImportOptions{
		DryRun:         dryRun,
		InheritPlayKey: inheritKey,
		BaseURL:        s.baseURL(r.Context()),
	}

	// Option 1: Uploaded .zip / .tar.gz bundle.
	if archPath, cleanup, err := saveUploadedFile(r, "archive", ""); err == nil {
		defer cleanup()
		rep, ierr := ImportYoLinkArchive(r.Context(), s.store, archPath, opts, s.playKey(), s.reloadPlayKey)
		if ierr != nil {
			httpx.Fail(w, http.StatusBadRequest, ierr.Error())
			return
		}
		msg := "YoLink 数据无损导入完成"
		if dryRun {
			msg = "YoLink 迁移试运行预览完成（未写入数据库）"
		}
		httpx.OKMessage(w, msg, rep)
		return
	}

	// Option 2: Uploaded strmlink.db + optional credentials.key + optional playback.key.
	dbPath, cleanup, err := saveUploadedFile(r, "db", ".db")
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "请上传 YoLink strmlink.db 文件或包含数据目录的 .zip/.tar.gz 压缩包")
		return
	}
	defer cleanup()

	credKey, _ := readUploadedBytes(r, "credentials_key", 1024)
	playKey, _ := readUploadedBytes(r, "playback_key", 1024)
	rep, ierr := ImportYoLinkFiles(r.Context(), s.store, dbPath, credKey, playKey, opts, s.playKey(), s.reloadPlayKey)
	if ierr != nil {
		httpx.Fail(w, http.StatusBadRequest, ierr.Error())
		return
	}
	msg := "YoLink 数据无损导入完成"
	if dryRun {
		msg = "YoLink 迁移试运行预览完成（未写入数据库）"
	}
	httpx.OKMessage(w, msg, rep)
}

func (s *Service) handleMuvyo(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMigrateUploadBytes)
	dryRun := isTruthyParam(r.URL.Query().Get("dry_run"))
	ct := strings.ToLower(r.Header.Get("Content-Type"))

	if strings.Contains(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "解析 Muvyo 上传表单失败: "+err.Error())
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		if v := r.FormValue("dry_run"); v != "" {
			dryRun = isTruthyParam(v)
		}
		dbPath, cleanup, err := saveUploadedFile(r, "db", ".db")
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "请上传 Muvyo 115_files.db 数据库文件")
			return
		}
		defer cleanup()

		rep, ierr := ImportMuvyoSQLite(r.Context(), s.store, dbPath, MuvyoDBOptions{
			DryRun:  dryRun,
			BaseURL: s.baseURL(r.Context()),
			PlayKey: s.playKey(),
		})
		if ierr != nil {
			httpx.Fail(w, http.StatusBadRequest, ierr.Error())
			return
		}
		msg := "Muvyo 数据库规则与索引导入完成"
		if dryRun {
			msg = "Muvyo 数据库试运行预览完成（未写入数据库）"
		}
		httpx.OKMessage(w, msg, rep)
		return
	}

	// JSON mode: in-place conversion of Muvyo /redirect?storage=...&path=... STRM directory.
	var req MuvyoInplaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的 Muvyo 原地迁移参数: "+err.Error())
		return
	}
	if r.URL.Query().Get("dry_run") != "" {
		req.DryRun = dryRun
	}
	rep, err := MigrateMuvyoStrmInplace(r.Context(), s.store, req, s.baseURL(r.Context()), s.playKey())
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	msg := "Muvyo STRM 原地迁移完成"
	if req.DryRun {
		msg = "Muvyo STRM 原地迁移预览完成（未修改任何文件）"
	}
	httpx.OKMessage(w, msg, rep)
}

func saveUploadedFile(r *http.Request, field, defaultExt string) (string, func(), error) {
	file, header, err := r.FormFile(field)
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	ext := defaultExt
	if header != nil && header.Filename != "" {
		low := strings.ToLower(header.Filename)
		switch {
		case strings.HasSuffix(low, ".tar.gz"):
			ext = ".tar.gz"
		case strings.HasSuffix(low, ".tgz"):
			ext = ".tgz"
		default:
			if e := filepath.Ext(header.Filename); e != "" {
				ext = e
			}
		}
	}
	tmp, err := os.CreateTemp("", "yomuse-upload-*"+ext)
	if err != nil {
		return "", nil, err
	}
	if _, err := io.Copy(tmp, file); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return "", nil, fmt.Errorf("write uploaded %s: %w", field, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return "", nil, err
	}
	path := tmp.Name()
	return path, func() { _ = os.Remove(path) }, nil
}

func readUploadedBytes(r *http.Request, field string, limit int64) ([]byte, error) {
	file, _, err := r.FormFile(field)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("上传文件超出大小限制")
	}
	return data, nil
}

func isTruthyParam(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func mergeMP3Snapshots(base, extra MP3Snapshot) MP3Snapshot {
	if len(extra.CustomIdentifiers) > 0 {
		base.CustomIdentifiers = extra.CustomIdentifiers
	}
	if len(extra.CustomReleaseGroups) > 0 {
		base.CustomReleaseGroups = extra.CustomReleaseGroups
	}
	if len(extra.Customization) > 0 {
		base.Customization = extra.Customization
	}
	if len(extra.TorrentsPriority) > 0 {
		base.TorrentsPriority = extra.TorrentsPriority
	}
	if len(extra.Directories) > 0 {
		base.Directories = extra.Directories
	}
	if len(extra.Subscriptions) > 0 {
		base.Subscriptions = extra.Subscriptions
	}
	if len(extra.Sites) > 0 {
		base.Sites = extra.Sites
	}
	if len(extra.TransferHistory) > 0 {
		base.TransferHistory = extra.TransferHistory
	}
	if len(extra.Users) > 0 {
		base.Users = extra.Users
	}
	if len(extra.UserConfigs) > 0 {
		base.UserConfigs = extra.UserConfigs
	}
	if base.SystemSettings == nil {
		base.SystemSettings = map[string]any{}
	}
	for k, v := range extra.SystemSettings {
		base.SystemSettings[k] = v
	}
	if base.PluginConfigs == nil {
		base.PluginConfigs = map[string]any{}
	}
	for k, v := range extra.PluginConfigs {
		base.PluginConfigs[k] = v
	}
	if extra.CategoryYAML != "" {
		base.CategoryYAML = extra.CategoryYAML
	}
	if extra.AppEnv != "" {
		base.AppEnv = extra.AppEnv
	}
	if len(extra.DashboardLayout) > 0 {
		base.DashboardLayout = extra.DashboardLayout
	}
	return base
}

var _ multipart.File
