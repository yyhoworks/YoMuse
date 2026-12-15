package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// RefreshEmby triggers a full Emby /Library/Refresh.
func (s *Service) RefreshEmby(ctx context.Context) {
	s.RefreshEmbyPath(ctx, "")
}

// RefreshEmbyPath triggers targeted Emby /Library/Media/Updated when destPath is set, falling back to /Library/Refresh.
func (s *Service) RefreshEmbyPath(ctx context.Context, destPath string) {
	host, key := s.embyConfig(ctx)
	if host == "" || key == "" {
		return
	}
	base := strings.TrimRight(host, "/")
	if strings.TrimSpace(destPath) != "" {
		payload, _ := json.Marshal(map[string]any{
			"Updates": []map[string]string{
				{"Path": destPath, "UpdateType": "Created"},
			},
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/emby/Library/Media/Updated?api_key="+key, bytes.NewReader(payload))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			if resp, rerr := s.client.Do(req); rerr == nil {
				_ = resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					return
				}
			}
		}
	}
	u := base + "/emby/Library/Refresh?api_key=" + key
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return
	}
	if resp, err := s.client.Do(req); err == nil {
		_ = resp.Body.Close()
	}
}

func (s *Service) embyConfig(ctx context.Context) (string, string) {
	host, _, _ := s.store.GetSetting(ctx, "EMBY_HOST")
	key, _, _ := s.store.GetSetting(ctx, "EMBY_API_KEY")
	if strings.TrimSpace(host) != "" && strings.TrimSpace(key) != "" {
		return strings.TrimSpace(host), strings.TrimSpace(key)
	}
	// Compatibility fallback: read MP3 frontend MediaServers JSON setting.
	if raw, ok, _ := s.store.GetSetting(ctx, "MediaServers"); ok && raw != "" {
		var servers []struct {
			Type    string         `json:"type"`
			Enabled bool           `json:"enabled"`
			Config  map[string]any `json:"config"`
		}
		if json.Unmarshal([]byte(raw), &servers) == nil {
			for _, srv := range servers {
				if srv.Enabled && strings.EqualFold(srv.Type, "emby") {
					h, _ := srv.Config["host"].(string)
					k, _ := srv.Config["apikey"].(string)
					if h != "" && k != "" {
						return strings.TrimSpace(h), strings.TrimSpace(k)
					}
				}
			}
		}
	}
	return "", ""
}
