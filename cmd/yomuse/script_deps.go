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
		ListDownloadClients: func(c context.Context) []toolbox.DownloaderClientBrief {
			eps := dlSvc.ListDownloaderClientSummaries(c)
			out := make([]toolbox.DownloaderClientBrief, 0, len(eps))
			for _, ep := range eps {
				out = append(out, toolbox.DownloaderClientBrief{
					Name:    ep.Name,
					Type:    ep.Type,
					Enabled: ep.Enabled,
					Default: ep.Default,
				})
			}
			return out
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
		TRListTorrents: func(c context.Context) ([]toolbox.TRTorrentBrief, error) {
			list, err := dlSvc.TRListTorrents(c)
			if err != nil {
				return nil, err
			}
			out := make([]toolbox.TRTorrentBrief, 0, len(list))
			for _, t := range list {
				out = append(out, toolbox.TRTorrentBrief{
					Hash:          t.Hash,
					Name:          t.Name,
					Status:        t.Status,
					Labels:        t.Labels,
					DownloadDir:   t.DownloadDir,
					Ratio:         t.Ratio,
					Size:          t.Size,
					Progress:      t.Progress,
					DownloadSpeed: t.DownloadSpeed,
					UploadSpeed:   t.UploadSpeed,
					Tracker:       t.Tracker,
				})
			}
			return out, nil
		},
		TRSetLabels: dlSvc.TRSetLabels,
		TRPause:     dlSvc.TRPauseTorrents,
		TRResume:    dlSvc.TRResumeTorrents,
		TRSetLimit:  dlSvc.TRSetLimits,
		AddTorrent: func(c context.Context, in toolbox.AddTorrentInput) error {
			return dlSvc.AddTorrentSandbox(c, downloader.SandboxAddTorrentInput{
				Downloader: in.Downloader,
				URL:        in.URL,
				SavePath:   in.SavePath,
				Category:   in.Category,
				Tags:       in.Tags,
				Paused:     in.Paused,
			})
		},
		RemoveTorrents: func(c context.Context, target string, hashes []string, opts toolbox.RemoveTorrentOptions, scriptID string) (toolbox.RemoveTorrentResult, error) {
			res, err := dlSvc.SandboxRemoveTorrents(c, target, hashes, downloader.SandboxRemoveOptions{
				DeleteFiles: opts.DeleteFiles,
				RespectHR:   opts.RespectHR,
			}, scriptID)
			return toolbox.RemoveTorrentResult{
				Deleted:       res.Deleted,
				SkippedHR:     res.SkippedHR,
				SkippedExempt: res.SkippedExempt,
				NotFound:      res.NotFound,
				DeleteFiles:   res.DeleteFiles,
				RespectHR:     res.RespectHR,
				DryRun:        res.DryRun,
			}, err
		},
		CheckHRProtected: func(c context.Context, target, hash string) (toolbox.HRCheckResult, error) {
			prot, reason, err := dlSvc.SandboxCheckHRProtected(c, target, hash)
			return toolbox.HRCheckResult{Protected: prot, Reason: reason}, err
		},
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
		UpdateSubscribe: func(c context.Context, id string, patch toolbox.UpdateSubscribeInput) error {
			var sets []string
			var args []any
			if patch.FilterRule != nil {
				sets = append(sets, "filter_rule = ?")
				args = append(args, *patch.FilterRule)
			}
			if patch.SavePath != nil {
				sets = append(sets, "save_path = ?")
				args = append(args, *patch.SavePath)
			}
			if patch.BestVersion != nil {
				bv := 0
				if *patch.BestVersion {
					bv = 1
				}
				sets = append(sets, "best_version = ?")
				args = append(args, bv)
			}
			if patch.TotalEpisode != nil && *patch.TotalEpisode >= 0 {
				sets = append(sets, "total_episode = ?")
				args = append(args, *patch.TotalEpisode)
			}
			if len(sets) == 0 {
				return nil
			}
			sets = append(sets, "updated_at = CURRENT_TIMESTAMP")
			args = append(args, id)
			_, err := st.DB().ExecContext(c, `UPDATE subscriptions SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
			return err
		},
		DeleteSubscribe: func(c context.Context, id string) error {
			if _, err := st.DB().ExecContext(c, `DELETE FROM subscriptions WHERE id = ?`, id); err != nil {
				return err
			}
			_, _ = st.DB().ExecContext(c, `DELETE FROM sub_torrents WHERE sub_id = ?`, id)
			return nil
		},
		ListSites: func(c context.Context) ([]toolbox.SiteBrief, error) {
			list, err := siteSvc.List(c)
			if err != nil {
				return nil, err
			}
			out := make([]toolbox.SiteBrief, 0, len(list))
			for _, s := range list {
				out = append(out, toolbox.SiteBrief{
					ID:       string(s.ID),
					Name:     s.Name,
					Domain:   s.Domain,
					Kind:     s.Kind,
					Pri:      s.Pri,
					IsActive: s.IsActive,
				})
			}
			return out, nil
		},
		SetSiteEnabled: func(c context.Context, id string, enabled bool) error {
			en := 0
			if enabled {
				en = 1
			}
			_, err := st.DB().ExecContext(c, `UPDATE sites SET enabled = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, en, id)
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
		EmbyGet:  sysSvc.QueryMediaServerJSON,
		EmbyPost: sysSvc.PostMediaServerJSON,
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
		eps := make([]subscribe.ScheduleEpisode, 0, len(info.Episodes))
		for _, ep := range info.Episodes {
			eps = append(eps, subscribe.ScheduleEpisode{
				EpisodeNumber: ep.EpisodeNumber,
				Name:          ep.Name,
				AirDate:       ep.AirDate,
				Runtime:       ep.Runtime,
			})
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
			Episodes:        eps,
		}, nil
	})
	subSvc.SetAltTitleProvider(discSvc.LookupAltTitles)
	subSvc.SetNotifier(func(c context.Context, title, text string) {
		_ = notifySvc.Send(c, notify.Event{Type: "Subscribe", Title: title, Text: text})
	})
	subSvc.SetEventDispatcher(tbSvc.DispatchEvent)

	trSvc.SetRecognizer(func(c context.Context, rawTitle, hintTitle, hintEN, hintYear, hintType string, hintTmdbID int) (transfer.RecognizedInfo, error) {
		rec, err := discSvc.RecognizeMedia(c, rawTitle, hintTitle, hintEN, hintYear, hintType, hintTmdbID)
		if err != nil {
			return transfer.RecognizedInfo{}, err
		}
		dirs := make([]transfer.CreditPerson, 0, len(rec.Directors))
		for _, d := range rec.Directors {
			dirs = append(dirs, transfer.CreditPerson{ID: d.ID, Name: d.Name, Role: d.Role, ProfilePath: d.ProfilePath})
		}
		actors := make([]transfer.CreditPerson, 0, len(rec.Actors))
		for _, a := range rec.Actors {
			actors = append(actors, transfer.CreditPerson{ID: a.ID, Name: a.Name, Role: a.Role, ProfilePath: a.ProfilePath})
		}
		return transfer.RecognizedInfo{
			TmdbID:           rec.TmdbID,
			Title:            rec.Title,
			OriginalTitle:    rec.OriginalTitle,
			Year:             rec.Year,
			ReleaseDate:      rec.ReleaseDate,
			MediaType:        rec.MediaType,
			Overview:         rec.Overview,
			PosterPath:       rec.PosterPath,
			BackdropPath:     rec.BackdropPath,
			VoteAverage:      rec.VoteAverage,
			Runtime:          rec.Runtime,
			GenreIDs:         rec.GenreIDs,
			Genres:           rec.Genres,
			Studios:          rec.Studios,
			OriginCountries:  rec.OriginCountries,
			OriginalLanguage: rec.OriginalLanguage,
			IMDbID:           rec.IMDbID,
			Directors:        dirs,
			Actors:           actors,
		}, nil
	})
	trSvc.SetSeasonDetailFetcher(discSvc.FetchSeasonDetail)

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
		subSvc.SyncLackEpisodesOnTransfer(c, req.TmdbID, req.MediaType, req.Season, req.Episode, req.Title)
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
