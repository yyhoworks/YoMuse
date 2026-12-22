package cloudstrm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/strm"
	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

type embyWebhookPayload struct {
	Event string `json:"Event"`
	Title string `json:"Title"`
	Path  string `json:"Path"`
	Item  struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
		Path string `json:"Path"`
		Type string `json:"Type"`
	} `json:"Item"`
}

func (s *Service) handleEmbyWebhook(w http.ResponseWriter, r *http.Request) {
	payload, ok := decodeEmbyWebhook(r)
	if !ok {
		httpx.Fail(w, http.StatusBadRequest, "无效的 Emby Webhook 载荷")
		return
	}
	itemPath := strings.TrimSpace(payload.Item.Path)
	if itemPath == "" {
		itemPath = strings.TrimSpace(payload.Path)
	}
	s.mu.Lock()
	cb := s.onEmbyWebhook
	s.mu.Unlock()
	if cb != nil {
		cb(r.Context(), strings.TrimSpace(payload.Event), itemPath, strings.TrimSpace(payload.Item.Name))
	}

	if !s.isLinkedDeleteEnabled(r.Context()) {
		httpx.OK(w, map[string]any{"ignored": true, "reason": "tool_disabled"})
		return
	}
	ev := strings.ToLower(strings.TrimSpace(payload.Event))
	if !isEmbyDeleteEvent(ev) {
		httpx.OK(w, map[string]any{"ignored": true, "event": payload.Event})
		return
	}
	if itemPath == "" {
		httpx.OK(w, map[string]any{"queued": 0, "reason": "empty_path"})
		return
	}

	queued, err := s.HandleEmbyDeletePath(r.Context(), itemPath, strings.TrimSpace(payload.Item.Name))
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	// If any queued item has delay=0 (execute_after <= now), execute it immediately so local LinkedMediaDel feels instant.
	executed := 0
	now := time.Now().Unix()
	hasImmediate := false
	for _, it := range queued {
		if it.ExecuteAfter <= now {
			hasImmediate = true
			break
		}
	}
	if hasImmediate {
		executed, _ = s.ProcessDueLinkedDeletes(r.Context())
	}
	httpx.OK(w, map[string]any{
		"queued":   len(queued),
		"executed": executed,
		"items":    queued,
	})
}

// HandleEmbyDeletePath matches an Emby-deleted file path against cloud_media (STRM rules with linked_delete=true)
// and local organized transfer_history (respecting path mappings & exclude paths), enqueueing dual-track items.
func (s *Service) HandleEmbyDeletePath(ctx context.Context, itemPath, fallbackName string) ([]store.LinkedDeleteItem, error) {
	cfg := s.LoadLinkedDeleteConfig(ctx)
	mappedPath := applyLinkedPathMappings(itemPath, cfg.Local.PathMappings)
	now := time.Now().Unix()
	var queued []store.LinkedDeleteItem

	// Track 1: Cloud STRM delayed recycle-bin
	if s.isStrmEnabled(ctx) && cfg.Cloud.Enabled {
		records, err := s.store.FindCloudMediaByPath(ctx, itemPath)
		if err != nil {
			return nil, err
		}
		if len(records) == 0 && mappedPath != "" && mappedPath != itemPath {
			records, err = s.store.FindCloudMediaByPath(ctx, mappedPath)
			if err != nil {
				return nil, err
			}
		}
		ruleCache := map[string]store.StrmRule{}
		for _, rec := range records {
			rule, ok := ruleCache[rec.RuleID]
			if !ok && rec.RuleID != "" {
				if r, rerr := s.store.GetStrmRule(ctx, rec.RuleID); rerr == nil {
					rule = r
					ruleCache[rec.RuleID] = r
				}
			}
			if !rule.LinkedDelete {
				continue
			}
			name := rec.Media.Name
			if name == "" {
				name = fallbackName
			}
			it := store.LinkedDeleteItem{
				ID:           "emby-" + newID(),
				MediaID:      rec.Media.ID,
				AccountID:    rec.Media.Account,
				RemoteID:     rec.Media.RemoteID,
				Name:         name,
				DestPath:     rec.DestPath,
				Source:       "emby",
				Status:       "pending",
				CreatedAt:    now,
				ExecuteAfter: now + cfg.Cloud.DelaySeconds,
			}
			if err := s.store.EnqueueLinkedDelete(ctx, it); err != nil {
				return queued, err
			}
			queued = append(queued, it)
		}
	}

	// Track 2: Local LinkedMediaDel (evaluated independently of cloud track; path-mapped & exclude-guarded)
	if cfg.Local.Enabled {
		if isLinkedPathExcluded(itemPath, cfg.Local.ExcludePaths) || isLinkedPathExcluded(mappedPath, cfg.Local.ExcludePaths) {
			return queued, nil
		}
		lookupPath := mappedPath
		if lookupPath == "" {
			lookupPath = itemPath
		}
		matchedLocal, lok := s.findOrganizedLocalDest(ctx, lookupPath)
		if !lok && lookupPath != itemPath {
			matchedLocal, lok = s.findOrganizedLocalDest(ctx, itemPath)
		}
		if lok {
			name := fallbackName
			if name == "" {
				name = filepath.Base(matchedLocal)
			}
			it := store.LinkedDeleteItem{
				ID:           "emby-local-" + newID(),
				AccountID:    "local",
				Name:         name,
				DestPath:     matchedLocal,
				Source:       "emby-local",
				Status:       "pending",
				CreatedAt:    now,
				ExecuteAfter: now + cfg.Local.DelaySeconds,
			}
			if err := s.store.EnqueueLinkedDelete(ctx, it); err != nil {
				return queued, err
			}
			queued = append(queued, it)
		}
	}
	return queued, nil
}

// ProcessDueLinkedDeletes executes pending linked deletes whose undo grace window has expired.
func (s *Service) ProcessDueLinkedDeletes(ctx context.Context) (int, error) {
	if !s.isLinkedDeleteEnabled(ctx) {
		return 0, nil
	}
	strmOn := s.isStrmEnabled(ctx)
	var (
		items []store.LinkedDeleteItem
		err   error
	)
	if strmOn {
		items, err = s.store.ListDueLinkedDeletes(ctx, time.Now().Unix(), 50)
	} else {
		items, err = s.store.ListDueLocalLinkedDeletes(ctx, time.Now().Unix(), 50)
	}
	if err != nil {
		return 0, err
	}
	executed := 0
	var firstErr error
	for _, it := range items {
		if ctx.Err() != nil {
			return executed, ctx.Err()
		}
		if !strmOn && !(it.AccountID == "local" && it.RemoteID == "" && it.MediaID == "") {
			continue
		}
		ran, err := s.executeLinkedDeleteClaimed(ctx, it)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if ran {
			executed++
		}
	}
	return executed, firstErr
}

func (s *Service) findOrganizedLocalDest(ctx context.Context, itemPath string) (string, bool) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT dest_path FROM transfer_history WHERE status = 1 AND dest_path != ''`)
	if err != nil {
		return "", false
	}
	defer rows.Close()
	cleanTarget := strings.ReplaceAll(strings.TrimSpace(itemPath), "\\", "/")
	lowTarget := strings.ToLower(cleanTarget)
	if cleanTarget == "" {
		return "", false
	}
	var exactCase, exactFold, suffixCase, suffixFold []string
	seen := map[string]bool{}
	for rows.Next() {
		var p string
		if rows.Scan(&p) != nil || seen[p] {
			continue
		}
		seen[p] = true
		cleanDest := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
		lowDest := strings.ToLower(cleanDest)
		switch {
		case cleanDest == cleanTarget:
			exactCase = append(exactCase, p)
		case lowDest == lowTarget:
			exactFold = append(exactFold, p)
		case strings.Count(cleanDest, "/") >= 2 && strings.HasSuffix(cleanTarget, "/"+strings.TrimLeft(cleanDest, "/")):
			suffixCase = append(suffixCase, p)
		case strings.Count(lowDest, "/") >= 2 && strings.HasSuffix(lowTarget, "/"+strings.TrimLeft(lowDest, "/")):
			suffixFold = append(suffixFold, p)
		}
	}
	for _, tier := range [][]string{exactCase, exactFold, suffixCase, suffixFold} {
		if len(tier) == 1 {
			return tier[0], true
		}
		if len(tier) > 1 {
			return "", false
		}
	}
	return "", false
}

func decodeEmbyWebhook(r *http.Request) (embyWebhookPayload, bool) {
	var p embyWebhookPayload
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "multipart/form-data") || strings.Contains(ct, "application/x-www-form-urlencoded") {
		if err := r.ParseMultipartForm(4 << 20); err == nil {
			if data := r.FormValue("data"); strings.TrimSpace(data) != "" {
				if json.Unmarshal([]byte(data), &p) == nil {
					return p, true
				}
			}
		}
		if err := r.ParseForm(); err == nil {
			if data := r.FormValue("data"); strings.TrimSpace(data) != "" {
				if json.Unmarshal([]byte(data), &p) == nil {
					return p, true
				}
			}
		}
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return p, false
	}
	// Support both PascalCase (Emby standard) and lowercase JSON fields.
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, false
	}
	if p.Event == "" || (p.Item.Path == "" && p.Path == "") {
		var flat struct {
			Event string `json:"event"`
			Path  string `json:"path"`
			Item  struct {
				Name string `json:"name"`
				Path string `json:"path"`
			} `json:"item"`
		}
		if json.Unmarshal(raw, &flat) == nil {
			if p.Event == "" {
				p.Event = flat.Event
			}
			if p.Path == "" {
				p.Path = flat.Path
			}
			if p.Item.Path == "" {
				p.Item.Path = flat.Item.Path
			}
			if p.Item.Name == "" {
				p.Item.Name = flat.Item.Name
			}
		}
	}
	return p, p.Event != ""
}

func isEmbyDeleteEvent(ev string) bool {
	switch ev {
	case "library.deleted", "item.deleted", "library.item.deleted", "item.removed", "playback.delete":
		return true
	}
	return false
}

// cleanupLinkedSidecars removes NFO/subtitle sidecar files matching the deleted media stem
// and prunes empty parent folders strictly inside the symlink-resolved rootBoundary.
func cleanupLinkedSidecars(destPath, rootBoundary string) {
	if strings.TrimSpace(rootBoundary) == "" || strings.TrimSpace(destPath) == "" {
		return
	}
	absRoot, err := filepath.Abs(rootBoundary)
	if err != nil {
		return
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return
	}
	dir := filepath.Dir(destPath)
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return
	}
	// Fail closed: require target directory to resolve inside rootBoundary BEFORE deleting any sidecars.
	if !isPathInsideRoot(realRoot, realDir) {
		return
	}

	base := filepath.Base(destPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if entries, err := os.ReadDir(realDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := e.Name()
			ext := strings.ToLower(filepath.Ext(name))
			nameStem := strings.TrimSuffix(name, ext)
			isSidecar := nameStem == stem || strings.HasPrefix(nameStem, stem+".") || strings.HasPrefix(nameStem, stem+"-")
			if !isSidecar {
				continue
			}
			if ext == ".nfo" || strm.IsSubtitleExt(name) || ext == ".jpg" || ext == ".png" {
				candidate := filepath.Join(realDir, name)
				if info, lerr := os.Lstat(candidate); lerr == nil && info.Mode()&os.ModeSymlink == 0 {
					_ = os.Remove(candidate)
				}
			}
		}
	}

	cur := realDir
	for cur != "" && isPathInsideRoot(realRoot, cur) && !sameCleanPath(realRoot, cur) {
		resolvedCur, rerr := filepath.EvalSymlinks(cur)
		if rerr != nil || !isPathInsideRoot(realRoot, resolvedCur) || sameCleanPath(realRoot, resolvedCur) {
			break
		}
		entries, err := os.ReadDir(resolvedCur)
		if err != nil || len(entries) > 0 {
			break
		}
		if os.Remove(resolvedCur) != nil {
			break
		}
		cur = filepath.Dir(resolvedCur)
	}
}

func isPathInsideRoot(root, target string) bool {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(target) == "" {
		return false
	}
	absRoot, err1 := filepath.Abs(root)
	absTarget, err2 := filepath.Abs(target)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func sameCleanPath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}
