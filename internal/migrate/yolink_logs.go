package migrate

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
)

type yoLinkActivityPayload struct {
	Time        int64  `json:"time"`
	Kind        string `json:"kind"`
	Event       string `json:"event"`
	Outcome     string `json:"outcome"`
	Media       string `json:"media"`
	Account     string `json:"account"`
	AccountName string `json:"account_name"`
	Rule        string `json:"rule"`
	RuleName    string `json:"rule_name"`
	Job         string `json:"job"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	Output      string `json:"output"`
	HTTP        int    `json:"http"`
	Millis      int64  `json:"millis"`
	Cache       bool   `json:"cache"`
	IP          string `json:"ip"`
	UserAgent   string `json:"user_agent"`
	Error       string `json:"error"`
	Note        string `json:"note"`
}

type yoLinkJobPayload struct {
	Rule          string `json:"rule"`
	Account       string `json:"account"`
	Started       int64  `json:"started"`
	Finished      int64  `json:"finished"`
	Seen          int    `json:"seen"`
	CreatedFiles  int    `json:"created_files"`
	Updated       int    `json:"updated"`
	Skipped       int    `json:"skipped"`
	NonMediaFiles int    `json:"non_media_files"`
	Errors        int    `json:"errors"`
	DryRun        bool   `json:"dry_run"`
	Message       string `json:"message"`
	Error         string `json:"error"`
	Snapshot      struct {
		Incremental bool `json:"incremental"`
		DryRun      bool `json:"dry_run"`
	} `json:"snapshot"`
}

func readYoLinkGenerationLogs(ctx context.Context, srcDB *sql.DB, ruleAccounts map[string]string, maxEvents, maxJobs int) ([]store.StrmActivityEvent, []store.StrmJobRecord) {
	var events []store.StrmActivityEvent
	if rows, err := srcDB.QueryContext(ctx, `
		SELECT id, kind, time, account, media, outcome, payload
		FROM activity_events
		WHERE kind = 'generation'
		ORDER BY time DESC, id DESC
		LIMIT ?
	`, maxEvents); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, ts int64
			var kind, acc, media, outcome, raw string
			if rows.Scan(&id, &kind, &ts, &acc, &media, &outcome, &raw) != nil {
				continue
			}
			var p yoLinkActivityPayload
			_ = json.Unmarshal([]byte(raw), &p)
			if ts < 1e12 && ts > 0 {
				ts *= 1000
			}
			if p.Time > 0 && p.Time >= 1e12 {
				ts = p.Time
			}
			msg := strings.TrimSpace(p.Error)
			if msg == "" {
				msg = strings.TrimSpace(p.Note)
			}
			if msg == "" {
				msg = strings.TrimSpace(p.Output)
			}
			name := strings.TrimSpace(p.Name)
			if name == "" && p.Path != "" {
				name = filepath.Base(strings.ReplaceAll(p.Path, "\\", "/"))
			}
			events = append(events, store.StrmActivityEvent{
				SourceKey:   fmt.Sprintf("yolink:ev:%d", id),
				Kind:        "generation",
				Event:       firstNonEmpty(p.Event, "generate"),
				Outcome:     firstNonEmpty(outcome, p.Outcome, "completed"),
				TimeMs:      ts,
				AccountID:   firstNonEmpty(acc, p.Account),
				AccountName: p.AccountName,
				RuleID:      p.Rule,
				RuleName:    p.RuleName,
				JobID:       p.Job,
				MediaID:     firstNonEmpty(media, p.Media),
				Name:        name,
				Path:        p.Path,
				HTTPStatus:  p.HTTP,
				Millis:      p.Millis,
				CacheHit:    p.Cache,
				ClientIP:    p.IP,
				UserAgent:   p.UserAgent,
				Message:     msg,
			})
		}
	}

	var jobs []store.StrmJobRecord
	if jrows, err := srcDB.QueryContext(ctx, `
		SELECT id, created, status, payload
		FROM jobs
		ORDER BY created DESC
		LIMIT ?
	`, maxJobs); err == nil {
		defer jrows.Close()
		for jrows.Next() {
			var id, status, raw string
			var created int64
			if jrows.Scan(&id, &created, &status, &raw) != nil {
				continue
			}
			var p yoLinkJobPayload
			_ = json.Unmarshal([]byte(raw), &p)
			mode := "full"
			if p.Snapshot.Incremental {
				mode = "incremental"
			}
			started := p.Started
			if started <= 0 {
				started = created
			}
			accountID := firstNonEmpty(p.Account, ruleAccounts[p.Rule])
			dryRun := p.DryRun || p.Snapshot.DryRun
			msg := strings.TrimSpace(p.Message)
			if msg == "" {
				msg = strings.TrimSpace(p.Error)
			}
			if msg == "" {
				msg = fmt.Sprintf("新增 %d · 跳过 %d · 失败 %d", p.CreatedFiles, p.Skipped, p.Errors)
			}
			normStatus := strings.ToLower(strings.TrimSpace(status))
			finishedAt := p.Finished
			if normStatus == "" || normStatus == "running" || normStatus == "pending" || normStatus == "queued" {
				normStatus = "cancelled"
				if finishedAt <= 0 {
					finishedAt = started
					if finishedAt <= 0 {
						finishedAt = time.Now().Unix()
					}
				}
				if msg == "" {
					msg = "从 YoLink 导入时原任务未结束，已标记为中断"
				} else if !strings.Contains(msg, "已标记为中断") {
					msg = msg + "（从 YoLink 导入时原任务未结束，已标记为中断）"
				}
			}
			jobs = append(jobs, store.StrmJobRecord{
				ID:         "yolink-" + id,
				RuleID:     p.Rule,
				AccountID:  accountID,
				Mode:       mode,
				DryRun:     dryRun,
				Status:     normStatus,
				Scanned:    p.Seen,
				Created:    p.CreatedFiles,
				Updated:    p.Updated,
				Skipped:    p.Skipped,
				Subtitles:  p.NonMediaFiles,
				Errors:     p.Errors,
				Message:    msg,
				StartedAt:  started,
				FinishedAt: finishedAt,
			})
		}
	}
	return events, jobs
}

func isWantedYoLinkFile(base string) bool {
	switch base {
	case "strmlink.db", "yolink.db", "credentials.key", "playback.key":
		return true
	default:
		return false
	}
}

func extractYoLinkZip(zipPath, dstDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if !isWantedYoLinkFile(base) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		outPath := filepath.Join(dstDir, base)
		err = writeLimitedFile(outPath, rc, 512<<20)
		_ = rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func extractYoLinkTarGz(tgzPath, dstDir string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(strings.ReplaceAll(hdr.Name, "\\", "/"))
		if !isWantedYoLinkFile(base) {
			continue
		}
		if err := writeLimitedFile(filepath.Join(dstDir, base), tr, 512<<20); err != nil {
			return err
		}
	}
	return nil
}

func writeLimitedFile(dst string, r io.Reader, maxBytes int64) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	n, err := io.Copy(out, io.LimitReader(r, maxBytes+1))
	if err != nil {
		return err
	}
	if n > maxBytes {
		return errors.New("压缩包内文件超过 512 MiB 上限")
	}
	return nil
}
