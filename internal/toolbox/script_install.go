package toolbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	settingKeyScriptSources = "ToolScriptSources"
	maxScriptSourceManifest = 1 << 20 // 1 MiB
	maxScriptDiffLines      = 240
)

// ScriptDiffLine represents one line in a compact code diff preview for script updates.
type ScriptDiffLine struct {
	Kind string `json:"kind"` // "ctx" | "add" | "del"
	Text string `json:"text"`
}

// ScriptInstallPreview is returned by POST /api/v1/toolbox/scripts/fetch-preview before any write to disk.
type ScriptInstallPreview struct {
	SourceURL          string           `json:"source_url"`
	ResolvedURL        string           `json:"resolved_url"`
	Descriptor         ToolDescriptor   `json:"descriptor"`
	Code               string           `json:"code"`
	SHA256             string           `json:"sha256"`
	AlreadyInstalled   bool             `json:"already_installed"`
	InstalledVersion   string           `json:"installed_version,omitempty"`
	InstalledSHA256    string           `json:"installed_sha256,omitempty"`
	HasChanges         bool             `json:"has_changes"`
	AddedPermissions   []string         `json:"added_permissions"`
	RemovedPermissions []string         `json:"removed_permissions"`
	Escalated          bool             `json:"escalated"`
	DiffLines          []ScriptDiffLine `json:"diff_lines,omitempty"`
}

// ScriptUpdateCheckItem reports update availability for one installed script with update_url.
type ScriptUpdateCheckItem struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	UpdateURL        string   `json:"update_url"`
	InstalledVersion string   `json:"installed_version"`
	RemoteVersion    string   `json:"remote_version"`
	HasUpdate        bool     `json:"has_update"`
	Escalated        bool     `json:"escalated"`
	AddedPermissions []string `json:"added_permissions"`
	Error            string   `json:"error,omitempty"`
}

// ScriptSourceItem represents one script entry advertised by a scripts.json community index.
type ScriptSourceItem struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Version          string   `json:"version"`
	Author           string   `json:"author"`
	Category         string   `json:"category"`
	Description      string   `json:"description"`
	Permissions      []string `json:"permissions"`
	URL              string   `json:"url"`
	SourceName       string   `json:"source_name,omitempty"`
	Installed        bool     `json:"installed"`
	InstalledVersion string   `json:"installed_version,omitempty"`
	HasUpdate        bool     `json:"has_update"`
}

// ScriptSourceFeed summarizes one configured scripts.json subscription feed.
type ScriptSourceFeed struct {
	URL   string `json:"url"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// ConvertGitHubBlobToRaw converts a GitHub web blob URL to raw.githubusercontent.com automatically.
func ConvertGitHubBlobToRaw(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return strings.TrimSpace(rawURL)
	}
	if !strings.EqualFold(u.Hostname(), "github.com") {
		return strings.TrimSpace(rawURL)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	// github.com/{owner}/{repo}/blob/{ref}/{path...}
	if len(parts) >= 5 && parts[2] == "blob" {
		rawPath := "/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")
		return "https://raw.githubusercontent.com" + rawPath
	}
	return strings.TrimSpace(rawURL)
}

func validateRemoteScriptURL(rawURL string) error {
	return isBlockedMetadataHost(rawURL)
}

func (s *Service) remoteFetchClient(ctx context.Context) *http.Client {
	s.mu.RLock()
	override := s.scriptDeps.HTTPClient
	s.mu.RUnlock()
	if override != nil {
		return override
	}
	transport := sharedScriptHTTPTransport
	if s.store != nil {
		if rawProxy, ok, _ := s.store.GetSetting(ctx, "PROXY_HOST"); ok && strings.TrimSpace(rawProxy) != "" {
			raw := strings.TrimSpace(rawProxy)
			if !strings.Contains(raw, "://") {
				raw = "http://" + raw
			}
			if pu, err := url.Parse(raw); err == nil && pu.Host != "" {
				tr := newPinnedSafeTransport()
				tr.Proxy = http.ProxyURL(pu)
				transport = tr
			}
		}
	}
	return &http.Client{
		Timeout:   20 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重定向次数过多")
			}
			return validateRemoteScriptURL(req.URL.String())
		},
	}
}

func (s *Service) fetchRemoteBounded(ctx context.Context, rawURL string, maxBytes int64) (string, string, error) {
	resolved := ConvertGitHubBlobToRaw(rawURL)
	if err := validateRemoteScriptURL(resolved); err != nil {
		return "", resolved, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolved, nil)
	if err != nil {
		return "", resolved, err
	}
	req.Header.Set("User-Agent", "YOMUSE-ScriptManager/1.0")
	req.Header.Set("Accept", "text/plain, application/javascript, application/json, */*")
	resp, err := s.remoteFetchClient(ctx).Do(req)
	if err != nil {
		return "", resolved, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", resolved, fmt.Errorf("远端返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return "", resolved, err
	}
	if int64(len(raw)) > maxBytes {
		return "", resolved, fmt.Errorf("远端文件超出大小上限 (%d KB)", maxBytes>>10)
	}
	return string(raw), resolved, nil
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func diffPermissions(oldPerms, newPerms []string) (added, removed []string) {
	oldSet := map[string]bool{}
	newSet := map[string]bool{}
	for _, p := range oldPerms {
		oldSet[strings.ToLower(strings.TrimSpace(p))] = true
	}
	for _, p := range newPerms {
		newSet[strings.ToLower(strings.TrimSpace(p))] = true
	}
	for p := range newSet {
		if !oldSet[p] {
			added = append(added, p)
		}
	}
	for p := range oldSet {
		if !newSet[p] {
			removed = append(removed, p)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	if added == nil {
		added = []string{}
	}
	if removed == nil {
		removed = []string{}
	}
	return added, removed
}

// buildSimpleLineDiff builds a compact human-readable line diff bounded by maxScriptDiffLines.
func buildSimpleLineDiff(oldCode, newCode string) []ScriptDiffLine {
	oldLines := strings.Split(strings.ReplaceAll(oldCode, "\r\n", "\n"), "\n")
	newLines := strings.Split(strings.ReplaceAll(newCode, "\r\n", "\n"), "\n")
	var out []ScriptDiffLine
	maxLen := max(len(oldLines), len(newLines))
	for i := 0; i < maxLen && len(out) < maxScriptDiffLines; i++ {
		hasOld := i < len(oldLines)
		hasNew := i < len(newLines)
		switch {
		case hasOld && hasNew && oldLines[i] == newLines[i]:
			continue
		case hasOld && hasNew:
			out = append(out, ScriptDiffLine{Kind: "del", Text: fmt.Sprintf("L%d: %s", i+1, oldLines[i])})
			if len(out) < maxScriptDiffLines {
				out = append(out, ScriptDiffLine{Kind: "add", Text: fmt.Sprintf("L%d: %s", i+1, newLines[i])})
			}
		case hasOld:
			out = append(out, ScriptDiffLine{Kind: "del", Text: fmt.Sprintf("L%d: %s", i+1, oldLines[i])})
		case hasNew:
			out = append(out, ScriptDiffLine{Kind: "add", Text: fmt.Sprintf("L%d: %s", i+1, newLines[i])})
		}
	}
	return out
}

// compareSemver returns >0 when a > b, <0 when a < b, 0 when equal.
func compareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	return strings.Compare(strings.TrimSpace(a), strings.TrimSpace(b))
}

func parseSemverParts(raw string) [3]int {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	s = strings.TrimPrefix(s, "V")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}

// FetchScriptPreview downloads and validates a remote .js script without installing it,
// returning metadata, privilege-escalation diff, and code diff against any existing local script.
func (s *Service) FetchScriptPreview(ctx context.Context, rawURL string) (ScriptInstallPreview, error) {
	code, resolved, err := s.fetchRemoteBounded(ctx, rawURL, maxScriptFileBytes)
	if err != nil {
		return ScriptInstallPreview{}, err
	}
	low := strings.ToLower(strings.TrimSpace(code))
	if strings.HasPrefix(low, "<!doctype html") || strings.HasPrefix(low, "<html") {
		return ScriptInstallPreview{}, errors.New("链接返回的是 HTML 网页而非 .js 脚本源码，请确认使用 raw 直链")
	}
	parsed, err := parseScriptMetadata("", code)
	if err != nil {
		return ScriptInstallPreview{}, err
	}
	if parsed.Descriptor.UpdateURL == "" {
		parsed.Descriptor.UpdateURL = resolved
	}

	remoteHash := sha256Hex(code)
	preview := ScriptInstallPreview{
		SourceURL:          strings.TrimSpace(rawURL),
		ResolvedURL:        resolved,
		Descriptor:         parsed.Descriptor,
		Code:               code,
		SHA256:             remoteHash,
		HasChanges:         true,
		AddedPermissions:   []string{},
		RemovedPermissions: []string{},
	}

	s.ReloadScripts()
	s.mu.RLock()
	existing, exists := s.scripts[parsed.Descriptor.ID]
	var oldCode string
	var oldDesc ToolDescriptor
	if exists {
		oldCode = existing.Code
		oldDesc = existing.Descriptor
	}
	s.mu.RUnlock()

	if exists {
		oldHash := sha256Hex(oldCode)
		preview.AlreadyInstalled = true
		preview.InstalledVersion = oldDesc.Version
		preview.InstalledSHA256 = oldHash
		preview.HasChanges = oldHash != remoteHash
		added, removed := diffPermissions(oldDesc.Permissions, parsed.Descriptor.Permissions)
		preview.AddedPermissions = added
		preview.RemovedPermissions = removed
		preview.Escalated = len(added) > 0
		if preview.HasChanges {
			preview.DiffLines = buildSimpleLineDiff(oldCode, code)
		}
	} else {
		preview.AddedPermissions = append([]string(nil), parsed.Descriptor.Permissions...)
	}
	return preview, nil
}

// CheckAllScriptUpdates checks all installed scripts declaring meta.update_url without modifying disk.
func (s *Service) CheckAllScriptUpdates(ctx context.Context) []ScriptUpdateCheckItem {
	s.ReloadScripts()
	type target struct {
		id        string
		name      string
		version   string
		updateURL string
		codeHash  string
		perms     []string
	}
	s.mu.RLock()
	var targets []target
	for _, id := range s.scriptOrder {
		ent := s.scripts[id]
		if ent == nil || strings.TrimSpace(ent.Descriptor.UpdateURL) == "" {
			continue
		}
		targets = append(targets, target{
			id:        id,
			name:      ent.Descriptor.Name,
			version:   ent.Descriptor.Version,
			updateURL: strings.TrimSpace(ent.Descriptor.UpdateURL),
			codeHash:  sha256Hex(ent.Code),
			perms:     append([]string(nil), ent.Descriptor.Permissions...),
		})
	}
	s.mu.RUnlock()

	results := make([]ScriptUpdateCheckItem, len(targets))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup

	for i, tgt := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, t target) {
			defer wg.Done()
			defer func() { <-sem }()
			item := ScriptUpdateCheckItem{
				ID:               t.id,
				Name:             t.name,
				UpdateURL:        t.updateURL,
				InstalledVersion: t.version,
				AddedPermissions: []string{},
			}
			checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			code, _, err := s.fetchRemoteBounded(checkCtx, t.updateURL, maxScriptFileBytes)
			if err != nil {
				item.Error = err.Error()
				results[idx] = item
				return
			}
			parsed, err := parseScriptMetadata(t.id, code)
			if err != nil {
				item.Error = err.Error()
				results[idx] = item
				return
			}
			item.RemoteVersion = parsed.Descriptor.Version
			remoteHash := sha256Hex(code)
			if t.version != "" && parsed.Descriptor.Version != "" {
				item.HasUpdate = compareSemver(parsed.Descriptor.Version, t.version) > 0 || (parsed.Descriptor.Version == t.version && remoteHash != t.codeHash)
			} else {
				item.HasUpdate = remoteHash != t.codeHash
			}
			added, _ := diffPermissions(t.perms, parsed.Descriptor.Permissions)
			item.AddedPermissions = added
			item.Escalated = len(added) > 0
			results[idx] = item
		}(i, tgt)
	}
	wg.Wait()
	return results
}

// ListScriptSourceURLs returns configured scripts.json community index URLs.
func (s *Service) ListScriptSourceURLs(ctx context.Context) []string {
	if s.store == nil {
		return []string{}
	}
	raw, ok, err := s.store.GetSetting(ctx, settingKeyScriptSources)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var urls []string
	if json.Unmarshal([]byte(raw), &urls) == nil {
		return cleanScriptSourceURLs(urls)
	}
	return cleanScriptSourceURLs(strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n"))
}

// SaveScriptSourceURLs validates and persists scripts.json subscription URLs.
func (s *Service) SaveScriptSourceURLs(ctx context.Context, urls []string) ([]string, error) {
	clean := cleanScriptSourceURLs(urls)
	for _, u := range clean {
		if err := validateRemoteScriptURL(u); err != nil {
			return nil, fmt.Errorf("脚本源地址 %q 无效: %w", u, err)
		}
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return nil, err
	}
	if s.store != nil {
		if err := s.store.SetSetting(ctx, settingKeyScriptSources, string(b)); err != nil {
			return nil, err
		}
	}
	return clean, nil
}

func cleanScriptSourceURLs(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		u := strings.TrimSpace(raw)
		if u == "" || strings.HasPrefix(u, "#") || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

// BrowseScriptSources fetches all configured scripts.json manifests and annotates local install/update status.
func (s *Service) BrowseScriptSources(ctx context.Context) ([]ScriptSourceFeed, []ScriptSourceItem) {
	urls := s.ListScriptSourceURLs(ctx)
	s.ReloadScripts()
	s.mu.RLock()
	installed := make(map[string]string, len(s.scripts))
	for id, ent := range s.scripts {
		if ent != nil {
			installed[id] = ent.Descriptor.Version
		}
	}
	s.mu.RUnlock()

	feeds := make([]ScriptSourceFeed, 0, len(urls))
	items := make([]ScriptSourceItem, 0, 32)
	seenIDs := map[string]bool{}

	for _, u := range urls {
		feed := ScriptSourceFeed{URL: u}
		body, _, err := s.fetchRemoteBounded(ctx, u, maxScriptSourceManifest)
		if err != nil {
			feed.Error = err.Error()
			feeds = append(feeds, feed)
			continue
		}
		var manifest struct {
			Name    string             `json:"name"`
			Scripts []ScriptSourceItem `json:"scripts"`
		}
		if err := json.Unmarshal([]byte(body), &manifest); err != nil {
			feed.Error = "不是合法的 scripts.json 清单"
			feeds = append(feeds, feed)
			continue
		}
		feed.OK = true
		feed.Name = strings.TrimSpace(manifest.Name)
		if feed.Name == "" {
			feed.Name = u
		}
		for _, sc := range manifest.Scripts {
			sc.ID = strings.TrimSpace(sc.ID)
			sc.URL = strings.TrimSpace(sc.URL)
			if sc.ID == "" || sc.URL == "" || seenIDs[sc.ID] {
				continue
			}
			seenIDs[sc.ID] = true
			sc.SourceName = feed.Name
			if sc.Permissions == nil {
				sc.Permissions = []string{}
			}
			if curVer, ok := installed[sc.ID]; ok {
				sc.Installed = true
				sc.InstalledVersion = curVer
				if curVer != "" && sc.Version != "" && compareSemver(sc.Version, curVer) > 0 {
					sc.HasUpdate = true
				}
			}
			items = append(items, sc)
			feed.Count++
		}
		feeds = append(feeds, feed)
	}
	return feeds, items
}
