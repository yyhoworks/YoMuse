package cloudstrm

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/playback"
)

const defaultStrmLogCapacity = 600

// LogEntry records one real-time STRM generation or maintenance event.
type LogEntry struct {
	Seq      uint64 `json:"seq"`
	Time     int64  `json:"time"`
	Level    string `json:"level"`
	JobID    string `json:"job_id,omitempty"`
	RuleID   string `json:"rule_id,omitempty"`
	RuleName string `json:"rule_name,omitempty"`
	Message  string `json:"message"`
}

type logRing struct {
	mu      sync.RWMutex
	entries []LogEntry
	cap     int
	nextSeq uint64
}

func newLogRing(capacity int) *logRing {
	if capacity <= 0 {
		capacity = defaultStrmLogCapacity
	}
	return &logRing{
		entries: make([]LogEntry, 0, capacity),
		cap:     capacity,
	}
}

func (r *logRing) Append(level, jobID, ruleID, ruleName, msg string) {
	if r == nil || strings.TrimSpace(msg) == "" {
		return
	}
	lvl := strings.ToLower(strings.TrimSpace(level))
	switch lvl {
	case "info", "success", "warn", "error":
	default:
		lvl = "info"
	}
	r.mu.Lock()
	r.nextSeq++
	entry := LogEntry{
		Seq:      r.nextSeq,
		Time:     time.Now().UnixMilli(),
		Level:    lvl,
		JobID:    jobID,
		RuleID:   ruleID,
		RuleName: ruleName,
		Message:  msg,
	}
	if len(r.entries) >= r.cap {
		copy(r.entries, r.entries[1:])
		r.entries[len(r.entries)-1] = entry
	} else {
		r.entries = append(r.entries, entry)
	}
	r.mu.Unlock()
}

func (r *logRing) List(jobID, level string, limit int) []LogEntry {
	if r == nil {
		return []LogEntry{}
	}
	if limit <= 0 || limit > r.cap {
		limit = 200
	}
	wantJob := strings.TrimSpace(jobID)
	wantLevel := strings.ToLower(strings.TrimSpace(level))

	r.mu.RLock()
	defer r.mu.RUnlock()

	filtered := make([]LogEntry, 0, min(len(r.entries), limit))
	for _, e := range r.entries {
		if wantJob != "" && e.JobID != wantJob {
			continue
		}
		if wantLevel != "" && wantLevel != "all" {
			if wantLevel == "issues" {
				if e.Level != "warn" && e.Level != "error" {
					continue
				}
			} else if e.Level != wantLevel {
				continue
			}
		}
		filtered = append(filtered, e)
	}
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	return filtered
}

func (r *logRing) Clear() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.entries = r.entries[:0]
	r.mu.Unlock()
}

// AppendLog writes a structured event to the bounded STRM runtime log ring.
func (s *Service) AppendLog(level, jobID, ruleID, ruleName, msg string) {
	if s == nil || s.logs == nil {
		return
	}
	s.logs.Append(level, jobID, ruleID, ruleName, msg)
}

// Logs returns recent bounded runtime log entries filtered by optional job ID and level.
func (s *Service) Logs(jobID, level string, limit int) []LogEntry {
	if s == nil || s.logs == nil {
		return []LogEntry{}
	}
	return s.logs.List(jobID, level, limit)
}

// ClearLogs resets the in-memory runtime log buffer without deleting SQLite job history.
func (s *Service) ClearLogs() {
	if s == nil || s.logs == nil {
		return
	}
	s.logs.Clear()
}

// RecordActivity persists a structured YoLink-style activity event into SQLite.
func (s *Service) RecordActivity(ev store.StrmActivityEvent) {
	if s == nil || s.store == nil {
		return
	}
	if ev.AccountID != "" && ev.AccountName == "" {
		if acc, err := s.store.Account(ev.AccountID); err == nil {
			ev.AccountName = acc.Name
		}
	}
	_ = s.store.SaveStrmActivityEvent(context.Background(), ev)
}

func (s *Service) recordPlayEvent(pe playback.PlayEvent) {
	if s == nil {
		return
	}
	eventName := "play"
	if pe.Method == http.MethodHead {
		eventName = "head"
	} else if pe.Outcome == "proxied" {
		eventName = "proxy"
	}
	msg := pe.Error
	if msg == "" {
		if pe.Outcome == "redirected" {
			if pe.CacheHit {
				msg = "302 重定向（缓存命中）"
			} else {
				msg = "302 重定向（实时解析）"
			}
		} else if pe.Outcome == "proxied" {
			msg = "服务器中转播放"
		} else if pe.Outcome == "metadata" {
			msg = "HEAD 媒体预检"
		}
	}
	s.RecordActivity(store.StrmActivityEvent{
		Kind:       "playback",
		Event:      eventName,
		Outcome:    pe.Outcome,
		TimeMs:     time.Now().UnixMilli(),
		AccountID:  pe.AccountID,
		MediaID:    pe.MediaID,
		Name:       pe.MediaName,
		Path:       pe.Path,
		HTTPStatus: pe.HTTPStatus,
		Millis:     pe.Millis,
		CacheHit:   pe.CacheHit,
		ClientIP:   pe.ClientIP,
		UserAgent:  pe.UserAgent,
		Message:    msg,
	})
}

func (s *Service) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 100
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	offset := 0
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			offset = n
		}
	}
	logs := s.Logs(q.Get("job_id"), q.Get("level"), min(limit, 300))
	jobs, _ := s.store.ListStrmJobs(r.Context(), 30)
	kind := strings.ToLower(strings.TrimSpace(q.Get("kind")))
	summarizePlayback := kind == "playback" && q.Get("summary") != "0"
	filter := store.StrmActivityFilter{
		Kind:      kind,
		Outcome:   q.Get("outcome"),
		AccountID: q.Get("account_id"),
		RuleID:    q.Get("rule_id"),
		JobID:     q.Get("job_id"),
		Query:     q.Get("q"),
	}
	var activities []store.StrmActivityEvent
	var activityTotal int
	hasMore := false
	if summarizePlayback {
		const chunkSize = 300
		const maxRawScan = 3000
		rawAll := make([]store.StrmActivityEvent, 0, chunkSize)
		rawOffset := offset
		scanned := 0
		for scanned < maxRawScan {
			chunkFilter := filter
			chunkFilter.Limit = chunkSize
			chunkFilter.Offset = rawOffset
			chunk, total, qerr := s.store.ListStrmActivityEvents(r.Context(), chunkFilter)
			if qerr != nil {
				break
			}
			activityTotal = total
			if len(chunk) == 0 {
				break
			}
			rawAll = append(rawAll, chunk...)
			rawOffset += len(chunk)
			scanned += len(chunk)
			agg := store.AggregatePlaybackEvents(rawAll)
			if len(agg) > limit {
				activities = agg[:limit]
				hasMore = true
				break
			}
			activities = agg
			if rawOffset >= total {
				break
			}
		}
		if !hasMore && rawOffset < activityTotal {
			hasMore = true
		}
	} else {
		filter.Limit = min(limit, 500)
		filter.Offset = offset
		activities, activityTotal, _ = s.store.ListStrmActivityEvents(r.Context(), filter)
		hasMore = offset+len(activities) < activityTotal
	}
	counts, _ := s.store.CountStrmActivityEvents(r.Context())

	s.mu.Lock()
	runningID := ""
	if s.activeJob != nil {
		runningID = s.activeJob.id
	}
	s.mu.Unlock()

	httpx.OK(w, map[string]any{
		"logs":            logs,
		"jobs":            jobs,
		"activities":      activities,
		"activity_total":  activityTotal,
		"has_more":        hasMore,
		"activity_counts": counts,
		"running_job_id":  runningID,
	})
}

func (s *Service) handleClearLogs(w http.ResponseWriter, r *http.Request) {
	if !s.requireStrmEnabled(w, r) {
		return
	}
	s.ClearLogs()
	httpx.OK(w, map[string]any{"cleared": true})
}

func modeLabelZH(mode string, dryRun bool) string {
	if dryRun {
		return "试运行预览"
	}
	switch mode {
	case "full":
		return "全量生成"
	case "incremental":
		return "增量同步"
	case "dir":
		return "定向目录"
	default:
		return mode
	}
}
