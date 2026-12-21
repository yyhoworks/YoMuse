package main

import (
	"context"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/cloudstrm"
	"github.com/yyhoworks/YoMuse/internal/discover"
	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/notify"
	"github.com/yyhoworks/YoMuse/internal/site"
	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/internal/subscribe"
	"github.com/yyhoworks/YoMuse/internal/system"
	"github.com/yyhoworks/YoMuse/internal/toolbox"
	"github.com/yyhoworks/YoMuse/internal/transfer"
)

func buildToolboxScriptDeps(
	st *store.Store,
	sysSvc *system.Service,
	notifySvc *notify.Service,
	dlSvc *downloader.Service,
	siteSvc *site.Service,
	subSvc *subscribe.Service,
	trSvc *transfer.Service,
	discSvc *discover.Service,
) toolbox.ScriptDeps {
	return toolbox.ScriptDeps{
		Version:     sysSvc.Version,
		StrmEnabled: sysSvc.StrmEnabled,
		SendNotify: func(c context.Context, title, text string) error {
			return notifySvc.Send(c, notify.Event{Type: "Manual", Title: title, Text: text})
		},
		ListTorrents: func(c context.Context) ([]toolbox.TorrentBrief, error) {
			list, err := dlSvc.ListTorrents(c)
			if err != nil {
				return nil, err
			}
			out := make([]toolbox.TorrentBrief, 0, len(list))
			for _, t := range list {
				out = append(out, toolbox.TorrentBrief{
					Hash:         t.Hash,
					Name:         t.Name,
					State:        t.State,
					Category:     t.Category,
					Tags:         t.Tags,
					Tracker:      t.Tracker,
					Ratio:        t.Ratio,
					Size:         t.Size,
					Progress:     t.Progress,
					SeedingTime:  t.SeedingTime,
					AddedOn:      t.AddedOn,
					CompletionOn: t.CompletionOn,
				})
			}
			return out, nil
		},
		QBSetCategory: dlSvc.SetTorrentCategory,
		QBAddTags:     dlSvc.AddTorrentTags,
		QBRemoveTags:  dlSvc.RemoveTorrentTags,
		QBPause:       dlSvc.PauseTorrents,
		QBResume:      dlSvc.ResumeTorrents,
		QBSetLimit:    dlSvc.SetTorrentLimits,
		ListSubscribes: func(c context.Context) ([]toolbox.SubscribeBrief, error) {
			list, err := subSvc.List(c)
			if err != nil {
				return nil, err
			}
			out := make([]toolbox.SubscribeBrief, 0, len(list))
			for _, sub := range list {
				out = append(out, toolbox.SubscribeBrief{
					ID:           sub.ID,
					Name:         sub.Name,
					Year:         sub.Year,
					Type:         sub.Type,
					TMDBID:       sub.TmdbID,
					Season:       sub.Season,
					State:        sub.State,
					TotalEpisode: sub.TotalEpisode,
					LackEpisode:  sub.LackEpisode,
					LastUpdate:   sub.UpdatedAt,
				})
			}
			return out, nil
		},
		CreateSubscribe: func(c context.Context, in toolbox.CreateSubscribeInput) (toolbox.SubscribeBrief, error) {
			mt := strings.TrimSpace(in.Type)
			switch strings.ToLower(mt) {
			case "tv", "电视剧":
				mt = "电视剧"
			default:
				mt = "电影"
			}
			bv := 0
			if in.BestVersion {
				bv = 1
			}
			saved, err := subSvc.Save(c, subscribe.Subscription{
				Type:        mt,
				TmdbID:      in.TmdbID,
				Name:        in.Name,
				Year:        in.Year,
				Season:      in.Season,
				BestVersion: bv,
				Filter:      in.Filter,
				SavePath:    in.SavePath,
				State:       "R",
			})
			if err != nil {
				return toolbox.SubscribeBrief{}, err
			}
			return toolbox.SubscribeBrief{
				ID:           saved.ID,
				Name:         saved.Name,
				Year:         saved.Year,
				Type:         saved.Type,
				TMDBID:       saved.TmdbID,
				Season:       saved.Season,
				State:        saved.State,
				TotalEpisode: saved.TotalEpisode,
				LackEpisode:  saved.LackEpisode,
				LastUpdate:   saved.UpdatedAt,
			}, nil
		},
		UpdateSubscribeState: func(c context.Context, id, state string) error {
			_, err := st.DB().ExecContext(c, `UPDATE subscriptions SET state = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, state, id)
			return err
		},
		ListSiteTraffic: func(c context.Context) ([]toolbox.SiteTrafficBrief, error) {
			rows, err := siteSvc.ListLatestUserData(c)
			if err != nil {
				return nil, err
			}
			out := make([]toolbox.SiteTrafficBrief, 0, len(rows))
			for _, u := range rows {
				out = append(out, toolbox.SiteTrafficBrief{
					Domain:    u.Domain,
					Name:      u.Name,
					Upload:    u.Upload,
					Download:  u.Download,
					Ratio:     u.Ratio,
					Seeding:   int(u.Seeding),
					Bonus:     u.Bonus,
					UpdatedAt: u.UpdatedDay,
				})
			}
			return out, nil
		},
		ListTransferHistory: func(c context.Context, limit int) ([]toolbox.TransferBrief, error) {
			if limit <= 0 || limit > 200 {
				limit = 30
			}
			rows, err := st.DB().QueryContext(c, `
				SELECT id, title, year, media_type, tmdb_id, season, episode, src_path, dest_path, status
				FROM transfer_history ORDER BY id DESC LIMIT ?
			`, limit)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := make([]toolbox.TransferBrief, 0, limit)
			for rows.Next() {
				var item toolbox.TransferBrief
				if rows.Scan(&item.ID, &item.Title, &item.Year, &item.Type, &item.TmdbID, &item.Season, &item.Episode, &item.SrcPath, &item.DestPath, &item.Status) == nil {
					out = append(out, item)
				}
			}
			return out, rows.Err()
		},
		TMDBSearch: func(c context.Context, query, mediaType string) ([]toolbox.TMDBSearchItem, error) {
			cards, err := discSvc.SearchTMDB(c, query, "", mediaType)
			if err != nil {
				return nil, err
			}
			out := make([]toolbox.TMDBSearchItem, 0, len(cards))
			for _, card := range cards {
				out = append(out, toolbox.TMDBSearchItem{
					ID:            card.TmdbID,
					MediaType:     card.Type,
					Name:          card.Title,
					OriginalTitle: card.OriginalTitle,
					Year:          card.Year,
					VoteAverage:   card.VoteAverage,
					PosterPath:    card.PosterPath,
				})
			}
			return out, nil
		},
		TMDBGet: discSvc.QueryTMDB,
		EmbyStats: func(c context.Context) toolbox.MediaStatsBrief {
			ms, _ := sysSvc.FetchMediaServerStatistic(c)
			return toolbox.MediaStatsBrief{
				MovieCount:   ms.MovieCount,
				TVCount:      ms.TVCount,
				EpisodeCount: ms.EpisodeCount,
				UserCount:    ms.UserCount,
			}
		},
		EmbyGet: sysSvc.QueryMediaServerJSON,
		EmbyRefresh: func(c context.Context, path string) error {
			if strings.TrimSpace(path) != "" {
				trSvc.RefreshEmbyPath(c, path)
			} else {
				trSvc.RefreshEmby(c)
			}
			return nil
		},
	}
}

func wireEventBridges(
	dlSvc *downloader.Service,
	subSvc *subscribe.Service,
	trSvc *transfer.Service,
	cloudSvc *cloudstrm.Service,
	discSvc *discover.Service,
	notifySvc *notify.Service,
	tbSvc *toolbox.Service,
) {
	subSvc.SetScheduleProvider(func(c context.Context, mediaType string, tmdbID, season int) (subscribe.MediaSchedule, error) {
		info, err := discSvc.FetchMediaSchedule(c, mediaType, tmdbID, season)
		if err != nil {
			return subscribe.MediaSchedule{}, err
		}
		return subscribe.MediaSchedule{
			MediaType:       info.MediaType,
			TmdbID:          info.TmdbID,
			Season:          info.Season,
			ReleaseDate:     info.ReleaseDate,
			NextAirDate:     info.NextAirDate,
			LastAirDate:     info.LastAirDate,
			TotalEpisodes:   info.TotalEpisodes,
			Status:          info.Status,
			EpisodeAirDates: info.EpisodeAirDates,
		}, nil
	})
	subSvc.SetNotifier(func(c context.Context, title, text string) {
		_ = notifySvc.Send(c, notify.Event{Type: "Subscribe", Title: title, Text: text})
	})
	subSvc.SetEventDispatcher(tbSvc.DispatchEvent)

	dlSvc.SetOnTorrentAdded(func(c context.Context, ev downloader.TorrentAddedEvent) {
		tbSvc.DispatchEvent(c, toolbox.EventDownloadAdded, map[string]any{
			"title":     ev.Title,
			"name":      ev.Title,
			"site":      ev.Site,
			"category":  ev.Category,
			"tags":      ev.Tags,
			"is_hr":     ev.IsHR,
			"save_path": ev.SavePath,
		})
	})
	trSvc.SetOnTransferDone(func(c context.Context, res transfer.Result, req transfer.ManualRequest) {
		tbSvc.DispatchEvent(c, toolbox.EventTransferDone, map[string]any{
			"title":     req.Title,
			"year":      req.Year,
			"type":      req.MediaType,
			"tmdb_id":   req.TmdbID,
			"season":    req.Season,
			"episode":   req.Episode,
			"src_path":  res.SrcPath,
			"dest_path": res.DestPath,
			"mode":      res.Mode,
		})
	})
	cloudSvc.SetOnEmbyWebhook(func(c context.Context, eventName, itemPath, itemName string) {
		tbSvc.DispatchEvent(c, toolbox.EventEmbyWebhook, map[string]any{
			"emby_event": eventName,
			"item_path":  itemPath,
			"item_name":  itemName,
		})
	})
}
