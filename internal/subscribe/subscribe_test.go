package subscribe

import (
	"testing"
	"time"

	"github.com/yyhoworks/YoMovie/internal/downloader"
)

func TestEvaluateAssistantGuards(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	subs := []Subscription{
		{ID: "idle-sub", Type: "电视剧", Name: "IdleShow", State: "R", UpdatedAt: now.Add(-60 * 24 * time.Hour).Format("2006-01-02 15:04:05")},
		{ID: "wash-sub", Type: "电视剧", Name: "WashShow", State: "R", BestVersion: 1, TotalEpisode: 12, LackEpisode: 0, UpdatedAt: now.Add(-2 * time.Hour).Format("2006-01-02 15:04:05")},
		{ID: "stall-sub", Type: "电影", Name: "StalledMovie", State: "R", UpdatedAt: now.Add(-2 * time.Hour).Format("2006-01-02 15:04:05")},
	}
	torrents := []downloader.Torrent{
		{Hash: "h1", Name: "StalledMovie.2026.2160p", Progress: 0.2, DlSpeed: 0, AddedOn: now.Add(-24 * time.Hour).Unix()},
	}
	decisions := EvaluateAssistantGuards(subs, torrents, now, 45, 12)
	got := map[string]string{}
	for _, d := range decisions {
		got[d.SubID] = d.Action
	}
	if got["idle-sub"] != "sleep" {
		t.Fatalf("expected idle-sub sleep, got %v", got)
	}
	if got["wash-sub"] != "promote_full_season" {
		t.Fatalf("expected wash-sub promote_full_season, got %v", got)
	}
	if got["stall-sub"] != "re_search" {
		t.Fatalf("expected stall-sub re_search, got %v", got)
	}
}
