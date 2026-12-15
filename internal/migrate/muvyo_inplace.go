package migrate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/playback"
)

// MuvyoInplaceRequest configures in-place conversion of Muvyo /redirect?storage=...&path=... STRM files.
type MuvyoInplaceRequest struct {
	OutputDir      string            `json:"output_dir"`
	StorageMapping map[string]string `json:"storage_mapping,omitempty"`
	DryRun         bool              `json:"dry_run"`
}

// MuvyoInplaceReport summarizes in-place Muvyo .strm migration.
type MuvyoInplaceReport struct {
	DryRun        bool           `json:"dry_run"`
	Scanned       int            `json:"scanned"`
	Matched       int            `json:"matched"`
	Converted     int            `json:"converted"`
	AlreadyYoMuse int            `json:"already_yomuse"`
	ByStorage     map[string]int `json:"by_storage,omitempty"`
	Unmapped      []string       `json:"unmapped,omitempty"`
	Errors        []string       `json:"errors,omitempty"`
}

// ParseMuvyoStrmURL extracts (storage_slug, remote_path) from a Muvyo /redirect?storage=...&path=... STRM link.
func ParseMuvyoStrmURL(raw []byte) (string, string, error) {
	line := strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	u, err := url.Parse(line)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "/redirect" || u.Fragment != "" {
		return "", "", errors.New("非 Muvyo /redirect 链接")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["storage"]) != 1 || len(q["path"]) != 1 || strings.TrimSpace(q.Get("storage")) == "" {
		return "", "", errors.New("缺少有效的 storage 或 path 参数")
	}
	src := strings.ReplaceAll(strings.TrimSpace(q.Get("path")), "\\", "/")
	if src == "" || strings.Contains(src, "\x00") {
		return "", "", errors.New("无效的远端路径")
	}
	if !strings.HasPrefix(src, "/") {
		src = "/" + src
	}
	cleaned := path.Clean(src)
	if strings.HasPrefix(cleaned, "/..") {
		return "", "", errors.New("非法路径穿越")
	}
	return strings.TrimSpace(q.Get("storage")), cleaned, nil
}

// MigrateMuvyoStrmInplace scans an existing STRM directory and converts Muvyo /redirect links
// in-place to signed YoMuse /play/{id}?k={sig} URLs using imported cloud_media records.
func MigrateMuvyoStrmInplace(ctx context.Context, st *store.Store, req MuvyoInplaceRequest, baseURL string, playKey []byte) (MuvyoInplaceReport, error) {
	rep := MuvyoInplaceReport{
		DryRun:    req.DryRun,
		ByStorage: map[string]int{},
	}
	outDir := strings.TrimSpace(req.OutputDir)
	if outDir == "" {
		return rep, errors.New("output_dir 不能为空")
	}
	info, err := os.Stat(outDir)
	if err != nil || !info.IsDir() {
		return rep, fmt.Errorf("无效的 STRM 目录: %s", outDir)
	}
	if !req.DryRun && len(playKey) != 32 {
		return rep, errors.New("YoMuse 播放签名密钥未就绪")
	}
	baseURL = strings.TrimRight(firstNonEmpty(baseURL, "http://127.0.0.1:8798"), "/")

	// Preload cloud_media index keyed by (account_id + "::" + remote_path) for O(1) lookup.
	mediaByPath := map[string]string{}
	rows, qerr := st.DB().QueryContext(ctx, `SELECT id, account_id, remote_path FROM cloud_media`)
	if qerr != nil {
		return rep, fmt.Errorf("load cloud_media index: %w", qerr)
	}
	for rows.Next() {
		var id, accID, rpath string
		if rows.Scan(&id, &accID, &rpath) == nil {
			key := accID + "::" + path.Clean("/"+strings.TrimLeft(strings.ReplaceAll(rpath, "\\", "/"), "/"))
			mediaByPath[key] = id
		}
	}
	_ = rows.Close()

	unmappedSet := map[string]bool{}
	walkErr := filepath.WalkDir(outDir, func(p string, d fs.DirEntry, werr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if werr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".strm") {
			return nil
		}
		rep.Scanned++
		f, ferr := os.Open(p)
		if ferr != nil {
			return nil
		}
		raw, rerr := io.ReadAll(io.LimitReader(f, 65537))
		_ = f.Close()
		if rerr != nil || len(raw) > 65536 {
			return nil
		}
		text := strings.TrimSpace(string(raw))
		if strings.Contains(text, "/play/") && strings.Contains(text, "?k=") {
			rep.AlreadyYoMuse++
			return nil
		}
		slug, remotePath, perr := ParseMuvyoStrmURL(raw)
		if perr != nil {
			return nil
		}
		rep.Matched++
		rep.ByStorage[slug]++

		accID := ""
		if req.StorageMapping != nil {
			accID = strings.TrimSpace(req.StorageMapping[slug])
		}
		if accID == "" {
			if _, aerr := st.Account("muvyo-" + slug); aerr == nil {
				accID = "muvyo-" + slug
			}
		}
		if accID == "" {
			unmappedSet[slug] = true
			return nil
		}

		mediaID := mediaByPath[accID+"::"+remotePath]
		if mediaID == "" {
			if len(rep.Errors) < 20 {
				rep.Errors = append(rep.Errors, fmt.Sprintf("未在索引中找到 %s (%s)，请先导入 Muvyo 115_files.db", remotePath, slug))
			}
			return nil
		}
		if !req.DryRun {
			newURL := playback.PlayURL(baseURL, mediaID, playKey) + "\n"
			tmpPath := p + ".yomuse.tmp"
			if err := os.WriteFile(tmpPath, []byte(newURL), 0o644); err != nil {
				return err
			}
			if err := os.Rename(tmpPath, p); err != nil {
				_ = os.Remove(tmpPath)
				return err
			}
		}
		rep.Converted++
		return nil
	})
	for s := range unmappedSet {
		rep.Unmapped = append(rep.Unmapped, s)
	}
	sort.Strings(rep.Unmapped)
	return rep, walkErr
}
